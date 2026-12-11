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

type controlledDeadlineContext struct {
	context.Context
	done chan struct{}
}

func (c *controlledDeadlineContext) Done() <-chan struct{} { return c.done }

func (c *controlledDeadlineContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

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
	ctx := &controlledDeadlineContext{Context: context.Background(), done: make(chan struct{})}
	var stopOnce sync.Once
	stop := func() { stopOnce.Do(func() { close(ctx.done) }) }
	wasOutput := probeOutput
	workerDone := make(chan struct{})
	probeOutput = func(ctx context.Context, input string) ([]byte, error) {
		defer close(workerDone)
		return wasOutput(ctx, input)
	}
	result := make(chan error, 1)
	returned := make(chan struct{})
	t.Cleanup(func() {
		stop()
		select {
		case <-returned:
		case <-time.After(testWait):
			t.Error("the probe caller did not exit")
		}
		select {
		case <-workerDone:
		case <-time.After(testWait):
			t.Error("the probe process worker did not exit")
		}
		probeOutput = wasOutput
	})
	go func() {
		defer close(returned)
		_, err := ProbeDuration(ctx, "stalled.flac")
		result <- err
	}()
	select {
	case <-childStarted:
	case <-time.After(testWait):
		t.Fatal("the stalled probe did not report starting")
	}
	stop()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want the probe deadline", err)
		}
	case <-time.After(testWait):
		t.Fatal("the probe did not return after its deadline")
	}
}

func TestProbeDurationAppliesItsOwnTimeout(t *testing.T) {
	wasTimeout, wasOutput := probeTimeout, probeOutput
	probeTimeout = 20 * time.Millisecond
	release := make(chan struct{})
	entered := make(chan bool, 1)
	workerDone, callerDone := make(chan struct{}), make(chan struct{})
	probeOutput = func(ctx context.Context, _ string) ([]byte, error) {
		defer close(workerDone)
		_, bounded := ctx.Deadline()
		entered <- bounded
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return nil, errors.New("cleanup")
		}
	}
	t.Cleanup(func() {
		close(release)
		for _, done := range []<-chan struct{}{workerDone, callerDone} {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("the timed probe did not exit")
			}
		}
		probeTimeout, probeOutput = wasTimeout, wasOutput
	})
	result := make(chan error, 1)
	go func() {
		defer close(callerDone)
		_, err := ProbeDuration(context.Background(), "stalled.flac")
		result <- err
	}()
	select {
	case bounded := <-entered:
		if !bounded {
			t.Fatal("the probe worker has no internal deadline")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the probe worker did not start")
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want the internal probe timeout", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the internal probe timeout did not end its caller")
	}
}

func TestAProbeThatOutlivesItsKillDoesNotHoldItsCallerOrAccumulate(t *testing.T) {
	wasTimeout, wasOutput, wasSlots := probeTimeout, probeOutput, probeSlots
	probeTimeout = 10 * time.Second
	probeSlots = make(chan struct{}, 2)
	release := make(chan struct{})
	entered := make(chan struct{}, 4)
	var callers sync.WaitGroup
	var started atomic.Int32
	probeOutput = func(context.Context, string) ([]byte, error) {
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
			callers.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(testWait):
			t.Error("probe callers did not exit")
		}
		// A worker holds its slot until its probeOutput call returns, so taking every slot proves no worker is left to read the hook, however early the test ended.
		for range cap(probeSlots) {
			select {
			case probeSlots <- struct{}{}:
			case <-time.After(testWait):
				t.Error("a probe worker did not exit")
			}
		}
		probeTimeout, probeOutput, probeSlots = wasTimeout, wasOutput, wasSlots
	})

	for i := range 4 {
		ctx, cancel := context.WithCancel(context.Background())
		result := make(chan error, 1)
		callers.Add(1)
		go func() {
			defer callers.Done()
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
	probeSlots, probeGroupSize = make(chan struct{}, 8), 2
	release := make(chan struct{})
	entered := make(chan struct{}, 2)
	var stuck atomic.Int32
	var workers, callers sync.WaitGroup
	var workerMu sync.Mutex
	acceptWorkers := true
	launched, observed := 0, 0
	probeOutput = func(_ context.Context, input string) ([]byte, error) {
		if strings.HasPrefix(input, "/stalled/") {
			workerMu.Lock()
			if !acceptWorkers {
				workerMu.Unlock()
				return nil, errors.New("gone")
			}
			workers.Add(1)
			workerMu.Unlock()
			defer workers.Done()
			stuck.Add(1)
			entered <- struct{}{}
			<-release
			return nil, errors.New("gone")
		}
		return []byte("12.5\n"), nil
	}
	const testWait = 2 * time.Second
	t.Cleanup(func() {
		close(release)
		if observed < launched {
			timer := time.NewTimer(testWait)
			defer timer.Stop()
			for observed < launched {
				select {
				case <-entered:
					observed++
				case <-timer.C:
					t.Error("a launched probe worker did not report starting")
					observed = launched
				}
			}
		}
		workerMu.Lock()
		acceptWorkers = false
		workerMu.Unlock()
		done := make(chan struct{})
		go func() {
			callers.Wait()
			workers.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(testWait):
			t.Error("the stalled probe callers or workers did not exit")
		}
		probeOutput, probeSlots, probeGroupSize = wasOutput, wasSlots, wasSize
		probeGroups.Lock()
		probeGroups.slots = wasGroups
		probeGroups.Unlock()
	})

	stalled := WithProbeGroup(context.Background(), "/stalled")
	healthy := WithProbeGroup(context.Background(), "/healthy")
	for i := range 2 {
		ctx, cancel := context.WithCancel(stalled)
		result := make(chan error, 1)
		callers.Add(1)
		launched++
		go func() {
			defer callers.Done()
			_, err := ProbeDuration(ctx, "/stalled/a.flac")
			result <- err
		}()
		select {
		case <-entered:
			observed++
		case err := <-result:
			cancel()
			t.Fatalf("stalled probe %d returned %v before its worker started", i+1, err)
		case <-time.After(testWait):
			cancel()
			t.Fatalf("stalled probe %d did not start", i+1)
		}
		cancel()
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("stalled probe %d returned %v, want cancellation", i+1, err)
			}
		case <-time.After(testWait):
			t.Fatalf("stalled probe %d did not return after cancellation", i+1)
		}
	}

	busyCtx, cancelBusy := context.WithCancel(stalled)
	defer cancelBusy()
	busy := make(chan error, 1)
	callers.Add(1)
	go func() {
		defer callers.Done()
		_, err := ProbeDuration(busyCtx, "/stalled/b.flac")
		busy <- err
	}()
	select {
	case err := <-busy:
		if !errors.Is(err, ErrProbesBusy) {
			t.Fatalf("got %v, want the exhausted root refused", err)
		}
	case <-time.After(testWait):
		t.Fatal("the exhausted root did not refuse its next probe")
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
