package main

import (
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const previewDebounce = 150 * time.Millisecond

type artworkSlot struct {
	id         string
	client     *client
	rows       int
	mode       renderer
	generation uint64
	image      image.Image
	lines      []string
}

type artwork struct {
	preview  artworkSlot
	playback artworkSlot
}

type artworkMsg struct {
	preview    bool
	generation uint64
	id         string
	client     *client
	image      image.Image
	start      bool
}

func (m *playerModel) syncArtwork() tea.Cmd {
	mode := detectRenderer()
	previewID := ""
	if album := m.selectedAlbum(); album != nil {
		previewID = album.Album.ID
	}
	playbackID := ""
	if track := m.currentTrack(); track != nil {
		playbackID = track.Album
	}
	return tea.Batch(
		m.art.preview.sync(previewID, m.previewRows(), mode, m.client, true),
		m.art.playback.sync(playbackID, m.playbackRows(), mode, m.client, false),
	)
}

func (s *artworkSlot) sync(id string, rows int, mode renderer, c *client, preview bool) tea.Cmd {
	if rows <= 0 || mode == rendererNone || c == nil {
		id = ""
	}
	if s.id != id || s.client != c {
		s.generation++
		s.id, s.client = id, c
		s.image, s.lines = nil, nil
		s.rows, s.mode = rows, mode
		if id == "" {
			return nil
		}
		msg := artworkMsg{preview: preview, generation: s.generation, id: id, client: c}
		if preview {
			return tea.Tick(previewDebounce, func(time.Time) tea.Msg { return msg.withStart() })
		}
		return loadArtwork(msg, rows)
	}
	if s.rows != rows || s.mode != mode {
		s.rows, s.mode = rows, mode
		s.render()
	}
	return nil
}

func (s *artworkSlot) render() {
	if s.image == nil {
		s.lines = nil
		return
	}
	if s.mode == rendererAuto || s.mode == rendererKitty {
		// Native layers include Bubble Tea's own fallback on text terminals.
		blank := strings.Repeat(" ", 2*s.rows)
		s.lines = make([]string, s.rows)
		for i := range s.lines {
			s.lines[i] = blank
		}
		return
	}
	s.lines = renderCoverImage(s.image, s.rows, s.mode)
}

func (msg artworkMsg) withStart() artworkMsg {
	msg.start = true
	return msg
}

func loadArtwork(msg artworkMsg, rows int) tea.Cmd {
	return func() tea.Msg {
		data, err := fetchAlbumCover(msg.client, msg.id)
		if err == nil && len(data) != 0 {
			msg.image, _ = decodeCover(data, rows)
		}
		msg.start = false
		return msg
	}
}

func (m *playerModel) updateArtwork(msg artworkMsg) tea.Cmd {
	s := &m.art.playback
	if msg.preview {
		s = &m.art.preview
	}
	if s.generation != msg.generation || s.id != msg.id || s.client != msg.client || s.id == "" {
		return nil
	}
	if msg.start {
		if m.art.playback.id != msg.id || m.art.playback.image == nil {
			return loadArtwork(msg, s.rows)
		}
		msg.image = m.art.playback.image
	}
	s.image = msg.image
	s.render()
	return nil
}

func (a *artwork) place(v *tea.View, previewX, previewY, playbackX, playbackY int) {
	placeArtwork(v, &a.preview, previewX, previewY)
	placeArtwork(v, &a.playback, playbackX, playbackY)
}

func placeArtwork(v *tea.View, s *artworkSlot, x, y int) {
	if v == nil || x < 0 || y < 0 || s.image == nil || s.rows <= 0 || (s.mode != rendererAuto && s.mode != rendererKitty) {
		return
	}
	v.Images = append(v.Images, tea.Image{Image: s.image, X: x, Y: y, Width: s.rows * 2, Height: s.rows, Fit: tea.FitStretch})
}
