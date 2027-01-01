package main

import (
	"fmt"
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type layout struct {
	margin, width, top, body, bottom int
	albums, tracks, summary, stride  int
}

func (m *playerModel) layout() layout {
	l := layout{width: m.width, top: 2, bottom: 5, stride: 1}
	if m.width >= 40 {
		l.margin = 1
	}
	if m.width >= 90 {
		l.margin = 2
	}
	l.width -= 2 * l.margin
	if m.height >= 23 {
		l.top++
	} else if m.height < 12 {
		l.top, l.bottom = 1, 3
		if m.height < 6 {
			l.top, l.bottom = 0, min(1, max(m.height-1, 0))
			if m.searching && m.height >= 2 {
				l.top, l.bottom = 1, min(1, m.height-2)
			}
		}
	}
	l.body = max(1, m.height-l.top-l.bottom)
	if m.width >= 76 && m.height >= 14 {
		l.albums = min(44, l.width/3)
		l.tracks = l.width - l.albums - 5
	} else if m.detail {
		l.tracks = l.width
	} else {
		l.albums = l.width
	}
	if l.body >= 14 {
		l.stride = 2
	}
	if l.body > 1 {
		l.summary = 1
	}
	if l.tracks >= 36 && l.body >= 12 && m.selectedAlbum() != nil {
		l.summary = min(9, max(5, l.body/3)) + 1
	}
	return l
}

func (m *playerModel) previewRows() int { return max(m.layout().summary-1, 0) }

func (m *playerModel) playbackRows() int {
	if m.playing && m.height >= 12 && m.width >= 54 {
		return 3
	}
	return 0
}

func (l layout) albumRows() int {
	return max(1, l.body-1) / l.stride
}

func (m *playerModel) listHeight() int {
	l := m.layout()
	if m.detail {
		return max(1, l.body-l.summary)
	}
	return l.albumRows()
}

func (m *playerModel) headerView(width int, p uiPalette) []string {
	brand := p.highlight("♫ melody")
	if m.searching {
		prefix := p.highlight("/ ")
		if width >= 46 {
			prefix = brand + p.mutedText("   /   Search   ") + p.highlight("› ")
		}
		if width <= 2 {
			prefix = ""
		}
		return []string{prefix + m.searchView(width-ansi.StringWidth(prefix), p), p.rule(width), ""}
	}
	section := "Library"
	if m.searchResults {
		section = "Search results"
	}
	if width >= 32 {
		brand += p.mutedText("   /   ") + p.foreground(p.text).Bold(true).Render(section)
	}
	right := ""
	switch {
	case m.searchResults:
		right = p.mutedText(fmt.Sprintf("%d albums and tracks", len(m.filtered)))
	case m.deviceID != "":
		right = p.foreground(p.green).Render("●") + p.mutedText(" Connected")
	case m.loading:
		right = p.mutedText("Connecting…")
	}
	if width >= 68 && !m.searchResults {
		search, commands := "/", ":"
		if width >= 88 {
			search, commands = "/ · ctrl+k", ": · ctrl+p"
		}
		find := p.highlight(search) + p.mutedText(" Search")
		menu := p.highlight(commands) + p.mutedText(" Commands")
		right = find + "    " + menu + "     " + right
		x := width - ansi.StringWidth(right)
		m.mouse.button(x, 0, ansi.StringWidth(find), "/")
		m.mouse.button(x+ansi.StringWidth(find)+4, 0, ansi.StringWidth(menu), ":")
	}
	return []string{leftRight(brand, right, width), p.rule(width), ""}
}

func (m *playerModel) View() tea.View {
	v := tea.View{AltScreen: true, ReportFocus: true, MouseMode: tea.MouseModeCellMotion}
	v.KeyboardEnhancements = tea.KeyboardEnhancements{
		ReportEventTypes: true, ReportAllKeysAsEscapeCodes: true, ReportAssociatedText: true,
	}
	m.mouse = mouseTargets{buttons: m.mouse.buttons[:0]}
	if m.width <= 0 || m.height <= 0 {
		return v
	}
	m.ensureComponents()
	theme := m.theme
	var commands []paletteCommand
	preview := false
	if m.commands.open {
		v.MouseMode = tea.MouseModeAllMotion
		commands = m.filteredCommands()
		m.commands.selected = max(0, min(m.commands.selected, len(commands)-1))
		if len(commands) > 0 {
			if name, ok := strings.CutPrefix(commands[m.commands.selected].key, "theme:"); ok {
				theme, preview = name, true
			}
		}
	}
	p := paletteFor(theme)
	l := m.layout()
	m.mouse.margin = l.margin
	lines := make([]string, m.height)
	if l.top > 0 {
		copy(lines[:l.top], m.headerView(l.width, p))
	}
	body := lines[l.top : l.top+l.body]
	previewX, playbackX := -1, -1
	switch {
	case m.searching && len(m.filtered) == 0:
		body[0] = p.mutedText("No matching albums or tracks.")
	case m.loading:
		body[0] = p.highlight(m.spinner.View()) + " Loading library…"
	case m.libraryErr != "":
		body[0] = p.foreground(p.yellow).Render(cleanText(m.libraryErr))
	case m.library == nil || len(m.library.Tracks)+len(m.library.Albums) == 0:
		body[0] = p.mutedText("No music in your library.")
	default:
		if l.albums > 0 {
			m.albumList(body, l, p)
		}
		if l.tracks > 0 {
			tracks := body
			previewX = l.margin
			if l.albums > 0 {
				tracks = make([]string, len(body))
				previewX += l.albums + 5
			}
			m.trackList(tracks, l, p)
			if l.albums > 0 {
				divider := p.foreground(p.border).Render("  │  ")
				for i := range body {
					body[i] = fitLine(body[i], l.albums) + divider + tracks[i]
				}
			}
		}
	}
	footer := lines[len(lines)-l.bottom:]
	if l.bottom >= 3 {
		player := strings.Split(m.playerView(l.width, p), "\n")
		if l.bottom == 5 {
			footer[0] = p.rule(l.width)
			copy(footer[1:], player)
			if m.playbackRows() != 0 {
				playbackX = l.margin
			}
		} else {
			footer[0], footer[1] = player[0], player[2]
		}
	}
	if len(footer) > 0 && !m.ask.open {
		footer[len(footer)-1] = m.hints(l.width, p)
	}
	pad := strings.Repeat(" ", l.margin)
	overlay := m.commands.open || m.helpOpen || m.ask.open
	for i, line := range lines {
		if overlay && !preview {
			line = p.foreground(p.border).Faint(true).Render(ansi.Strip(line))
		}
		lines[i] = pad + fitLine(line, l.width) + pad
	}
	var modal string
	switch {
	case m.ask.open:
		modal = m.ask.modal(m.width, m.height, p)
	case m.commands.open:
		modal = m.commandModal(m.width, m.height, p, commands)
	case m.helpOpen:
		modal = m.helpModal(m.width, m.height, p)
	default:
		m.art.place(&v, previewX, l.top, playbackX, m.height-l.bottom+1)
	}
	if modal != "" {
		rows := strings.Split(modal, "\n")
		width := ansi.StringWidth(rows[0])
		x := max(0, (m.width-width)/2)
		y := max(0, (m.height-len(rows))/2)
		m.mouse.panel = image.Rect(x, y, x+width, y+len(rows))
		content := m.mouse.panel
		if width >= 8 {
			content = content.Inset(1)
		}
		if content.Dx() >= 9 {
			m.mouse.close = image.Rect(content.Max.X-9, content.Min.Y, content.Max.X, content.Min.Y+1)
		}
		if len(commands) > 0 {
			content.Min.Y += 2
			m.mouse.rows = content
		}
		for i, row := range rows[:min(m.height, len(rows))] {
			base := lines[y+i]
			end := x + ansi.StringWidth(row)
			lines[y+i] = fitLine(ansi.Cut(base, 0, x), x) + row + ansi.Cut(base, end, m.width)
		}
	}
	v.Content = strings.Join(lines, "\n")
	return v
}
