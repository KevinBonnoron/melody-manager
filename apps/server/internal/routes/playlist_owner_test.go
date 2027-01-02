package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

func TestPlaylistOwnerControlsWritesAndVisibility(t *testing.T) {
	pb, handler := usersTestHandler(t)
	users, err := pb.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	tracks := core.NewBaseCollection("tracks")
	tracks.Fields.Add(&core.TextField{Name: "title"})
	if err := pb.Save(tracks); err != nil {
		t.Fatal(err)
	}
	playlists := core.NewBaseCollection("playlists")
	playlists.Fields.Add(
		&core.TextField{Name: "name", Required: true},
		&core.TextField{Name: "description"},
		&core.TextField{Name: "type"},
		&core.TextField{Name: "origin"},
		&core.RelationField{Name: "owner", CollectionId: users.Id, MaxSelect: 1, CascadeDelete: true},
		&core.RelationField{Name: "tracks", CollectionId: tracks.Id, MaxSelect: 999},
	)
	if err := pb.Save(playlists); err != nil {
		t.Fatal(err)
	}
	ratings := core.NewBaseCollection("playlist_ratings")
	ratings.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, MaxSelect: 1, Required: true},
		&core.RelationField{Name: "playlist", CollectionId: playlists.Id, MaxSelect: 1, Required: true, CascadeDelete: true},
		&core.SelectField{Name: "value", Values: []string{"like", "dislike"}, MaxSelect: 1, Required: true},
	)
	ratings.ListRule = types.Pointer("user = @request.auth.id")
	ratings.ViewRule = types.Pointer("user = @request.auth.id")
	ratings.UpdateRule = types.Pointer("user = @request.auth.id && @request.body.playlist:changed = false && @request.body.user:changed = false")
	ratings.DeleteRule = types.Pointer("user = @request.auth.id")
	ratings.CreateRule = types.Pointer(`@request.auth.id != "" && user = @request.auth.id && (playlist.origin != "" || playlist.owner = @request.auth.id)`)
	if err := pb.Save(ratings); err != nil {
		t.Fatal(err)
	}
	playlists.ListRule = types.Pointer(`@request.auth.id != "" && (origin != "" || owner = @request.auth.id)`)
	playlists.ViewRule = types.Pointer(*playlists.ListRule)
	if err := pb.Save(playlists); err != nil {
		t.Fatal(err)
	}
	create := func(collection string, values map[string]any) *core.Record {
		t.Helper()
		col, err := pb.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		r := core.NewRecord(col)
		for key, value := range values {
			r.Set(key, value)
		}
		if err := pb.Save(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	alice := create("users", map[string]any{"email": "alice@example.com", "password": "1234567890", "passwordConfirm": "1234567890", "role": "user"})
	bob := create("users", map[string]any{"email": "bob@example.com", "password": "1234567890", "passwordConfirm": "1234567890", "role": "user"})
	track := create("tracks", map[string]any{"title": "Song"})
	aliceToken := sessionLogin(t, handler, alice.Email(), "1234567890", "Firefox/1.0")
	bobToken := sessionLogin(t, handler, bob.Email(), "1234567890", "Firefox/1.0")
	request := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, response.Code, status, response.Body.String())
		}
		return response
	}
	created := request(http.MethodPost, "/api/playlists", aliceToken, `{"name":"Alice private mix","trackIds":["`+track.Id+`"]}`, http.StatusCreated)
	var playlist struct {
		ID    string `json:"id"`
		Owner string `json:"owner"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &playlist); err != nil {
		t.Fatal(err)
	}
	if playlist.Owner != alice.Id {
		t.Fatalf("created playlist owner = %q, want %q", playlist.Owner, alice.Id)
	}
	path := "/api/playlists/" + playlist.ID
	request(http.MethodGet, path, bobToken, "", http.StatusNotFound)
	request(http.MethodGet, "/api/collections/playlists/records/"+playlist.ID, bobToken, "", http.StatusNotFound)
	listed := request(http.MethodGet, "/api/collections/playlists/records", bobToken, "", http.StatusOK)
	if strings.Contains(listed.Body.String(), playlist.ID) {
		t.Fatal("unrelated user can discover Alice's playlist")
	}
	// PocketBase reports an unsatisfied create rule as 400, not 403.
	request(http.MethodPost, "/api/collections/playlist_ratings/records", bobToken, `{"user":"`+bob.Id+`","playlist":"`+playlist.ID+`","value":"like"}`, http.StatusBadRequest)
	bobsPlaylist := create("playlists", map[string]any{"name": "Bob's mix", "owner": bob.Id, "type": "manual"})
	ownLikeResponse := request(http.MethodPost, "/api/collections/playlist_ratings/records", bobToken, `{"user":"`+bob.Id+`","playlist":"`+bobsPlaylist.Id+`","value":"like"}`, http.StatusOK)
	var ownLike struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(ownLikeResponse.Body.Bytes(), &ownLike); err != nil {
		t.Fatal(err)
	}
	ratingPath := "/api/collections/playlist_ratings/records/" + ownLike.ID
	request(http.MethodPatch, ratingPath, bobToken, `{"playlist":"`+playlist.ID+`"}`, http.StatusNotFound)
	request(http.MethodPatch, ratingPath, bobToken, `{"user":"`+alice.Id+`"}`, http.StatusNotFound)
	unchangedLike, err := pb.FindRecordById("playlist_ratings", ownLike.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchangedLike.GetString("playlist") != bobsPlaylist.Id || unchangedLike.GetString("user") != bob.Id || unchangedLike.GetString("value") != "like" {
		t.Fatal("refused relation changes modified Bob's rating")
	}
	// A like left over from before owners existed grants nothing on a playlist made in the app.
	legacy := create("playlist_ratings", map[string]any{"user": bob.Id, "playlist": playlist.ID, "value": "like"})
	request(http.MethodGet, path, bobToken, "", http.StatusNotFound)
	request(http.MethodGet, "/api/collections/playlists/records/"+playlist.ID, bobToken, "", http.StatusNotFound)
	if listed := request(http.MethodGet, "/api/playlists", bobToken, "", http.StatusOK); strings.Contains(listed.Body.String(), playlist.ID) {
		t.Fatal("a legacy like lists Alice's playlist in Bob's library")
	}

	// Refused as missing, the same answer as for an id that does not exist, so a mutation
	// does not reveal what reading hides.
	for _, mutation := range []struct{ method, suffix, body string }{
		{http.MethodPut, "", `{"name":"Stolen","tracks":[]}`},
		{http.MethodPut, "/tracks/" + track.Id, `{"position":1,"expectedTracks":[]}`},
		{http.MethodDelete, "", ""},
		{http.MethodPost, "/tracks", `{"trackIds":["` + track.Id + `"]}`},
		{http.MethodDelete, "/tracks/" + track.Id, ""},
		{http.MethodPut, "/cover", ""},
	} {
		request(mutation.method, path+mutation.suffix, bobToken, mutation.body, http.StatusNotFound)
		request(mutation.method, "/api/playlists/doesnotexist000"+mutation.suffix, bobToken, mutation.body, http.StatusNotFound)
	}
	fresh, err := pb.FindRecordById("playlists", playlist.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.GetString("name") != "Alice private mix" || !reflect.DeepEqual(fresh.GetStringSlice("tracks"), []string{track.Id}) {
		t.Fatal("refused mutations changed Alice's playlist")
	}
	// The legacy liker can still take the like back.
	request(http.MethodPatch, "/api/collections/playlist_ratings/records/"+legacy.Id, bobToken, `{"value":"dislike"}`, http.StatusOK)
	request(http.MethodDelete, "/api/collections/playlist_ratings/records/"+legacy.Id, bobToken, "", http.StatusNoContent)

	// An imported playlist mirrors its source: every account reads it and can put it in their
	// library, and nobody can change it.
	imported := create("playlists", map[string]any{"name": "From YouTube", "type": "manual", "origin": "https://www.youtube.com/playlist?list=PL1", "tracks": []string{track.Id}})
	importedPath := "/api/playlists/" + imported.Id
	request(http.MethodGet, importedPath, bobToken, "", http.StatusOK)
	request(http.MethodGet, "/api/collections/playlists/records/"+imported.Id, bobToken, "", http.StatusOK)
	request(http.MethodPost, "/api/collections/playlist_ratings/records", bobToken, `{"user":"`+bob.Id+`","playlist":"`+imported.Id+`","value":"like"}`, http.StatusOK)
	if listed := request(http.MethodGet, "/api/playlists", bobToken, "", http.StatusOK); !strings.Contains(listed.Body.String(), imported.Id) {
		t.Fatal("a liked imported playlist is missing from Bob's library")
	}
	for _, token := range []string{aliceToken, bobToken} {
		for _, mutation := range []struct{ method, suffix, body string }{
			{http.MethodPut, "", `{"name":"Renamed"}`},
			{http.MethodPut, "/tracks/" + track.Id, `{"position":1,"expectedTracks":[]}`},
			{http.MethodDelete, "", ""},
			{http.MethodPost, "/tracks", `{"trackIds":["` + track.Id + `"]}`},
			{http.MethodDelete, "/tracks/" + track.Id, ""},
			{http.MethodPut, "/cover", ""},
		} {
			request(mutation.method, importedPath+mutation.suffix, token, mutation.body, http.StatusForbidden)
		}
	}

	// Ownership still grants access after the creator removes their automatic like.
	likes, err := pb.FindAllRecords("playlist_ratings")
	if err != nil {
		t.Fatal(err)
	}
	for _, like := range likes {
		if err := pb.Delete(like); err != nil {
			t.Fatal(err)
		}
	}
	request(http.MethodGet, path, aliceToken, "", http.StatusOK)
	request(http.MethodGet, "/api/collections/playlists/records/"+playlist.ID, aliceToken, "", http.StatusOK)
	request(http.MethodPut, path, aliceToken, `{"name":"Renamed"}`, http.StatusOK)
	request(http.MethodDelete, path+"/tracks/"+track.Id, aliceToken, "", http.StatusOK)
	request(http.MethodPost, path+"/tracks", aliceToken, `{"trackIds":["`+track.Id+`"]}`, http.StatusOK)

	t.Run("moves only change the reviewed order", func(t *testing.T) {
		second := create("tracks", map[string]any{"title": "Second"})
		third := create("tracks", map[string]any{"title": "Third"})
		move := path + "/tracks/" + track.Id
		request(http.MethodPost, path+"/tracks", aliceToken, `{"trackIds":["`+second.Id+`"]}`, http.StatusOK)
		body := `{"position":2,"expectedTracks":["` + track.Id + `","` + second.Id + `"]}`
		request(http.MethodPut, move, aliceToken, `{"position":2}`, http.StatusBadRequest)
		request(http.MethodPut, move, aliceToken, strings.Replace(body, `"position":2`, `"position":3`, 1), http.StatusBadRequest)
		request(http.MethodPut, path+"/tracks/"+third.Id, aliceToken, body, http.StatusBadRequest)
		request(http.MethodPut, move, aliceToken, body, http.StatusOK)
		request(http.MethodPut, move, aliceToken, body, http.StatusConflict)

		reviewed := `{"position":1,"expectedTracks":["` + second.Id + `","` + track.Id + `"]}`
		request(http.MethodPost, path+"/tracks", aliceToken, `{"trackIds":["`+third.Id+`"]}`, http.StatusOK)
		request(http.MethodPut, move, aliceToken, reviewed, http.StatusConflict)
		got, err := pb.FindRecordById("playlists", playlist.ID)
		if err != nil {
			t.Fatal(err)
		}
		if ids := got.GetStringSlice("tracks"); !reflect.DeepEqual(ids, []string{second.Id, track.Id, third.Id}) {
			t.Fatalf("concurrent edit lost: %v", ids)
		}
	})
	if _, err := pb.DB().NewQuery(`CREATE TRIGGER reject_playlist_write BEFORE UPDATE ON playlists
		BEGIN SELECT RAISE(ABORT, 'playlist write failed'); END`).Execute(); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, path, aliceToken, `{"name":"Unsaved"}`, http.StatusInternalServerError)
	if got, err := pb.FindRecordById("playlists", playlist.ID); err != nil || got.GetString("name") != "Renamed" {
		t.Fatalf("failed update did not preserve the original playlist: %v, %v", got, err)
	}
	request(http.MethodDelete, path, aliceToken, "", http.StatusNoContent)
	request(http.MethodPut, path, aliceToken, `{"name":"Missing"}`, http.StatusNotFound)
}
