package main

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestCommandFilterRankingAndEmptyResults(t *testing.T) {
	m := &playerModel{}
	m.openCommands()
	m.commands.query = "theme"
	matches := m.filteredCommands()
	for _, match := range matches {
		if !strings.HasPrefix(match.key, "theme:") {
			t.Fatalf("unrelated result for theme: %s", match.label)
		}
	}
	m.commands.query = "tkn"
	matches = m.filteredCommands()
	if len(matches) == 0 || matches[0].key != "theme:tokyo-night" {
		t.Fatalf("fuzzy query did not find Tokyo Night: %#v", matches)
	}
	m.commands.query = "no such command"
	m.commandKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.commands.open {
		t.Fatal("enter on an empty result closed the palette")
	}
	if !strings.Contains(m.commandModal(50, 12, newUIPalette(), m.filteredCommands()), "No matching commands") {
		t.Fatal("empty results were not displayed")
	}
}

func TestCommandContextAndNavigation(t *testing.T) {
	m := &playerModel{width: 50, height: 10}
	m.openCommands()
	for _, c := range m.filteredCommands() {
		if c.key == "space" || c.key == "f" {
			t.Fatalf("unavailable action %q shown without playback or selection", c.key)
		}
	}
	m.shared.Track = "track"
	m.shared.Playing = true
	found := false
	for _, c := range m.filteredCommands() {
		if c.key == "space" && c.label == "Pause playback" {
			found = true
		}
	}
	if !found {
		t.Fatal("pause command missing during playback")
	}
	m.commandKey(tea.KeyPressMsg{Code: tea.KeyEnd})
	m.View()
	if m.commands.offset == 0 {
		t.Fatal("selection at end did not scroll into view")
	}
	m.commandKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.commands.selected != 0 {
		t.Fatal("down from last command did not wrap")
	}
	m.commandKey(tea.KeyPressMsg{Code: 'é', Text: "é"})
	m.commandKey(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.commands.query != "" {
		t.Fatalf("backspace left unicode query %q", m.commands.query)
	}
	m.commandKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.commands.open {
		t.Fatal("escape did not close the palette")
	}
}

func TestMelodyThemeSearchAndRestart(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MELODY_THEME", "")
	m := &playerModel{width: 96, height: 24}
	m.Update(tea.KeyPressMsg{Text: ":"})
	m.Update(tea.PasteMsg{Content: "melody emerald"})
	if !strings.Contains(m.View().Content, "Theme: Melody Emerald") {
		t.Fatal("Melody Emerald was not offered in the palette")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	restarted := &playerModel{}
	restarted.ensureComponents()
	if restarted.theme != "melody-emerald" {
		t.Fatalf("reopened with %q", restarted.theme)
	}
}

func TestSwitchBetweenCommandsAndSearch(t *testing.T) {
	m := &playerModel{library: &Library{}, detail: true, query: "previous"}
	search := tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl}
	commands := tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	m.Update(tea.KeyPressMsg{Text: ":"})
	m.Update(tea.KeyPressMsg{Text: "/"})
	if !m.commands.open || m.commands.query != "/" {
		t.Fatal("slash in the command palette should be typed, not start a search")
	}
	m.Update(search)
	for _, key := range []string{":", "/", "?"} {
		m.Update(tea.KeyPressMsg{Text: key})
	}
	if !m.searching || m.commands.open || m.helpOpen || m.query != ":/?" {
		t.Fatalf("search did not accept punctuation: %q", m.query)
	}
	m.Update(commands)
	if !m.commands.open || m.searching || !m.detail || m.query != "previous" {
		t.Fatal("switching to commands did not restore the previous library view")
	}
	m.Update(commands)
	m.Update(search)
	m.Update(search)
	if m.commands.open || m.searching || !m.detail || m.query != "previous" {
		t.Fatal("toggling the shortcuts lost the previous library view")
	}
}

func TestThemePreviewAndCancel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MELODY_THEME", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
	m := &playerModel{width: 96, height: 24, theme: "gruvbox"}
	original := m.View().Content
	m.openCommands()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	check := func(theme string) {
		t.Helper()
		view := m.View().Content
		if !strings.Contains(view, paletteFor(theme).highlight("♫ melody")) {
			t.Fatalf("expected %s on the library behind the palette: %q", theme, view)
		}
	}
	check("tokyo-night")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if view := m.View(); view.Content != original || view.MouseMode != tea.MouseModeCellMotion {
		t.Fatal("escape did not restore the original library and mouse mode")
	}

	m.openCommands()
	m.Update(tea.PasteMsg{Content: "theme"})
	view := m.View()
	if view.MouseMode != tea.MouseModeAllMotion {
		t.Fatal("mouse hover disabled in the palette")
	}
	x, y := commandPosition(t, view, "Theme: Tokyo Night")
	m.Update(tea.MouseMotionMsg{X: x, Y: y})
	check("tokyo-night")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	confirmed := m.View().Content
	if confirmed == original || m.theme != "tokyo-night" || m.commands.open {
		t.Fatal("enter did not confirm the preview")
	}

	m.openCommands()
	m.Update(tea.WindowSizeMsg{Width: 48, Height: 10})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	x, y = commandPosition(t, m.View(), "Theme: Gruvbox")
	m.Update(tea.MouseMotionMsg{X: x, Y: y})
	check("gruvbox")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(tea.WindowSizeMsg{Width: 96, Height: 24})
	if m.View().Content != confirmed {
		t.Fatal("escape lost the previously confirmed theme")
	}
	restarted := &playerModel{width: 96, height: 24}
	if restarted.View().Content != confirmed {
		t.Fatal("cancelled preview replaced the saved theme")
	}

	m.openCommands()
	m.Update(tea.PasteMsg{Content: "theme"})
	x, y = commandPosition(t, m.View(), "Theme: Catppuccin")
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m.commands.open || m.theme != "catppuccin" {
		t.Fatal("click did not confirm the theme under the pointer")
	}
	restarted = &playerModel{width: 96, height: 24}
	if restarted.View().Content != m.View().Content {
		t.Fatal("clicked theme was not restored on startup")
	}
}

func commandPosition(t *testing.T, view tea.View, label string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(view.Content), "\n") {
		if before, _, ok := strings.Cut(line, label); ok {
			return ansi.StringWidth(before), y
		}
	}
	t.Fatalf("command %q not visible", label)
	return 0, 0
}

func TestModalsFitSmallTerminals(t *testing.T) {
	m := &playerModel{width: 20, height: 7}
	m.openCommands()
	for _, size := range [][2]int{{1, 1}, {7, 3}, {8, 3}, {20, 7}, {40, 10}, {80, 24}} {
		for _, modal := range []string{m.commandModal(size[0], size[1], newUIPalette(), m.filteredCommands()), m.helpModal(size[0], size[1], newUIPalette())} {
			if modal == "" {
				continue
			}
			lines := strings.Split(modal, "\n")
			if len(lines) > size[1] {
				t.Fatalf("modal at %v has %d rows", size, len(lines))
			}
			for _, line := range lines {
				if width := ansi.StringWidth(line); width > size[0] {
					t.Fatalf("modal at %v has line width %d", size, width)
				}
			}
		}
	}
	m.helpKey(tea.KeyPressMsg{Code: tea.KeyEnd})
	if m.commands.helpOffset == 0 {
		t.Fatal("help did not scroll to the end")
	}
	m.helpKey(tea.KeyPressMsg{Code: tea.KeyHome})
	if m.commands.helpOffset != 0 {
		t.Fatal("help did not scroll back to the start")
	}
}
