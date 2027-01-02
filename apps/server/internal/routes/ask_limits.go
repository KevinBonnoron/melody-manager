package routes

import (
	"strconv"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

const (
	askBurst      = 40
	askRefill     = 15 * time.Second
	askConcurrent = 4
)

type askLimits struct {
	mu        sync.Mutex
	active    map[string]bool
	fullAt    map[string]time.Time
	nextClean time.Time
}

func (l *askLimits) acquire(id string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active[id] || len(l.active) >= askConcurrent {
		return time.Second
	}
	if !now.Before(l.nextClean) {
		for user, full := range l.fullAt {
			if !full.After(now) {
				delete(l.fullAt, user)
			}
		}
		l.nextClean = now.Add(time.Minute)
	}
	// Each admitted turn pushes the time of a full bucket back by one refill interval.
	full := l.fullAt[id]
	if full.Before(now) {
		full = now
	}
	if wait := full.Sub(now) - (askBurst-1)*askRefill; wait > 0 {
		return wait
	}
	l.fullAt[id] = full.Add(askRefill)
	l.active[id] = true
	return 0
}

func (l *askLimits) start(e *core.RequestEvent) error {
	if wait := l.acquire(e.Auth.Id, time.Now()); wait > 0 {
		e.Response.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
		e.Response.Header().Add("Access-Control-Expose-Headers", "Retry-After")
		return e.TooManyRequestsError("Ask Melody is busy. Try again shortly.", nil)
	}
	return nil
}

func (l *askLimits) finish(id string) {
	l.mu.Lock()
	delete(l.active, id)
	l.mu.Unlock()
}
