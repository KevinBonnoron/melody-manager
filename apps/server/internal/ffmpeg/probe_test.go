package ffmpeg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAProbeThatNeverAnswersIsGivenUpOn(t *testing.T) {
	bin := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	t.Setenv("PROBE_STARTED", started)
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\n: > \"$PROBE_STARTED\"\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	was := probeTimeout
	t.Cleanup(func() { probeTimeout = was })
	probeTimeout = 200 * time.Millisecond

	start := time.Now()
	if _, err := ProbeDuration(context.Background(), "stalled.flac"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want the probe deadline", err)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatalf("the stalled probe did not start: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("the probe held its caller for %v", elapsed)
	}
}

func TestAProbeThatOutlivesItsKillDoesNotHoldItsCallerOrAccumulate(t *testing.T) {
	wasTimeout, wasOutput, wasSlots := probeTimeout, probeOutput, probeSlots
	t.Cleanup(func() { probeTimeout, probeOutput, probeSlots = wasTimeout, wasOutput, wasSlots })
	probeTimeout = 100 * time.Millisecond
	probeSlots = make(chan struct{}, 2)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var started atomic.Int32
	probeOutput = func(context.Context, string) ([]byte, error) {
		started.Add(1)
		<-release
		return nil, errors.New("gone")
	}

	for range 4 {
		start := time.Now()
		if _, err := ProbeDuration(context.Background(), "stalled.flac"); err == nil {
			t.Fatal("a probe that never answered reported a duration")
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("the caller waited %v for a process that would not exit", elapsed)
		}
	}
	if got := started.Load(); got != 2 {
		t.Fatalf("%d probes were started, want the 2 the cap allows while they are stuck", got)
	}
}

func TestStalledProbesOfOneRootDoNotUseUpTheCapacityOfAnother(t *testing.T) {
	wasOutput, wasSlots, wasSize := probeOutput, probeSlots, probeGroupSize
	probeGroups.Lock()
	wasGroups := probeGroups.slots
	probeGroups.slots = map[string]chan struct{}{}
	probeGroups.Unlock()
	t.Cleanup(func() {
		probeOutput, probeSlots, probeGroupSize = wasOutput, wasSlots, wasSize
		probeGroups.Lock()
		probeGroups.slots = wasGroups
		probeGroups.Unlock()
	})
	probeSlots, probeGroupSize = make(chan struct{}, 8), 2
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var stuck atomic.Int32
	probeOutput = func(_ context.Context, input string) ([]byte, error) {
		if strings.HasPrefix(input, "/stalled/") {
			stuck.Add(1)
			<-release
			return nil, errors.New("gone")
		}
		return []byte("12.5\n"), nil
	}
	probeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { probeTimeout = 30 * time.Second })

	stalled := WithProbeGroup(context.Background(), "/stalled")
	healthy := WithProbeGroup(context.Background(), "/healthy")
	for range 2 {
		_, _ = ProbeDuration(stalled, "/stalled/a.flac")
	}

	start := time.Now()
	if _, err := ProbeDuration(stalled, "/stalled/b.flac"); !errors.Is(err, ErrProbesBusy) || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("got %v after %v, want the exhausted root refused at once", err, time.Since(start))
	}
	if got, err := ProbeDuration(healthy, "/healthy/a.flac"); err != nil || got != 12.5 {
		t.Fatalf("a probe on healthy storage got %v, %v, want its duration", got, err)
	}
	if stuck.Load() != 2 {
		t.Fatalf("%d probes started on the stalled root, want the 2 its capacity allows", stuck.Load())
	}
}

func TestACompletedProbeFreesCapacityBeforeTheNextOne(t *testing.T) {
	wasOutput, wasSlots, wasSize := probeOutput, probeSlots, probeGroupSize
	probeSlots, probeGroupSize = make(chan struct{}, 1), 1
	probeOutput = func(context.Context, string) ([]byte, error) { return []byte("12.5\n"), nil }
	t.Cleanup(func() {
		probeOutput, probeSlots, probeGroupSize = wasOutput, wasSlots, wasSize
		probeGroups.Lock()
		delete(probeGroups.slots, t.Name())
		probeGroups.Unlock()
	})
	ctx := WithProbeGroup(t.Context(), t.Name())
	for range 10 {
		if got, err := ProbeDuration(ctx, "song.flac"); err != nil || got != 12.5 {
			t.Fatalf("the next probe got %v, %v after its predecessor completed", got, err)
		}
	}
}
