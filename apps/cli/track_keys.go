package main

import (
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	repeatTimeout = 350 * time.Millisecond
	repeatGap     = 140 * time.Millisecond
	scanStep      = 100 * time.Millisecond
)

func firstRepeatTimeout(keyReleases bool) time.Duration {
	delay, err := time.ParseDuration(os.Getenv("MELODY_KEY_REPEAT_TIMEOUT"))
	if err == nil && delay > 0 && delay <= 10*time.Second {
		return delay
	}
	if keyReleases {
		return 1350 * time.Millisecond
	}
	return 650 * time.Millisecond
}

type trackKey struct {
	key        string
	doubleTap  bool
	scanning   bool
	target     float64
	lastRepeat time.Time
}

type trackKeyTick struct {
	generation uint64
}

func (m *playerModel) trackTimer(delay time.Duration) tea.Cmd {
	m.trackGeneration++
	generation := m.trackGeneration
	return tea.Tick(delay, func(time.Time) tea.Msg { return trackKeyTick{generation} })
}

func (m *playerModel) pressTrackKey(key string, repeat bool) tea.Cmd {
	if m.shared.Track == "" {
		return nil
	}
	k := &m.trackKey
	if k.key != key {
		if repeat {
			return nil
		}
		*k = trackKey{key: key}
		return m.trackTimer(firstRepeatTimeout(m.keyReleases))
	}
	// Plain terminals send identical presses for a double tap and the start of auto-repeat.
	if !repeat && !k.scanning && !k.doubleTap {
		k.doubleTap = true
		return m.trackTimer(repeatGap)
	}
	k.lastRepeat = time.Now()
	if k.scanning {
		return nil
	}
	return m.scanTrack()
}

func (m *playerModel) scanTrack() tea.Cmd {
	k := &m.trackKey
	if !k.scanning {
		k.scanning, k.target = true, m.position
	}
	delta := 2.0
	if k.key == "p" {
		delta = -delta
	}
	k.target = m.clampPosition(k.target + delta)
	return m.trackTimer(scanStep)
}

func (m *playerModel) releaseTrackKey() tea.Cmd {
	k := m.trackKey
	m.trackKey = trackKey{}
	if !k.scanning {
		skip := m.skipTrack(k.key)
		if k.doubleTap {
			return tea.Sequence(skip, skip)
		}
		return skip
	}
	m.seekGeneration++
	m.position = k.target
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
