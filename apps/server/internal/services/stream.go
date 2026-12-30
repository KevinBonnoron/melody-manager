package services

import (
	"container/list"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

// StreamTrack serves a track's audio: local files with HTTP range support, remote URLs proxied
// (range forwarded), and chaptered/transcoded streams piped through ffmpeg.
func StreamTrack(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, e *core.RequestEvent, trackID, transcode, userID string) error {
	track, err := app.FindRecordById("tracks", trackID)
	if err != nil {
		return e.NotFoundError("track not found", err)
	}
	normalize := e.Request.URL.Query().Get("normalize")
	norm := streamNormalization(app, track, normalize)
	if norm != nil && transcode == "" {
		transcode = "mp3"
	}
	if _, measured := TrackLoudness(track); !measured && norm == nil {
		QueueLoudness(trackID, userID)
	}
	for retried := false; ; retried = true {
		input := localFile(app, track, localRoots(app))
		if input == "" {
			break
		}
		err := serveInput(ctx, e, audio, track.GetString("origin"), input, transcode, nil, norm)
		// A folder edit can move the file after it was chosen; the track says where it is now.
		if errors.Is(err, fs.ErrNotExist) && !retried {
			if fresh, findErr := app.FindRecordById("tracks", trackID); findErr == nil {
				track = fresh
				norm = streamNormalization(app, track, normalize)
				continue
			}
		}
		if err != nil {
			return streamError(e, track.GetString("source"), err)
		}
		return nil
	}

	var meta domain.TrackMetadata
	_ = track.UnmarshalJSONField("metadata", &meta)
	source := track.GetString("source")
	sourceURL := track.GetString("origin")
	hasSegment := meta.StartTime != nil && meta.EndTime != nil

	sr := reg.StreamResolver(source)
	if sr == nil {
		return e.NotFoundError("no stream resolver for source", nil)
	}
	cfg := pbx.EffectiveConfig(app, userID, source)

	var segment *[2]float64
	if hasSegment {
		segment = &[2]float64{*meta.StartTime, *meta.EndTime}
	}

	err = onceMore(ctx, sr, sourceURL, cfg, func(st *providers.Stream) error {
		return fromSource(ctx, e, audio, sourceURL, st, transcode, segment, norm)
	})
	if err != nil {
		return streamError(e, source, err)
	}
	return nil
}

// onceMore hands a freshly resolved stream to use, and when the source refuses
// the address it gave, drops it and resolves once more.
//
// A resolved address is bound to a client and expires, so the copy that is held
// stops working and the refusal says only that it was refused. Resolving again
// is how the difference between a spent address and a track that is gone is
// found out. Once: a second refusal is about the track.
func onceMore(ctx context.Context, sr providers.StreamResolver, sourceURL string, cfg providers.Config, use func(*providers.Stream) error) error {
	for attempt := 0; ; attempt++ {
		st, err := sr.ResolveStream(ctx, sourceURL, cfg)
		if err != nil {
			return fmt.Errorf("resolve stream: %w", err)
		}

		err = use(st)
		if err == nil {
			return nil
		}
		forgetter, holds := sr.(providers.StreamForgetter)
		if attempt == 0 && holds && refused(err) {
			forgetter.ForgetStream(sourceURL, cfg)
			continue
		}
		return err
	}
}

// fromSource serves what a resolver handed back. A file is played from disk; a
// cut or a transcode needs the audio itself, downloaded when the source offers
// a download and read over the network when it does not; anything else is the
// address, proxied.
func fromSource(ctx context.Context, e *core.RequestEvent, audio *cache.Cache, sourceURL string, st *providers.Stream, transcode string, segment *[2]float64, norm *normalization) error {
	switch {
	case st.Kind == "file":
		return serveInput(ctx, e, audio, sourceURL, st.Path, transcode, segment, norm)
	case segment != nil || transcode != "":
		input := st.URL
		if st.Download != nil {
			path, err := fetchAudio(ctx, audio, sourceURL, st.Download)
			if err != nil {
				return fmt.Errorf("download: %w", err)
			}
			input = path
		}
		return serveInput(ctx, e, audio, sourceURL, input, transcode, segment, norm)
	default:
		return proxyURL(e, st.URL)
	}
}

// serveInput serves one piece of audio, cut or converted first if it has to be.
func serveInput(ctx context.Context, e *core.RequestEvent, audio *cache.Cache, sourceURL, input, transcode string, segment *[2]float64, norm *normalization) error {
	if segment != nil && norm != nil {
		path, cleanup, err := segmentFile(ctx, audio, sourceURL, input, segment[0], segment[1])
		if err != nil {
			return fmt.Errorf("cutting the track out of the source: %w", err)
		}
		defer cleanup()
		return serveTranscode(ctx, e, audio, segmentKey(sourceURL, segment[0], segment[1]), path, transcode, norm)
	}
	if segment != nil {
		return serveSegment(ctx, e, audio, sourceURL, input, segment[0], segment[1])
	}
	if norm != nil || (transcode != "" && !sameFormat(input, transcode)) {
		return serveTranscode(ctx, e, audio, sourceURL, input, transcode, norm)
	}

	f, err := os.Open(input)
	if err != nil {
		return fmt.Errorf("audio file not found: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat: %w", err)
	}
	if mime := MimeFor(filepath.Ext(input)); mime != "" {
		e.Response.Header().Set("Content-Type", mime)
	}
	http.ServeContent(e.Response, e.Request, filepath.Base(input), info.ModTime(), f)
	return nil
}

// refusal is a source turning down an address rather than failing to serve it.
type refusal struct{ status int }

func (r refusal) Error() string { return fmt.Sprintf("the source refused the address: %d", r.status) }

// refused says whether a failure was a refusal. A spent address is refused
// rather than reported as spent, so this is as close as the source gets to
// saying so.
func refused(err error) bool {
	var r refusal
	return errors.As(err, &r)
}

// turnedDown are the answers that mean the address is no good rather than the
// audio being unavailable for a moment.
func turnedDown(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusGone
}

const (
	// codeSourceRefused is the source turning down the address it gave, twice:
	// the track is not reachable with what this server holds for it.
	codeSourceRefused = "SOURCE_REFUSED"
	// codePlaybackFailed is everything else. A listener can act on the reasons
	// above and on nothing below, so the rest is one answer.
	codePlaybackFailed = "PLAYBACK_FAILED"
)

// streamError answers with the reason rather than with the stage that broke. A
// client reads the message out of a failed media load and has nothing else to
// show for it, so "segment" tells a listener nothing they can act on.
//
// A refusal is answered before the credentials are blamed: the message carries
// the status the source gave, and authErrorCode reads a 403 in it as a source
// asking to be signed in to.
//
// What is answered is a name, never the failure's own words. Those carry the
// paths this server reads from, the address it resolved and whatever ffmpeg
// wrote to its error output, and the message reaches the caller where the error
// itself does not.
func streamError(e *core.RequestEvent, source string, err error) error {
	code, status := streamCode(source, err)
	if code == codePlaybackFailed {
		slog.Warn("a track could not be played", "source", source, "error", err)
	}
	return e.Error(status, code, err)
}

// streamCode is the name for a failure, and the status that goes with it.
func streamCode(source string, err error) (string, int) {
	if refused(err) {
		return codeSourceRefused, http.StatusForbidden
	}
	if code := authErrorCode(source, err); code != "" {
		return code, http.StatusForbidden
	}
	return codePlaybackFailed, http.StatusInternalServerError
}

var peaksCache = expirable.NewLRU[string, []float64](500, nil, peaksTTL)

const peaksTTL = 24 * time.Hour

var peaksInflight sync.Map

var extractPeaks = ffmpeg.Peaks

// sourceClient fetches an address a resolver handed back, which is whatever the source said it was.
var sourceClient = &http.Client{Transport: egress.Transport(egress.PublicOnly)}

var errInputChanged = errors.New("the audio file changed while it was being read")

var errLocalUnavailable = errors.New("the local audio could not be checked in time")

const inputAttempts = 3

var localValidationTimeout = 5 * time.Second

func TrackPeaks(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, trackID, userID string) ([]float64, error) {
	for range inputAttempts {
		peaks, err := trackPeaks(ctx, app, reg, audio, trackID, userID)
		if !errors.Is(err, errInputChanged) {
			return peaks, err
		}
	}
	return nil, errInputChanged
}

type localCheck struct {
	input, key string
	err        error
}

type localFlight struct {
	done chan struct{}
	localCheck
}

const peaksValidationLimit = 8

var peaksValidationSlots = make(chan struct{}, peaksValidationLimit)

var peaksLookups = struct {
	sync.Mutex
	flights map[string]*localFlight
}{flights: map[string]*localFlight{}}

var resolveLocalAudio = func(app core.App, track *core.Record) string {
	return localFile(app, track, localRoots(app))
}

var peaksKeyOf = peaksKey

// A stalled mount must not hold a request that the cache could answer, so each caller gives up on
// the check at its own deadline. The check itself keeps running on a bounded set of slots, and
// callers sharing a non-empty shareKey wait on one check instead of starting their own.
func validateLocal(ctx context.Context, shareKey string, run func() localCheck) localCheck {
	timer := time.NewTimer(localValidationTimeout)
	defer timer.Stop()

	peaksLookups.Lock()
	flight := peaksLookups.flights[shareKey]
	peaksLookups.Unlock()
	if shareKey == "" || flight == nil {
		slots := peaksValidationSlots
		select {
		case slots <- struct{}{}:
		case <-timer.C:
			return localCheck{err: errLocalUnavailable}
		case <-ctx.Done():
			return localCheck{err: ctx.Err()}
		}
		peaksLookups.Lock()
		if shareKey != "" {
			flight = peaksLookups.flights[shareKey]
		}
		if flight != nil {
			peaksLookups.Unlock()
			<-slots
		} else {
			flight = &localFlight{done: make(chan struct{})}
			if shareKey != "" {
				peaksLookups.flights[shareKey] = flight
			}
			peaksLookups.Unlock()
			go func() {
				flight.localCheck = run()
				peaksLookups.Lock()
				if shareKey != "" && peaksLookups.flights[shareKey] == flight {
					delete(peaksLookups.flights, shareKey)
				}
				peaksLookups.Unlock()
				close(flight.done)
				<-slots
			}()
		}
	}

	select {
	case <-flight.done:
		return flight.localCheck
	case <-timer.C:
		return localCheck{err: errLocalUnavailable}
	case <-ctx.Done():
		return localCheck{err: ctx.Err()}
	}
}

func peaksLookupKey(track *core.Record, meta domain.TrackMetadata, layout downloadFolderRevision) string {
	key := fmt.Sprintf("%q#%d-%d-%q", []string{track.Id, track.GetString("origin"), track.GetString("album"), track.GetString("title"), strings.Join(track.GetStringSlice("artists"), ",")}, layout.moves, layout.layout, layout.roots)
	if meta.StartTime != nil && meta.EndTime != nil {
		key += fmt.Sprintf("#%g-%g", *meta.StartTime, *meta.EndTime)
	}
	return key
}

func playbackLayout(app core.App) downloadFolderRevision {
	return newDownloadFolders(app).currentRevision()
}

func localPeaksKey(ctx context.Context, app core.App, track *core.Record, trackID, sourceURL string, meta domain.TrackMetadata, layout downloadFolderRevision) (string, string, error) {
	resolve, keyOf := resolveLocalAudio, peaksKeyOf
	r := validateLocal(ctx, peaksLookupKey(track, meta, layout), func() localCheck {
		input := resolve(app, track)
		key, err := keyOf(trackID, sourceURL, input, meta)
		return localCheck{input: input, key: key, err: err}
	})
	return r.input, r.key, r.err
}

// trackPeaks reports errInputChanged when the local file was replaced while it was decoded, since
// the decoder opens the path on its own and the output cannot be told apart from the old file's.
// It reports it too when an edit changed the playback layout while the file was being located: the
// check can have resolved, or failed to resolve, a path that no longer plays the track.
func trackPeaks(ctx context.Context, app core.App, reg *providers.Registry, audio *cache.Cache, trackID, userID string) ([]float64, error) {
	layout := playbackLayout(app)
	track, err := app.FindRecordById("tracks", trackID)
	if err != nil {
		return nil, err
	}
	var meta domain.TrackMetadata
	_ = track.UnmarshalJSONField("metadata", &meta)
	sourceURL := track.GetString("origin")
	input, key, err := localPeaksKey(ctx, app, track, trackID, sourceURL, meta, layout)
	if playbackLayout(app) != layout {
		return nil, errInputChanged
	}
	if errors.Is(err, errLocalUnavailable) {
		return []float64{}, nil
	}
	if err != nil {
		return nil, err
	}
	localInput := input
	if cached, ok := peaksCache.Get(key); ok {
		return cached, nil
	}

	lock, _ := peaksInflight.LoadOrStore(key, &sync.Mutex{})
	mu := lock.(*sync.Mutex)
	mu.Lock()
	defer func() {
		mu.Unlock()
		peaksInflight.Delete(key)
	}()
	if cached, ok := peaksCache.Get(key); ok {
		return cached, nil
	}

	ctx, cancelPeaks := context.WithTimeout(context.WithoutCancel(ctx), extractionTimeout)
	defer cancelPeaks()
	hasSegment := meta.StartTime != nil && meta.EndTime != nil
	if input == "" {
		sr := reg.StreamResolver(track.GetString("source"))
		if sr == nil {
			return []float64{}, nil
		}
		st, err := sr.ResolveStream(ctx, sourceURL, pbx.EffectiveConfig(app, userID, track.GetString("source")))
		if err != nil {
			return []float64{}, nil
		}
		switch {
		case st.Kind == "file":
			input = st.Path
		case st.Download != nil:
			if input, err = fetchAudio(ctx, audio, sourceURL, st.Download); err != nil {
				return []float64{}, nil
			}
		default:
			input = st.URL
		}
	}

	if hasSegment && isRemote(input) {
		path, cleanup, err := segmentFile(ctx, audio, sourceURL, input, *meta.StartTime, *meta.EndTime)
		if err != nil {
			return []float64{}, nil
		}
		defer cleanup()
		input = path
	} else if isRemote(input) {
		prefix, err := downloadPrefix(ctx, input, float64(track.GetInt("duration")))
		if err != nil {
			return []float64{}, nil
		}
		defer os.Remove(prefix)
		input = prefix
	}

	peaks, err := extractPeaks(ctx, input, 800)
	if err != nil {
		return nil, err
	}
	if localInput != "" {
		keyOf := peaksKeyOf
		check := validateLocal(ctx, "", func() localCheck {
			key, err := keyOf(trackID, sourceURL, localInput, meta)
			return localCheck{key: key, err: err}
		})
		if errors.Is(check.err, errLocalUnavailable) {
			return []float64{}, nil
		}
		if check.err != nil {
			return nil, check.err
		}
		if check.key != key {
			return nil, errInputChanged
		}
	}
	peaksCache.Add(key, peaks)
	return peaks, nil
}

func peaksKey(trackID, sourceURL, input string, meta domain.TrackMetadata) (string, error) {
	identity := "source:" + sourceURL
	if input != "" {
		version, err := localAudioVersion(input)
		if err != nil {
			return "", err
		}
		identity = "file:" + version
	}
	key := trackID + "#peaks:" + identity
	if meta.StartTime != nil && meta.EndTime != nil {
		key += fmt.Sprintf("#segment:%g-%g", *meta.StartTime, *meta.EndTime)
	}
	return key, nil
}

type audioVersion struct {
	path string
	info os.FileInfo
	key  string
}

const audioVersionLimit = 512

// Tokens cannot repeat after eviction or restart, when the old file identity is no longer held.
var audioVersions = struct {
	sync.Mutex
	byPath   map[string]*list.Element
	recent   *list.List
	instance string
	next     uint64
}{byPath: map[string]*list.Element{}, recent: list.New(), instance: rand.Text()}

func localAudioVersion(path string) (string, error) {
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	for {
		audioVersions.Lock()
		el := audioVersions.byPath[path]
		var held *audioVersion
		if el != nil {
			held = el.Value.(*audioVersion)
		}
		audioVersions.Unlock()

		same := held != nil && sameContent(info, held.info)

		audioVersions.Lock()
		current := audioVersions.byPath[path]
		if current != el || (current != nil && current.Value != held) {
			audioVersions.Unlock()
			continue
		}
		if same {
			audioVersions.recent.MoveToFront(el)
			audioVersions.Unlock()
			return held.key, nil
		}
		audioVersions.next++
		key := fmt.Sprintf("%q:%d:%d:%s:%d", path, info.Size(), info.ModTime().UnixNano(), audioVersions.instance, audioVersions.next)
		version := &audioVersion{path: path, info: info, key: key}
		if el != nil {
			el.Value = version
			audioVersions.recent.MoveToFront(el)
		} else {
			audioVersions.byPath[path] = audioVersions.recent.PushFront(version)
		}
		if audioVersions.recent.Len() > audioVersionLimit {
			oldest := audioVersions.recent.Back()
			delete(audioVersions.byPath, oldest.Value.(*audioVersion).path)
			audioVersions.recent.Remove(oldest)
		}
		audioVersions.Unlock()
		return key, nil
	}
}

func fetchAudio(ctx context.Context, audio *cache.Cache, sourceURL string, download func(context.Context) (string, error)) (string, error) {
	if audio == nil || sourceURL == "" {
		path, err := download(ctx)
		if err != nil {
			return "", err
		}
		defer os.Remove(path)
		return path, nil
	}
	return audio.Fetch(ctx, sourceURL, download)
}

type abandonableKey struct{}

// abandonable marks work nobody is listening to yet, which stops with ctx.
func abandonable(ctx context.Context) context.Context {
	return context.WithValue(ctx, abandonableKey{}, true)
}

// extraction bounds the making of a file others may be waiting for: it outlives
// the request that asked for it, unless that was only ahead of time.
func extraction(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Value(abandonableKey{}) == nil {
		ctx = context.WithoutCancel(ctx)
	}
	return context.WithTimeout(ctx, extractionTimeout)
}

func segmentFile(ctx context.Context, audio *cache.Cache, sourceURL, input string, start, end float64) (string, func(), error) {
	produce := func(ctx context.Context) (string, error) {
		src := input
		if isRemote(input) {
			prefix, err := downloadPrefix(ctx, input, end)
			if err != nil {
				return "", err
			}
			defer os.Remove(prefix)
			src = prefix
		}
		tmp, err := os.CreateTemp("", "segment-*.mp3")
		if err != nil {
			return "", err
		}
		path := tmp.Name()
		_ = tmp.Close()
		if err := ffmpeg.SaveSegment(ctx, src, start, end, path); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}

	work, cancel := extraction(ctx)
	defer cancel()

	if audio == nil {
		path, err := produce(work)
		return path, func() { _ = os.Remove(path) }, err
	}
	path, err := audio.Fetch(work, segmentKey(sourceURL, start, end), produce)
	return path, func() {}, err
}

func segmentKey(sourceURL string, start, end float64) string {
	return fmt.Sprintf("%s#segment:%g-%g", sourceURL, start, end)
}

func isRemote(input string) bool {
	return strings.HasPrefix(input, "http://") || strings.HasPrefix(input, "https://")
}

func serveSegment(ctx context.Context, e *core.RequestEvent, audio *cache.Cache, sourceURL, input string, start, end float64) error {
	path, cleanup, err := segmentFile(ctx, audio, sourceURL, input, start, end)
	if err != nil {
		return fmt.Errorf("cutting the track out of the source: %w", err)
	}
	defer cleanup()

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cutting the track out of the source: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("cutting the track out of the source: %w", err)
	}
	e.Response.Header().Set("Content-Type", "audio/mpeg")
	http.ServeContent(e.Response, e.Request, filepath.Base(path), info.ModTime(), f)
	return nil
}

func serveTranscode(ctx context.Context, e *core.RequestEvent, audio *cache.Cache, sourceURL, input, format string, norm *normalization) error {
	path, cleanup, err := transcodeFile(ctx, audio, sourceURL, input, format, norm)
	if err != nil {
		return fmt.Errorf("converting the track: %w", err)
	}
	defer cleanup()

	f, err := os.Open(path)
	if err != nil {
		return e.InternalServerError("transcode", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return e.InternalServerError("transcode", err)
	}
	if spec, ok := ffmpeg.FormatFor(format); ok {
		e.Response.Header().Set("Content-Type", spec.MimeType)
	}
	http.ServeContent(e.Response, e.Request, filepath.Base(path), info.ModTime(), f)
	return nil
}

var saveTranscode = ffmpeg.SaveTranscode

var saveTranscodeGain = ffmpeg.SaveTranscodeGain

func transcodeFile(ctx context.Context, audio *cache.Cache, sourceURL, input, format string, norm *normalization) (string, func(), error) {
	produce := func(ctx context.Context, key string) (string, error) {
		src := input
		if isRemote(input) {
			full, err := downloadPrefix(ctx, input, 0)
			if err != nil {
				return "", err
			}
			defer os.Remove(full)
			src = full
		}
		tmp, err := os.CreateTemp("", "transcode-*"+ffmpeg.Extension(format))
		if err != nil {
			return "", err
		}
		path := tmp.Name()
		_ = tmp.Close()
		save := saveTranscode
		if norm != nil {
			gain, err := norm.gain(ctx, src)
			if err != nil {
				_ = os.Remove(path)
				return "", err
			}
			save = func(ctx context.Context, src, format, path string) error {
				return saveTranscodeGain(ctx, src, format, path, gain)
			}
		}
		if err := save(ctx, src, format, path); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			_ = os.Remove(path)
			return "", errors.New("transcode produced no audio")
		}
		// The decoder opens the path on its own, so only a version unchanged since it finished vouches for the key.
		if key != "" {
			if current, err := transcodeKey(sourceURL, input, format); err != nil || current+norm.key() != key {
				_ = os.Remove(path)
				if err == nil {
					err = errInputChanged
				}
				return "", err
			}
		}
		return path, nil
	}

	work, cancel := extraction(ctx)
	defer cancel()

	// Audio that could not be measured is served at its own level, under the
	// plain key, so that the normalized one is still made once it can be.
	plain := func(err error) (string, func(), error) {
		slog.Warn("a track is served without being normalized", "error", err)
		return transcodeFile(ctx, audio, sourceURL, input, format, nil)
	}

	if audio == nil {
		path, err := produce(work, "")
		if errors.Is(err, errUnmeasured) {
			return plain(err)
		}
		return path, func() { _ = os.Remove(path) }, err
	}
	for range inputAttempts {
		key, err := transcodeKey(sourceURL, input, format)
		if err != nil {
			return "", func() {}, err
		}
		key += norm.key()
		path, err := audio.Fetch(work, key, func(ctx context.Context) (string, error) { return produce(ctx, key) })
		if errors.Is(err, errInputChanged) {
			continue
		}
		if errors.Is(err, errUnmeasured) {
			return plain(err)
		}
		return path, func() {}, err
	}
	return "", func() {}, errInputChanged
}

const transcodeRecipe = 2

func transcodeKey(sourceURL, input, format string) (string, error) {
	key := fmt.Sprintf("%s#transcode%d:%s", sourceURL, transcodeRecipe, format)
	if isRemote(input) {
		return key, nil
	}
	version, err := localAudioVersion(input)
	if err != nil {
		return "", err
	}
	return key + "#input:" + version, nil
}

var mimeTypes = map[string]string{
	"mp3":  "audio/mpeg",
	"flac": "audio/flac",
	"wav":  "audio/wav",
	"m4a":  "audio/mp4",
	"aiff": "audio/aiff",
	"aif":  "audio/aiff",
}

// MimeFor returns the MIME type a format is served as, empty when unknown.
func MimeFor(format string) string {
	return mimeTypes[strings.ToLower(strings.TrimPrefix(format, "."))]
}

// LocalFormat reports the container a track's own file is in, empty when the track has no file
// and has to be fetched from its source.
func LocalFormat(app core.App, track *core.Record) string {
	input := localFile(app, track, localRoots(app))
	if input == "" {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(input), "."))
}

// LocalAudio reads what a track's own file actually holds.
func LocalAudio(ctx context.Context, app core.App, track *core.Record) (ffmpeg.Audio, error) {
	input := localFile(app, track, localRoots(app))
	if input == "" {
		return ffmpeg.Audio{}, errors.New("track has no local file")
	}
	return ffmpeg.ProbeAudio(ctx, input)
}

func sameFormat(input, format string) bool {
	if input == "" || isRemote(input) {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(filepath.Ext(input), "."), format)
}

const prefixChunk = 4 << 20
const probeRetryDelay = 25 * time.Millisecond

var probeDuration = ffmpeg.ProbeDuration
var probeAdmissionTimeout = 10 * time.Second

const extractionTimeout = 5 * time.Minute

func downloadPrefix(ctx context.Context, url string, seconds float64) (string, error) {
	f, err := os.CreateTemp("", "source-*.bin")
	if err != nil {
		return "", err
	}
	path := f.Name()
	defer f.Close()

	var total, need int64
	for offset := int64(0); ; offset += prefixChunk {
		if need > 0 && offset >= need {
			break
		}
		n, size, err := fetchRange(ctx, url, offset, prefixChunk, f)
		if err != nil {
			_ = os.Remove(path)
			return "", err
		}
		if size > 0 {
			total = size
		}
		if n == 0 || (total > 0 && offset+n >= total) {
			break
		}
		if need == 0 && total > 0 {
			if seconds <= 0 {
				need = total
				continue
			}
			var duration float64
			duration, err = probeDuration(ctx, path)
			if errors.Is(err, ffmpeg.ErrProbesBusy) {
				retryCtx, cancelRetry := context.WithTimeout(ctx, probeAdmissionTimeout)
				for errors.Is(err, ffmpeg.ErrProbesBusy) && retryCtx.Err() == nil {
					timer := time.NewTimer(probeRetryDelay)
					select {
					case <-retryCtx.Done():
						if !timer.Stop() {
							select {
							case <-timer.C:
							default:
							}
						}
					case <-timer.C:
						if retryCtx.Err() == nil {
							duration, err = probeDuration(ctx, path)
						}
					}
				}
				cancelRetry()
				if ctx.Err() != nil {
					_ = os.Remove(path)
					return "", ctx.Err()
				}
			}
			if err != nil || duration <= 0 {
				need = total // cannot tell; take everything
				continue
			}
			need = int64(float64(total)*(seconds/duration)*1.1) + prefixChunk
			if need > total {
				need = total
			}
		}
	}
	return path, nil
}

func fetchRange(ctx context.Context, url string, offset, length int64, w io.Writer) (int64, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
	resp, err := sourceClient.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if turnedDown(resp.StatusCode) {
		return 0, 0, refusal{status: resp.StatusCode}
	}
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("range request: unexpected status %d", resp.StatusCode)
	}
	n, err := io.Copy(w, resp.Body)
	if err != nil {
		return n, 0, err
	}
	var total int64
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if i := strings.LastIndex(cr, "/"); i >= 0 {
			total, _ = strconv.ParseInt(cr[i+1:], 10, 64)
		}
	}
	return n, total, nil
}

func localRoots(app core.App) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(path string) {
		if path == "" {
			return
		}
		clean := filepath.Clean(path)
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, clean)
	}

	add(pbx.EffectiveConfig(app, "", "local").String("path"))
	for _, mf := range providers.Manifests() {
		add(pbx.EffectiveConfig(app, "", mf.ID).String("downloadPath"))
	}
	return roots
}

// localLookupCache lives for one library check; later checks see renames and
// metadata changes rather than reusing a process-wide snapshot.
type localLookupCache struct {
	albums  map[string]*core.Record
	artists map[string]string
}

func localFile(app core.App, track *core.Record, roots []string) string {
	return localFileCached(app, track, roots, nil)
}

func localFileCached(app core.App, track *core.Record, roots []string, cache *localLookupCache) string {
	path, _ := lookupLocalFile(app, track, roots, cache, false)
	return path
}

type foundFile struct {
	path, root string
	entry      string
	link       bool
}

// Sidecars (lyrics, artwork) share the audio's name, and yt-dlp may deliver a bare container.
func isTrackFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return audioExts[ext] || ext == ".webm" || ext == ".weba" || ext == ".mka" || ext == ".mp4"
}

func titleOfFile(name string) (string, bool) {
	_, title, ok := strings.Cut(strings.TrimSuffix(name, filepath.Ext(name)), " - ")
	return title, ok
}

type playable struct {
	name, title string
	link        bool
}

func asPlayable(name string) (playable, bool) {
	title, ok := titleOfFile(name)
	return playable{name: name, title: title}, ok && isTrackFile(name)
}

// statPlayable is replaceable so a test can see which entries a lookup looks into.
var statPlayable = os.Stat

// Only relevant entries are looked into, so an unreadable stray cannot hide the wanted one; the first such error returns beside the files.
func playableFiles(dir string, relevant, stop func(playable) bool) ([]playable, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var files []playable
	var inspectErr error
	for _, entry := range entries {
		file, ok := asPlayable(entry.Name())
		if !ok || !(entry.Type().IsRegular() || entry.Type()&fs.ModeSymlink != 0) || !relevant(file) {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err := statPlayable(filepath.Join(dir, entry.Name()))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				if inspectErr == nil {
					inspectErr = err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			file.link = true
		}
		files = append(files, file)
		if stop != nil && stop(file) {
			break
		}
	}

	return files, inspectErr
}

func playTitle(title string) string {
	return sanitizeFilename(title)
}

func (f playable) matches(want string) bool {
	return f.title == want
}

func playbackDir(root, artist, albumDir string) string {
	return filepath.Join(root, sanitizeFilename(artist), albumDir)
}

// dir is physical so that folders reached through a symlink collide.
type playKey struct{ dir, title string }

func trackKeys(roots []string, artist, albumDir, title string) []playKey {
	var keys []playKey
	for _, root := range roots {
		if root == "" {
			continue
		}
		key := playKey{dir: physicalPath(playbackDir(root, artist, albumDir)), title: playTitle(title)}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}

	return keys
}

func (f playable) key(dir string) playKey {
	return playKey{dir: physicalPath(dir), title: f.title}
}

func lookupLocalFile(app core.App, track *core.Record, roots []string, cache *localLookupCache, unique bool) (string, error) {
	mode := lookupPlay
	if unique {
		mode = lookupMove
	}
	found, err := findLocalFile(app, track, roots, cache, mode)
	return found.path, err
}

// What a lookup tolerates: playback takes the first match, publishing inspects every exact one, moves also refuse a title-suffix match.
type lookupMode int

const (
	lookupPlay lookupMode = iota
	lookupExact
	lookupMove
)

func findLocalFile(app core.App, track *core.Record, roots []string, cache *localLookupCache, mode lookupMode) (foundFile, error) {
	unique := mode != lookupPlay
	if origin := track.GetString("origin"); strings.HasPrefix(origin, "file://") {
		path := strings.TrimPrefix(origin, "file://")
		var inspectErr error
		for _, root := range roots {
			p, ok, err := containedPath(root, path)
			if err != nil {
				if inspectErr == nil {
					inspectErr = err
				}
				continue
			}
			if !ok {
				continue
			}
			switch exists, err := regularFile(path); {
			case exists:
				return foundFile{path: p, root: physicalPath(root)}, nil
			case err != nil && inspectErr == nil:
				inspectErr = err
			}
		}
		return foundFile{}, inspectErr
	}

	if len(roots) == 0 {
		return foundFile{}, nil
	}

	albumID := track.GetString("album")
	var album *core.Record
	if cache != nil {
		album = cache.albums[albumID]
	}
	if album == nil {
		var err error
		album, err = app.FindRecordById("albums", albumID)
		if err != nil {
			return foundFile{}, err
		}
		if cache != nil {
			if cache.albums == nil {
				cache.albums = make(map[string]*core.Record)
			}
			cache.albums[albumID] = album
		}
	}

	var artists map[string]string
	if cache != nil {
		if cache.artists == nil {
			cache.artists = make(map[string]string)
		}
		artists = cache.artists
	}
	artist := artistNameCached(app, track, album, artists)

	title := playTitle(track.GetString("title"))
	var found foundFile
	var suffixMatch string
	var inspectErr error
	for _, root := range roots {
		if root == "" {
			continue
		}

		dir := playbackDir(root, artist, AlbumDirectoryName(album))
		type checkedPath struct {
			path string
			ok   bool
			err  error
		}
		checkedPaths := map[string]checkedPath{}
		files, err := playableFiles(dir, func(f playable) bool {
			return f.matches(title) || (mode == lookupMove && strings.HasSuffix(f.title, " - "+title))
		}, func(f playable) bool {
			if unique || !f.matches(title) {
				return false
			}
			p, ok, err := containedPath(root, filepath.Join(dir, f.name))
			checkedPaths[f.name] = checkedPath{path: p, ok: ok, err: err}
			return ok
		})
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			if unique {
				return foundFile{}, err
			}
			if inspectErr == nil {
				inspectErr = err
			}
		}

		for _, file := range files {
			if !file.matches(title) {
				if mode == lookupMove && strings.HasSuffix(file.title, " - "+title) {
					suffixMatch = filepath.Join(dir, file.name)
				}
				continue
			}
			p, ok, err := checkedPaths[file.name].path, checkedPaths[file.name].ok, checkedPaths[file.name].err
			if unique {
				p, ok, err = containedPath(root, filepath.Join(dir, file.name))
			}
			if err != nil {
				if unique {
					return foundFile{}, err
				}
				if inspectErr == nil {
					inspectErr = err
				}
				continue
			}
			if ok {
				if !unique {
					return foundFile{path: p, root: physicalPath(root), entry: filepath.Join(dir, file.name), link: file.link}, nil
				}
				if found.path != "" && found.path != p {
					return foundFile{}, fmt.Errorf("%w for track %s: %s and %s", errAmbiguousDownloadedFile, track.Id, found.path, p)
				}
				found = foundFile{path: p, root: physicalPath(root), entry: filepath.Join(dir, file.name), link: file.link || (found.path == p && found.link)}
			}
		}
	}
	if found.path == "" && inspectErr != nil {
		return foundFile{}, inspectErr
	}
	if found.path == "" && suffixMatch != "" {
		return foundFile{}, fmt.Errorf("%w for track %s: %s matches only a title suffix", errAmbiguousDownloadedFile, track.Id, suffixMatch)
	}

	return found, nil
}

func withinRoot(root, p string) (string, bool) {
	abs, ok, _ := containedPath(root, p)
	return abs, ok
}

// The error says the answer is unknown, not that p is outside.
func containedPath(root, p string) (string, bool, error) {
	if root == "" || p == "" {
		return "", false, nil
	}
	abs, err := resolvePhysical(p)
	if err != nil {
		return "", false, err
	}
	base, err := resolvePhysical(root)
	if err != nil {
		return "", false, err
	}
	rel, err := filepath.Rel(base, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false, nil
	}
	return abs, true, nil
}

// regularFile tells a regular file from a missing path or anything else; any other failure to look is an error, not an absence.
func regularFile(p string) (bool, error) {
	info, err := os.Stat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

func proxyURL(e *core.RequestEvent, url string) error {
	if url == "" {
		return errors.New("the source gave no address for this track")
	}
	req, err := http.NewRequestWithContext(e.Request.Context(), http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("asking the source for the audio: %w", err)
	}
	if rng := e.Request.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := sourceClient.Do(req)
	if err != nil {
		return fmt.Errorf("asking the source for the audio: %w", err)
	}
	defer resp.Body.Close()
	// Read before writing: passing a refusal straight through would hand the
	// listener a 403 from the source and spend the one chance to ask again.
	if turnedDown(resp.StatusCode) {
		return refusal{status: resp.StatusCode}
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Accept-Ranges", "Content-Range"} {
		if v := resp.Header.Get(h); v != "" {
			e.Response.Header().Set(h, v)
		}
	}
	e.Response.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(e.Response, resp.Body)
	return nil
}
