package ffmpeg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestAProbeThatNeverAnswersIsGivenUpOn(t *testing.T) {
	bin := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	if err := syscall.Mkfifo(started, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROBE_STARTED", started)
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\nprintf 'started\\n' > \"$PROBE_STARTED\"\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	signal, err := os.OpenFile(started, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	childStarted := make(chan struct{})
	readDone := make(chan struct{})
	go func() {
		var b [1]byte
		if _, err := signal.Read(b[:]); err == nil {
			close(childStarted)
		}
		close(readDone)
	}()
	const testWait = 2 * time.Second
	t.Cleanup(func() {
		_, _ = signal.Write([]byte{0})
		select {
		case <-readDone:
		case <-time.After(testWait):
			t.Error("the child-start reader did not exit")
		}
		_ = signal.Close()
	})
	was := probeTimeout
	t.Cleanup(func() { probeTimeout = was })
	probeTimeout = 200 * time.Millisecond

	start := time.Now()
	result := make(chan error, 1)
	go func() {
		_, err := ProbeDuration(context.Background(), "stalled.flac")
		result <- err
	}()
	select {
	case <-childStarted:
	case err := <-result:
		t.Fatalf("the probe returned %v before its child reported starting", err)
	case <-time.After(testWait):
		t.Fatal("the stalled probe did not report starting")
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want the probe deadline", err)
		}
	case <-time.After(testWait):
		t.Fatal("the probe did not return after its deadline")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("the probe held its caller for %v", elapsed)
	}
}

func TestAProbeThatOutlivesItsKillDoesNotHoldItsCallerOrAccumulate(t *testing.T) {
	wasTimeout, wasOutput, wasSlots := probeTimeout, probeOutput, probeSlots
	probeTimeout = 100 * time.Millisecond
	probeSlots = make(chan struct{}, 2)
	release := make(chan struct{})
	entered := make(chan struct{}, 4)
	var running sync.WaitGroup
	var started atomic.Int32
	probeOutput = func(context.Context, string) ([]byte, error) {
		running.Add(1)
		defer running.Done()
		started.Add(1)
		entered <- struct{}{}
		<-release
		return nil, errors.New("gone")
	}
	const testWait = 2 * time.Second
	t.Cleanup(func() {
		close(release)
		done := make(chan struct{})
		go func() {
			running.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(testWait):
			t.Error("probe callers or workers did not exit")
		}
		probeTimeout, probeOutput, probeSlots = wasTimeout, wasOutput, wasSlots
	})

	for i := range 4 {
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan error, 1)
		running.Add(1)
		go func() {
			defer running.Done()
			_, err := ProbeDuration(ctx, "stalled.flac")
			result <- err
		}()
		if i < 2 {
			select {
			case <-entered:
			case err := <-result:
				cancel()
				t.Fatalf("probe %d returned %v before its worker reported starting", i+1, err)
			case <-time.After(testWait):
				cancel()
				t.Fatalf("probe %d's worker did not report starting", i+1)
			}
			if got := len(probeSlots); got != i+1 {
				cancel()
				t.Fatalf("%d probe slots held, want %d while the workers are stuck", got, i+1)
			}
		}
		cancel()
		select {
		case err := <-result:
			if i < 2 && !errors.Is(err, context.Canceled) {
				t.Fatalf("probe %d got %v, want caller cancellation", i+1, err)
			}
			if i >= 2 && !errors.Is(err, ErrProbesBusy) {
				t.Fatalf("probe %d got %v, want full probe capacity", i+1, err)
			}
		case <-time.After(testWait):
			t.Fatalf("probe %d held its caller after cancellation", i+1)
		}
	}
	if got := len(probeSlots); got != 2 {
		t.Fatalf("%d probe slots held, want the 2 the cap allows while they are stuck", got)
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
