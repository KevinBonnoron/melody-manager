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
		{`{"enabled":false}`, "", false},
	} {
		saved := askSettingsRequest(t, handler, admin, tc.body, http.StatusOK)
		loaded := askSettingsRequest(t, handler, admin, "", http.StatusOK)
		var written, settings map[string]any
		if json.Unmarshal([]byte(saved), &written) != nil || json.Unmarshal([]byte(loaded), &settings) != nil || !reflect.DeepEqual(written, settings) || len(settings) != 3 || settings["baseUrl"] != tc.base || settings["hasKey"] != tc.hasKey {
			t.Fatalf("unexpected settings responses: %s / %s", saved, loaded)
		}
		got := askMelodyRequest(t, handler, listener, "", http.StatusOK)
		if strings.Contains(got, "private-key") || strings.Contains(got, "baseUrl") || strings.Contains(got, "hasKey") || strings.Contains(got, `"model"`) {
			t.Fatal("private settings exposed")
		}
	}
	askMelodyRequest(t, handler, listener, `{"prompt":"play"}`, http.StatusServiceUnavailable)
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
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
			t.Error("expected a single test prompt")
			return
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

func TestAskMelodyRequiresCurrentConsentAndBoundedPrompts(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("an invalid request reached the provider")
	}))
	defer provider.Close()
	handler, token := askMelodyHandler(t, provider.URL+"/v1", "melody", "")
	admin := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	askMelodyRequest(t, handler, token, `{"prompt":"test"}`, http.StatusConflict)
	for _, change := range []string{
		`{"enabled":true,"baseUrl":"` + provider.URL + `/v1","model":"other"}`,
		`{"enabled":true,"baseUrl":"` + provider.URL + `/v2","model":"other"}`,
	} {
		previous := askRevision(t, handler, token)
		askSettingsRequest(t, handler, admin, change, http.StatusOK)
		askMelodyRequest(t, handler, token, `{"revision":"`+previous+`","prompt":"test"}`, http.StatusConflict)
	}
	prefix := `{"revision":"` + askRevision(t, handler, token) + `","prompt":`
	for _, value := range []string{`""`, `"  "`, `"` + strings.Repeat("é", 1001) + `"`, `{"role":"system"}`, `"ok"}{`, `"ok","previousAnswer":{"blocks":[]}`, `"ok","searches":[]`, `"ok","libraryAccess":"always"`} {
		askMelodyRequest(t, handler, token, prefix+value+`}`, http.StatusBadRequest)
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
			Format   struct {
				Type   string
				Schema struct {
					Schema struct{ Required []string } `json:"schema"`
				} `json:"json_schema"`
			} `json:"response_format"`
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(data), "private-key") || json.Unmarshal(data, &req) != nil || req.Model != "melody" || req.Format.Type != "json_schema" || !reflect.DeepEqual(req.Format.Schema.Schema.Required, []string{"blocks"}) || len(req.Messages) < 2 || req.Messages[0].Role != "system" || req.Messages[0].Content == "" {
			t.Error("invalid provider request")
			return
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
		return fmt.Sprintf(`{"revision":%q,"prompt":%q,"context":%q}`, revision, "  "+prompt+"  ", context)
	}
	for _, prompt := range prompts {
		got := askMelodyRequest(t, handler, token, body(prompt), http.StatusOK)
		var result askmelody.Response
		if strings.Contains(got, "private-key") || strings.Contains(got, `"requestLibraryAccess"`) || json.Unmarshal([]byte(got), &result) != nil || result.Context == "" || len(result.Blocks) != 1 || result.Blocks[0].Props["text"] != "Here is an idea." {
			t.Fatalf("unexpected reply: %s", got)
		}
		context = result.Context
	}
	askMelodyRequest(t, handler, admin, body("other listener"), http.StatusGone)
	askSettingsRequest(t, handler, admin, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":"other"}`, provider.URL), http.StatusOK)
	revision = askRevision(t, handler, token)
	askMelodyRequest(t, handler, token, body("different model"), http.StatusGone)
}

func TestAskMelodySearchPermissionAndLimits(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []askMelodyMessage }
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.Messages) != 2 {
			t.Error("invalid chat request")
			return
		}
		content := request.Messages[1].Content
		reply := `{"searchLibrary":{"genre":"jazz"}}`
		switch content {
		case "bad":
			reply = `{"searchLibrary":{"offset":-1}}`
		case "permission":
			reply = `{"requestLibraryAccess":true}`
		case "playlist":
			reply = `{"blocks":[{"type":"Playlist","props":{"title":"Jazz"}}]}`
		case "jazz", "loop":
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
			if turn.Question == "jazz" {
				reply = `{"blocks":[{"type":"Text","props":{"text":"Try Blue."}}]}`
			}
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
	}))
	defer provider.Close()
	app, handler := usersTestHandler(t)
	for _, query := range []string{
		`CREATE TABLE tracks(id,title,artists,album,genres,duration,created,metadata,availability)`,
		`CREATE TABLE albums(id,name,artists,year)`, `CREATE TABLE artists(id,name)`, `CREATE TABLE genres(id,name)`,
		`INSERT INTO genres VALUES('g','Jazz')`,
		`INSERT INTO tracks VALUES('private-id','Blue','[]','','["g"]',120,'','{}','local')`,
	} {
		if _, err := app.DB().NewQuery(query).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	token := sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	askSettingsRequest(t, handler, token, fmt.Sprintf(`{"enabled":true,"baseUrl":%q,"model":"melody"}`, provider.URL), http.StatusOK)
	revision := askRevision(t, handler, token)
	ask := func(prompt, access, context string, status int) string {
		body := fmt.Sprintf(`{"revision":%q,"prompt":%q,"context":%q,"libraryAccess":%q}`, revision, prompt, context, access)
		return askMelodyRequest(t, handler, token, body, status)
	}
	for _, access := range []string{"", "off", "ask"} {
		ask("jazz", access, "", http.StatusBadGateway)
	}
	for _, access := range []string{"off", "allow"} {
		ask("permission", access, "", http.StatusBadGateway)
	}
	for _, prompt := range []string{"permission", "playlist"} {
		if got := ask(prompt, "ask", "", http.StatusOK); strings.TrimSpace(got) != `{"requestLibraryAccess":true}` {
			t.Fatalf("unexpected access request: %s", got)
		}
	}
	got := ask("jazz", "allow", "", http.StatusOK)
	var result askmelody.Response
	want := []askmelody.Lookup{{Search: map[string]any{"genre": "jazz"}, Total: 1}}
	if json.Unmarshal([]byte(got), &result) != nil || !reflect.DeepEqual(result.Activity, want) || len(result.Blocks) != 1 || result.Blocks[0].Props["text"] != "Try Blue." || strings.Contains(got, `"tracks"`) {
		t.Fatalf("unexpected result: %s", got)
	}
	ask("jazz", "off", result.Context, http.StatusGone)
	ask("bad", "allow", "", http.StatusBadGateway)
	ask("loop", "allow", "", http.StatusBadGateway)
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
		got := askMelodyRequest(t, handler, token, fmt.Sprintf(`{"revision":%q,"prompt":%q,"context":%q}`, revision, prompt, result.Context), http.StatusOK)
		if json.Unmarshal([]byte(got), &result) != nil || len(result.Blocks) == 0 || result.Blocks[len(result.Blocks)-1].Props["summary"] == nil {
			t.Fatalf("missing summary: %s", got)
		}
	}
	if len(result.Blocks) != 2 || result.Blocks[0].Type != "Text" || result.Blocks[1].Props["focus"] != "genres" {
		t.Fatalf("unexpected follow-up: %+v", result.Blocks)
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
	body := `{"revision":"` + askRevision(t, handler, token) + `","prompt":"My top tracks?"}`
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
		`{"blocks":[]}`,
		`{"blocks":[{"type":"Script","props":{"text":"x"}}]}`,
		`{"blocks":[{"type":"Tracks","props":{}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"  "}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"Jazz","origin":"https://example.org"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"artist":"Jazz"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","kind":"video"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","kind":"album","source":"soundcloud"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"library"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"local"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":"unknown"}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz","source":null}}]}`,
		`{"blocks":[{"type":"ExternalSearch","props":{"query":"jazz"}},{"type":"ExternalSearch","props":{"query":"rock"}}]}`,
		`{"blocks":[{"type":"Artists","props":{"names":["1","2","3","4","5","6","7"]}}]}`,
		`{"blocks":[{"type":"Albums","props":{"names":["a"],"url":"https://example.org"}}]}`,
		`{"blocks":[{"type":"Stats","props":{"focus":"users"}}]}`,
		`{"blocks":[{"type":"Theme","props":{"mode":"bright"}}]}`,
		`{"blocks":[{"type":"Theme","props":{"theme":"vinyl","language":"en"}}]}`,
		`{"blocks":[{"type":"Theme","props":{"accent":null}}]}`,
		`{"blocks":[{"type":"Playlist","props":{"title":"Hi","limit":101}}]}`,
		`{"blocks":[{"type":"Playlist","props":{"title":"Hi","liked":null}}]}`,
	} {
		body := fmt.Sprintf(`{"revision":%q,"prompt":%q}`, revision, prompt)
		got := askMelodyRequest(t, handler, token, body, http.StatusBadGateway)
		if strings.Contains(got, "private diagnostic") || strings.Contains(got, provider.URL) {
			t.Fatalf("provider details exposed: %s", got)
		}
	}
}
