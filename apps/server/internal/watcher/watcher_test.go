package watcher

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/services"
)

type harness struct {
	t          *testing.T
	mu         sync.Mutex
	imported   []string
	gone       []string
	events     []string
	held       []string
	polls      chan string
	removed    chan string
	arrived    chan string
	settling   chan struct{}
	work       sync.WaitGroup
	retryReady <-chan struct{}
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, polls: make(chan string, 1000), removed: make(chan string, 1000), arrived: make(chan string, 100)}
	wasImport, wasMark, wasMotion, wasSettle, wasStat, wasSpawn, wasInterval, wasRetry := importLocal, markPresence, inMotion, settle, stat, spawn, reconcileInterval, scheduleRetry
	t.Cleanup(func() {
		h.release()
		h.work.Wait()
		importLocal, markPresence, inMotion, settle, stat, spawn, reconcileInterval, scheduleRetry = wasImport, wasMark, wasMotion, wasSettle, wasStat, wasSpawn, wasInterval, wasRetry
	})

	importLocal = func(_ context.Context, _ core.App, path string, gate func(func() error) error) (func(), error) {
		return nil, gate(func() error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.imported = append(h.imported, path)
			h.events = append(h.events, "import "+path)
			h.arrived <- path
			return nil
		})
	}
	markPresence = func(_ core.App, path string, present bool, gate func(func() error) error) (int, error) {
		if h.heldAt(path) {
			return 0, services.ErrPathInMotion
		}
		return 0, gate(func() error {
			h.mu.Lock()
			defer h.mu.Unlock()
			if !present {
				h.gone = append(h.gone, path)
				h.events = append(h.events, "gone "+path)
				h.removed <- path
			}
			return nil
		})
	}
	inMotion = func(path string) bool {
		if !h.heldAt(path) {
			return false
		}
		select {
		case h.polls <- path:
		default:
		}
		return true
	}
	settle = func(string) (bool, error) {
		if h.settling != nil {
			<-h.settling
		}
		return true, nil
	}
	spawn = func(work func()) {
		h.work.Add(1)
		go func() {
			defer h.work.Done()
			work()
		}()
	}
	reconcileInterval = time.Millisecond
	scheduleRetry = func(delay time.Duration, work func()) {
		h.work.Add(1)
		time.AfterFunc(delay, func() {
			if h.retryReady != nil {
				<-h.retryReady
			}
			defer h.work.Done()
			work()
		})
	}

	return h
}

func (h *harness) hold(dirs ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held = dirs
}

func (h *harness) release() { h.hold() }

func (h *harness) heldAt(path string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.held, func(dir string) bool {
		return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
	})
}

func (h *harness) polled(path string, n int) {
	h.t.Helper()
	timeout := time.After(10 * time.Second)
	for n > 0 {
		select {
		case p := <-h.polls:
			if p == path {
				n--
			}
		case <-timeout:
			h.t.Fatalf("the hold on %s was never rechecked", path)
		}
	}
}

func (h *harness) seen() (imported, gone []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.imported), slices.Clone(h.gone)
}

func (h *harness) waitGone(path string) {
	h.t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case p := <-h.removed:
			if p == path {
				return
			}
		case <-timeout:
			h.t.Fatalf("the removal of %s was never acknowledged", path)
		}
	}
}

func touch(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("audio"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func sorted(paths []string) []string {
	out := slices.Clone(paths)
	slices.Sort(out)
	return out
}

func TestEventsOnPathsAnEditIsMovingChangeNothingWhileItMoves(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	oldAlbum, newAlbum := filepath.Join(root, "Old Artist", "Album"), filepath.Join(root, "New Artist", "Album")
	moved, free := filepath.Join(newAlbum, "01.flac"), filepath.Join(root, "Free", "02.flac")
	touch(t, moved, free)

	h.hold(oldAlbum, newAlbum)
	handle(nil, nil, fsnotify.Event{Name: filepath.Join(oldAlbum, "01.flac"), Op: fsnotify.Rename}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: moved, Op: fsnotify.Create}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: filepath.Join(root, "Free", "gone.flac"), Op: fsnotify.Remove}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: free, Op: fsnotify.Create}, generation.Load())

	select {
	case <-h.arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the unguarded file was never imported")
	}
	h.polled(moved, 5)
	h.waitGone(filepath.Join(root, "Free", "gone.flac"))
	imported, gone := h.seen()
	if !slices.Equal(gone, []string{filepath.Join(root, "Free", "gone.flac")}) || !slices.Equal(imported, []string{free}) {
		t.Fatalf("imported %v, marked gone %v; only the unguarded file and removal should count while the edit moves", imported, gone)
	}
	h.release()
}

func TestPathsHeldByAnEditAreReconciledWithTheDiskOnceItEnds(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	oldAlbum, newAlbum := filepath.Join(root, "Old Artist", "Album"), filepath.Join(root, "New Artist", "Album")
	moved, added := filepath.Join(newAlbum, "01.flac"), filepath.Join(newAlbum, "03.flac")
	deleted, stale := filepath.Join(newAlbum, "02.flac"), filepath.Join(oldAlbum, "01.flac")
	touch(t, moved, added)

	h.hold(oldAlbum, newAlbum)
	handle(nil, nil, fsnotify.Event{Name: stale, Op: fsnotify.Rename}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: moved, Op: fsnotify.Create}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: deleted, Op: fsnotify.Remove}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: added, Op: fsnotify.Create}, generation.Load())
	h.polled(moved, 2)
	if imported, gone := h.seen(); len(imported) != 0 || len(gone) != 0 {
		t.Fatalf("imported %v, marked gone %v while the paths were held", imported, gone)
	}

	h.release()
	h.work.Wait()
	imported, gone := h.seen()
	if !slices.Equal(sorted(gone), sorted([]string{deleted, stale})) {
		t.Fatalf("marked gone: %v; the files missing from the disk, not the ones the events named", gone)
	}
	if !slices.Equal(sorted(imported), sorted([]string{moved, added})) {
		t.Fatalf("imported: %v; the files on the disk", imported)
	}
}

func TestAHoldStartingWhileAFileSettlesDefersItsImport(t *testing.T) {
	h := newHarness(t)
	root := t.TempDir()
	album := filepath.Join(root, "Artist", "Album")
	file := filepath.Join(album, "01.flac")
	touch(t, file)

	h.settling = make(chan struct{})
	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())

	h.hold(album)
	close(h.settling)
	h.polled(file, 3)
	if imported, _ := h.seen(); len(imported) != 0 {
		t.Fatalf("imported %v while an edit held the file", imported)
	}

	h.release()
	h.work.Wait()
	if imported, _ := h.seen(); !slices.Equal(imported, []string{file}) {
		t.Fatalf("imported %v after the hold ended, want the file once", imported)
	}
}

func TestAFileGoneWhileItWasImportedIsMarkedGone(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	importLocal = func(_ context.Context, _ core.App, path string, gate func(func() error) error) (func(), error) {
		return nil, gate(func() error { return os.Remove(path) })
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the file that vanished during its import", gone)
	}
}

func TestArtworkIsFetchedAfterThePathIsReleased(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	record := importLocal
	fetching, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	free := func() { releaseOnce.Do(func() { close(release) }) }
	defer free()
	importLocal = func(ctx context.Context, app core.App, path string, gate func(func() error) error) (func(), error) {
		if _, err := record(ctx, app, path, gate); err != nil {
			return nil, err
		}
		return func() {
			close(fetching)
			<-release
		}, nil
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	select {
	case <-fetching:
	case <-time.After(5 * time.Second):
		t.Fatal("the artwork was never fetched")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	select {
	case <-h.removed:
	case <-time.After(5 * time.Second):
		t.Fatal("the removal waited for the artwork fetch of the file's import")
	}

	free()
	h.work.Wait()
}

func TestSettledWaitsForTheWriterToFinish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "copying.mp3")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	const chunks = 5
	block := make([]byte, 4096)
	done := make(chan int64)
	go func() {
		written := int64(0)
		for range chunks {
			n, _ := f.Write(block)
			written += int64(n)
			_ = f.Sync()
			time.Sleep(400 * time.Millisecond)
		}
		_ = f.Close()
		done <- written
	}()

	if got, err := settled(path); !got || err != nil {
		t.Fatal("settled reported the file never stopped changing")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	atAnswer := info.Size()

	if final := <-done; atAnswer != final {
		t.Errorf("settled returned at %d bytes, the writer finished at %d", atAnswer, final)
	}
}

func TestSettledGivesUpOnAFileThatVanishes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.mp3")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	if got, err := settled(path); got || err != nil {
		t.Error("a file that is not there settled")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("waited %v for a file that was already gone", elapsed)
	}
}

func TestSettledDoesNotAcceptAnEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.mp3")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	answered := make(chan bool, 1)
	go func() { got, _ := settled(path); answered <- got }()

	select {
	case got := <-answered:
		t.Errorf("settled returned %v for a file with nothing in it", got)
	case <-time.After(settleInterval * (settleRounds + 2)):
	}
}

func TestAPresenceUpdateNeverOvertakesALaterImportOfTheSamePath(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	checking, release := make(chan struct{}), make(chan struct{})
	stat = func(string) (os.FileInfo, error) {
		if calls.Add(1) == 1 {
			close(checking)
			<-release
			return nil, fs.ErrNotExist
		}
		return info, nil
	}

	gen := generation.Load()
	spawn(func() { reconcile(nil, file, gen, 0) })
	<-checking
	spawn(func() { importSettled(nil, file, gen, 0) })
	time.Sleep(100 * time.Millisecond)
	close(release)
	h.work.Wait()

	h.mu.Lock()
	events := slices.Clone(h.events)
	h.mu.Unlock()
	if want := []string{"gone " + file, "import " + file}; !slices.Equal(events, want) {
		t.Fatalf("events %v, want %v: the import must come last", events, want)
	}
}

func TestDeferredWorkOfAReplacedWatchRootIsDropped(t *testing.T) {
	h := newHarness(t)
	album := filepath.Join(t.TempDir(), "Artist", "Album")
	present, missing := filepath.Join(album, "01.flac"), filepath.Join(album, "02.flac")
	touch(t, present)

	h.hold(album)
	handle(nil, nil, fsnotify.Event{Name: present, Op: fsnotify.Create}, generation.Load())
	handle(nil, nil, fsnotify.Event{Name: missing, Op: fsnotify.Remove}, generation.Load())
	generation.Add(1)
	h.release()
	h.work.Wait()

	if imported, gone := h.seen(); len(imported) != 0 || len(gone) != 0 {
		t.Fatalf("imported %v, marked gone %v for a watch root that was replaced", imported, gone)
	}
}

func TestAPathThatCannotBeInspectedIsReconciledOnceItCan(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	var calls atomic.Int32
	stat = func(string) (os.FileInfo, error) {
		if calls.Add(1) <= 2 {
			return nil, os.ErrPermission
		}
		return nil, fs.ErrNotExist
	}

	reconcile(nil, file, generation.Load(), 0)
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v after an inspection that failed for another reason", gone)
	}

	deadline := time.After(10 * time.Second)
	for {
		if _, gone := h.seen(); slices.Equal(gone, []string{file}) {
			return
		}
		select {
		case <-deadline:
			t.Fatal("the path was never reconciled after the inspection failed")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestARemovalHeardFromAReplacedWatchRootChangesNothing(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	old := generation.Load()
	generationMu.Lock()
	generation.Add(1)
	generationMu.Unlock()

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, old)
	h.work.Wait()
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v for a removal heard from the old watch root", gone)
	}
	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the removal heard from the current root", gone)
	}
}

func TestARemovalHeardForAFileThatIsThereAgainChangesNothing(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	h.work.Wait()
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v although the file is on the disk", gone)
	}
}

func TestARemovalWaitsForTheImportOfTheSamePath(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")

	unlock := lockPath(generation.Load(), file)
	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	time.Sleep(100 * time.Millisecond)
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v while another worker held the path", gone)
	}

	unlock()
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v once the path was free, want the missing file", gone)
	}
}

func TestAStaleCheckingEntryDoesNotTrapDeferredPolling(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	old := generation.Load()
	generation.Add(1)
	key := lockKey{gen: old, path: file}
	deferred.Lock()
	deferred.paths[file] = old
	deferred.checking[key] = true
	deferred.running = true
	deferred.Unlock()
	defer func() {
		deferred.Lock()
		delete(deferred.paths, file)
		delete(deferred.checking, key)
		deferred.Unlock()
	}()

	done := make(chan struct{})
	spawn(func() {
		reconcileHeld(nil)
		close(done)
	})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a stale checking entry trapped deferred queue polling")
	}
	h.work.Wait()
	deferred.Lock()
	_, queued := deferred.paths[file]
	checking := deferred.checking[key]
	running := deferred.running
	deferred.Unlock()
	if queued || checking || running {
		t.Fatalf("queued %v, checking %v, running %v; want the stale generation fully purged", queued, checking, running)
	}
	if imported, gone := h.seen(); len(imported) != 0 || len(gone) != 0 {
		t.Fatalf("imported %v, marked gone %v for a stale checking entry", imported, gone)
	}
}

func TestStaleWorkNeverEntersTheQueueOfDeferredPaths(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	old := generation.Load()
	generationMu.Lock()
	generation.Add(1)
	generationMu.Unlock()
	h.hold(file)
	reconcileLater(nil, file, generation.Load())
	latest := generation.Load()

	reconcileLater(nil, file, old)
	deferred.Lock()
	queued := deferred.paths[file]
	deferred.Unlock()
	h.release()
	h.work.Wait()
	if queued != latest {
		t.Fatalf("the queue holds generation %d for the path, want the current %d", queued, latest)
	}
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the missing file reconciled once the hold ended", gone)
	}
}

func TestAPathHeldAgainIsNotMarkedGoneByAReconciliation(t *testing.T) {
	h := newHarness(t)
	album := filepath.Join(t.TempDir(), "Artist", "Album")
	file := filepath.Join(album, "01.flac")

	h.hold(album)
	reconcile(nil, file, generation.Load(), 0)
	h.polled(file, 2)
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v while an edit held the path", gone)
	}

	h.release()
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v after the hold ended, want the missing file", gone)
	}
}

func TestAHoldStartingWhileAnImportWaitsForItsPathLockDefersIt(t *testing.T) {
	h := newHarness(t)
	album := filepath.Join(t.TempDir(), "Artist", "Album")
	file := filepath.Join(album, "01.flac")
	touch(t, file)

	unlock := lockPath(generation.Load(), file)
	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	time.Sleep(100 * time.Millisecond)
	h.hold(album)
	unlock()

	h.polled(file, 2)
	if imported, _ := h.seen(); len(imported) != 0 {
		t.Fatalf("imported %v while an edit held the file", imported)
	}

	h.release()
	h.work.Wait()
	if imported, _ := h.seen(); !slices.Equal(imported, []string{file}) {
		t.Fatalf("imported %v after the hold ended, want the file once", imported)
	}
}

func TestAnImportTheMoveGuardRefusedIsRetriedOnceTheHoldEnds(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	record := importLocal
	var calls atomic.Int32
	importLocal = func(ctx context.Context, app core.App, path string, gate func(func() error) error) (func(), error) {
		if calls.Add(1) == 1 {
			return nil, services.ErrPathInMotion
		}
		return record(ctx, app, path, gate)
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	h.work.Wait()
	if imported, _ := h.seen(); !slices.Equal(imported, []string{file}) || calls.Load() != 2 {
		t.Fatalf("imported %v after %d attempts, want the file once on the second", imported, calls.Load())
	}
}

func TestARemovalTheMoveGuardRefusedIsRetriedOnceTheHoldEnds(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	record := markPresence
	var calls atomic.Int32
	markPresence = func(app core.App, path string, present bool, gate func(func() error) error) (int, error) {
		if calls.Add(1) == 1 {
			return 0, services.ErrPathInMotion
		}
		return record(app, path, present, gate)
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) || calls.Load() != 2 {
		t.Fatalf("marked gone %v after %d attempts, want the file once on the second", gone, calls.Load())
	}
}

func TestARemovalWhosePresenceInspectionFailsIsRetried(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	record := markPresence
	var calls atomic.Int32
	second, releaseSecond := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSecond) }) }
	defer release()
	markPresence = func(app core.App, path string, present bool, gate func(func() error) error) (int, error) {
		if calls.Add(1) == 1 {
			return 0, os.ErrPermission
		}
		close(second)
		<-releaseSecond
		return record(app, path, present, gate)
	}

	reconcile(nil, file, generation.Load(), 0)
	select {
	case <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("the failed presence inspection was not retried")
	}
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v after the second filesystem inspection failed", gone)
	}
	release()
	done := make(chan struct{})
	go func() { h.work.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the failed presence inspection was not retried")
	}
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) || calls.Load() != 2 {
		t.Fatalf("marked gone %v after %d attempts, want the file once on the second", gone, calls.Load())
	}
}

func TestAFileThatCannotBeInspectedWhileSettlingIsRetriedAndThenImported(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	var calls atomic.Int32
	settle = func(string) (bool, error) {
		if calls.Add(1) <= 2 {
			return false, os.ErrPermission
		}
		return true, nil
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	select {
	case <-h.arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the file was never imported after its inspection failed")
	}
	if imported, _ := h.seen(); !slices.Equal(imported, []string{file}) || calls.Load() != 3 {
		t.Fatalf("imported %v after %d settling attempts, want the file once on the third", imported, calls.Load())
	}
}

func TestAFileThatNeverCanBeInspectedWhileSettlingIsGivenUpOn(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	var calls atomic.Int32
	settle = func(string) (bool, error) {
		calls.Add(1)
		return false, os.ErrPermission
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	deadline := time.After(10 * time.Second)
	for calls.Load() < reconcileRetries+1 {
		select {
		case <-deadline:
			t.Fatalf("only %d settling attempts were made", calls.Load())
		case <-time.After(time.Millisecond):
		}
	}
	h.work.Wait()
	if imported, _ := h.seen(); len(imported) != 0 || calls.Load() != reconcileRetries+1 {
		t.Fatalf("imported %v after %d attempts, want none and %d attempts", imported, calls.Load(), reconcileRetries+1)
	}
}

func TestAPendingRetryIsDrainedWithTheWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		file := filepath.Join(t.TempDir(), "01.flac")
		var calls atomic.Int32
		stat = func(string) (os.FileInfo, error) {
			if calls.Add(1) == 1 {
				return nil, os.ErrPermission
			}
			return nil, fs.ErrNotExist
		}
		ready := make(chan struct{})
		h.retryReady = ready
		var once sync.Once
		release := func() { once.Do(func() { close(ready) }) }
		defer release()

		reconcile(nil, file, generation.Load(), 0)
		done := make(chan struct{})
		go func() {
			h.work.Wait()
			close(done)
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("the work wait returned while a retry callback was still pending")
		default:
		}
		release()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the pending retry was never drained")
		}
		if _, gone := h.seen(); !slices.Equal(gone, []string{file}) || calls.Load() != 2 {
			t.Fatalf("marked gone %v after %d inspections, want the file once on the second", gone, calls.Load())
		}
	})
}

func TestAStalledImportDoesNotBlockTheReplacementOfTheWatchedRoot(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	reading, release := make(chan struct{}), make(chan struct{})
	record := importLocal
	importLocal = func(ctx context.Context, app core.App, path string, gate func(func() error) error) (func(), error) {
		close(reading)
		<-release
		return record(ctx, app, path, gate)
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	<-reading
	replaced := make(chan struct{})
	go func() {
		generationMu.Lock()
		generation.Add(1)
		generationMu.Unlock()
		close(replaced)
	}()
	select {
	case <-replaced:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the new watch root waited for an import of the old one that was still reading its file")
	}

	close(release)
	h.work.Wait()
	if imported, _ := h.seen(); len(imported) != 0 {
		t.Fatalf("imported %v into the library after the root had been replaced", imported)
	}
}

func TestAStalledCheckAfterAnImportDoesNotBlockTheReplacementOfTheWatchedRoot(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	touch(t, file)
	checking, release := make(chan struct{}), make(chan struct{})
	stat = func(string) (os.FileInfo, error) {
		close(checking)
		<-release
		return nil, fs.ErrNotExist
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Create}, generation.Load())
	<-checking
	replaced := make(chan struct{})
	go func() {
		generationMu.Lock()
		generation.Add(1)
		generationMu.Unlock()
		close(replaced)
	}()
	select {
	case <-replaced:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the new watch root waited for a stat of the old one")
	}

	close(release)
	h.work.Wait()
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v for a root that had been replaced", gone)
	}
}

func TestAStalledImportOfAnOldRootDoesNotHoldUpTheSamePathUnderTheNewOne(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")

	unlock := lockPath(generation.Load(), file)
	defer unlock()
	generationMu.Lock()
	generation.Add(1)
	generationMu.Unlock()

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	done := make(chan struct{})
	go func() { h.work.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the removal under the new root waited for the stalled work of the old one")
	}
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the missing file", gone)
	}
}

func TestAStalledPathGuardOnARemovalDoesNotBlockTheReplacementOfTheWatchedRoot(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	inspecting, release := make(chan struct{}), make(chan struct{})
	record := markPresence
	markPresence = func(app core.App, path string, present bool, gate func(func() error) error) (int, error) {
		close(inspecting)
		<-release
		return record(app, path, present, gate)
	}

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	<-inspecting
	replaced := make(chan struct{})
	go func() {
		generationMu.Lock()
		generation.Add(1)
		generationMu.Unlock()
		close(replaced)
	}()
	select {
	case <-replaced:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the new watch root waited for the path guard of the old one")
	}

	close(release)
	h.work.Wait()
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v for a root that had been replaced", gone)
	}
}

func TestAStalledCheckOfOneDeferredPathHoldsUpNeitherTheQueueNorTheOtherPaths(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	stalled, free, entering := filepath.Join(dir, "stalled.flac"), filepath.Join(dir, "free.flac"), filepath.Join(dir, "entering.flac")
	release := make(chan struct{})
	inMotion = func(path string) bool {
		if path == stalled {
			<-release
		}
		return false
	}
	gen := generation.Load()
	reconcileLater(nil, stalled, gen)
	reconcileLater(nil, free, gen)

	queued := make(chan struct{})
	go func() { reconcileLater(nil, entering, gen); close(queued) }()
	select {
	case <-queued:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("a path could not enter the queue while another was being looked at")
	}
	deadline := time.After(5 * time.Second)
	for {
		if _, gone := h.seen(); slices.Contains(gone, free) {
			break
		}
		select {
		case <-deadline:
			close(release)
			t.Fatal("a path waited behind another whose check stalled")
		case <-time.After(time.Millisecond):
		}
	}

	close(release)
	h.work.Wait()
	if _, gone := h.seen(); !slices.Contains(gone, stalled) {
		t.Fatalf("marked gone %v, want the stalled path once its check returned", gone)
	}
}

func TestAStalledMotionCheckOnANewFileDoesNotHoldUpTheEventLoop(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	stalled, removed := filepath.Join(dir, "stalled.flac"), filepath.Join(dir, "removed.flac")
	touch(t, stalled)
	entered, release := make(chan struct{}), make(chan struct{})
	var enter, once sync.Once
	defer once.Do(func() { close(release) })
	inMotion = func(path string) bool {
		if path == stalled {
			enter.Do(func() { close(entered) })
			<-release
		}
		return false
	}

	gen := generation.Load()
	dispatched := make(chan struct{})
	var dispatch sync.WaitGroup
	// Registered after the harness's cleanup, so it runs first: dispatch is joined before the hooks are restored.
	t.Cleanup(dispatch.Wait)
	dispatch.Add(1)
	go func() {
		defer dispatch.Done()
		handle(nil, nil, fsnotify.Event{Name: stalled, Op: fsnotify.Create}, gen)
		handle(nil, nil, fsnotify.Event{Name: removed, Op: fsnotify.Remove}, gen)
		close(dispatched)
	}()
	select {
	case <-dispatched:
	case <-time.After(5 * time.Second):
		t.Fatal("an event waited behind the motion check of a new file")
	}
	<-entered
	deadline := time.After(5 * time.Second)
	for {
		if _, gone := h.seen(); slices.Contains(gone, removed) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the removal of another file waited for the motion check of a new one")
		case <-time.After(time.Millisecond):
		}
	}

	once.Do(func() { close(release) })
	h.work.Wait()
	if imported, _ := h.seen(); !slices.Equal(imported, []string{stalled}) {
		t.Fatalf("imported %v, want the new file once its check returned", imported)
	}
}

func TestAStalledCheckOfAnOldRootDoesNotBlockTheSamePathUnderTheNewOne(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	var once sync.Once
	defer once.Do(func() { close(release) })
	inMotion = func(string) bool {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return false
	}

	old := generation.Load()
	reconcileLater(nil, file, old)
	<-entered
	generationMu.Lock()
	generation.Add(1)
	generationMu.Unlock()
	reconcileLater(nil, file, generation.Load())

	deadline := time.After(5 * time.Second)
	for {
		if _, gone := h.seen(); slices.Equal(gone, []string{file}) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the path under the new root waited for the stalled check of the old one")
		case <-time.After(time.Millisecond):
		}
	}

	once.Do(func() { close(release) })
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the missing file once, not again for the old root", gone)
	}
}

func TestScanAdmissionKeepsStaleWorkOutOfTheReplacementRoot(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	old := generation.Load()
	options := localScanOptions(old)

	generationMu.Lock()
	generation.Add(1)
	generationMu.Unlock()
	unlockOld := options.PathLock(file)
	defer unlockOld()
	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, generation.Load())
	done := make(chan struct{})
	go func() { h.work.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the replacement root waited for a stale scan's delayed admission")
	}
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the replacement root independent of the stale scan lock", gone)
	}

	written := false
	if err := options.Gate(func() error { written = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if written {
		t.Fatal("the stale scan generation committed a write")
	}
}

func TestActiveScanAndWatcherShareRootAdmission(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "01.flac")
	gen := generation.Load()
	options := localScanOptions(gen)
	unlock := options.PathLock(file)
	var unlockOnce sync.Once
	release := func() { unlockOnce.Do(unlock) }
	defer release()

	handle(nil, nil, fsnotify.Event{Name: file, Op: fsnotify.Remove}, gen)
	deadline := time.After(5 * time.Second)
	for {
		pathLocks.Lock()
		waiting := pathLocks.held[lockKey{gen, file}].users == 2
		pathLocks.Unlock()
		if waiting {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the watcher did not join the active scan's path admission")
		case <-time.After(time.Millisecond):
		}
	}
	if _, gone := h.seen(); len(gone) != 0 {
		t.Fatalf("marked gone %v while the active scan held root admission", gone)
	}
	release()
	h.work.Wait()
	if _, gone := h.seen(); !slices.Equal(gone, []string{file}) {
		t.Fatalf("marked gone %v, want the removal after active scan admission", gone)
	}
}
