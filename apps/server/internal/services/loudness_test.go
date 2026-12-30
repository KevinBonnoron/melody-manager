package services

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

func TestNormalizationGain(t *testing.T) {
	for _, tc := range []struct {
		name   string
		level  ffmpeg.Loudness
		target float64
		want   float64
	}{
		{"a loud master is turned down to the target", ffmpeg.Loudness{Integrated: -8, TruePeak: 0.5}, -14, -6},
		{"a quiet track with headroom is turned up to the target", ffmpeg.Loudness{Integrated: -20, TruePeak: -9}, -14, 6},
		{"a boost stops before the peak passes the ceiling", ffmpeg.Loudness{Integrated: -20, TruePeak: -4}, -14, 3},
		{"a track already peaking at the ceiling is not boosted", ffmpeg.Loudness{Integrated: -18, TruePeak: 0.3}, -14, 0},
		{"a boost is never larger than the limit", ffmpeg.Loudness{Integrated: -45, TruePeak: -35}, -14, maxBoost},
		{"a cut is never larger than the limit", ffmpeg.Loudness{Integrated: 20, TruePeak: 20}, -14, maxCut},
		{"a lower target turns everything down", ffmpeg.Loudness{Integrated: -14, TruePeak: -1}, -18, -4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizationGain(tc.level, tc.target); math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("NormalizationGain(%+v, %v) = %v, want %v", tc.level, tc.target, got, tc.want)
			}
		})
	}
}

func TestLoudnessTarget(t *testing.T) {
	for value, want := range map[float64]float64{0: DefaultLoudnessTarget, math.NaN(): DefaultLoudnessTarget, -18: -18, -11: -11, -60: minLoudnessTarget, 3: maxLoudnessTarget} {
		if got := LoudnessTarget(value); got != want {
			t.Errorf("LoudnessTarget(%v) = %v, want %v", value, got, want)
		}
	}
}

func loudnessApp(t *testing.T) (core.App, *core.Collection) {
	t.Helper()
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	tracks := core.NewBaseCollection("tracks")
	tracks.Fields.Add(
		&core.TextField{Name: "title"},
		&core.TextField{Name: "origin"},
		&core.TextField{Name: "availability"},
		&core.JSONField{Name: "metadata"},
		&core.NumberField{Name: "loudness"},
		&core.NumberField{Name: "loudnessPeak"},
		&core.AutodateField{Name: "created", OnCreate: true},
	)
	if err := app.Save(tracks); err != nil {
		t.Fatal(err)
	}
	return app, tracks
}

func saveTrack(t *testing.T, app core.App, tracks *core.Collection, fields map[string]any) *core.Record {
	t.Helper()
	record := core.NewRecord(tracks)
	for key, value := range fields {
		record.Set(key, value)
	}
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	return record
}

func listener(t *testing.T, app core.App) *core.Record {
	t.Helper()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	users.Fields.Add(&core.BoolField{Name: "normalizeLoudness"}, &core.NumberField{Name: "loudnessTarget"})
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}
	user := core.NewRecord(users)
	user.SetEmail("listener@example.com")
	user.SetPassword("1234567890")
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	return user
}

func TestNormalizationTargetFollowsTheAccount(t *testing.T) {
	app, _ := loudnessApp(t)
	user := listener(t, app)

	if _, on := NormalizationTarget(app, user.Id); on {
		t.Fatal("an account that never turned it on is evened out")
	}
	user.Set("normalizeLoudness", true)
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	if target, on := NormalizationTarget(app, user.Id); !on || target != DefaultLoudnessTarget {
		t.Fatalf("got %v, %v; want the default target", target, on)
	}
	user.Set("loudnessTarget", -18)
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	if target, _ := NormalizationTarget(app, user.Id); target != -18 {
		t.Fatalf("got target %v, want -18", target)
	}
	if _, on := NormalizationTarget(app, ""); on {
		t.Fatal("a stream without an account is evened out")
	}
}

func TestAnEditThatChangesTheAudioForgetsItsLoudness(t *testing.T) {
	app, tracks := loudnessApp(t)
	m := newLoudnessMeter(app, nil, nil)
	bindLoudnessHooks(app, m)
	track := saveTrack(t, app, tracks, map[string]any{
		"title":        "Song",
		"origin":       "https://example.com/a",
		"metadata":     map[string]any{"startTime": 10, "endTime": 200},
		"loudness":     -9.5,
		"loudnessPeak": 0.4,
	})

	reload := func() *core.Record {
		t.Helper()
		fresh, err := app.FindRecordById("tracks", track.Id)
		if err != nil {
			t.Fatal(err)
		}
		return fresh
	}

	renamed := reload()
	renamed.Set("title", "Renamed")
	if err := app.Save(renamed); err != nil {
		t.Fatal(err)
	}
	if level, ok := TrackLoudness(reload()); !ok || level.Integrated != -9.5 || level.TruePeak != 0.4 {
		t.Fatalf("a rename forgot the loudness: %+v, %v", level, ok)
	}

	recut := reload()
	recut.Set("metadata", map[string]any{"startTime": 12, "endTime": 200})
	if err := app.Save(recut); err != nil {
		t.Fatal(err)
	}
	if level, ok := TrackLoudness(reload()); ok {
		t.Fatalf("a recut kept the loudness of the old cut: %+v", level)
	}

	scanned := reload()
	scanned.Set("loudness", -12)
	if err := app.Save(scanned); err != nil {
		t.Fatal(err)
	}
	replaced := reload()
	replaced.Set("metadata", map[string]any{"startTime": 12, "endTime": 200, "measuredFrom": 1700000000})
	if err := app.Save(replaced); err != nil {
		t.Fatal(err)
	}
	if level, ok := TrackLoudness(reload()); ok {
		t.Fatalf("a file replaced at the same path kept the loudness of the old one: %+v", level)
	}

	measured := reload()
	measured.Set("loudness", -11)
	if err := app.Save(measured); err != nil {
		t.Fatal(err)
	}
	moved := reload()
	moved.Set("origin", "https://example.com/b")
	if err := app.Save(moved); err != nil {
		t.Fatal(err)
	}
	if level, ok := TrackLoudness(reload()); ok {
		t.Fatalf("a new origin kept the loudness of the old one: %+v", level)
	}
}

func TestTheMeterTakesWhatIsPlayedFirstAndSweepsTheFilesOnDisk(t *testing.T) {
	app, tracks := loudnessApp(t)
	onDisk := saveTrack(t, app, tracks, map[string]any{"title": "a", "availability": AvailabilityFile})
	saveTrack(t, app, tracks, map[string]any{"title": "b", "availability": AvailabilityFile, "loudness": -10})
	saveTrack(t, app, tracks, map[string]any{"title": "c", "availability": "stream"})
	broken := saveTrack(t, app, tracks, map[string]any{"title": "d", "availability": AvailabilityFile})

	m := newLoudnessMeter(app, nil, nil)
	m.sweep()
	if !slices.Contains(m.pending, onDisk.Id) || !slices.Contains(m.pending, broken.Id) || len(m.pending) != 2 {
		t.Fatalf("swept %v, want only the unmeasured files on disk", m.pending)
	}

	m.failed[broken.Id] = time.Now()
	m.queue("played", "user")
	m.queue("played", "user")

	var order []meterRequest
	for {
		r, ok := m.next()
		if !ok {
			break
		}
		order = append(order, r)
	}
	want := []meterRequest{{track: "played", user: "user"}, {track: onDisk.Id}}
	if !slices.Equal(order, want) {
		t.Fatalf("measured %v, want %v", order, want)
	}

	m.queue(broken.Id, "")
	if _, ok := m.next(); ok {
		t.Fatal("a track that just failed is measured again at once")
	}
}

func TestANormalizedTranscodeMeasuresAndAppliesTheGain(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "track.flac")
	if err := os.WriteFile(input, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}

	wasMeasure, wasGain, wasSave := measureLoudness, saveTranscodeGain, saveTranscode
	t.Cleanup(func() { measureLoudness, saveTranscodeGain, saveTranscode = wasMeasure, wasGain, wasSave })
	measured := 0
	measureLoudness = func(context.Context, string) (ffmpeg.Loudness, error) {
		measured++
		return ffmpeg.Loudness{Integrated: -8, TruePeak: 0.2}, nil
	}
	var gains []float64
	saveTranscodeGain = func(_ context.Context, src, _, out string, gain float64) error {
		gains = append(gains, gain)
		return os.WriteFile(out, []byte("normalized"), 0o644)
	}
	saveTranscode = func(_ context.Context, src, _, out string) error {
		return os.WriteFile(out, []byte("plain"), 0o644)
	}

	var stored []ffmpeg.Loudness
	norm := &normalization{target: -14, store: func(level ffmpeg.Loudness) { stored = append(stored, level) }}
	path, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", norm)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "normalized" {
		t.Fatalf("served %q", data)
	}
	if len(gains) != 1 || gains[0] != -6 {
		t.Fatalf("gains %v, want one of -6 dB", gains)
	}
	if measured != 1 || len(stored) != 1 || stored[0].Integrated != -8 {
		t.Fatalf("measured %d times, stored %v", measured, stored)
	}

	plain, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(plain); string(data) != "plain" || plain == path {
		t.Fatalf("a plain transcode got the normalized one: %q", data)
	}

	known := ffmpeg.Loudness{Integrated: -20, TruePeak: -10}
	quieter := &normalization{target: -18, level: &known}
	if _, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", quieter); err != nil {
		t.Fatal(err)
	}
	if measured != 1 || len(gains) != 2 || gains[1] != 2 {
		t.Fatalf("a known loudness was measured again (%d) or gave gains %v", measured, gains)
	}
}

func TestAFailedMeasurementIsNotKeptAsTheNormalizedVersion(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "track.flac")
	if err := os.WriteFile(input, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	wasMeasure, wasGain, wasSave := measureLoudness, saveTranscodeGain, saveTranscode
	t.Cleanup(func() { measureLoudness, saveTranscodeGain, saveTranscode = wasMeasure, wasGain, wasSave })
	measureLoudness = func(context.Context, string) (ffmpeg.Loudness, error) {
		return ffmpeg.Loudness{}, errors.New("no audio")
	}
	saveTranscodeGain = func(_ context.Context, _, _, out string, _ float64) error {
		return os.WriteFile(out, []byte("normalized"), 0o644)
	}
	saveTranscode = func(_ context.Context, _, _, out string) error {
		return os.WriteFile(out, []byte("plain"), 0o644)
	}
	served := func(norm *normalization) string {
		t.Helper()
		path, cleanup, err := transcodeFile(context.Background(), audio, "source", input, "mp3", norm)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	unmeasured := &normalization{target: -14, store: func(ffmpeg.Loudness) { t.Fatal("a failed measurement was kept") }}
	if got := served(unmeasured); got != "plain" {
		t.Fatalf("served %q while the level is unknown, want the track as it is", got)
	}
	if got := served(&normalization{target: -14, level: &ffmpeg.Loudness{Integrated: -8}}); got != "normalized" {
		t.Fatalf("served %q once the level is known", got)
	}
}

// measuredFixture is a library whose tracks have files and can hold a loudness.
func measuredFixture(t *testing.T) (*regroupFixture, *core.Record) {
	t.Helper()
	f := newRegroupFixture(t)
	tracks, err := f.app.FindCollectionByNameOrId("tracks")
	if err != nil {
		t.Fatal(err)
	}
	tracks.Fields.Add(&core.NumberField{Name: "loudness"}, &core.NumberField{Name: "loudnessPeak"})
	if err := f.app.Save(tracks); err != nil {
		t.Fatal(err)
	}
	return f, f.track(f.album("Album"), "Song", nil)
}

func measureWith(t *testing.T, measure func(input string) ffmpeg.Loudness) {
	t.Helper()
	was := measureLoudness
	t.Cleanup(func() { measureLoudness = was })
	measureLoudness = func(_ context.Context, input string) (ffmpeg.Loudness, error) {
		return measure(input), nil
	}
}

func loudnessOf(t *testing.T, app core.App, trackID string) float64 {
	t.Helper()
	track, err := app.FindRecordById("tracks", trackID)
	if err != nil {
		t.Fatal(err)
	}
	return track.GetFloat("loudness")
}

func TestAudioReplacedWhileItIsMeasuredIsMeasuredAgain(t *testing.T) {
	for name, replace := range map[string]func(t *testing.T, app core.App, trackID, input string){
		"other bounds": func(t *testing.T, app core.App, trackID, _ string) {
			track, err := app.FindRecordById("tracks", trackID)
			if err != nil {
				t.Fatal(err)
			}
			track.Set("metadata", map[string]any{"cutStart": 5, "cutEnd": 60})
			if err := app.Save(track); err != nil {
				t.Fatal(err)
			}
		},
		"another file at the same path": func(t *testing.T, _ core.App, _, input string) {
			if err := os.WriteFile(input, []byte("a longer recording"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, track := measuredFixture(t)
			runs := 0
			measureWith(t, func(input string) ffmpeg.Loudness {
				runs++
				if runs == 1 {
					replace(t, f.app, track.Id, input)
					return ffmpeg.Loudness{Integrated: -23.7}
				}
				return ffmpeg.Loudness{Integrated: -37.7}
			})

			if err := measureTrack(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, ""); err != nil {
				t.Fatal(err)
			}
			if got := loudnessOf(t, f.app, track.Id); got != -37.7 {
				t.Fatalf("kept %v, want the level of the audio now played", got)
			}
		})
	}
}

func TestAStreamKeepsNoLevelForAudioTheTrackNoLongerPlays(t *testing.T) {
	f, track := measuredFixture(t)
	norm := streamNormalization(f.app, track, "-14")

	fresh, err := f.app.FindRecordById("tracks", track.Id)
	if err != nil {
		t.Fatal(err)
	}
	origin := fresh.GetString("origin")
	fresh.Set("origin", "https://example.com/other")
	if err := f.app.Save(fresh); err != nil {
		t.Fatal(err)
	}
	norm.store(ffmpeg.Loudness{Integrated: -9})
	if got := loudnessOf(t, f.app, track.Id); got != 0 {
		t.Fatalf("kept %v for a track that moved to another origin", got)
	}

	fresh.Set("origin", origin)
	if err := f.app.Save(fresh); err != nil {
		t.Fatal(err)
	}
	norm.store(ffmpeg.Loudness{Integrated: -9})
	if got := loudnessOf(t, f.app, track.Id); got != -9 {
		t.Fatalf("got %v, want the level measured on the audio it plays", got)
	}
}

func TestNothingIsMeasuredUntilAnAccountWantsIt(t *testing.T) {
	app, tracks := loudnessApp(t)
	user := listener(t, app)
	m := newLoudnessMeter(app, nil, nil)
	bindLoudnessHooks(app, m)
	saveTrack(t, app, tracks, map[string]any{"title": "a", "availability": AvailabilityFile})
	m.queue("played", user.Id)
	select {
	case <-m.wake:
	default:
	}

	if m.step(context.Background()) || len(m.failed) != 0 {
		t.Fatal("a track was measured while no account wants playback evened out")
	}

	user.Set("normalizeLoudness", true)
	if err := app.Save(user); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.wake:
	default:
		t.Fatal("turning it on did not wake the meter")
	}
	m.reg = providers.NewRegistry()
	if !m.step(context.Background()) || len(m.failed) != 1 {
		t.Fatal("turning it on did not sweep the library")
	}
}
