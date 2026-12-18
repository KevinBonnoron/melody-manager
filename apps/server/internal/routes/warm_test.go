package routes

import (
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
		run:     func(owner, track, transcode string) { runs <- warmRun{owner, track, transcode} },
		pending: map[string]*time.Timer{},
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
	w.Warm("u1", []string{"browser"}, "a")
	w.Warm("u1", []string{"browser"}, "b")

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
	w.Warm("u1", []string{"browser"}, "a")
	w.Warm("u2", []string{"browser"}, "b")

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
	w.Warm("u1", []string{"browser", "sonos"}, "a")

	if run := nextRun(t, runs); run.transcode != "mp3" {
		t.Fatalf("prepared %+v", run)
	}
}
