package main

import (
	"context"
	"errors"
	"net/http"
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
	askRequested
	askLibrary
	askWithdraw
	askConfirm
	askApplying
)

type askAction struct {
	kind, label, title, origin, theme string
	tracks                            []string
}

type askLine struct {
	text   string
	muted  bool
	action *askAction
}

type askChat struct {
	open, configured, checking  bool
	mode                        askMode
	revision, access            string
	draft, continuation, notice string
	submitOnOpen                bool
	request                     *askRequest
	cancel                      context.CancelFunc
	history                     []askLine
	selected                    *askAction
	askViewport
}

type askChecked struct {
	status           askStatus
	accepted, always bool
	err              error
}

type askAnswered struct {
	request  *askRequest
	response askResponse
	err      error
}

type askApplied struct{ err error }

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
			msg.accepted, msg.always, msg.err = m.client.askConsent(status.Revision)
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
	if a.revision != msg.status.Revision || !msg.accepted || (a.access == "always" && !msg.always) {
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
	if msg.always {
		a.access = "always"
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
	a.history, a.selected, a.askViewport = nil, nil, askViewport{}
	a.continuation, a.draft, a.notice = "", "", ""
	a.mode, a.submitOnOpen = askCompose, false
	if a.access != "always" {
		a.access = ""
	}
}

func (a *askChat) close() {
	a.open, a.submitOnOpen = false, false
	if a.mode == askThinking {
		a.cancel()
		a.request, a.cancel = nil, nil
	}
	if a.mode != askConsent && a.mode != askUnavailable && a.mode != askApplying {
		a.mode, a.selected = askCompose, nil
	}
	if a.access == "conversation" && a.continuation == "" {
		a.access = ""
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
	if m.loading {
		a.mode, a.notice = askWaiting, "Waiting for your library…"
		return nil
	}
	access := "ask"
	switch a.access {
	case "conversation", "always":
		access = "allow"
	case "off":
		access = "off"
	}
	req := &askRequest{Revision: a.revision, Prompt: prompt, Context: a.continuation, LibraryAccess: access}
	ctx, cancel := context.WithCancel(m.ctx)
	a.mode, a.request, a.cancel, a.notice = askThinking, req, cancel, ""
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
	a.mode, a.request, a.cancel = askCompose, nil, nil
	if msg.err != nil {
		var failure *apiError
		if errors.As(msg.err, &failure) {
			switch failure.Status {
			case http.StatusConflict, http.StatusServiceUnavailable:
				*a = askChat{open: true, draft: a.draft}
				return m.checkAsk()
			case http.StatusGone:
				a.newConversation()
				a.draft, a.notice = msg.request.Prompt, "Conversation expired. Enter starts a new one."
				return nil
			}
		}
		a.notice = "No answer. Press Enter to retry or edit your question."
		return nil
	}
	if msg.response.RequestLibraryAccess && msg.request.LibraryAccess == "ask" {
		a.mode = askRequested
		return nil
	}
	if len(msg.response.Blocks) == 0 || msg.response.Context == "" {
		a.notice = "Invalid reply. Press Enter to retry."
		return nil
	}
	a.continuation, a.draft = msg.response.Context, ""
	a.turnStart = len(a.history)
	a.history = append(a.history, askLine{text: "You · " + msg.request.Prompt, muted: true})
	a.history = append(a.history, msg.response.lines(m.library)...)
	a.revealTurn = true
	return nil
}

func (m *playerModel) chooseAccess(choice string) tea.Cmd {
	a := &m.ask
	if (choice == "always") != (a.access == "always") {
		if err := m.client.saveAskConsent(a.revision, true, choice == "always"); err != nil {
			a.notice = "Could not save library access."
			return nil
		}
	}
	requested := a.mode == askRequested
	if choice == "off" && (a.access == "conversation" || a.access == "always") {
		a.newConversation()
	}
	a.access, a.mode, a.notice = choice, askCompose, ""
	if requested {
		return m.sendAsk()
	}
	return nil
}

func (m *playerModel) activateAsk(action *askAction) tea.Cmd {
	a := &m.ask
	a.selected, a.notice = nil, ""
	switch action.kind {
	case "play":
		cmd := m.playIDs(action.tracks)
		if cmd == nil {
			a.notice = m.status
		} else {
			a.close()
		}
		return cmd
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
	case "save", "track", "playlist", "artist", "album":
		a.mode, a.selected = askConfirm, action
	}
	return nil
}

func (m *playerModel) askApplied(msg askApplied) {
	a := &m.ask
	a.mode = askCompose
	if msg.err != nil {
		a.notice = "Could not complete the action: " + cleanText(msg.err.Error())
		a.selected = nil
		return
	}
	a.notice = "Import requested."
	if a.selected.kind == "save" {
		a.notice = "Playlist saved."
	}
	for i, line := range a.history {
		if line.action == a.selected || (a.selected.origin != "" && line.action != nil && line.action.origin == a.selected.origin) {
			a.history[i] = askLine{text: line.action.label + " · done", muted: true}
		}
	}
	a.selected, a.wrapWidth = nil, 0
}
