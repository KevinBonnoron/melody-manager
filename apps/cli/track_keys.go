package main

import tea "charm.land/bubbletea/v2"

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
