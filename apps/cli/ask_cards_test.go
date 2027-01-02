package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func renderAskCards(t *testing.T, data string, library *Library) (string, []askAction) {
	t.Helper()
	var response askResponse
	if err := json.Unmarshal([]byte(data), &response); err != nil {
		t.Fatal(err)
	}
	var text []string
	var actions []askAction
	for _, line := range response.lines(library, askTargets{}) {
		for _, action := range line.actions {
			actions = append(actions, action)
			if strings.ContainsFunc(action.title, unicode.IsControl) || strings.ContainsFunc(action.label, unicode.IsControl) {
				t.Errorf("unsafe action: %+v", action)
			}
			text = append(text, action.label)
		}
		if strings.ContainsFunc(line.text, unicode.IsControl) {
			t.Errorf("unsafe terminal line %q", line.text)
		}
		if len(line.actions) == 0 {
			text = append(text, strings.TrimSpace(line.text))
		}
	}
	return strings.Join(text, "\n"), actions
}

func TestAskCardsActivityAndListeningHistory(t *testing.T) {
	text, _ := renderAskCards(t, `{
		"context":"opaque-context",
		"activity":[{"search":{"query":"night\u001b","artist":"Echo","album":"Path","genre":"folk","fromYear":1991,"toYear":2001,"offset":12},"total":17}],
		"blocks":[
			{"type":"Text","props":{"text":"Listening\u0007\nsummary"}},
			{"type":"Stats","props":{"summary":{"totalPlays":8,"totalSeconds":3661,"uniqueTracks":4,"uniqueArtists":3,"playsPerTrack":2,
				"rankings":[{"category":"tracks","entries":[{"name":"Test\nSong","detail":"The\tBand","count":5},{"name":"Second","count":3}]}]}}}
		]}`, nil)
	for _, part := range []string{"night", "Echo", "Path", "folk", "1991", "2001", "17 results", "starting at 13", "Listening", "summary", "8 plays", "1:01:01", "4 tracks", "3 artists", "Top tracks", "1. Test Song", "The Band", "5 plays", "2. Second"} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in %q", part, text)
		}
	}
	if strings.Contains(text, "opaque-context") {
		t.Error("conversation context appeared in the answer")
	}
}

func TestAskCardsPlaylistKeepsServerOrderAndMissingTracks(t *testing.T) {
	library := &Library{Tracks: []libraryTrack{
		{track: track{ID: "a", Title: "First"}},
		{track: track{ID: "b", Title: "Last\rTrack"}, artist: "The\u001bBand"},
	}}
	text, actions := renderAskCards(t, `{"blocks":[{"type":"Playlist","props":{"title":"A\nMix","trackIds":["b","missing","a"]}}]}`, library)
	if !strings.Contains(text, "1. Last Track · The Band\n2. missing\n3. First") {
		t.Fatalf("playlist order or labels changed: %q", text)
	}
	if len(actions) != 2 || actions[0].kind != "play" || actions[1].kind != "save" || actions[1].title != "A Mix" {
		t.Fatalf("playlist actions: %+v", actions)
	}
	for _, action := range actions {
		if !slices.Equal(action.tracks, []string{"b", "missing", "a"}) {
			t.Errorf("wrong %s order: %v", action.kind, action.tracks)
		}
	}
}

func TestAskCardsUnfilteredAlternativeIsExplicit(t *testing.T) {
	text, actions := renderAskCards(t, `{"blocks":[{"type":"Playlist","props":{"title":"Rare","trackIds":[],"fallbackTrackIds":["second","first"]}}]}`, nil)
	if !strings.Contains(text, "No matching tracks") || !strings.Contains(text, "1. second\n2. first") || len(actions) != 2 {
		t.Fatalf("unexpected alternative: %q", text)
	}
	for _, action := range actions {
		if !strings.Contains(action.label, "unfiltered") || !slices.Equal(action.tracks, []string{"second", "first"}) {
			t.Errorf("misleading alternative: %+v", action)
		}
	}
}

func TestAskCardsDistinguishSuggestionsFromLibraryMatches(t *testing.T) {
	library := &Library{Albums: []LibraryAlbum{{Album: album{ID: "album1"}, Tracks: []libraryTrack{{track: track{ID: "song1"}}}}}}
	text, actions := renderAskCards(t, `{"blocks":[
		{"type":"Artists","props":{"names":["Unknown","Echo"],"results":[{"name":"Unknown"},{"name":"Echo","id":"artist1"}]}},
		{"type":"Albums","props":{"query":"album","results":[{"name":"An\tAlbum","id":"album1"},{"name":"Missing album","id":"missing"}]}},
		{"type":"Tracks","props":{"artists":["Echo"],"album":"Night Drive","order":"popular","results":[{"name":"Arrival","id":"song2"},{"name":"Leaving","id":"song1"}]}}
	]}`, library)
	if !strings.Contains(text, "Unknown · not in your library") || !strings.Contains(text, "Most played · Night Drive · Echo") || !strings.Contains(text, "Arrival") || !strings.Contains(text, "Leaving") {
		t.Fatalf("missing music results: %q", text)
	}
	if len(actions) != 5 || actions[0].kind != "search" || actions[0].title != "Echo" || actions[1].kind != "playAlbum" || actions[2].kind != "openAlbum" || !strings.Contains(text, "Missing album · unavailable") {
		t.Fatalf("library results: %s, %+v", text, actions)
	}
	for i, id := range []string{"song2", "song1"} {
		if a := actions[i+3]; a.kind != "play" || !slices.Equal(a.tracks, []string{id}) {
			t.Errorf("wrong track action: %+v", a)
		}
	}
}

func TestAskCardsImportOnlyNewExternalResults(t *testing.T) {
	for _, kind := range []string{"track", "artist", "album", "playlist"} {
		field := "name"
		if kind == "track" {
			field = "title"
		}
		data := fmt.Sprintf(`{"blocks":[{"type":"ExternalSearch","props":{"kind":%[1]q,"query":"Test","results":[
			{"type":%[1]q,%[2]q:"New\u001bResult","origin":"https://example.test/new","provider":"S\nource","importable":true,"libraryStatus":{"isInLibrary":false}},
			{"type":%[1]q,%[2]q:"Search only","origin":"https://example.test/readonly","provider":"catalog","importable":false},
			{"type":%[1]q,%[2]q:"Existing","origin":"https://example.test/known","provider":"other","importable":true,"libraryStatus":{"isInLibrary":true}}
		]}}]}`, kind, field)
		text, actions := renderAskCards(t, data, nil)
		if !strings.Contains(text, "Search only") || !strings.Contains(text, "Existing") || !strings.Contains(text, "already in your library") || !strings.Contains(text, "S ource") {
			t.Errorf("%s display: %q", kind, text)
		}
		if len(actions) != 1 || actions[0].kind != kind || actions[0].origin != "https://example.test/new" || actions[0].title != "New Result" {
			t.Errorf("%s imports: %+v", kind, actions)
		}
	}
}

func TestAskCardsLeastPlayedTie(t *testing.T) {
	text, actions := renderAskCards(t, `{"blocks":[{"type":"Tracks","props":{"album":"World","order":"leastPlayed","tied":18,"results":[{"name":"Staff Roll","id":"one","plays":1}]}}]}`, nil)
	if !strings.Contains(text, "Least played · World") || !strings.Contains(text, "18 tracks are tied") || !strings.Contains(text, "Staff Roll · 1 play") || len(actions) != 1 || !slices.Equal(actions[0].tracks, []string{"one"}) {
		t.Fatalf("misleading ranking: %s, %+v", text, actions)
	}
}

func TestAskCardsEmptyResultsAndExternalFailures(t *testing.T) {
	for _, tc := range []struct{ block, message string }{
		{`{"type":"Tracks","props":{"track":"Silent","results":[]}}`, "No matches"},
		{`{"type":"Tracks","props":{"album":"Night Drive","order":"popular","results":[]}}`, "No plays found"},
		{`{"type":"Playlist","props":{"title":"Silent","trackIds":[],"fallbackTrackIds":[]}}`, "No matching tracks"},
		{`{"type":"Stats","props":{"summary":{"totalPlays":0}}}`, "No listening history"},
		{`{"type":"ExternalSearch","props":{"query":"Test","results":[]}}`, "No external results"},
		{`{"type":"ExternalSearch","props":{"query":"Test","error":"unavailable"}}`, "unavailable"},
		{`{"type":"ExternalSearch","props":{"query":"Test","error":"error"}}`, "failed"},
	} {
		text, actions := renderAskCards(t, `{"blocks":[`+tc.block+`]}`, nil)
		if len(actions) != 0 || !strings.Contains(text, tc.message) {
			t.Errorf("%s: %q, actions %+v", tc.block, text, actions)
		}
	}
}

func TestAskCardsThemeProposalsUseAvailablePalettes(t *testing.T) {
	text, actions := renderAskCards(t, `{"blocks":[
		{"type":"Theme","props":{"theme":"melody","accent":"sky"}},
		{"type":"Theme","props":{"theme":"vinyl","mode":"dark"}}
	]}`, nil)
	if len(actions) != 2 || actions[0].kind != "theme" || actions[0].theme != "melody-sky" || actions[1].kind != "themes" || !strings.Contains(text, "vinyl · dark") {
		t.Errorf("unexpected theme choices: %q, %+v", text, actions)
	}
}
