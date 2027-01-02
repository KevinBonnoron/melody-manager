package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func askPlayer(t *testing.T, handler http.HandlerFunc) *playerModel {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == askPath {
			io.WriteString(w, `{"configured":true,"revision":"v1"}`)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(s.Close)
	c := newClient(&Session{Server: s.URL})
	c.userID = "listener"
	return &playerModel{ctx: t.Context(), client: c, width: 82, height: 24, library: &Library{}, deviceID: "cli"}
}

func TestAskFromRunningPlayerPreservesPlaybackAndResumes(t *testing.T) {
	var requests []askRequest
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		var req askRequest
		if r.URL.Path != askPath || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		requests = append(requests, req)
		io.WriteString(w, `{"context":"opaque","activity":[{"search":{"genre":"jazz"},"total":3}],"blocks":[{"type":"Text","props":{"text":"Try a live album."}}]}`)
	})
	m.playing, m.paused, m.position, m.albumIndex = true, true, 17, 3
	press := func(msg tea.Msg) {
		t.Helper()
		_, cmd := m.Update(msg)
		for cmd != nil {
			_, cmd = m.Update(cmd())
		}
	}
	text := func(s string) { press(tea.KeyPressMsg{Text: s}) }
	view := func() string { return ansi.Strip(m.View().Content) }
	press(m.checkAsk()())
	for _, query := range []string{"ask", "melody ask"} {
		text(":")
		press(tea.PasteMsg{Content: query + " Find an album"})
		press(tea.KeyPressMsg{Code: tea.KeyEnter})
		if !strings.Contains(view(), "I agree") || !strings.Contains(view(), "Find an album") || len(requests) != 0 {
			t.Fatalf("missing consent before %q: %s", query, view())
		}
		if query == "ask" {
			text("n")
		}
	}
	text("y")
	if len(requests) != 0 || !strings.Contains(view(), "Enter send") || !strings.Contains(view(), "Find an album") {
		t.Fatal("consent must leave the question editable until Enter")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(requests) != 1 || requests[0] != (askRequest{Client: "cli", Revision: "v1", Prompt: "Find an album"}) || !strings.Contains(view(), "Try a live album.") || strings.Count(view(), "You · Find an album") != 1 {
		t.Fatalf("expected a single turn after consent: %+v", requests)
	}
	if !strings.Contains(view(), "Library search · jazz · 3 results found") {
		t.Fatalf("missing library search: %s", view())
	}
	press(tea.PasteMsg{Content: "More "})
	press(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.ask.open || !m.playing || !m.paused || m.position != 17 || m.albumIndex != 3 {
		t.Fatal("leaving the chat changed the player or cursor")
	}
	text("a")
	if !strings.Contains(view(), "Try a live album.") || !strings.Contains(view(), "More ") {
		t.Fatal("lost the draft or history")
	}
	for _, letter := range "quiet?" {
		text(string(letter))
	}
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(requests) != 2 || requests[1] != (askRequest{Client: "cli", Revision: "v1", Prompt: "More quiet?", Context: "opaque"}) || m.helpOpen {
		t.Fatalf("follow-up reached the wrong destination: %+v", requests)
	}
	press(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.ask.continuation != "" || strings.Contains(view(), "live album") {
		t.Fatal("new conversation retained private state")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEscape})
	text(":")
	press(tea.PasteMsg{Content: "ask Something else"})
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(requests) != 3 || requests[2].Prompt != "Something else" || requests[2].Context != "" || !strings.Contains(view(), "Try a live album.") {
		t.Fatal("saved consent did not allow a fresh conversation")
	}
	press(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	text("n")
	if !m.ask.open || !strings.Contains(view(), "Try a live album.") {
		t.Fatal("canceling withdrawal cleared the chat")
	}
	press(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	text("y")
	if m.ask.open || m.ask.continuation != "" || len(m.ask.history) != 0 {
		t.Fatal("withdrawal retained the conversation")
	}
	text("a")
	if !strings.Contains(view(), "I agree") || len(requests) != 3 {
		t.Fatal("withdrawal did not restore the consent gate")
	}
}

func TestAskBusyPreservesFollowUp(t *testing.T) {
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"message":"Try again shortly."}`)
	})
	m.ask = askChat{open: true, mode: askCompose, draft: "More jazz", continuation: "previous"}
	m.Update(m.sendAsk()())
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Ask Melody is busy") || !strings.Contains(view, "More jazz") || m.ask.continuation != "previous" || m.ask.draft != "More jazz" {
		t.Fatal(view)
	}
}

func TestAskPlaylistLookupFailureKeepsAnswerAndFollowUp(t *testing.T) {
	var requests []askRequest
	var lookups int
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case askPath:
			var req askRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			requests = append(requests, req)
			if len(requests) > 1 {
				io.WriteString(w, `{"context":"next","blocks":[{"type":"Text","props":{"text":"More ideas."}}]}`)
				return
			}
			io.WriteString(w, `{"context":"answered","blocks":[
				{"type":"Text","props":{"text":"Here are some ideas."}},
				{"type":"LibraryAction","props":{"action":"play","target":{"kind":"playlist","name":"Jazz"}}},
				{"type":"LibraryAction","props":{"action":"deletePlaylist","playlist":"Old mix"}},
				{"type":"LibraryAction","props":{"action":"createPlaylist","name":"New mix"}},
				{"type":"Playlist","props":{"title":"Evening","trackIds":["song"]}}
			]}`)
		case "/api/collections/playlists/records":
			lookups++
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	})
	m.ask = askChat{open: true, mode: askCompose, draft: "Suggest playlists"}
	if _, cmd := m.Update(m.sendAsk()()); cmd != nil {
		t.Fatal("playlist failure restarted a completed turn")
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Here are some ideas.", "Could not load playlists", "Jazz", "Old mix", "Create playlist", "New mix", "Play playlist", "Save playlist"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q: %s", want, view)
		}
	}
	if strings.Contains(view, "No matching playlist") || len(m.ask.buttons) != 3 || lookups != 1 {
		t.Fatalf("expected only the three independent actions after one lookup: %s", view)
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	if _, cmd := m.Update(enter); cmd != nil || m.ask.draft != "" {
		t.Fatal("Enter offered to replay the successful question")
	}
	m.Update(tea.PasteMsg{Content: "More"})
	_, send := m.Update(enter)
	if send == nil {
		t.Fatal("could not continue the conversation")
	}
	m.Update(send())
	if len(requests) != 2 || requests[1].Prompt != "More" || requests[1].Context != "answered" || !strings.Contains(ansi.Strip(m.View().Content), "More ideas.") {
		t.Fatalf("lost the successful context: %+v", requests)
	}
}

func TestAskLaunchConsentAndPendingQuestion(t *testing.T) {
	var calls int
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, "unavailable", http.StatusBadGateway)
			return
		}
		io.WriteString(w, `{"context":"next","blocks":[{"type":"Text","props":{"text":"A live set."}}]}`)
	})
	name, err := m.client.askConsentFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := saveConfig(name, map[string]any{"revision": "v1", "always": true}); err != nil {
		t.Fatal(err)
	}
	m.ask.open = true
	m.ask.setQuestion("Suggest music")
	if _, cmd := m.Update(m.checkAsk()()); cmd != nil {
		t.Fatal("legacy consent authorized a launch question without the new disclosure")
	}
	view := func() string { return ansi.Strip(m.View().Content) }
	disclosure := strings.Join(strings.Fields(strings.ReplaceAll(view(), "│", "")), " ")
	for _, want := range []string{"chosen by your administrator", "may be external", "recent messages", "last reply", "searchable sources", "read-only search", "match count", "up to 12 matching tracks", "title, artist, album, genre and year", "No audio, ratings or listening history"} {
		if !strings.Contains(disclosure, want) {
			t.Fatalf("missing %q from consent: %s", want, view())
		}
	}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if !strings.Contains(view(), "▌[n] Not now") {
		t.Fatal("Shift+Tab should select the last choice")
	}
	m.Update(tab)
	if !strings.Contains(view(), "▌[y] I agree") {
		t.Fatal("Tab should visibly focus consent")
	}
	if _, cmd := m.Update(enter); cmd != nil || !strings.Contains(view(), "Suggest music") {
		t.Fatal("acceptance submitted or lost the question")
	}
	m.Update(tea.PasteMsg{Content: " for tonight"})
	const prompt = "Suggest music for tonight"
	for attempt := range 2 {
		_, send := m.Update(enter)
		pending := view()
		if send == nil || !strings.Contains(pending, "Thinking") || !strings.Contains(pending, "You · "+prompt) || strings.Count(pending, prompt) != 1 || m.ask.draft != "" {
			t.Fatalf("question must move out of the input before HTTP completes: %s", pending)
		}
		if _, extra := m.Update(enter); extra != nil {
			t.Fatal("double submit while waiting for the reply")
		}
		m.Update(send())
		if attempt == 0 && (m.ask.draft != prompt || strings.Contains(view(), "You · ")) {
			t.Fatal("a failed question must be editable for retry")
		}
	}
	if calls != 2 || strings.Count(view(), prompt) != 1 || !strings.Contains(view(), "A live set.") {
		t.Fatalf("missing or duplicate turn after retry: %s", view())
	}
	m.Update(tab)
	m.Update(enter)
	if strings.Contains(view(), "A live set.") || m.ask.continuation != "" || !strings.Contains(view(), "Enter send") {
		t.Fatal("Tab and Enter did not start a new chat from a text-only reply")
	}
}

func TestAskMessageAppearsWhileLoadingAndAfterLongHistory(t *testing.T) {
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"context":"next","blocks":[{"type":"Text","props":{"text":"New answer"}}]}`)
	})
	m.loading = true
	m.ask = askChat{open: true, mode: askCompose, draft: "New question"}
	for range 40 {
		m.ask.history = append(m.ask.history, askLine{text: "Earlier reply"})
	}
	m.View()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(ansi.Strip(m.View().Content), "You · New question") {
		t.Fatal("pending message below the visible conversation")
	}
	_, resume := m.Update(libraryLoaded{library: &Library{}})
	switch result := resume().(type) {
	case tea.BatchMsg:
		for _, cmd := range result {
			m.Update(cmd())
		}
	default:
		m.Update(result)
	}
	got := ansi.Strip(m.View().Content)
	if strings.Count(got, "You · New question") != 1 || !strings.Contains(got, "New answer") {
		t.Fatalf("latest turn should remain visible after loading: %s", got)
	}
}

func TestAskCanceledTurnCannotReplaceNewConversation(t *testing.T) {
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) { t.Error("canceled question reached the server") })
	m.ask = askChat{open: true, mode: askCompose, draft: "First"}
	cmd := m.sendAsk()
	old := m.ask.request
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if msg := cmd().(askAnswered); msg.err == nil {
		t.Fatal("turn was not canceled")
	}
	m.ask.open = true
	m.ask.newConversation()
	m.Update(askAnswered{request: old, response: askResponse{Context: "old", Blocks: []askBlock{{Type: "Text", Props: askProps{Text: "Late reply"}}}}})
	if m.ask.mode != askCompose || m.ask.notice != "" || m.ask.continuation != "" || len(m.ask.history) != 0 {
		t.Fatal("late response replaced the new conversation")
	}
}

func TestAskConsentChoicesStayClickableAfterWrapping(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {68, 20}, {34, 12}} {
		m := &playerModel{width: size[0], height: size[1], ask: askChat{open: true, mode: askConsent}}
		view := m.View()
		if size[0] == 34 {
			if !strings.Contains(ansi.Strip(view.Content), "↓ More") {
				t.Fatal("missing scroll hint for clipped consent")
			}
			m.Update(tea.KeyPressMsg{Text: "y"})
			if m.ask.mode != askConsent {
				t.Fatal("granted consent before the entire disclosure was visible")
			}
			for range 2 {
				m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
				view = m.View()
			}
		}
		x, y := commandPosition(t, view, "[n] Not now")
		if size[0] == 120 {
			_, title := commandPosition(t, view, "Ask Melody")
			_, description := commandPosition(t, view, "The AI service")
			_, lastLine := commandPosition(t, view, "withdraw consent")
			_, hint := commandPosition(t, view, "Tab choose")
			if description <= title+1 || y <= lastLine+1 || hint <= y+1 {
				t.Fatalf("consent dialog lacks space between sections: %s", view.Content)
			}
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if tx, ty := commandPosition(t, m.View(), "[n] Not now"); tx != x || ty != y {
			t.Fatal("moving focus shifted the consent choices")
		}
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if m.ask.open {
			t.Fatalf("declining consent did not close the chat at %v", size)
		}
	}
}

func TestAskControlsStayInsideDialogAndFollowTab(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {68, 20}, {34, 12}} {
		m := &playerModel{width: size[0], height: size[1], ask: askChat{open: true, mode: askCompose, draft: "Keep this draft"}}
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		view := m.View()
		label := "▌ [Ctrl+N] New"
		if m.width == 34 {
			label = "▌ New"
		}
		_, y := commandPosition(t, view, label)
		_, inputY := commandPosition(t, view, "Keep this draft")
		lines := strings.Split(ansi.Strip(view.Content), "\n")
		if y != inputY+2 || !strings.Contains(lines[inputY-1], "────") || !strings.Contains(lines[y], "Withdraw") || !strings.Contains(lines[y+1], "Enter select") || !strings.Contains(lines[y+2], "╰") {
			t.Fatalf("controls outside the dialog at %v: %s", size, view.Content)
		}
		x, _ := commandPosition(t, view, "Withdraw")
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if m.ask.mode != askWithdraw {
			t.Fatalf("click missed withdrawal at %v", size)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		view = m.View()
		if !strings.Contains(strings.Split(ansi.Strip(view.Content), "\n")[y], "▌") {
			t.Fatalf("Shift+Tab focus missing at %v", size)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.ask.mode != askWithdraw || m.ask.draft != "Keep this draft" {
			t.Fatalf("wrong control activated at %v", size)
		}
	}
}

func TestAskAlbumUsesExactMatchForPlaybackAndBrowsing(t *testing.T) {
	var played []string
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/player/play" {
			t.Errorf("unexpected request %s", r.URL.Path)
			return
		}
		var body struct{ Tracks []string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		played = body.Tracks
		io.WriteString(w, `{}`)
	})
	m.shared = sharedState{Track: "intro", Playing: true, Devices: []string{"cli"}}
	m.library.Albums = []LibraryAlbum{
		{Album: album{ID: "other", Name: "World"}, Artist: "First", Tracks: []libraryTrack{{track: track{ID: "wrong"}}}},
		{Album: album{ID: "wanted", Name: "World"}, Artist: "Second", Tracks: []libraryTrack{{track: track{ID: "intro"}}, {track: track{ID: "finale"}}}},
	}
	m.updateFilter()
	m.openSearch()
	m.query = "First"
	m.updateFilter()
	m.searching = false
	reply := askResponse{Blocks: []askBlock{{Type: "Albums", Props: askProps{Query: "World", Results: []askResult{{ID: "wanted", Name: "World"}, {ID: "other", Name: "World"}}}}}}
	m.ask = askChat{open: true, mode: askCompose, history: reply.lines(m.library, askTargets{})}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "World · Second · 2 tracks") || strings.Contains(view, "Search library for") || played != nil {
		t.Fatalf("expected a direct album choice: %s", view)
	}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	m.Update(tab)
	_, play := m.Update(enter)
	if play == nil || m.searching || m.ask.open {
		t.Fatal("Play album did not start playback directly")
	}
	play()
	if strings.Join(played, ",") != "intro,finale" {
		t.Fatalf("wrong album or track order: %v", played)
	}
	m.ask.open = true
	m.View()
	m.Update(tab)
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m.Update(enter)
	if m.ask.open || m.searching || !m.detail || m.selectedTrack() == nil || m.selectedTrack().ID != "intro" {
		t.Fatal("Open album did not select the same album outside the prior search")
	}
}

func TestAskStaleAlbumActionsStayInChat(t *testing.T) {
	original := &Library{Albums: []LibraryAlbum{{Album: album{ID: "wanted"}, Tracks: []libraryTrack{{track: track{ID: "song"}}}}}}
	reply := askResponse{Blocks: []askBlock{{Type: "Albums", Props: askProps{Results: []askResult{{ID: "wanted", Name: "World"}}}}}}
	for _, tc := range []struct {
		name    string
		library *Library
	}{
		{"missing library", nil},
		{"removed album", &Library{Albums: []LibraryAlbum{{Album: album{ID: "other"}, Tracks: []libraryTrack{{track: track{ID: "wrong"}}}}}}},
		{"empty album", &Library{Albums: []LibraryAlbum{{Album: album{ID: "wanted"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &playerModel{width: 82, height: 24, deviceID: "cli", library: original}
			m.ask = askChat{open: true, mode: askCompose, history: reply.lines(original, askTargets{})}
			m.View()
			if tc.library == nil {
				m.library = nil
			} else {
				m.Update(libraryLoaded{library: tc.library})
			}
			index := m.albumIndex
			for _, label := range []string{"Play album", "Open album"} {
				x, y := commandPosition(t, m.View(), label)
				_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				if cmd != nil || !m.ask.open || m.detail || m.albumIndex != index || !strings.Contains(ansi.Strip(m.View().Content), "Album no longer available") {
					t.Fatalf("%s changed the player or did not explain the stale action", label)
				}
			}
		})
	}
}

func TestAskPlaylistPreviewAndActions(t *testing.T) {
	ids := []string{"one", "two", "three", "four", "five", "six"}
	for _, width := range []int{100, 42} {
		m := &playerModel{width: width, height: 28, library: &Library{}, deviceID: "cli"}
		for _, id := range ids {
			m.library.Tracks = append(m.library.Tracks, libraryTrack{track: track{ID: id, Title: "Song " + id, Duration: 60}, artist: "The band", album: strings.Repeat("Long album title ", 8)})
		}
		reply := askResponse{Activity: []askLookup{{Total: 243}}, Blocks: []askBlock{{Type: "Playlist", Props: askProps{Title: "Evening mix", TrackIDs: ids}}}}
		m.ask = askChat{open: true, mode: askCompose, history: reply.lines(m.library, askTargets{})}
		view := func() string { return ansi.Strip(m.View().Content) }
		before := view()
		for _, want := range []string{"243 results found", "6 tracks · 6:00", "Song four", "Show all 6 tracks"} {
			if !strings.Contains(before, want) {
				t.Fatalf("missing %q in preview at width %d: %s", want, width, before)
			}
		}
		if strings.Contains(before, "Long album") || strings.Contains(before, "Song five") {
			t.Fatal("preview was not compact")
		}
		click := func(label string) {
			x, y := commandPosition(t, m.View(), label)
			m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		}
		click("Show all 6 tracks")
		if !strings.Contains(view(), "Song six") || strings.Count(view(), "Song one") != 1 {
			t.Fatal("full track list missing or duplicated")
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if strings.Contains(view(), "Song six") {
			t.Fatal("Enter did not collapse the expanded list")
		}
		click("Save playlist")
		if m.ask.mode != askConfirm || !strings.Contains(view(), "Evening mix") || len(m.ask.selected.tracks) != len(ids) {
			t.Fatal("Save must confirm the full playlist")
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m.View()
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if m.ask.selected == nil || m.ask.selected.kind != "play" || len(m.ask.selected.tracks) != len(ids) {
			t.Fatal("Tab did not select the complete playlist for playback")
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if m.ask.selected == nil || m.ask.selected.kind != "save" {
			t.Fatal("Right did not move between playlist controls")
		}
	}
}

func TestAskConfirmationScrollsWithoutHidingChoices(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		action        askAction
		first, last   string
	}{
		{34, 9, askAction{kind: "library", label: "Merge " + strings.Repeat("long album name ", 30) + "keep Echo"}, "Merge", "Echo?"},
		{20, 7, askAction{kind: "save", label: "Save playlist", title: strings.Repeat("Evening ", 40) + "Finale"}, "Save playlist?", "Finale"},
	} {
		m := &playerModel{width: tc.width, height: tc.height, ask: askChat{open: true, mode: askCompose}}
		for range 12 {
			m.ask.history = append(m.ask.history, askLine{text: "Earlier reply"})
		}
		m.ask.history = append(m.ask.history, askLine{actions: []askAction{tc.action}})
		key := func(code rune) { m.Update(tea.KeyPressMsg{Code: code}) }
		view := func() string {
			t.Helper()
			content := ansi.Strip(m.View().Content)
			if !strings.Contains(content, "[y] Confirm") || !strings.Contains(content, "[n] Cancel") {
				t.Fatalf("confirmation choices clipped at %dx%d: %s", m.width, m.height, content)
			}
			return content
		}
		m.View()
		key(tea.KeyEnd)
		m.View()
		key(tea.KeyTab)
		key(tea.KeyEnter)
		start := view()
		if !strings.Contains(start, tc.first) || strings.Contains(start, tc.last) || !strings.Contains(start, "↑↓ scroll") {
			t.Fatalf("confirmation did not open at the beginning: %s", start)
		}
		key(tea.KeyDown)
		if strings.Contains(view(), tc.first) {
			t.Fatal("Down did not scroll the confirmation")
		}
		key(tea.KeyUp)
		if view() != start {
			t.Fatal("Up did not return to the start")
		}
		key(tea.KeyPgDown)
		if view() == start {
			t.Fatal("Page Down did not advance")
		}
		key(tea.KeyPgUp)
		if view() != start {
			t.Fatal("Page Up did not return to the start")
		}
		key(tea.KeyEnd)
		if !strings.Contains(view(), tc.last) {
			t.Fatal("End did not reveal the full action")
		}
		key(tea.KeyHome)
		if view() != start {
			t.Fatal("Home did not return to the start")
		}
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		if view() == start {
			t.Fatal("wheel did not advance the confirmation")
		}
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
		if view() != start {
			t.Fatal("wheel did not return to the start")
		}
		key(tea.KeyTab)
		key(tea.KeyEnd)
		if !strings.Contains(view(), "▌[y] Confirm") {
			t.Fatal("scrolling lost confirmation focus")
		}
		x, y := commandPosition(t, m.View(), "[n] Cancel")
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if !m.ask.open || m.ask.mode != askCompose || !strings.Contains(ansi.Strip(m.View().Content), strings.Fields(tc.first)[0]) {
			t.Fatal("cancel did not return to the original action")
		}
		key(tea.KeyTab)
		key(tea.KeyEnter)
		if view() != start {
			t.Fatal("reopening inherited a previous confirmation's scroll position")
		}
	}
}

func TestAskSaveNeedsConfirmationAndCannotBeRepeated(t *testing.T) {
	var saves int
	m := askPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/playlists" || r.Method != http.MethodPost {
			t.Errorf("unexpected action: %s", r.URL.Path)
		}
		saves++
		w.WriteHeader(http.StatusNoContent)
	})
	m.ask = askChat{open: true, mode: askCompose, history: []askLine{{actions: []askAction{{kind: "save", label: "Save playlist", title: "Mix", tracks: []string{"b", "a"}}}}}}
	for _, size := range [][2]int{{34, 12}, {82, 24}} {
		m.width, m.height = size[0], size[1]
		for _, line := range strings.Split(m.View().Content, "\n") {
			if ansi.StringWidth(line) > m.width {
				t.Fatalf("overflow: %q", line)
			}
		}
	}
	for _, confirm := range []string{"n", "y"} {
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil || !strings.Contains(ansi.Strip(m.View().Content), "Confirm") || saves != 0 {
			t.Fatal("save bypassed confirmation")
		}
		_, cmd = m.Update(tea.KeyPressMsg{Text: confirm})
		if cmd != nil {
			m.Update(cmd())
		}
	}
	if saves != 1 || !strings.Contains(ansi.Strip(m.View().Content), "Playlist saved") {
		t.Fatal("save did not complete exactly once")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.Contains(ansi.Strip(m.View().Content), "▌ [Ctrl+N] New chat") {
		t.Fatal("Tab should reach the chat controls instead of offering a second save")
	}
}
