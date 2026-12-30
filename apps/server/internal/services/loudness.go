package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

const (
	// DefaultLoudnessTarget is the level playback is evened out to unless an account picks another.
	DefaultLoudnessTarget = -14.0
	minLoudnessTarget     = -30.0
	maxLoudnessTarget     = -5.0
	// A boost stops where the true peak would pass this, so evening out never clips.
	peakCeiling = -1.0
	maxBoost    = 12.0
	maxCut      = -30.0
)

// LoudnessTarget reads the level an account asked for, the default one when it asked for none.
func LoudnessTarget(value float64) float64 {
	if value == 0 || math.IsNaN(value) {
		return DefaultLoudnessTarget
	}
	return math.Min(math.Max(value, minLoudnessTarget), maxLoudnessTarget)
}

// NormalizationGain is the change in dB that brings a track measured at level to target.
func NormalizationGain(level ffmpeg.Loudness, target float64) float64 {
	gain := target - level.Integrated
	if gain > 0 {
		gain = math.Min(gain, math.Min(maxBoost, math.Max(0, peakCeiling-level.TruePeak)))
	}
	return math.Max(gain, maxCut)
}

// TrackLoudness reads what was measured on a track, ok=false while it has not been.
func TrackLoudness(track *core.Record) (ffmpeg.Loudness, bool) {
	integrated := track.GetFloat("loudness")
	if integrated == 0 {
		return ffmpeg.Loudness{}, false
	}
	return ffmpeg.Loudness{Integrated: integrated, TruePeak: track.GetFloat("loudnessPeak")}, true
}

// NormalizationTarget reads whether an account wants playback evened out, and to which level.
func NormalizationTarget(app core.App, userID string) (float64, bool) {
	if userID == "" {
		return 0, false
	}
	user, err := app.FindRecordById("users", userID)
	if err != nil || !user.GetBool("normalizeLoudness") {
		return 0, false
	}
	return LoudnessTarget(user.GetFloat("loudnessTarget")), true
}

var measureLoudness = ffmpeg.MeasureLoudness

var (
	errAudioReplaced = errors.New("the audio changed while it was measured")
	errUnmeasured    = errors.New("the loudness could not be measured")
)

// audioIdentity names the audio a track is played from. A measurement takes a
// while, and it is only worth keeping if the track still plays the same audio.
func audioIdentity(app core.App, track *core.Record) (string, error) {
	var meta domain.TrackMetadata
	_ = track.UnmarshalJSONField("metadata", &meta)
	version := ""
	if input := localFile(app, track, localRoots(app)); input != "" {
		var err error
		if version, err = localAudioVersion(input); err != nil {
			return "", err
		}
	}
	identity, err := json.Marshal([]any{track.GetString("origin"), meta.StartTime, meta.EndTime, meta.CutStart, meta.CutEnd, meta.MeasuredFrom, version})
	return string(identity), err
}

// storeLoudness keeps what was measured on the audio named by identity, unless
// the track has moved on to other audio since.
func storeLoudness(app core.App, trackID, identity string, level ffmpeg.Loudness) error {
	return app.RunInTransaction(func(tx core.App) error {
		track, err := tx.FindRecordById("tracks", trackID)
		if err != nil {
			return err
		}
		current, err := audioIdentity(tx, track)
		if err != nil {
			return err
		}
		if current != identity {
			return errAudioReplaced
		}
		integrated := level.Integrated
		if integrated == 0 {
			integrated = -0.01
		}
		track.Set("loudness", integrated)
		track.Set("loudnessPeak", level.TruePeak)
		return tx.Save(track)
	})
}

// normalizationWanted says whether any account wants playback evened out.
// Nothing is measured otherwise.
func normalizationWanted(app core.App) bool {
	accounts, err := app.CountRecords("users", dbx.HashExp{"normalizeLoudness": true})
	return err == nil && accounts > 0
}

// normalization is a stream asked to come out at an even level. A track not
// measured yet is measured on the audio the stream is made from.
type normalization struct {
	target float64
	level  *ffmpeg.Loudness
	store  func(ffmpeg.Loudness)
}

func streamNormalization(app core.App, track *core.Record, param string) *normalization {
	if param == "" {
		return nil
	}
	target, err := strconv.ParseFloat(param, 64)
	if err != nil {
		return nil
	}

	n := &normalization{target: LoudnessTarget(target)}
	if level, ok := TrackLoudness(track); ok {
		n.level = &level
		return n
	}
	trackID := track.Id
	identity, err := audioIdentity(app, track)
	if err != nil {
		return n
	}
	n.store = func(level ffmpeg.Loudness) {
		if err := storeLoudness(app, trackID, identity, level); err != nil {
			slog.Warn("a track's loudness could not be kept", "track", trackID, "error", err)
		}
	}
	return n
}

func (n *normalization) key() string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("#normalize:%g", n.target)
}

func (n *normalization) gain(ctx context.Context, input string) (float64, error) {
	level := n.level
	if level == nil {
		measured, err := measureLoudness(ctx, input)
		if err != nil {
			return 0, fmt.Errorf("%w: %w", errUnmeasured, err)
		}
		if n.store != nil {
			n.store(measured)
		}
		level = &measured
	}
	return NormalizationGain(*level, n.target), nil
}

const (
	loudnessRetry      = time.Hour
	loudnessSweepEvery = time.Hour
)

type meterRequest struct{ track, user string }

// loudnessMeter measures tracks one at a time: those being listened to first,
// then those held on disk, so that a large library is measured in the background.
type loudnessMeter struct {
	app   core.App
	reg   *providers.Registry
	audio *cache.Cache

	mu      sync.Mutex
	played  []meterRequest
	pending []string
	dirty   bool
	failed  map[string]time.Time
	wake    chan struct{}
}

var meter atomic.Pointer[loudnessMeter]

// StartLoudnessMeter starts measuring what has not been measured, until ctx ends.
func StartLoudnessMeter(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache) {
	m := newLoudnessMeter(app, reg, audio)
	bindLoudnessHooks(app, m)
	meter.Store(m)
	go m.run(ctx)
}

// QueueLoudness asks for a track to be measured ahead of the rest, with the
// account's credentials for a source that needs them.
func QueueLoudness(trackID, userID string) {
	if m := meter.Load(); m != nil {
		m.queue(trackID, userID)
	}
}

func newLoudnessMeter(app core.App, reg *providers.Registry, audio *cache.Cache) *loudnessMeter {
	return &loudnessMeter{app: app, reg: reg, audio: audio, dirty: true, failed: map[string]time.Time{}, wake: make(chan struct{}, 1)}
}

func bindLoudnessHooks(app core.App, m *loudnessMeter) {
	app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if audioChanged(e.Record) {
			m.retry(e.Record.Id)
			e.Record.Set("loudness", 0)
			e.Record.Set("loudnessPeak", 0)
		}
		return e.Next()
	})
	unmeasured := func(e *core.RecordEvent) error {
		if e.Record.GetFloat("loudness") == 0 && e.Record.GetString("availability") == AvailabilityFile {
			m.mu.Lock()
			m.dirty = true
			m.mu.Unlock()
			m.poke()
		}
		return e.Next()
	}
	app.OnRecordAfterCreateSuccess("tracks").BindFunc(unmeasured)
	app.OnRecordAfterUpdateSuccess("tracks").BindFunc(unmeasured)

	wanted := func(e *core.RecordEvent) error {
		if e.Record.GetBool("normalizeLoudness") {
			m.poke()
		}
		return e.Next()
	}
	app.OnRecordAfterCreateSuccess("users").BindFunc(wanted)
	app.OnRecordAfterUpdateSuccess("users").BindFunc(wanted)
}

// audioChanged says whether an edit points a track at other audio than what was measured.
func audioChanged(track *core.Record) bool {
	original := track.Original()
	if track.GetString("origin") != original.GetString("origin") {
		return true
	}
	var now, was domain.TrackMetadata
	_ = track.UnmarshalJSONField("metadata", &now)
	_ = original.UnmarshalJSONField("metadata", &was)
	return !sameBound(now.StartTime, was.StartTime) || !sameBound(now.EndTime, was.EndTime) ||
		!sameBound(now.CutStart, was.CutStart) || !sameBound(now.CutEnd, was.CutEnd) ||
		!sameBound(now.MeasuredFrom, was.MeasuredFrom)
}

func sameBound[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (m *loudnessMeter) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *loudnessMeter) queue(trackID, userID string) {
	m.mu.Lock()
	queued := slices.ContainsFunc(m.played, func(r meterRequest) bool { return r.track == trackID })
	if !queued && !m.failedRecently(trackID) {
		m.played = append(m.played, meterRequest{track: trackID, user: userID})
	}
	m.mu.Unlock()
	m.poke()
}

func (m *loudnessMeter) retry(trackID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.failed, trackID)
}

// rest forgets what was waiting, and leaves the library to be swept again once
// an account wants playback evened out.
func (m *loudnessMeter) rest() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.played, m.pending, m.dirty = nil, nil, true
}

func (m *loudnessMeter) failedRecently(trackID string) bool {
	at, ok := m.failed[trackID]
	return ok && time.Since(at) < loudnessRetry
}

func (m *loudnessMeter) next() (meterRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.played) > 0 {
		r := m.played[0]
		m.played = m.played[1:]
		return r, true
	}
	for len(m.pending) > 0 {
		id := m.pending[0]
		m.pending = m.pending[1:]
		if !m.failedRecently(id) {
			return meterRequest{track: id}, true
		}
	}
	return meterRequest{}, false
}

// sweep lists the tracks held on disk that have not been measured yet.
func (m *loudnessMeter) sweep() {
	m.mu.Lock()
	m.dirty = false
	m.mu.Unlock()

	var ids []string
	err := m.app.DB().Select("id").From("tracks").
		Where(dbx.HashExp{"loudness": 0, "availability": AvailabilityFile}).
		OrderBy("created DESC").
		Column(&ids)
	if err != nil {
		slog.Warn("the tracks to measure could not be listed", "error", err)
		return
	}
	m.mu.Lock()
	m.pending = ids
	m.mu.Unlock()
}

func (m *loudnessMeter) run(ctx context.Context) {
	timer := time.NewTimer(loudnessSweepEvery)
	defer timer.Stop()
	for ctx.Err() == nil {
		if m.step(ctx) {
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-timer.C:
			m.mu.Lock()
			m.dirty = true
			m.mu.Unlock()
			timer.Reset(loudnessSweepEvery)
		}
	}
}

// step measures one track, and says false when there is none to measure.
func (m *loudnessMeter) step(ctx context.Context) bool {
	if !normalizationWanted(m.app) {
		m.rest()
		return false
	}

	m.mu.Lock()
	dirty := m.dirty
	m.mu.Unlock()
	if dirty {
		m.sweep()
	}
	r, ok := m.next()
	if ok {
		m.measure(ctx, r)
	}
	return ok
}

func (m *loudnessMeter) measure(ctx context.Context, r meterRequest) {
	work, cancel := context.WithTimeout(ctx, extractionTimeout)
	defer cancel()
	if err := measureTrack(work, m.app, m.reg, m.audio, r.track, r.user); err != nil {
		m.mu.Lock()
		m.failed[r.track] = time.Now()
		m.mu.Unlock()
		if ctx.Err() == nil {
			slog.Warn("a track's loudness could not be measured", "track", r.track, "error", err)
		}
	}
}

// measureTrack measures the audio a track is played from: its own file when it
// has one, otherwise what its source hands back, cut the way it is streamed.
// Audio replaced in the meantime is measured again.
func measureTrack(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, trackID, userID string) error {
	for range inputAttempts {
		track, err := app.FindRecordById("tracks", trackID)
		if err != nil {
			return err
		}
		if _, ok := TrackLoudness(track); ok {
			return nil
		}
		identity, err := audioIdentity(app, track)
		if err != nil {
			return err
		}

		input, cleanup, err := loudnessInput(ctx, app, reg, audio, track, userID)
		if err != nil {
			return err
		}
		level, err := measureLoudness(ctx, input)
		cleanup()
		if err != nil {
			return err
		}
		if err := storeLoudness(app, trackID, identity, level); !errors.Is(err, errAudioReplaced) {
			return err
		}
	}
	return errAudioReplaced
}

func loudnessInput(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, track *core.Record, userID string) (string, func(), error) {
	none := func() {}
	if input := localFile(app, track, localRoots(app)); input != "" {
		return input, none, nil
	}

	source := track.GetString("source")
	sourceURL := track.GetString("origin")
	sr := reg.StreamResolver(source)
	if sr == nil {
		return "", none, fmt.Errorf("no stream resolver for %q", source)
	}
	st, err := sr.ResolveStream(ctx, sourceURL, pbx.EffectiveConfig(app, userID, source))
	if err != nil {
		return "", none, fmt.Errorf("resolve stream: %w", err)
	}

	input := st.URL
	switch {
	case st.Kind == "file":
		input = st.Path
	case st.Download != nil:
		if input, err = fetchAudio(ctx, audio, sourceURL, st.Download); err != nil {
			return "", none, fmt.Errorf("download: %w", err)
		}
	}

	var meta domain.TrackMetadata
	_ = track.UnmarshalJSONField("metadata", &meta)
	if meta.StartTime != nil && meta.EndTime != nil {
		return segmentFile(ctx, audio, sourceURL, input, *meta.StartTime, *meta.EndTime)
	}
	if isRemote(input) {
		full, err := downloadPrefix(ctx, input, 0)
		if err != nil {
			return "", none, err
		}
		return full, func() { _ = os.Remove(full) }, nil
	}
	return input, none, nil
}
