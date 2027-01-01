package routes

import (
	"context"
	"log/slog"
	"slices"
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
	run    func(ctx context.Context, owner, trackID, transcode string)

	mu   sync.Mutex
	held map[string][]*warming
}

// warming is one track being prepared, or waiting to be.
type warming struct {
	track, transcode string
	begun            bool
	cancel           context.CancelFunc
}

func newWarmer(a core.App, deps *app.Deps) *warmer {
	return &warmer{
		delay: warmAfter,
		speaks: func(owner, device string) bool {
			dev, known := deps.Devices.GetFor(owner, device)
			return known && deps.Devices.Speaks(dev.Type)
		},
		run: func(ctx context.Context, owner, trackID, transcode string) {
			ctx, cancel := context.WithTimeout(ctx, warmTimeout)
			defer cancel()
			if err := services.WarmTrack(ctx, a, deps.Registry, deps.Cache, trackID, owner, transcode); err != nil && ctx.Err() == nil {
				slog.Debug("the next track could not be prepared", "track", trackID, "error", err)
			}
		},
		held: map[string][]*warming{},
	}
}

// Warm replaces whatever was being prepared for this user, work under way
// included. Only what is being prepared for the track now playing is left to
// finish, since its own stream waits on it. A speaker is handed a converted
// stream, so the conversion is what is prepared when one plays.
func (w *warmer) Warm(owner string, devices []string, playing, trackID string) {
	transcode := ""
	for _, device := range devices {
		if w.speaks(owner, device) {
			transcode = "mp3"
			break
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	var kept []*warming
	asked := trackID == ""
	for _, work := range w.held[owner] {
		same := work.track == trackID && work.transcode == transcode
		if same || (work.begun && work.track == playing) {
			kept = append(kept, work)
			asked = asked || same
			continue
		}
		work.cancel()
	}
	if !asked {
		ctx, cancel := context.WithCancel(context.Background())
		work := &warming{track: trackID, transcode: transcode, cancel: cancel}
		kept = append(kept, work)
		go w.prepare(ctx, owner, work)
	}
	w.hold(owner, kept)
}

func (w *warmer) prepare(ctx context.Context, owner string, work *warming) {
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		work.cancel()
		w.hold(owner, slices.DeleteFunc(w.held[owner], func(other *warming) bool { return other == work }))
	}()

	select {
	case <-ctx.Done():
		return
	case <-time.After(w.delay):
	}

	w.mu.Lock()
	work.begun = ctx.Err() == nil
	w.mu.Unlock()
	if work.begun {
		w.run(ctx, owner, work.track, work.transcode)
	}
}

func (w *warmer) hold(owner string, works []*warming) {
	if len(works) == 0 {
		delete(w.held, owner)
		return
	}
	w.held[owner] = works
}
