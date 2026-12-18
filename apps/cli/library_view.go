package main

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"
)

type playerItem struct {
	kind, title, meta, rating string
	playing                   bool
}

func (m *playerModel) currentTrack() *libraryTrack {
	if !m.playing || m.playingIndex < 0 || m.playingIndex >= len(m.queue) {
		return nil
	}
	return &m.queue[m.playingIndex]
}

func (m *playerModel) libraryItem(row int) playerItem {
	index := m.filtered[row]
	current := m.currentTrack()
	switch {
	case index == -1:
		return playerItem{title: "All tracks", meta: fmt.Sprintf("%d tracks", len(m.filteredTracks))}
	case index < -1:
		t := &m.filteredTracks[-index-2]
		meta := t.artist
		if t.album != "" {
			meta += " · " + t.album
		}
		return playerItem{kind: "TRACK", title: cleanText(t.Title), meta: cleanText(meta), rating: m.ratings[t.ID].Value, playing: current != nil && current.ID == t.ID}
	default:
		a := &m.library.Albums[index]
		return playerItem{kind: "ALBUM", title: cleanText(a.Album.Name), meta: cleanText(a.Artist), playing: current != nil && a.Album.ID != "" && current.Album == a.Album.ID}
	}
}

func (p uiPalette) rating(value string) string {
	switch value {
	case "like":
		return p.foreground(p.purple).Render("♥ ")
	case "dislike":
		return p.foreground(p.yellow).Render("× ")
	}
	return "  "
}

func (p uiPalette) selection(text string, width int) string {
	style := p.foreground(p.accent).Bold(true)
	if p.surface != nil {
		style = style.Background(p.surface)
	}
	return style.Render(fitLine("▌ "+text, width))
}

func (m *playerModel) albumList(lines []string, l layout, p uiPalette) {
	width := l.albums
	if len(lines) > 1 {
		label, count := "Albums", len(m.library.Albums)
		if m.searchResults {
			label, count = "Results", len(m.filtered)
		}
		heading := p.highlight(label)
		if m.detail {
			heading = p.mutedText(label)
		}
		lines[0] = leftRight(heading, p.mutedText(fmt.Sprint(count)), width)
		lines = lines[1:]
	}
	rows := l.albumRows()
	m.albumOffset = scrollOffset(m.albumOffset, m.albumIndex, len(m.filtered), rows)
	for row := 0; row < rows && m.albumOffset+row < len(m.filtered); row++ {
		i := m.albumOffset + row
		item := m.libraryItem(i)
		if m.searchResults && l.stride == 1 {
			lines[row] = renderPlayerItem(item, i == m.albumIndex, width, p)
			continue
		}
		title := item.title
		if m.searchResults {
			if item.rating != "" {
				title = p.rating(item.rating) + title
			}
			item.meta = leftRight(item.meta, item.kind, width-2)
		}
		if l.stride == 1 && width >= 46 && item.meta != "" {
			title = fitLine(title, width/2) + "  " + item.meta
		}
		if item.playing {
			title = leftRight(title, p.foreground(p.green).Render("▶"), width-2)
		}
		line := row * l.stride
		switch {
		case i == m.albumIndex && !m.detail:
			lines[line] = p.selection(title, width)
		case i == m.albumIndex:
			lines[line] = p.foreground(p.text).Bold(true).Render("│ " + title)
		default:
			lines[line] = p.foreground(p.text).Render("  " + title)
		}
		if l.stride == 2 {
			lines[line+1] = p.mutedText("  " + item.meta)
		}
	}
}

func (m *playerModel) albumSummary(lines []string, width int, p uiPalette) {
	album := m.selectedAlbum()
	title := "All tracks"
	tracks := m.selectedTracks()
	meta := fmt.Sprintf("%d tracks", len(tracks))
	if album != nil {
		title = cleanText(album.Album.Name)
	} else if i := m.resultTrackIndex(); i >= 0 {
		title = cleanText(m.filteredTracks[i].artist)
		meta = "Single track"
	}
	if len(lines) == 1 {
		lines[0] = leftRight(p.highlight(title), p.mutedText(meta), width)
		return
	}
	if album.Album.Year > 0 {
		meta = fmt.Sprintf("%d  ·  %s", album.Album.Year, meta)
	}
	var duration float64
	for i := range tracks {
		if tracks[i].Duration <= 0 {
			duration = 0
			break
		}
		duration += tracks[i].Duration
	}
	if duration > 0 {
		meta += "  ·  " + formatPlaybackTime(duration)
	}
	art := m.art.preview.lines
	rows := len(lines) - 1
	start := (rows - 3) / 2
	lines[start] = p.foreground(p.text).Bold(true).Render(title)
	lines[start+1] = p.highlight(cleanText(album.Artist))
	lines[start+2] = p.mutedText(meta)
	if len(art) == rows {
		for i, line := range art {
			lines[i] = line + "  " + lines[i]
		}
	}
	lines[rows] = p.rule(width)
}

func (m *playerModel) trackList(lines []string, l layout, p uiPalette) {
	if l.summary > 0 {
		m.albumSummary(lines[:l.summary], l.tracks, p)
		lines = lines[l.summary:]
	}
	tracks := m.selectedTracks()
	if len(tracks) == 0 {
		lines[0] = p.mutedText("No tracks in this album.")
		return
	}
	m.trackOffset = scrollOffset(m.trackOffset, m.trackIndex, len(tracks), len(lines))
	current := m.currentTrack()
	indexWidth := max(3, len(fmt.Sprint(len(tracks))))
	album := m.selectedAlbum()
	for row := 0; row < len(lines) && row+m.trackOffset < len(tracks); row++ {
		i := row + m.trackOffset
		t := &tracks[i]
		playing := current != nil && current.ID == t.ID
		index := fmt.Sprintf("%02d", i+1)
		if playing {
			index = m.indicator()
		}
		duration := "--:--"
		if t.Duration > 0 {
			duration = formatPlaybackTime(t.Duration)
		}
		title := cleanText(t.Title)
		if l.tracks >= 55 && t.artist != "" && (album == nil || t.artist != album.Artist) {
			title = fitLine(title, (l.tracks-16)*3/5) + "  " + p.mutedText(cleanText(t.artist))
		}
		index = fitLine(index, indexWidth)
		right := p.rating(m.ratings[t.ID].Value) + fmt.Sprintf("%5s", duration)
		if l.tracks < 22 {
			right = ""
		}
		switch {
		case i == m.trackIndex && (m.detail || m.resultTrackIndex() >= 0):
			lines[row] = p.selection(leftRight(index+" "+title, right, l.tracks-2), l.tracks)
		case playing:
			lines[row] = p.foreground(p.green).Bold(true).Render(leftRight("  "+index+" "+title, right, l.tracks))
		default:
			lines[row] = leftRight(p.mutedText("  "+index+" ")+p.foreground(p.text).Render(title), p.mutedText(right), l.tracks)
		}
	}
}

func renderPlayerItem(item playerItem, selected bool, width int, p uiPalette) string {
	kind := ""
	if width >= 20 {
		kind = p.mutedText(item.kind + "  ")
	}
	text := item.title
	if width >= 30 {
		text = fitLine(text, (width-12)*3/5) + "  " + p.mutedText(item.meta)
	}
	line := kind + p.rating(item.rating) + text
	if selected {
		return p.selection(line, width)
	}
	if item.playing {
		return fitLine(p.foreground(p.green).Render("▶ "+line), width)
	}
	return fitLine("  "+line, width)
}

func (m *playerModel) searchView(width int, p uiPalette) string {
	cursor := "█"
	if m.animationFrame/3%2 != 0 {
		cursor = " "
	}
	return queryLine(m.query, cursor, width, p)
}

func queryLine(text, cursor string, width int, p uiPalette) string {
	if width <= 0 {
		return ""
	}
	query := cleanText(text) + cursor
	if overflow := ansi.StringWidth(query) - width; overflow > 0 {
		query = ansi.TruncateLeft(query, overflow+1, "…")
	}
	return fitLine(p.highlight(query), width)
}
