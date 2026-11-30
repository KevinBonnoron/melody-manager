package services

import (
	"context"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"

	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

func TestGetOrCreateReusesConcurrentWinner(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()

	collection := core.NewBaseCollection("entries")
	collection.Fields.Add(&core.TextField{Name: "name", Required: true})
	if err := app.Save(collection); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB().NewQuery("CREATE UNIQUE INDEX idx_entries_name ON entries (name)").Execute(); err != nil {
		t.Fatal(err)
	}

	winnerID := ""
	insertingWinner := false
	app.OnRecordCreate("entries").BindFunc(func(e *core.RecordEvent) error {
		if insertingWinner {
			return e.Next()
		}
		insertingWinner = true
		winner := core.NewRecord(collection)
		winner.Set("name", "shared")
		if err := e.App.Save(winner); err != nil {
			return err
		}
		winnerID = winner.Id
		return e.Next()
	})

	record, err := getOrCreate(app, "entries", "name = {:name}", dbx.Params{"name": "shared"}, func(record *core.Record) {
		record.Set("name", "shared")
	})
	if err != nil {
		t.Fatalf("the losing insert should reuse the winner: %v", err)
	}
	if record.Id != winnerID {
		t.Fatalf("got record %q, want concurrent winner %q", record.Id, winnerID)
	}

	count, err := app.CountRecords("entries")
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("got %d records, want exactly one", count)
	}
}

// An imported playlist mirrors its source the way an album does: one record per
// origin for everybody, which each importer likes into their library and nobody owns.
func TestPersistPlaylistSharesOneRecordPerOrigin(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	defer app.Cleanup()
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	tracks := core.NewBaseCollection("tracks")
	if err := app.Save(tracks); err != nil {
		t.Fatal(err)
	}
	track := core.NewRecord(tracks)
	if err := app.Save(track); err != nil {
		t.Fatal(err)
	}
	playlists := core.NewBaseCollection("playlists")
	playlists.Fields.Add(
		&core.TextField{Name: "name"},
		&core.TextField{Name: "type"},
		&core.TextField{Name: "origin"},
		&core.RelationField{Name: "owner", CollectionId: users.Id, MaxSelect: 1},
		&core.RelationField{Name: "tracks", CollectionId: tracks.Id, MaxSelect: 999},
	)
	if err := app.Save(playlists); err != nil {
		t.Fatal(err)
	}
	ratings := core.NewBaseCollection("playlist_ratings")
	ratings.Fields.Add(
		&core.RelationField{Name: "user", CollectionId: users.Id, MaxSelect: 1},
		&core.RelationField{Name: "playlist", CollectionId: playlists.Id, MaxSelect: 1},
		&core.TextField{Name: "value"},
	)
	if err := app.Save(ratings); err != nil {
		t.Fatal(err)
	}
	alice, err := app.FindAuthRecordByEmail("users", "test@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := app.FindAuthRecordByEmail("users", "test2@example.com")
	if err != nil {
		t.Fatal(err)
	}
	origin := "https://example.com/playlist"
	for _, userID := range []string{alice.Id, bob.Id, alice.Id} {
		if err := persistPlaylist(context.Background(), app, nil, providers.Config{}, origin, []*core.Record{track}, userID); err != nil {
			t.Fatal(err)
		}
	}
	imported, err := app.FindRecordsByFilter("playlists", "origin = {:origin}", "", 0, 0, dbx.Params{"origin": origin})
	if err != nil || len(imported) != 1 {
		t.Fatalf("got %d playlists for one origin, want 1: %v", len(imported), err)
	}
	if owner := imported[0].GetString("owner"); owner != "" {
		t.Fatalf("imported playlist has owner %q, want none", owner)
	}
	for _, userID := range []string{alice.Id, bob.Id} {
		if _, err := app.FindFirstRecordByFilter("playlist_ratings", "user = {:u} && playlist = {:p} && value = 'like'", dbx.Params{"u": userID, "p": imported[0].Id}); err != nil {
			t.Fatalf("user %s did not get the imported playlist in their library: %v", userID, err)
		}
	}
}
