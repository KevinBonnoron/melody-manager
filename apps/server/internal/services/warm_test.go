package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

func countTranscodes(t *testing.T) *int {
	t.Helper()
	was := saveTranscode
	t.Cleanup(func() { saveTranscode = was })
	runs := 0
	saveTranscode = func(_ context.Context, src, _ string, out string) error {
		runs++
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644)
	}
	return &runs
}

func downloaded(t *testing.T, fetched *int) func(context.Context) (string, error) {
	return func(context.Context) (string, error) {
		*fetched++
		path := filepath.Join(t.TempDir(), "audio.m4a")
		return path, os.WriteFile(path, []byte("audio"), 0o644)
	}
}

func TestWarmingConvertsAheadWhatTheStreamWillAskFor(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	runs := countTranscodes(t)
	fetched := 0
	st := &providers.Stream{Kind: "url", URL: "https://host/audio", Download: downloaded(t, &fetched)}

	if err := prepareSource(context.Background(), audio, "https://source/track", st, "mp3", nil); err != nil {
		t.Fatal(err)
	}
	if fetched != 1 || *runs != 1 {
		t.Fatalf("warming downloaded %d times and converted %d times", fetched, *runs)
	}

	input, err := fetchAudio(context.Background(), audio, "https://source/track", st.Download)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := transcodeFile(context.Background(), audio, "https://source/track", input, "mp3"); err != nil {
		t.Fatal(err)
	}
	if fetched != 1 || *runs != 1 {
		t.Fatalf("downloaded %d times and converted %d times", fetched, *runs)
	}
}

func TestWarmingAnAddressThatIsProxiedAsItIsDoesNothingMore(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	runs := countTranscodes(t)
	fetched := 0
	st := &providers.Stream{Kind: "url", URL: "https://host/audio", Download: downloaded(t, &fetched)}

	if err := prepareSource(context.Background(), audio, "https://source/track", st, "", nil); err != nil {
		t.Fatal(err)
	}
	if fetched != 0 || *runs != 0 || audio.Len() != 0 {
		t.Fatalf("downloaded %d times, converted %d times, cached %d", fetched, *runs, audio.Len())
	}
}

func TestWarmingAFileAlreadyInTheFormatConvertsNothing(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	runs := countTranscodes(t)
	path := filepath.Join(t.TempDir(), "track.mp3")
	if err := os.WriteFile(path, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := prepareSource(context.Background(), audio, "file://"+path, &providers.Stream{Kind: "file", Path: path}, "mp3", nil); err != nil {
		t.Fatal(err)
	}
	if *runs != 0 {
		t.Fatalf("converted %d times", *runs)
	}
}

func TestWarmingWithoutACacheHasNowhereToKeepAnything(t *testing.T) {
	runs := countTranscodes(t)
	fetched := 0
	st := &providers.Stream{Kind: "url", URL: "https://host/audio", Download: downloaded(t, &fetched)}

	if err := prepareSource(context.Background(), nil, "https://source/track", st, "mp3", nil); err != nil {
		t.Fatal(err)
	}
	if fetched != 0 || *runs != 0 {
		t.Fatalf("downloaded %d times and converted %d times", fetched, *runs)
	}
}

func TestWarmingATrackWithItsOwnFileAsksTheSourceNothing(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)

	if err := WarmTrack(context.Background(), f.app, providers.NewRegistry(), nil, track.Id, "", "mp3"); err != nil {
		t.Fatal(err)
	}
}

func TestAConversionMadeAheadStopsWhenItIsNoLongerWanted(t *testing.T) {
	audio, err := cache.New(t.TempDir(), 10, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "audio.m4a")
	if err := os.WriteFile(input, []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := saveTranscode
	t.Cleanup(func() { saveTranscode = was })
	saveTranscode = func(ctx context.Context, _, _, out string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return os.WriteFile(out, []byte("converted"), 0o644)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := transcodeFile(abandonable(ctx), audio, "source", input, "mp3"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the conversion stopped", err)
	}
	if _, _, err := transcodeFile(ctx, audio, "source", input, "mp3"); err != nil {
		t.Fatalf("a stream whose listener left stopped the conversion: %v", err)
	}
}
