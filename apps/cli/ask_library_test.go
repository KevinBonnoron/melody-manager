package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func libraryChoices(t *testing.T, p askProps, library *Library, targets askTargets, playlists ...askPlaylist) []askAction {
	t.Helper()
	var lines askCardLines
	lines.libraryAction(&p, library, targets, playlists)
	var choices []askAction
	for _, line := range lines {
		choices = append(choices, line.actions...)
	}
	return choices
}

func TestAskLibraryMatchesCreditsAndCurrent(t *testing.T) {
	lib := &Library{
		artistNames: map[string]string{"a": "Léa", "b": "Ben"},
		Albums:      []LibraryAlbum{{Album: album{ID: "ab", Name: "Live", Artists: []string{"a", "b"}}}},
		Tracks: []libraryTrack{
			{track: track{ID: "one", Title: "Été", Artists: []string{"a"}}, artist: "Léa"},
			{track: track{ID: "two", Title: "Ete", Artists: []string{"b"}}, artist: "Ben"},
			{track: track{ID: "three", Album: "ab", Title: "Autumn"}},
		},
	}
	p := askProps{Action: "like", Target: askTarget{Kind: "track", Name: " ETE "}}
	both := libraryChoices(t, p, lib, askTargets{})
	if len(both) != 2 || both[0].target != "one" || both[1].target != "two" || both[0].label == both[1].label {
		t.Fatalf("ambiguous name was not disambiguated: %+v", both)
	}
	p.Target.Artist = "Lea"
	if got := libraryChoices(t, p, lib, askTargets{}); len(got) != 1 || got[0].target != "one" {
		t.Fatalf("artist credit = %+v", got)
	}
	p.Target = askTarget{Kind: "artist", Current: true}
	current := askTargets{current: "three", selected: "two"}
	if got := libraryChoices(t, p, lib, current); len(got) != 2 || got[0].target != "a" || got[1].target != "b" {
		t.Fatalf("album credits = %+v", got)
	}
	p.Action, p.Target.Kind = "edit", "track"
	if got := libraryChoices(t, p, lib, current); len(got) != 1 || got[0].kind != "browser" || got[0].target != "/albums/ab" {
		t.Fatalf("track editor route = %+v", got)
	}
	if got := libraryChoices(t, p, lib, askTargets{selected: "two"}); len(got) != 0 {
		t.Fatalf("selection substituted for missing current track: %+v", got)
	}
}

func TestAskLibraryPlaylistSourcesAndOwnership(t *testing.T) {
	lib := &Library{Tracks: []libraryTrack{
		{track: track{ID: "one"}}, {track: track{ID: "two", Availability: "none"}},
		{track: track{ID: "three"}}, {track: track{ID: "four"}},
	}}
	playlist := askPlaylist{ID: "mix", Type: "smart", Name: "liked-tracks", Owner: "me", Tracks: []string{"missing", "four", "three", "two", "one"}}
	targets := askTargets{
		current: "one",
		shared:  sharedState{Track: "one", List: []string{"four", "one"}, Order: []int{1, 0}},
		ratings: map[string]trackRating{"three": {Value: "dislike"}},
	}
	p := askProps{Action: "shuffle", Target: askTarget{Kind: "playlist", Name: "Liked Tracks"}}
	got := libraryChoices(t, p, lib, targets, playlist)
	if len(got) != 1 || !slices.Equal(got[0].tracks, []string{"four", "one"}) {
		t.Fatalf("playable tracks = %+v", got)
	}
	p.Action = "playNext"
	if got = libraryChoices(t, p, lib, targets, playlist); len(got) != 1 || !slices.Equal(got[0].tracks, []string{"four"}) {
		t.Fatalf("queue included current track: %+v", got)
	}
	targets.shared.List, targets.shared.Order = []string{"four"}, []int{0}
	if got = libraryChoices(t, p, lib, targets, playlist); len(got) != 1 || !slices.Equal(got[0].tracks, []string{"four", "one"}) {
		t.Fatalf("queue excluded the track still playing outside the list: %+v", got)
	}
	p.Action = "like"
	if got = libraryChoices(t, p, lib, targets, playlist); len(got) != 0 {
		t.Fatalf("smart playlist rating offered: %+v", got)
	}
	p.Action, p.Playlist = "addToPlaylist", "Road"
	dest := askPlaylist{ID: "dest", Name: "Road", Owner: "me", Type: "manual", Tracks: []string{"three"}}
	if got = libraryChoices(t, p, lib, targets, playlist, dest); len(got) != 1 || !slices.Equal(got[0].tracks, []string{"four", "two", "one"}) {
		t.Fatalf("playlist copy should skip existing tracks but include unavailable ones: %+v", got)
	}
	dest.Origin = "external"
	if got = libraryChoices(t, p, lib, targets, playlist, dest); len(got) != 0 {
		t.Fatalf("offered to edit an imported playlist: %+v", got)
	}
}

func askLibraryClient(t *testing.T, serve http.HandlerFunc) *client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer session" {
			t.Error("missing user authentication")
		}
		serve(w, r)
	}))
	t.Cleanup(server.Close)
	c := newClient(&Session{Server: server.URL, Token: "session"})
	c.userID = "me"
	return c
}

func TestAskLibraryMovePreservesOtherTracksAndRefusesStaleOrder(t *testing.T) {
	lib := &Library{Tracks: []libraryTrack{{track: track{ID: "a", Title: "Song"}}}}
	p := askProps{Action: "moveInPlaylist", Playlist: "Road", Target: askTarget{Kind: "track", Name: "Song"}, Position: 3}
	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprint("stale=", stale), func(t *testing.T) {
			var writes atomic.Int32
			c := askLibraryClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/collections/playlists/records":
					io.WriteString(w, `{"items":[{"id":"other","name":"Road","owner":"someone","type":"manual","tracks":["a","b","c"]},{"id":"mine","name":"Road","owner":"me","type":"manual","tracks":["a","b","c"]}]}`)
				case "PUT /api/playlists/mine/tracks/a":
					var body struct {
						Position       int
						ExpectedTracks []string
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Position != 3 || !slices.Equal(body.ExpectedTracks, []string{"a", "b", "c"}) {
						t.Errorf("unexpected move %+v: %v", body, err)
					}
					if stale {
						w.WriteHeader(http.StatusConflict)
						io.WriteString(w, `{"message":"The playlist changed. Ask again before moving the track."}`)
						return
					}
					writes.Add(1)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
			})
			rows, err := c.askPlaylists(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			choices := libraryChoices(t, p, lib, askTargets{}, rows...)
			if len(choices) != 1 {
				t.Fatalf("expected only own playlist, got %+v", choices)
			}
			_, err = c.applyAskLibrary(t.Context(), choices[0])
			if n := writes.Load(); stale && (err == nil || !strings.Contains(err.Error(), "playlist changed") || n != 0) || !stale && (err != nil || n != 1) {
				t.Fatalf("writes = %d, err = %v", n, err)
			}
		})
	}
}

func TestAskLibraryConfirmedRequests(t *testing.T) {
	lib := &Library{
		artistNames: map[string]string{"one": "First", "two": "Second"},
		Tracks:      []libraryTrack{{track: track{ID: "song", Title: "Song", Artists: []string{"one"}}}},
	}
	artist := askTarget{Kind: "artist", Name: "First"}
	for _, tc := range []struct {
		p          askProps
		path, body string
	}{
		{askProps{Action: "play", Target: artist}, "/api/player/play", `{"tracks":["song"],"shuffle":false}`},
		{askProps{Action: "shuffle", Target: artist}, "/api/player/play", `{"tracks":["song"],"shuffle":true}`},
		{askProps{Action: "playNext", Target: artist}, "/api/player/add", `{"tracks":["song"],"at":"next"}`},
		{askProps{Action: "addToQueue", Target: artist}, "/api/player/add", `{"tracks":["song"],"at":"end"}`},
		{askProps{Action: "createPlaylist", Target: artist, Name: "Mix"}, "/api/playlists", `{"name":"Mix","trackIds":["song"]}`},
		{askProps{Action: "fetchArtwork", Target: artist}, "/api/artwork/missing", `{"artists":["one"]}`},
		{askProps{Action: "merge", Target: artist, Other: askTarget{Kind: "artist", Name: "Second"}}, "/api/artists/one/merge", `{"into":"two"}`},
	} {
		t.Run(tc.p.Action, func(t *testing.T) {
			var called atomic.Bool
			c := askLibraryClient(t, func(w http.ResponseWriter, r *http.Request) {
				called.Store(true)
				var body, want any
				if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
					t.Error(err)
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != "POST" || r.URL.Path != tc.path || !reflect.DeepEqual(body, want) {
					t.Errorf("unexpected request %s %s: %v (%v)", r.Method, r.URL, body, err)
				}
			})
			choices := libraryChoices(t, tc.p, lib, askTargets{})
			if len(choices) == 0 {
				t.Fatal("no action proposed")
			}
			if tc.p.Action == "merge" && (len(choices) != 2 || !strings.Contains(choices[0].label, "keep artist “Second”") || choices[1].target != "two") {
				t.Fatalf("unclear merge direction: %+v", choices)
			}
			choices[0].proposal.library.deviceID = "cli"
			choices[0].proposal.library.alone = true
			if _, err := c.applyAskLibrary(t.Context(), choices[0]); err != nil || !called.Load() {
				t.Fatalf("request sent = %v, err = %v", called.Load(), err)
			}
		})
	}
}

func TestAskLibraryRatingUsesExistingRecordAndRejectsUnsafeIDs(t *testing.T) {
	lib := &Library{Albums: []LibraryAlbum{{Album: album{ID: "album1", Name: "Live"}}}}
	p := askProps{Action: "dislike", Target: askTarget{Kind: "album", Name: "Live"}}
	var updated atomic.Bool
	c := askLibraryClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/collections/album_ratings/records":
			filter := r.URL.Query().Get("filter")
			if !strings.Contains(filter, `album = "album1"`) || !strings.Contains(filter, `user = "me"`) {
				t.Errorf("wrong rating filter: %s", filter)
			}
			io.WriteString(w, `{"items":[{"id":"rating","value":"like"}]}`)
		case "PATCH /api/collections/album_ratings/records/rating":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["value"] != "dislike" {
				t.Errorf("rating body = %v, err = %v", body, err)
			}
			updated.Store(true)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
	})
	a := libraryChoices(t, p, lib, askTargets{})[0]
	if _, err := c.applyAskLibrary(t.Context(), a); err != nil || !updated.Load() {
		t.Fatalf("rating updated = %v, err = %v", updated.Load(), err)
	}
	a.command, a.target = "delete", "../users"
	if _, err := c.applyAskLibrary(t.Context(), a); !errors.Is(err, errAskLibraryAction) {
		t.Fatalf("unsafe record path: %v", err)
	}
	a.target, a.proposal.library.kind = "album1", "user"
	if _, err := c.applyAskLibrary(t.Context(), a); !errors.Is(err, errAskLibraryAction) {
		t.Fatalf("unsafe collection: %v", err)
	}
}

func TestAskLibraryShareUsesANewPublicLink(t *testing.T) {
	var created atomic.Value
	c := askLibraryClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != "POST" || r.URL.Path != "/api/collections/share_links/records" || body["createdBy"] != "me" || body["track"] != "song" {
			t.Errorf("invalid share: %s %s %v (%v)", r.Method, r.URL, body, err)
		}
		created.Store(body["token"])
	})
	lib := &Library{Tracks: []libraryTrack{{track: track{ID: "song", Title: "Song"}}}}
	p := askProps{Action: "share", Target: askTarget{Kind: "track", Name: "Song"}}
	a := libraryChoices(t, p, lib, askTargets{})[0]
	if !strings.Contains(a.label, "public") || !strings.Contains(a.label, "no expiration") {
		t.Fatalf("undisclosed public access: %s", a.label)
	}
	link, err := c.applyAskLibrary(t.Context(), a)
	token, _ := created.Load().(string)
	if err != nil || token == "" || token == c.token || link != c.server+"/api/share/stream/"+token {
		t.Fatalf("invalid share link: %q, err = %v", link, err)
	}
}
