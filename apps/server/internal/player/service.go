package player

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
)

// ErrNoDevice is a device the record names that is not there any more. It
// leaves the set rather than staying as a name every later order fails on.
var ErrNoDevice = errors.New("device not found")

// ErrNowhereToPlay is an order that reached none of the devices it was meant
// to come out of.
var ErrNowhereToPlay = errors.New("nothing could play it")

// keepAhead is how many tracks the server keeps beyond the playhead, so that
// the list stays a list rather than becoming a copy of the library.
const keepAhead = 10

// lead is how long devices are given to be ready before the sound starts. It
// buys a slow one time to load and a far one time to be told, and it is only
// spent when there is more than one: a single device starts at once.
const lead = 700 * time.Millisecond

// Records is where the playback record lives.
type Records interface {
	Load(owner string) (State, error)
	Save(owner string, state State) error
	Report(owner string, state State) error
}

// Output carries an order to one device. Play and Resume both name the track
// and the position on purpose: a device that has been sitting idle may no
// longer hold anything it can carry on with, and only the caller knows what it
// was supposed to be playing.
type Output interface {
	// Play and Resume take the moment the sound is to start, which is what
	// several devices need to start together. A zero moment means now, which is
	// what one device on its own wants: nothing to agree with, nothing to wait
	// for.
	// They take the run of the track the device is to play, which is what the
	// device reports back when it reaches the end of it.
	Play(ctx context.Context, owner, device, trackID string, position float64, cycle int64, at time.Time) error
	Resume(ctx context.Context, owner, device, trackID string, position float64, cycle int64, at time.Time) error
	// Pause takes a moment too: devices that stop as each is told stop apart,
	// and are then out of step by the difference for the rest of the track.
	Pause(ctx context.Context, owner, device string, at time.Time) error
	Seek(ctx context.Context, owner, device, trackID string, position float64, cycle int64) error
	Playhead(owner string, state State)
}

// Continuation chooses what follows the tracks already in a list, so that
// playback does not stop at the end of whatever a client handed over.
type Continuation interface {
	More(ctx context.Context, owner string, list []string, want int) ([]string, error)
}

// Warmer gets a track ready before playback reaches it, so that the devices
// are not left waiting on its source when it starts. An empty track is nothing
// to prepare, and drops what was asked for before. It must not block.
type Warmer interface {
	Warm(owner string, devices []string, playing, trackID string)
}

// Service owns what each user is playing.
type Service struct {
	store   Records
	out     Output
	more    Continuation
	warm    Warmer
	shuffle Shuffler
	now     func() time.Time

	mu     sync.Mutex
	owners map[string]*owned
}

type owned struct {
	mu        sync.Mutex
	state     State
	loaded    bool
	unwritten bool
	warmed    string
}

func NewService(store Records, out Output, more Continuation) *Service {
	return &Service{
		store:   store,
		out:     out,
		more:    more,
		shuffle: rand.Shuffle,
		now:     time.Now,
		owners:  map[string]*owned{},
	}
}

// WarmWith has the track that follows prepared whenever an order changes it.
func (s *Service) WarmWith(w Warmer) {
	s.warm = w
}

// State is what the user is playing, without changing anything. A device the
// registry does not hold right now is left named: a browser that went away has
// already taken itself out when its stream ended, and a speaker missing from a
// sweep is usually about to be found again. One that is truly gone drops out
// when an order reaches for it, which is the moment it matters.
func (s *Service) State(owner string) (State, error) {
	h, release := s.hold(owner)
	defer release()
	return s.load(h, owner)
}

// Start begins playback on the tracks handed over, the first of them first.
func (s *Service) Start(ctx context.Context, owner string, tracks []string) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		return state.Start(tracks, now, s.shuffle)
	}, s.playing(owner))
}

// StartShuffled begins playback on the tracks handed over in a shuffled order,
// from whichever of them the shuffle puts first, and leaves shuffle on.
func (s *Service) StartShuffled(ctx context.Context, owner string, tracks []string) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		return state.StartShuffled(tracks, now, s.shuffle)
	}, s.playing(owner))
}

// StartInOrder begins playback on the tracks handed over in their order, with
// shuffle turned off.
func (s *Service) StartInOrder(ctx context.Context, owner string, tracks []string) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		return state.StartInOrder(tracks, now)
	}, s.playing(owner))
}

// Resume carries on with what was already loaded.
func (s *Service) Resume(ctx context.Context, owner string) (State, error) {
	return s.order(ctx, owner, State.Resume, func(ctx context.Context, before, after State, at time.Time) ([]string, error) {
		return s.reach(owner, func(ctx context.Context, device string, state State) error {
			return s.out.Resume(ctx, owner, device, state.Track, state.Position, state.Cycle(), at)
		})(ctx, before, after, at)
	})
}

// Pause stops without forgetting where it got to.
func (s *Service) Pause(ctx context.Context, owner string) (State, error) {
	return s.order(ctx, owner, State.Pause, func(ctx context.Context, before, after State, at time.Time) ([]string, error) {
		return s.reach(owner, func(ctx context.Context, device string, _ State) error {
			return s.out.Pause(ctx, owner, device, at)
		})(ctx, before, after, at)
	})
}

// Next is the listener asking for the track after this one.
func (s *Service) Next(ctx context.Context, owner string) (State, error) {
	return s.order(ctx, owner, State.Next, s.playing(owner))
}

// Previous steps back through the list.
func (s *Service) Previous(ctx context.Context, owner string) (State, error) {
	return s.order(ctx, owner, State.Previous, s.playing(owner))
}

// Skip puts the playhead on a track already in the list.
func (s *Service) Skip(ctx context.Context, owner, trackID string) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		return state.Skip(trackID, now)
	}, s.playing(owner))
}

// Ended is a track running out on its own, which is the only time repeating a
// single track means anything. It names the track that ended, because every
// device playing it reaches the end and says so, and the list would otherwise
// move on once per device rather than once.
func (s *Service) Ended(ctx context.Context, owner, trackID string, cycle int64) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		if trackID != "" && state.Track != trackID {
			return state
		}
		// Repeating one track answers a completion by starting the same track
		// again, so the name alone no longer tells a fresh report from the one
		// the device next to it is about to send. The run does: a device
		// reporting the end of a run that is over is reporting something that
		// has already had its answer.
		if cycle != 0 && state.Cycle() != cycle {
			return state
		}
		return state.Ended(now)
	}, s.playing(owner))
}

// Seek moves the playhead within the track being played.
func (s *Service) Seek(ctx context.Context, owner string, position float64) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		return state.Seek(position, now)
	}, s.reach(owner, func(ctx context.Context, device string, state State) error {
		return s.out.Seek(ctx, owner, device, state.Track, state.Position, state.Cycle())
	}))
}

// AddNext puts tracks straight after the one playing.
func (s *Service) AddNext(ctx context.Context, owner string, trackIDs ...string) (State, error) {
	return s.quiet(ctx, owner, func(state State, _ time.Time) State {
		return state.AddNext(trackIDs...)
	})
}

// Enqueue puts tracks after everything already in the list.
func (s *Service) Enqueue(ctx context.Context, owner string, trackIDs ...string) (State, error) {
	return s.quiet(ctx, owner, func(state State, _ time.Time) State {
		return state.Enqueue(trackIDs...)
	})
}

// Move puts a track just before another one, or at the end when before is
// empty. What is playing carries on, so no device is told anything.
func (s *Service) Move(ctx context.Context, owner, trackID, before string) (State, error) {
	return s.quiet(ctx, owner, func(state State, _ time.Time) State {
		return state.Move(trackID, before)
	})
}

// Remove drops a track from the list, which moves the playhead when the track
// dropped is the one being played.
func (s *Service) Remove(ctx context.Context, owner, trackID string) (State, error) {
	return s.order(ctx, owner, func(state State, now time.Time) State {
		return state.Remove(trackID, now)
	}, func(ctx context.Context, before, after State, at time.Time) ([]string, error) {
		if after.Track == before.Track && after.Playing == before.Playing {
			return nil, nil
		}
		return s.playing(owner)(ctx, before, after, at)
	})
}

// Clear empties the list without stopping what is playing.
func (s *Service) Clear(ctx context.Context, owner string) (State, error) {
	return s.quiet(ctx, owner, func(state State, _ time.Time) State { return state.Clear() })
}

// SetShuffle turns shuffling on or off.
func (s *Service) SetShuffle(ctx context.Context, owner string, on bool) (State, error) {
	return s.quiet(ctx, owner, func(state State, _ time.Time) State {
		return state.SetShuffle(on, s.shuffle)
	})
}

// SetRepeat says what happens when the list runs out.
func (s *Service) SetRepeat(ctx context.Context, owner string, repeat Repeat) (State, error) {
	return s.quiet(ctx, owner, func(state State, _ time.Time) State {
		return state.SetRepeat(repeat)
	})
}

// On replaces where the sound comes out, keeping the position so that what was
// playing carries on where it was. Naming nowhere is a way of stopping, not a
// failed way of playing: the sound has been sent nowhere on purpose.
func (s *Service) On(ctx context.Context, owner string, devices []string) (State, error) {
	return s.move(ctx, owner, func(state State, now time.Time) State {
		next := state.On(devices).Seek(state.PositionAtTime(now), now)
		if len(next.Devices) == 0 {
			return next.Pause(now)
		}
		return next
	})
}

// Join adds a device to the ones already playing, which is how playing in step
// on several of them starts.
func (s *Service) Join(ctx context.Context, owner, device string) (State, error) {
	return s.move(ctx, owner, func(state State, now time.Time) State {
		return state.Join(device).Seek(state.PositionAtTime(now), now)
	})
}

// Leave takes a device out. The rest carry on without it.
func (s *Service) Leave(ctx context.Context, owner, device string) (State, error) {
	return s.order(ctx, owner, func(state State, _ time.Time) State {
		return state.Leave(device)
	}, func(ctx context.Context, before, after State, _ time.Time) ([]string, error) {
		if !before.Plays(device) {
			return nil, nil
		}
		if err := s.out.Pause(ctx, owner, device, time.Time{}); err != nil && !errors.Is(err, ErrNoDevice) {
			slog.Warn("the device playback left did not stop", "device", device, "error", err)
		}
		return nil, nil
	})
}

// Finished is a device that has reached the end of what it was given, noticed
// from the outside rather than reported by a client: a speaker plays with no
// browser watching it, and nothing else would move the list on.
func (s *Service) Finished(owner, trackID string, cycle int64) error {
	state, err := s.State(owner)
	if err != nil {
		return err
	}
	// A speaker stopping near the end of a track has reached it, unless it was
	// asked to stop: the record already says so, and a pause a few seconds
	// before the end must not be read as the track running out.
	if !state.Playing {
		return nil
	}

	_, err = s.Ended(context.Background(), owner, trackID, cycle)
	return err
}

// SavePosition is a device reporting where it has got to. It takes the same
// lock as every order, because a report landing beside one would otherwise
// write back the list and the mode it read before that order changed them. A
// device reporting a different track or an earlier run, or reporting while
// playback is paused, is stale and says nothing.
//
// It is not an order: it reaches no device, and it does not begin a run, so
// the end of the run the devices were given is still recognised afterwards.
func (s *Service) SavePosition(owner, trackID string, position float64, cycle int64) error {
	h, release := s.hold(owner)
	defer release()

	state, err := s.load(h, owner)
	if err != nil {
		return err
	}
	if !state.Playing || state.Track == "" || state.Track != trackID || cycle == 0 || state.Cycle() != cycle {
		return nil
	}

	next := state.Reached(position, s.now())
	if state.Waiting {
		if err := s.store.Report(owner, next); err != nil {
			return err
		}
		h.state, h.loaded, h.unwritten = next, true, false
		return nil
	}

	h.state = next
	h.unwritten = true
	s.out.Playhead(owner, next)
	return nil
}

func (s *Service) Flush() error {
	s.mu.Lock()
	owners := make(map[string]*owned, len(s.owners))
	for owner, h := range s.owners {
		owners[owner] = h
	}
	s.mu.Unlock()

	var failed []error
	for owner, h := range owners {
		h.mu.Lock()
		if h.unwritten {
			if err := s.write(h, owner, h.state); err != nil {
				failed = append(failed, err)
			}
		}
		h.mu.Unlock()
	}
	return errors.Join(failed...)
}

func (s *Service) playing(owner string) drive {
	return func(ctx context.Context, before, after State, at time.Time) ([]string, error) {
		return s.reach(owner, func(ctx context.Context, device string, state State) error {
			if !state.Playing || state.Track == "" {
				return s.out.Pause(ctx, owner, device, at)
			}
			return s.out.Play(ctx, owner, device, state.Track, state.Position, state.Cycle(), at)
		})(ctx, before, after, at)
	}
}

// together is the moment every device is to act on, or the zero moment when
// there is only one and acting at once is better than acting late.
//
// It is decided before the state is written and the state is then expressed at
// it, so that the record says where the sound is rather than where it will be:
// writing "position P, now" while telling the devices to reach P a moment later
// leaves every reader of the record ahead of what anyone can hear.
func (s *Service) together(state State) time.Time {
	if len(state.Devices) < 2 {
		return time.Time{}
	}
	return s.now().Add(lead)
}

// reach sends one order to every device the sound comes out of. A device that
// has gone is reported so that it can leave the set; one that refuses for its
// own reasons does not stop the others from playing.
func (s *Service) reach(owner string, send func(context.Context, string, State) error) drive {
	return func(ctx context.Context, _, after State, _ time.Time) ([]string, error) {
		if len(after.Devices) == 0 {
			if after.Playing {
				return nil, ErrNowhereToPlay
			}
			return nil, nil
		}

		var gone []string
		var refused error
		heard := 0
		for _, device := range after.Devices {
			switch err := send(ctx, device, after); {
			case err == nil:
				heard++
			case errors.Is(err, ErrNoDevice):
				gone = append(gone, device)
			default:
				refused = err
			}
		}

		if heard == 0 {
			if refused == nil {
				refused = ErrNowhereToPlay
			}
			return gone, refused
		}
		if refused != nil {
			slog.Warn("a device refused an order the others took", "owner", owner, "error", refused)
		}
		return gone, nil
	}
}

type change func(State, time.Time) State

type drive func(ctx context.Context, before, after State, at time.Time) (gone []string, err error)

func (s *Service) order(ctx context.Context, owner string, apply change, send drive) (State, error) {
	h, release := s.hold(owner)
	defer release()

	state, err := s.load(h, owner)
	if err != nil {
		return State{}, err
	}

	// Applied once to learn what the order leaves behind, so that a move onto a
	// second device is given the same moment as playing on two already.
	at := s.together(apply(state, s.now()))
	when := s.now()
	if !at.IsZero() {
		when = at
	}

	next := s.stock(ctx, owner, apply(state, when))
	if next.Identical(state) {
		return state, nil
	}
	if err := s.write(h, owner, next); err != nil {
		return State{}, err
	}

	// An order that left the sound where it was has nothing to tell a device.
	// Saying it anyway restarts what is already playing, which is what every
	// device reporting the same end at the same moment would otherwise do.
	if next.Same(state) {
		s.ahead(h, owner, next)
		return next, nil
	}

	sent := next
	gone, sendErr := send(ctx, state, next, at)
	for _, device := range gone {
		next = next.Leave(device)
		slog.Info("a device was taken out of the playback", "owner", owner, "device", device, "left", len(next.Devices))
	}
	if len(next.Devices) == 0 || sendErr != nil {
		// Written down here rather than left for whoever finds the record
		// stopped: a listener whose music stops has nothing to read, and this
		// is the only place that knows it was not asked for.
		slog.Info("the playback was stopped because an order reached nobody", "owner", owner, "devices", len(next.Devices), "error", sendErr)
		next = next.Pause(s.now())
	}

	if next.Playing != sent.Playing || len(next.Devices) != len(sent.Devices) {
		if err := s.write(h, owner, next); err != nil {
			return State{}, err
		}
	}
	s.ahead(h, owner, next)
	return next, sendErr
}

// move is an order that changes where the sound comes out. What was playing
// carries on, so the devices that are new to the set are told to play and the
// ones that have left are stopped.
func (s *Service) move(ctx context.Context, owner string, apply change) (State, error) {
	return s.order(ctx, owner, apply, func(ctx context.Context, before, after State, at time.Time) ([]string, error) {
		for _, device := range before.Devices {
			if after.Plays(device) {
				continue
			}
			if err := s.out.Pause(ctx, owner, device, time.Time{}); err != nil && !errors.Is(err, ErrNoDevice) {
				slog.Warn("the device playback moved off did not stop", "device", device, "error", err)
			}
		}
		if !after.Playing {
			return nil, nil
		}
		return s.playing(owner)(ctx, before, after, at)
	})
}

func (s *Service) quiet(ctx context.Context, owner string, apply change) (State, error) {
	h, release := s.hold(owner)
	defer release()

	state, err := s.load(h, owner)
	if err != nil {
		return State{}, err
	}

	next := s.stock(ctx, owner, apply(state, s.now()))
	if err := s.write(h, owner, next); err != nil {
		return State{}, err
	}
	s.ahead(h, owner, next)
	return next, nil
}

// stock tops the list up when the playhead is running out of it. A list that
// repeats never runs out, so it is left alone.
func (s *Service) stock(ctx context.Context, owner string, state State) State {
	if s.more == nil || state.Track == "" || state.Repeat == RepeatAll {
		return state
	}
	short := keepAhead - state.Ahead()
	if short <= 0 {
		return state
	}

	found, err := s.more.More(ctx, owner, state.List, short)
	if err != nil {
		slog.Warn("the list could not be extended", "owner", owner, "error", err)
		return state
	}
	return state.Extend(found, short)
}

// ahead asks for the track that follows to be warmed when it, the one playing
// or where they play is not what was last asked for. The one playing counts
// because its own preparation is only worth finishing while it plays.
func (s *Service) ahead(h *owned, owner string, state State) {
	if s.warm == nil {
		return
	}
	track := state.Upcoming()
	key := state.Track + "\x00" + track + "\x00" + strings.Join(state.Devices, ",")
	if key == h.warmed {
		return
	}
	first := h.warmed == ""
	h.warmed = key
	if track == "" && first {
		return
	}
	s.warm.Warm(owner, state.Devices, state.Track, track)
}

// hold serialises the orders of one user, so that two arriving together do not
// each read the state before the other changes it.
func (s *Service) hold(owner string) (*owned, func()) {
	s.mu.Lock()
	h, ok := s.owners[owner]
	if !ok {
		h = &owned{}
		s.owners[owner] = h
	}
	s.mu.Unlock()

	h.mu.Lock()
	return h, h.mu.Unlock
}

func (s *Service) load(h *owned, owner string) (State, error) {
	if !h.loaded {
		state, err := s.store.Load(owner)
		if err != nil {
			return State{}, err
		}
		h.state = state
		h.loaded = true
	}
	return h.state, nil
}

func (s *Service) write(h *owned, owner string, state State) error {
	if err := s.store.Save(owner, state); err != nil {
		return err
	}
	if state.Track == "" && len(state.Devices) == 0 {
		state = State{}
	}
	h.state = state
	h.loaded = true
	h.unwritten = false
	return nil
}
