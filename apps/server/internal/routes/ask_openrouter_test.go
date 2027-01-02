package routes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type openRouterTransport struct {
	t         *testing.T
	exchanges int
}

const testVerifier = "abcdefghijklmnopqrstuvwxy0123456789-ABCDEFG"

func (tr *openRouterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := http.StatusOK, `{"key":"server-only-key"}`
	switch req.URL.String() {
	case "https://openrouter.ai/api/v1/auth/keys":
		tr.exchanges++
		var payload map[string]string
		if req.Method != http.MethodPost || req.Header.Get("Authorization") != "" || json.NewDecoder(req.Body).Decode(&payload) != nil || len(payload) != 3 || payload["code_verifier"] != testVerifier || payload["code_challenge_method"] != "S256" {
			tr.t.Error("unexpected OpenRouter exchange")
		}
		switch payload["code"] {
		case "denied":
			status, body = http.StatusForbidden, `{"error":"private diagnostic"}`
		case "empty":
			body = `{"key":" "}`
		case "approved":
		default:
			tr.t.Error("unexpected authorization code")
		}
	case "https://openrouter.ai/api/v1/chat/completions":
		var payload struct{ Model string }
		if req.Header.Get("Authorization") != "Bearer server-only-key" || json.NewDecoder(req.Body).Decode(&payload) != nil || payload.Model != "openrouter/auto" {
			tr.t.Error("listener did not use the authorized account and automatic model")
		}
		body = `{"choices":[{"message":{"content":"{\"blocks\":[{\"type\":\"Text\",\"props\":{\"text\":\"Jazz\"}}]}"}}]}`
	default:
		tr.t.Fatalf("unexpected provider URL: %s", req.URL)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestAskMelodyOpenRouterAuthorization(t *testing.T) {
	handler, listener := askMelodyHandler(t, "https://example.test/v1", "previous", "old-key")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	transport := &openRouterTransport{t: t}
	original := http.DefaultTransport
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = original }()

	type settings struct {
		BaseURL, Model string
		HasKey         bool
	}
	read := func(body string) settings {
		t.Helper()
		var value settings
		if err := json.Unmarshal([]byte(body), &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := read(askSettingsRequest(t, handler, admin, "", http.StatusOK))
	revision := askRevision(t, handler, listener)
	connect := func(user, code, verifier, rev string, status int) string {
		t.Helper()
		body := fmt.Sprintf(`{"code":%q,"codeVerifier":%q,"revision":%q}`, code, verifier, rev)
		got := askRequest(t, handler, user, http.MethodPost, "/api/ask-melody/settings/openrouter", body, status)
		if strings.Contains(got, "server-only-key") || strings.Contains(got, "private diagnostic") || strings.Contains(got, testVerifier) {
			t.Fatal("private exchange details in response")
		}
		return got
	}
	connect("", "approved", testVerifier, revision, http.StatusUnauthorized)
	connect(listener, "approved", testVerifier, revision, http.StatusForbidden)
	connect(admin, "approved", "short", revision, http.StatusBadRequest)
	connect(admin, "approved", testVerifier, "stale", http.StatusConflict)
	askSettingsRequest(t, handler, admin, `{"enabled":true,"baseUrl":"https://example.test/v1","model":"previous","apiKey":"rotated-key"}`, http.StatusOK)
	connect(admin, "approved", testVerifier, revision, http.StatusConflict)
	revision = askRevision(t, handler, listener)
	askSettingsRequest(t, handler, admin, `{"enabled":true,"baseUrl":"https://example.test/v1","model":"previous"}`, http.StatusOK)
	if transport.exchanges != 0 {
		t.Fatal("exchanged a code without valid settings and admin authorization")
	}
	for _, code := range []string{"denied", "empty"} {
		connect(admin, code, testVerifier, revision, http.StatusBadGateway)
		if read(askSettingsRequest(t, handler, admin, "", http.StatusOK)) != before || askRevision(t, handler, listener) != revision {
			t.Fatal("failed authorization replaced a working connection")
		}
	}
	saved := read(connect(admin, "approved", testVerifier, revision, http.StatusOK))
	if saved != read(askSettingsRequest(t, handler, admin, "", http.StatusOK)) || saved != (settings{"https://openrouter.ai/api/v1", "openrouter/auto", true}) {
		t.Fatalf("unexpected active provider: %+v", saved)
	}
	next := askRevision(t, handler, listener)
	if next == revision {
		t.Fatal("changing providers reused the previous consent")
	}
	askMelodyRequest(t, handler, listener, fmt.Sprintf(`{"client":"web","revision":%q,"prompt":"Suggest a genre"}`, revision), http.StatusConflict)
	answer := askMelodyRequest(t, handler, listener, fmt.Sprintf(`{"client":"web","revision":%q,"prompt":"Suggest a genre"}`, next), http.StatusOK)
	if !strings.Contains(answer, "Jazz") || strings.Contains(answer, "server-only-key") {
		t.Fatal("expected the answer without the OpenRouter key")
	}
}
