package player

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

type records struct {
	mu      sync.Mutex
	state   State
	saves   int
	loads   int
	loadErr error
	saveErr error
	onSave  func(State)
}

func (r *records) Load(string) (State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loads++
	return r.state, r.loadErr
}

func (r *records) Save(_ string, state State) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr != nil {
		return r.saveErr
	}
	if r.onSave != nil {
		r.onSave(state)
	}
	r.state = state
	r.saves++
	return nil
}

func (r *records) Report(_ string, state State) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr != nil {
		return r.saveErr
	}
	r.state.Position, r.state.PositionAt, r.state.Waiting = state.Position, state.PositionAt, state.Waiting
	r.saves++
	return nil
}

type call struct {
	kind     string
	device   string
	trackID  string
	position float64
	start    time.Time
}

type head struct {
	owner string
	state State
}

type output struct {
	mu       sync.Mutex
	calls    []call
	runs     []int64
	heads    []head
	errs     map[string]error
	delay    time.Duration
	inFlight int
	atOnce   int
}

func (o *output) record(c call) error {
	o.mu.Lock()
	o.inFlight++
	if o.inFlight > o.atOnce {
		o.atOnce = o.inFlight
	}
	o.mu.Unlock()

	if o.delay > 0 {
		time.Sleep(o.delay)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.inFlight--
	o.calls = append(o.calls, c)
	return o.errs[c.device]
}

func (o *output) Play(_ context.Context, _, device, trackID string, position float64, cycle int64, start time.Time) error {
	o.run(cycle)
	return o.record(call{kind: "play", device: device, trackID: trackID, position: position, start: start})
}

func (o *output) Resume(_ context.Context, _, device, trackID string, position float64, cycle int64, start time.Time) error {
	o.run(cycle)
	return o.record(call{kind: "resume", device: device, trackID: trackID, position: position, start: start})
}

func (o *output) run(cycle int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.runs = append(o.runs, cycle)
}

func (o *output) cycles() []int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]int64(nil), o.runs...)
}

func (o *output) Pause(_ context.Context, _, device string, stop time.Time) error {
	return o.record(call{kind: "pause", device: device, start: stop})
}

func (o *output) Seek(_ context.Context, _, device, _ string, position float64, cycle int64) error {
	o.run(cycle)
	return o.record(call{kind: "seek", device: device, position: position})
}

func (o *output) Playhead(owner string, state State) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.heads = append(o.heads, head{owner: owner, state: state})
}

func (o *output) playheads() []head {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]head(nil), o.heads...)
}

func (o *output) seen() []call {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]call(nil), o.calls...)
}

func (o *output) to(device string) []call {
	out := []call{}
	for _, c := range o.seen() {
		if c.device == device {
			out = append(out, c)
		}
	}
	return out
}

type supply struct {
	tracks []string
	asked  int
	want   int
	err    error
}

func (s *supply) More(_ context.Context, _ string, _ []string, want int) ([]string, error) {
	s.asked++
	s.want = want
	return s.tracks, s.err
}

func service(state State) (*Service, *records, *output, *supply) {
	store := &records{state: state}
	out := &output{errs: map[string]error{}}
	more := &supply{}
	svc := NewService(store, out, more)
	svc.now = func() time.Time { return epoch }
	svc.shuffle = reverse
	return svc, store, out, more
}

type warmed struct {
	mu    sync.Mutex
	asked []string
}

func (w *warmed) Warm(_ string, devices []string, _, trackID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, trackID+"@"+fmt.Sprint(devices))
}

func (w *warmed) seen() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.asked...)
}

func TestStartingWarmsTheTrackThatFollows(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &warmed{}
	svc.WarmWith(warm)
	if _, err := svc.Start(context.Background(), "u1", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	if got := warm.seen(); !reflect.DeepEqual(got, []string{"b@[phone]"}) {
		t.Fatalf("warmed %v", got)
	}
}

func TestATrackIsWarmedOnceWhileItStaysNext(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &warmed{}
	svc.WarmWith(warm)
	ctx := context.Background()
	if _, err := svc.Start(ctx, "u1", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Seek(ctx, "u1", 30); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Next(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if got := warm.seen(); !reflect.DeepEqual(got, []string{"b@[phone]", "c@[phone]"}) {
		t.Fatalf("warmed %v", got)
	}
}

// playings keeps what was playing each time something was asked to be warmed.
type playings struct{ seen []string }

func (p *playings) Warm(_ string, _ []string, playing, trackID string) {
	p.seen = append(p.seen, playing+">"+trackID)
}

func TestReplacingOnlyTheCurrentTrackIsHeardByTheWarmer(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &playings{}
	svc.WarmWith(warm)
	ctx := context.Background()
	if _, err := svc.Start(ctx, "u1", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Next(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Start(ctx, "u1", []string{"d", "c"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a>b", "b>c", "d>c"}; !reflect.DeepEqual(warm.seen, want) {
		t.Fatalf("warmed %v, want %v", warm.seen, want)
	}
}

func TestAQueueEditWarmsWhatNowFollows(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &warmed{}
	svc.WarmWith(warm)
	ctx := context.Background()
	if _, err := svc.Start(ctx, "u1", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddNext(ctx, "u1", "c"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Remove(ctx, "u1", "c"); err != nil {
		t.Fatal(err)
	}
	if got := warm.seen(); !reflect.DeepEqual(got, []string{"b@[phone]", "c@[phone]", "b@[phone]"}) {
		t.Fatalf("warmed %v", got)
	}
}

func TestMovingToASpeakerWarmsTheNextTrackAgain(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &warmed{}
	svc.WarmWith(warm)
	ctx := context.Background()
	if _, err := svc.Start(ctx, "u1", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.On(ctx, "u1", []string{"sonos"}); err != nil {
		t.Fatal(err)
	}
	if got := warm.seen(); !reflect.DeepEqual(got, []string{"b@[phone]", "b@[sonos]"}) {
		t.Fatalf("warmed %v", got)
	}
}

func TestPausingDropsWhatWasBeingWarmed(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &warmed{}
	svc.WarmWith(warm)
	ctx := context.Background()
	if _, err := svc.Start(ctx, "u1", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Pause(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resume(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if got := warm.seen(); !reflect.DeepEqual(got, []string{"b@[phone]", "@[phone]", "b@[phone]"}) {
		t.Fatalf("warmed %v", got)
	}
}

func TestNothingIsWarmedWhenNothingFollows(t *testing.T) {
	svc, _, _, _ := service(State{Devices: []string{"phone"}})
	warm := &warmed{}
	svc.WarmWith(warm)
	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if got := warm.seen(); len(got) != 0 {
		t.Fatalf("warmed %v", got)
	}
}

func TestStartTellsEveryDeviceTheSoundComesOutOf(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos", "phone"}})
	if _, err := svc.Start(context.Background(), "u1", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}

	got := out.seen()
	if len(got) != 2 {
		t.Fatalf("calls = %+v", got)
	}
	for _, c := range got {
		if c.kind != "play" || c.trackID != "a" {
			t.Fatalf("call = %+v", c)
		}
	}
	if store.state.Track != "a" || !store.state.Playing {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestStartShuffledTellsTheDevicesTheTrackTheShuffleChose(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}})
	if _, err := svc.StartShuffled(context.Background(), "u1", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}

	got := out.seen()
	if len(got) != 1 || got[0].kind != "play" || got[0].trackID != "c" {
		t.Fatalf("calls = %+v", got)
	}
	if store.state.Track != "c" || !store.state.Playing || !store.state.Shuffle {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestStartInOrderTurnsShuffleOffInTheSameOrder(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"x", "y"}, Track: "x", Shuffle: true})
	if _, err := svc.StartInOrder(context.Background(), "u1", []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}

	got := out.seen()
	if len(got) != 1 || got[0].kind != "play" || got[0].trackID != "a" {
		t.Fatalf("calls = %+v", got)
	}
	if store.state.Track != "a" || !store.state.Playing || store.state.Shuffle {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestADeviceThatHasGoneLeavesTheSetAndTheRestCarryOn(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a"})
	out.errs["sonos"] = ErrNoDevice

	state, err := svc.Resume(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.Devices, []string{"phone"}) {
		t.Fatalf("devices = %v", state.Devices)
	}
	if !state.Playing {
		t.Fatal("playback stopped when one device went")
	}
	if !reflect.DeepEqual(store.state.Devices, []string{"phone"}) {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestWhenEveryDeviceHasGoneThereIsNowhereToPlay(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a"})
	out.errs["sonos"] = ErrNoDevice

	state, err := svc.Resume(context.Background(), "u1")
	if !errors.Is(err, ErrNowhereToPlay) {
		t.Fatalf("error = %v", err)
	}
	if state.Playing || len(state.Devices) != 0 {
		t.Fatalf("state = %+v", state)
	}
	if store.state.Playing {
		t.Fatalf("stored as playing: %+v", store.state)
	}
}

func TestADeviceRefusingDoesNotStopTheOthers(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a"})
	out.errs["sonos"] = errors.New("the speaker is busy")

	state, err := svc.Resume(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if !state.Playing {
		t.Fatal("stopped because one device refused")
	}
	if !reflect.DeepEqual(state.Devices, []string{"sonos", "phone"}) {
		t.Fatalf("devices = %v", state.Devices)
	}
}

func TestResumeTellsEachDeviceWhatItIsSupposedToBePlaying(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Position: 62})
	if _, err := svc.Resume(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 1 || got[0] != (call{kind: "resume", device: "sonos", trackID: "a", position: 62}) {
		t.Fatalf("calls = %+v", got)
	}
}

func TestPauseWritesDownWhereItGotTo(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Position: 10, PositionAt: epoch.Add(-30 * time.Second), Playing: true})
	if _, err := svc.Pause(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 1 || got[0].kind != "pause" {
		t.Fatalf("calls = %+v", got)
	}
	if store.state.Position != 40 || store.state.Playing {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestMovingToOtherDevicesStopsTheOldAndStartsTheNew(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"browser"}, List: []string{"a"}, Track: "a", Position: 10, PositionAt: epoch.Add(-20 * time.Second), Playing: true})
	if _, err := svc.On(context.Background(), "u1", []string{"sonos"}); err != nil {
		t.Fatal(err)
	}

	if got := out.to("browser"); len(got) != 1 || got[0].kind != "pause" {
		t.Fatalf("the old device was not stopped: %+v", got)
	}
	if got := out.to("sonos"); len(got) != 1 || got[0] != (call{kind: "play", device: "sonos", trackID: "a", position: 30}) {
		t.Fatalf("the new device: %+v", got)
	}
	if !reflect.DeepEqual(store.state.Devices, []string{"sonos"}) {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestJoiningStartsTheNewDeviceAndLeavesTheOtherAlone(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Position: 10, PositionAt: epoch.Add(-5 * time.Second), Playing: true})
	if _, err := svc.Join(context.Background(), "u1", "phone"); err != nil {
		t.Fatal(err)
	}

	// Both are told to be at the position the sound will have reached by the
	// moment they start, not the one it is at as the order arrives.
	for _, device := range []string{"sonos", "phone"} {
		got := out.to(device)
		if len(got) != 1 || got[0].kind != "play" || got[0].position != 15+lead.Seconds() {
			t.Fatalf("%s: %+v", device, got)
		}
	}
	if !reflect.DeepEqual(store.state.Devices, []string{"sonos", "phone"}) {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestLeavingStopsOnlyThatDevice(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a", Playing: true})
	if _, err := svc.Leave(context.Background(), "u1", "sonos"); err != nil {
		t.Fatal(err)
	}
	if got := out.to("sonos"); len(got) != 1 || got[0].kind != "pause" {
		t.Fatalf("sonos: %+v", got)
	}
	if got := out.to("phone"); len(got) != 0 {
		t.Fatalf("phone was disturbed: %+v", got)
	}
	if !store.state.Playing || !reflect.DeepEqual(store.state.Devices, []string{"phone"}) {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestTheListIsToppedUpAsThePlayheadRunsOutOfIt(t *testing.T) {
	svc, store, _, more := service(State{Devices: []string{"sonos"}})
	more.tracks = []string{"x", "y"}

	if _, err := svc.Start(context.Background(), "u1", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if more.asked != 1 {
		t.Fatalf("asked %d times", more.asked)
	}
	if more.want != keepAhead-1 {
		t.Fatalf("asked for %d", more.want)
	}
	if !reflect.DeepEqual(store.state.List, []string{"a", "b", "x", "y"}) {
		t.Fatalf("list = %v", store.state.List)
	}
}

func TestTheListIsNeverToppedUpBeyondTheBound(t *testing.T) {
	svc, store, _, more := service(State{Devices: []string{"sonos"}})
	for i := range 40 {
		more.tracks = append(more.tracks, fmt.Sprintf("x%d", i))
	}

	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if got := store.state.Ahead(); got != keepAhead {
		t.Fatalf("ahead = %d", got)
	}
}

func TestAListThatRepeatsIsNeverToppedUp(t *testing.T) {
	svc, _, _, more := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", Repeat: RepeatAll})
	more.tracks = []string{"x"}
	if _, err := svc.Next(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if more.asked != 0 {
		t.Fatalf("asked %d times", more.asked)
	}
}

func TestAListThatCannotBeExtendedStillPlays(t *testing.T) {
	svc, store, _, more := service(State{Devices: []string{"sonos"}})
	more.err = errors.New("the library is away")

	state, err := svc.Start(context.Background(), "u1", []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if state.Track != "a" || !state.Playing {
		t.Fatalf("state = %+v", state)
	}
	if !reflect.DeepEqual(store.state.List, []string{"a"}) {
		t.Fatalf("list = %v", store.state.List)
	}
}

func TestTheRecordIsWrittenBeforeAnyDeviceIsTold(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}})
	store.onSave = func(State) {
		if got := out.seen(); len(got) != 0 {
			t.Errorf("a device was told first: %+v", got)
		}
	}
	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err != nil {
		t.Fatal(err)
	}
}

func TestARecordThatCannotBeWrittenNeverReachesADevice(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}})
	store.saveErr = errors.New("database is away")
	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err == nil {
		t.Fatal("expected an error")
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
}

func TestARecordThatCannotBeReadStopsTheOrder(t *testing.T) {
	svc, store, out, _ := service(State{})
	store.loadErr = errors.New("database is away")
	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err == nil {
		t.Fatal("expected an error")
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
}

func TestChangingTheModeDoesNotDisturbTheDevices(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", Playing: true})
	if _, err := svc.SetShuffle(context.Background(), "u1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetRepeat(context.Background(), "u1", RepeatAll); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddNext(context.Background(), "u1", "z"); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
	if !store.state.Shuffle || store.state.Repeat != RepeatAll {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestSkipMovesThePlayheadAndTellsTheDevices(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b", "c"}, Track: "a"})
	if _, err := svc.Skip(context.Background(), "u1", "c"); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 1 || got[0] != (call{kind: "play", device: "sonos", trackID: "c"}) {
		t.Fatalf("calls = %+v", got)
	}
}

func TestAPositionReportedForTheTrackBeingPlayedMovesThePlayhead(t *testing.T) {
	svc, store, _, _ := service(State{List: []string{"a"}, Track: "a", Position: 5, Playing: true, Began: epoch.Add(-time.Second)})
	if err := svc.SavePosition("u1", "a", 61, store.state.Cycle()); err != nil {
		t.Fatal(err)
	}
	state, _ := svc.State("u1")
	if state.Position != 61 || !state.PositionAt.Equal(epoch) {
		t.Fatalf("state = %+v", state)
	}
}

// A stream takes seconds to start, and everyone watching another device reads
// the playhead from the record: it must not run over silence.
func TestARunWaitsForItsFirstSoundBeforeItsPlayheadMoves(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"browser"}, List: []string{"a", "b"}, Track: "a"})
	if _, err := svc.Skip(context.Background(), "u1", "b"); err != nil {
		t.Fatal(err)
	}
	if !store.state.Waiting {
		t.Fatalf("a run nobody has heard yet is not waiting: %+v", store.state)
	}
	if got := store.state.PositionAtTime(epoch.Add(5 * time.Second)); got != 0 {
		t.Fatalf("the playhead moved to %v before any sound", got)
	}

	svc.now = func() time.Time { return epoch.Add(5 * time.Second) }
	if _, err := svc.Pause(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if store.state.Position != 0 || store.state.Waiting {
		t.Fatalf("paused while loading = %+v, want position 0 and nothing to wait for", store.state)
	}
}

func TestTheFirstReportOfARunEndsTheWaitWhereTheDeviceIs(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"browser"}, List: []string{"a", "b"}, Track: "a"})
	if _, err := svc.Skip(context.Background(), "u1", "b"); err != nil {
		t.Fatal(err)
	}
	run := store.state.Cycle()
	saves := store.saves

	svc.now = func() time.Time { return epoch.Add(3 * time.Second) }
	if err := svc.SavePosition("u1", "b", 0.4, run); err != nil {
		t.Fatal(err)
	}
	if store.saves != saves+1 {
		t.Fatalf("the first report of a run was not written down: %d saves, was %d", store.saves, saves)
	}
	if store.state.Waiting || store.state.Position != 0.4 || store.state.Cycle() != run {
		t.Fatalf("after the first report = %+v", store.state)
	}
	if got := store.state.PositionAtTime(epoch.Add(5 * time.Second)); got != 2.4 {
		t.Fatalf("playhead two seconds after the report = %v, want 2.4", got)
	}
	if heard := out.playheads(); len(heard) != 0 {
		t.Fatalf("a report that is written down was also published: %+v", heard)
	}
}

func TestAReportFromAnEarlierRunDoesNotEndTheWait(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"browser"}, List: []string{"a"}, Track: "a", Playing: true, Began: epoch.Add(-time.Minute)})
	before := store.state.Cycle()
	if _, err := svc.Seek(context.Background(), "u1", 90); err != nil {
		t.Fatal(err)
	}
	saves := store.saves

	if err := svc.SavePosition("u1", "a", 61, before); err != nil {
		t.Fatal(err)
	}
	state, _ := svc.State("u1")
	if !state.Waiting || state.Position != 90 || store.saves != saves || len(out.playheads()) != 0 {
		t.Fatalf("a report of the run before the seek ended its wait: %+v", state)
	}
}

func TestAPositionReportedDoesNotEndTheRunTheDevicesWereGiven(t *testing.T) {
	began := epoch.Add(-30 * time.Second)
	svc, store, _, _ := service(State{Devices: []string{"browser"}, List: []string{"a", "b"}, Track: "a", PositionAt: began, Began: began, Playing: true})
	run := store.state.Cycle()

	if err := svc.SavePosition("u1", "a", 30, run); err != nil {
		t.Fatal(err)
	}
	if state, _ := svc.State("u1"); state.Cycle() != run {
		t.Fatalf("run = %d, want %d", state.Cycle(), run)
	}

	if _, err := svc.Ended(context.Background(), "u1", "a", run); err != nil {
		t.Fatal(err)
	}
	if store.state.Track != "b" {
		t.Fatalf("track = %q, want b", store.state.Track)
	}
}

func TestAPositionReportedForAnotherTrackIsIgnored(t *testing.T) {
	svc, store, out, _ := service(State{List: []string{"a"}, Track: "a", Position: 5, Playing: true, Began: epoch.Add(-time.Second)})
	if err := svc.SavePosition("u1", "b", 61, epoch.Add(-time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	state, _ := svc.State("u1")
	if state.Position != 5 || store.saves != 0 || len(out.playheads()) != 0 {
		t.Fatalf("kept %+v after %d saves and %d playheads", state, store.saves, len(out.playheads()))
	}
}

func TestPositionReportsMustMatchThePlayingRun(t *testing.T) {
	for _, change := range []struct {
		name  string
		apply func(*Service) (State, error)
	}{
		{"seek", func(s *Service) (State, error) { return s.Seek(context.Background(), "u1", 70) }},
		{"pause", func(s *Service) (State, error) { return s.Pause(context.Background(), "u1") }},
		{"repeat", func(s *Service) (State, error) { return s.Ended(context.Background(), "u1", "a", epoch.UnixMilli()) }},
	} {
		t.Run(change.name, func(t *testing.T) {
			svc, store, out, _ := service(State{Devices: []string{"browser"}, List: []string{"a"}, Track: "a", Position: 5, PositionAt: epoch, Began: epoch, Playing: true, Repeat: RepeatOne})
			oldRun := store.state.Cycle()
			current, err := change.apply(svc)
			if err != nil {
				t.Fatal(err)
			}
			if change.name == "seek" {
				if cycles := out.cycles(); len(cycles) != 1 || cycles[0] != current.Cycle() {
					t.Fatalf("seek did not carry its run: %v", cycles)
				}
			}
			saves := store.saves
			if err := svc.SavePosition("u1", "a", 123, oldRun); err != nil {
				t.Fatal(err)
			}
			if store.saves != saves || store.state.Position != current.Position {
				t.Fatalf("stale report saved: %+v", store.state)
			}
			if current.Playing {
				if current.Cycle() == oldRun {
					t.Fatal("new run reused the old cycle")
				}
				if err := svc.SavePosition("u1", "a", 42, current.Cycle()); err != nil {
					t.Fatal(err)
				}
				if store.state.Position != 42 {
					t.Fatalf("current report ignored: %+v", store.state)
				}
			} else {
				if err := svc.SavePosition("u1", "a", 42, current.Cycle()); err != nil {
					t.Fatal(err)
				}
				if store.saves != saves {
					t.Fatal("paused run accepted a report")
				}
				resumed, err := svc.Resume(context.Background(), "u1")
				if err != nil {
					t.Fatal(err)
				}
				saves = store.saves
				if err := svc.SavePosition("u1", "a", 123, oldRun); err != nil {
					t.Fatal(err)
				}
				if store.saves != saves {
					t.Fatal("pre-pause report replaced the resumed position")
				}
				if err := svc.SavePosition("u1", "a", 42, resumed.Cycle()); err != nil {
					t.Fatal(err)
				}
				if store.state.Position != 42 {
					t.Fatalf("resumed report ignored: %+v", store.state)
				}
			}
			if heard := out.playheads(); len(heard) != 0 {
				t.Fatalf("playheads published for reports that were stale or first of their run: %+v", heard)
			}
		})
	}
}

func TestPositionReportsWithoutARunAreIgnored(t *testing.T) {
	svc, store, out, _ := service(State{Track: "a", Position: 5, Playing: true, Began: epoch})
	if err := svc.SavePosition("u1", "a", 42, 0); err != nil {
		t.Fatal(err)
	}
	state, _ := svc.State("u1")
	if store.saves != 0 || state.Position != 5 || len(out.playheads()) != 0 {
		t.Fatalf("unidentified report kept: %+v, %d saves, %d playheads", state, store.saves, len(out.playheads()))
	}
}

func after(seconds int) func() time.Time {
	return func() time.Time { return epoch.Add(time.Duration(seconds) * time.Second) }
}

func heard(t *testing.T) (*Service, *records, *output, int64) {
	t.Helper()
	svc, store, out, _ := service(State{Devices: []string{"browser"}, List: []string{"a", "b"}, Track: "a"})
	if _, err := svc.Skip(context.Background(), "u1", "b"); err != nil {
		t.Fatal(err)
	}
	run := store.state.Cycle()
	svc.now = after(1)
	if err := svc.SavePosition("u1", "b", 0.5, run); err != nil {
		t.Fatal(err)
	}
	return svc, store, out, run
}

func TestLaterReportsOfARunStayInMemoryAndAreSaidToTheDevices(t *testing.T) {
	svc, store, out, run := heard(t)
	saves, loads := store.saves, store.loads

	for _, report := range []struct {
		second   int
		position float64
	}{{11, 10.5}, {21, 20.5}} {
		svc.now = after(report.second)
		if err := svc.SavePosition("u1", "b", report.position, run); err != nil {
			t.Fatal(err)
		}
	}

	if store.saves != saves || store.loads != loads {
		t.Fatalf("later reports reached the store: %d saves (was %d), %d loads (was %d)", store.saves, saves, store.loads, loads)
	}
	got := out.playheads()
	if len(got) != 2 {
		t.Fatalf("playheads = %+v", got)
	}
	last := got[1]
	if last.owner != "u1" || last.state.Track != "b" || last.state.Position != 20.5 || !last.state.PositionAt.Equal(epoch.Add(21*time.Second)) || last.state.Cycle() != run || last.state.Waiting {
		t.Fatalf("last playhead = %+v", last)
	}
}

func TestPausingAfterAReportFreezesWhereTheDeviceSaidItWas(t *testing.T) {
	svc, store, _, run := heard(t)
	svc.now = after(11)
	if err := svc.SavePosition("u1", "b", 12, run); err != nil {
		t.Fatal(err)
	}

	svc.now = after(15)
	paused, err := svc.Pause(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	if paused.Position != 16 || store.state.Position != 16 {
		t.Fatalf("paused at %v, stored %v, want 16 (12 reported plus 4 seconds), not %v from the first sound", paused.Position, store.state.Position, 0.5+14)
	}
}

func TestAQuietOrderWritesTheFreshestAnchor(t *testing.T) {
	svc, store, _, run := heard(t)
	svc.now = after(11)
	if err := svc.SavePosition("u1", "b", 12, run); err != nil {
		t.Fatal(err)
	}

	svc.now = after(15)
	if _, err := svc.SetRepeat(context.Background(), "u1", RepeatAll); err != nil {
		t.Fatal(err)
	}
	if store.state.Position != 12 || !store.state.PositionAt.Equal(epoch.Add(11*time.Second)) || store.state.Repeat != RepeatAll {
		t.Fatalf("stored = %+v", store.state)
	}
	if store.state.Cycle() != run {
		t.Fatalf("the run changed: %d, want %d", store.state.Cycle(), run)
	}
}

func TestStateReadsTheAnchorKeptInMemory(t *testing.T) {
	svc, store, _, run := heard(t)
	svc.now = after(11)
	if err := svc.SavePosition("u1", "b", 12, run); err != nil {
		t.Fatal(err)
	}
	saves, loads := store.saves, store.loads

	state, err := svc.State("u1")
	if err != nil {
		t.Fatal(err)
	}
	if state.Position != 12 || !state.PositionAt.Equal(epoch.Add(11*time.Second)) || state.Cycle() != run {
		t.Fatalf("state = %+v", state)
	}
	if store.state.Position == 12 || store.saves != saves || store.loads != loads {
		t.Fatalf("reading went to the store: %+v, %d saves, %d loads", store.state, store.saves, store.loads)
	}
}

func TestFlushWritesWhatOnlyMemoryHolds(t *testing.T) {
	svc, store, _, run := heard(t)
	if err := svc.Flush(); err != nil {
		t.Fatal(err)
	}
	saves := store.saves

	svc.now = after(11)
	if err := svc.SavePosition("u1", "b", 12, run); err != nil {
		t.Fatal(err)
	}
	if err := svc.Flush(); err != nil {
		t.Fatal(err)
	}
	if store.saves != saves+1 || store.state.Position != 12 || !store.state.PositionAt.Equal(epoch.Add(11*time.Second)) {
		t.Fatalf("flushed = %+v after %d saves, was %d", store.state, store.saves, saves)
	}

	if err := svc.Flush(); err != nil {
		t.Fatal(err)
	}
	if store.saves != saves+1 {
		t.Fatalf("a state already written was written again: %d saves", store.saves)
	}
}

func TestFlushHasNothingToWriteWhenEveryEventWasWritten(t *testing.T) {
	svc, store, _, run := heard(t)
	svc.now = after(11)
	if err := svc.SavePosition("u1", "b", 12, run); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddNext(context.Background(), "u1", "c"); err != nil {
		t.Fatal(err)
	}
	saves := store.saves

	if err := svc.Flush(); err != nil {
		t.Fatal(err)
	}
	if store.saves != saves {
		t.Fatalf("flush wrote %d times with nothing outstanding", store.saves-saves)
	}

	idle, idleStore, _, _ := service(State{List: []string{"a"}, Track: "a"})
	if err := idle.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := idle.State("u1"); err != nil {
		t.Fatal(err)
	}
	if err := idle.Flush(); err != nil {
		t.Fatal(err)
	}
	if idleStore.saves != 0 {
		t.Fatalf("flush wrote a state that was only read: %d saves", idleStore.saves)
	}
}

func TestAStaleReportChangesNothingAndSaysNothing(t *testing.T) {
	svc, store, out, run := heard(t)
	before, _ := svc.State("u1")
	saves, loads, said := store.saves, store.loads, len(out.playheads())

	svc.now = after(11)
	for _, stale := range []struct {
		track string
		run   int64
	}{{"a", run}, {"b", run + 1}, {"b", 0}} {
		if err := svc.SavePosition("u1", stale.track, 99, stale.run); err != nil {
			t.Fatal(err)
		}
	}

	unchanged, _ := svc.State("u1")
	if !reflect.DeepEqual(unchanged, before) || store.saves != saves || store.loads != loads || len(out.playheads()) != said {
		t.Fatalf("a stale report changed %+v into %+v, %d saves, %d playheads", before, unchanged, store.saves, len(out.playheads()))
	}
}

func TestARecordThatWentAwayIsTheEmptyState(t *testing.T) {
	svc, _, _, _ := service(State{List: []string{"a"}, Track: "a"})
	if _, err := svc.Remove(context.Background(), "u1", "a"); err != nil {
		t.Fatal(err)
	}
	state, err := svc.State("u1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state, State{}) {
		t.Fatalf("state = %+v", state)
	}
}

func TestAnOrderThatCouldNotBeWrittenLeavesWhatWasThere(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a"})
	if _, err := svc.State("u1"); err != nil {
		t.Fatal(err)
	}

	store.saveErr = errors.New("database is away")
	if _, err := svc.Start(context.Background(), "u1", []string{"b"}); err == nil {
		t.Fatal("expected an error")
	}
	state, err := svc.State("u1")
	if err != nil {
		t.Fatal(err)
	}
	if state.Track != "a" {
		t.Fatalf("state = %+v", state)
	}
}

func TestOrdersOfOneUserDoNotOverlap(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b", "c", "d"}, Track: "a"})
	out.delay = 2 * time.Millisecond

	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.Start(context.Background(), "u1", []string{fmt.Sprintf("t%d", i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	out.mu.Lock()
	defer out.mu.Unlock()
	if out.atOnce != 1 {
		t.Fatalf("%d orders were in flight at once", out.atOnce)
	}
	if len(out.calls) != 3 {
		t.Fatalf("calls = %+v", out.calls)
	}
}

func TestStateReadsWithoutWriting(t *testing.T) {
	svc, store, out, _ := service(State{List: []string{"a"}, Track: "a"})
	if _, err := svc.State("u1"); err != nil {
		t.Fatal(err)
	}
	if store.saves != 0 {
		t.Fatalf("saves = %d", store.saves)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
}

func TestPlayingWithNoDeviceChosenSaysSoRatherThanPretending(t *testing.T) {
	svc, store, out, _ := service(State{})
	state, err := svc.Start(context.Background(), "u1", []string{"a"})
	if !errors.Is(err, ErrNowhereToPlay) {
		t.Fatalf("error = %v", err)
	}
	if state.Playing {
		t.Fatalf("state = %+v", state)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
	if store.state.Track != "a" {
		t.Fatalf("the choice was not kept: %+v", store.state)
	}
}

func TestChangingTheModeWithNoDeviceChosenIsFine(t *testing.T) {
	svc, _, _, _ := service(State{List: []string{"a"}, Track: "a"})
	if _, err := svc.SetShuffle(context.Background(), "u1", true); err != nil {
		t.Fatal(err)
	}
}

func TestLeavingTheLastDeviceIsWrittenDownAsStopped(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Playing: true})
	state, err := svc.Leave(context.Background(), "u1", "sonos")
	if err != nil {
		t.Fatal(err)
	}
	if state.Playing {
		t.Fatalf("state = %+v", state)
	}
	if store.state.Playing {
		t.Fatalf("the answer said stopped but the record says playing: %+v", store.state)
	}
}

func TestAddingATrackWithNothingPlayingIsWrittenDown(t *testing.T) {
	svc, store, _, _ := service(State{})
	state, err := svc.AddNext(context.Background(), "u1", "a")
	if err != nil {
		t.Fatal(err)
	}
	if state.Track != "a" {
		t.Fatalf("state = %+v", state)
	}
	if store.state.Track != "a" || len(store.state.List) != 1 {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestOneDeviceStartsAtOnce(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos"}})
	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 1 || !got[0].start.IsZero() {
		t.Fatalf("calls = %+v", got)
	}
}

func TestSeveralDevicesAreGivenTheSameMomentToStartOn(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos", "phone"}})
	if _, err := svc.Start(context.Background(), "u1", []string{"a"}); err != nil {
		t.Fatal(err)
	}

	got := out.seen()
	if len(got) != 2 {
		t.Fatalf("calls = %+v", got)
	}
	if got[0].start.IsZero() || !got[0].start.Equal(got[1].start) {
		t.Fatalf("devices were told different moments: %v and %v", got[0].start, got[1].start)
	}
	if want := epoch.Add(lead); !got[0].start.Equal(want) {
		t.Fatalf("start = %v, wanted %v", got[0].start, want)
	}
}

func TestResumingOnSeveralDevicesAlsoAgreesOnTheMoment(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a", Position: 30})
	if _, err := svc.Resume(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}

	got := out.seen()
	if len(got) != 2 || got[0].start.IsZero() || !got[0].start.Equal(got[1].start) {
		t.Fatalf("calls = %+v", got)
	}
}

func TestPlayingNowhereOnPurposeIsStoppingRatherThanFailing(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Playing: true, Position: 20, PositionAt: epoch.Add(-10 * time.Second)})

	state, err := svc.On(context.Background(), "u1", nil)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if state.Playing || len(state.Devices) != 0 {
		t.Fatalf("state = %+v", state)
	}
	if state.Position != 30 {
		t.Fatalf("the playhead was lost: %v", state.Position)
	}
	if store.state.Playing {
		t.Fatalf("stored as playing: %+v", store.state)
	}
	if got := out.to("sonos"); len(got) != 1 || got[0].kind != "pause" {
		t.Fatalf("the device it left: %+v", got)
	}
}

func TestAPositionReportedFromBeforeTheStartIsNotKept(t *testing.T) {
	svc, _, _, _ := service(State{List: []string{"a"}, Track: "a", Position: 30, Playing: true, Began: epoch.Add(-time.Second)})
	run := epoch.Add(-time.Second).UnixMilli()
	if err := svc.SavePosition("u1", "a", -12, run); err != nil {
		t.Fatal(err)
	}
	state, _ := svc.State("u1")
	if state.Position != 0 {
		t.Fatalf("kept = %v", state.Position)
	}
}

func TestAnEndReportedTwiceMovesOnOnceAndDisturbsNobody(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a", "b", "c"}, Track: "a", Playing: true})

	if _, err := svc.Ended(context.Background(), "u1", "a", 0); err != nil {
		t.Fatal(err)
	}
	before := len(out.seen())

	if _, err := svc.Ended(context.Background(), "u1", "a", 0); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != before {
		t.Fatalf("the second report reached a device: %+v", got[before:])
	}
}

func TestAnEndReportedTwiceWhileRepeatingOneRestartsItOnce(t *testing.T) {
	started := epoch.Add(-3 * time.Minute)
	svc, store, out, _ := service(State{
		Devices:    []string{"sonos", "phone"},
		List:       []string{"a", "b"},
		Track:      "a",
		Position:   0,
		PositionAt: started,
		Playing:    true,
		Repeat:     RepeatOne,
	})
	ticking := epoch
	svc.now = func() time.Time {
		ticking = ticking.Add(50 * time.Millisecond)
		return ticking
	}

	if _, err := svc.Ended(context.Background(), "u1", "a", started.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	before := len(out.seen())
	if store.state.Cycle() == started.UnixMilli() {
		t.Fatal("the first report did not restart the track")
	}

	if _, err := svc.Ended(context.Background(), "u1", "a", started.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != before {
		t.Fatalf("the second report reached a device: %+v", got[before:])
	}
}

func TestAnEndReportedUnderTheCurrentPlayheadIsActedOnHoweverShortTheTrack(t *testing.T) {
	svc, store, _, _ := service(State{
		Devices:    []string{"sonos"},
		List:       []string{"a", "b"},
		Track:      "a",
		PositionAt: epoch,
		Playing:    true,
	})

	if _, err := svc.Ended(context.Background(), "u1", "a", epoch.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if store.state.Track != "b" {
		t.Fatalf("stored = %+v", store.state)
	}
}

func TestSkippingToATrackThatIsNotThereDisturbsNobody(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", Playing: true})
	if _, err := svc.Skip(context.Background(), "u1", "nowhere"); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
}

func TestRemovingTheLastTrackStopsTheDevicePlayingIt(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Playing: true})
	state, err := svc.Remove(context.Background(), "u1", "a")
	if err != nil {
		t.Fatal(err)
	}
	if state.Playing {
		t.Fatalf("state = %+v", state)
	}
	if got := out.seen(); len(got) != 1 || got[0].kind != "pause" {
		t.Fatalf("the device was not stopped: %+v", got)
	}
	if store.saves == 0 {
		t.Fatal("nothing was written down")
	}
}

func TestRemovingATrackNobodyIsPlayingIsStillWrittenDown(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b", "c"}, Track: "a", Playing: true, Repeat: RepeatAll})

	state, err := svc.Remove(context.Background(), "u1", "c")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.List, []string{"a", "b"}) {
		t.Fatalf("answered with %v", state.List)
	}
	if !reflect.DeepEqual(store.state.List, []string{"a", "b"}) {
		t.Fatalf("stored %v", store.state.List)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("a device was disturbed: %+v", got)
	}
}

func TestADeviceIsToldWhichRunOfTheTrackItIsToPlay(t *testing.T) {
	started := epoch.Add(-3 * time.Minute)
	svc, _, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", PositionAt: started})
	if _, err := svc.Resume(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := out.cycles(); len(got) != 1 || got[0] != epoch.UnixMilli() {
		t.Fatalf("cycles = %v", got)
	}
}

func TestASpeakerReportingTheSameRunTwiceWhileRepeatingOneRestartsItOnce(t *testing.T) {
	started := epoch.Add(-3 * time.Minute)
	svc, _, out, _ := service(State{
		Devices:    []string{"sonos"},
		List:       []string{"a", "b"},
		Track:      "a",
		PositionAt: started,
		Playing:    true,
		Repeat:     RepeatOne,
	})
	ticking := epoch
	svc.now = func() time.Time {
		ticking = ticking.Add(50 * time.Millisecond)
		return ticking
	}

	if err := svc.Finished("u1", "a", started.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	before := len(out.seen())

	if err := svc.Finished("u1", "a", started.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != before {
		t.Fatalf("the second report reached a device: %+v", got[before:])
	}
}

func TestASpeakerReachingTheEndMovesTheListOn(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", Playing: true})
	if err := svc.Finished("u1", "a", 0); err != nil {
		t.Fatal(err)
	}
	if store.state.Track != "b" {
		t.Fatalf("stored = %+v", store.state)
	}
	if got := out.seen(); len(got) != 1 || got[0].trackID != "b" {
		t.Fatalf("calls = %+v", got)
	}
}

func TestASpeakerReportingATrackTheListHasLeftIsIgnored(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "b", Index: 1, Repeat: RepeatNone, Playing: true}.Sound())
	if err := svc.Finished("u1", "a", 0); err != nil {
		t.Fatal(err)
	}
	if store.state.Track != "b" || store.saves != 0 {
		t.Fatalf("stored = %+v after %d saves", store.state, store.saves)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
}

func TestAReadOfTheRecordLeavesADeviceItCannotSeeAlone(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Repeat: RepeatNone, Playing: true}.Sound())
	state, err := svc.State("u1")
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Devices) != 1 || !state.Playing {
		t.Fatalf("state = %+v", state)
	}
	if store.saves != 0 {
		t.Fatalf("reading wrote %d times", store.saves)
	}
}

func TestSeveralDevicesAreGivenTheSameMomentToStopOn(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a", Playing: true})
	if _, err := svc.Pause(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}

	got := out.seen()
	if len(got) != 2 {
		t.Fatalf("calls = %+v", got)
	}
	if got[0].start.IsZero() || !got[0].start.Equal(got[1].start) {
		t.Fatalf("devices were told different moments: %v and %v", got[0].start, got[1].start)
	}
}

func TestOneDeviceStopsAtOnce(t *testing.T) {
	svc, _, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a"}, Track: "a", Playing: true})
	if _, err := svc.Pause(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 1 || !got[0].start.IsZero() {
		t.Fatalf("calls = %+v", got)
	}
}

func TestTheRecordSaysWhereTheSoundIsRatherThanWhereItWillBe(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a", Position: 10, PositionAt: epoch.Add(-5 * time.Second), Playing: true}.Sound())

	state, err := svc.Resume(context.Background(), "u1")
	if err != nil {
		t.Fatal(err)
	}
	// Reading the record at the moment the devices actually start must give the
	// position they were told to be at, or every reader runs ahead of the sound.
	told := state.Position
	if got := store.state.PositionAtTime(epoch.Add(lead)); got != told {
		t.Fatalf("the record reads %v at the moment the devices reach %v", got, told)
	}
}

func TestPausingTogetherWritesThePositionTheyStopAt(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"sonos", "phone"}, List: []string{"a"}, Track: "a", Position: 10, PositionAt: epoch.Add(-5 * time.Second), Playing: true}.Sound())

	if _, err := svc.Pause(context.Background(), "u1"); err != nil {
		t.Fatal(err)
	}
	// They play on until the agreed moment, so what is written down is where
	// they are when they stop, not where they were when the order arrived.
	if store.state.Position != 15+lead.Seconds() {
		t.Fatalf("stored %v", store.state.Position)
	}
}

func TestASpeakerStoppedOnPurposeNearTheEndDoesNotMoveTheListOn(t *testing.T) {
	svc, store, _, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", Repeat: RepeatNone}.Sound())
	if err := svc.Finished("u1", "a", 0); err != nil {
		t.Fatal(err)
	}
	if store.state.Track != "a" || store.saves != 0 {
		t.Fatalf("stored = %+v after %d saves", store.state, store.saves)
	}
}

func TestQueueingAndRearrangingDoNotDisturbTheDevices(t *testing.T) {
	svc, store, out, _ := service(State{Devices: []string{"sonos"}, List: []string{"a", "b"}, Track: "a", Playing: true})
	ctx := context.Background()
	if _, err := svc.Enqueue(ctx, "u1", "x", "y"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddNext(ctx, "u1", "n1", "n2"); err != nil {
		t.Fatal(err)
	}
	state, err := svc.Move(ctx, "u1", "y", "b")
	if err != nil {
		t.Fatal(err)
	}
	if got := out.seen(); len(got) != 0 {
		t.Fatalf("calls = %+v", got)
	}
	want := []string{"a", "n1", "n2", "y", "b", "x"}
	if !reflect.DeepEqual(playOrder(state), want) || !reflect.DeepEqual(playOrder(store.state), want) {
		t.Fatalf("order = %v, stored = %v", playOrder(state), playOrder(store.state))
	}
	if store.state.Track != "a" || !store.state.Playing {
		t.Fatalf("stored = %+v", store.state)
	}
}
