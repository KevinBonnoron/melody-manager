package askmelody

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type completionRequest struct {
	MaxTokens int       `json:"max_tokens"`
	Messages  []message `json:"messages"`
	Tools     []struct {
		Function function `json:"function"`
	} `json:"tools"`
	Format json.RawMessage `json:"response_format"`
}

func testProvider(t *testing.T, run func(http.ResponseWriter, completionRequest)) Config {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req completionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.MaxTokens <= 0 || req.MaxTokens > 2048 {
			t.Errorf("unbounded completion: max_tokens = %d", req.MaxTokens)
		}
		run(w, req)
	}))
	t.Cleanup(server.Close)
	return Config{BaseURL: server.URL, Model: "model", Revision: "v1"}
}

func functionCall(id, name, args string) toolCall {
	call := toolCall{ID: id, Type: "function"}
	call.Function.Name, call.Function.Arguments = name, args
	return call
}

func finish(w http.ResponseWriter, content string, calls ...toolCall) {
	json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message{Role: "assistant", Content: content, ToolCalls: calls}}}})
}

const finalReply = `{"blocks":[{"type":"Text","props":{"text":"Here you go."}}]}`

func TestNativeSearchCallsAndPrivateContinuation(t *testing.T) {
	f := newCatalogFixture(t)
	id := f.track(t, "First", nil)
	cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
		messages := req.Messages
		switch messages[len(messages)-1].Content {
		case "Find music":
			if len(req.Tools) != 1 || req.Tools[0].Function.Name != "searchLibrary" || strings.Contains(string(req.Format), "searchLibrary") {
				t.Error("native lookup was not separate from the final schema")
			}
			finish(w, "", functionCall("x", "searchLibrary", `{"album":"Homogenic"}`), functionCall("y", "searchLibrary", `{"query":"missing"}`))
		case "Continue":
			if len(messages) != 4 || messages[2].Role != "assistant" || messages[2].Content != finalReply || len(messages[2].ToolCalls) != 0 {
				t.Error("continuation contains tool data")
			}
			finish(w, finalReply)
		default:
			if len(messages) != 5 || messages[1].Content != "Find music" || messages[2].Role != "assistant" || len(messages[2].ToolCalls) != 2 || messages[3].Role != "tool" || messages[3].ToolCallID != "x" || messages[4].Role != "tool" || messages[4].ToolCallID != "y" {
				t.Error("tool calls and replies did not match")
				return
			}
			if !strings.Contains(messages[3].Content, `"title":"First"`) || strings.Contains(messages[3].Content, id) || !strings.Contains(messages[4].Content, `"total":0`) {
				t.Error("wrong or private catalog result")
			}
			finish(w, finalReply)
		}
	})
	for _, kind := range []string{"web", "cli"} {
		resp, err := cfg.Ask(t.Context(), f.app, nil, "listener", false, Request{Client: kind, Prompt: "Find music"})
		if err != nil || len(resp.Activity) != 2 || resp.Activity[0].Total != 1 || resp.Activity[1].Total != 0 || len(resp.Blocks) != 1 {
			t.Fatalf("%s: %v, %v", kind, resp, err)
		}
		if _, err := cfg.Ask(t.Context(), f.app, nil, "listener", false, Request{Client: kind, Prompt: "Continue", Context: resp.Context}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectInvalidNativeToolCalls(t *testing.T) {
	call := functionCall("id", "searchLibrary", `{}`)
	for i, calls := range [][]toolCall{
		{functionCall("id", "delete", `{}`)}, {functionCall("", "searchLibrary", `{}`)}, {functionCall("id", "searchLibrary", `{"liked":true}`)}, {functionCall("id", "searchLibrary", `null`)}, {functionCall("id", "searchLibrary", `{} {}`)}, {call, call},
		{call, functionCall("2", "searchLibrary", `{}`), functionCall("3", "searchLibrary", `{}`), functionCall("4", "searchLibrary", `{}`), functionCall("5", "searchLibrary", `{}`)},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			cfg := testProvider(t, func(w http.ResponseWriter, _ completionRequest) { finish(w, "", calls...) })
			_, err := cfg.respond(t.Context(), webControls, nil, []message{{Role: "system"}, {Role: "user", Content: "Find music"}})
			if err == nil {
				t.Fatal("malformed or unexpected tools were accepted")
			}
		})
	}
}

func TestNativeToolFallbackReusesResults(t *testing.T) {
	f := newCatalogFixture(t)
	f.track(t, "First", nil)
	cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
		if len(req.Tools) != 0 {
			if len(req.Messages) == 2 {
				finish(w, "", functionCall("id", "searchLibrary", `{"query":"First"}`))
				return
			}
			http.Error(w, "tool message unsupported", 400)
			return
		}
		var turn struct {
			Question string
			Searches []LibraryResult
		}
		if len(req.Messages) != 2 || json.Unmarshal([]byte(req.Messages[1].Content), &turn) != nil || turn.Question != "Find music" || len(turn.Searches) != 1 || turn.Searches[0].Total != 1 || !strings.Contains(string(req.Format), "searchLibrary") {
			t.Error("lost results when switching protocols")
		}
		finish(w, finalReply)
	})
	resp, err := cfg.Ask(t.Context(), f.app, nil, "listener", false, Request{Client: "web", Prompt: "Find music"})
	if err != nil || len(resp.Activity) != 1 {
		t.Fatalf("repeated a lookup: %+v, %v", resp, err)
	}
}

func TestConnectionChecksNativeRoundTripAndCompatibility(t *testing.T) {
	for _, mode := range []string{"native", "rejected", "ignored"} {
		t.Run(mode, func(t *testing.T) {
			cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
				if strings.Contains(string(req.Format), "searchLibrary") {
					t.Error("probe offered live library search")
				}
				if len(req.Tools) > 0 {
					if req.Tools[0].Function.Name != "checkConnection" {
						t.Error("unexpected probe tool")
					}
					switch mode {
					case "rejected":
						http.Error(w, "This model does not support tools", 422)
						return
					case "native":
						finish(w, "", functionCall("probe", "checkConnection", `{}`))
						return
					}
				}
				if mode == "native" && (len(req.Messages) != 4 || req.Messages[3].Role != "tool" || req.Messages[3].ToolCallID != "probe") {
					t.Error("did not verify native tool result")
				}
				finish(w, finalReply)
			})
			native, err := cfg.Test(t.Context())
			if err != nil || native != (mode == "native") {
				t.Fatalf("native=%v, err=%v", native, err)
			}
		})
	}
}

func TestNativeSearchBudgetIncludesParallelLookups(t *testing.T) {
	f := newCatalogFixture(t)
	cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
		if len(req.Messages) == 2 {
			finish(w, "", functionCall("1", "searchLibrary", `{"query":"a"}`), functionCall("2", "searchLibrary", `{"query":"b"}`), functionCall("3", "searchLibrary", `{"query":"c"}`), functionCall("4", "searchLibrary", `{"query":"d"}`))
			return
		}
		if len(req.Messages) != 7 || len(req.Tools) != 0 || strings.Contains(string(req.Format)+req.Messages[0].Content, "searchLibrary") {
			t.Error("allowed another lookup after four results")
		}
		finish(w, finalReply)
	})
	resp, err := cfg.Ask(t.Context(), f.app, nil, "listener", false, Request{Client: "web", Prompt: "Find music"})
	if err != nil || len(resp.Activity) != 4 {
		t.Fatalf("expected four lookups, got %+v: %v", resp, err)
	}
}

func TestAskProposalsRespectRoleOnBothClients(t *testing.T) {
	f := newCatalogFixture(t)
	cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
		finish(w, `{"blocks":[{"type":"AppAction","props":{"action":"adminUsers"}}]}`)
	})
	for _, test := range []struct {
		client         string
		admin, allowed bool
	}{{"cli", true, true}, {"cli", false, false}, {"web", false, false}, {"web", true, true}} {
		resp, err := cfg.Ask(t.Context(), f.app, nil, "listener", test.admin, Request{Client: test.client, Prompt: "Manage users"})
		if (err == nil) != test.allowed || test.allowed && resp.Blocks[0].Type != "AppAction" {
			t.Errorf("unexpected proposal for %+v: %+v, %v", test, resp, err)
		}
	}
}
