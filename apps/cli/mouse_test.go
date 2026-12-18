package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func clickLabel(t *testing.T, m *playerModel, label string) tea.Cmd {
	t.Helper()
	x, y := commandPosition(t, m.View(), label)
	_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	return cmd
}

func TestWheelBurstsKeepDistinctSteps(t *testing.T) {
	m := &playerModel{width: 96, height: 24, library: &Library{}, filtered: []int{-1}}
	for i := range 12 {
		m.library.Albums = append(m.library.Albums, LibraryAlbum{Tracks: make([]libraryTrack, 4)})
		m.filtered = append(m.filtered, i)
	}
	var elapsed time.Duration
	filter := wheelFilter(func() time.Time { return time.Unix(100, 0).Add(elapsed) })
	send := func(event tea.MouseWheelMsg, ms int) {
		elapsed = time.Duration(ms) * time.Millisecond
		if msg := filter(m, event); msg != nil {
			m.Update(msg)
		}
	}
	down := tea.MouseWheelMsg{X: 6, Y: 7, Button: tea.MouseWheelDown}
	for _, ms := range []int{0, 2, 4, 8, 12} {
		send(down, ms)
	}
	if m.albumIndex != 1 || m.albumOffset != 1 {
		t.Fatalf("one burst moved to album %d at offset %d", m.albumIndex, m.albumOffset)
	}
	for _, ms := range []int{25, 45, 50, 70, 90} {
		send(down, ms)
	}
	if m.albumIndex != 3 {
		t.Fatalf("continuous wheel movement reached album %d", m.albumIndex)
	}
	up := down
	up.Button = tea.MouseWheelUp
	send(up, 91)
	if m.albumIndex != 2 {
		t.Fatalf("first reverse step reached album %d", m.albumIndex)
	}
	send(down, 92)
	if m.albumIndex != 3 || m.albumOffset != 3 {
		t.Fatalf("immediate reversal left album %d at offset %d", m.albumIndex, m.albumOffset)
	}
	down.X = 65
	send(down, 93)
	if m.trackIndex != 1 {
		t.Fatal("wheel in the other pane was swallowed")
	}
}

func TestMousePlaysScrolledTrackAndPauses(t *testing.T) {
	t.Setenv("MELODY_IMAGES", "none")
	var played []string
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if path == "/api/player/play" {
			var body struct{ Tracks []string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			played = body.Tracks
		}
		_ = json.NewEncoder(w).Encode(sharedState{Track: "b", List: []string{"b"}, Playing: true, Devices: []string{"cli"}})
	}))
	defer server.Close()
	tracks := []libraryTrack{{track: track{ID: "a", Title: "First"}}, {track: track{ID: "b", Title: "Second", Duration: 180}}}
	for _, id := range []string{"c", "d", "e", "f", "g", "h"} {
		tracks = append(tracks, libraryTrack{track: track{ID: id, Title: id}})
	}
	m := &playerModel{
		client: newClient(&Session{Server: server.URL}), deviceID: "cli", shared: sharedState{Devices: []string{"cli"}},
		library:  &Library{Tracks: tracks, Albums: []LibraryAlbum{{Album: album{Name: "Light"}}, {Album: album{Name: "Water"}, Artist: "Tide", Tracks: tracks}}},
		filtered: []int{0, 1}, width: 96, height: 24,
	}
	clickLabel(t, m, "Tide")
	m.Update(tea.WindowSizeMsg{Width: 48, Height: 12})
	x, y := commandPosition(t, m.View(), "First")
	m.Update(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	if strings.Contains(ansi.Strip(m.View().Content), "First") {
		t.Fatal("wheel did not scroll the track list")
	}
	x, y = commandPosition(t, m.View(), "Second")
	start := time.Unix(100, 0)
	if cmd := m.click(x, y, start); cmd != nil || m.selectedTrack().ID != "b" {
		t.Fatal("first click should select without playing, even on a previously highlighted track")
	}
	cmd := m.click(x, y, start.Add(150*time.Millisecond))
	if cmd == nil {
		t.Fatal("double-click did not play")
	}
	m.Update(cmd())
	if path != "/api/player/play" || len(played) == 0 || played[0] != "b" {
		t.Fatalf("clicked second track, got %s %v", path, played)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 26})
	cmd = clickLabel(t, m, "PLAYING")
	if cmd == nil {
		t.Fatal("clicking the playback indicator did not pause")
	}
	cmd()
	if path != "/api/player/pause" {
		t.Fatalf("clicking playback indicator sent %q", path)
	}
}

func TestMouseFocusClickNeverChangesPlayback(t *testing.T) {
	tracks := []libraryTrack{{track: track{ID: "a", Title: "River"}}, {track: track{ID: "b", Title: "Creek"}}}
	m := &playerModel{
		width: 96, height: 24, library: &Library{Tracks: tracks, Albums: []LibraryAlbum{{Tracks: tracks}}},
		filtered: []int{0}, deviceID: "cli", queue: tracks, playing: true, shared: sharedState{Track: "a", Playing: true},
	}
	start := time.Unix(100, 0)
	x, y := commandPosition(t, m.View(), "River")
	if m.click(x, y, start) != nil || m.click(x, y, start.Add(time.Second)) != nil {
		t.Fatal("separate clicks on the playing track must not pause it")
	}
	m.Update(tea.BlurMsg{})
	m.Update(tea.FocusMsg{})
	if m.click(x, y, start.Add(1050*time.Millisecond)) != nil {
		t.Fatal("focus click completed a double-click from before blur")
	}
	x, y = commandPosition(t, m.View(), "Creek")
	if m.click(x, y, start.Add(1100*time.Millisecond)) != nil || m.selectedTrack().ID != "b" {
		t.Fatal("clicking another track should only select it")
	}
	if m.click(x, y, start.Add(1200*time.Millisecond)) == nil {
		t.Fatal("double-click did not request playback")
	}
	if m.click(x, y, start.Add(1300*time.Millisecond)) != nil {
		t.Fatal("third click reused the completed double-click")
	}
}

func TestMouseSelectsSearchTrackBeforePlaying(t *testing.T) {
	tracks := []libraryTrack{{track: track{ID: "a", Title: "River"}}, {track: track{ID: "b", Title: "Creek"}}}
	m := &playerModel{
		width: 96, height: 24, library: &Library{Tracks: tracks},
		deviceID: "cli", queue: tracks, playing: true, shared: sharedState{Track: "a", Playing: true},
	}
	m.Update(tea.KeyPressMsg{Text: "/"})
	x, y := commandPosition(t, m.View(), "Creek")
	start := time.Unix(100, 0)
	m.click(x, y, start)
	if !m.searching || m.detail || m.selectedTrack().ID != "b" || m.currentTrack().ID != "a" || m.status != "" {
		t.Fatal("selecting a search result interrupted playback or closed search")
	}
	if cmd := m.click(x, y, start.Add(100*time.Millisecond)); cmd == nil || m.searching {
		t.Fatal("double-clicking a search result should play it and close search")
	}
}

func TestMousePanelsAndProgress(t *testing.T) {
	tracks := []libraryTrack{{track: track{ID: "a", Title: "River", Duration: 180}}}
	m := &playerModel{
		library: &Library{Tracks: tracks, Albums: []LibraryAlbum{{Album: album{Name: "Light"}, Tracks: tracks}, {Album: album{Name: "Water"}}}},
		width:   96, height: 24, filtered: []int{0, 1}, queue: tracks, playing: true, ready: true, shared: sharedState{Track: "a", Playing: true},
	}
	clickLabel(t, m, "Search")
	clickLabel(t, m, "Water")
	if m.searching || !m.detail || m.selectedAlbum().Album.Name != "Water" {
		t.Fatal("search click did not open the chosen album")
	}
	clickLabel(t, m, "esc back")
	clickLabel(t, m, "Commands")
	clickLabel(t, m, "Keyboard shortcuts")
	if !m.helpOpen || m.commands.open {
		t.Fatal("clicking the command did not open help")
	}
	m.View()
	m.Update(tea.MouseClickMsg{X: 3, Y: m.height - 2, Button: tea.MouseLeft})
	if m.helpOpen || m.seekGeneration != 0 {
		t.Fatal("click outside panel should dismiss without seeking")
	}
	m.art.playback.lines = []string{"      ", "      ", "      "}
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	bar := lines[len(lines)-2]
	first := strings.Index(bar, "─")
	last := first + strings.Count(bar, "─") - 1
	for _, tc := range []struct {
		x    int
		want float64
	}{{last, 180}, {first, 0}} {
		m.Update(tea.MouseClickMsg{X: tc.x, Y: m.height - 2, Button: tea.MouseLeft})
		if m.position != tc.want {
			t.Fatalf("clicked column %d: position %v, want %v", tc.x, m.position, tc.want)
		}
	}
}
