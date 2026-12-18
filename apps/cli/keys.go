package main

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

func (m *playerModel) keyPress(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if m.trackKey.key != "" && m.trackKey.key != key {
		m.trackKey = trackKey{}
	}
	if m.playing {
		m.status = ""
	}
	switch key {
	case "ctrl+c":
		return m.quit()
	case "ctrl+k":
		if m.searching {
			m.restoreSearch()
			return m.syncArtwork()
		}
		if m.library != nil {
			m.helpOpen, m.commands.open = false, false
			return m.action("/")
		}
		return nil
	case "ctrl+p":
		if m.commands.open {
			m.commands.open = false
			return nil
		}
		m.helpOpen = false
		m.openCommands()
		if m.searching {
			m.restoreSearch()
			return m.syncArtwork()
		}
		return nil
	}
	switch {
	case m.helpOpen:
		switch key {
		case "esc", "?":
			m.helpOpen = false
		case "q":
			return m.quit()
		default:
			m.helpKey(msg)
		}
		return nil
	case m.commands.open:
		return m.commandKey(msg)
	case m.searching:
		return m.searchKey(msg)
	case m.keyReleases && (key == "n" || key == "p"):
		if msg.IsRepeat || m.trackKey.key == key || m.shared.Track == "" {
			return nil
		}
		m.trackKey = trackKey{key: key}
		return m.trackTimer(holdDelay)
	default:
		return m.action(key)
	}
}

func (m *playerModel) searchKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "esc":
		m.restoreSearch()
		return m.syncArtwork()
	case "tab", "shift+tab":
		if m.detail {
			m.detail = false
			m.focusResult()
		} else {
			m.detail = len(m.selectedTracks()) > 0
		}
		return m.syncArtwork()
	case "enter", "right":
		if len(m.filtered) == 0 {
			return nil
		}
		if m.detail {
			return m.playTracks(m.selectedTracks(), m.trackIndex)
		}
		if i := m.resultTrackIndex(); i >= 0 {
			play := m.playTracks(m.filteredTracks, i)
			if key == "enter" {
				m.restoreSearch()
				return tea.Batch(play, m.syncArtwork())
			}
			return play
		}
		if key == "right" {
			return m.playTracks(m.selectedTracks(), 0)
		}
		m.searching = false
		m.detail = true
		m.trackIndex, m.trackOffset = 0, 0
		return m.syncArtwork()
	case "up", "down", "pgup", "pgdown", "home", "end":
		m.move(key)
		return m.syncArtwork()
	case "backspace", "ctrl+h":
		_, n := utf8.DecodeLastRuneInString(m.query)
		m.query = m.query[:len(m.query)-n]
	case "ctrl+u":
		m.query = ""
	case "space", " ":
		m.query += " "
	default:
		if msg.Text == "" {
			return nil
		}
		m.query += msg.Text
	}
	m.updateFilter()
	return m.syncArtwork()
}

func (m *playerModel) move(key string) {
	index, count := &m.albumIndex, len(m.filtered)
	if m.detail {
		index, count = &m.trackIndex, len(m.selectedTracks())
	}
	if count == 0 {
		return
	}
	previous := *index
	switch key {
	case "up", "k":
		*index = (*index + count - 1) % count
	case "down", "j":
		*index = (*index + 1) % count
	case "pgup":
		*index = max(*index-m.listHeight(), 0)
	case "pgdown":
		*index = min(*index+m.listHeight(), count-1)
	case "home":
		*index = 0
	case "end":
		*index = count - 1
	}
	if !m.detail && *index != previous {
		m.focusResult()
	}
}

func (m *playerModel) action(key string) tea.Cmd {
	if theme, ok := strings.CutPrefix(key, "theme:"); ok {
		m.theme = theme
		if err := saveConfig(preferencesFile, preferences{Theme: theme}); err != nil {
			m.status = "Theme applied but not saved: " + err.Error()
		}
		return nil
	}
	switch key {
	case ":":
		m.openCommands()
	case "q":
		return m.quit()
	case "space", " ":
		if m.shared.Track != "" {
			if m.shared.Playing {
				return m.order("pause", map[string]any{})
			}
			return m.resumeShared()
		}
	case "r":
		repeat := "none"
		if m.repeat == repeatOff {
			repeat = "all"
		} else if m.repeat == repeatAll {
			repeat = "one"
		}
		return m.order("repeat", map[string]string{"repeat": repeat})
	case "f", "F":
		return m.rateSelected("like")
	case "d", "D":
		return m.rateSelected("dislike")
	case ",":
		return m.seekBy(-5)
	case ".":
		return m.seekBy(5)
	case "n", "p":
		return m.skipTrack(key)
	case "s":
		if m.deviceID != "" && containsString(m.shared.Devices, m.deviceID) {
			m.status = "Leaving shared playback…"
			return m.order("leave", map[string]string{"deviceId": m.deviceID})
		}
		m.stopLocal()
		return m.syncArtwork()
	case "?":
		m.commands.helpOffset = 0
		m.helpOpen = true
	case "/":
		if m.library != nil {
			m.openSearch()
			return tea.Batch(m.startAnimation(), m.syncArtwork())
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		m.move(key)
		if !m.detail {
			return m.syncArtwork()
		}
	case "esc", "backspace", "left", "h", "tab", "shift+tab":
		if m.searchResults && (key == "tab" || key == "shift+tab") {
			m.searching, m.detail = true, false
			return tea.Batch(m.startAnimation(), m.syncArtwork())
		} else if m.searchResults {
			m.restoreSearch()
		} else if key == "tab" || key == "shift+tab" {
			m.detail = !m.detail && len(m.filtered) > 0
		} else {
			m.detail = false
		}
		return m.syncArtwork()
	case "enter", "right", "l":
		if m.detail {
			return m.playTracks(m.selectedTracks(), m.trackIndex)
		}
		if len(m.filtered) > 0 {
			m.detail = true
			return m.syncArtwork()
		}
	}
	return nil
}
