package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestPreviewFollowsAlbumAndKeepsTrackFocusOnResize(t *testing.T) {
	tracks := []libraryTrack{{track: track{ID: "a", Title: "First song"}}, {track: track{ID: "b", Title: "Second song"}}, {track: track{ID: "c", Title: "Third song"}}}
	m := &playerModel{width: 100, height: 24}
	m.Update(libraryLoaded{library: &Library{Tracks: tracks, Albums: []LibraryAlbum{
		{Album: album{Name: "First album"}, Tracks: tracks[:1]},
		{Album: album{Name: "Second album"}, Tracks: tracks[1:]},
	}}})
	view := func() string { return ansi.Strip(m.View().Content) }
	if !strings.Contains(view(), "First song") || strings.Contains(view(), "Second song") {
		t.Fatal("expected the first album's track list")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if !strings.Contains(view(), "Second song") || strings.Contains(view(), "First song") || m.detail {
		t.Fatal("preview did not follow the cursor independently of focus")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if !strings.Contains(view(), "Third song") || strings.Contains(view(), "First album") || m.selectedTrack().ID != "c" {
		t.Fatal("compact mode lost track focus")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if strings.Contains(view(), "Third song") || !strings.Contains(view(), "Second album") {
		t.Fatal("compact mode did not return to albums")
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.selectedTrack().ID != "c" || !strings.Contains(view(), "First album") {
		t.Fatal("resizing or switching panes reset the selection")
	}
}

func TestSearchPreviewsParentAlbumAndRestoresFocus(t *testing.T) {
	t.Setenv("MELODY_IMAGES", "blocks")
	tracks := []libraryTrack{
		{track: track{ID: "a", Title: "Dawn", Album: "light"}},
		{track: track{ID: "b", Title: "River", Album: "water"}},
		{track: track{ID: "c", Title: "Creek", Album: "water"}},
		{track: track{ID: "d", Title: "Solo"}, artist: "Sky"},
	}
	m := &playerModel{
		client: newClient(&Session{}), width: 96, height: 24,
		library: &Library{Tracks: tracks, Albums: []LibraryAlbum{
			{Album: album{Name: "Light", ID: "light"}, Tracks: tracks[:1]},
			{Album: album{Name: "Water", ID: "water"}, Tracks: tracks[1:3]},
		}},
		filtered: []int{0, 1}, detail: true,
	}
	view := func() string { return ansi.Strip(m.View().Content) }
	m.Update(tea.KeyPressMsg{Text: "/"})
	m.Update(tea.MouseWheelMsg{X: 6, Y: 7, Button: tea.MouseWheelDown})
	if m.art.preview.id != "water" || !strings.Contains(view(), "Water") {
		t.Fatal("wheel did not update album preview")
	}
	m.Update(tea.PasteMsg{Content: "Creek"})
	results := view()
	if !strings.Contains(results, "River") || !strings.Contains(results, "▌ 02  Creek") || strings.Contains(results, "Dawn") {
		t.Fatalf("expected the matching track in its full album:\n%s", results)
	}
	m.Update(tea.WindowSizeMsg{Width: 42, Height: 12})
	if strings.Contains(view(), "River") || !strings.Contains(view(), "Creek") {
		t.Fatal("compact results should show only matching tracks")
	}
	clickLabel(t, m, "tab focus")
	if !strings.Contains(view(), "River") || m.selectedTrack().ID != "c" {
		t.Fatal("compact preview lost the matching track")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.selectedTrack().ID != "b" {
		t.Fatal("arrows did not navigate the album")
	}
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Text: "Solo"})
	m.Update(tea.WindowSizeMsg{Width: 96, Height: 24})
	if m.detail || m.art.preview.id != "" || !strings.Contains(view(), "Sky") || strings.Contains(view(), "River") {
		t.Fatal("standalone track retained the previous album")
	}
	m.Update(tea.KeyPressMsg{Text: "xyz"})
	if !strings.Contains(view(), "No matching") || strings.Contains(view(), "Sky") {
		t.Fatal("empty results retained a stale preview")
	}
	clickLabel(t, m, "esc close")
	if m.searching || !m.detail || m.selectedTrack().ID != "a" || m.art.preview.id != "light" {
		t.Fatal("closing search lost the previous track or artwork")
	}
}

func TestNarrowAndWideUnicodeViewsStayWithinScreen(t *testing.T) {
	name := strings.Repeat("東京é", 24)
	tracks := []libraryTrack{{track: track{ID: "song", Title: name, Duration: 3601}, artist: name}}
	m := &playerModel{library: &Library{Tracks: tracks, Albums: []LibraryAlbum{{Album: album{Name: name}, Tracks: tracks}}}, filtered: []int{0}, queue: tracks, playing: true, ready: true, detail: true}
	for _, size := range [][2]int{{1, 1}, {5, 4}, {11, 7}, {30, 12}, {75, 14}, {76, 14}, {95, 23}, {120, 35}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, key := range []tea.KeyPressMsg{{}, {Code: 'p', Mod: tea.ModCtrl}, {Code: tea.KeyEscape}, {Text: "/"}, {Code: tea.KeyEscape}, {Text: "?"}, {Code: tea.KeyEscape}} {
			m.Update(key)
			lines := strings.Split(m.View().Content, "\n")
			if len(lines) != m.height {
				t.Fatalf("screen %v: got %d lines", size, len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > m.width {
					t.Fatalf("screen %v after %v overflowed: %q", size, key, ansi.Strip(line))
				}
			}
		}
	}
}

func TestPastingCommandNamesDoesNotRunThem(t *testing.T) {
	m := &playerModel{}
	m.openCommands()
	m.Update(tea.PasteMsg{Content: "enter"})
	if !m.commands.open || m.commands.query != "enter" {
		t.Fatal("pasted enter must be text, not a command")
	}
}

func TestCommandThemePreservesPlaybackAndSelection(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MELODY_THEME", "gruvbox")
	m := &playerModel{width: 100, height: 26, playing: true, paused: true, queue: []libraryTrack{{track: track{Title: "Song"}}}, position: 13, albumIndex: 2}
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Text: "tkn"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.commands.open || m.theme != "tokyo-night" || !m.paused || m.position != 13 || m.albumIndex != 2 {
		t.Fatal("switching theme should close commands without changing playback or the cursor")
	}
	restarted := &playerModel{}
	restarted.ensureComponents()
	if restarted.theme != "gruvbox" {
		t.Fatalf("explicit startup override lost: %q", restarted.theme)
	}
	t.Setenv("MELODY_THEME", "")
	restarted = &playerModel{}
	restarted.ensureComponents()
	if restarted.theme != "tokyo-night" {
		t.Fatalf("confirmed theme lost on restart: %q", restarted.theme)
	}
}
