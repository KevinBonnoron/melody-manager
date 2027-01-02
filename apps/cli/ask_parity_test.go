package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestAskActionConfirmationFromTerminal(t *testing.T) {
	writes := 0
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == askPath {
			w.Write([]byte(`{"context":"next","blocks":[{"type":"Tracks","props":{"order":"popular","album":"World","results":[{"id":"record","name":"Song","plays":19}]}},{"type":"AppAction","props":{"action":"coverSize","value":"large"}}]}`))
			return
		}
		var payload struct {
			Preferences struct{ Library struct{ CoverSize string } }
		}
		if r.Method != "PATCH" || r.URL.Path != "/api/collections/users/records/listener" || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Preferences.Library.CoverSize != "large" {
			t.Error("wrong preference change")
		}
		writes++
	})
	m.client.token = "test"
	m.ask = askChat{open: true, mode: askCompose, draft: "My top song and bigger covers", revision: "v1"}
	m.Update(m.sendAsk()())
	view := func() string { return ansi.Strip(m.View().Content) }
	if !strings.Contains(view(), "Song · 19 plays") {
		t.Fatal(view())
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	for _, decision := range []string{"n", "y"} {
		m.Update(tab)
		m.Update(tab)
		m.Update(enter)
		if !strings.Contains(view(), "Set Web cover size to large?") || writes != 0 {
			t.Fatal(view())
		}
		_, cmd := m.Update(tea.KeyPressMsg{Text: decision})
		if decision == "n" && cmd != nil {
			t.Fatal("cancelled proposal was submitted")
		}
		if cmd != nil {
			m.Update(cmd())
		}
	}
	if writes != 1 || !strings.Contains(view(), "Web preference saved") {
		t.Fatalf("%d updates: %s", writes, view())
	}
}

func TestAskQueueOrderAndStaleConfirmation(t *testing.T) {
	m := askPlayer(t, func(http.ResponseWriter, *http.Request) { t.Error("changed a different queue") })
	m.shared = sharedState{List: []string{"first", "second"}, Order: []int{1, 0}, Track: "second"}
	var cards askCardLines
	cards.player("queue", 0, m.askTargets(), nil)
	if len(cards) != 3 || !strings.Contains(cards[1].text, "Now playing · second") || cards[2].actions[0].target != "first" {
		t.Fatalf("wrong playing order: %+v", cards)
	}
	cards.player("clearQueue", 0, m.askTargets(), nil)
	m.ask = askChat{open: true, mode: askCompose}
	m.activateAsk(&cards[3].actions[0])
	m.shared.List = []string{"third"}
	if m.askChoice("y") != nil || !strings.Contains(m.ask.notice, "changed") {
		t.Fatal("did not reject stale clear")
	}
}

func TestAskBrowserOpensOnlyApplicationPages(t *testing.T) {
	c := newClient(&Session{Server: "https://example.test/music"})
	for _, path := range []string{"/library?tab=albums", "/artists/artist123", "/admin/users", "/profile"} {
		if address, err := c.askPage(path); err != nil || address != c.server+path {
			t.Errorf("wrong destination: %q, %v", address, err)
		}
	}
	for _, path := range []string{"https://other.invalid", "//other.invalid", "/albums/..", "/artists/name%2Fmore", "/api/users"} {
		if _, err := c.askPage(path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}
