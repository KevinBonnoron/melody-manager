package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAskTurnAndFollowUp(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/api/ask-melody" || r.Header.Get("Authorization") != "Bearer private-token" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"configured":true,"revision":"v1"}`)
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected a JSON POST, got %s %s", r.Method, r.Header.Get("Content-Type"))
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		want := map[string]string{"client": "cli", "revision": "v1", "prompt": "private prompt"}
		if body["prompt"] == "follow up" {
			want["context"] = "opaque-context"
			want["prompt"] = "follow up"
		}
		if !reflect.DeepEqual(body, want) {
			t.Errorf("request = %v, want %v", body, want)
		}
		io.WriteString(w, `{"context":"opaque-context","blocks":[{"type":"Text","props":{"text":"private reply"}}]}`)
	}))
	defer server.Close()
	c := newClient(&Session{Server: server.URL, Token: "private-token"})
	c.userID = "listener"
	status, err := c.askStatus(t.Context())
	if err != nil || !status.Configured || status.Revision != "v1" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if err := c.saveAskConsent(status.Revision, true); err != nil {
		t.Fatal(err)
	}
	c.http.Timeout = time.Nanosecond
	req := askRequest{Revision: status.Revision, Prompt: "private prompt"}
	reply, err := c.ask(t.Context(), req)
	if err != nil || reply.Context != "opaque-context" || len(reply.Blocks) != 1 {
		t.Fatalf("answer = %+v, %v", reply, err)
	}
	req.Prompt, req.Context = "follow up", reply.Context
	if _, err := c.ask(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if c.http.Timeout != time.Nanosecond {
		t.Fatal("Ask Melody changed the shared client timeout")
	}
	dir, err := configPath("")
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		content := string(data)
		for _, private := range []string{c.token, "private prompt", "private reply", reply.Context, req.Prompt} {
			if strings.Contains(content, private) {
				t.Errorf("%s contains private conversation or session data", file.Name())
			}
		}
	}
}

func TestAskProviderChangedAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"message":"Provider changed."}`)
	}))
	defer server.Close()
	c := newClient(&Session{Server: server.URL})
	req := askRequest{Revision: "old", Prompt: "question"}
	_, err := c.ask(t.Context(), req)
	var failure *apiError
	if !errors.As(err, &failure) || failure.Status != http.StatusConflict || err.Error() != "Provider changed." {
		t.Fatalf("provider change error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.ask(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled turn = %v", err)
	}
}

func TestAskActionRequests(t *testing.T) {
	const origin = "https://source.invalid/item?x=1&y=2"
	importBody := map[string]any{"url": origin}
	for _, tc := range []struct {
		action askAction
		path   string
		body   map[string]any
	}{
		{askAction{kind: "save", title: "My list", tracks: []string{"b", "a"}}, "/api/playlists", map[string]any{"name": "My list", "trackIds": []any{"b", "a"}}},
		{askAction{kind: "track", origin: origin}, "/api/tracks/add", importBody},
		{askAction{kind: "album", origin: origin}, "/api/albums/add", importBody},
		{askAction{kind: "artist", origin: origin}, "/api/artists/add", importBody},
		{askAction{kind: "playlist", origin: origin}, "/api/playlists/add", importBody},
	} {
		t.Run(tc.action.kind, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method != http.MethodPost || r.URL.RequestURI() != tc.path || r.Header.Get("Authorization") != "Bearer secret" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !reflect.DeepEqual(body, tc.body) {
					t.Errorf("body = %v, %v, want %v", body, err, tc.body)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			c := newClient(&Session{Server: server.URL, Token: "secret"})
			err := c.applyAskAction(t.Context(), tc.action)
			server.Close()
			if err != nil || requests != 1 {
				t.Fatalf("action made %d requests, error = %v", requests, err)
			}
		})
	}
}

func TestAskRejectsInvalidActionsLocally(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid action reached %s", r.URL)
	}))
	defer server.Close()
	c := newClient(&Session{Server: server.URL})
	for _, action := range []askAction{
		{kind: "save", title: "Empty"}, {kind: "save", tracks: []string{"a"}},
		{kind: "track"}, {kind: "unknown", origin: "https://source.invalid"},
	} {
		if err := c.applyAskAction(t.Context(), action); err == nil {
			t.Errorf("accepted invalid action %+v", action)
		}
	}
}

func TestAskMalformedConsentRequiresNewAcceptance(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c := &client{server: "https://one.invalid", userID: "listener"}
	if err := c.saveAskConsent("v1", true); err != nil {
		t.Fatal(err)
	}
	name, err := c.askConsentFile()
	if err != nil {
		t.Fatal(err)
	}
	path, err := configPath(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"revision":"v1",`), 0600); err != nil {
		t.Fatal(err)
	}
	if accepted, err := c.askConsent("v1"); accepted || err != nil {
		t.Fatalf("malformed consent should prompt again: accepted=%v, err=%v", accepted, err)
	}
	if err := c.saveAskConsent("v1", true); err != nil {
		t.Fatal(err)
	}
	if accepted, err := c.askConsent("v1"); !accepted || err != nil {
		t.Fatalf("fresh consent was not saved: accepted=%v, err=%v", accepted, err)
	}
}

func TestAskConsentScopedToAccountServerAndProvider(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := saveConfig(preferencesFile, preferences{Theme: "prism"}); err != nil {
		t.Fatal(err)
	}
	first := &client{server: "https://one.invalid", userID: "listener"}
	otherUser := &client{server: first.server, userID: "other"}
	otherServer := &client{server: "https://two.invalid", userID: first.userID}
	check := func(c *client, revision string, accepted bool) {
		t.Helper()
		got, err := c.askConsent(revision)
		if err != nil || got != accepted {
			t.Fatalf("consent for %s on %s at %s = %v, %v; want %v", c.userID, c.server, revision, got, err, accepted)
		}
	}
	check(first, "v1", false)
	if err := first.saveAskConsent("v1", true); err != nil {
		t.Fatal(err)
	}
	check(otherUser, "v1", false)
	check(otherServer, "v1", false)
	check(first, "v2", false)
	if err := otherUser.saveAskConsent("v1", true); err != nil {
		t.Fatal(err)
	}
	check(first, "v1", true)
	if err := first.saveAskConsent("v2", true); err != nil {
		t.Fatal(err)
	}
	check(first, "v1", false)
	check(first, "v2", true)
	if err := first.saveAskConsent("v2", false); err != nil {
		t.Fatal(err)
	}
	check(first, "v2", false)
	check(otherUser, "v1", true)
	if prefs, err := loadPreferences(); err != nil || prefs.Theme != "prism" {
		t.Fatalf("theme was not preserved: %+v, %v", prefs, err)
	}
}
