package askmelody

import (
	"slices"
	"strconv"
	"testing"

	"github.com/pocketbase/dbx"
)

func resolvePlaylist(t *testing.T, c *Catalog, props map[string]any, want ...string) map[string]any {
	t.Helper()
	props["title"] = "Night drive \U0001d11e"
	resolved, err := c.Selection(Block{Type: "Playlist", Props: props})
	if err != nil {
		t.Fatal(err)
	}
	if got := resolved["trackIds"].([]string); got == nil || !slices.Equal(got, want) {
		t.Errorf("%v: got tracks %v, want %v", props, got, want)
	}
	if len(want) > 0 && resolved["fallbackTrackIds"] != nil {
		t.Error("a matching selection offered an unfiltered fallback")
	}
	if props["trackIds"] != nil || props["fallbackTrackIds"] != nil {
		t.Error("track IDs leaked into the model proposal")
	}
	return resolved
}

func TestPlaylistUsesOnlyTheListenersRatingsAndPlays(t *testing.T) {
	f := newCatalogFixture(t)
	user, other := f.user(t, "listener"), f.user(t, "other")
	a := f.track(t, "A", map[string]any{"availability": "stream"})
	b := f.track(t, "B", nil)
	c := f.track(t, "C", nil)
	disliked := f.track(t, "Disliked", nil)
	missing := f.track(t, "Missing", map[string]any{"availability": "none"})
	f.create(t, "track_ratings", map[string]any{"user": user, "track": a, "value": "like"})
	f.create(t, "track_ratings", map[string]any{"user": user, "track": missing, "value": "like"})
	f.create(t, "track_ratings", map[string]any{"user": user, "track": disliked, "value": "dislike"})
	f.create(t, "track_ratings", map[string]any{"user": other, "track": b, "value": "dislike"})
	for _, play := range []struct{ user, track, date string }{
		{user, a, "2025-01-14"}, {user, b, "2024-12-01"}, {user, b, "2025-03-03"},
		{other, a, "2025-04-20"}, {other, a, "2025-04-21"}, {other, c, "2025-06-08"},
	} {
		id := f.create(t, "track_plays", map[string]any{"user": play.user, "track": play.track})
		if _, err := f.app.DB().NewQuery(`UPDATE track_plays SET created = {:date} WHERE id = {:id}`).
			Bind(dbx.Params{"id": id, "date": play.date}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.app.DB().NewQuery(`UPDATE tracks SET created = CASE id
		WHEN {:a} THEN '2025-04-04' WHEN {:c} THEN '2025-02-02' ELSE '2025-01-01' END`).
		Bind(dbx.Params{"a": a, "c": c}).Execute(); err != nil {
		t.Fatal(err)
	}
	catalog := NewCatalog(f.app, user)
	resolvePlaylist(t, catalog, map[string]any{"order": "recent", "limit": 2.0}, a, c)
	resolvePlaylist(t, catalog, map[string]any{"order": "popular", "limit": 2.0}, b, a)
	resolvePlaylist(t, catalog, map[string]any{"order": "leastPlayed", "limit": 2.0}, a, b)
	resolvePlaylist(t, catalog, map[string]any{"order": "forgotten", "limit": 2.0}, c, a)
	resolvePlaylist(t, catalog, map[string]any{"liked": true}, a)
	resolvePlaylist(t, catalog, map[string]any{"order": "popular", "liked": false}, b)
	resolved := resolvePlaylist(t, catalog, map[string]any{"order": "popular", "limit": 2.0, "liked": true, "track": "missing", "minutes": 1.0})
	if ids := resolved["fallbackTrackIds"].([]string); !slices.Equal(ids, []string{b, a}) {
		t.Errorf("unexpected unfiltered tracks: %v", ids)
	}
}

func TestMostPlayedTracksRankAllMatchesForTheListener(t *testing.T) {
	f := newCatalogFixture(t)
	user, other := f.user(t, "listener"), f.user(t, "other")
	otherAlbum := f.create(t, "albums", map[string]any{"name": "Elsewhere", "artists": []string{f.artist}})
	first := f.track(t, "First", nil)
	for i := range libraryPageSize {
		f.track(t, "Extra "+strconv.Itoa(i), nil)
	}
	top := f.track(t, "Top", nil)
	otherTrack := f.track(t, "Out of scope", map[string]any{"album": otherAlbum})
	plays := func(listener, track string, count int) {
		for range count {
			f.create(t, "track_plays", map[string]any{"user": listener, "track": track})
		}
	}
	plays(user, first, 1)
	plays(user, top, 2)
	plays(user, otherTrack, 3)
	plays(other, first, 4)
	f.create(t, "track_ratings", map[string]any{"user": user, "track": first, "value": "like"})
	props := map[string]any{"album": "homo", "order": "popular", "limit": 1.0}
	check := func(listener string, want ...string) {
		t.Helper()
		got, err := NewCatalog(f.app, listener).Selection(Block{Type: "Tracks", Props: props})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, result := range got["results"].([]musicResult) {
			ids = append(ids, result.ID)
		}
		if !slices.Equal(ids, want) || got["fallbackTrackIds"] != nil || props["results"] != nil {
			t.Fatalf("got %+v, want only %v", got, want)
		}
	}
	check(user, top)
	check(other, first)
	check("no-history")
	props["limit"] = 6.0
	check(user, top, first)
	props["liked"] = true
	props["artists"], props["genres"], props["fromYear"] = []any{"Bjork"}, []any{"Trip Hop"}, 1997.0
	check(user, first)
	props["fromYear"] = 1998.0
	check(user)
}

func TestPlaylistCombinesFiltersAndUsesAlbumYearOnlyAsFallback(t *testing.T) {
	f := newCatalogFixture(t)
	albumYear := f.track(t, "After Dark", nil)
	invalidYear := f.track(t, "Dark beyond", map[string]any{"metadata": map[string]any{"year": 9999}})
	fractionalYear := f.track(t, "Dark fragment", map[string]any{"metadata": map[string]any{"year": 1996.5}})
	trackYear := f.track(t, "After_Dark", map[string]any{"metadata": map[string]any{"year": 1999}})
	f.track(t, "Dark early", map[string]any{"metadata": map[string]any{"year": 1996}})
	f.track(t, "Dark late", map[string]any{"metadata": map[string]any{"year": 2000}})
	other := f.create(t, "artists", map[string]any{"name": "Air"})
	minus := f.create(t, "albums", map[string]any{"name": "-", "artists": []string{other}})
	f.track(t, "Dark other", map[string]any{"artists": []string{other}})
	f.track(t, "Dark unclassified", map[string]any{"genres": []string{}})
	wrongAlbum := f.track(t, "Dark elsewhere", map[string]any{"album": minus, "metadata": map[string]any{"year": 1998}})
	f.track(t, "Daybreak", nil)
	minusTitle := f.track(t, "-", nil)
	underscore := f.track(t, "_", nil)
	catalog := NewCatalog(f.app, "listener")
	want := []string{albumYear, trackYear, invalidYear, fractionalYear}
	slices.Sort(want)
	resolvePlaylist(t, catalog, map[string]any{
		"artists": []any{"Other", "BJORK"}, "genres": []any{"pop", "trip hop"}, "album": "homo", "track": "DARK",
		"fromYear": 1997.0, "toYear": 1999.0, "order": "forgotten",
	}, want...)
	resolvePlaylist(t, catalog, map[string]any{"album": "-"}, wrongAlbum)
	resolvePlaylist(t, catalog, map[string]any{"track": "-"}, minusTitle)
	resolvePlaylist(t, catalog, map[string]any{"track": "_"}, underscore)
}

func TestPlaylistShuffleMatchesUTF16RanksRegardlessOfInputOrder(t *testing.T) {
	c := &Catalog{ratings: map[string]string{}}
	for i := range 15 {
		c.tracks = append(c.tracks, catalogTrack{ID: strconv.Itoa(i)})
	}
	resolvePlaylist(t, c, map[string]any{"order": "shuffle", "limit": 5}, "10", "7", "9", "11", "4")
	slices.Reverse(c.tracks)
	resolvePlaylist(t, c, map[string]any{"limit": 5}, "10", "7", "9", "11", "4")
}

func TestPlaylistApproachesDurationWithoutExceedingCount(t *testing.T) {
	c := &Catalog{ratings: map[string]string{}, albums: catalogIndex{rows: []catalogName{}}, tracks: []catalogTrack{
		{ID: "a", Duration: 540}, {ID: "b"}, {ID: "c", Duration: 180},
		{ID: "d", Duration: 600}, {ID: "e", Duration: 130}, {ID: "f", Duration: 180},
	}}
	resolvePlaylist(t, c, map[string]any{"order": "recent", "minutes": 5}, "c", "e")
	resolvePlaylist(t, c, map[string]any{"order": "recent", "minutes": 5, "limit": 1}, "c")
	resolvePlaylist(t, c, map[string]any{"order": "recent", "minutes": 1}, "e")
	resolvePlaylist(t, c, map[string]any{"toYear": 2000})
}
