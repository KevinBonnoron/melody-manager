package routes

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/askmelody"
)

type askMelodyMessage struct {
	Role    string
	Content string
}

func askMelodyHandler(t *testing.T, base, model, key string) (http.Handler, string) {
	t.Helper()
	_, handler := usersTestHandler(t)
	if base != "" {
		admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
		askSettingsRequest(t, handler, admin, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":%q,"apiKey":%q}`, base, model, key), http.StatusOK)
	}
	return handler, sessionLogin(t, handler, "test2@example.com", "1234567890", "Firefox/1.0")
}

func askMelodyRequest(t *testing.T, handler http.Handler, token, body string, status int) string {
	t.Helper()
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	return askRequest(t, handler, token, method, "/api/ask-melody", body, status)
}

func askSettingsRequest(t *testing.T, handler http.Handler, token, body string, status int) string {
	t.Helper()
	method := http.MethodPut
	if body == "" {
		method = http.MethodGet
	}
	return askRequest(t, handler, token, method, "/api/ask-melody/settings", body, status)
}

func askRequest(t *testing.T, handler http.Handler, token, method, path, body string, status int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s: expected %d, got %d: %s", method, status, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestAskMelodyNeedsAuthenticationAndConfiguration(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("an unconfigured provider received a request")
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, "", "", "")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	for _, body := range []string{"", `{"enabled":false}`} {
		askSettingsRequest(t, handler, "", body, http.StatusUnauthorized)
		askSettingsRequest(t, handler, token, body, http.StatusForbidden)
	}
	for _, base := range []string{"", "file:///tmp", "https://user:password@example.org/v1", "https://example.org/v1?secret=yes"} {
		askSettingsRequest(t, handler, admin, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":"melody"}`, base), http.StatusBadRequest)
	}
	askSettingsRequest(t, handler, admin, `{"enabled":true,"baseUrl":"`+provider.URL+`","model":" "}`, http.StatusBadRequest)
	askMelodyRequest(t, handler, "", "", http.StatusUnauthorized)
	askMelodyRequest(t, handler, "", `{}`, http.StatusUnauthorized)
	got := askMelodyRequest(t, handler, token, "", http.StatusOK)
	var status map[string]any
	if json.Unmarshal([]byte(got), &status) != nil || !reflect.DeepEqual(status, map[string]any{"configured": false, "revision": ""}) {
		t.Fatalf("unexpected disabled status: %s", got)
	}
	askMelodyRequest(t, handler, token, `{"prompt":"test"}`, http.StatusServiceUnavailable)
}

func TestAskMelodyAdminSettingsApplyImmediatelyAndScopeKeysToEndpoint(t *testing.T) {
	handler, listener := askMelodyHandler(t, "", "", "")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	for _, tc := range []struct {
		body   string
		base   string
		hasKey bool
	}{
		{`{"enabled":true,"baseUrl":"http://localhost:11434/v1/","model":"a","apiKey":"private-key"}`, "http://localhost:11434/v1", true},
		{`{"enabled":true,"baseUrl":"http://localhost:11434/v1","model":"b"}`, "http://localhost:11434/v1", true},
		{`{"enabled":true,"baseUrl":"http://localhost:11434/other","model":"b"}`, "http://localhost:11434/other", false},
		{`{"enabled":true,"baseUrl":"https://example.org/v1","model":"b","apiKey":"private-key"}`, "https://example.org/v1", true},
		{`{"enabled":true,"baseUrl":"https://example.org/v1","model":"b","apiKey":""}`, "https://example.org/v1", false},
		{`{"enabled":false}`, "https://example.org/v1", false},
	} {
		saved := askSettingsRequest(t, handler, admin, tc.body, http.StatusOK)
		loaded := askSettingsRequest(t, handler, admin, "", http.StatusOK)
		var written, settings map[string]any
		if json.Unmarshal([]byte(saved), &written) != nil || json.Unmarshal([]byte(loaded), &settings) != nil || !reflect.DeepEqual(written, settings) || settings["baseUrl"] != tc.base || settings["hasKey"] != tc.hasKey || strings.Contains(saved, "private-key") {
			t.Fatalf("unexpected settings responses: %s / %s", saved, loaded)
		}
		got := askMelodyRequest(t, handler, listener, "", http.StatusOK)
		if strings.Contains(got, "private-key") || strings.Contains(got, "baseUrl") || strings.Contains(got, "hasKey") || strings.Contains(got, `"model"`) {
			t.Fatal("private settings exposed")
		}
	}
	askMelodyRequest(t, handler, listener, `{"prompt":"play"}`, http.StatusServiceUnavailable)
}

func TestAskMelodyPauseResumeAndDelete(t *testing.T) {
	const path = "/api/ask-melody/settings"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer saved-key" {
			t.Error("resuming lost the stored credential")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"blocks\":[{\"type\":\"Text\",\"props\":{\"text\":\"Jazz\"}}]}"}}]}`)
	}))
	defer provider.Close()
	handler, listener := askMelodyHandler(t, provider.URL, "active", "saved-key")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	askRequest(t, handler, "", http.MethodDelete, path, "", http.StatusUnauthorized)
	askRequest(t, handler, listener, http.MethodDelete, path, "", http.StatusForbidden)
	before := askRevision(t, handler, listener)
	assertPaused := func(response string) {
		t.Helper()
		var settings map[string]any
		if json.Unmarshal([]byte(response), &settings) != nil || !reflect.DeepEqual(settings, map[string]any{"enabled": false, "baseUrl": provider.URL, "model": "active", "hasKey": true}) {
			t.Fatalf("unexpected paused settings: %s", response)
		}
	}
	assertPaused(askSettingsRequest(t, handler, admin, `{"enabled":false}`, http.StatusOK))
	if !strings.Contains(askMelodyRequest(t, handler, listener, "", http.StatusOK), `"configured":false`) {
		t.Fatal("paused service advertised to listeners")
	}
	old := fmt.Sprintf(`{"client":"web","revision":%q,"prompt":"Suggest a genre"}`, before)
	askMelodyRequest(t, handler, listener, old, http.StatusServiceUnavailable)
	askSettingsRequest(t, handler, admin, `{"enabled":false,"baseUrl":"file:///invalid","model":"other"}`, http.StatusBadRequest)
	assertPaused(askSettingsRequest(t, handler, admin, "", http.StatusOK))
	askSettingsRequest(t, handler, admin, `{"enabled":true}`, http.StatusOK)
	askMelodyRequest(t, handler, listener, old, http.StatusConflict)
	askMelodyRequest(t, handler, listener, fmt.Sprintf(`{"client":"web","revision":%q,"prompt":"Suggest a genre"}`, askRevision(t, handler, listener)), http.StatusOK)
	askRequest(t, handler, admin, http.MethodDelete, path, "", http.StatusNoContent)
	askSettingsRequest(t, handler, admin, `{"enabled":true}`, http.StatusBadRequest)
	askMelodyRequest(t, handler, listener, old, http.StatusServiceUnavailable)
	var settings map[string]any
	got := askSettingsRequest(t, handler, admin, "", http.StatusOK)
	if json.Unmarshal([]byte(got), &settings) != nil || !reflect.DeepEqual(settings, map[string]any{"baseUrl": "", "model": "", "enabled": false, "hasKey": false}) {
		t.Fatalf("deletion left settings behind: %s", got)
	}
}

func askRevision(t *testing.T, handler http.Handler, token string) string {
	t.Helper()
	got := askMelodyRequest(t, handler, token, "", http.StatusOK)
	var status struct {
		Revision string `json:"revision"`
	}
	if json.Unmarshal([]byte(got), &status) != nil || status.Revision == "" {
		t.Fatalf("missing revision: %s", got)
	}
	return status.Revision
}

func TestAskMelodyListsModelsWithoutSavingOrForwardingKeys(t *testing.T) {
	const path = "/api/ask-melody/settings/models"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("model discovery must use GET")
		}
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("Authorization") != "Bearer saved-key" {
				t.Error("missing stored credential")
			}
			io.WriteString(w, `{"data":[{"id":"z","owned_by":"private"},{"id":"a"},{"id":"z"},{"id":""}]}`)
		case "/other/models":
			if r.Header.Get("Authorization") != "" {
				t.Error("stored key leaked to a different endpoint")
			}
			io.WriteString(w, `{"data":[]}`)
		default:
			http.Error(w, "private diagnostic", http.StatusNotFound)
		}
	}))
	defer provider.Close()
	handler, listener := askMelodyHandler(t, provider.URL+"/v1", "active", "saved-key")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	draft := `{"enabled":true,"baseUrl":"` + provider.URL + `/v1"}`
	askRequest(t, handler, "", http.MethodPost, path, draft, http.StatusUnauthorized)
	askRequest(t, handler, listener, http.MethodPost, path, draft, http.StatusForbidden)
	askRequest(t, handler, admin, http.MethodPost, "/api/ask-melody/settings/test", draft, http.StatusBadRequest)
	for _, tc := range []struct {
		base string
		want []string
	}{
		{"/v1", []string{"a", "z"}},
		{"/other", []string{}},
	} {
		got := askRequest(t, handler, admin, http.MethodPost, path, strings.Replace(draft, "/v1", tc.base, 1), http.StatusOK)
		var result struct {
			Models []string `json:"models"`
		}
		if json.Unmarshal([]byte(got), &result) != nil || !reflect.DeepEqual(result.Models, tc.want) || strings.Contains(got, "private") {
			t.Fatalf("unexpected model list: %s", got)
		}
	}
	got := askRequest(t, handler, admin, http.MethodPost, path, strings.Replace(draft, "/v1", "/missing", 1), http.StatusBadGateway)
	if strings.Contains(got, "private diagnostic") {
		t.Fatal("returned provider diagnostics")
	}
}

func TestAskMelodyTestsDraftWithoutChangingSettings(t *testing.T) {
	const path = "/api/ask-melody/settings/test"
	type attempt struct{ path, model, key string }
	var attempts []attempt
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model    string             `json:"model"`
			Messages []askMelodyMessage `json:"messages"`
			Format   json.RawMessage    `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
			t.Error("expected a single test prompt")
			return
		}
		if strings.Contains(string(request.Format), "searchLibrary") || strings.Contains(request.Messages[0].Content, "searchLibrary") {
			t.Error("configuration test offered a library search")
		}
		attempts = append(attempts, attempt{r.URL.Path, request.Model, r.Header.Get("Authorization")})
		if request.Model == "bad" {
			io.WriteString(w, `{"choices":[{"message":{"content":"private diagnostic"}}]}`)
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, `{"blocks":[{"type":"Text","props":{"text":"OK"}}]}`)
	}))
	defer provider.Close()
	handler, listener := askMelodyHandler(t, provider.URL+"/v1", "active", "saved-key")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	revision := askRevision(t, handler, listener)
	draft := `{"enabled":true,"baseUrl":"` + provider.URL + `/v1/","model":"new"}`
	askRequest(t, handler, "", http.MethodPost, path, draft, http.StatusUnauthorized)
	askRequest(t, handler, listener, http.MethodPost, path, draft, http.StatusForbidden)
	askRequest(t, handler, admin, http.MethodPost, path, `{"enabled":false}`, http.StatusBadRequest)
	askRequest(t, handler, admin, http.MethodPost, path, `{"enabled":true,"baseUrl":"file:///tmp","model":"new"}`, http.StatusBadRequest)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{draft, http.StatusOK},
		{strings.Replace(draft, "/v1/", "/other", 1), http.StatusOK},
		{strings.TrimSuffix(draft, "}") + `,"apiKey":""}`, http.StatusOK},
		{strings.TrimSuffix(draft, "}") + `,"apiKey":"new-key"}`, http.StatusOK},
		{strings.Replace(draft, `"new"`, `"bad"`, 1), http.StatusBadGateway},
	} {
		got := askRequest(t, handler, admin, http.MethodPost, path, tc.body, tc.status)
		if strings.Contains(got, "private diagnostic") || strings.Contains(got, "-key") {
			t.Fatalf("private test response: %s", got)
		}
	}
	provider.Close()
	want := []attempt{
		{"/v1/chat/completions", "new", "Bearer saved-key"},
		{"/other/chat/completions", "new", ""},
		{"/v1/chat/completions", "new", ""},
		{"/v1/chat/completions", "new", "Bearer new-key"},
		{"/v1/chat/completions", "bad", "Bearer saved-key"},
	}
	if !reflect.DeepEqual(attempts, want) {
		t.Fatalf("unexpected model requests: %v", attempts)
	}
	if askRevision(t, handler, listener) != revision {
		t.Fatal("testing invalidated listener consent")
	}
	var settings map[string]any
	got := askSettingsRequest(t, handler, admin, "", http.StatusOK)
	if json.Unmarshal([]byte(got), &settings) != nil || settings["model"] != "active" || settings["hasKey"] != true {
		t.Fatalf("draft replaced saved settings: %s", got)
	}
}

func TestAskMelodyInvalidatesLegacyConsentOnce(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("legacy consent reached the provider")
	}))
	defer provider.Close()
	app, handler := usersTestHandler(t)
	token := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	for _, old := range []string{"old-revision", ""} {
		_, param, err := loadAskMelodyConfig(app)
		if err != nil {
			t.Fatal(err)
		}
		param.Value = []byte(fmt.Sprintf(`{"revision":%q,"baseUrl":%q,"model":"melody"}`, old, provider.URL))
		if err := app.Save(param); err != nil {
			t.Fatal(err)
		}
		if old == "" {
			old = param.Updated.String()
		}
		current := askRevision(t, handler, token)
		if current == old {
			t.Fatal("previous consent was reused after the disclosure changed")
		}
		askMelodyRequest(t, handler, token, fmt.Sprintf(`{"client":"web","revision":%q,"prompt":"test"}`, old), http.StatusConflict)
		askSettingsRequest(t, handler, token, `{"enabled":true}`, http.StatusOK)
		if askRevision(t, handler, token) != current {
			t.Fatal("saving unchanged settings invalidated the new consent")
		}
	}
}

func TestAskMelodyRequiresCurrentConsentAndBoundedPrompts(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("an invalid request reached the provider")
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL+"/v1", "melody", "")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	askMelodyRequest(t, handler, token, `{"client":"web","prompt":"test"}`, http.StatusConflict)
	for _, change := range []string{
		`{"enabled":true,"baseUrl":"` + provider.URL + `/v1","model":"other"}`,
		`{"enabled":true,"baseUrl":"` + provider.URL + `/v2","model":"other"}`,
	} {
		previous := askRevision(t, handler, token)
		askSettingsRequest(t, handler, admin, change, http.StatusOK)
		askMelodyRequest(t, handler, token, `{"client":"web","revision":"`+previous+`","prompt":"test"}`, http.StatusConflict)
	}
	revision := askRevision(t, handler, token)
	askMelodyRequest(t, handler, token, `{"revision":"`+revision+`","prompt":"ok"}`, http.StatusBadRequest)
	for _, client := range []string{`"desktop"`, `""`, `null`, `false`} {
		askMelodyRequest(t, handler, token, `{"revision":"`+revision+`","prompt":"ok","client":`+client+`}`, http.StatusBadRequest)
	}
	prefix := `{"client":"web","revision":"` + revision + `","prompt":`
	for _, value := range []string{`""`, `"  "`, `"` + strings.Repeat("é", 1001) + `"`, `{"role":"system"}`, `"ok"}{`, `"ok","previousAnswer":{"blocks":[]}`, `"ok","searches":[]`} {
		askMelodyRequest(t, handler, token, prefix+value+`}`, http.StatusBadRequest)
	}
	for _, access := range []string{`"off"`, `"ask"`, `"allow"`, `""`, `null`} {
		askMelodyRequest(t, handler, token, prefix+`"ok","libraryAccess":`+access+`}`, http.StatusBadRequest)
	}
	askMelodyRequest(t, handler, token, prefix+`"test"}`+strings.Repeat(" ", 256<<10), http.StatusBadRequest)
	askMelodyRequest(t, handler, token, prefix+`"test","context":"forged"}`, http.StatusGone)
}

func TestAskMelodyConversationScopeAndHistory(t *testing.T) {
	const answer = `{"blocks":[{"type":"Text","props":{"text":"Here is an idea."}}]}`
	prompts := []string{"Some jazz", "Slower", "More", "Acoustic", "Live", strings.Repeat("é", 1000)}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/private/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer private-key" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("wrong provider endpoint, credentials or content type")
		}
		var req struct {
			Model    string
			Messages []askMelodyMessage
			Tools    []struct {
				Type     string
				Function struct {
					Name       string
					Parameters struct{ Properties map[string]any }
				}
			}
			Format struct {
				Type   string
				Schema struct {
					Schema struct{ Required []string } `json:"schema"`
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(data), "private-key") || strings.Contains(string(data), "requestLibraryAccess") ||
			json.Unmarshal(data, &req) != nil || req.Model != "melody" || req.Format.Type != "json_schema" ||
			len(req.Messages) < 2 || req.Messages[0].Role != "system" || !strings.Contains(req.Messages[0].Content, "searchLibrary") {
			t.Error("invalid provider request")
			return
		}
		if !slices.Equal(req.Format.Schema.Schema.Required, []string{"blocks"}) || len(req.Tools) != 1 || req.Tools[0].Type != "function" ||
			req.Tools[0].Function.Name != "searchLibrary" || req.Tools[0].Function.Parameters.Properties["artist"] == nil {
			t.Error("expected native library search and a structured final answer")
		}
		last := req.Messages[len(req.Messages)-1].Content
		i := slices.Index(prompts, last)
		if i < 0 {
			t.Errorf("unexpected prompt: %q", last)
			return
		}
		want := []askMelodyMessage{}
		for _, previous := range prompts[max(0, i-4):i] {
			want = append(want, askMelodyMessage{"user", previous})
		}
		if i > 0 {
			want = append(want, askMelodyMessage{"assistant", answer})
		}
		want = append(want, askMelodyMessage{"user", last})
		if !reflect.DeepEqual(req.Messages[1:], want) {
			t.Errorf("unexpected history for turn %d: %+v", i, req.Messages[1:])
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}],"metadata":"private-key"}`, answer)
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL+"/private/v1/", "melody", "private-key")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	revision := askRevision(t, handler, token)
	var status map[string]any
	got := askMelodyRequest(t, handler, token, "", http.StatusOK)
	if json.Unmarshal([]byte(got), &status) != nil || !reflect.DeepEqual(status, map[string]any{"configured": true, "revision": revision}) {
		t.Fatalf("unexpected public settings: %s", got)
	}
	var context string
	body := func(prompt string) string {
		return fmt.Sprintf(`{"client":"web","revision":%q,"prompt":%q,"context":%q}`, revision, "  "+prompt+"  ", context)
	}
	for _, prompt := range prompts {
		got := askMelodyRequest(t, handler, token, body(prompt), http.StatusOK)
		var result askmelody.Response
		if strings.Contains(got, "private-key") || strings.Contains(got, `"requestLibraryAccess"`) || strings.Contains(got, `"activity"`) ||
			json.Unmarshal([]byte(got), &result) != nil || result.Context == "" || len(result.Blocks) != 1 || result.Blocks[0].Props["text"] != "Here is an idea." {
			t.Fatalf("unexpected reply: %s", got)
		}
		context = result.Context
	}
	askMelodyRequest(t, handler, admin, body("other listener"), http.StatusGone)
	askSettingsRequest(t, handler, admin, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":"other"}`, provider.URL), http.StatusOK)
	revision = askRevision(t, handler, token)
	askMelodyRequest(t, handler, token, body("different model"), http.StatusGone)
}

func TestAskMelodyOnDemandLibrarySearches(t *testing.T) {
	const answer = `{"blocks":[{"type":"Text","props":{"text":"Try Blue."}}]}`
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []askMelodyMessage
			Format   json.RawMessage `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) < 2 {
			t.Error("invalid chat request")
			return
		}
		content := request.Messages[len(request.Messages)-1].Content
		reply := `{"searchLibrary":{"genre":"jazz"}}`
		count := 0
		switch content {
		case "playlist":
			reply = `{"blocks":[{"type":"Playlist","props":{"title":"Jazz"}}]}`
		case "jazz", "loop":
		case "more":
			want := []askMelodyMessage{{"user", "jazz"}, {"assistant", answer}, {"user", "more"}}
			if !reflect.DeepEqual(request.Messages[1:], want) {
				t.Errorf("unexpected follow-up history: %+v", request.Messages[1:])
			}
		default:
			var turn struct {
				Question string
				Searches []struct {
					Total  int
					Tracks []map[string]any
				}
			}
			if json.Unmarshal([]byte(content), &turn) != nil || len(turn.Searches) < 1 || len(turn.Searches) > 4 || turn.Searches[0].Total != 1 || !reflect.DeepEqual(turn.Searches[0].Tracks, []map[string]any{{"title": "Blue", "genres": "Jazz"}}) {
				t.Errorf("unexpected catalog data: %s", content)
				return
			}
			count = len(turn.Searches)
			if turn.Question == "jazz" && count == 4 || turn.Question == "more" {
				reply = answer
			} else {
				reply = fmt.Sprintf(`{"searchLibrary":{"offset":%d}}`, count)
			}
		}
		if count == 0 && strings.Contains(request.Messages[0].Content, "Blue") {
			t.Error("shared a track before a search")
		}
		for _, contract := range []string{request.Messages[0].Content, string(request.Format)} {
			if strings.Contains(contract, "searchLibrary") != (count < 4) {
				t.Errorf("unexpected library search availability after %d lookups", count)
			}
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
	}))
	defer provider.Close()
	app, handler := usersTestHandler(t)
	for _, query := range []string{
		`CREATE TABLE tracks(id,title,artists,album,genres,duration,created,metadata,availability)`,
		`CREATE TABLE albums(id,name,artists,year)`, `CREATE TABLE artists(id,name)`, `CREATE TABLE genres(id,name)`,
		`CREATE TABLE track_ratings(user,track,value)`,
		`INSERT INTO genres VALUES('g','Jazz')`,
		`INSERT INTO tracks VALUES('private-id','Blue','[]','','["g"]',120,'','{}','local')`,
	} {
		if _, err := app.DB().NewQuery(query).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	token := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	askSettingsRequest(t, handler, token, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":"melody","nativeTools":false}`, provider.URL), http.StatusOK)
	revision := askRevision(t, handler, token)
	ask := func(prompt, context string, status int) string {
		t.Helper()
		body := fmt.Sprintf(`{"client":"cli","revision":%q,"prompt":%q,"context":%q}`, revision, prompt, context)
		return askMelodyRequest(t, handler, token, body, status)
	}
	got := ask("playlist", "", http.StatusOK)
	if !strings.Contains(got, `"trackIds":["private-id"]`) || strings.Contains(got, `"activity"`) {
		t.Fatalf("expected a local playlist without a search: %s", got)
	}
	want := []askmelody.Lookup{
		{Search: map[string]any{"genre": "jazz"}, Total: 1},
		{Search: map[string]any{"offset": 1.0}, Total: 1},
		{Search: map[string]any{"offset": 2.0}, Total: 1},
		{Search: map[string]any{"offset": 3.0}, Total: 1},
	}
	var context string
	for _, prompt := range []string{"jazz", "more"} {
		got := ask(prompt, context, http.StatusOK)
		var result askmelody.Response
		if json.Unmarshal([]byte(got), &result) != nil || result.Context == "" || !reflect.DeepEqual(result.Activity, want) ||
			len(result.Blocks) != 1 || result.Blocks[0].Props["text"] != "Try Blue." || strings.Contains(got, `"tracks"`) {
			t.Fatalf("unexpected result: %s", got)
		}
		context = result.Context
		want = want[:1]
	}
	ask("loop", "", http.StatusBadGateway)
}

func TestAskMelodyRankingFollowups(t *testing.T) {
	const overview = `{"blocks":[{"type":"Stats","props":{"focus":"overview"}}]}`
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []askMelodyMessage
			Format   json.RawMessage `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || !strings.Contains(string(request.Format), `"Stats"`) {
			t.Error("no ranking support")
			return
		}
		reply := overview
		if len(request.Messages) != 2 {
			if len(request.Messages) != 4 || request.Messages[2] != (askMelodyMessage{"assistant", overview}) || request.Messages[3].Content != "By genre?" {
				t.Errorf("private summary in follow-up: %v", request.Messages)
				return
			}
			reply = `{"blocks":[{"type":"Stats","props":{"focus":"genres"}},{"type":"Text","props":{"text":"Here are your genres."}}]}`
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL, "melody", "")
	revision := askRevision(t, handler, token)
	var result askmelody.Response
	for _, prompt := range []string{"My stats", "By genre?"} {
		got := askMelodyRequest(t, handler, token, fmt.Sprintf(`{"client":"web","revision":%q,"prompt":%q,"context":%q}`, revision, prompt, result.Context), http.StatusOK)
		if json.Unmarshal([]byte(got), &result) != nil || len(result.Blocks) == 0 || result.Blocks[len(result.Blocks)-1].Props["summary"] == nil {
			t.Fatalf("missing summary: %s", got)
		}
	}
	if len(result.Blocks) != 2 || result.Blocks[0].Type != "Text" || result.Blocks[1].Props["focus"] != "genres" {
		t.Fatalf("unexpected follow-up: %+v", result.Blocks)
	}
}

func TestAskMelodyAlbumClarificationDropsUnrelatedTheme(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []askMelodyMessage }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) < 2 {
			t.Error("missing conversation")
			return
		}
		var answer string
		switch req.Messages[len(req.Messages)-1].Content {
		case "Play World Tour":
			answer = `{"blocks":[{"type":"Text","props":{"text":"The album or a song?"}}]}`
		case "The album in my library":
			if len(req.Messages) != 4 || req.Messages[1].Content != "Play World Tour" {
				t.Error("the clarification lost the title")
			}
			answer = `{"blocks":[{"type":"Theme","props":{}},{"type":"Albums","props":{"query":"World Tour"}},{"type":"Text","props":{"text":"Here are the matches."}}]}`
		case "Change the theme":
			previous := req.Messages[len(req.Messages)-2].Content
			if strings.Contains(previous, `"Theme"`) || strings.Contains(previous, "local-id") {
				t.Error("the rejected control or resolved album leaked into the next turn")
			}
			answer = `{"blocks":[{"type":"Theme","props":{"show":"choices"}}]}`
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, answer)
	}))
	defer provider.Close()
	app, handler := usersTestHandler(t)
	for _, query := range []string{
		`CREATE TABLE albums(id,name,artists,year)`,
		`CREATE TABLE tracks(album)`,
		`INSERT INTO albums VALUES('local-id','World Tour Deluxe','[]',2024)`,
		`INSERT INTO tracks VALUES('local-id')`,
	} {
		if _, err := app.DB().NewQuery(query).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	token := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	askSettingsRequest(t, handler, token, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":"melody"}`, provider.URL), http.StatusOK)
	revision := askRevision(t, handler, token)
	var continuation string
	for _, tc := range []struct{ prompt, kinds string }{
		{"Play World Tour", "Text"},
		{"The album in my library", "Text,Albums"},
		{"Change the theme", "Theme"},
	} {
		body := fmt.Sprintf(`{"revision":%q,"client":"cli","prompt":%q,"context":%q}`, revision, tc.prompt, continuation)
		got := askMelodyRequest(t, handler, token, body, http.StatusOK)
		var result askmelody.Response
		if err := json.Unmarshal([]byte(got), &result); err != nil {
			t.Fatal(err)
		}
		var kinds []string
		for _, b := range result.Blocks {
			kinds = append(kinds, b.Type)
		}
		if strings.Join(kinds, ",") != tc.kinds {
			t.Fatalf("%q returned %v", tc.prompt, kinds)
		}
		if tc.kinds == "Text,Albums" && !strings.Contains(got, `"id":"local-id"`) {
			t.Fatal("the album match was lost with the unrelated theme")
		}
		continuation = result.Context
	}
}

func TestAskMelodyResolvesEachRequestedExternalSearch(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const answer = `{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"youtube"}},{"type":"ExternalSearch","props":{"query":"rock"}}]}`
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, answer)
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL, "melody", "")
	body := fmt.Sprintf(`{"client":"web","revision":%q,"prompt":"Find jazz on YouTube and rock on all my sources"}`, askRevision(t, handler, token))
	got := askMelodyRequest(t, handler, token, body, http.StatusOK)
	var result askmelody.Response
	if json.Unmarshal([]byte(got), &result) != nil || len(result.Blocks) != 2 ||
		result.Blocks[0].Props["error"] != "unavailable" || !reflect.DeepEqual(result.Blocks[1].Props["results"], []any{}) {
		t.Fatalf("each search needs its own outcome: %s", got)
	}
}

func TestAskMelodyPlayerProposals(t *testing.T) {
	cases := map[string]struct {
		client string
		props  string
	}{
		"Like the current track":    {"cli", `{"action":"like"}`},
		"Like the highlighted song": {"cli", `{"action":"likeSelection"}`},
		"Clear the queue":           {"cli", `{"action":"clearQueue"}`},
		"Turn the sound down to 0":  {"web", `{"action":"volume","value":0}`},
		"Set volume to 100%":        {"web", `{"action":"volume","value":100}`},
		"Jump to 24 hours":          {"web", `{"action":"seekTo","value":86400}`},
		"Back to the beginning":     {"cli", `{"action":"seekTo","value":0}`},
		"Skip back five seconds":    {"web", `{"action":"seekBackward"}`},
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []askMelodyMessage
			Format   json.RawMessage `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) != 2 {
			t.Error("unexpected player context")
			return
		}
		tc, ok := cases[request.Messages[1].Content]
		if !ok {
			t.Error("unexpected player prompt")
			return
		}
		for _, contract := range []string{request.Messages[0].Content, string(request.Format)} {
			if !strings.Contains(contract, `"Player"`) || !strings.Contains(contract, `"like"`) ||
				strings.Contains(contract, "likeSelection") != (tc.client == "cli") ||
				!strings.Contains(contract, "seekTo") || strings.Contains(contract, "audioFormat") != (tc.client != "cli") {
				t.Errorf("wrong player controls for client %q", tc.client)
			}
		}
		content := `{"blocks":[{"type":"Player","props":` + tc.props + `}]}`
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, content)
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL, "melody", "")
	revision := askRevision(t, handler, token)
	for prompt, tc := range cases {
		body := fmt.Sprintf(`{"client":%q,"revision":%q,"prompt":%q}`, tc.client, revision, prompt)
		got := askMelodyRequest(t, handler, token, body, http.StatusOK)
		var result askmelody.Response
		var props map[string]any
		if json.Unmarshal([]byte(tc.props), &props) != nil || json.Unmarshal([]byte(got), &result) != nil ||
			len(result.Activity) != 0 || result.Context == "" ||
			!reflect.DeepEqual(result.Blocks, []askmelody.Block{{Type: "Player", Props: props}}) {
			t.Fatalf("unexpected proposal for %q: %s", prompt, got)
		}
	}
}

func TestAskMelodyRejectsInvalidPlayerProposalsInJSONMode(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []askMelodyMessage
			Format   struct{ Type string } `json:"response_format"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) != 2 {
			t.Error("invalid chat request")
			return
		}
		if request.Format.Type == "json_schema" {
			http.Error(w, "unsupported response_format", http.StatusBadRequest)
			return
		}
		content := `{"type":"Player","props":` + request.Messages[1].Content + `}`
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, content)
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL, "melody", "")
	revision := askRevision(t, handler, token)
	for _, tc := range []struct{ client, props string }{
		{"web", `{}`},
		{"web", `{"action":"delete"}`},
		{"web", `{"action":"quit"}`},
		{"web", `{"action":"like","trackId":"private"}`},
		{"web", `{"action":"pause","value":0}`},
		{"web", `{"action":"volume"}`},
		{"web", `{"action":"volume","value":101}`},
		{"web", `{"action":"volume","value":"42"}`},
		{"web", `{"action":"volume","value":42,"device":"other"}`},
		{"web", `{"action":"seekTo","value":-1}`},
		{"web", `{"action":"seekTo","value":86401}`},
		{"web", `{"action":"seekTo","value":0.5}`},
		{"web", `{"action":"seekTo","value":null}`},
		{"cli", `{"action":"clearQueue","user":"other"}`},
		{"cli", `{"action":"volume","value":50}`},
		{"cli", `{"action":"seekTo","value":-1}`},
		{"cli", `{"action":"search","query":"jazz"}`},
	} {
		body := fmt.Sprintf(`{"revision":%q,"prompt":%q,"client":%q}`, revision, tc.props, tc.client)
		askMelodyRequest(t, handler, token, body, http.StatusBadGateway)
	}
}

func TestAskMelodyJSONModeProvider(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Format struct {
				Type string `json:"type"`
			} `json:"response_format"`
			Messages []askMelodyMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) != 2 {
			t.Error("invalid chat request")
			return
		}
		if request.Format.Type == "json_schema" {
			http.Error(w, "unsupported response_format: json_schema", http.StatusBadRequest)
			return
		}
		if request.Format.Type != "json_object" || request.Messages[1].Content != "My top tracks?" {
			t.Error("wrong JSON mode or prompt")
		}
		content := "```json\n" + `{"type":"Stats","props":{"focus":"tracks"}}` + "\n```"
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, content)
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL, "melody", "")
	body := `{"client":"web","revision":"` + askRevision(t, handler, token) + `","prompt":"My top tracks?"}`
	got := askMelodyRequest(t, handler, token, body, http.StatusOK)
	var result askmelody.Response
	if json.Unmarshal([]byte(got), &result) != nil || len(result.Blocks) != 1 || result.Blocks[0].Type != "Stats" || result.Blocks[0].Props["focus"] != "tracks" {
		t.Fatalf("unexpected normalized response: %s", got)
	}
}

func TestAskMelodyRejectsProviderErrorsAndMalformedAnswers(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("caller authorization forwarded to a keyless provider")
		}
		if r.URL.Path == "/elsewhere" {
			t.Error("provider redirect followed")
			return
		}
		var request struct{ Messages []askMelodyMessage }
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) != 2 {
			t.Error("unexpected provider request")
			return
		}
		prompt := request.Messages[1].Content
		switch prompt {
		case "disconnect":
			panic(http.ErrAbortHandler)
		case "redirect":
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		case "error":
			http.Error(w, "private diagnostic", http.StatusUnauthorized)
		case "invalid":
			io.WriteString(w, "private diagnostic")
		case "empty":
			io.WriteString(w, `{"choices":[]}`)
		case "truncated":
			io.WriteString(w, `{"choices":[{"finish_reason":"length","message":{"content":"{\"blocks\":[{\"type\":\"Text\",\"props\":{\"text\":\"ok\"}}]}"}}]}`)
		case "oversized":
			io.WriteString(w, `{"choices":[{"message":{"content":"{\"blocks\":[{\"type\":\"Text\",\"props\":{\"text\":\"ok\"}}]}"}}]}`+strings.Repeat(" ", 128<<10))
		default:
			fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, prompt)
		}
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL+"/v1", "melody", "")
	revision := askRevision(t, handler, token)
	for _, prompt := range []string{
		"disconnect", "redirect", "error", "invalid", "empty", "truncated", "oversized", "not JSON",
		"```json\n" + `{"type":"Script","props":{"text":"x"}}` + "\n```",
		`{"requestLibraryAccess":true}`,
		`{"requestLibraryAccess":false,"blocks":[{"type":"Text","props":{"text":"Hi"}}]}`,
		`{"searchLibrary":{"offset":-1}}`,
		`{"searchLibrary":{"liked":true}}`,
		`{"searchLibrary":{},"blocks":[{"type":"Text","props":{"text":"Hi"}}]}`,
		`{"blocks":[]}`,
		`{"blocks":[{"type":"Script","props":{"text":"x"}}]}`,
		`{"blocks":[{"type":"Tracks","props":{}}]}`,
		`{"blocks":[{"type":"Tracks","props":{"album":"Test","order":"popular","limit":0}}]}`,
		`{"blocks":[{"type":"Tracks","props":{"title":"not a playlist"}}]}`,
		`{"blocks":[{"type":"Tracks","props":{"order":"popular","user":"someone else"}}]}`,
		`{"searchLibrary":{"order":"popular"}}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"  "}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"Jazz","origin":"https://example.org"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"artist":"Jazz"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","kind":"video"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","kind":"album","source":"soundcloud"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"library"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"local"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"unknown"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":null}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz"}},{"type":"ExternalSearch","props":{"query":"jazz"}}]}`,
		`{"blocks":[{"type":"Artists","props":{"names":["1","2","3","4","5","6","7"]}}]}`,
		`{"blocks":[{"type":"Albums","props":{"names":["a"],"url":"https://example.org"}}]}`,
		`{"blocks":[{"type":"Stats","props":{"focus":"users"}}]}`,
		`{"blocks":[{"type":"Theme","props":{"mode":"bright"}}]}`,
		`{"blocks":[{"type":"Theme","props":{"theme":"vinyl","language":"en"}}]}`,
		`{"blocks":[{"type":"Theme","props":{"accent":null}}]}`,
		`{"blocks":[{"type":"Playlist","props":{"title":"Hi","limit":101}}]}`,
		`{"blocks":[{"type":"Playlist","props":{"title":"Hi","liked":null}}]}`,
	} {
		body := fmt.Sprintf(`{"client":"web","revision":%q,"prompt":%q}`, revision, prompt)
		got := askMelodyRequest(t, handler, token, body, http.StatusBadGateway)
		if strings.Contains(got, "private diagnostic") || strings.Contains(got, provider.URL) {
			t.Fatalf("provider details exposed: %s", got)
		}
	}
}
