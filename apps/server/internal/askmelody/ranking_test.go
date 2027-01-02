package askmelody

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAskLibraryScopeRequiresRanking(t *testing.T) {
	for _, order := range []string{"", "shuffle", "recent", "forgotten", "popular", "leastPlayed"} {
		props := `"scope":"library"`
		if order != "" {
			props += `,"order":"` + order + `"`
		}
		_, err := decodeReply(`{"blocks":[{"type":"Tracks","props":{`+props+`}}]}`, webControls, false)
		if (err == nil) != (order == "popular" || order == "leastPlayed") {
			t.Errorf("unexpected library scope validation for %q: %v", order, err)
		}
	}
}

func TestAskReverseRankingRetainsAlbumAndRepairsEachTurn(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t, "listener")
	album := f.create(t, "albums", map[string]any{"name": "Over 7 Hours of Mario Kart World Music (No SFX)", "artists": []string{f.artist}})
	add := func(title string, count int) string {
		id := f.track(t, title, map[string]any{"album": album})
		for range count {
			f.create(t, "track_plays", map[string]any{"track": id, "user": user})
		}
		return id
	}
	add("Unplayed", 0)
	top := add("The Mario Drawing Song", 19)
	a, b := add("Staff Roll", 2), add("Rainbow Road", 2)
	outside := f.track(t, "Another album", nil)
	f.create(t, "track_plays", map[string]any{"track": outside, "user": user})
	for _, client := range []string{"cli", "web"} {
		var calls atomic.Int32
		cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
			n := calls.Add(1)
			prev := req.Messages[len(req.Messages)-2]
			if prev.Role == "assistant" && (strings.Contains(prev.Content, `"plays"`) || strings.Contains(prev.Content, `"tied"`) || strings.Contains(prev.Content, "Drawing Song") || strings.Contains(prev.Content, top)) {
				t.Error("private ranking returned to model")
			}
			switch n {
			case 1:
				finish(w, `{"type":"Tracks","props":{"album":"Mario Kart World","order":"mostPlayed"}}`)
			case 2:
				finish(w, `{"type":"Tracks","props":{"album":"Mario Kart World","order":"popular","limit":1}}`)
			case 3:
				finish(w, `{"type":"Theme","props":{}}`)
			case 4:
				if prev.Role != "assistant" || !strings.Contains(prev.Content, `"Mario Kart World"`) || len(req.Tools) != 0 {
					t.Error("repair lost the conversation or reopened tools")
				}
				finish(w, `{"type":"Tracks","props":{"order":"leastPlayed"}}`)
			case 5:
				finish(w, `{"type":"Tracks","props":{"order":"leastPlayed","scope":"library"}}`)
			case 6:
				finish(w, `{"blocks":[{"type":"Tracks","props":{"order":"leastPlayed"}},{"type":"Tracks","props":{"album":"Mario Kart World"}},{"type":"Tracks","props":{"order":"leastPlayed"}}]}`)
			default:
				t.Error("unexpected provider request")
			}
		})
		ask := func(prompt, context string) *Response {
			resp, err := cfg.Ask(t.Context(), f.app, nil, user, false, Request{Client: client, Context: context, Prompt: prompt})
			if err != nil || len(resp.Blocks) != 1 || resp.Blocks[0].Type != "Tracks" {
				t.Fatalf("%s: %q: %+v, %v", client, prompt, resp, err)
			}
			return resp
		}
		first := ask("Which Mario Kart World track have I played most?", "")
		if rows := first.Blocks[0].Props["results"].([]musicResult); len(rows) != 1 || rows[0].ID != top || rows[0].Plays != 19 {
			t.Fatal(rows)
		}
		next := ask("And the least?", first.Context)
		p := next.Blocks[0].Props
		rows := p["results"].([]musicResult)
		if p["album"] != "Mario Kart World" || p["tied"] != 2 || len(rows) != 1 || rows[0].Plays != 2 || rows[0].ID != min(a, b) {
			t.Fatalf("incorrect album ranking: %+v", p)
		}
		global := ask("And the least across my entire library?", first.Context)
		if rows := global.Blocks[0].Props["results"].([]musicResult); len(rows) != 1 || rows[0].ID != outside {
			t.Fatal(rows)
		}
		repeated := ask("And the least?", first.Context)
		if rows := repeated.Blocks[0].Props["results"].([]musicResult); len(rows) != 1 || rows[0].ID != min(a, b) {
			t.Fatalf("repeated ranking lost the previous album: %+v", rows)
		}
	}
}

func TestAskAlbumRankingPreservesDistinctSelections(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t, "listener")
	id := f.track(t, "First", nil)
	f.create(t, "track_plays", map[string]any{"track": id, "user": user})
	cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
		filter := req.Messages[len(req.Messages)-1].Content
		finish(w, `{"blocks":[{"type":"Tracks","props":{"album":"Homogenic",`+filter+`}},{"type":"Tracks","props":{"order":"popular","album":"Homogenic"}}]}`)
	})
	for _, filter := range []string{`"artists":["Another artist"]`, `"genres":["Rock"]`, `"track":"Other"`, `"fromYear":2000`, `"toYear":1990`, `"liked":true`, `"minutes":10`} {
		resp, err := cfg.Ask(t.Context(), f.app, nil, user, false, Request{Client: "web", Prompt: filter})
		if err != nil || len(resp.Blocks) != 2 || !rankedTracks(resp.Blocks[1]) {
			t.Fatalf("distinct selection %s lost: %+v, %v", filter, resp, err)
		}
	}
}

func TestAskRepairDoesNotRepeatLookupOrLoop(t *testing.T) {
	f := newCatalogFixture(t)
	var calls atomic.Int32
	cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
		switch calls.Add(1) {
		case 1:
			finish(w, "", functionCall("lookup", "searchLibrary", `{"album":"World"}`))
		case 2, 3:
			last := req.Messages[len(req.Messages)-1]
			if last.Role != "tool" || last.ToolCallID != "lookup" {
				t.Error("search result missing")
			}
			finish(w, "not JSON")
		default:
			t.Error("repeated malformed response")
		}
	})
	if _, err := cfg.Ask(t.Context(), f.app, nil, "listener", false, Request{Client: "cli", Prompt: "Find my album"}); err != errReplyJSON || calls.Load() != 3 {
		t.Fatalf("requests=%d, error=%v", calls.Load(), err)
	}
}

func TestAskAlbumRankingReturnsOnePrivateResult(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t, "listener")
	other := f.user(t, "other")
	album := f.create(t, "albums", map[string]any{"name": "Over 7 Hours of Mario Kart World Music (No SFX)", "artists": []string{f.artist}})
	first := f.track(t, "Staff Roll", map[string]any{"album": album})
	top := f.track(t, "The Mario Drawing Song (Flipnote Studio)", map[string]any{"album": album, "availability": "stream"})
	outside := f.track(t, "Different album", nil)
	for _, item := range []struct {
		id, user string
		count    int
	}{{first, user, 6}, {top, user, 19}, {outside, user, 20}, {first, other, 21}} {
		for range item.count {
			f.create(t, "track_plays", map[string]any{"track": item.id, "user": item.user})
		}
	}
	const rank = `{"type":"Tracks","props":{"order":"popular","album":"Mario Kart World","limit":1}}`
	const preliminary = `{"type":"Tracks","props":{"track":"Mario Kart World"}}`
	for _, tc := range []struct {
		client, blocks string
		fallback       bool
	}{
		{"web", preliminary + "," + rank, false},
		{"cli", rank + "," + preliminary + "," + rank, false},
		{"web", preliminary + `,{"type":"Tracks","props":{"order":"popular","track":"Mario Kart World","album":"mario kart world"}}`, false},
		{"cli", `{"type":"Tracks","props":{"artists":["Unknown"],"order":"popular","album":"Mario Kart World"}}`, true},
	} {
		cfg := testProvider(t, func(w http.ResponseWriter, req completionRequest) {
			if len(req.Messages) > 2 {
				reply := req.Messages[len(req.Messages)-2].Content
				if strings.Contains(reply, "The Mario Drawing Song") || strings.Contains(reply, `"plays"`) || strings.Contains(reply, top) {
					t.Error("private ranking leaked into follow-up")
				}
				finish(w, finalReply)
				return
			}
			finish(w, `{"blocks":[`+tc.blocks+`]}`)
		})
		resp, err := cfg.Ask(t.Context(), f.app, nil, user, false, Request{Client: tc.client, Prompt: "What is my most played track on the album Mario Kart World?"})
		if err != nil || len(resp.Blocks) != 1 {
			t.Fatalf("expected one ranking for %s: %+v, %v", tc.blocks, resp, err)
		}
		props := resp.Blocks[0].Props
		rows := props["results"].([]musicResult)
		if len(rows) != 1 || rows[0].ID != top || rows[0].Plays != 19 || (props["albumOnly"] == true) != tc.fallback {
			t.Fatalf("wrong ranking for %s: %+v", tc.blocks, props)
		}
		if _, err := cfg.Ask(t.Context(), f.app, nil, user, false, Request{Client: tc.client, Context: resp.Context, Prompt: "Why?"}); err != nil {
			t.Fatal(err)
		}
	}
}
