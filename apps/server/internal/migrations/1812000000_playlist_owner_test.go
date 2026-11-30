package migrations

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func TestPlaylistOwnerBackfillAndRollback(t *testing.T) {
	t.Setenv("CONFIG_FILE", filepath.Join(t.TempDir(), "config.json"))
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ResetBootstrapState()
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}
	if err := removePlaylistOwner(app); err != nil {
		t.Fatal(err)
	}
	create := func(collection string, values map[string]any) *core.Record {
		t.Helper()
		col, err := app.FindCollectionByNameOrId(collection)
		if err != nil {
			t.Fatal(err)
		}
		r := core.NewRecord(col)
		for key, value := range values {
			r.Set(key, value)
		}
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	users := make([]*core.Record, 3)
	for i, email := range []string{"alice@example.com", "bob@example.com", "carol@example.com"} {
		users[i] = create("users", map[string]any{"email": email, "password": "1234567890", "passwordConfirm": "1234567890", "role": "user"})
	}
	const importedURL = "https://www.youtube.com/playlist?list=PL123"
	chronological := create("playlists", map[string]any{"name": "Manual", "type": "manual"})
	tied := create("playlists", map[string]any{"name": "Smart", "type": "smart"})
	unliked := create("playlists", map[string]any{"name": "Unliked", "type": "manual"})
	imported := create("playlists", map[string]any{"name": "Imported", "type": "manual", "sourceUrl": importedURL})
	for _, row := range []struct{ id, playlist, user, value, created string }{
		{"aaaaaaaaaaaaaaa", chronological.Id, users[1].Id, "like", "2025-02-01 00:00:00.000Z"},
		{"zzzzzzzzzzzzzzz", chronological.Id, users[0].Id, "like", "2025-01-01 00:00:00.000Z"},
		{"bbbbbbbbbbbbbbb", chronological.Id, users[2].Id, "dislike", "2024-01-01 00:00:00.000Z"},
		{"ccccccccccccccc", tied.Id, users[0].Id, "like", "2025-01-01 00:00:00.000Z"},
		{"ddddddddddddddd", tied.Id, users[1].Id, "like", "2025-01-01 00:00:00.000Z"},
		{"eeeeeeeeeeeeeee", unliked.Id, users[2].Id, "dislike", "2024-01-01 00:00:00.000Z"},
		{"fffffffffffffff", imported.Id, users[0].Id, "like", "2025-01-01 00:00:00.000Z"},
		{"ggggggggggggggg", imported.Id, users[1].Id, "like", "2025-02-01 00:00:00.000Z"},
	} {
		r := create("playlist_ratings", map[string]any{"id": row.id, "playlist": row.playlist, "user": row.user, "value": row.value})
		if _, err := app.DB().NewQuery("UPDATE playlist_ratings SET created = {:created} WHERE id = {:id}").Bind(dbx.Params{"id": r.Id, "created": row.created}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	ratingsBefore, err := app.FindCollectionByNameOrId("playlist_ratings")
	if err != nil {
		t.Fatal(err)
	}
	trackRatingsBefore, err := app.FindCollectionByNameOrId("track_ratings")
	if err != nil {
		t.Fatal(err)
	}
	if err := addPlaylistOwner(app); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ id, owner string }{{chronological.Id, users[0].Id}, {tied.Id, users[0].Id}, {unliked.Id, ""}, {imported.Id, ""}} {
		r, err := app.FindRecordById("playlists", want.id)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.GetString("owner"); got != want.owner {
			t.Fatalf("playlist %s owner = %q, want %q", r.GetString("name"), got, want.owner)
		}
	}
	if found, err := app.FindFirstRecordByFilter("playlists", "origin = {:u}", dbx.Params{"u": importedURL}); err != nil || found.Id != imported.Id {
		t.Fatalf("sourceUrl was not carried over as origin: %v", err)
	}
	playlists, err := app.FindCollectionByNameOrId("playlists")
	if err != nil {
		t.Fatal(err)
	}
	owner, ok := playlists.Fields.GetByName("owner").(*core.RelationField)
	if !ok || owner.Required || !owner.CascadeDelete || owner.MaxSelect != 1 || owner.CollectionId != users[0].Collection().Id {
		t.Fatalf("unexpected owner field: %+v", owner)
	}
	if playlists.ListRule == nil || *playlists.ListRule != playlistReadRule || playlists.ViewRule == nil || *playlists.ViewRule != playlistReadRule {
		t.Fatal("playlist read rules were not restricted")
	}
	if playlists.CreateRule != nil || playlists.UpdateRule != nil || playlists.DeleteRule != nil {
		t.Fatal("playlist record writes must remain locked")
	}
	outsider := create("users", map[string]any{"email": "outsider@example.com", "password": "1234567890", "passwordConfirm": "1234567890", "role": "user"})
	for _, access := range []struct {
		playlist *core.Record
		user     *core.Record
		want     bool
	}{
		// A playlist made in the app is its owner's alone, legacy likers included.
		{chronological, users[0], true}, {chronological, users[1], false}, {chronological, users[2], false}, {chronological, outsider, false},
		// An imported one is every account's, and nobody's without one.
		{imported, outsider, true}, {imported, nil, false},
		{unliked, nil, false},
	} {
		fresh, err := app.FindRecordById("playlists", access.playlist.Id)
		if err != nil {
			t.Fatal(err)
		}
		for _, rule := range []*string{playlists.ListRule, playlists.ViewRule} {
			allowed, err := app.CanAccessRecord(fresh, &core.RequestInfo{Auth: access.user}, rule)
			if err != nil || allowed != access.want {
				who := "anonymous"
				if access.user != nil {
					who = access.user.Email()
				}
				t.Fatalf("read %s as %s: allowed=%v, want %v, err=%v", fresh.GetString("name"), who, allowed, access.want, err)
			}
		}
	}
	ratings, err := app.FindCollectionByNameOrId("playlist_ratings")
	if err != nil {
		t.Fatal(err)
	}
	if ratings.CreateRule == nil || *ratings.CreateRule != playlistRatingCreateRule || ratings.UpdateRule == nil || *ratings.UpdateRule != playlistRatingUpdateRule || !reflect.DeepEqual(ratings.ListRule, ratingsBefore.ListRule) || !reflect.DeepEqual(ratings.ViewRule, ratingsBefore.ViewRule) || !reflect.DeepEqual(ratings.DeleteRule, ratingsBefore.DeleteRule) {
		t.Fatal("unexpected playlist rating rules")
	}
	trackRatings, err := app.FindCollectionByNameOrId("track_ratings")
	if err != nil || !reflect.DeepEqual(trackRatings.CreateRule, trackRatingsBefore.CreateRule) {
		t.Fatal("migration changed track rating rules")
	}
	if count, err := app.CountRecords("playlist_ratings"); err != nil || count != 8 {
		t.Fatalf("legacy ratings changed: count=%d err=%v", count, err)
	}
	if err := removePlaylistOwner(app); err != nil {
		t.Fatal(err)
	}
	playlists, err = app.FindCollectionByNameOrId("playlists")
	if err != nil {
		t.Fatal(err)
	}
	if playlists.Fields.GetByName("owner") != nil || playlists.Fields.GetByName("origin") != nil || playlists.Fields.GetByName("sourceUrl") == nil || playlists.ListRule == nil || *playlists.ListRule != `@request.auth.id != ""` || playlists.ViewRule == nil || *playlists.ViewRule != `@request.auth.id != ""` {
		t.Fatal("rollback did not restore the playlist schema and read rules")
	}
	ratings, err = app.FindCollectionByNameOrId("playlist_ratings")
	if err != nil || !reflect.DeepEqual(ratings.CreateRule, ratingsBefore.CreateRule) || !reflect.DeepEqual(ratings.UpdateRule, ratingsBefore.UpdateRule) {
		t.Fatal("rollback did not restore the rating write rules")
	}
}
