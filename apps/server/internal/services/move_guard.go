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

// holdGate keeps a hold from starting while a guarded update runs.
var holdGate sync.RWMutex

var moveGuard = struct {
	sync.Mutex
	held map[*heldMove]struct{}
}{held: map[*heldMove]struct{}{}}

func holdMoves(moves []move) (release func()) {
	paths := make([]string, 0, 2*len(moves))
	for _, m := range moves {
		paths = append(paths, m.from, m.to)
	}
	return HoldPaths(paths...)
}

// HoldPaths marks paths as in flight so the watcher ignores the churn of an edit's moves; release ends the hold.
func HoldPaths(paths ...string) (release func()) {
	h := &heldMove{}
	for _, p := range paths {
		h.paths = append(h.paths, spellings(p)...)
	}

	holdGate.Lock()
	moveGuard.Lock()
	moveGuard.held[h] = struct{}{}
	moveGuard.Unlock()
	holdGate.Unlock()

	return func() {
		moveGuard.Lock()
		h.released = true
		h.until = moveNow().Add(moveGrace)
		moveGuard.Unlock()
	}
}

// PathInMotion tells whether an edit is moving the path or a folder holding it.
func PathInMotion(path string) bool {
	spelled := spellings(path)
	now := moveNow()

	moveGuard.Lock()
	defer moveGuard.Unlock()
	for h := range moveGuard.held {
		if h.released && now.After(h.until) {
			delete(moveGuard.held, h)
			continue
		}
		for _, p := range h.paths {
			if slices.ContainsFunc(spelled, func(s string) bool { return s == p || strings.HasPrefix(s, p+string(filepath.Separator)) }) {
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
	holdGate.RLock()
	defer holdGate.RUnlock()
	if PathInMotion(path) {
		return ErrPathInMotion
	}
	return fn()
}

// A path is guarded under its literal and its resolved spelling, so a symlinked library root cannot hide a move.
func spellings(path string) []string {
	path = filepath.Clean(path)
	if resolved := physicalPath(path); resolved != path {
		return []string{path, resolved}
	}
	return []string{path}
}
