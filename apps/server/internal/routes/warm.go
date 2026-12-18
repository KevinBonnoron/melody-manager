package routes

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/app"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
)

// warmAfter is how long the track that follows has to stay the same before it
// is prepared, so that skipping through a list does not prepare every track
// passed over.
const warmAfter = 5 * time.Second

const warmTimeout = 5 * time.Minute

// warmer prepares the track a user's playback reaches next: a browser preloads
// it as well, but a speaker is handed a stream only once its turn comes, and a
// track converted from a remote source keeps it waiting for the whole of it.
type warmer struct {
	delay  time.Duration
	speaks func(owner, device string) bool
	run    func(owner, trackID, transcode string)

	mu      sync.Mutex
	pending map[string]*time.Timer
}

func newWarmer(a core.App, deps *app.Deps) *warmer {
	return &warmer{
		delay: warmAfter,
		speaks: func(owner, device string) bool {
			dev, known := deps.Devices.GetFor(owner, device)
			return known && deps.Devices.Speaks(dev.Type)
		},
		run: func(owner, trackID, transcode string) {
			ctx, cancel := context.WithTimeout(context.Background(), warmTimeout)
			defer cancel()
			if err := services.WarmTrack(ctx, a, deps.Registry, deps.Cache, trackID, owner, transcode); err != nil {
				slog.Debug("the next track could not be prepared", "track", trackID, "error", err)
			}
		},
		pending: map[string]*time.Timer{},
	}
}

// Warm replaces whatever this user was waiting to prepare. A speaker is handed
// a converted stream, so the conversion is what is prepared when one plays.
func (w *warmer) Warm(owner string, devices []string, trackID string) {
	transcode := ""
	for _, device := range devices {
		if w.speaks(owner, device) {
			transcode = "mp3"
			break
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if held := w.pending[owner]; held != nil {
		held.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(w.delay, func() {
		w.mu.Lock()
		if w.pending[owner] == timer {
			delete(w.pending, owner)
		}
		w.mu.Unlock()
		w.run(owner, trackID, transcode)
	})
	w.pending[owner] = timer
}
