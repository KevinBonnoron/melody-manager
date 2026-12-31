package routes

import (
	"context"
	"testing"
	"time"
)

type warmRun struct{ owner, track, transcode string }

func testWarmer(speakers ...string) (*warmer, chan warmRun) {
	runs := make(chan warmRun, 8)
	w := &warmer{
		delay: 20 * time.Millisecond,
		speaks: func(_, device string) bool {
			for _, speaker := range speakers {
				if speaker == device {
					return true
				}
			}
			return false
		},
		run:  func(_ context.Context, owner, track, transcode string) { runs <- warmRun{owner, track, transcode} },
		held: map[string][]*warming{},
	}
	return w, runs
}

func nextRun(t *testing.T, runs chan warmRun) warmRun {
	t.Helper()
	select {
	case run := <-runs:
		return run
	case <-time.After(2 * time.Second):
		t.Fatal("nothing was prepared")
		return warmRun{}
	}
}

func TestOnlyTheTrackLastAskedForIsPrepared(t *testing.T) {
	w, runs := testWarmer()
	w.Warm("u1", []string{"browser"}, "", "a")
	w.Warm("u1", []string{"browser"}, "", "b")

	if run := nextRun(t, runs); run.track != "b" || run.transcode != "" {
		t.Fatalf("prepared %+v", run)
	}
	select {
	case run := <-runs:
		t.Fatalf("also prepared %+v", run)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestEachUserIsPreparedForOnTheirOwn(t *testing.T) {
	w, runs := testWarmer()
	w.Warm("u1", []string{"browser"}, "", "a")
	w.Warm("u2", []string{"browser"}, "", "b")

	got := map[string]string{}
	for range 2 {
		run := nextRun(t, runs)
		got[run.owner] = run.track
	}
	if got["u1"] != "a" || got["u2"] != "b" {
		t.Fatalf("prepared %v", got)
	}
}

func TestASpeakerIsPreparedTheConversionItWillBeHanded(t *testing.T) {
	w, runs := testWarmer("sonos")
	w.Warm("u1", []string{"browser", "sonos"}, "", "a")

	if run := nextRun(t, runs); run.transcode != "mp3" {
		t.Fatalf("prepared %+v", run)
	}
}

// slowWarmer prepares until it is told to stop, and says which tracks were.
func slowWarmer(t *testing.T) (w *warmer, begun, stopped chan string) {
	t.Helper()
	begun, stopped = make(chan string, 8), make(chan string, 8)
	w, _ = testWarmer()
	w.run = func(ctx context.Context, _, track, _ string) {
		begun <- track
		<-ctx.Done()
		stopped <- track
	}
	t.Cleanup(func() { w.Warm("u1", nil, "", "") })
	return w, begun, stopped
}

func signalled(t *testing.T, from chan string) string {
	t.Helper()
	select {
	case track := <-from:
		return track
	case <-time.After(2 * time.Second):
		t.Fatal("nothing happened")
		return ""
	}
}

func TestAnotherTrackStopsThePreparationUnderWay(t *testing.T) {
	w, begun, stopped := slowWarmer(t)
	w.Warm("u1", nil, "a", "b")
	signalled(t, begun)
	w.Warm("u1", nil, "a", "c")

	if track := signalled(t, stopped); track != "b" {
		t.Fatalf("stopped %q", track)
	}
	if track := signalled(t, begun); track != "c" {
		t.Fatalf("prepared %q", track)
	}
}

func TestThePreparationOfWhatNowPlaysIsLeftToFinish(t *testing.T) {
	w, begun, stopped := slowWarmer(t)
	w.Warm("u1", nil, "a", "b")
	signalled(t, begun)
	w.Warm("u1", nil, "b", "c")
	if track := signalled(t, begun); track != "c" {
		t.Fatalf("prepared %q", track)
	}
	select {
	case track := <-stopped:
		t.Fatalf("stopped %q while it plays or is next", track)
	default:
	}

	w.Warm("u1", nil, "c", "d")
	if track := signalled(t, stopped); track != "b" {
		t.Fatalf("stopped %q, want the track no longer playing", track)
	}
}

func TestReplacingWhatPlaysStopsItsPreparationAndKeepsTheNext(t *testing.T) {
	w, begun, stopped := slowWarmer(t)
	w.Warm("u1", nil, "a", "b")
	signalled(t, begun)
	w.Warm("u1", nil, "b", "c")
	signalled(t, begun)
	w.Warm("u1", nil, "d", "c")

	if track := signalled(t, stopped); track != "b" {
		t.Fatalf("stopped %q", track)
	}
	select {
	case track := <-begun:
		t.Fatalf("prepared %q again", track)
	case track := <-stopped:
		t.Fatalf("also stopped %q", track)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestNothingToFollowDropsWhatWasWaiting(t *testing.T) {
	w, runs := testWarmer()
	w.Warm("u1", nil, "a", "b")
	w.Warm("u1", nil, "a", "")
	select {
	case run := <-runs:
		t.Fatalf("prepared %+v", run)
	case <-time.After(100 * time.Millisecond):
	}
}
