package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

const usage = `Melody Manager terminal player

Usage:
  melody                      Browse and play your library (requires sign-in)
  melody ask [question]       Open Ask Melody in the player
  melody --help               Show this help
` + authUsage + `
Browse with arrows or h/j/k/l. Tab switches between albums and tracks.
Enter opens an album or plays a track. Use : or Ctrl+P for commands and themes.
Press a or type :ask [question] to chat with Ask Melody when configured.
Use / or Ctrl+K to search by album, artist or track.
Right plays the selection without closing search.
On a selected track, f toggles like and d toggles dislike.
Click a track to select it, double-click to play. Click the progress bar to seek.
Press ? for the complete keyboard shortcut panel.
During playback Space pauses or resumes, ,/. seek 5 seconds,
n/p select next/previous, r cycles repeat, s leaves shared playback.
Hold ,/. to seek, or hold n/p if your terminal reports key releases.
Press q to quit without pressing Enter.
Playback is shared with the web player; this terminal appears as a device.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "melody:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, input io.Reader, out io.Writer) error {
	if len(args) == 2 && args[0] == "ask" && (args[1] == "--help" || args[1] == "-h") {
		_, err := fmt.Fprintln(out, "Usage: melody ask [question]\nIn the player: a or :ask [question]. Esc returns to your library.")
		return err
	}
	if len(args) == 0 || args[0] == "ask" {
		c, _, err := authenticatedClient(ctx)
		if err != nil {
			return err
		}
		return browse(ctx, c, input, out, args)
	}
	switch args[0] {
	case "--help", "-h":
		_, err := fmt.Fprint(out, usage)
		return err
	case "auth":
		return runAuth(ctx, args[1:], input, out)
	default:
		return fmt.Errorf("unknown command %q; run melody --help", args[0])
	}
}

type libraryTrack struct {
	track
	artist string
	album  string
}

type libraryLoaded struct {
	library *Library
	err     error
}
type ratingsLoaded struct {
	ratings map[string]trackRating
	err     error
}
type ratingSaved struct {
	trackID string
	rating  trackRating
	err     error
}
type trackFinished struct {
	generation uint64
	err        error
}
type delayedControl struct {
	generation uint64
	paused     bool
}
type playbackUpdate struct {
	generation uint64
	event      PlaybackEvent
}
type seekSettled struct {
	generation uint64
	track      string
}

type repeatMode int

const (
	repeatOff repeatMode = iota
	repeatAll
	repeatOne
)

func (r repeatMode) String() string {
	switch r {
	case repeatAll:
		return "all"
	case repeatOne:
		return "one"
	default:
		return "off"
	}
}

type searchSnapshot struct {
	parent                   *searchSnapshot
	query                    string
	filtered                 []int
	filteredTracks           []libraryTrack
	detail, searchResults    bool
	albumIndex, trackIndex   int
	albumOffset, trackOffset int
}

type playerModel struct {
	ctx                      context.Context
	client                   *client
	deviceSession            string
	deviceName               string
	deviceID                 string
	shared                   sharedState
	sharedReady              bool
	needsReconcile           bool
	sharedEvents             chan sharedEvent
	serverOffset             time.Duration
	currentCycle             int64
	startPosition            float64
	startPaused              bool
	lastPositionReport       time.Time
	library                  *Library
	libraryErr               string
	ratings                  map[string]trackRating
	ratingPending            map[string]bool
	loading                  bool
	width, height            int
	query                    string
	searching                bool
	searchResults            bool
	helpOpen                 bool
	searchReturn             *searchSnapshot
	filtered                 []int // album index; -1 all tracks; -2-i filtered track i
	filteredTracks           []libraryTrack
	albumIndex, trackIndex   int
	albumOffset, trackOffset int
	detail                   bool
	commands                 commandPalette
	ask                      askChat
	mouse                    mouseTargets
	pendingClick             trackClick
	theme                    string
	art                      artwork
	queue                    []libraryTrack
	playingIndex             int
	playing                  bool
	ready, paused            bool
	desiredPaused            bool
	position                 float64
	seekTarget               float64
	keyReleases              bool
	trackKey                 trackKey
	trackGeneration          uint64
	seekGeneration           uint64
	repeat                   repeatMode
	generation               uint64
	controls                 chan bool
	events                   chan PlaybackEvent
	done                     chan error
	cancelTrack              context.CancelFunc
	workers                  sync.WaitGroup
	status                   string
	spinner                  spinner.Model
	progress                 progress.Model
	componentsReady          bool
	animationRunning         bool
	animationFrame           int
}

func browse(ctx context.Context, c *client, input io.Reader, out io.Writer, args []string) error {
	identity := make([]byte, 16)
	if _, err := rand.Read(identity); err != nil {
		return err
	}
	playCtx, cancel := context.WithCancel(ctx)
	host, _ := os.Hostname()
	name := "Melody CLI"
	if host != "" {
		name += " · " + host
	}
	m := &playerModel{
		ctx: playCtx, client: c, loading: true,
		deviceSession: hex.EncodeToString(identity), deviceName: name,
		sharedEvents: make(chan sharedEvent, 16),
	}
	if len(args) > 0 {
		m.ask.open = true
		m.ask.setQuestion(strings.Join(args[1:], " "))
	}
	defer func() {
		cancel()
		m.workers.Wait()
	}()
	opts := []tea.ProgramOption{tea.WithInput(input), tea.WithOutput(out), tea.WithContext(ctx), tea.WithFilter(wheelFilter(time.Now))}
	if detectRenderer() == rendererKitty {
		opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolKitty))
	}
	_, err := tea.NewProgram(m, opts...).Run()
	return err
}

func (m *playerModel) ensureComponents() {
	if m.componentsReady {
		return
	}
	m.spinner = spinner.New(spinner.WithSpinner(spinner.Spinner{
		Frames: []string{
			"▂▃▅", "▂▂▅", "▃▂▄", "▄▂▃", "▅▂▂", "▅▃▂",
			"▅▄▂", "▅▅▂", "▄▅▃", "▃▅▄", "▂▅▅", "▂▄▅",
		},
		FPS: time.Second / 6,
	}))
	if m.theme == "" {
		m.theme = strings.ToLower(os.Getenv("MELODY_THEME"))
		if _, ok := palettes[m.theme]; !ok {
			prefs, err := loadPreferences()
			if err != nil {
				m.status = "Could not load preferences: " + err.Error()
			}
			m.theme = prefs.Theme
		}
	}
	if _, ok := palettes[m.theme]; !ok {
		m.theme = "terminal"
	}
	m.progress = progress.New(
		progress.WithFillCharacters('━', '─'),
		progress.WithoutPercentage(),
	)
	m.componentsReady = true
}

func (m *playerModel) animationActive() bool {
	return m.loading || m.searching || (m.playing && !m.paused)
}

func (m *playerModel) startAnimation() tea.Cmd {
	m.ensureComponents()
	if m.animationRunning || !m.animationActive() {
		return nil
	}
	m.animationRunning = true
	return m.spinner.Tick
}

func (m *playerModel) Init() tea.Cmd {
	m.ensureComponents()
	m.workers.Add(2)
	go func() {
		defer m.workers.Done()
		watchDevicePresence(m.ctx, m.client, m.deviceSession, m.deviceName, m.sharedEvents)
	}()
	go func() {
		defer m.workers.Done()
		watchSharedState(m.ctx, m.client, m.sharedEvents)
	}()
	return tea.Batch(
		m.reloadLibrary,
		m.reloadRatings,
		m.waitShared(),
		m.checkAsk(),
		m.startAnimation(),
	)
}

func (m *playerModel) waitShared() tea.Cmd {
	if m.sharedEvents == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case event := <-m.sharedEvents:
			return sharedStreamMsg{event: event}
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *playerModel) serverNow() time.Time {
	return time.Now().Add(m.serverOffset)
}

func (m *playerModel) syncSharedQueue() {
	if m.library == nil {
		return
	}
	byID := make(map[string]libraryTrack, len(m.library.Tracks))
	for _, track := range m.library.Tracks {
		byID[track.ID] = track
	}
	queue := make([]libraryTrack, 0, len(m.shared.List)+1)
	for _, id := range m.shared.List {
		if track, ok := byID[id]; ok {
			queue = append(queue, track)
		}
	}
	current := -1
	for i, track := range queue {
		if track.ID == m.shared.Track {
			current = i
			break
		}
	}
	if current < 0 && m.shared.Track != "" {
		item, ok := byID[m.shared.Track]
		if !ok {
			item = libraryTrack{track: track{ID: m.shared.Track}}
		}
		queue = append(queue, item)
		current = len(queue) - 1
	}
	m.queue = queue
	if current >= 0 {
		m.playingIndex = current
	}
	for _, action := range m.ask.liveControls {
		m.updateAskControl(action)
	}
}

func (m *playerModel) applySharedState(state sharedState) {
	previousTrack := m.shared.Track
	if !m.sharedReady && m.ask.request != nil && m.ask.targets.current == "" {
		m.ask.targets.current = state.Track
	}
	m.shared = state
	m.sharedReady = true
	if !state.Now.IsZero() {
		m.serverOffset = state.Now.Sub(time.Now())
	}
	switch state.Repeat {
	case "all":
		m.repeat = repeatAll
	case "one":
		m.repeat = repeatOne
	default:
		m.repeat = repeatOff
	}
	m.syncSharedQueue()
	m.playing = state.Track != ""
	m.paused = !state.Playing
	m.desiredPaused = m.paused
	if previousTrack != state.Track {
		m.ready = false
		m.trackKey = trackKey{}
	}
	m.position = max(m.sharedPosition(), 0)
	if m.deviceID != "" && m.cancelTrack != nil && !containsString(state.Devices, m.deviceID) {
		m.stopLocal()
	}
}

func (m *playerModel) sharedPosition() float64 {
	position := m.shared.Position
	if m.shared.Playing && !m.shared.Waiting && !m.shared.PositionAt.IsZero() {
		position += m.serverNow().Sub(m.shared.PositionAt.Time).Seconds()
	}
	return position
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func (m *playerModel) stopLocal() {
	m.trackKey = trackKey{}
	m.generation++
	if m.cancelTrack != nil {
		m.cancelTrack()
		m.cancelTrack = nil
	}
	m.playing = false
	m.ready, m.paused, m.position = false, false, 0
}

func (m *playerModel) handleSharedEvent(event sharedEvent) tea.Cmd {
	switch event.kind {
	case sharedFailed:
		if event.err != nil {
			m.status = "Shared player: " + event.err.Error()
		}
	case sharedRegistered:
		m.deviceID = event.deviceID
		m.needsReconcile = m.cancelTrack != nil
		m.status = ""
	case sharedStateChanged:
		m.status = ""
		localTrack := ""
		if m.playingIndex >= 0 && m.playingIndex < len(m.queue) {
			localTrack = m.queue[m.playingIndex].ID
		}
		localPosition := m.position
		m.applySharedState(event.state)
		if m.needsReconcile {
			m.needsReconcile = false
			if m.cancelTrack != nil && containsString(m.shared.Devices, m.deviceID) {
				if !m.shared.Playing {
					return m.scheduleControl(true, 0)
				}
				if localTrack != m.shared.Track || (m.shared.Cycle() != m.currentCycle && math.Abs(localPosition-m.position) > 2) {
					return m.startSharedTrack(m.shared.Track, m.position, 0, m.shared.Cycle(), false)
				}
				return m.scheduleControl(false, 0)
			}
		}
	case sharedPlayhead:
		playhead := event.state
		if playhead.Track == "" || playhead.Began.IsZero() || playhead.PositionAt.IsZero() ||
			playhead.Track != m.shared.Track || playhead.Began.UnixMilli() != m.shared.Began.UnixMilli() {
			return nil
		}
		m.shared.Position = playhead.Position
		m.shared.PositionAt = playhead.PositionAt
		if m.cancelTrack != nil {
			return nil
		}
		m.position = max(m.sharedPosition(), 0)
	case sharedCommand:
		if event.deviceID != m.deviceID {
			return nil
		}
		parts := strings.Split(event.action, ":")
		switch parts[0] {
		case "play", "resume":
			if len(parts) != 5 {
				return nil
			}
			position, err1 := strconv.ParseFloat(parts[2], 64)
			startAt, err2 := strconv.ParseInt(parts[3], 10, 64)
			cycle, err3 := strconv.ParseInt(parts[4], 10, 64)
			if err1 != nil || err2 != nil || err3 != nil {
				return nil
			}
			if parts[0] == "resume" && m.cancelTrack != nil && m.playingIndex >= 0 && m.playingIndex < len(m.queue) && m.queue[m.playingIndex].ID == parts[1] && math.Abs(m.position-position) < 2 {
				m.currentCycle = cycle
				m.lastPositionReport = time.Time{}
				return m.scheduleControl(false, startAt)
			}
			return m.startSharedTrack(parts[1], position, startAt, cycle, false)
		case "pause":
			if len(parts) != 2 {
				return nil
			}
			at, err := strconv.ParseInt(parts[1], 10, 64)
			if err == nil {
				return m.scheduleControl(true, at)
			}
		case "seek":
			if len(parts) != 3 || m.playingIndex < 0 || m.playingIndex >= len(m.queue) {
				return nil
			}
			position, err1 := strconv.ParseFloat(parts[1], 64)
			cycle, err2 := strconv.ParseInt(parts[2], 10, 64)
			if err1 == nil && err2 == nil {
				return m.startSharedTrack(m.queue[m.playingIndex].ID, position, 0, cycle, m.paused)
			}
		case "stop":
			m.stopLocal()
		}
	}
	return nil
}

func (m *playerModel) scheduleControl(paused bool, at int64) tea.Cmd {
	m.desiredPaused = paused
	wait := time.Duration(0)
	if at > 0 {
		wait = time.UnixMilli(at).Sub(m.serverNow())
	}
	if wait <= 0 {
		m.requestPause(paused)
		return nil
	}
	generation := m.generation
	return tea.Tick(wait, func(time.Time) tea.Msg {
		return delayedControl{generation: generation, paused: paused}
	})
}

func (m *playerModel) startSharedTrack(trackID string, position float64, startAt, cycle int64, paused bool) tea.Cmd {
	index := -1
	for i, track := range m.queue {
		if track.ID == trackID {
			index = i
			break
		}
	}
	if index < 0 {
		m.queue = append(m.queue, libraryTrack{track: track{ID: trackID}})
		index = len(m.queue) - 1
	}
	wait := time.Duration(0)
	if startAt > 0 {
		wait = time.UnixMilli(startAt).Sub(m.serverNow())
		if wait < 0 {
			position += (-wait).Seconds()
			wait = 0
		}
	}
	m.startPosition = max(position, 0)
	m.startPaused = paused || wait > 0
	m.currentCycle = cycle
	// The record holds a new run still until a device says it is making sound,
	// so the first report goes out as soon as the track plays rather than ten
	// seconds later.
	m.lastPositionReport = time.Time{}
	start := m.startTrack(index)
	return tea.Batch(start, m.scheduleControl(paused, startAt))
}

func (m *playerModel) openSearch() {
	m.searchReturn = &searchSnapshot{
		parent: m.searchReturn,
		query:  m.query, filtered: m.filtered,
		filteredTracks: m.filteredTracks,
		detail:         m.detail, searchResults: m.searchResults,
		albumIndex: m.albumIndex, trackIndex: m.trackIndex,
		albumOffset: m.albumOffset, trackOffset: m.trackOffset,
	}
	m.query = ""
	m.filtered, m.filteredTracks = nil, nil
	m.detail = false
	m.searching = true
	m.updateFilter()
}

func (m *playerModel) restoreSearch() {
	saved := m.searchReturn
	m.query = saved.query
	m.filtered, m.filteredTracks = saved.filtered, saved.filteredTracks
	m.searchReturn = saved.parent
	m.detail, m.searchResults = saved.detail, saved.searchResults
	m.albumIndex, m.trackIndex = saved.albumIndex, saved.trackIndex
	m.albumOffset, m.trackOffset = saved.albumOffset, saved.trackOffset
	m.searching = false
}

func (m *playerModel) updateFilter() {
	m.filtered = m.filtered[:0]
	query := strings.ToLower(strings.TrimSpace(m.query))
	if query == "" {
		m.filteredTracks = m.library.Tracks
	} else {
		m.filteredTracks = nil
		for _, t := range m.library.Tracks {
			if strings.Contains(strings.ToLower(t.Title+" "+t.artist+" "+t.album), query) {
				m.filteredTracks = append(m.filteredTracks, t)
			}
		}
	}
	m.searchResults = m.searching || query != ""
	if m.searchResults {
		for i, a := range m.library.Albums {
			if query == "" || strings.Contains(strings.ToLower(a.Album.Name+" "+a.Artist), query) {
				m.filtered = append(m.filtered, i)
			}
		}
		for i := range m.filteredTracks {
			m.filtered = append(m.filtered, -i-2)
		}
	} else {
		m.filtered = append(m.filtered, -1)
		for i := range m.library.Albums {
			m.filtered = append(m.filtered, i)
		}
	}
	m.albumIndex, m.albumOffset = 0, 0
	if m.searching {
		m.detail = false
		m.focusResult()
	}
}

func (m *playerModel) resultTrackIndex() int {
	if m.albumIndex < 0 || m.albumIndex >= len(m.filtered) {
		return -1
	}
	return -m.filtered[m.albumIndex] - 2
}

func (m *playerModel) focusResult() {
	m.trackIndex, m.trackOffset = 0, 0
	i := m.resultTrackIndex()
	if i < 0 {
		return
	}
	t := &m.filteredTracks[i]
	if a := m.library.albumFor(t.Album); a != nil {
		for j := range a.Tracks {
			if a.Tracks[j].ID == t.ID {
				m.trackIndex = j
				break
			}
		}
	}
}

func (m *playerModel) selectedAlbum() *LibraryAlbum {
	if m.library == nil || m.albumIndex < 0 || m.albumIndex >= len(m.filtered) {
		return nil
	}
	if i := m.filtered[m.albumIndex]; i >= 0 {
		return &m.library.Albums[i]
	}
	if i := m.resultTrackIndex(); i >= 0 {
		return m.library.albumFor(m.filteredTracks[i].Album)
	}
	return nil
}

func (m *playerModel) selectedTracks() []libraryTrack {
	if a := m.selectedAlbum(); a != nil {
		return a.Tracks
	}
	if i := m.resultTrackIndex(); i >= 0 {
		return m.filteredTracks[i : i+1]
	}
	if m.library != nil && len(m.filtered) > 0 {
		return m.filteredTracks
	}
	return nil
}

func (m *playerModel) selectedTrack() *libraryTrack {
	if m.library == nil {
		return nil
	}
	if m.detail {
		tracks := m.selectedTracks()
		if m.trackIndex >= 0 && m.trackIndex < len(tracks) {
			return &tracks[m.trackIndex]
		}
		return nil
	}
	if i := m.resultTrackIndex(); i >= 0 {
		return &m.filteredTracks[i]
	}
	return nil
}

func (m *playerModel) rateSelected(value string) tea.Cmd {
	track := m.selectedTrack()
	if track == nil {
		return nil
	}
	if m.ratings[track.ID].Value == value {
		value = ""
	}
	return m.saveRating(track.ID, value)
}

func (m *playerModel) saveRating(trackID, value string) tea.Cmd {
	current := m.ratings[trackID]
	if m.ratingPending[trackID] || current.Value == value {
		return nil
	}
	if m.ratingPending == nil {
		m.ratingPending = make(map[string]bool)
	}
	m.ratingPending[trackID] = true
	m.status = "Saving rating…"
	return func() tea.Msg {
		rating, err := m.client.rateTrack(current, trackID, value)
		return ratingSaved{trackID: trackID, rating: rating, err: err}
	}
}

func (m *playerModel) waitPlayback(generation uint64, events <-chan PlaybackEvent, done <-chan error) tea.Cmd {
	return func() tea.Msg {
		select {
		case event := <-events:
			return playbackUpdate{generation: generation, event: event}
		case err := <-done:
			return trackFinished{generation: generation, err: err}
		case <-m.ctx.Done():
			return nil
		}
	}
}

func (m *playerModel) startTrack(index int) tea.Cmd {
	if index < 0 || index >= len(m.queue) {
		m.playing = false
		m.ready, m.paused, m.position = false, false, 0
		m.status = "Queue finished."
		return nil
	}
	m.playing, m.playingIndex = true, index
	position, startPaused := m.startPosition, m.startPaused
	m.startPosition, m.startPaused = 0, false
	m.ready, m.paused, m.desiredPaused, m.position = false, startPaused, startPaused, position
	m.status = ""
	if m.cancelTrack != nil {
		m.cancelTrack()
	}
	m.generation++
	generation := m.generation
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelTrack = cancel
	controls := make(chan bool, 1)
	events := make(chan PlaybackEvent, 8)
	done := make(chan error, 1)
	m.controls, m.events, m.done = controls, events, done
	id := m.queue[index].ID
	m.workers.Add(1)
	go func() {
		defer m.workers.Done()
		done <- playTrackControlled(ctx, m.client, id, position, startPaused, controls, events)
	}()
	return tea.Batch(m.waitPlayback(generation, events, done), m.startAnimation())
}

// Keep only the latest pending request if keys arrive faster than the player.
func (m *playerModel) requestPause(paused bool) {
	select {
	case m.controls <- paused:
	default:
		select {
		case <-m.controls:
		default:
		}
		select {
		case m.controls <- paused:
		default:
		}
	}
}

func (m *playerModel) clampPosition(target float64) float64 {
	if m.playingIndex >= 0 && m.playingIndex < len(m.queue) && m.queue[m.playingIndex].Duration > 0 {
		target = min(target, m.queue[m.playingIndex].Duration)
	}
	return max(target, 0)
}

func (m *playerModel) seekBy(delta float64) tea.Cmd {
	if m.shared.Track == "" {
		return nil
	}
	target := m.clampPosition(m.position + delta)
	if target == m.position {
		return nil
	}
	m.position, m.seekTarget = target, target
	m.seekGeneration++
	generation := m.seekGeneration
	trackID := m.shared.Track
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg {
		return seekSettled{generation: generation, track: trackID}
	})
}

func (m *playerModel) quit() tea.Cmd {
	deviceID := m.deviceID
	if deviceID == "" || !containsString(m.shared.Devices, deviceID) {
		return tea.Quit
	}
	return func() tea.Msg {
		// Leaving is the explicit, immediate counterpart of the presence stream
		// disappearing. Quit regardless of the answer: a dead server must not
		// trap somebody in a terminal they asked to close.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = sharedOrderContext(ctx, m.client, "leave", map[string]string{"deviceId": deviceID})
		return tea.QuitMsg{}
	}
}

func (m *playerModel) order(path string, body any) tea.Cmd {
	return func() tea.Msg {
		return sharedOrder(m.client, path, body)
	}
}

func (m *playerModel) setRepeat(mode repeatMode) tea.Cmd {
	values := [...]string{repeatOff: "none", repeatAll: "all", repeatOne: "one"}
	return m.order("repeat", map[string]string{"repeat": values[mode]})
}

func (m *playerModel) resumeShared() tea.Cmd {
	deviceID := m.deviceID
	alone := len(m.shared.Devices) == 1 && containsString(m.shared.Devices, deviceID)
	return func() tea.Msg {
		if deviceID == "" {
			return sharedEvent{kind: sharedFailed, err: errors.New("the shared player is not connected yet")}
		}
		if !alone {
			if event := sharedOrder(m.client, "devices", map[string][]string{"deviceIds": {deviceID}}); event.err != nil {
				return event
			}
		}
		return sharedOrder(m.client, "resume", map[string]any{})
	}
}

func (m *playerModel) playTracks(tracks []libraryTrack, index int) tea.Cmd {
	if len(tracks) == 0 {
		m.status = "No tracks to play."
		return nil
	}
	if m.deviceID == "" {
		m.status = "The shared player is not connected yet."
		return nil
	}
	if index < 0 || index >= len(tracks) {
		index = 0
	}
	if tracks[index].ID == m.shared.Track {
		if m.shared.Playing {
			return m.order("pause", map[string]any{})
		}
		return m.resumeShared()
	}
	return m.playIDs(queueIDs(tracks, index))
}

func queueIDs(tracks []libraryTrack, index int) []string {
	ids := make([]string, len(tracks))
	for i := range ids {
		ids[i] = tracks[(index+i)%len(tracks)].ID
	}
	return ids
}

func (m *playerModel) playIDs(ids []string) tea.Cmd {
	deviceID := m.deviceID
	if deviceID == "" {
		m.status = "The shared player is not connected yet."
		return nil
	}
	alone := len(m.shared.Devices) == 1 && containsString(m.shared.Devices, deviceID)
	m.status = "Starting shared playback…"
	return func() tea.Msg {
		if !alone {
			if event := sharedOrder(m.client, "devices", map[string][]string{"deviceIds": {deviceID}}); event.err != nil {
				return event
			}
		}
		return sharedOrder(m.client, "play", map[string][]string{"tracks": ids})
	}
}

func (m *playerModel) reloadLibrary() tea.Msg {
	library, err := loadLibrary(m.client)
	return libraryLoaded{library, err}
}

func (m *playerModel) reloadRatings() tea.Msg {
	ratings, err := loadTrackRatings(m.client)
	return ratingsLoaded{ratings: ratings, err: err}
}

func (m *playerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.ensureComponents()
	switch msg := msg.(type) {
	case askChecked:
		return m, m.askChecked(msg)
	case askAnswered:
		return m, m.askAnswered(msg)
	case askApplied:
		return m, m.askApplied(msg)
	case spinner.TickMsg:
		m.animationRunning = false
		m.animationFrame++
		if !m.animationActive() {
			return m, nil
		}
		if m.cancelTrack == nil && m.shared.Playing && !m.shared.Waiting && m.shared.Track != "" && !m.shared.PositionAt.IsZero() {
			m.position = max(m.sharedPosition(), 0)
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		m.animationRunning = cmd != nil
		return m, cmd
	case tea.BlurMsg, tea.FocusMsg:
		m.pendingClick = trackClick{}
		m.trackKey = trackKey{}
	case tea.WindowSizeMsg:
		m.pendingClick = trackClick{}
		m.width, m.height = msg.Width, msg.Height
		return m, m.syncArtwork()
	case libraryLoaded:
		m.loading = false
		var ask tea.Cmd
		if m.ask.mode == askWaiting {
			ask = m.dispatchAsk()
		}
		if msg.err != nil {
			m.libraryErr = "Library failed: " + msg.err.Error()
			return m, ask
		}
		m.library = msg.library
		m.libraryErr = ""
		m.updateFilter()
		if len(m.library.Albums) > 0 {
			m.albumIndex = 1
		}
		m.syncSharedQueue()
		return m, tea.Batch(ask, m.syncArtwork())
	case ratingsLoaded:
		if msg.err != nil {
			m.status = "Ratings unavailable: " + msg.err.Error()
			return m, nil
		}
		m.ratings = msg.ratings
	case ratingSaved:
		delete(m.ratingPending, msg.trackID)
		if msg.err != nil {
			m.status = "Rating failed: " + msg.err.Error()
		} else if msg.rating.ID == "" {
			delete(m.ratings, msg.trackID)
			m.status = "Rating removed."
		} else {
			if m.ratings == nil {
				m.ratings = make(map[string]trackRating)
			}
			m.ratings[msg.trackID] = msg.rating
			m.status = "Track " + msg.rating.Value + "d."
		}
		if m.ask.mode == askApplying && m.ask.selected.kind == "player" && m.ask.selected.target == msg.trackID {
			return m, m.askApplied(askApplied{err: msg.err})
		}
	case artworkMsg:
		return m, m.updateArtwork(msg)
	case sharedStreamMsg:
		return m, tea.Batch(m.handleSharedEvent(msg.event), m.waitShared(), m.syncArtwork(), m.startAnimation())
	case sharedEvent:
		return m, tea.Batch(m.handleSharedEvent(msg), m.syncArtwork(), m.startAnimation())
	case trackKeyTick:
		if m.trackKey.key == "" || msg.generation != m.trackGeneration {
			return m, nil
		}
		timeout := repeatTimeout
		if m.trackKey.doubleTap {
			timeout = repeatGap
		}
		if !m.trackKey.scanning || time.Since(m.trackKey.lastRepeat) >= timeout {
			m.keyReleases = false
			return m, m.releaseTrackKey()
		}
		return m, m.scanTrack()
	case seekSettled:
		if msg.generation == m.seekGeneration && m.shared.Track == msg.track {
			return m, m.order("seek", map[string]float64{"position": m.seekTarget})
		}
		return m, nil
	case delayedControl:
		if msg.generation == m.generation {
			m.requestPause(msg.paused)
		}
		return m, nil
	case playbackUpdate:
		if !m.playing || msg.generation != m.generation {
			return m, nil
		}
		m.paused, m.ready = msg.event.Paused, msg.event.Ready
		if msg.event.Ready {
			m.position = msg.event.Position
		}
		var report tea.Cmd
		if m.ready && !m.paused && m.currentCycle != 0 && time.Since(m.lastPositionReport) >= 10*time.Second && m.playingIndex >= 0 && m.playingIndex < len(m.queue) {
			m.lastPositionReport = time.Now()
			trackID, position, cycle := m.queue[m.playingIndex].ID, m.position, m.currentCycle
			report = func() tea.Msg {
				err := m.client.send("POST", "/api/player/position", map[string]any{
					"trackId": trackID, "position": position, "cycle": cycle,
				}, nil)
				if err != nil {
					return sharedEvent{kind: sharedFailed, err: err}
				}
				return nil
			}
		}
		return m, tea.Batch(m.waitPlayback(m.generation, m.events, m.done), report, m.startAnimation())
	case trackFinished:
		if !m.playing || msg.generation != m.generation {
			return m, nil
		}
		m.trackKey = trackKey{}
		if m.cancelTrack != nil {
			m.cancelTrack()
			m.cancelTrack = nil
		}
		if errors.Is(msg.err, context.Canceled) {
			m.playing = false
			return m, nil
		}
		if msg.err != nil {
			m.playing = false
			m.status = "Playback failed: " + msg.err.Error()
			if m.deviceID != "" && containsString(m.shared.Devices, m.deviceID) {
				return m, m.order("leave", map[string]string{"deviceId": m.deviceID})
			}
			return m, nil
		}
		if m.playingIndex < 0 || m.playingIndex >= len(m.queue) {
			return m, nil
		}
		trackID, cycle := m.queue[m.playingIndex].ID, m.currentCycle
		m.ready = false
		m.status = "Loading next track…"
		return m, func() tea.Msg {
			return sharedOrder(m.client, "ended", map[string]any{"trackId": trackID, "cycle": cycle})
		}
	case tea.MouseMotionMsg:
		m.pointAtCommand(msg.X, msg.Y)
	case tea.MouseClickMsg:
		m.trackKey = trackKey{}
		if msg.Button == tea.MouseLeft {
			return m, m.click(msg.X, msg.Y, time.Now())
		}
		m.pendingClick = trackClick{}
	case tea.MouseWheelMsg:
		m.pendingClick = trackClick{}
		switch msg.Button {
		case tea.MouseWheelUp:
			return m, m.scroll(msg.X, msg.Y, -1)
		case tea.MouseWheelDown:
			return m, m.scroll(msg.X, msg.Y, 1)
		}
	case tea.KeyReleaseMsg:
		if msg.Code == 'n' || msg.Code == 'p' {
			m.keyReleases = true
		}
		if key := m.trackKey.key; key != "" && (msg.Code == rune(key[0]) || msg.Text == key) {
			return m, m.releaseTrackKey()
		}
		return m, nil
	case tea.KeyPressMsg:
		m.pendingClick = trackClick{}
		return m, m.keyPress(msg)
	case tea.PasteMsg:
		m.trackKey = trackKey{}
		m.pendingClick = trackClick{}
		if m.ask.open {
			m.ask.appendText(msg.Content)
		} else if m.searching {
			m.query += cleanText(msg.Content)
			m.updateFilter()
			return m, m.syncArtwork()
		} else if m.commands.open {
			m.commands.appendText(cleanText(msg.Content))
		}
	}
	return m, m.startAnimation()
}

func formatPlaybackTime(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	if seconds > math.MaxInt32 {
		seconds = math.MaxInt32
	}
	total := int64(seconds)
	if total >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", total/3600, total/60%60, total%60)
	}
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

// cleanText prevents server-supplied control characters from altering the terminal.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func scrollOffset(offset, selected, count, height int) int {
	if height <= 0 || count == 0 {
		return 0
	}
	if selected < offset {
		offset = selected
	}
	if selected >= offset+height {
		offset = selected - height + 1
	}
	if offset > count-height {
		offset = count - height
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

func terminalColorEnabled() bool {
	_, noColor := os.LookupEnv("NO_COLOR")
	return !noColor && !strings.EqualFold(os.Getenv("TERM"), "dumb")
}
