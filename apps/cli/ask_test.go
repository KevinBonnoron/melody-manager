package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func askPlayer(t *testing.T, handler http.HandlerFunc) *playerModel {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == askPath {
			io.WriteString(w, `{"configured":true,"revision":"v1"}`)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	c := newClient(&Session{Server: s.URL})
	c.userID = "listener"
	return &playerModel{ctx: t.Context(), client: c, width: 82, height: 24, library: &Library{}, deviceID: "cli"}
}

func TestAskFromRunningPlayerPreservesPlaybackAndResumes(t *testing.T) {
	var requests []askRequest
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		var req askRequest
		if r.URL.Path != askPath || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		requests = append(requests, req)
		if req.LibraryAccess == "ask" {
			io.WriteString(w, `{"requestLibraryAccess":true}`)
			return
		}
		io.WriteString(w, `{"context":"opaque","blocks":[{"type":"Text","props":{"text":"Try a live album."}}]}`)
	})
	m.playing, m.paused, m.position, m.albumIndex = true, true, 17, 3
	press := func(msg tea.Msg) {
		t.Helper()
		_, cmd := m.Update(msg)
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	text := func(s string) { press(tea.KeyPressMsg{Text: s}) }
	view := func() string { return ansi.Strip(m.View().Content) }
	press(m.checkAsk()())
	for _, query := range []string{"ask", "melody ask"} {
		text(":")
		press(tea.PasteMsg{Content: query + " Find an album"})
		press(tea.KeyPressMsg{Code: tea.KeyEnter})
		if !strings.Contains(view(), "I agree") || !strings.Contains(view(), "Find an album") || len(requests) != 0 {
			t.Fatalf("missing consent before %q: %s", query, view())
		}
		if query == "ask" {
			text("n")
		}
	}
	text("y")
	if len(requests) != 1 || requests[0].LibraryAccess != "ask" || !strings.Contains(view(), "This conversation") {
		t.Fatalf("catalog was not gated: %+v", requests)
	}
	text("c")
	if len(requests) != 2 || requests[1].Prompt != "Find an album" || requests[1].LibraryAccess != "allow" || !strings.Contains(view(), "Try a live album.") {
		t.Fatalf("permission failed to resume the same turn: %+v", requests)
	}
	press(tea.PasteMsg{Content: "More "})
	press(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.ask.open || !m.playing || !m.paused || m.position != 17 || m.albumIndex != 3 {
		t.Fatal("leaving the chat changed the player or cursor")
	}
	text("a")
	if !strings.Contains(view(), "Try a live album.") || !strings.Contains(view(), "More ") {
		t.Fatal("lost the draft or history")
	}
	for _, letter := range "quiet?" {
		text(string(letter))
	}
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(requests) != 3 || requests[2] != (askRequest{Revision: "v1", Prompt: "More quiet?", LibraryAccess: "allow", Context: "opaque"}) || m.helpOpen {
		t.Fatalf("follow-up reached the wrong destination: %+v", requests)
	}
	press(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.ask.continuation != "" || m.ask.access != "" || strings.Contains(view(), "live album") {
		t.Fatal("new conversation retained private state")
	}
	press(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	text("c")
	press(tea.KeyPressMsg{Code: tea.KeyEscape})
	text("a")
	if m.ask.access != "" {
		t.Fatal("unused temporary grant survived closing the chat")
	}
	press(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	text("a")
	press(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.ask.access != "always" {
		t.Fatal("new conversation revoked permanent access")
	}
	press(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	text("n")
	if !m.ask.open || m.ask.access != "always" {
		t.Fatal("canceling withdrawal revoked access")
	}
	press(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	text("y")
	text("a")
	if !strings.Contains(view(), "I agree") || m.ask.access != "" || len(requests) != 3 {
		t.Fatal("withdrawal did not restore the consent gate")
	}
}

func TestAskCanceledTurnCannotReplaceNewConversation(t *testing.T) {
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) { t.Error("canceled question reached the server") })
	m.ask = askChat{open: true, mode: askCompose, draft: "First"}
	cmd := m.sendAsk()
	old := m.ask.request
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if msg := cmd().(askAnswered); msg.err == nil {
		t.Fatal("turn was not canceled")
	}
	m.ask.open = true
	m.ask.newConversation()
	m.Update(askAnswered{request: old, response: askResponse{RequestLibraryAccess: true}})
	if m.ask.mode != askCompose || m.ask.notice != "" {
		t.Fatal("late response replaced the new conversation")
	}
}

func TestAskSaveNeedsConfirmationAndCannotBeRepeated(t *testing.T) {
	var saves int
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/playlists" || r.Method != http.MethodPost {
			t.Errorf("unexpected action: %s", r.URL.Path)
		}
		saves++
		w.WriteHeader(http.StatusNoContent)
	})
	m.ask = askChat{open: true, mode: askCompose, history: []askLine{{action: &askAction{kind: "save", label: "Save playlist", title: "Mix", tracks: []string{"b", "a"}}}}}
	for _, size := range [][2]int{{34, 12}, {82, 24}} {
		m.width, m.height = size[0], size[1]
		for _, line := range strings.Split(m.View().Content, "\n") {
			if ansi.StringWidth(line) > m.width {
				t.Fatalf("overflow: %q", line)
			}
		}
	}
	for _, confirm := range []string{"n", "y"} {
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil || !strings.Contains(ansi.Strip(m.View().Content), "Confirm") || saves != 0 {
			t.Fatal("save bypassed confirmation")
		}
		_, cmd = m.Update(tea.KeyPressMsg{Text: confirm})
		if cmd != nil {
			m.Update(cmd())
		}
	}
	m.View()
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if saves != 1 || m.ask.selected != nil || !strings.Contains(ansi.Strip(m.View().Content), "Playlist saved") {
		t.Fatal("save did not complete exactly once")
	}
}
