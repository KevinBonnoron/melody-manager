package main

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	holdDelay = 350 * time.Millisecond
	scanStep  = 100 * time.Millisecond
)

type trackKey struct {
	key      string
	scanning bool
	target   float64
}

type trackKeyTick struct {
	generation uint64
}

func (m *playerModel) trackTimer(delay time.Duration) tea.Cmd {
	m.trackGeneration++
	generation := m.trackGeneration
	return tea.Tick(delay, func(time.Time) tea.Msg { return trackKeyTick{generation} })
}

func (m *playerModel) scanTrack() {
	k := &m.trackKey
	if !k.scanning {
		k.scanning, k.target = true, m.position
	}
	delta := 2.0
	if k.key == "p" {
		delta = -delta
	}
	k.target = m.clampPosition(k.target + delta)
}

func (m *playerModel) releaseTrackKey() tea.Cmd {
	k := m.trackKey
	m.trackKey = trackKey{}
	if !k.scanning {
		return m.skipTrack(k.key)
	}
	m.seekGeneration++
	m.position = k.target
	m.syncProgressTarget()
	return m.order("seek", map[string]float64{"position": k.target})
}

func (m *playerModel) skipTrack(key string) tea.Cmd {
	if m.shared.Track == "" {
		return nil
	}
	action := "next"
	if key == "p" {
		action = "previous"
	}
	m.status = "Skipping…"
	return m.order(action, map[string]any{})
}
