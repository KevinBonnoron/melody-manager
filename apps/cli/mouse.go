package main

import (
	"image"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"
)

type mouseButton struct {
	area image.Rectangle
	key  string
}

type mouseTargets struct {
	margin  int
	buttons []mouseButton
	panel   image.Rectangle
	close   image.Rectangle
	rows    image.Rectangle
	bar     image.Rectangle
}

func (t *mouseTargets) button(x, y, width int, key string) {
	x += t.margin
	t.buttons = append(t.buttons, mouseButton{image.Rect(x, y, x+width, y+1), key})
}

func (m *playerModel) pointAtCommand(x, y int) bool {
	if !m.commands.open || !image.Pt(x, y).In(m.mouse.rows) {
		return false
	}
	m.commands.selected = m.commands.offset + y - m.mouse.rows.Min.Y
	return true
}

type trackClick struct {
	id string
	at time.Time
	pt image.Point
}

func (m *playerModel) click(x, y int, now time.Time) tea.Cmd {
	pt := image.Pt(x, y)
	previous := m.pendingClick
	m.pendingClick = trackClick{}
	doubleClick := func(id string) bool {
		if previous.id == id && previous.pt == pt && now.Sub(previous.at) <= 400*time.Millisecond {
			return true
		}
		m.pendingClick = trackClick{id: id, at: now, pt: pt}
		return false
	}
	if m.ask.open {
		return m.askClick(pt)
	}
	if m.commands.open || m.helpOpen {
		if m.pointAtCommand(x, y) {
			return m.commandKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if pt.In(m.mouse.panel) && !pt.In(m.mouse.close) {
			return nil
		}
		if y == m.height-1 {
			for _, button := range m.mouse.buttons {
				if pt.In(button.area) && button.key == "enter" {
					return m.keyPress(tea.KeyPressMsg{Code: tea.KeyEnter})
				}
			}
		}
		return m.keyPress(tea.KeyPressMsg{Code: tea.KeyEscape})
	}
	for _, button := range m.mouse.buttons {
		if pt.In(button.area) {
			if m.searching && y == m.height-1 {
				return m.searchKey(tea.KeyPressMsg{Text: button.key})
			}
			return m.action(button.key)
		}
	}
	if pt.In(m.mouse.bar) {
		if track := m.currentTrack(); track != nil && track.Duration > 0 && !math.IsInf(track.Duration, 0) {
			fraction := float64(x-m.mouse.bar.Min.X) / float64(m.mouse.bar.Dx()-1)
			return m.seekBy(track.Duration*fraction - m.position)
		}
		return nil
	}
	l := m.layout()
	x, y = x-l.margin, y-l.top
	if m.library == nil || y < 0 || y >= l.body || x < 0 || x >= l.width {
		return nil
	}
	if x < l.albums {
		if l.body > 1 {
			y--
		}
		i := m.albumOffset + y/l.stride
		if y < 0 || i >= len(m.filtered) || y/l.stride >= l.albumRows() {
			return nil
		}
		if m.searchResults {
			m.albumIndex, m.detail = i, false
			if index := m.resultTrackIndex(); index >= 0 && !doubleClick(m.filteredTracks[index].ID) {
				m.searching = true
				m.focusResult()
				return tea.Batch(m.startAnimation(), m.syncArtwork())
			}
			return m.searchKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		}
		if i != m.albumIndex {
			m.albumIndex = i
			m.focusResult()
		}
		m.detail = true
		return m.syncArtwork()
	}
	if x >= l.width-l.tracks && y >= l.summary {
		i := m.trackOffset + y - l.summary
		if tracks := m.selectedTracks(); i < len(tracks) {
			m.trackIndex, m.detail = i, true
			if doubleClick(tracks[i].ID) {
				return m.action("enter")
			}
		}
	}
	return nil
}

// Drop duplicate reports before Bubble Tea renders a frame for each one.
func wheelFilter(now func() time.Time) func(tea.Model, tea.Msg) tea.Msg {
	var last tea.MouseWheelMsg
	var accepted time.Time
	return func(_ tea.Model, msg tea.Msg) tea.Msg {
		switch event := msg.(type) {
		case tea.MouseWheelMsg:
			at := now()
			if event == last && at.Sub(accepted) < 35*time.Millisecond {
				return nil
			}
			last, accepted = event, at
		case tea.MouseMotionMsg:
			if !accepted.IsZero() && event.X == last.X && event.Y == last.Y {
				return nil
			}
			accepted = time.Time{}
		case tea.MouseClickMsg, tea.KeyPressMsg, tea.PasteMsg, tea.WindowSizeMsg:
			accepted = time.Time{}
		}
		return msg
	}
}

func (m *playerModel) scroll(x, y, delta int) tea.Cmd {
	step := func(index, offset *int, count, rows int) {
		*index = max(0, min(*index+delta, count-1))
		*offset = scrollOffset(max(0, *offset+delta), *index, count, rows)
	}
	switch {
	case m.ask.open:
		m.ask.scroll(delta)
	case m.commands.open:
		step(&m.commands.selected, &m.commands.offset, len(m.filteredCommands()), commandPageSize(m.width, m.height))
	case m.helpOpen:
		last := max(0, len(shortcuts)-helpPageSize(m.width, m.height))
		m.commands.helpOffset = max(0, min(m.commands.helpOffset+delta, last))
	case m.library != nil:
		l := m.layout()
		x -= l.margin
		if y < l.top || y >= l.top+l.body || x < 0 || x >= l.width {
			return nil
		}
		if x < l.albums {
			previous := m.albumIndex
			step(&m.albumIndex, &m.albumOffset, len(m.filtered), l.albumRows())
			if m.detail || m.albumIndex != previous {
				m.detail = false
				m.focusResult()
				if m.searchResults && !m.searching {
					m.searching = true
					return tea.Batch(m.startAnimation(), m.syncArtwork())
				}
				return m.syncArtwork()
			}
		} else if x >= l.width-l.tracks && len(m.selectedTracks()) > 0 {
			m.detail = true
			step(&m.trackIndex, &m.trackOffset, len(m.selectedTracks()), l.body-l.summary)
		}
	}
	return nil
}
