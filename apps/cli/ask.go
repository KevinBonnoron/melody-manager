package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type askMode int

const (
	askUnavailable askMode = iota
	askConsent
	askCompose
	askWaiting
	askThinking
	askWithdraw
	askConfirm
	askApplying
)

type askProposal struct {
	library *askLibraryProposal
	app     *askAppProposal
}

type askAction struct {
	kind, label, title, origin, theme string
	command, target                   string
	seconds                           int
	tracks                            []string
	list                              *askTrackList
	proposal                          *askProposal
	done                              bool
}

type askLine struct {
	text, detail                  string
	muted, heading, compact, user bool
	actions                       []askAction
}

type askTrackList struct {
	expanded bool
	rows     []askLine
}

type askChat struct {
	open, configured, checking  bool
	mode                        askMode
	revision                    string
	draft, continuation, notice string
	submitOnOpen                bool
	request                     *askRequest
	targets                     askTargets
	cancel                      context.CancelFunc
	history                     []askLine
	liveControls                []*askAction
	selected                    *askAction
	focus                       string
	askViewport
}

type askChecked struct {
	status   askStatus
	accepted bool
	err      error
}

type askAnswered struct {
	request  *askRequest
	response askResponse
	err      error
}

type askApplied struct {
	err    error
	notice string
}

func askCommand(query string) (string, bool) {
	query = strings.TrimSpace(query)
	if strings.EqualFold(query, "Ask Melody") {
		return "", true
	}
	query = strings.TrimPrefix(query, "melody ")
	name, question, _ := strings.Cut(query, " ")
	return strings.TrimSpace(question), strings.EqualFold(name, "ask")
}

func (a *askChat) setQuestion(question string) {
	if prompt := strings.TrimSpace(cleanText(question)); prompt != "" {
		a.draft, a.submitOnOpen = prompt, true
	}
}

func (m *playerModel) openAsk(question string) tea.Cmd {
	a := &m.ask
	a.open = true
	if a.mode == askApplying {
		return nil
	}
	a.selected = nil
	a.setQuestion(question)
	return m.checkAsk()
}

func (m *playerModel) checkAsk() tea.Cmd {
	if m.ask.checking {
		return nil
	}
	m.ask.checking = true
	return func() tea.Msg {
		status, err := m.client.askStatus(m.ctx)
		msg := askChecked{status: status, err: err}
		if err == nil && status.Configured {
			msg.accepted, msg.err = m.client.askConsent(status.Revision)
		}
		return msg
	}
}

func (m *playerModel) askChecked(msg askChecked) tea.Cmd {
	a := &m.ask
	a.checking = false
	if msg.err != nil {
		a.mode, a.notice = askUnavailable, "Could not check Ask Melody. Press Enter to retry."
		return nil
	}
	if !msg.status.Configured || msg.status.Revision == "" {
		*a = askChat{open: a.open, notice: "Ask Melody is not configured on this server."}
		return nil
	}
	if a.revision != msg.status.Revision || !msg.accepted {
		draft := a.draft
		if a.revision != "" && !a.submitOnOpen {
			draft = ""
		}
		*a = askChat{open: a.open, draft: draft, submitOnOpen: a.submitOnOpen}
	}
	a.configured, a.revision, a.notice = true, msg.status.Revision, ""
	if !msg.accepted {
		a.mode = askConsent
		return nil
	}
	return m.askReady()
}

func (m *playerModel) askReady() tea.Cmd {
	a := &m.ask
	a.mode = askCompose
	if a.open && a.submitOnOpen {
		a.submitOnOpen = false
		return m.sendAsk()
	}
	return nil
}

func (a *askChat) newConversation() {
	a.history, a.liveControls, a.selected, a.askViewport = nil, nil, nil, askViewport{}
	a.continuation, a.draft, a.notice = "", "", ""
	a.mode, a.submitOnOpen = askCompose, false
}

func (a *askChat) close() {
	a.open, a.submitOnOpen = false, false
	a.focus = ""
	if a.request != nil {
		a.restoreQuestion()
	}
	if a.mode != askConsent && a.mode != askUnavailable && a.mode != askApplying {
		a.mode, a.selected = askCompose, nil
	}
}

func (m *playerModel) sendAsk() tea.Cmd {
	a := &m.ask
	prompt := strings.TrimSpace(a.draft)
	if prompt == "" {
		return nil
	}
	if utf8.RuneCountInString(prompt) > 1000 {
		a.notice = "Shorten your question to 1,000 characters."
		return nil
	}
	a.request = &askRequest{Revision: a.revision, Prompt: prompt, Context: a.continuation}
	a.targets = m.askTargets()
	a.draft, a.notice = "", ""
	a.turnStart = len(a.history)
	a.history = append(a.history, askLine{text: "You · " + prompt, muted: true, user: true})
	a.revealTurn = true
	if m.loading {
		a.mode, a.notice = askWaiting, "Waiting for your library…"
		return nil
	}
	return m.dispatchAsk()
}

func (a *askChat) restoreQuestion() {
	if a.cancel != nil {
		a.cancel()
	}
	a.draft = a.request.Prompt
	a.history = a.history[:a.turnStart]
	a.request, a.cancel = nil, nil
	a.wrapWidth, a.revealTurn = 0, false
}

func (m *playerModel) dispatchAsk() tea.Cmd {
	a := &m.ask
	req := a.request
	ctx, cancel := context.WithCancel(m.ctx)
	a.mode, a.cancel, a.notice = askThinking, cancel, ""
	return func() tea.Msg {
		defer cancel()
		reply, err := m.client.ask(ctx, *req)
		return askAnswered{req, reply, err}
	}
}

func (m *playerModel) askAnswered(msg askAnswered) tea.Cmd {
	a := &m.ask
	if msg.request != a.request {
		return nil
	}
	a.mode, a.cancel = askCompose, nil
	if msg.err != nil {
		a.restoreQuestion()
		var failure *apiError
		if errors.As(msg.err, &failure) {
			switch failure.Status {
			case http.StatusConflict, http.StatusServiceUnavailable:
				*a = askChat{open: true, draft: a.draft}
				return m.checkAsk()
			case http.StatusTooManyRequests:
				a.notice = "Ask Melody is busy. Wait a moment, then press Enter to retry."
				return nil
			case http.StatusGone:
				a.newConversation()
				a.draft, a.notice = msg.request.Prompt, "Conversation expired. Enter starts a new one."
				return nil
			}
		}
		a.notice = "No answer. Press Enter to retry or edit your question."
		return nil
	}
	if len(msg.response.Blocks) == 0 || msg.response.Context == "" {
		a.restoreQuestion()
		a.notice = "Invalid reply. Press Enter to retry."
		return nil
	}
	a.continuation, a.request = msg.response.Context, nil
	a.history = append(a.history, askLine{})
	lines := msg.response.lines(m.library, a.targets)
	for _, line := range lines {
		for i := range line.actions {
			action := &line.actions[i]
			if action.kind == "transport" {
				a.liveControls = append(a.liveControls, action)
				m.updateAskControl(action)
			}
		}
	}
	a.history = append(a.history, lines...)
	a.revealTurn = true
	return nil
}

func (m *playerModel) activateAsk(action *askAction) tea.Cmd {
	a := &m.ask
	a.selected, a.notice, a.focus = nil, "", ""
	a.promptOffset = 0
	switch action.kind {
	case "preview":
		action.list.expanded = !action.list.expanded
		a.selected, a.wrapWidth = action, 0
		if action.list.expanded {
			action.label = "Show less"
		} else {
			action.label = "Show all " + askCount(len(action.list.rows), "track")
		}
	case "player", "transport":
		return m.activatePlayer(action)
	case "openAlbum", "playAlbum":
		item := m.library.askAlbum(action.target)
		if item == nil {
			a.notice = "Album no longer available."
			return nil
		}
		if action.kind == "playAlbum" {
			return m.playAskTracks(queueIDs(item.Tracks, 0))
		}
		index := m.library.albumIndex[action.target]
		position := slices.Index(m.filtered, index)
		for position < 0 && m.searchReturn != nil {
			m.restoreSearch()
			position = slices.Index(m.filtered, index)
		}
		if position < 0 {
			a.notice = "Album no longer available."
			return nil
		}
		m.albumIndex = position
		m.detail, m.trackIndex, m.trackOffset = true, 0, 0
		a.close()
		return m.syncArtwork()
	case "play":
		return m.playAskTracks(action.tracks)
	case "search":
		if m.library == nil {
			a.notice = "Library not available."
			return nil
		}
		a.close()
		m.openSearch()
		m.query = action.title
		m.updateFilter()
		return tea.Batch(m.startAnimation(), m.syncArtwork())
	case "theme":
		a.close()
		return m.action("theme:" + action.theme)
	case "themes":
		a.close()
		m.openCommands()
		m.commands.query = "theme"
	case "queue":
		if action.command == "clearQueue" {
			a.mode, a.selected = askConfirm, action
			return nil
		}
		a.close()
		return func() tea.Msg {
			if action.command == "skip" {
				return sharedOrderContext(m.ctx, m.client, "skip", map[string]string{"trackId": action.target})
			}
			return sharedOrderContext(m.ctx, m.client, "shuffle", map[string]bool{"shuffle": action.command == "shuffleOn"})
		}
	case "browser":
		address, err := m.client.askPage(action.target)
		if err != nil {
			a.notice = "Unknown page."
		} else if err := openBrowser(address); err != nil {
			a.notice = "Open in a browser: " + address
		}
	case "save", "track", "playlist", "artist", "album", "library", "app":
		a.mode, a.selected = askConfirm, action
	}
	return nil
}

func (m *playerModel) playAskTracks(ids []string) tea.Cmd {
	cmd := m.playIDs(ids)
	if cmd == nil {
		m.ask.notice = m.status
	} else {
		m.ask.close()
	}
	return cmd
}

func (m *playerModel) askApplied(msg askApplied) tea.Cmd {
	a := &m.ask
	a.mode = askCompose
	if msg.err != nil {
		a.notice = "Could not complete the action: " + cleanText(msg.err.Error())
		a.selected = nil
		return nil
	}
	var next tea.Cmd
	switch a.selected.kind {
	case "queue":
		a.notice = "Queue cleared."
	case "app", "library":
		if a.selected.kind == "app" && a.selected.command == "signOut" {
			return m.quit()
		}
		a.notice = cleanText(msg.notice)
		if a.selected.command == "share" {
			a.history = append(a.history, askLine{text: a.notice})
			a.notice = ""
			a.revealTurn = true
			a.turnStart = len(a.history) - 1
		}
		if a.selected.kind == "library" {
			switch a.selected.command {
			case "like", "dislike", "clearRating":
				next = m.reloadRatings
			case "delete", "merge":
				next = m.reloadLibrary
			}
		}
	case "save":
		a.notice = "Playlist saved."
	case "player":
		a.notice = m.status
	default:
		a.notice = "Import requested."
	}
	for _, line := range a.history {
		for i := range line.actions {
			action := &line.actions[i]
			if action == a.selected || a.selected.origin != "" && action.origin == a.selected.origin {
				action.done = true
				if action.kind == "save" {
					action.label = "Saved"
				} else {
					action.label += " · done"
				}
			}
		}
	}
	a.selected, a.wrapWidth = nil, 0
	return next
}
