package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

type editFixture struct {
	t       *testing.T
	pb      *tests.TestApp
	handler http.Handler
	token   string
	artists *core.Collection
	albums  *core.Collection
	tracks  *core.Collection
}

func newEditFixture(t *testing.T) *editFixture {
	t.Helper()
	pb, handler := usersTestHandler(t)
	f := &editFixture{t: t, pb: pb, handler: handler}
	f.artists = f.collection("artists", &core.TextField{Name: "name", Required: true}, &core.TextField{Name: "bio"})
	f.collection("artist_ratings",
		&core.TextField{Name: "user"},
		&core.TextField{Name: "value"},
		&core.RelationField{Name: "artist", CollectionId: f.artists.Id, MaxSelect: 1, CascadeDelete: true},
	)
	f.albums = f.collection("albums",
		&core.TextField{Name: "name", Required: true},
		&core.NumberField{Name: "year"},
		&core.RelationField{Name: "artists", CollectionId: f.artists.Id, MaxSelect: 10},
	)
	f.tracks = f.collection("tracks",
		&core.TextField{Name: "title", Required: true},
		&core.RelationField{Name: "album", CollectionId: f.albums.Id, MaxSelect: 1},
		&core.RelationField{Name: "artists", CollectionId: f.artists.Id, MaxSelect: 10},
	)
	f.token = sessionLogin(t, handler, "test@example.com", "1234567890", "Firefox/1.0")
	return f
}

func (f *editFixture) collection(name string, fields ...core.Field) *core.Collection {
	f.t.Helper()
	c := core.NewBaseCollection(name)
	c.Fields.Add(fields...)
	if err := f.pb.Save(c); err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f *editFixture) record(c *core.Collection, values map[string]any) *core.Record {
	f.t.Helper()
	r := core.NewRecord(c)
	for k, v := range values {
		r.Set(k, v)
	}
	if err := f.pb.Save(r); err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *editFixture) call(method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	response := httptest.NewRecorder()
	f.handler.ServeHTTP(response, req)
	return response
}

func (f *editFixture) fresh(c *core.Collection, id string) *core.Record {
	f.t.Helper()
	r, err := f.pb.FindRecordById(c.Name, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func TestInvalidAlbumTypeDoesNotRenameTheAlbum(t *testing.T) {
	f := newEditFixture(t)
	artist := f.record(f.artists, map[string]any{"name": "Artist"})
	album := f.record(f.albums, map[string]any{"name": "Original", "artists": []string{artist.Id}})

	response := f.call(http.MethodPatch, "/api/albums", `{"ids":["`+album.Id+`"],"set":{"name":"Changed","type":"invalid"}}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", response.Code, response.Body.String())
	}
	if name := f.fresh(f.albums, album.Id).GetString("name"); name != "Original" {
		t.Fatalf("rejected edit changed the name to %q", name)
	}
}

func TestAlbumEditsPatchManyAlbumsAndNullClearsTheYear(t *testing.T) {
	f := newEditFixture(t)
	artist := f.record(f.artists, map[string]any{"name": "Artist"})
	first := f.record(f.albums, map[string]any{"name": "First", "year": 1990, "artists": []string{artist.Id}})
	second := f.record(f.albums, map[string]any{"name": "Second", "year": 1991, "artists": []string{artist.Id}})
	ids := `["` + first.Id + `","` + second.Id + `"]`

	if response := f.call(http.MethodPatch, "/api/albums", `{"ids":`+ids+`,"set":{"year":2005}}`); response.Code != http.StatusOK {
		t.Fatalf("setting the year: %d %s", response.Code, response.Body.String())
	}
	for _, album := range []*core.Record{first, second} {
		if year := f.fresh(f.albums, album.Id).GetInt("year"); year != 2005 {
			t.Fatalf("%s year = %d, want 2005", album.GetString("name"), year)
		}
	}

	if response := f.call(http.MethodPatch, "/api/albums", `{"ids":["`+first.Id+`"],"set":{"name":"Renamed"}}`); response.Code != http.StatusOK {
		t.Fatalf("renaming: %d %s", response.Code, response.Body.String())
	}
	if got := f.fresh(f.albums, first.Id); got.GetString("name") != "Renamed" || got.GetInt("year") != 2005 {
		t.Fatalf("an edit without a year gave name %q, year %d", got.GetString("name"), got.GetInt("year"))
	}
	if response := f.call(http.MethodPatch, "/api/albums", `{"ids":["`+first.Id+`"],"set":{"year":null}}`); response.Code != http.StatusOK {
		t.Fatalf("clearing the year: %d %s", response.Code, response.Body.String())
	}
	if year := f.fresh(f.albums, first.Id).GetInt("year"); year != 0 {
		t.Fatalf("year after null = %d, want cleared", year)
	}
}

func TestAlbumEditNameConflictAnswers409WithTheAlbumInTheWay(t *testing.T) {
	f := newEditFixture(t)
	artist := f.record(f.artists, map[string]any{"name": "Artist"})
	taken := f.record(f.albums, map[string]any{"name": "Taken", "artists": []string{artist.Id}})
	mine := f.record(f.albums, map[string]any{"name": "Mine", "artists": []string{artist.Id}})

	response := f.call(http.MethodPatch, "/api/albums", `{"ids":["`+mine.Id+`"],"set":{"name":"Taken"}}`)
	assertConflict(t, response, "album_exists", taken.Id)
	if name := f.fresh(f.albums, mine.Id).GetString("name"); name != "Mine" {
		t.Fatalf("a conflicting edit renamed the album to %q", name)
	}
}

func TestArtistRenameOntoAnotherAnswers409WithThatArtist(t *testing.T) {
	f := newEditFixture(t)
	taken := f.record(f.artists, map[string]any{"name": "Taken"})
	mine := f.record(f.artists, map[string]any{"name": "Mine"})

	response := f.call(http.MethodPatch, "/api/artists/"+mine.Id, `{"name":"Taken"}`)
	assertConflict(t, response, "artist_exists", taken.Id)
	if name := f.fresh(f.artists, mine.Id).GetString("name"); name != "Mine" {
		t.Fatalf("a conflicting rename changed the artist to %q", name)
	}

	if response := f.call(http.MethodPatch, "/api/artists/"+mine.Id, `{"bio":"Wrote songs."}`); response.Code != http.StatusOK {
		t.Fatalf("bio only: %d %s", response.Code, response.Body.String())
	}
	if got := f.fresh(f.artists, mine.Id); got.GetString("bio") != "Wrote songs." || got.GetString("name") != "Mine" {
		t.Fatalf("name %q, bio %q", got.GetString("name"), got.GetString("bio"))
	}
	if response := f.call(http.MethodPatch, "/api/artists/"+mine.Id, `{}`); response.Code != http.StatusBadRequest {
		t.Fatalf("an empty edit: %d", response.Code)
	}
	if response := f.call(http.MethodPatch, "/api/artists/nosuchartist", `{"name":"Anyone"}`); response.Code != http.StatusNotFound {
		t.Fatalf("an unknown artist: %d", response.Code)
	}
}

func TestMergingArtistsOverHTTP(t *testing.T) {
	f := newEditFixture(t)
	from := f.record(f.artists, map[string]any{"name": "From"})
	into := f.record(f.artists, map[string]any{"name": "Into"})
	album := f.record(f.albums, map[string]any{"name": "Album", "artists": []string{from.Id}})

	if response := f.call(http.MethodPost, "/api/artists/"+from.Id+"/merge", `{"into":"`+from.Id+`"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("merging into itself: %d", response.Code)
	}
	if response := f.call(http.MethodPost, "/api/artists/"+from.Id+"/merge", `{}`); response.Code != http.StatusBadRequest {
		t.Fatalf("merging into nothing: %d", response.Code)
	}
	if response := f.call(http.MethodPost, "/api/artists/"+from.Id+"/merge", `{"into":"`+into.Id+`"}`); response.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", response.Code, response.Body.String())
	}
	if credits := f.fresh(f.albums, album.Id).GetStringSlice("artists"); len(credits) != 1 || credits[0] != into.Id {
		t.Fatalf("credits after the merge = %v", credits)
	}
	if _, err := f.pb.FindRecordById("artists", from.Id); err == nil {
		t.Fatal("the merged artist is still there")
	}
}

func TestTrackEditRefusesAnEmptyTitleAndAnUnknownTrack(t *testing.T) {
	f := newEditFixture(t)
	artist := f.record(f.artists, map[string]any{"name": "Artist"})
	album := f.record(f.albums, map[string]any{"name": "Album", "artists": []string{artist.Id}})
	track := f.record(f.tracks, map[string]any{"title": "Song", "album": album.Id, "artists": []string{artist.Id}})

	if response := f.call(http.MethodPatch, "/api/tracks", `{"ids":["`+track.Id+`"],"set":{"title":" "}}`); response.Code != http.StatusBadRequest {
		t.Fatalf("empty title: %d %s", response.Code, response.Body.String())
	}
	if response := f.call(http.MethodPatch, "/api/tracks", `{"ids":["nosuchtrack"],"set":{"title":"Other"}}`); response.Code != http.StatusNotFound {
		t.Fatalf("unknown track: %d %s", response.Code, response.Body.String())
	}
	if response := f.call(http.MethodPatch, "/api/tracks", `{"ids":[],"set":{"title":"Other"}}`); response.Code != http.StatusBadRequest {
		t.Fatalf("no tracks: %d", response.Code)
	}
	if title := f.fresh(f.tracks, track.Id).GetString("title"); title != "Song" {
		t.Fatalf("a refused edit changed the title to %q", title)
	}
}

func TestTrackEditAnswersWithTheRemovedAlbums(t *testing.T) {
	f := newEditFixture(t)
	artist := f.record(f.artists, map[string]any{"name": "Artist"})
	from := f.record(f.albums, map[string]any{"name": "From", "artists": []string{artist.Id}})
	into := f.record(f.albums, map[string]any{"name": "Into", "artists": []string{artist.Id}})
	track := f.record(f.tracks, map[string]any{"title": "Song", "album": from.Id, "artists": []string{artist.Id}})

	response := f.call(http.MethodPatch, "/api/tracks", `{"ids":["`+track.Id+`"],"set":{"album":{"albumId":"`+into.Id+`"}}}`)
	if response.Code != http.StatusOK {
		t.Fatalf("move: %d %s", response.Code, response.Body.String())
	}
	var body struct {
		Success         bool     `json:"success"`
		AlbumID         string   `json:"albumId"`
		RemovedAlbumIDs []string `json:"removedAlbumIds"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Success || body.AlbumID != into.Id || len(body.RemovedAlbumIDs) != 1 || body.RemovedAlbumIDs[0] != from.Id {
		t.Fatalf("response = %+v, want album %s and %s removed", body, into.Id, from.Id)
	}

	response = f.call(http.MethodPatch, "/api/tracks", `{"ids":["`+track.Id+`"],"set":{"title":"Renamed"}}`)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "albumId") || !strings.Contains(response.Body.String(), `"removedAlbumIds":[]`) {
		t.Fatalf("title only: %d %s", response.Code, response.Body.String())
	}
}

func TestTheOldEditRoutesAreGone(t *testing.T) {
	f := newEditFixture(t)
	for _, route := range []struct{ method, path string }{
		{http.MethodPatch, "/api/albums/someid"},
		{http.MethodPost, "/api/tracks/move"},
	} {
		response := f.call(route.method, route.path, `{}`)
		if response.Code != http.StatusNotFound && response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s still answers %d", route.method, route.path, response.Code)
		}
	}
}

func assertConflict(t *testing.T, response *httptest.ResponseRecorder, code, id string) {
	t.Helper()
	if response.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", response.Code, response.Body.String())
	}
	var body struct {
		Message    string `json:"message"`
		Code       string `json:"code"`
		ConflictID string `json:"conflictId"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != code || body.ConflictID != id || body.Message == "" {
		t.Fatalf("conflict body = %+v, want code %s and conflictId %s", body, code, id)
	}
}
