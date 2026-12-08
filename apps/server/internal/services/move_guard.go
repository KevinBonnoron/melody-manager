package services

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// moveGrace outlives the edit because the watcher hears of a move late.
var moveGrace = 30 * time.Second

// Replaceable so tests can step across the grace deadline.
var moveNow = time.Now

type heldMove struct {
	paths    []string
	released bool
	until    time.Time
}

// A write is only waited for by a hold on paths it touches, so a stalled filesystem stops nothing else.
type guardedWrite struct{ paths []string }

var moveGuard = struct {
	sync.Mutex
	held       map[*heldMove]struct{}
	writes     map[*guardedWrite]struct{}
	writesDone *sync.Cond
}{held: map[*heldMove]struct{}{}, writes: map[*guardedWrite]struct{}{}}

func init() { moveGuard.writesDone = sync.NewCond(&moveGuard.Mutex) }

// ErrEditBusy reports that a write to the files of an edit was still running, so the edit changed nothing and can be tried again.
var ErrEditBusy = errors.New("another change to these files is still running, try again")

// holdMoves reserves what an edit moves; it never waits, so a stalled write cannot hold editMu, and every other edit with it.
func holdMoves(moves []move) (release func(), err error) {
	if len(moves) == 0 {
		return func() {}, nil
	}
	paths := make([]string, 0, 2*len(moves))
	for _, m := range moves {
		paths = append(paths, m.from, m.to)
	}
	release, held := hold(paths, false)
	if !held {
		return nil, ErrEditBusy
	}

	return release, nil
}

// HoldPaths marks paths as in flight so the watcher ignores the churn of an edit's moves; release ends the hold.
func HoldPaths(paths ...string) (release func()) {
	release, _ = hold(paths, true)
	return release
}

func hold(paths []string, wait bool) (release func(), held bool) {
	h := &heldMove{}
	for _, p := range paths {
		h.paths = append(h.paths, spellings(p)...)
	}

	moveGuard.Lock()
	for touchedByAWrite(h.paths) {
		if !wait {
			moveGuard.Unlock()
			return nil, false
		}
		moveGuard.writesDone.Wait()
	}
	moveGuard.held[h] = struct{}{}
	moveGuard.Unlock()

	return func() {
		moveGuard.Lock()
		h.released = true
		h.until = moveNow().Add(moveGrace)
		moveGuard.Unlock()
	}, true
}

func touchedByAWrite(held []string) bool {
	for w := range moveGuard.writes {
		for _, p := range held {
			if slices.ContainsFunc(w.paths, func(s string) bool { return within(s, p) || within(p, s) }) {
				return true
			}
		}
	}
	return false
}

// PathInMotion tells whether an edit is moving the path or a folder holding it.
func PathInMotion(path string) bool {
	spelled := spellings(path)
	moveGuard.Lock()
	defer moveGuard.Unlock()
	return inMotion(spelled)
}

func inMotion(spelled []string) bool {
	now := moveNow()
	for h := range moveGuard.held {
		if h.released && now.After(h.until) {
			delete(moveGuard.held, h)
			continue
		}
		for _, p := range h.paths {
			if slices.ContainsFunc(spelled, func(s string) bool { return within(s, p) }) {
				return true
			}
		}
	}
	return false
}

// ErrPathInMotion reports that an edit is moving the path, so nothing may be concluded about it now.
var ErrPathInMotion = errors.New("the path is being moved by an edit")

// UnlessInMotion runs fn only while no edit holds path, and keeps any edit from holding it until fn returns.
func UnlessInMotion(path string, fn func() error) error {
	return unlessInMotionSpellings(writeSpellings(path), fn)
}

func unlessInMotionSpellings(spelled []string, fn func() error) error {
	w := &guardedWrite{paths: spelled}
	moveGuard.Lock()
	if inMotion(w.paths) {
		moveGuard.Unlock()
		return ErrPathInMotion
	}
	moveGuard.writes[w] = struct{}{}
	moveGuard.Unlock()

	defer func() {
		moveGuard.Lock()
		delete(moveGuard.writes, w)
		moveGuard.writesDone.Broadcast()
		moveGuard.Unlock()
	}()
	return fn()
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// A path is guarded under its literal and its resolved spelling, so a symlinked library root cannot hide a move.
func spellings(path string) []string {
	path = filepath.Clean(path)
	if resolved := physicalPath(path); resolved != path {
		return []string{path, resolved}
	}
	return []string{path}
}

// Intermediate links are registered so their folder cannot move mid-write; links of the path's own spelling would block everything under them.
func writeSpellings(path string) []string {
	spelled := spellings(path)
	_, _ = walkPath(filepath.Clean(path), func(step pathStep) {
		if step.link && !slices.ContainsFunc(spelled, func(s string) bool { return within(s, step.location) }) {
			spelled = append(spelled, step.location)
		}
	})

	return spelled
}
