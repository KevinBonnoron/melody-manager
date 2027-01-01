package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUnauthenticatedCommandsNeverPromptOrStartPlayer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{nil, {"ask"}, {"ask", "Suggest an album"}, {"auth", "status"}} {
		var out bytes.Buffer
		in := strings.NewReader("unread")
		err := run(t.Context(), args, in, &out)
		if !errors.Is(err, errNotLoggedIn) || !strings.Contains(err.Error(), "melody auth login") || out.Len() != 0 || in.Len() != 6 {
			t.Fatalf("%v: got %v, output %q, remaining input %d", args, err, out.String(), in.Len())
		}
	}
}

func TestAuthLoginThenStatus(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	token := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"id":"listener"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/collections/users/auth-with-password":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["identity"] != "user@example.org" || body["password"] != "pass" {
				t.Error("wrong credentials submitted")
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
		case "GET /api/collections/users/records/listener":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Error("status did not use the saved session")
			}
			_, _ = w.Write([]byte(`{"id":"listener","email":"user@example.org"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	for _, args := range [][]string{{"auth", "login"}, {"auth", "login", server.URL}, {"auth", "login", "--method", "password", server.URL}, {"auth", "login", server.URL, "--method=password"}} {
		input := "user@example.org\npass\n"
		if len(args) == 2 {
			input = server.URL + "\n" + input
		}
		var out bytes.Buffer
		if err := run(t.Context(), args, strings.NewReader(input), &out); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := run(t.Context(), []string{"auth", "status"}, nil, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), server.URL) || !strings.Contains(out.String(), "user@example.org") || strings.Contains(out.String(), token) {
			t.Fatalf("unexpected account status: %q", out.String())
		}
	}
}

func TestPairingWaitsAfterRateLimitedPoll(t *testing.T) {
	var limited time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/cli/start":
			_, _ = io.WriteString(w, `{"deviceCode":"private","userCode":"ABCD-2345","interval":1,"expiresIn":10}`)
		case "/api/auth/cli/poll":
			if limited.IsZero() {
				limited = time.Now()
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if time.Since(limited) < time.Second {
				t.Error("retried before the advertised interval")
			}
			_, _ = io.WriteString(w, `{"status":"approved","token":"approved-session"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	token, err := newClient(&Session{Server: server.URL}).pair(t.Context(), io.Discard, false)
	if err != nil || token != "approved-session" {
		t.Fatalf("pairing did not recover from rate limiting: %v", err)
	}
}

func TestPairingExpiryKeepsPreviousSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := saveSession(&Session{Server: "https://previous.example", Token: "saved"}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/cli/start":
			_, _ = w.Write([]byte(`{"deviceCode":"private","userCode":"ABCD-2345","interval":1,"expiresIn":300}`))
		case "/api/auth/cli/poll":
			w.WriteHeader(http.StatusGone)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	var out bytes.Buffer
	err := run(t.Context(), []string{"auth", "login", "--method", "code", server.URL}, nil, &out)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expected expiry error, got %v", err)
	}
	if strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "ABCD-2345") || !strings.Contains(out.String(), server.URL+"/login?cli=1") {
		t.Fatal("terminal must display the approval URL and human code only")
	}
	if session, err := loadSession(); err != nil || session.Token != "saved" {
		t.Fatal("an expired pairing must not replace the previous session")
	}
}

func TestRejectedSessionAndUnavailableServer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, code := range []int{401, 403, 404, 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		token := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"id":"listener"}`)) + ".signature"
		if err := saveSession(&Session{Server: server.URL, Token: token}); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{nil, {"auth", "status"}} {
			var out bytes.Buffer
			err := run(t.Context(), args, nil, &out)
			if err == nil || errors.Is(err, errNotLoggedIn) != (code != 503) || out.Len() != 0 {
				t.Fatalf("%v with HTTP %d: error %v, output %q", args, code, err, out.String())
			}
		}
		server.Close()
	}
}

func TestHelpFlagAndRemovedCommands(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{{"--help"}, {"auth", "--help"}} {
		var out bytes.Buffer
		if err := run(t.Context(), args, nil, &out); err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"login", "logout", "status"} {
			if !strings.Contains(out.String(), "melody auth "+action) {
				t.Fatalf("missing %s in %q", action, out.String())
			}
		}
	}
	for _, args := range [][]string{{"help"}, {"login"}, {"logout"}, {"auth", "help"}, {"auth", "logout", "extra"}, {"auth", "status", "extra"}, {"auth", "login", "a", "b"}} {
		var out bytes.Buffer
		if err := run(t.Context(), args, nil, &out); err == nil || out.Len() != 0 {
			t.Fatalf("unexpected command accepted: %v", args)
		}
	}
}
