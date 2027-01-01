package routes

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/KevinBonnoron/melody-manager/api/internal/app"
	"github.com/KevinBonnoron/melody-manager/api/internal/player"
)

var errBadBody = errors.New("invalid body")

func registerPlayer(se *core.ServeEvent, g *router.RouterGroup[*core.RequestEvent], deps *app.Deps) {
	library := player.NewLibrary(se.App)
	service := player.NewService(player.NewStore(se.App), newPlayout(se.App, deps), library)
	service.WarmWith(newWarmer(se.App, deps))
	deps.Player = service
	skipIgnored(se.App, service)
	se.App.OnTerminate().BindFunc(func(e *core.TerminateEvent) error {
		if err := service.Flush(); err != nil {
			slog.Warn("the playback was not written down on shutdown", "error", err)
		}
		return e.Next()
	})

	g.GET("/time", func(e *core.RequestEvent) error {
		return e.JSON(http.StatusOK, map[string]any{"now": moment(time.Now())})
	})

	g.GET("/player", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		return service.State(owner)
	}))

	g.POST("/player/play", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			Tracks []string `json:"tracks"`
			// Shuffle left out keeps the mode the listener had; true or
			// false sets it for this list.
			Shuffle *bool `json:"shuffle"`
		}
		if err := e.BindBody(&body); err != nil || len(body.Tracks) == 0 {
			return player.State{}, errBadBody
		}
		for _, id := range body.Tracks {
			if id == "" {
				return player.State{}, errBadBody
			}
		}
		// A list handed over as an album or a playlist still holds the tracks
		// the listener ignored and the ones that cannot be played: neither is
		// to be heard from there.
		wanted, err := heard(library, owner, body.Tracks)
		if err != nil {
			return player.State{}, err
		}
		if len(wanted) == 0 {
			return service.State(owner)
		}
		switch {
		case body.Shuffle == nil:
			return service.Start(e.Request.Context(), owner, wanted)
		case *body.Shuffle:
			return service.StartShuffled(e.Request.Context(), owner, wanted)
		default:
			return service.StartInOrder(e.Request.Context(), owner, wanted)
		}
	}))

	g.POST("/player/resume", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		return service.Resume(e.Request.Context(), owner)
	}))

	g.POST("/player/pause", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		return service.Pause(e.Request.Context(), owner)
	}))

	g.POST("/player/next", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		return service.Next(e.Request.Context(), owner)
	}))

	g.POST("/player/previous", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		return service.Previous(e.Request.Context(), owner)
	}))

	g.POST("/player/skip", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		trackID, err := track(e)
		if err != nil {
			return player.State{}, err
		}
		return service.Skip(e.Request.Context(), owner, trackID)
	}))

	g.POST("/player/ended", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			TrackID string `json:"trackId"`
			Cycle   int64  `json:"cycle"`
		}
		if err := e.BindBody(&body); err != nil || body.TrackID == "" {
			return player.State{}, errBadBody
		}
		return service.Ended(e.Request.Context(), owner, body.TrackID, body.Cycle)
	}))

	// Where a device has actually got to, which is the only thing that keeps the
	// record honest. Everything else about the position is worked out from how
	// long it has supposedly been playing, and a device that stops without
	// saying so leaves that sum running: a track of four minutes was found
	// seven minutes in, and nothing could be resumed from there.
	//
	// It changes nothing anyone has to be told about, so it is not an order and
	// reaches no device. Reports from paused or superseded runs are ignored.
	g.POST("/player/position", func(e *core.RequestEvent) error {
		var body struct {
			TrackID  string  `json:"trackId"`
			Position float64 `json:"position"`
			Cycle    int64   `json:"cycle"`
		}
		if err := e.BindBody(&body); err != nil || body.TrackID == "" || body.Cycle == 0 {
			return e.BadRequestError("invalid body", nil)
		}
		if err := deps.Player.SavePosition(userID(e), body.TrackID, body.Position, body.Cycle); err != nil {
			return e.InternalServerError("the position was not written down", err)
		}
		return e.JSON(http.StatusOK, map[string]any{"success": true})
	})

	g.POST("/player/seek", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			Position float64 `json:"position"`
		}
		if err := e.BindBody(&body); err != nil {
			return player.State{}, errBadBody
		}
		return service.Seek(e.Request.Context(), owner, body.Position)
	}))

	g.POST("/player/add", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body queued
		if err := e.BindBody(&body); err != nil {
			return player.State{}, errBadBody
		}
		tracks, next, err := body.parse()
		if err != nil {
			return player.State{}, err
		}
		wanted, err := heard(library, owner, tracks)
		if err != nil {
			return player.State{}, err
		}
		if len(wanted) == 0 {
			return service.State(owner)
		}
		if next {
			return service.AddNext(e.Request.Context(), owner, wanted...)
		}
		return service.Enqueue(e.Request.Context(), owner, wanted...)
	}))

	g.POST("/player/move", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			TrackID string `json:"trackId"`
			Before  string `json:"before"`
		}
		if err := e.BindBody(&body); err != nil || body.TrackID == "" {
			return player.State{}, errBadBody
		}
		return service.Move(e.Request.Context(), owner, body.TrackID, body.Before)
	}))

	g.POST("/player/remove", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		trackID, err := track(e)
		if err != nil {
			return player.State{}, err
		}
		return service.Remove(e.Request.Context(), owner, trackID)
	}))

	g.POST("/player/clear", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		return service.Clear(e.Request.Context(), owner)
	}))

	g.POST("/player/shuffle", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			Shuffle bool `json:"shuffle"`
		}
		if err := e.BindBody(&body); err != nil {
			return player.State{}, errBadBody
		}
		return service.SetShuffle(e.Request.Context(), owner, body.Shuffle)
	}))

	g.POST("/player/repeat", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			Repeat string `json:"repeat"`
		}
		if err := e.BindBody(&body); err != nil {
			return player.State{}, errBadBody
		}
		mode := player.Repeat(body.Repeat)
		if mode != player.RepeatNone && mode != player.RepeatAll && mode != player.RepeatOne {
			return player.State{}, errBadBody
		}
		return service.SetRepeat(e.Request.Context(), owner, mode)
	}))

	g.POST("/player/devices", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		var body struct {
			DeviceIDs []string `json:"deviceIds"`
		}
		if err := e.BindBody(&body); err != nil {
			return player.State{}, errBadBody
		}
		for _, id := range body.DeviceIDs {
			if err := known(deps, owner, id); err != nil {
				return player.State{}, err
			}
		}
		return service.On(e.Request.Context(), owner, body.DeviceIDs)
	}))

	g.POST("/player/join", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		id, err := device(e)
		if err != nil {
			return player.State{}, err
		}
		if err := known(deps, owner, id); err != nil {
			return player.State{}, err
		}
		return service.Join(e.Request.Context(), owner, id)
	}))

	g.POST("/player/leave", order(func(e *core.RequestEvent, owner string) (player.State, error) {
		id, err := device(e)
		if err != nil {
			return player.State{}, err
		}
		return service.Leave(e.Request.Context(), owner, id)
	}))
}

// ignoredWithin bounds how long taking an ignored track out of the playback
// may wait on the devices it has to reach.
const ignoredWithin = 15 * time.Second

// skipIgnored takes a track out of its listener's playback as soon as they say
// to ignore it: the one being played gives way to the next, and one still to
// come is no longer coming. Without it the playback only learned of the rating
// from the next list a client handed over, which took a reload.
//
// It runs apart from the request that saved the rating, which has nothing to
// wait for: the devices may be slow to answer, and the record they follow
// already tells every client what changed.
func skipIgnored(app core.App, service *player.Service) {
	skip := func(e *core.RecordEvent) error {
		owner, trackID := e.Record.GetString("user"), e.Record.GetString("track")
		if e.Record.GetString("value") == "dislike" && owner != "" && trackID != "" {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), ignoredWithin)
				defer cancel()
				if _, err := service.Remove(ctx, owner, trackID); err != nil {
					slog.Warn("an ignored track was not taken out of the playback", "user", owner, "track", trackID, "error", err)
				}
			}()
		}
		return e.Next()
	}
	app.OnRecordAfterCreateSuccess("track_ratings").BindFunc(skip)
	app.OnRecordAfterUpdateSuccess("track_ratings").BindFunc(skip)
}

// queued is what adding to the queue carries: the tracks, and whether they
// play next or after everything already there. A lone trackId is what older
// clients send, and it plays next.
type queued struct {
	TrackID string   `json:"trackId"`
	Tracks  []string `json:"tracks"`
	At      string   `json:"at"`
}

func (q queued) parse() (tracks []string, next bool, err error) {
	tracks = q.Tracks
	if q.TrackID != "" {
		tracks = append([]string{q.TrackID}, tracks...)
	}
	if len(tracks) == 0 {
		return nil, false, errBadBody
	}
	for _, id := range tracks {
		if id == "" {
			return nil, false, errBadBody
		}
	}
	switch q.At {
	case "", "next":
		return tracks, true, nil
	case "end":
		return tracks, false, nil
	}
	return nil, false, errBadBody
}

// heard leaves out the tracks the listener ignored and the ones that cannot be
// played, which are not to be heard whichever way they were handed over.
func heard(library *player.Library, owner string, tracks []string) ([]string, error) {
	ignored, err := library.Ignored(owner)
	if err != nil {
		return nil, err
	}
	unavailable, err := library.Unavailable(tracks)
	if err != nil {
		return nil, err
	}
	return without(without(tracks, ignored), unavailable), nil
}

func without(tracks []string, left map[string]bool) []string {
	kept := make([]string, 0, len(tracks))
	for _, id := range tracks {
		if !left[id] {
			kept = append(kept, id)
		}
	}
	return kept
}

func track(e *core.RequestEvent) (string, error) {
	var body struct {
		TrackID string `json:"trackId"`
	}
	if err := e.BindBody(&body); err != nil || body.TrackID == "" {
		return "", errBadBody
	}
	return body.TrackID, nil
}

func device(e *core.RequestEvent) (string, error) {
	var body struct {
		DeviceID string `json:"deviceId"`
	}
	if err := e.BindBody(&body); err != nil || body.DeviceID == "" {
		return "", errBadBody
	}
	return body.DeviceID, nil
}

// known refuses a device the server has never heard of, so that the record
// never names somewhere the sound cannot come out.
func known(deps *app.Deps, owner, id string) error {
	if id == "" {
		return errBadBody
	}
	if _, ok := deps.Devices.GetFor(owner, id); !ok {
		return player.ErrNoDevice
	}
	return nil
}

func order(run func(*core.RequestEvent, string) (player.State, error)) func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		owner := userID(e)
		if owner == "" {
			return e.UnauthorizedError("authentication required", nil)
		}

		state, err := run(e, owner)
		if err != nil {
			return playerError(e, err)
		}
		return e.JSON(http.StatusOK, playing(state))
	}
}

func playerError(e *core.RequestEvent, err error) error {
	switch {
	case errors.Is(err, errBadBody):
		return e.BadRequestError("invalid body", err)
	case errors.Is(err, player.ErrNoDevice):
		return e.NotFoundError("device not found", err)
	case errors.Is(err, player.ErrNowhereToPlay):
		return e.Error(http.StatusConflict, "there is nowhere to play this", err)
	case errors.Is(err, errNotReachable):
		return e.BadRequestError(errNotReachable.Error(), err)
	}
	return speakerError(e, err)
}

// playing is the record as a client reads it: the position it was last written
// at, the moment that was true, and the server's clock now, so that a client
// can place the playhead without trusting its own.
func playing(state player.State) map[string]any {
	list := state.List
	if list == nil {
		list = []string{}
	}
	devices := state.Devices
	if devices == nil {
		devices = []string{}
	}
	order := state.Order
	if order == nil {
		order = []int{}
	}
	return map[string]any{
		"track":      state.Track,
		"position":   state.Position,
		"positionAt": moment(state.PositionAt),
		"beganAt":    moment(state.Began),
		"playing":    state.Playing,
		"waiting":    state.Waiting,
		"devices":    devices,
		"list":       list,
		"order":      order,
		"index":      state.Index,
		"shuffle":    state.Shuffle,
		"repeat":     string(state.Repeat),
		"now":        moment(time.Now()),
	}
}

func moment(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}
