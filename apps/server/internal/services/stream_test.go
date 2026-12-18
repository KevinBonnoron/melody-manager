package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
	"github.com/pocketbase/pocketbase/core"
)

func physicalFixture(t *testing.T, path string) string {
	t.Helper()
	resolved, err := resolvePhysical(path)
	if err != nil {
		t.Fatalf("resolve fixture %q: %v", path, err)
	}
	return resolved
}

// A track record carries an operator-supplied path, so anything outside the configured music
// directory must not resolve to a servable file.
func TestWithinRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	nested := filepath.Join(root, "artist", "album")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(nested, "track.mp3")
	if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, ok := withinRoot(root, inside); !ok {
		t.Errorf("withinRoot(root, %q) = false, want true", inside)
	}
	for _, p := range []string{
		secret,
		filepath.Join(root, "..", filepath.Base(outside), "secret"),
		"/etc/shadow",
		"",
	} {
		if _, ok := withinRoot(root, p); ok {
			t.Errorf("withinRoot(root, %q) = true, want false", p)
		}
	}

	if _, ok := withinRoot("", inside); ok {
		t.Error(`withinRoot("", inside) = true, want false`)
	}
}

// Track records carry an operator-supplied absolute path, so the guard that keeps playback
// inside the configured directories is the one worth pinning.
func TestWithinRootAcceptsAnyConfiguredRoot(t *testing.T) {
	music := t.TempDir()
	downloads := t.TempDir()
	elsewhere := t.TempDir()

	inDownloads := filepath.Join(downloads, "track.mp3")
	if err := os.WriteFile(inDownloads, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(elsewhere, "track.mp3")
	if err := os.WriteFile(stray, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !resolvesUnderAnyRoot(inDownloads, []string{music, downloads}) {
		t.Error("a file under the download path was rejected")
	}
	if resolvesUnderAnyRoot(stray, []string{music, downloads}) {
		t.Error("a file outside every configured root was accepted")
	}
}

func TestWithinRootRejectsPathsOutside(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "track.mp3")
	if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !resolvesUnderAnyRoot(inside, []string{root}) {
		t.Error("a file inside the configured root was rejected")
	}
	if resolvesUnderAnyRoot("/etc/shadow", []string{root}) {
		t.Error("/etc/shadow was accepted")
	}
	if resolvesUnderAnyRoot(filepath.Join(root, "..", "..", "etc", "shadow"), []string{root}) {
		t.Error("a traversal out of the root was accepted")
	}
}

func resolvesUnderAnyRoot(path string, roots []string) bool {
	for _, root := range roots {
		if p, ok := withinRoot(root, path); ok {
			if found, _ := regularFile(p); found {
				return true
			}
		}
	}
	return false
}

func TestLocalFileSeparatesSameNamedVideoAlbums(t *testing.T) {
	f := newRegroupFixture(t)
	first := f.album("Same name")
	second := f.album("Same name")
	first.Set("videoOrigin", "https://example.com/first")
	second.Set("videoOrigin", "https://example.com/second")
	f.save(first)
	f.save(second)
	collection, err := f.app.FindCollectionByNameOrId("tracks")
	if err != nil {
		t.Fatal(err)
	}
	makeTrack := func(album *core.Record) *core.Record {
		track := core.NewRecord(collection)
		track.Set("title", "Same track")
		track.Set("album", album.Id)
		track.Set("artists", []string{f.artist.Id})
		return f.save(track)
	}
	firstTrack, secondTrack := makeTrack(first), makeTrack(second)
	firstPath := filepath.Join(f.root, "Channel", AlbumDirectoryName(first), "01 - Same track.m4a")
	writeFile(t, firstPath)
	if got := localFile(f.app, firstTrack, []string{f.root}); got != firstPath {
		t.Fatalf("first track resolved to %q, want %q", got, firstPath)
	}
	if got := localFile(f.app, secondTrack, []string{f.root}); got != "" {
		t.Fatalf("second track resolved to another album's file: %q", got)
	}
	secondPath := filepath.Join(f.root, "Channel", AlbumDirectoryName(second), "01 - Same track.m4a")
	writeFile(t, secondPath)
	if got := localFile(f.app, secondTrack, []string{f.root}); got != secondPath {
		t.Fatalf("second track resolved to %q, want %q", got, secondPath)
	}
}

func TestSameFormat(t *testing.T) {
	cases := []struct {
		input  string
		format string
		want   bool
	}{
		{"/music/a/b/track.mp3", "mp3", true},
		{"/music/a/b/track.MP3", "mp3", true},
		{"/music/a/b/track.flac", "mp3", false},
		{"https://example.com/audio.mp3", "mp3", false},
		{"", "mp3", false},
	}
	for _, c := range cases {
		if got := sameFormat(c.input, c.format); got != c.want {
			t.Errorf("sameFormat(%q, %q) = %v, want %v", c.input, c.format, got, c.want)
		}
	}
}

func TestMimeFor(t *testing.T) {
	cases := map[string]string{
		"flac": "audio/flac",
		".mp3": "audio/mpeg",
		"WAV":  "audio/wav",
		"m4a":  "audio/mp4",
		"ogg":  "",
		"opus": "",
		"":     "",
	}
	for format, want := range cases {
		if got := MimeFor(format); got != want {
			t.Errorf("MimeFor(%q) = %q, want %q", format, got, want)
		}
	}
}

func TestTranscodeCacheUsesTheCapturedFileVersion(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "track.wav")
	if err := os.WriteFile(input, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	wasSaveTranscode := saveTranscode
	started := make(chan struct{})
	release := make(chan struct{})
	converted := make(chan string, 3)
	var startOnce, releaseOnce sync.Once
	releaseOld := func() { releaseOnce.Do(func() { close(release) }) }
	const testWait = 2 * time.Second
	var callers sync.WaitGroup
	t.Cleanup(func() {
		releaseOld()
		done := make(chan struct{})
		go func() {
			callers.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(testWait):
			t.Error("transcode callers did not exit")
		}
		saveTranscode = wasSaveTranscode
	})
	saveTranscode = func(ctx context.Context, src, _ string, out string) error {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		converted <- string(data)
		if string(data) == "old" {
			startOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return os.WriteFile(out, data, 0o644)
	}

	type transcodeResult struct {
		path string
		err  error
	}
	first := make(chan transcodeResult, 1)
	callers.Add(1)
	go func() {
		defer callers.Done()
		path, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", nil)
		first <- transcodeResult{path: path, err: err}
	}()
	select {
	case <-started:
	case got := <-first:
		t.Fatalf("the original transcode returned before starting: %q, %v", got.path, got.err)
	case <-time.After(testWait):
		t.Fatal("the original transcode did not start")
	}

	originalInfo, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(input), "replacement.wav")
	if err := os.WriteFile(replacement, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, originalInfo.ModTime(), originalInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, input); err != nil {
		t.Fatal(err)
	}
	second := make(chan transcodeResult, 1)
	callers.Add(1)
	go func() {
		defer callers.Done()
		path, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", nil)
		second <- transcodeResult{path: path, err: err}
	}()

	var newer transcodeResult
	select {
	case newer = <-second:
	case <-time.After(testWait):
		releaseOld()
		select {
		case <-first:
		case <-time.After(testWait):
			t.Error("the original transcode did not exit")
		}
		select {
		case <-second:
		case <-time.After(testWait):
			t.Error("the replacement transcode did not exit")
		}
		t.Fatal("the replacement transcode waited for work on the old file")
	}
	if newer.err != nil {
		t.Fatal(newer.err)
	}
	if data, err := os.ReadFile(newer.path); err != nil || string(data) != "new" {
		t.Fatalf("replacement transcode contains %q, %v", data, err)
	}

	releaseOld()
	var original transcodeResult
	select {
	case original = <-first:
	case <-time.After(testWait):
		t.Fatal("the original transcode did not finish")
	}
	if original.err != nil {
		t.Fatal(original.err)
	}
	if data, err := os.ReadFile(original.path); err != nil || string(data) != "new" || original.path != newer.path {
		t.Fatalf("original transcode contains %q, %v at %q, want the replacement's %q", data, err, original.path, newer.path)
	}

	unchanged, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged != newer.path {
		t.Fatalf("unchanged input produced %q, want cached %q", unchanged, newer.path)
	}
	if got := len(converted); got != 2 {
		t.Fatalf("%d transcodes ran, want one for each file version", got)
	}
}

func TestTrackPeaksUsesTheCapturedFileVersionForCacheAndSingleflight(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	input := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.WriteFile(input, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	wasExtractPeaks := extractPeaks
	started := make(chan struct{})
	release := make(chan struct{})
	extracted := make(chan int, 3)
	var startOnce, releaseOnce sync.Once
	releaseOld := func() { releaseOnce.Do(func() { close(release) }) }
	const testWait = 2 * time.Second
	var callers sync.WaitGroup
	t.Cleanup(func() {
		releaseOld()
		done := make(chan struct{})
		go func() {
			callers.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(testWait):
			t.Error("peak callers did not exit")
		}
		extractPeaks = wasExtractPeaks
	})
	extractPeaks = func(ctx context.Context, path string, _ int) ([]float64, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if len(data) != 1 {
			return nil, fmt.Errorf("unexpected audio %q", data)
		}
		extracted <- int(data[0])
		if data[0] == 'x' {
			startOnce.Do(func() { close(started) })
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return []float64{float64(data[0])}, nil
	}

	type peaksResult struct {
		peaks []float64
		err   error
	}
	first := make(chan peaksResult, 1)
	callers.Add(1)
	go func() {
		defer callers.Done()
		peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
		first <- peaksResult{peaks: peaks, err: err}
	}()
	select {
	case <-started:
	case got := <-first:
		t.Fatalf("peak extraction returned before starting: %v, %v", got.peaks, got.err)
	case <-time.After(testWait):
		t.Fatal("peak extraction for the original file did not start")
	}

	originalInfo, err := os.Stat(input)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(input), "replacement.m4a")
	if err := os.WriteFile(replacement, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, originalInfo.ModTime(), originalInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, input); err != nil {
		t.Fatal(err)
	}
	second := make(chan peaksResult, 1)
	callers.Add(1)
	go func() {
		defer callers.Done()
		peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
		second <- peaksResult{peaks: peaks, err: err}
	}()

	var newer peaksResult
	select {
	case newer = <-second:
	case <-time.After(testWait):
		releaseOld()
		select {
		case <-first:
		case <-time.After(testWait):
			t.Error("the original peak extraction did not exit")
		}
		select {
		case <-second:
		case <-time.After(testWait):
			t.Error("the replacement peak extraction did not exit")
		}
		t.Fatal("replacement peaks waited for work on the old file")
	}
	if newer.err != nil || len(newer.peaks) != 1 || newer.peaks[0] != 'y' {
		t.Fatalf("replacement peaks = %v, %v", newer.peaks, newer.err)
	}

	releaseOld()
	select {
	case original := <-first:
		if original.err != nil || len(original.peaks) != 1 || original.peaks[0] != 'y' {
			t.Fatalf("original peaks = %v, %v", original.peaks, original.err)
		}
	case <-time.After(testWait):
		t.Fatal("the original peak extraction did not finish")
	}

	unchanged, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
	if err != nil || len(unchanged) != 1 || unchanged[0] != 'y' {
		t.Fatalf("unchanged peaks = %v, %v", unchanged, err)
	}
	if got := len(extracted); got != 2 {
		t.Fatalf("%d peak extractions ran, want one for each file version", got)
	}
}

func TestTranscodeDoesNotCacheTheOutputOfAFileReplacedBeforeTheDecoderOpensIt(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "track.wav")
	if err := os.WriteFile(input, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldKey, err := transcodeKey("source", input, "mp3")
	if err != nil {
		t.Fatal(err)
	}

	wasSaveTranscode := saveTranscode
	t.Cleanup(func() { saveTranscode = wasSaveTranscode })
	calls := 0
	saveTranscode = func(_ context.Context, src, _ string, out string) error {
		calls++
		if calls == 1 {
			info, err := os.Stat(src)
			if err != nil {
				return err
			}
			replacement := filepath.Join(filepath.Dir(src), "replacement.wav")
			if err := os.WriteFile(replacement, []byte("new"), 0o644); err != nil {
				return err
			}
			if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
				return err
			}
			if err := os.Rename(replacement, src); err != nil {
				return err
			}
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	}

	path, _, err := transcodeFile(context.Background(), audio, "source", input, "mp3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
		t.Fatalf("transcode contains %q, %v, want the replacement's audio", data, err)
	}
	if calls != 2 {
		t.Fatalf("%d transcodes ran, want the discarded one and a retry", calls)
	}
	errMiss := errors.New("nothing cached")
	if got, err := audio.Fetch(context.Background(), oldKey, func(context.Context) (string, error) { return "", errMiss }); !errors.Is(err, errMiss) {
		t.Fatalf("the replaced file's version holds %q, want nothing", got)
	}
}

func TestTrackPeaksDoNotCacheTheOutputOfAFileReplacedBeforeTheDecoderOpensIt(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	input := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.WriteFile(input, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldKey, err := peaksKey(track.Id, track.GetString("origin"), physicalFixture(t, input), domain.TrackMetadata{})
	if err != nil {
		t.Fatal(err)
	}

	wasExtractPeaks := extractPeaks
	t.Cleanup(func() { extractPeaks = wasExtractPeaks })
	calls := 0
	extractPeaks = func(_ context.Context, path string, _ int) ([]float64, error) {
		calls++
		if calls == 1 {
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			replacement := filepath.Join(filepath.Dir(path), "replacement.m4a")
			if err := os.WriteFile(replacement, []byte("y"), 0o644); err != nil {
				return nil, err
			}
			if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
				return nil, err
			}
			if err := os.Rename(replacement, path); err != nil {
				return nil, err
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return []float64{float64(data[0])}, nil
	}

	peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
	if err != nil || len(peaks) != 1 || peaks[0] != 'y' {
		t.Fatalf("peaks = %v, %v, want the replacement's", peaks, err)
	}
	if calls != 2 {
		t.Fatalf("%d extractions ran, want the discarded one and a retry", calls)
	}
	if stale, ok := peaksCache.Get(oldKey); ok {
		t.Fatalf("the replaced file's version holds %v", stale)
	}
}

type stalledValidation struct {
	entered chan struct{}
	started atomic.Int32
	release chan struct{}
	once    sync.Once
}

func (s *stalledValidation) unblock() { s.once.Do(func() { close(s.release) }) }

func (s *stalledValidation) block() {
	s.started.Add(1)
	s.entered <- struct{}{}
	<-s.release
}

// limitValidation shrinks the waveform validation limits and, when the test ends, waits for every
// validation it left running so the restored package state is not shared with a straggler.
func limitValidation(t *testing.T, slots int, timeout time.Duration) *stalledValidation {
	t.Helper()
	s := &stalledValidation{entered: make(chan struct{}, 64), release: make(chan struct{})}
	wasSlots, wasTimeout := peaksValidationSlots, localValidationTimeout
	wasResolve, wasKeyOf := resolveLocalAudio, peaksKeyOf
	peaksValidationSlots = make(chan struct{}, slots)
	localValidationTimeout = timeout
	t.Cleanup(func() {
		s.unblock()
		deadline := time.Now().Add(2 * time.Second)
		for len(peaksValidationSlots) > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if len(peaksValidationSlots) > 0 {
			t.Error("validations did not exit")
		}
		peaksValidationSlots, localValidationTimeout = wasSlots, wasTimeout
		resolveLocalAudio, peaksKeyOf = wasResolve, wasKeyOf
	})
	return s
}

func TestTrackPeaksSharesOneStalledLookupBetweenCallers(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	stalled := limitValidation(t, 4, 100*time.Millisecond)
	resolveLocalAudio = func(core.App, *core.Record) string {
		stalled.block()
		return ""
	}

	const callers = 20
	var wg sync.WaitGroup
	failures := make(chan string, callers)
	call := func() {
		defer wg.Done()
		peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
		if err != nil || len(peaks) != 0 {
			failures <- fmt.Sprintf("peaks = %v, %v, want an unavailable waveform", peaks, err)
		}
	}
	wg.Add(1)
	go call()
	select {
	case <-stalled.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the lookup did not start")
	}
	for range callers - 1 {
		wg.Add(1)
		go call()
	}
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Error(msg)
	}
	if got := stalled.started.Load(); got != 1 {
		t.Fatalf("%d lookups started for %d callers of one track, want one", got, callers)
	}
}

func TestTrackPeaksCapsStalledLookupsAcrossTracks(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	const slots, tracks = 2, 5
	stalled := limitValidation(t, slots, 100*time.Millisecond)
	resolveLocalAudio = func(core.App, *core.Record) string {
		stalled.block()
		return ""
	}

	var wg sync.WaitGroup
	failures := make(chan string, tracks)
	for i := range tracks {
		track := f.track(album, fmt.Sprintf("Song %d", i), nil)
		wg.Add(1)
		go func() {
			defer wg.Done()
			peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
			if err != nil || len(peaks) != 0 {
				failures <- fmt.Sprintf("peaks = %v, %v, want an unavailable waveform", peaks, err)
			}
		}()
	}
	for range slots {
		select {
		case <-stalled.entered:
		case <-time.After(2 * time.Second):
			t.Fatalf("%d lookups started, want the %d the limit allows", stalled.started.Load(), slots)
		}
	}
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Error(msg)
	}
	if got := stalled.started.Load(); got != slots {
		t.Fatalf("%d lookups ran for %d tracks, want the %d the limit allows", got, tracks, slots)
	}
}

func TestTrackPeaksRetriesACheckThatSpansALayoutChange(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	current := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.WriteFile(current, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(f.root, "Channel", "Old Album", "01 - Song.m4a")
	physical := physicalFixture(t, current)

	stalled := limitValidation(t, 4, 5*time.Second)
	var lookups atomic.Int32
	resolveLocalAudio = func(core.App, *core.Record) string {
		if lookups.Add(1) == 1 {
			stalled.block()
			return moved
		}
		return physical
	}
	wasExtractPeaks := extractPeaks
	t.Cleanup(func() { extractPeaks = wasExtractPeaks })
	var extractions atomic.Int32
	extractPeaks = func(context.Context, string, int) ([]float64, error) {
		extractions.Add(1)
		return []float64{1}, nil
	}

	type result struct {
		peaks []float64
		err   error
	}
	early := make(chan result, 1)
	go func() {
		peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
		early <- result{peaks, err}
	}()
	select {
	case <-stalled.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the lookup did not start")
	}

	folderMoves.Add(1)
	peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
	if err != nil || len(peaks) != 1 || peaks[0] != 1 {
		t.Fatalf("peaks after the layout changed = %v, %v, want the current layout's", peaks, err)
	}
	if got := lookups.Load(); got != 2 {
		t.Fatalf("%d lookups started, want the stale one and a fresh one for the new layout", got)
	}

	stalled.unblock()
	select {
	case got := <-early:
		if got.err != nil || len(got.peaks) != 1 || got.peaks[0] != 1 {
			t.Fatalf("peaks of the request that began before the change = %v, %v, want the current layout's", got.peaks, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the request that began before the change did not return")
	}
	if got := extractions.Load(); got != 1 {
		t.Fatalf("%d extractions ran, want the retry to reuse the new layout's waveform", got)
	}
}

func TestTrackPeaksDoNotPublishWhenRevalidationStalls(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	input := physicalFixture(t, filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a"))
	key, err := peaksKey(track.Id, track.GetString("origin"), input, domain.TrackMetadata{})
	if err != nil {
		t.Fatal(err)
	}

	stalled := limitValidation(t, 2, 100*time.Millisecond)
	var checks atomic.Int32
	var stallSecondCheck atomic.Bool
	stallSecondCheck.Store(true)
	peaksKeyOf = func(trackID, sourceURL, path string, meta domain.TrackMetadata) (string, error) {
		if checks.Add(1) == 2 && stallSecondCheck.Load() {
			stalled.block()
		}
		return peaksKey(trackID, sourceURL, path, meta)
	}
	wasExtractPeaks := extractPeaks
	t.Cleanup(func() { extractPeaks = wasExtractPeaks })
	var extractions atomic.Int32
	extractPeaks = func(context.Context, string, int) ([]float64, error) {
		extractions.Add(1)
		return []float64{1}, nil
	}

	type result struct {
		peaks []float64
		err   error
	}
	done := make(chan result, 1)
	worker := make(chan struct{})
	t.Cleanup(func() {
		stalled.unblock()
		select {
		case <-worker:
		case <-time.After(2 * time.Second):
			t.Error("TrackPeaks did not return once the validation was released")
		}
	})
	go func() {
		defer close(worker)
		peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
		done <- result{peaks, err}
	}()
	select {
	case <-stalled.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the revalidation did not start")
	}
	var got result
	select {
	case got = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("TrackPeaks did not return while the revalidation was stalled")
	}
	if got.err != nil || len(got.peaks) != 0 {
		t.Fatalf("peaks = %v, %v, want an unavailable waveform", got.peaks, got.err)
	}
	if cached, ok := peaksCache.Get(key); ok {
		t.Fatalf("the unverified peaks were published: %v", cached)
	}
	if _, held := peaksInflight.Load(key); held {
		t.Fatal("the waveform key stayed locked")
	}

	stalled.unblock()
	stallSecondCheck.Store(false)
	peaks, err := TrackPeaks(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "")
	if err != nil || len(peaks) != 1 || peaks[0] != 1 {
		t.Fatalf("peaks after the mount recovered = %v, %v", peaks, err)
	}
	if got := extractions.Load(); got != 2 {
		t.Fatalf("%d extractions ran, want the unpublished one and a fresh one", got)
	}
}

// heldAddress is a resolver that hands out the address it holds and resolves a
// new one only once it has been told to forget.
type heldAddress struct {
	resolved int
	forgot   int
}

func (h *heldAddress) ResolveStream(_ context.Context, _ string, _ providers.Config) (*providers.Stream, error) {
	h.resolved++
	return &providers.Stream{Kind: "url", URL: fmt.Sprintf("https://host/audio?n=%d", h.resolved)}, nil
}

func (h *heldAddress) ForgetStream(_ string, _ providers.Config) { h.forgot++ }

func TestARefusedAddressIsDroppedAndResolvedOnceMore(t *testing.T) {
	held := &heldAddress{}
	var used []string

	err := onceMore(context.Background(), held, "https://source/track", nil, func(st *providers.Stream) error {
		used = append(used, st.URL)
		if len(used) == 1 {
			return refusal{status: http.StatusForbidden}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if held.forgot != 1 || held.resolved != 2 {
		t.Fatalf("forgot %d times and resolved %d", held.forgot, held.resolved)
	}
	if len(used) != 2 || used[0] == used[1] {
		t.Fatalf("the second attempt used %v", used)
	}
}

func TestARefusalTheSecondTimeIsAboutTheTrack(t *testing.T) {
	held := &heldAddress{}
	tries := 0

	err := onceMore(context.Background(), held, "https://source/track", nil, func(*providers.Stream) error {
		tries++
		return refusal{status: http.StatusForbidden}
	})
	if !refused(err) {
		t.Fatalf("err = %v", err)
	}
	if tries != 2 || held.forgot != 1 {
		t.Fatalf("tried %d times after forgetting %d", tries, held.forgot)
	}
}

func TestAFailureThatIsNotARefusalIsNotRetried(t *testing.T) {
	held := &heldAddress{}
	broken := errors.New("ffmpeg died")

	err := onceMore(context.Background(), held, "https://source/track", nil, func(*providers.Stream) error {
		return broken
	})
	if !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if held.forgot != 0 || held.resolved != 1 {
		t.Fatalf("forgot %d times and resolved %d", held.forgot, held.resolved)
	}
}

// keptAddress holds nothing, so there is nothing to drop and nothing to gain
// from asking again.
type keptAddress struct{ resolved int }

func (k *keptAddress) ResolveStream(_ context.Context, _ string, _ providers.Config) (*providers.Stream, error) {
	k.resolved++
	return &providers.Stream{Kind: "url", URL: "https://host/audio"}, nil
}

func TestAResolverThatHoldsNothingIsNotAskedTwice(t *testing.T) {
	kept := &keptAddress{}
	err := onceMore(context.Background(), kept, "https://source/track", nil, func(*providers.Stream) error {
		return refusal{status: http.StatusForbidden}
	})
	if !refused(err) {
		t.Fatalf("err = %v", err)
	}
	if kept.resolved != 1 {
		t.Fatalf("resolved %d times", kept.resolved)
	}
}

func TestOnlyTheAnswersThatMeanTheAddressIsNoGoodAreRefusals(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusGone} {
		if !turnedDown(status) {
			t.Errorf("%d is not read as a refusal", status)
		}
	}
	for _, status := range []int{http.StatusOK, http.StatusPartialContent, http.StatusNotFound, http.StatusTooManyRequests, http.StatusInternalServerError} {
		if turnedDown(status) {
			t.Errorf("%d is read as a refusal", status)
		}
	}
}

func TestWhatWentWrongIsNamed(t *testing.T) {
	for _, c := range []struct {
		what   string
		source string
		err    error
		code   string
		status int
	}{
		{"a refusal", "youtube", refusal{status: http.StatusForbidden}, codeSourceRefused, http.StatusForbidden},
		{"a refusal wrapped on the way up", "youtube", fmt.Errorf("cutting the track out of the source: %w", refusal{status: http.StatusGone}), codeSourceRefused, http.StatusForbidden},
		{"a source asking to be signed in to", "youtube", errors.New("resolve stream: Sign in to confirm you are not a bot"), codeCookiesRequired, http.StatusForbidden},
		{"a source wanting an application", "spotify", errors.New("resolve stream: invalid client credentials"), codeCredentialsRequired, http.StatusForbidden},
		{"anything else", "youtube", errors.New("ffmpeg: Invalid data found when processing input"), codePlaybackFailed, http.StatusInternalServerError},
	} {
		code, status := streamCode(c.source, c.err)
		if code != c.code || status != c.status {
			t.Errorf("%s: %s/%d, want %s/%d", c.what, code, status, c.code, c.status)
		}
	}
}

func TestAFailureNeverAnswersInItsOwnWords(t *testing.T) {
	secrets := []string{
		"/srv/music/Someone/Album/01 - Track.flac",
		"https://rr3---sn-x.googlevideo.com/videoplayback?expire=1758400000&ei=secret",
		"/tmp/ytcookies-92831.txt",
	}
	named := map[string]bool{codeSourceRefused: true, codePlaybackFailed: true, codeCookiesRequired: true, codeCredentialsRequired: true}

	for _, secret := range secrets {
		code, _ := streamCode("youtube", fmt.Errorf("ffmpeg died on %s", secret))
		if !named[code] {
			t.Fatalf("%q is not one of the names", code)
		}
		if strings.Contains(code, secret) {
			t.Fatalf("the answer carries %q", secret)
		}
	}
}

func useLocalSource(t *testing.T, server *httptest.Server) {
	t.Helper()
	was := sourceClient
	sourceClient = server.Client()
	t.Cleanup(func() { sourceClient = was })
}

func TestDownloadPrefixRetriesWhileProbeCapacityIsBusy(t *testing.T) {
	const total = 4 * prefixChunk
	requests := make(chan int64, total/prefixChunk+1)
	chunk := make([]byte, prefixChunk)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var offset int64
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &offset); err != nil || offset < 0 || offset >= total {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		end := min(offset+prefixChunk, int64(total))
		requests <- offset
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, total))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(chunk[:end-offset])
	}))
	t.Cleanup(server.Close)
	useLocalSource(t, server)

	wasProbeDuration := probeDuration
	t.Cleanup(func() { probeDuration = wasProbeDuration })
	calls := 0
	secondProbe := make(chan bool, 1)
	releaseProbe := make(chan struct{})
	probeDuration = func(ctx context.Context, _ string) (float64, error) {
		calls++
		switch calls {
		case 1:
			return 0, ffmpeg.ErrProbesBusy
		case 2:
			_, hasDeadline := ctx.Deadline()
			secondProbe <- hasDeadline
			select {
			case <-releaseProbe:
				return 10, nil
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		default:
			return 0, fmt.Errorf("unexpected duration probe %d", calls)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type downloadResult struct {
		path string
		err  error
	}
	result := make(chan downloadResult, 1)
	go func() {
		path, err := downloadPrefix(ctx, server.URL, 1)
		result <- downloadResult{path: path, err: err}
	}()
	const testWait = 2 * time.Second
	joinAfterCancel := func() {
		t.Helper()
		select {
		case got := <-result:
			if got.path != "" {
				_ = os.Remove(got.path)
			}
		case <-time.After(testWait):
			t.Error("the download worker did not exit after cancellation")
		}
	}
	select {
	case hasDeadline := <-secondProbe:
		if hasDeadline {
			close(releaseProbe)
			cancel()
			joinAfterCancel()
			t.Fatal("the admitted probe inherited the admission wait's deadline")
		}
	case got := <-result:
		if got.path != "" {
			_ = os.Remove(got.path)
		}
		t.Fatalf("download returned %q, %v without waiting for probe capacity", got.path, got.err)
	case <-time.After(testWait):
		close(releaseProbe)
		cancel()
		joinAfterCancel()
		t.Fatal("download did not retry the busy duration probe")
	}
	if got := len(requests); got != 1 {
		t.Errorf("%d ranges requested while the retry was pending, want only the first", got)
	}
	close(releaseProbe)

	var got downloadResult
	select {
	case got = <-result:
	case <-time.After(testWait):
		cancel()
		joinAfterCancel()
		t.Fatal("download did not finish after probe capacity became available")
	}
	if got.err != nil {
		t.Fatal(got.err)
	}
	t.Cleanup(func() { _ = os.Remove(got.path) })
	if calls != 2 {
		t.Fatalf("%d duration probes, want the busy attempt and one retry", calls)
	}
	for _, want := range []int64{0, prefixChunk} {
		select {
		case offset := <-requests:
			if offset != want {
				t.Fatalf("requested offset %d, want %d", offset, want)
			}
		case <-time.After(testWait):
			t.Fatalf("no range request arrived at offset %d", want)
		}
	}
	if len(requests) != 0 {
		t.Fatal("the busy probe made the download take the whole source")
	}
	info, err := os.Stat(got.path)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(2 * prefixChunk); info.Size() != want {
		t.Fatalf("downloaded %d bytes, want the measured prefix of %d", info.Size(), want)
	}
}

func TestDownloadPrefixTakesFullSourceWhenProbeAdmissionExpires(t *testing.T) {
	const total = 2 * prefixChunk
	requests := make(chan int64, total/prefixChunk)
	chunk := make([]byte, prefixChunk)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var offset int64
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &offset); err != nil || offset < 0 || offset >= total {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		end := min(offset+prefixChunk, int64(total))
		requests <- offset
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, total))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(chunk[:end-offset])
	}))
	t.Cleanup(server.Close)
	useLocalSource(t, server)

	wasProbeDuration, wasAdmissionTimeout := probeDuration, probeAdmissionTimeout
	const admission = 200 * time.Millisecond
	probeAdmissionTimeout = admission
	probes := 0
	probeDuration = func(context.Context, string) (float64, error) {
		probes++
		return 0, ffmpeg.ErrProbesBusy
	}
	t.Cleanup(func() {
		probeDuration, probeAdmissionTimeout = wasProbeDuration, wasAdmissionTimeout
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	path, err := downloadPrefix(ctx, server.URL, 1)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	if ctx.Err() != nil {
		t.Fatalf("the request was cancelled: %v", ctx.Err())
	}
	if elapsed < admission {
		t.Fatalf("the full download came after %v, before the %v admission window expired", elapsed, admission)
	}
	if probes < 1 {
		t.Fatalf("%d duration probes, want the busy one", probes)
	}
	for _, want := range []int64{0, prefixChunk} {
		select {
		case offset := <-requests:
			if offset != want {
				t.Fatalf("requested offset %d, want %d", offset, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no range request arrived at offset %d", want)
		}
	}
	if len(requests) != 0 {
		t.Fatal("the full-source fallback made an unexpected extra range request")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(total); info.Size() != want {
		t.Fatalf("downloaded %d bytes, want the full source of %d", info.Size(), want)
	}
}

func TestALinkWithoutARegularFileBehindItIsNoRecording(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Remove(filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "03 - Song.m4a"))
	mkdirs(t, filepath.Join(dir, "folder"))
	for name, target := range map[string]string{"01 - Song.m4a": "missing.m4a", "02 - Song.m4a": "folder"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}

	want := physicalFixture(t, filepath.Join(dir, "03 - Song.m4a"))
	found, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupMove)
	if err != nil || found.path != want || found.link {
		t.Fatalf("found %+v (%v), want the one regular file", found, err)
	}
}

func TestAnUnreadableLinkOfAnotherTitleDoesNotHideARecording(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Symlink("05 - Other.m4a", filepath.Join(dir, "05 - Other.m4a")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	want := physicalFixture(t, filepath.Join(dir, "01 - Song.m4a"))
	for _, mode := range []lookupMode{lookupPlay, lookupExact, lookupMove} {
		found, err := findLocalFile(f.app, track, localRoots(f.app), nil, mode)
		if err != nil || found.path != want {
			t.Fatalf("mode %d: found %+v (%v), want the recording the stray link has nothing to do with", mode, found, err)
		}
	}
}

func TestPlaybackKeepsARecordingWhenAnotherMatchingEntryCannotBeInspected(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Symlink("00 - Song.m4a", filepath.Join(dir, "00 - Song.m4a")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	want := physicalFixture(t, filepath.Join(dir, "01 - Song.m4a"))
	if found, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupPlay); err != nil || found.path != want {
		t.Fatalf("found %+v (%v), want the recording that can be read", found, err)
	}
	if _, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupExact); err == nil {
		t.Fatal("an edit's lookup went on past an entry it could not inspect")
	}
}

func TestPlaybackReturnsTheFirstPlayableMatchWithoutLookingAtTheLaterOnes(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Symlink(filepath.Join(dir, "01 - Song.m4a"), filepath.Join(dir, "02 - Song.m4a")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	var looked []string
	was := statPlayable
	t.Cleanup(func() { statPlayable = was })
	statPlayable = func(path string) (os.FileInfo, error) {
		looked = append(looked, filepath.Base(path))
		return was(path)
	}

	want := physicalFixture(t, filepath.Join(dir, "01 - Song.m4a"))
	if found, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupPlay); err != nil || found.path != want || len(looked) != 0 {
		t.Fatalf("found %+v (%v) after looking at %v, want the first match with no later candidate inspected", found, err, looked)
	}
	if _, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupExact); err != nil || len(looked) == 0 {
		t.Fatalf("an edit's lookup skipped the later candidate (err %v, looked at %v), want every match inspected", err, looked)
	}
}

func TestAPathWithAComponentThatCannotBeInspectedIsNotContainedInTheRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the permission check does not bind root")
	}
	root, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "dir")
	mkdirs(t, dir)
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if _, ok := withinRoot(root, filepath.Join(dir, "out", "x")); ok {
		t.Fatal("a link that could not be looked at was taken to stay inside the root")
	}
	if _, ok := withinRoot(root, filepath.Join(root, "missing", "x")); !ok {
		t.Fatal("a path that is only not there yet was taken to leave the root")
	}
}

func TestPlaybackKeepsAnInspectionErrorUntilItFindsAContainedRecording(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Remove(filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "song.m4a")
	writeFile(t, outside)
	for name, target := range map[string]string{"00 - Song.m4a": "00 - Song.m4a", "02 - Song.m4a": outside} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	for _, mode := range []lookupMode{lookupPlay, lookupExact, lookupMove} {
		if found, err := findLocalFile(f.app, track, localRoots(f.app), nil, mode); !errors.Is(err, syscall.ELOOP) || found.path != "" {
			t.Fatalf("mode %d: found %+v, %v; want the inspection error rather than clean absence", mode, found, err)
		}
	}
	inside := filepath.Join(dir, "03 - Song.m4a")
	writeFile(t, inside)
	want := physicalFixture(t, inside)
	if found, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupPlay); err != nil || found.path != want {
		t.Fatalf("found %+v, %v; want the usable contained recording", found, err)
	}
}

func TestALocalOriginOnlyTraversesAnExistingDirectoryBeforeDotDot(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Old"), "One", "Channel/Old/01.flac")
	dir := local(f, "Channel/Old")
	link := filepath.Join(dir, "linked.flac")
	if err := os.Symlink("missing/../01.flac", link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	track.Set("origin", "file://"+link)
	f.save(track)
	if found, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupPlay); found.path != "" {
		t.Fatalf("found %+v (%v), want a broken origin while its intermediate directory is missing", found, err)
	}
	mkdirs(t, filepath.Join(dir, "missing"))
	want := physicalFixture(t, filepath.Join(dir, "01.flac"))
	if found, err := findLocalFile(f.app, track, localRoots(f.app), nil, lookupPlay); err != nil || found.path != want {
		t.Fatalf("found %+v (%v), want the recording reached through an existing directory and ..", found, err)
	}
}
