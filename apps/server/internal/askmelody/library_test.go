package askmelody

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func searchCatalog(t *testing.T, c *Catalog, search map[string]any) LibraryResult {
	t.Helper()
	result, err := c.Search(search)
	if err != nil {
		t.Fatal(err)
	}
	if result.Tracks == nil {
		t.Fatal("an empty result must serialize as an array")
	}
	return result
}

func TestLibrarySharesOnlySafePlayableMetadataRegardlessOfRatings(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t, "listener")
	f.track(t, "Missing", map[string]any{"availability": "none"})
	id := f.track(t, "Jóga", map[string]any{
		"availability": "stream", "source": "private", "origin": "https://private.example",
		"metadata": map[string]any{"year": 1998, "spotifyId": "private"},
	})
	f.create(t, "track_ratings", map[string]any{"user": user, "track": id, "value": "dislike"})
	f.track(t, "Bachelorette", map[string]any{"metadata": map[string]any{"year": 9999}})
	artist := f.create(t, "artists", map[string]any{"name": "file:///home/private"})
	album := f.create(t, "albums", map[string]any{"name": "../private/music", "artists": []string{artist}})
	genre := f.create(t, "genres", map[string]any{"name": "www.private.example"})
	f.track(t, "Safe", map[string]any{
		"artists": []string{artist, f.artist}, "genres": []string{genre, f.genre}, "album": album,
		"metadata": map[string]any{"year": 1997.5},
	})
	for _, title := range []string{"/home/private/song.flac", `C:\private\song.mp3`, "https://host.example/secret", "private.example", "Spotify:private"} {
		f.track(t, title, nil)
	}
	catalog := NewCatalog(f.app, user)
	result := searchCatalog(t, catalog, map[string]any{})
	want := []LibraryTrack{
		{Title: "Jóga", Artists: "Björk", Album: "Homogenic", Genres: "Trip-Hop", Year: 1998},
		{Title: "Bachelorette", Artists: "Björk", Album: "Homogenic", Genres: "Trip-Hop", Year: 1997},
		{Title: "Safe", Artists: "Björk", Genres: "Trip-Hop"},
	}
	if result.Total != len(want) || !slices.Equal(result.Tracks, want) {
		t.Fatalf("unexpected metadata: %+v", result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{user, id, "private", "dislike", "spotifyId", "origin", "source"} {
		if strings.Contains(string(encoded), private) {
			t.Errorf("unexpected %q in library result: %s", private, encoded)
		}
	}
	for _, key := range []string{"query", "artist", "album", "genre"} {
		if got := searchCatalog(t, catalog, map[string]any{key: "private"}); got.Total != 0 {
			t.Errorf("%s matched a private label: %+v", key, got)
		}
	}
}

func TestLibrarySearchPreservesMusicPunctuation(t *testing.T) {
	c := &Catalog{
		artists: catalogIndex{rows: []catalogName{{ID: "artist", Name: "AC/DC"}}},
		albums:  catalogIndex{rows: []catalogName{{ID: "album", Name: "Mr.Big"}}},
		genres:  catalogIndex{rows: []catalogName{{ID: "genre", Name: "R&B/Soul"}}},
		tracks: []catalogTrack{
			{Title: "Hot/Cold", Artists: []string{"artist"}, Album: "album", Genres: []string{"genre"}},
			{Title: "Yin/Yang"}, {Title: "Dr.Dre"}, {Title: "Pt.II"}, {Title: "!!!"},
		},
	}
	want := []LibraryTrack{
		{Title: "Hot/Cold", Artists: "AC/DC", Album: "Mr.Big", Genres: "R&B/Soul"},
		{Title: "Yin/Yang"}, {Title: "Dr.Dre"}, {Title: "Pt.II"}, {Title: "!!!"},
	}
	if got := searchCatalog(t, c, map[string]any{}); got.Total != len(want) || !slices.Equal(got.Tracks, want) {
		t.Errorf("unexpected metadata: %+v", got)
	}
	for _, search := range []map[string]any{
		{"artist": "ac/dc"}, {"album": "mr.big"}, {"genre": "r&b/soul"}, {"query": "hot/cold ac/dc"},
	} {
		if got := searchCatalog(t, c, search); got.Total != 1 || !slices.Equal(got.Tracks, want[:1]) {
			t.Errorf("%v: unexpected matches: %+v", search, got)
		}
	}
	for _, track := range want[1:] {
		if got := searchCatalog(t, c, map[string]any{"query": track.Title}); got.Total != 1 || !slices.Equal(got.Tracks, []LibraryTrack{track}) {
			t.Errorf("%q: unexpected matches: %+v", track.Title, got)
		}
	}
}

func TestLibraryRejectsPathsFilenamesAndLinks(t *testing.T) {
	for _, value := range []string{
		"/private", "  ./private  ", "../private", "~/private", "private/music", "A/B/C",
		"Music/Private.flac", "private.MP3", "Mr.Flac", `\\host\private`, `C:\private`, "C:/Private", "C:private",
		"private.example", "www.private", "Mr.Com", "127.0.0.1", "listen at private.example",
		"https://private", "ftp://private", "file:///private", "mailto:private", "data:private",
		"spotify:track:private", "custom+music:private", "urn:private", "link: https://private",
	} {
		if got := libraryLabel(value); got != "" {
			t.Errorf("shared %q as %q", value, got)
		}
	}
}

func TestLibrarySearchCountsEveryMatchAndPagesInCatalogOrder(t *testing.T) {
	c := &Catalog{
		artists: catalogIndex{rows: []catalogName{{ID: "artist", Name: "Björk"}}},
		albums:  catalogIndex{rows: []catalogName{{ID: "album", Name: "Homogenic", Year: 1997}, {ID: "minus", Name: "_"}}},
		genres:  catalogIndex{rows: []catalogName{{ID: "genre", Name: "Trip-Hop"}}},
	}
	for i := range 80 {
		c.tracks = append(c.tracks, catalogTrack{Title: fmt.Sprintf("Song %d", i)})
	}
	c.tracks = append(c.tracks,
		catalogTrack{Title: "Jóga", Artists: []string{"artist"}, Album: "album", Genres: []string{"genre"}},
		catalogTrack{Title: "-", Album: "minus"},
	)
	for _, search := range []map[string]any{
		{"query": "JOGA bjork homo trip_hop 1997"}, {"artist": "bjork"}, {"album": "Homogenic"},
		{"genre": "trip hop"}, {"fromYear": 1997.0, "toYear": 1997.0},
	} {
		got := searchCatalog(t, c, search)
		if got.Total != 1 || len(got.Tracks) != 1 || got.Tracks[0].Title != "Jóga" {
			t.Errorf("%v: unexpected matches: %+v", search, got)
		}
	}
	for _, search := range []map[string]any{{"query": "-"}, {"album": "_"}} {
		if got := searchCatalog(t, c, search); got.Total != 1 || got.Tracks[0].Title != "-" {
			t.Errorf("%v: unexpected matches: %+v", search, got)
		}
	}
	if got := searchCatalog(t, c, map[string]any{"artist": "bjork", "fromYear": 2000}); got.Total != 0 {
		t.Errorf("filters did not combine: %+v", got)
	}
	first := searchCatalog(t, c, map[string]any{"query": "song"})
	if first.Total != 80 || len(first.Tracks) != 12 || first.Tracks[0].Title != "Song 0" {
		t.Errorf("unexpected first page: %+v", first)
	}
	last := searchCatalog(t, c, map[string]any{"query": "song", "offset": 78.0})
	if last.Total != 80 || !slices.Equal(last.Tracks, []LibraryTrack{{Title: "Song 78"}, {Title: "Song 79"}}) {
		t.Errorf("unexpected last page: %+v", last)
	}
	if got := searchCatalog(t, c, map[string]any{"query": "song", "offset": 80}); got.Total != 80 || len(got.Tracks) != 0 {
		t.Errorf("unexpected results beyond the last page: %+v", got)
	}
}

func TestLibraryBoundsJoinedLabelsByCodePoint(t *testing.T) {
	const symbol = "\U0001d11e"
	long := strings.Repeat(symbol, 200)
	bounded := strings.Repeat(symbol, 160)
	c := &Catalog{
		artists: catalogIndex{rows: []catalogName{{ID: "artist", Name: "Björk"}, {ID: "guest", Name: long}, {ID: "rock", Name: "AC/DC"}}},
		albums:  catalogIndex{rows: []catalogName{{ID: "album", Name: long}}},
		genres:  catalogIndex{rows: []catalogName{{ID: "genre", Name: long}}},
		tracks: []catalogTrack{
			{Title: "  "}, {Title: long, Artists: []string{"artist", "guest"}, Album: "album", Genres: []string{"genre"}},
			{Title: "Unknown", Artists: []string{"missing"}, Album: "missing", Year: 1997.5},
			{Title: "Duet", Artists: []string{"rock", "guest"}},
		},
	}
	got := searchCatalog(t, c, map[string]any{})
	want := []LibraryTrack{
		{Title: bounded, Artists: "Björk, " + strings.Repeat(symbol, 153), Album: bounded, Genres: bounded},
		{Title: "Unknown"},
		{Title: "Duet", Artists: "AC/DC, " + strings.Repeat(symbol, 153)},
	}
	if !slices.Equal(got.Tracks, want) {
		t.Errorf("unexpected labels: %+v", got.Tracks)
	}
}
