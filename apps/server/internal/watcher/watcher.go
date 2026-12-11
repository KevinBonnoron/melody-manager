// Package watcher syncs the local provider directory into the library in real time (the Go
// counterpart of the old chokidar-based watcher).
package watcher

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
)

// Start watches the local provider's configured directory (recursively) and imports/removes
// tracks as files appear/disappear.
func Start(app core.App, taskSvc *tasks.Service) {
	var (
		current string
		watch   *fsnotify.Watcher
		stop    chan struct{}
	)
	for {
		cfg, err := pbx.ReadServerConfig(app, "local")
		if err != nil {
			slog.Warn("the local folder setting could not be read, trying again", "error", err)
			waitForChange(configRetryDelay)
			continue
		}
		dir, _ := cfg["path"].(string)
		if dir != current {
			generationMu.Lock()
			gen := generation.Add(1)
			watchedRoot = dir
			generationMu.Unlock()
			if watch != nil {
				close(stop)
				_ = watch.Close()
				watch, stop = nil, nil
			}
			current = dir
			if dir != "" {
				if w, err := fsnotify.NewWatcher(); err == nil {
					addTree(w, dir)
					stop = make(chan struct{})
					watch = w
					go run(app, w, stop, gen)
				}

				options := localScanOptions(gen)
				options.Root = dir
				services.ScanLocalTask(context.Background(), app, taskSvc, options)
			}
		}
		waitForChange(0)
	}
}

const configRetryDelay = 30 * time.Second

var configChanged = make(chan struct{}, 1)

// Nudge tells the watcher to re-read the local provider's configuration at once.
func Nudge() {
	select {
	case configChanged <- struct{}{}:
	default:
	}
}

func waitForChange(timeout time.Duration) {
	if timeout <= 0 {
		<-configChanged
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-configChanged:
	case <-timer.C:
	}
}

func run(app core.App, w *fsnotify.Watcher, stop <-chan struct{}, gen uint64) {
	for {
		select {
		case <-stop:
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			handle(app, w, ev, gen)
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

var (
	importLocal   = services.ImportLocalPath
	markPresence  = services.SetLocalFilePresence
	inMotion      = services.PathInMotion
	settle        = settled
	stat          = os.Stat
	spawn         = func(work func()) { go work() }
	scheduleRetry = func(delay time.Duration, work func()) { time.AfterFunc(delay, work) }
)

func init() {
	services.SetLocalScanDefaults(func() services.LocalScanOptions {
		generationMu.RLock()
		defer generationMu.RUnlock()
		options := localScanOptions(generation.Load())
		options.Root = watchedRoot
		return options
	})
}

func localScanOptions(gen uint64) services.LocalScanOptions {
	return services.LocalScanOptions{
		PathLock: func(path string) func() { return lockPath(gen, path) },
		Gate:     gateFor(gen),
	}
}

// generation counts the watched roots, so work scheduled for one root is dropped once another replaces it.
var generation atomic.Uint64

var generationMu sync.RWMutex
var watchedRoot string

func current(gen uint64) bool { return generation.Load() == gen }

// whileCurrent runs an update only while gen is the watched root, and holds the next root's start off until it is done.
func whileCurrent(gen uint64, update func()) {
	generationMu.RLock()
	defer generationMu.RUnlock()
	if current(gen) {
		update()
	}
}

// A replaced root never waits on an old inspection: only the write is gated.
func gateFor(gen uint64) func(write func() error) error {
	return func(write func() error) error {
		var written error
		whileCurrent(gen, func() { written = write() })
		return written
	}
}

// A path is locked within one watch generation, so a stalled read of an old root cannot hold up the same path under the new one.
type lockKey struct {
	gen  uint64
	path string
}

var pathLocks = struct {
	sync.Mutex
	held map[lockKey]*pathLock
}{held: map[lockKey]*pathLock{}}

type pathLock struct {
	sync.Mutex
	users int
}

// lockPath orders what happens to one path, so a disk check and the presence update that follows cannot straddle an import.
func lockPath(gen uint64, path string) (unlock func()) {
	key := lockKey{gen, path}
	pathLocks.Lock()
	l := pathLocks.held[key]
	if l == nil {
		l = &pathLock{}
		pathLocks.held[key] = l
	}
	l.users++
	pathLocks.Unlock()

	l.Lock()
	return func() {
		l.Unlock()
		pathLocks.Lock()
		if l.users--; l.users == 0 {
			delete(pathLocks.held, key)
		}
		pathLocks.Unlock()
	}
}

func handle(app core.App, w *fsnotify.Watcher, ev fsnotify.Event, gen uint64) {
	switch {
	case ev.Op&fsnotify.Create != 0:
		if info, err := os.Stat(ev.Name); err == nil && info.IsDir() {
			addTree(w, ev.Name)
			return
		}
		// In the worker, so a stalled path resolution cannot hold up the event loop; settling comes after.
		spawn(func() {
			if inMotion(ev.Name) {
				reconcileLater(app, ev.Name, gen)
				return
			}
			importSettled(app, ev.Name, gen, 0)
		})
	case ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0:
		// The path is checked under its lock, so a removal heard late cannot undo an import of a file recreated since.
		spawn(func() { reconcile(app, ev.Name, gen, 0) })
	}
}

func importSettled(app core.App, path string, gen uint64, attempt int) {
	settledOK, err := settle(path)
	if err != nil {
		slog.Warn("a file that appeared could not be inspected, trying again", "path", path, "error", err)
		retryReconcile(app, path, gen, attempt)
		return
	}
	if !settledOK {
		slog.Warn("a file that appeared never stopped changing", "path", path)
		return
	}
	// Artwork comes from remote requests, so it is fetched once the path is released: a removal never waits on it.
	if fetchArtwork := importLocked(app, path, gen, attempt); fetchArtwork != nil {
		fetchArtwork()
	}
}

func importLocked(app core.App, path string, gen uint64, attempt int) (fetchArtwork func()) {
	defer lockPath(gen, path)()
	// Settling and waiting for the path lock take time, in which an edit may have started moving the file.
	if inMotion(path) {
		reconcileLater(app, path, gen)
		return nil
	}
	// Reading the file can stall, so only its write waits for the root: a replaced root never waits on an old import.
	fetchArtwork, err := importLocal(context.Background(), app, path, gateFor(gen))
	switch {
	case errors.Is(err, services.ErrPathInMotion):
		reconcileLater(app, path, gen)
		return nil
	case err != nil:
		slog.Warn("importing a file that appeared failed", "path", path, "error", err)
		return nil
	}
	// The file may have gone while it was imported, and its removal been heard before the record existed.
	if _, err := stat(path); errors.Is(err, fs.ErrNotExist) {
		markGone(app, path, gen, attempt)
	}
	return fetchArtwork
}

// A path an edit holds cannot be judged gone, so it is checked again once the hold ends.
func markGone(app core.App, path string, gen uint64, attempt int) {
	_, err := markPresence(app, path, false, gateFor(gen))
	switch {
	case errors.Is(err, services.ErrPathInMotion):
		reconcileLater(app, path, gen)
	case err != nil:
		slog.Warn("marking a file gone failed", "path", path, "error", err)
		retryReconcile(app, path, gen, attempt)
	}
}

var reconcileInterval = 2 * time.Second

const reconcileRetries = 5

var deferred = struct {
	sync.Mutex
	paths    map[string]uint64
	checking map[lockKey]bool
	running  bool
}{paths: map[string]uint64{}, checking: map[lockKey]bool{}}

// The ignored event may be stale once the hold ends, so the path is checked against the disk instead of replayed.
func reconcileLater(app core.App, path string, gen uint64) {
	deferred.Lock()
	defer deferred.Unlock()
	if !current(gen) {
		return
	}
	deferred.paths[path] = gen
	if !deferred.running {
		deferred.running = true
		spawn(func() { reconcileHeld(app) })
	}
}

func reconcileHeld(app core.App) {
	for {
		time.Sleep(reconcileInterval)

		type due struct {
			path string
			gen  uint64
		}
		var batch []due
		deferred.Lock()
		for path, gen := range deferred.paths {
			key := lockKey{gen, path}
			if !current(gen) {
				delete(deferred.paths, path)
				delete(deferred.checking, key)
				continue
			}
			if !deferred.checking[key] {
				deferred.checking[key] = true
				batch = append(batch, due{path, gen})
			}
		}
		finished := len(deferred.paths) == 0
		if finished {
			deferred.running = false
		}
		deferred.Unlock()

		for _, d := range batch {
			spawn(func() { checkDeferred(app, d.path, d.gen) })
		}
		if finished {
			return
		}
	}
}

// Looked at outside the queue lock, so a stalled mount delays only its own path.
func checkDeferred(app core.App, path string, gen uint64) {
	held := current(gen) && inMotion(path)

	deferred.Lock()
	delete(deferred.checking, lockKey{gen, path})
	if deferred.paths[path] != gen || held {
		deferred.Unlock()
		return
	}
	delete(deferred.paths, path)
	deferred.Unlock()

	if current(gen) {
		reconcile(app, path, gen, 0)
	}
}

func reconcile(app core.App, path string, gen uint64, attempt int) {
	unlock := lockPath(gen, path)
	info, err := stat(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if missing {
		markGone(app, path, gen, attempt)
	}
	unlock()

	switch {
	case err == nil && !info.IsDir():
		importSettled(app, path, gen, attempt)
	case err != nil && !missing:
		slog.Warn("a path could not be inspected, trying again", "path", path, "error", err)
		retryReconcile(app, path, gen, attempt)
	}
}

func retryReconcile(app core.App, path string, gen uint64, attempt int) {
	if attempt >= reconcileRetries {
		slog.Warn("a path could not be inspected, giving up", "path", path)
		return
	}
	scheduleRetry(reconcileInterval<<attempt, func() {
		if current(gen) {
			spawn(func() { reconcile(app, path, gen, attempt+1) })
		}
	})
}

const (
	settleInterval = 500 * time.Millisecond
	settleRounds   = 6
	settleTimeout  = 30 * time.Minute
)

// settled is false, with no error, for a file that vanished or never stopped changing; an error is a failure to look.
func settled(path string) (bool, error) {
	deadline := time.Now().Add(settleTimeout)
	var last int64 = -1
	unchanged := 0
	for time.Now().Before(deadline) {
		time.Sleep(settleInterval)
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}

		if size := info.Size(); size != last || size == 0 {
			last, unchanged = size, 0
			continue
		}
		if unchanged++; unchanged >= settleRounds {
			return true, nil
		}
	}
	return false, nil
}

func addTree(w *fsnotify.Watcher, root string) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = w.Add(path)
		}
		return nil
	})
}
