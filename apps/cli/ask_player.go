package main

import (
	"cmp"

	tea "charm.land/bubbletea/v2"
)

type askTargets struct {
	current, selected, album, albumName string
	ratings                             map[string]trackRating
	shared                              sharedState
}

func (m *playerModel) askTargets() askTargets {
	t := askTargets{current: m.shared.Track, ratings: m.ratings, shared: m.shared}
	if track := m.selectedTrack(); track != nil {
		t.selected = track.ID
	}
	if album := m.selectedAlbum(); album != nil {
		t.album, t.albumName = album.Album.ID, album.Album.Name
	}
	return t
}

var playerProposals = map[string]struct{ label, key string }{
	"like":             {"Like", ""},
	"dislike":          {"Dislike", ""},
	"clearRating":      {"Remove rating", ""},
	"likeSelection":    {"Like selected track", ""},
	"dislikeSelection": {"Dislike selected track", ""},
	"pause":            {"Pause", "space"},
	"resume":           {"Resume here", "space"},
	"next":             {"Next track", "n"},
	"previous":         {"Previous track", "p"},
	"seekForward":      {"Forward 5 seconds", "."},
	"seekBackward":     {"Back 5 seconds", ","},
	"seekTo":           {"Jump to", ""},
	"stop":             {"Stop playback here", "s"},
	"repeatOne":        {"Repeat this track", ""},
	"repeatAll":        {"Repeat the queue", ""},
	"repeatOff":        {"Turn off repeat", ""},
	"playSelection":    {"Play selection", ""},
	"openSelection":    {"Open selected album", "enter"},
	"switchFocus":      {"Switch album / track focus", "tab"},
	"search":           {"Search library", "/"},
	"help":             {"Keyboard shortcuts", "?"},
	"commands":         {"Open command palette", ":"},
	"quit":             {"Quit Melody", ""},
}

func (out *askCardLines) player(command string, seconds int, t askTargets, tracks askTracks) {
	switch command {
	case "devices":
		out.appAction(&askProps{Action: "devices"})
		return
	case "shuffleOn", "shuffleOff":
		label := "Turn off shuffle"
		if command == "shuffleOn" {
			label = "Turn on shuffle"
		}
		out.action(askAction{kind: "queue", command: command, label: label})
		return
	case "queue", "clearQueue":
		state := t.shared
		if len(state.List) == 0 {
			out.line("The queue is empty.", true)
			return
		}
		if command == "clearQueue" {
			out.action(askAction{kind: "queue", command: command, label: "Clear queue · " + askCount(len(state.List), "track"), tracks: state.List})
			return
		}
		out.line("Queue · "+askCount(len(state.List), "track"), false)
		for i := range state.List {
			at := i
			if len(state.Order) == len(state.List) {
				at = state.Order[i]
			}
			if at < 0 || at >= len(state.List) {
				continue
			}
			id := state.List[at]
			name := cmp.Or(tracks.label(id), id)
			if id == t.current {
				out.line("Now playing · "+name, false)
			} else {
				out.action(askAction{kind: "queue", command: "skip", target: id, label: "Skip to " + name})
			}
		}
		return
	}
	proposal, ok := playerProposals[command]
	if !ok {
		out.line("This action is unavailable in the terminal.", true)
		return
	}
	a := askAction{kind: "player", command: command, label: proposal.label}
	switch command {
	case "like", "dislike", "clearRating":
		if t.current == "" {
			out.line("No current track. Start playback first.", true)
			return
		}
		a.target = t.current
		a.label = askParts(a.label, cmp.Or(tracks.label(t.current), t.current))
	case "pause", "resume", "stop", "next", "previous", "seekForward", "seekBackward", "seekTo", "repeatOne":
		a.kind, a.seconds = "transport", seconds
	case "likeSelection", "dislikeSelection", "playSelection", "openSelection":
		if command == "openSelection" || command == "playSelection" && t.selected == "" {
			a.target = t.album
			a.label = askParts(a.label, t.albumName)
		} else {
			a.target = t.selected
			a.label = askParts(a.label, cmp.Or(tracks.label(t.selected), t.selected))
		}
		if a.target == "" {
			out.line("Nothing selected. Choose an item in the library first.", true)
			return
		}
	}
	out.action(a)
}

func (s sharedState) adjacentTrack(command string) string {
	if s.Track == "" || s.Index < 0 || s.Index >= len(s.Order) {
		return ""
	}
	index := s.Index
	if command == "previous" {
		index--
	} else if at := s.Order[index]; at >= 0 && at < len(s.List) && s.List[at] == s.Track {
		index++
	}
	if s.Repeat == "all" {
		index = (index + len(s.Order)) % len(s.Order)
	}
	if index < 0 || index >= len(s.Order) {
		return ""
	}
	at := s.Order[index]
	if at < 0 || at >= len(s.List) {
		return ""
	}
	return s.List[at]
}

func (m *playerModel) updateAskControl(action *askAction) {
	id := m.shared.Track
	label := playerProposals[action.command].label
	unavailable := id == ""
	switch action.command {
	case "next", "previous":
		id = m.shared.adjacentTrack(action.command)
		unavailable = id == ""
		if id == m.shared.Track {
			id = ""
		}
	case "pause":
		unavailable = unavailable || !m.shared.Playing
	case "resume":
		unavailable = unavailable || m.shared.Playing
	case "repeatOne":
		unavailable = unavailable || m.shared.Repeat == "one"
	case "seekTo":
		label += " " + formatPlaybackTime(float64(action.seconds))
	}
	if id != "" {
		index := m.playingIndex
		if id != m.shared.Track {
			index = -1
			for i := range m.queue {
				if m.queue[i].ID == id {
					index = i
					break
				}
			}
		}
		if index >= 0 && index < len(m.queue) {
			t := &m.queue[index]
			label = cleanText(askParts(label, t.Title, t.artist))
			if action.command == "seekTo" && t.Duration > 0 && float64(action.seconds) > t.Duration {
				unavailable = true
			}
		}
	}
	if action.label != label || action.done != unavailable {
		action.label, action.done = label, unavailable
		m.ask.wrapWidth = 0
		if unavailable && m.ask.selected == action {
			m.ask.selected = nil
		}
	}
}

func (m *playerModel) activatePlayer(action *askAction) tea.Cmd {
	a := &m.ask
	command := action.command
	switch command {
	case "like", "dislike", "clearRating", "likeSelection", "dislikeSelection":
		if m.ratings == nil {
			a.notice = "Ratings are not available yet."
			return nil
		}
		value := ""
		switch command {
		case "like", "likeSelection":
			value = "like"
		case "dislike", "dislikeSelection":
			value = "dislike"
		}
		cmd := m.saveRating(action.target, value)
		if cmd == nil {
			a.notice = "Rating is already up to date."
			if m.ratingPending[action.target] {
				a.notice = "Saving rating…"
			}
			return nil
		}
		a.mode, a.selected = askApplying, action
		return cmd
	case "openSelection":
		if album := m.selectedAlbum(); album == nil || album.Album.ID != action.target || m.detail {
			a.notice = "The selection is no longer available to open."
			return nil
		}
	case "playSelection":
		t := m.askTargets()
		if cmp.Or(t.selected, t.album) != action.target {
			a.notice = "Your selection has changed."
			return nil
		}
		tracks := m.selectedTracks()
		index := 0
		if t.selected != "" {
			index = m.trackIndex
		}
		if index < len(tracks) && tracks[index].ID == m.shared.Track && m.shared.Playing {
			a.notice = "Already playing."
			return nil
		}
		a.close()
		return m.playTracks(tracks, index)
	case "quit":
		a.mode, a.selected = askConfirm, action
		return nil
	}
	if command == "pause" && !m.shared.Playing || command == "resume" && m.shared.Playing {
		a.notice = "Playback is already in that state."
		return nil
	}
	a.close()
	switch command {
	case "seekTo":
		return m.seekBy(float64(action.seconds) - m.position)
	case "repeatOne":
		return m.setRepeat(repeatOne)
	case "repeatAll":
		return m.setRepeat(repeatAll)
	case "repeatOff":
		return m.setRepeat(repeatOff)
	default:
		return m.action(playerProposals[command].key)
	}
}
