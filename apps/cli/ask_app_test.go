package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func askAppCard(t *testing.T, props string) askAction {
	t.Helper()
	_, actions := renderAskCards(t, `{"blocks":[{"type":"AppAction","props":`+props+`}]}`, nil)
	if len(actions) != 1 {
		t.Fatalf("expected one action for %s, got %+v", props, actions)
	}
	return actions[0]
}

func TestAskAppPreferencePatches(t *testing.T) {
	for _, tc := range []struct {
		props, label, fields, account, patch string
	}{
		{`{"action":"showMetadata","value":false}`, "Web", "", "", `{"preferences":{"library":{"showMetadata":false}}}`},
		{`{"action":"language","value":"fr"}`, "Web", "", "", `{"preferences":{"regional":{"language":"fr"}}}`},
		{`{"action":"density","value":"compact"}`, "Web", "", "", `{"preferences":{"appearance":{"density":"compact"}}}`},
		{`{"action":"waveStyle","value":"stroked"}`, "Web", "preferences", `{"preferences":{"appearance":{"theme":"prism"},"playback":{"progressShape":"auto","progressCursor":false}}}`, `{"preferences":{"playback":{"waveStyle":"stroked"}}}`},
		{`{"action":"normalizeLoudness","value":false}`, "off", "", "", `{"normalizeLoudness":false}`},
		{`{"action":"loudnessTarget","value":"quiet"}`, "-18 LUFS", "normalizeLoudness", `{"normalizeLoudness":true}`, `{"loudnessTarget":-18}`},
		{`{"action":"loudnessTarget","value":"normal"}`, "-14 LUFS", "normalizeLoudness", `{"normalizeLoudness":true}`, `{"loudnessTarget":-14}`},
		{`{"action":"loudnessTarget","value":"loud"}`, "-11 LUFS", "normalizeLoudness", `{"normalizeLoudness":true}`, `{"loudnessTarget":-11}`},
	} {
		t.Run(tc.props, func(t *testing.T) {
			action := askAppCard(t, tc.props)
			if action.kind != "app" || !strings.Contains(action.label, tc.label) {
				t.Fatalf("unclear confirmation: %+v", action)
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.patch), &want); err != nil {
				t.Fatal(err)
			}
			patches := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/collections/users/records/listener" || r.Header.Get("Authorization") != "Bearer token" {
					t.Errorf("unexpected account request: %s %s", r.Method, r.URL)
				}
				if r.Method == http.MethodGet && tc.fields != "" && r.URL.Query().Get("fields") == tc.fields {
					io.WriteString(w, tc.account)
					return
				}
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil || r.Method != http.MethodPatch || !reflect.DeepEqual(got, want) {
					t.Errorf("%s %v, %v; want only PATCH %v", r.Method, got, err, want)
				}
				patches++
				w.WriteHeader(http.StatusNoContent)
			}))
			c := newClient(&Session{Server: server.URL, Token: "token"})
			c.userID = "listener"
			message, err := c.applyAskApp(t.Context(), action)
			server.Close()
			if err != nil || message == "" || patches != 1 {
				t.Fatalf("%d patches, %q, %v", patches, message, err)
			}
		})
	}
}

func TestAskAppDoesNotChangePlaybackPrerequisites(t *testing.T) {
	for _, tc := range []struct{ props, account, reason string }{
		{`{"action":"loudnessTarget","value":"loud"}`, `{"normalizeLoudness":false}`, "normalization"},
		{`{"action":"progressCursor","value":true}`, `{"preferences":{"appearance":{"theme":"vinyl"}}}`, "plain"},
		{`{"action":"waveStyle","value":"filled"}`, `{"preferences":{"appearance":{"theme":"prism"},"playback":{"progressShape":"bars"}}}`, "wave"},
	} {
		action := askAppCard(t, tc.props)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				t.Errorf("unapproved %s for %s", r.Method, tc.props)
			}
			io.WriteString(w, tc.account)
		}))
		c := newClient(&Session{Server: server.URL, Token: "token"})
		c.userID = "listener"
		message, err := c.applyAskApp(t.Context(), action)
		server.Close()
		if err == nil || !strings.Contains(err.Error(), tc.reason) || message != "" {
			t.Errorf("%s: %q, %v", tc.props, message, err)
		}
	}
}

func TestAskAppNavigationAndUntrustedChoices(t *testing.T) {
	for _, tc := range []struct{ props, path string }{
		{`{"action":"library","tab":"albums"}`, "/library?tab=albums"},
		{`{"action":"encore","year":2026}`, "/encore?year=2026"},
		{`{"action":"open","page":"adminSettings"}`, "/admin/settings"},
		{`{"action":"security"}`, "/profile"},
	} {
		a := askAppCard(t, tc.props)
		if a.kind != "browser" || a.target != tc.path || !strings.Contains(a.label, "browser") {
			t.Errorf("unexpected link for %s: %+v", tc.props, a)
		}
	}
	_, actions := renderAskCards(t, `{"blocks":[
		{"type":"AppAction","props":{"action":"open","page":"//example.invalid"}},
		{"type":"AppAction","props":{"action":"library","tab":"albums&url=bad"}},
		{"type":"AppAction","props":{"action":"encore","year":1970}},
		{"type":"AppAction","props":{"action":"source","tab":"playlists"}},
		{"type":"AppAction","props":{"action":"role","value":"admin"}},
		{"type":"AppAction","props":{"action":"showMetadata","value":"false"}},
		{"type":"AppAction","props":{"action":"normalizeLoudness","value":{}}},
		{"type":"AppAction","props":{"action":"loudnessTarget","value":0}}
	]}`, nil)
	if len(actions) != 0 {
		t.Errorf("unsafe proposals: %+v", actions)
	}
}

func TestAskAppRejectsModifiedProposals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unsafe preference reached server: %s %s", r.Method, r.URL)
	}))
	defer server.Close()
	c := newClient(&Session{Server: server.URL, Token: "token"})
	c.userID = "listener"
	action := askAppCard(t, `{"action":"language","value":"fr"}`)
	action.command = "role"
	if _, err := c.applyAskApp(t.Context(), action); err == nil {
		t.Error("accepted a non-preference account field")
	}
	action.command = "language"
	c.userID = "../users"
	if _, err := c.applyAskApp(t.Context(), action); err == nil {
		t.Error("accepted an invalid account ID")
	}
}

func TestAskAppSignOutTargetsOnlyTheConfirmedSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	action := askAppCard(t, `{"action":"signOut"}`)
	m := &playerModel{ask: askChat{open: true, mode: askCompose}}
	if m.activateAsk(&action) != nil || m.ask.mode != askConfirm {
		t.Fatal("sign-out bypassed confirmation")
	}
	if m.askChoice("n") != nil || m.ask.mode != askCompose {
		t.Fatal("declining sign-out did not return to chat")
	}
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != http.MethodDelete || r.URL.Path != "/api/sessions/current" || r.Header.Get("Authorization") != "Bearer player" {
			t.Errorf("unexpected sign-out: %s %s", r.Method, r.URL)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	m.client = newClient(&Session{Server: server.URL, Token: "player"})
	m.client.userID, m.ctx = "listener", t.Context()
	if err := saveSession(&Session{Server: server.URL, Token: "other"}); err != nil {
		t.Fatal(err)
	}
	m.activateAsk(&action)
	cmd := m.askChoice("y")
	if cmd == nil {
		t.Fatal("confirmation did not initiate sign-out")
	}
	cmd()
	if !called {
		t.Fatal("player session was not revoked")
	}
	if saved, err := loadSession(); err != nil || saved.Token != "other" {
		t.Fatalf("unrelated login was not retained: %v", err)
	}
}
