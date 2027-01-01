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
		if req.LibraryAccess == "ask" {
			io.WriteString(w, `{"requestLibraryAccess":true}`)
			return
		}
		io.WriteString(w, `{"context":"opaque","blocks":[{"type":"Text","props":{"text":"Try a live album."}}]}`)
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
	if len(requests) != 1 || requests[0].LibraryAccess != "ask" || !strings.Contains(view(), "This conversation") || !strings.Contains(view(), "You · Find an album") {
		t.Fatalf("catalog was not gated: %+v", requests)
	}
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(requests) != 1 {
		t.Fatal("Enter alone must not grant access")
	}
	press(tea.KeyPressMsg{Code: tea.KeyTab})
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(requests) != 2 || requests[1].Prompt != "Find an album" || requests[1].LibraryAccess != "allow" || !strings.Contains(view(), "Try a live album.") || strings.Count(view(), "You · Find an album") != 1 {
		t.Fatalf("permission failed to resume the same turn: %+v", requests)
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
	if len(requests) != 3 || requests[2] != (askRequest{Client: "cli", Revision: "v1", Prompt: "More quiet?", LibraryAccess: "allow", Context: "opaque"}) || m.helpOpen {
		t.Fatalf("follow-up reached the wrong destination: %+v", requests)
	}
	press(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.ask.continuation != "" || m.ask.access != "" || strings.Contains(view(), "live album") {
		t.Fatal("new conversation retained private state")
	}
	press(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	text("c")
	press(tea.KeyPressMsg{Code: tea.KeyEscape})
	text("a")
	if m.ask.access != "" {
		t.Fatal("unused temporary grant survived closing the chat")
	}
	press(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	text("a")
	press(tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.ask.access != "always" {
		t.Fatal("new conversation revoked permanent access")
	}
	press(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	text("n")
	if !m.ask.open || m.ask.access != "always" {
		t.Fatal("canceling withdrawal revoked access")
	}
	press(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	text("y")
	text("a")
	if !strings.Contains(view(), "I agree") || m.ask.access != "" || len(requests) != 3 {
		t.Fatal("withdrawal did not restore the consent gate")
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
	m.ask.open = true
	m.ask.setQuestion("Suggest music")
	m.Update(m.checkAsk()())
	view := func() string { return ansi.Strip(m.View().Content) }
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
	if !strings.Contains(view(), "No access") {
		t.Fatal("Tab and Enter did not reach library access from a text-only reply")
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
	m.Update(askAnswered{request: old, response: askResponse{RequestLibraryAccess: true}})
	if m.ask.mode != askCompose || m.ask.notice != "" {
		t.Fatal("late response replaced the new conversation")
	}
}

func TestAskAccessChoicesStayClickableAfterWrapping(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {68, 20}, {34, 12}} {
		m := &playerModel{width: size[0], height: size[1], ask: askChat{open: true, mode: askLibrary}}
		view := m.View()
		x, y := commandPosition(t, view, "[n] No access")
		if size[0] == 120 {
			_, title := commandPosition(t, view, "Ask Melody")
			_, description := commandPosition(t, view, "Each search")
			_, lastLine := commandPosition(t, view, "listening history")
			_, hint := commandPosition(t, view, "Tab choose")
			if description <= title+1 || y <= lastLine+1 || hint <= y+1 {
				t.Fatalf("access dialog lacks space between sections: %s", view.Content)
			}
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if tx, ty := commandPosition(t, m.View(), "[n] No access"); tx != x || ty != y {
			t.Fatal("moving focus shifted the access choices")
		}
		m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if m.ask.access != "off" || m.ask.mode != askCompose {
			t.Fatalf("wrong access choice at %v", size)
		}
	}
}

func TestAskControlsStayInsideDialogAndFollowTab(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {68, 20}, {34, 12}} {
		m := &playerModel{width: size[0], height: size[1], ask: askChat{open: true, mode: askCompose, draft: "Keep this draft"}}
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		view := m.View()
		label := "▌ [Ctrl+L] Library"
		if m.width == 34 {
			label = "▌ Library"
		}
		x, y := commandPosition(t, view, label)
		_, inputY := commandPosition(t, view, "Keep this draft")
		lines := strings.Split(ansi.Strip(view.Content), "\n")
		if y != inputY+2 || !strings.Contains(lines[inputY-1], "────") || !strings.Contains(lines[y], "Withdraw") || !strings.Contains(lines[y+1], "Enter select") || !strings.Contains(lines[y+2], "╰") {
			t.Fatalf("controls outside the dialog at %v: %s", size, view.Content)
		}
		m.Update(tea.MouseClickMsg{X: x + 2, Y: y, Button: tea.MouseLeft})
		if m.ask.mode != askLibrary {
			t.Fatalf("click missed library access at %v", size)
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
	if !strings.Contains(ansi.Strip(m.View().Content), "▌ [Ctrl+L] Library") {
		t.Fatal("Tab should reach the chat controls instead of offering a second save")
	}
}
