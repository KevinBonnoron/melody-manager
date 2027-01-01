package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestAskLikeTargetsPlayingTrackAtSubmission(t *testing.T) {
	var writes int
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case askPath:
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "private-") || !strings.Contains(string(body), `"client":"cli"`) {
				t.Errorf("unexpected chat payload: %s", body)
			}
			io.WriteString(w, `{"context":"opaque","blocks":[{"type":"Player","props":{"action":"like"}}]}`)
		case "/api/collections/track_ratings/records":
			writes++
			var rating trackRating
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&rating) != nil || rating.Value != "like" || rating.Track != "private-playing" || rating.User != "listener" {
				t.Errorf("wrong rating: %s %+v", r.Method, rating)
			}
			rating.ID = "rating"
			json.NewEncoder(w).Encode(rating)
		default:
			t.Errorf("unexpected action: %s", r.URL.Path)
		}
	})
	tracks := []libraryTrack{{track: track{ID: "private-selected", Title: "Selection"}}, {track: track{ID: "private-playing", Title: "Original song"}}}
	m.library = &Library{Albums: []LibraryAlbum{{Tracks: tracks}}, Tracks: tracks}
	m.detail, m.filtered, m.ratings = true, []int{0}, make(map[string]trackRating)
	m.shared = sharedState{Track: "private-playing", Playing: true}
	m.ask = askChat{open: true, mode: askCompose, draft: "Like the current song", access: "off"}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	_, send := m.Update(enter)
	m.shared.Track = "private-next"
	m.Update(send())
	view := ansi.Strip(m.View().Content)
	if writes != 0 || !strings.Contains(view, "Like · Original song") || strings.Contains(view, "theme") {
		t.Fatalf("expected a local proposal for the original track: %s", view)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	_, save := m.Update(enter)
	if save == nil {
		t.Fatal("selecting Like did not start a rating request")
	}
	m.Update(save())
	if writes != 1 || m.ratings["private-playing"].Value != "like" || !strings.Contains(ansi.Strip(m.View().Content), "Original song · done") {
		t.Fatal("rating did not persist or the chat still offers the applied action")
	}
	m.shared.Track = "private-playing"
	m.ask.draft = "Like this song again"
	_, send = m.Update(enter)
	m.Update(send())
	m.View()
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if _, repeat := m.Update(enter); repeat != nil || m.ratings["private-playing"].Value != "like" {
		t.Fatal("repeating Like must not remove an existing rating")
	}
}

func TestAskPlayerRejectsUnavailableTargets(t *testing.T) {
	for _, command := range []string{"like", "dislike", "clearRating", "unknown"} {
		var out askCardLines
		out.player(command, 0, askTargets{}, nil)
		if len(out) != 1 || len(out[0].actions) != 0 || out[0].text == "" {
			t.Errorf("%s should explain why no action is available", command)
		}
	}
}

func TestAskTransportFollowsPlaybackAndKeepsRatingTarget(t *testing.T) {
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == askPath {
			io.WriteString(w, `{"context":"next","blocks":[{"type":"Player","props":{"action":"pause"}},{"type":"Player","props":{"action":"resume"}},{"type":"Player","props":{"action":"seekTo","value":90}},{"type":"Player","props":{"action":"like"}}]}`)
			return
		}
		if r.URL.Path != "/api/player/pause" {
			t.Errorf("wrong order: %s", r.URL.Path)
		}
		io.WriteString(w, `{}`)
	})
	m.library.Tracks = []libraryTrack{{track: track{ID: "a", Title: "Alpha", Duration: 120}}, {track: track{ID: "b", Title: "Bravo", Duration: 60}}}
	state := sharedState{Track: "a", List: []string{"a", "b"}, Order: []int{0, 1}, Devices: []string{"cli"}}
	m.applySharedState(state)
	m.ask = askChat{open: true, mode: askCompose, revision: "v1", draft: "Give me playback controls and like this song"}
	m.Update(m.sendAsk()())
	view := func() string { return ansi.Strip(m.View().Content) }
	if s := view(); !strings.Contains(s, "[ Resume here · Alpha ]") || strings.Contains(s, "[ Pause") || !strings.Contains(s, "[ Jump to") {
		t.Fatal(s)
	}
	state.Track, state.Index, state.Playing = "b", 1, true
	m.applySharedState(state)
	if s := view(); !strings.Contains(s, "[ Pause · Bravo ]") || strings.Contains(s, "[ Resume") || strings.Contains(s, "[ Jump to") || !strings.Contains(s, "[ Like · Alpha ]") {
		t.Fatal(s)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || m.ask.open {
		t.Fatal(view())
	}
	cmd()
}

func TestAskNavigationFollowsQueueChanges(t *testing.T) {
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == askPath {
			io.WriteString(w, `{"context":"next","blocks":[{"type":"Player","props":{"action":"next"}},{"type":"Player","props":{"action":"previous"}}]}`)
			return
		}
		if r.URL.Path != "/api/player/next" {
			t.Errorf("wrong order: %s", r.URL.Path)
		}
		io.WriteString(w, `{}`)
	})
	m.library.Tracks = []libraryTrack{{track: track{ID: "a", Title: "Alpha"}}, {track: track{ID: "b", Title: "Bravo"}}, {track: track{ID: "c", Title: "Charlie"}}}
	state := sharedState{List: []string{"a", "b", "c"}, Order: []int{2, 0, 1}, Track: "a", Index: 1, Devices: []string{"cli"}}
	m.applySharedState(state)
	m.ask = askChat{open: true, mode: askCompose, revision: "v1", draft: "Show next and previous"}
	m.Update(m.sendAsk()())
	view := func() string { return ansi.Strip(m.View().Content) }
	if s := view(); !strings.Contains(s, "[ Next track · Bravo ]") || !strings.Contains(s, "[ Previous track · Charlie ]") {
		t.Fatal(s)
	}
	state.Track, state.Index = "b", 2
	m.applySharedState(state)
	if s := view(); strings.Contains(s, "[ Next track") || !strings.Contains(s, "[ Previous track · Alpha ]") {
		t.Fatal(s)
	}
	state.Repeat = "all"
	m.applySharedState(state)
	if s := view(); !strings.Contains(s, "[ Next track · Charlie ]") {
		t.Fatal(s)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || m.ask.open {
		t.Fatal(view())
	}
	cmd()
}

func TestAskSelectionAndSessionControls(t *testing.T) {
	tracks := []libraryTrack{{track: track{ID: "picked", Title: "Picked song"}}}
	m := &playerModel{
		library:  &Library{Albums: []LibraryAlbum{{Album: album{ID: "record"}, Tracks: tracks}}, Tracks: tracks},
		filtered: []int{0}, shared: sharedState{Track: "playing"},
	}
	choose := func(command string) tea.Cmd {
		t.Helper()
		m.ask = askChat{open: true, mode: askCompose}
		reply := askResponse{Blocks: []askBlock{{Type: "Player", Props: askProps{Action: command}}}}
		lines := reply.lines(m.library, m.askTargets())
		if len(lines) != 1 || len(lines[0].actions) != 1 {
			t.Fatalf("no proposal for %s", command)
		}
		return m.activateAsk(&lines[0].actions[0])
	}
	choose("openSelection")
	if !m.detail || m.ask.open {
		t.Fatal("album did not open")
	}
	var out askCardLines
	out.player("likeSelection", 0, m.askTargets(), nil)
	if out[0].actions[0].target != "picked" {
		t.Fatal("explicit selection targeted the playing track")
	}
	choose("switchFocus")
	if m.detail {
		t.Fatal("still focused on the track list")
	}
	choose("commands")
	if !m.commands.open {
		t.Fatal("palette did not open")
	}
	m.commands.open = false
	choose("help")
	if !m.helpOpen {
		t.Fatal("keyboard shortcuts did not open")
	}
	m.helpOpen = false
	if cmd := choose("quit"); cmd != nil || m.ask.mode != askConfirm {
		t.Fatal("quit did not wait for explicit confirmation")
	}
	if cmd := m.askChoice("n"); cmd != nil || !m.ask.open || m.ask.mode != askCompose {
		t.Fatal("declining quit did not return to the conversation")
	}
}

func TestAskPlayerAbsoluteSeek(t *testing.T) {
	m := &playerModel{shared: sharedState{Track: "song"}, position: 15}
	var out askCardLines
	out.player("seekTo", 90, m.askTargets(), nil)
	if cmd := m.activateAsk(&out[0].actions[0]); cmd == nil || m.seekTarget != 90 {
		t.Fatalf("seek target = %v, want 90 seconds from the beginning", m.seekTarget)
	}
}

func TestAskPlayerOrdersAndRatings(t *testing.T) {
	for _, tc := range []struct{ command, path, value string }{
		{"pause", "/api/player/pause", ""}, {"resume", "/api/player/resume", ""},
		{"next", "/api/player/next", ""}, {"previous", "/api/player/previous", ""},
		{"stop", "/api/player/leave", ""},
		{"repeatOne", "/api/player/repeat", "one"}, {"repeatAll", "/api/player/repeat", "all"}, {"repeatOff", "/api/player/repeat", "none"},
		{"dislike", "/api/collections/track_ratings/records/rating", "dislike"}, {"clearRating", "/api/collections/track_ratings/records/rating", ""},
	} {
		t.Run(tc.command, func(t *testing.T) {
			calls := 0
			m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != tc.path {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				if tc.command == "clearRating" {
					if r.Method != http.MethodDelete {
						t.Error("expected rating removal")
					}
					w.WriteHeader(http.StatusNoContent)
					return
				}
				var body map[string]string
				json.NewDecoder(r.Body).Decode(&body)
				if tc.value != "" && body["repeat"] != tc.value && body["value"] != tc.value {
					t.Errorf("unexpected body: %v", body)
				}
				io.WriteString(w, `{}`)
			})
			m.shared = sharedState{Track: "track", Playing: tc.command != "resume", Devices: []string{"cli"}}
			m.ratings = map[string]trackRating{"track": {ID: "rating", Value: "like"}}
			var out askCardLines
			out.player(tc.command, 0, m.askTargets(), nil)
			cmd := m.activateAsk(&out[0].actions[0])
			if cmd == nil {
				t.Fatal("no command to apply")
			}
			cmd()
			if calls != 1 {
				t.Errorf("%d orders, want one", calls)
			}
		})
	}
}
