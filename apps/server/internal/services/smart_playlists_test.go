package services

import (
	"reflect"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

// A legacy like on someone else's smart playlist must not let a refresh for the
// liker rewrite it from the liker's listening.
func TestRefreshSmartPlaylistsLeavesOtherOwnersAlone(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	playlists := core.NewBaseCollection("playlists")
	playlists.Fields.Add(
		&core.TextField{Name: "name"},
		&core.TextField{Name: "type"},
		&core.JSONField{Name: "metadata"},
		&core.JSONField{Name: "tracks"},
		&core.TextField{Name: "owner"},
		&core.AutodateField{Name: "created", OnCreate: true},
		&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true},
	)
	if err := app.Save(playlists); err != nil {
		t.Fatal(err)
	}
	ratings := core.NewBaseCollection("playlist_ratings")
	ratings.Fields.Add(&core.TextField{Name: "user"}, &core.TextField{Name: "playlist"}, &core.TextField{Name: "value"})
	if err := app.Save(ratings); err != nil {
		t.Fatal(err)
	}

	alices := core.NewRecord(playlists)
	alices.Set("name", "Most played")
	alices.Set("type", "smart")
	alices.Set("owner", "alice")
	alices.Set("metadata", map[string]any{"strategy": "top-tracks", "limit": 50})
	alices.Set("tracks", []string{"alice-track"})
	if err := app.Save(alices); err != nil {
		t.Fatal(err)
	}
	// Old enough that a refresh would rewrite it.
	if _, err := app.DB().NewQuery("UPDATE playlists SET updated = '2020-01-01 00:00:00.000Z' WHERE id = {:id}").Bind(dbx.Params{"id": alices.Id}).Execute(); err != nil {
		t.Fatal(err)
	}
	like := core.NewRecord(ratings)
	like.Set("user", "bob")
	like.Set("playlist", alices.Id)
	like.Set("value", "like")
	if err := app.Save(like); err != nil {
		t.Fatal(err)
	}

	RefreshSmartPlaylists(app, "bob")

	got, err := app.FindRecordById("playlists", alices.Id)
	if err != nil {
		t.Fatal(err)
	}
	var tracks []string
	if err := got.UnmarshalJSONField("tracks", &tracks); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tracks, []string{"alice-track"}) {
		t.Fatalf("bob's refresh rewrote alice's smart playlist: tracks = %v", tracks)
	}
}
