package main

import (
	"fmt"
	"image"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *playerModel) waiting() bool {
	return !m.ready && (!m.sharedReady || m.shared.Waiting || m.cancelTrack != nil)
}

func (m *playerModel) indicator() string {
	if m.paused {
		return "II"
	}
	return m.spinner.View()
}

func (m *playerModel) playerView(width int, p uiPalette) string {
	t := m.currentTrack()
	if t == nil {
		status := m.status
		if status == "" {
			status = "Choose an album or search the library."
		}
		return p.mutedText("◇  Nothing playing") + "\n" + p.mutedText(cleanText(status)) + "\n"
	}
	art := m.art.playback.lines
	x := 0
	if len(art) == 3 && m.playbackRows() == 3 {
		x = 8
		width -= x
	} else {
		art = nil
	}
	state, color := "PLAYING", p.green
	if m.paused {
		state, color = "PAUSED", p.yellow
	} else if m.waiting() {
		state, color = "LOADING", p.yellow
	}
	if m.trackKey.scanning {
		state, color = "FORWARD", p.accent
		if m.trackKey.key == "p" {
			state = "REWIND"
		}
	}
	label := m.indicator()
	if width >= 46 {
		label = fitLine(label, 3) + "  " + state
	}
	label = p.foreground(color).Bold(true).Render(label)
	title := p.foreground(p.text).Bold(true).Render(cleanText(t.Title))
	artist := t.artist
	if t.album != "" {
		artist += "  ·  " + t.album
	}
	repeat := "Repeat " + m.repeat.String()
	queue := fmt.Sprintf("%d / %d", m.playingIndex+1, len(m.queue))
	if m.status != "" {
		artist = cleanText(m.status)
	}
	position := m.position
	if m.trackKey.scanning {
		position = m.trackKey.target
	}
	duration := "--:--"
	fraction := 0.0
	if t.Duration > 0 && !math.IsInf(t.Duration, 0) {
		duration = formatPlaybackTime(t.Duration)
		fraction = position / t.Duration
	}
	time := formatPlaybackTime(position) + " / " + duration
	progress := ""
	if available := width - ansi.StringWidth(time) - 2; available > 1 {
		m.progress.SetWidth(available)
		m.progress.FullColor, m.progress.EmptyColor = p.accent, p.border
		if p.accent == nil {
			m.progress.FullColor, m.progress.EmptyColor = lipgloss.NoColor{}, lipgloss.NoColor{}
		}
		progress = m.progress.ViewAs(fraction)
	} else {
		progress, time = time, ""
	}
	if width < 30 {
		repeat, queue = "", ""
	}
	y := m.height - 4
	if m.height < 12 {
		y++
	}
	m.mouse.button(x, y, min(width, ansi.StringWidth(label)), "space")
	if repeat != "" {
		m.mouse.button(x+width-len(repeat), y, len(repeat), "r")
	}
	if time != "" {
		start := x + m.mouse.margin
		m.mouse.bar = image.Rect(start, m.height-2, start+m.progress.Width(), m.height-1)
	}
	lines := []string{
		leftRight(label+"  "+title, p.mutedText(repeat), width),
		leftRight(p.mutedText(cleanText(artist)), p.mutedText(queue), width),
		leftRight(progress, p.mutedText(time), width),
	}
	for i, line := range art {
		lines[i] = line + "  " + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m *playerModel) hints(width int, p uiPalette) string {
	var b strings.Builder
	used := 0
	add := func(key, label string) {
		start := used
		if start > 0 {
			start += 3
		}
		length := len(key) + 1 + len(label)
		if start+length > width {
			return
		}
		if start > 0 {
			b.WriteString("   ")
		}
		m.mouse.button(start, m.height-1, length, key)
		b.WriteString(p.highlight(key))
		b.WriteString(p.mutedText(" " + label))
		used = start + length
	}
	if m.ask.open {
		add("esc", "close")
		if m.ask.mode == askCompose {
			add("ctrl+n", "new")
			add("ctrl+l", "library")
			add("ctrl+r", "withdraw consent")
		}
		return b.String()
	}
	if m.searching {
		add("esc", "close")
		if len(m.filtered) == 0 {
			return b.String()
		}
		if m.detail || m.resultTrackIndex() >= 0 {
			add("enter", "play")
		} else {
			add("enter", "open")
		}
		add("tab", "focus")
		add("right", "play here")
		return b.String()
	}
	if m.commands.open || m.helpOpen {
		add("esc", "close")
		if !m.helpOpen {
			add("enter", "select")
		}
		return b.String()
	}
	if width < 68 {
		add("/", "search")
		add(":", "commands")
	}
	if m.ask.configured {
		add("a", "Ask Melody")
	}
	if m.library != nil {
		if m.detail {
			add("enter", "play")
			add("esc", "back")
		} else {
			add("enter", "open")
		}
	}
	if m.playing {
		if m.paused {
			add("space", "resume")
		} else {
			add("space", "pause")
		}
		add("p", "prev")
		add("n", "next")
	}
	if m.selectedTrack() != nil {
		add("f", "like")
		add("d", "ignore")
	}
	if m.library != nil {
		add("tab", "focus")
	}
	add("?", "help")
	add("q", "quit")
	return b.String()
}
