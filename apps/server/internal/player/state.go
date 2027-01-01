package player

import "time"

// Repeat says what happens when the list runs out under the playhead.
type Repeat string

const (
	RepeatNone Repeat = "none"
	RepeatAll  Repeat = "all"
	RepeatOne  Repeat = "one"
)

// Shuffler permutes n elements by swapping them, as math/rand.Shuffle does.
type Shuffler func(n int, swap func(i, j int))

// State is what one user is playing.
//
// List is the tracks in the order they were handed over or found; Order is a
// permutation of its indices, which is what shuffle rearranges, so turning
// shuffle off gives the original back. Index walks Order, never List.
//
// Devices is everywhere the sound comes out at once. One device is a set of
// one, and the empty set is a user who has not said where to play yet.
type State struct {
	Track      string
	Position   float64
	PositionAt time.Time
	// Began identifies the run, separately from the last position report. It
	// advances by at least a millisecond even when orders share a clock tick.
	Began   time.Time
	Playing bool
	// Waiting is a run the devices were told to play and none has yet said it
	// is making sound. Loading a stream takes seconds, and a record counting
	// from the order showed everyone else a playhead running over silence.
	// The first report of the run ends it.
	Waiting bool
	Devices []string
	List    []string
	Order   []int
	Index   int
	Shuffle bool
	Repeat  Repeat
}

// Sound is what the state settles to, having been repaired if it was stored
// inconsistent and reconciled with the list it walks. The track being played
// is left alone: it is not always the one the playhead sits on, since a track
// can outlive the list it came from.
func (s State) Sound() State {
	seen := make(map[int]bool, len(s.List))
	order := make([]int, 0, len(s.List))
	for _, at := range s.Order {
		if at >= 0 && at < len(s.List) && !seen[at] {
			seen[at] = true
			order = append(order, at)
		}
	}
	for at := range s.List {
		if !seen[at] {
			order = append(order, at)
		}
	}
	s.Order = order

	switch {
	case len(order) == 0:
		s.Index = 0
	case s.Index < 0:
		s.Index = 0
	case s.Index >= len(order):
		s.Index = len(order) - 1
	}

	if s.Track == "" {
		s.Track = s.Current()
	}
	if s.Repeat != RepeatAll && s.Repeat != RepeatOne {
		s.Repeat = RepeatNone
	}
	s.Devices = only(s.Devices)
	return s
}

// Cycle names one run of a track in milliseconds. Devices report the run they
// were given so stale reports cannot affect a later run of the same track.
func (s State) Cycle() int64 {
	began := s.Began
	if began.IsZero() {
		began = s.PositionAt
	}
	if began.IsZero() {
		return 0
	}
	return began.UnixMilli()
}

// Same says whether two states describe the same sound coming out of the same
// places. An order that changed none of it has nothing to tell a device, and
// telling it anyway restarts what is already playing.
func (s State) Same(other State) bool {
	if s.Track != other.Track || s.Playing != other.Playing || s.Position != other.Position || !s.PositionAt.Equal(other.PositionAt) || s.Cycle() != other.Cycle() {
		return false
	}
	if len(s.Devices) != len(other.Devices) {
		return false
	}
	for i, device := range s.Devices {
		if other.Devices[i] != device {
			return false
		}
	}
	return true
}

// Identical says whether two states are the same record. What is queued and how
// it is played can change without a device having anything to hear about it,
// and it still has to be written down.
func (s State) Identical(other State) bool {
	if !s.Same(other) || s.Index != other.Index || s.Shuffle != other.Shuffle || s.Repeat != other.Repeat {
		return false
	}
	if len(s.List) != len(other.List) || len(s.Order) != len(other.Order) {
		return false
	}
	for i, id := range s.List {
		if other.List[i] != id {
			return false
		}
	}
	for i, at := range s.Order {
		if other.Order[i] != at {
			return false
		}
	}
	return true
}

// Current is the track the playhead sits on, empty when the list is.
func (s State) Current() string {
	if s.Index < 0 || s.Index >= len(s.Order) {
		return ""
	}
	at := s.Order[s.Index]
	if at < 0 || at >= len(s.List) {
		return ""
	}
	return s.List[at]
}

// Ahead is how many tracks are left after the one playing, which is what says
// whether the list needs extending.
func (s State) Ahead() int {
	if len(s.Order) == 0 {
		return 0
	}
	return len(s.Order) - 1 - s.Index
}

// PositionAtTime is where the playhead has reached by then, which is not where
// it was last written down: a playing track has moved on since.
func (s State) PositionAtTime(now time.Time) float64 {
	// Nothing has been heard of a run still waiting, so it has not moved.
	if !s.Playing || s.Waiting || s.PositionAt.IsZero() {
		return s.Position
	}
	elapsed := now.Sub(s.PositionAt).Seconds()
	if elapsed < 0 {
		return s.Position
	}
	return s.Position + elapsed
}

func (s State) at(position float64, now time.Time) State {
	if position < 0 {
		position = 0
	}
	previous := s.Cycle()
	s.Began = now
	if !now.IsZero() && previous != 0 && now.UnixMilli() <= previous {
		s.Began = time.UnixMilli(previous + 1)
	}
	s.Position = position
	s.PositionAt = now
	// A run that is to make sound starts by waiting for it; one that is
	// stopped has nothing to wait for.
	s.Waiting = s.Playing
	return s
}

// Start is the one order that begins playback. The tracks handed over become
// the list and the first of them plays, so that "play this, from this" is not
// two orders with a gap between them.
func (s State) Start(tracks []string, now time.Time, shuffle Shuffler) State {
	tracks = only(tracks)
	if len(tracks) == 0 {
		return s.Sound()
	}

	head := tracks[0]
	s.List = tracks
	s.Order = nil
	s.Index = 0
	s = s.Sound()
	if s.Shuffle {
		s = s.reshuffle(0, shuffle)
	}
	s.Track = head
	s.Playing = true
	return s.at(0, now)
}

// StartShuffled begins playback with shuffle on and no track asked for first:
// the shuffle chooses which of them opens, as it chooses the rest.
func (s State) StartShuffled(tracks []string, now time.Time, shuffle Shuffler) State {
	tracks = only(tracks)
	if len(tracks) == 0 {
		return s.Sound()
	}

	s.List = tracks
	s.Order = nil
	s.Index = 0
	s.Shuffle = true
	s = s.Sound().reshuffle(-1, shuffle)
	s.Track = s.List[s.Order[0]]
	s.Playing = true
	return s.at(0, now)
}

// StartInOrder is Start with shuffle turned off by the same order: the tracks
// play in the order they were handed over, whatever the mode was before.
func (s State) StartInOrder(tracks []string, now time.Time) State {
	if len(only(tracks)) == 0 {
		return s.Sound()
	}
	s.Shuffle = false
	return s.Start(tracks, now, nil)
}

// Extend adds what the server found to follow, after everything in the list,
// and no more than asked for: the list is meant to stay a list rather than
// become a copy of the library.
func (s State) Extend(tracks []string, most int) State {
	s = s.Sound()
	if most <= 0 {
		return s
	}

	known := make(map[string]bool, len(s.List))
	for _, id := range s.List {
		known[id] = true
	}

	added := 0
	for _, id := range only(tracks) {
		if known[id] {
			continue
		}
		known[id] = true
		s.List = append(s.List, id)
		s.Order = append(s.Order, len(s.List)-1)
		if added++; added == most {
			break
		}
	}
	return s.Sound()
}

// AddNext puts tracks straight after the one playing rather than at the end,
// in the order given, which is what asking for them next means. A track
// already in the list moves there instead of appearing twice. When what is
// playing has outlived the list, they go in front of everything queued.
func (s State) AddNext(trackIDs ...string) State {
	s = s.Sound()
	ids := only(trackIDs)
	if len(ids) == 0 {
		return s
	}
	// With nothing to come after, the first of them would become the one
	// playing and the rest would land in front of each other.
	if s.here() < 0 {
		return s.Enqueue(ids...)
	}

	playing := s.heard()
	s, added, moved := s.taken(ids, playing)
	if len(added) == 0 {
		return s
	}

	order := make([]int, 0, len(s.List))
	slot := 0
	for i, at := range s.Order {
		if playing < 0 && i == s.Index {
			slot = len(order)
		}
		if !moved[at] {
			order = append(order, at)
		}
		if at == playing {
			slot = len(order)
		}
	}

	next := make([]int, 0, len(s.List))
	next = append(next, order[:slot]...)
	next = append(next, added...)
	next = append(next, order[slot:]...)
	s.Order = next
	if playing < 0 {
		s.Index = slot
		return s.Sound().kept()
	}
	return s.playhead(playing).Sound().kept()
}

// Enqueue puts tracks after everything already in the list, in the order
// given. A track already there moves to the end rather than appearing twice;
// the one being played stays where it is. When what is playing has outlived
// the list, the playhead stays on the first of what is queued.
func (s State) Enqueue(trackIDs ...string) State {
	s = s.Sound()
	playing := s.heard()
	s, tail, moved := s.taken(only(trackIDs), playing)
	if len(tail) == 0 {
		return s
	}

	order := make([]int, 0, len(s.List))
	first := 0
	for i, at := range s.Order {
		if i == s.Index {
			first = len(order)
		}
		if !moved[at] {
			order = append(order, at)
		}
	}
	s.Order = append(order, tail...)
	if playing < 0 {
		s.Index = first
		return s.Sound().kept()
	}
	return s.playhead(playing).Sound().kept()
}

// taken finds the places in the list of the tracks handed over, adding the
// ones it does not hold yet in the order given, and leaves out the one being
// played, which is not to be moved from under the playhead.
func (s State) taken(ids []string, playing int) (State, []int, map[int]bool) {
	listed := make(map[string]int, len(s.List))
	for i, id := range s.List {
		listed[id] = i
	}

	moved := map[int]bool{}
	var places []int
	for _, id := range ids {
		at, ok := listed[id]
		switch {
		case !ok:
			s.List = append(s.List, id)
			at = len(s.List) - 1
		case at == playing:
			continue
		}
		moved[at] = true
		places = append(places, at)
	}
	return s, places, moved
}

// Move puts a track just before another one, or at the end of the list when
// before is empty, which is what dragging it in the queue means. Tracks are
// named rather than counted, so that a move made against a list another
// device has changed since lands next to the same neighbour or not at all.
// The playhead stays on the track it was on, wherever that ends up, or on the
// first of what is queued when what is playing has outlived the list.
func (s State) Move(trackID, before string) State {
	s = s.Sound()
	if trackID == "" || trackID == before {
		return s
	}
	from, to := -1, -1
	for i, id := range s.List {
		switch id {
		case trackID:
			from = i
		case before:
			to = i
		}
	}
	if from < 0 || (before != "" && to < 0) {
		return s
	}

	playing := s.heard()
	order := make([]int, 0, len(s.Order))
	for _, at := range s.Order {
		if at != from {
			order = append(order, at)
		}
	}
	slot := len(order)
	for i, at := range order {
		if at == to {
			slot = i
			break
		}
	}

	next := make([]int, 0, len(s.Order))
	next = append(next, order[:slot]...)
	next = append(next, from)
	next = append(next, order[slot:]...)
	s.Order = next
	if playing < 0 {
		return s.Sound().kept()
	}
	return s.playhead(playing).Sound().kept()
}

// kept writes the play order into the list while shuffle is off, so that a
// list rearranged by hand is the one that comes back when shuffle is turned
// on and off again, rather than the order it was first handed over in.
func (s State) kept() State {
	if s.Shuffle {
		return s
	}
	list := make([]string, 0, len(s.Order))
	order := make([]int, 0, len(s.Order))
	for slot, at := range s.Order {
		list = append(list, s.List[at])
		order = append(order, slot)
	}
	s.List, s.Order = list, order
	return s
}

// here is the place in the list the playhead sits on, which is what identifies
// it: the track id does not, and the slot in the order moves when the order
// does.
func (s State) here() int {
	if s.Index < 0 || s.Index >= len(s.Order) {
		return -1
	}
	return s.Order[s.Index]
}

// heard is the place in the list of the track being played, or -1 when that
// track has outlived the list: the playhead then sits on the next one to come,
// which nobody has heard yet.
func (s State) heard() int {
	if s.Track == "" || s.Current() != s.Track {
		return -1
	}
	return s.here()
}

// Remove drops a track from the list. Dropping the one being played moves the
// playhead to whatever took its place, which is the next thing to hear.
func (s State) Remove(trackID string, now time.Time) State {
	s = s.Sound()
	drop := -1
	for at, id := range s.List {
		if id == trackID {
			drop = at
			break
		}
	}
	if drop < 0 {
		return s
	}

	playing := s.here() == drop
	list := append([]string(nil), s.List[:drop]...)
	s.List = append(list, s.List[drop+1:]...)

	order := make([]int, 0, len(s.List))
	for slot, at := range s.Order {
		switch {
		case at == drop:
			if slot < s.Index {
				s.Index--
			}
		case at > drop:
			order = append(order, at-1)
		default:
			order = append(order, at)
		}
	}
	s.Order = order

	s = s.Sound()
	if playing {
		s.Track = s.Current()
		if s.Track == "" {
			s.Playing = false
		}
		return s.at(0, now)
	}
	return s
}

// Clear empties the list. What is playing keeps playing; it is simply the last
// thing there is.
func (s State) Clear() State {
	s = s.Sound()
	playing := s.Track
	s.List = nil
	s.Order = nil
	s.Index = 0
	s = s.Sound()
	if playing != "" {
		s.Track = playing
	}
	return s
}

// Resume carries on from where the playhead has reached, which on something
// already playing is further along than what was last written down.
func (s State) Resume(now time.Time) State {
	s = s.Sound()
	if s.Track == "" {
		return s
	}
	position := s.PositionAtTime(now)
	s.Playing = true
	return s.at(position, now)
}

// Pause writes down where the playhead had reached before stopping it.
func (s State) Pause(now time.Time) State {
	s = s.Sound()
	position := s.PositionAtTime(now)
	s.Playing = false
	return s.at(position, now)
}

// Seek moves the playhead within the track being played.
func (s State) Seek(position float64, now time.Time) State {
	return s.Sound().at(position, now)
}

// Reached is a device saying where it has got to. It moves the playhead
// without beginning a run: the device is still playing the one it was given,
// and an end reported against that run has to still be recognised.
func (s State) Reached(position float64, now time.Time) State {
	began := s.Began
	if began.IsZero() {
		began = s.PositionAt
	}
	s = s.Sound().at(position, now)
	s.Began = began
	s.Waiting = false
	return s
}

// Next is the listener asking for the track after this one. Repeating one
// track is not an answer to that question, so it is ignored here; it is
// honoured by Ended, where it belongs.
func (s State) Next(now time.Time) State {
	s = s.Sound()
	if len(s.Order) == 0 {
		return s
	}

	// The playhead may already be sitting on something that has not been heard:
	// replacing the list under a track that carries on playing leaves it there,
	// and stepping over it would lose the first of the new list.
	if s.Current() != s.Track {
		s.Track = s.Current()
		s.Playing = true
		return s.at(0, now)
	}

	switch {
	case s.Index+1 < len(s.Order):
		s.Index++
	case s.Repeat == RepeatAll:
		s.Index = 0
	default:
		s.Playing = false
		return s.at(0, now)
	}

	s.Track = s.Current()
	s.Playing = true
	return s.at(0, now)
}

// Skip puts the playhead on a track already in the list, which is what
// clicking one in the queue means. A track that is not in the list is not a
// place to move to, and nothing happens.
func (s State) Skip(trackID string, now time.Time) State {
	s = s.Sound()
	for slot, at := range s.Order {
		if s.List[at] != trackID {
			continue
		}
		s.Index = slot
		s.Track = trackID
		s.Playing = true
		return s.at(0, now)
	}
	return s
}

// Previous steps back, or restarts the track when there is nothing behind it.
func (s State) Previous(now time.Time) State {
	s = s.Sound()
	if len(s.Order) == 0 {
		return s
	}

	switch {
	case s.Index > 0:
		s.Index--
	case s.Repeat == RepeatAll:
		s.Index = len(s.Order) - 1
	}

	s.Track = s.Current()
	s.Playing = true
	return s.at(0, now)
}

// Ended is the track running out on its own.
func (s State) Ended(now time.Time) State {
	s = s.Sound()
	if s.Repeat == RepeatOne && s.Current() != "" {
		s.Playing = true
		return s.at(0, now)
	}
	return s.Next(now)
}

// Upcoming is the track that follows when this one runs out on its own, or
// empty when playback stops there or plays the same track again.
func (s State) Upcoming() string {
	if !s.Playing || s.Track == "" {
		return ""
	}
	next := s.Ended(s.PositionAt)
	if !next.Playing || next.Track == s.Track {
		return ""
	}
	return next.Track
}

// SetShuffle rearranges the order without disturbing the track being played,
// which stays where the playhead is and is not shuffled away under it. When
// what is playing has outlived the list, nothing queued has been heard yet, so
// turning shuffle off starts again from the first of it.
func (s State) SetShuffle(on bool, shuffle Shuffler) State {
	s = s.Sound()
	if s.Shuffle == on {
		return s
	}

	at := -1
	if s.Index < len(s.Order) {
		at = s.Order[s.Index]
	}

	pending := s.heard() < 0
	s.Shuffle = on
	if !on {
		s.Order = nil
		if pending {
			s.Index = 0
			return s.Sound()
		}
		return s.Sound().playhead(at)
	}
	return s.reshuffle(at, shuffle)
}

// SetRepeat says what happens when the list runs out.
func (s State) SetRepeat(repeat Repeat) State {
	s = s.Sound()
	s.Repeat = repeat
	return s.Sound()
}

// On says where the sound comes out, replacing whatever it came out of before.
func (s State) On(devices []string) State {
	s = s.Sound()
	s.Devices = only(devices)
	return s
}

// Join adds a device to the ones already playing, which is how playing in step
// on several of them starts.
func (s State) Join(device string) State {
	s = s.Sound()
	if device == "" {
		return s
	}
	for _, id := range s.Devices {
		if id == device {
			return s
		}
	}
	s.Devices = append(s.Devices, device)
	return s
}

// Leave takes a device out, whether its owner asked or another user took it.
func (s State) Leave(device string) State {
	s = s.Sound()
	kept := make([]string, 0, len(s.Devices))
	for _, id := range s.Devices {
		if id != device {
			kept = append(kept, id)
		}
	}
	s.Devices = kept
	return s
}

// Plays says whether a device is one of the ones the sound comes out of.
func (s State) Plays(device string) bool {
	for _, id := range s.Devices {
		if id == device {
			return true
		}
	}
	return false
}

// reshuffle mixes the list and puts the track being played at the head of it,
// so that shuffling always leaves a whole list ahead rather than sometimes
// landing the playhead on the last of it.
func (s State) reshuffle(at int, shuffle Shuffler) State {
	rest := make([]int, 0, len(s.List))
	for i := range s.List {
		if i != at {
			rest = append(rest, i)
		}
	}
	if shuffle != nil {
		shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	}

	order := make([]int, 0, len(s.List))
	if at >= 0 && at < len(s.List) {
		order = append(order, at)
		if s.Track == "" {
			s.Track = s.List[at]
		}
	}
	s.Order = append(order, rest...)
	s.Index = 0
	return s
}

// playhead puts the cursor back on a place in the list rather than on a track
// id, since a list may hold the same track twice and only one of them is the
// one being played.
func (s State) playhead(at int) State {
	if at < 0 || at >= len(s.List) {
		return s
	}
	for slot, i := range s.Order {
		if i == at {
			s.Index = slot
			// The track being played is not renamed from where the playhead
			// sits: replacing the list under something still playing leaves it
			// outside, and losing that difference would have the record name a
			// track nobody is hearing.
			if s.Track == "" {
				s.Track = s.List[at]
			}
			return s
		}
	}
	return s
}

// only keeps each id once. A list never holds the same track twice, and a
// device cannot be two of the places the sound comes out of.
func only(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		kept = append(kept, id)
	}
	return kept
}
