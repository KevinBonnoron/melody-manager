package player

import (
	"context"
	"fmt"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	_ "github.com/pocketbase/pocketbase/migrations"
)

// libraryApp boots a throwaway PocketBase with tracks that can be carried on
// with and the ratings a listener gives them.
func libraryApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.ResetBootstrapState() })

	genres := core.NewBaseCollection("genres")
	genres.Fields.Add(&core.TextField{Name: "name"})
	if err := app.Save(genres); err != nil {
		t.Fatal(err)
	}

	tracks := core.NewBaseCollection("tracks")
	tracks.Fields.Add(
		&core.TextField{Name: "title"},
		&core.TextField{Name: "availability"},
		&core.RelationField{Name: "genres", CollectionId: genres.Id, MaxSelect: 10},
	)
	if err := app.Save(tracks); err != nil {
		t.Fatal(err)
	}

	ratings := core.NewBaseCollection("track_ratings")
	ratings.Fields.Add(
		&core.TextField{Name: "user", Required: true},
		&core.TextField{Name: "track", Required: true},
		&core.TextField{Name: "value", Required: true},
	)
	if err := app.Save(ratings); err != nil {
		t.Fatal(err)
	}
	return app
}

func saveRecord(t *testing.T, app core.App, collection string, fields map[string]any) string {
	t.Helper()
	col, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		t.Fatal(err)
	}
	record := core.NewRecord(col)
	for key, value := range fields {
		record.Set(key, value)
	}
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	return record.Id
}

// A track the listener ignored is not what the playback carries on with,
// though another listener who did not ignore it still gets it.
func TestMoreLeavesOutIgnoredTracks(t *testing.T) {
	app := libraryApp(t)
	chosen := saveRecord(t, app, "tracks", map[string]any{"title": "chosen", "availability": "file"})
	ignored := saveRecord(t, app, "tracks", map[string]any{"title": "ignored", "availability": "file"})
	kept := saveRecord(t, app, "tracks", map[string]any{"title": "kept", "availability": "file"})
	saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": ignored, "value": "dislike"})
	saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": kept, "value": "like"})

	library := NewLibrary(app)

	mine, err := library.More(context.Background(), "u1", []string{chosen}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range mine {
		if id == ignored {
			t.Fatalf("the ignored track came back: %v", mine)
		}
	}
	if !contains(mine, kept) {
		t.Fatalf("a track that was not ignored was left out: %v", mine)
	}

	theirs, err := library.More(context.Background(), "u2", []string{chosen}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(theirs, ignored) {
		t.Fatalf("another listener lost a track they never ignored: %v", theirs)
	}
}

// A sample is drawn from what may still be played: a listener who ignored
// most of the library still gets the rest of it.
func TestMoreDrawsFromTracksNotIgnored(t *testing.T) {
	app := libraryApp(t)
	chosen := saveRecord(t, app, "tracks", map[string]any{"title": "chosen", "availability": "file"})
	saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": chosen, "value": "dislike"})
	for i := 0; i < 20; i++ {
		id := saveRecord(t, app, "tracks", map[string]any{"title": "ignored", "availability": "file"})
		saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": id, "value": "dislike"})
	}
	kept := saveRecord(t, app, "tracks", map[string]any{"title": "kept", "availability": "file"})

	for range 5 {
		found, err := NewLibrary(app).More(context.Background(), "u1", []string{chosen}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 1 || found[0] != kept {
			t.Fatalf("want only the track not ignored, got %v", found)
		}
	}
}

// A listener who ignored a great deal still gets a continuation: how many
// tracks they ignored does not grow the query past what the database parses.
func TestMoreWithManyIgnoredTracks(t *testing.T) {
	app := libraryApp(t)
	chosen := saveRecord(t, app, "tracks", map[string]any{"title": "chosen", "availability": "file"})
	kept := saveRecord(t, app, "tracks", map[string]any{"title": "kept", "availability": "file"})
	for i := 0; i < 1500; i++ {
		saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": fmt.Sprintf("gone%010d", i), "value": "dislike"})
	}
	saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": chosen, "value": "dislike"})

	found, err := NewLibrary(app).More(context.Background(), "u1", []string{chosen}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0] != kept {
		t.Fatalf("want only the track not ignored, got %v", found)
	}
}

// The continuation sounds like what was chosen: it keeps to the genres of the
// list, and still leaves out what was ignored within them.
func TestMoreKeepsToTheGenresOfTheList(t *testing.T) {
	app := libraryApp(t)
	rock := saveRecord(t, app, "genres", map[string]any{"name": "rock"})
	jazz := saveRecord(t, app, "genres", map[string]any{"name": "jazz"})
	chosen := saveRecord(t, app, "tracks", map[string]any{"title": "chosen", "availability": "file", "genres": []string{rock}})
	same := saveRecord(t, app, "tracks", map[string]any{"title": "same", "availability": "file", "genres": []string{jazz, rock}})
	ignored := saveRecord(t, app, "tracks", map[string]any{"title": "ignored", "availability": "file", "genres": []string{rock}})
	other := saveRecord(t, app, "tracks", map[string]any{"title": "other", "availability": "file", "genres": []string{jazz}})
	gone := saveRecord(t, app, "tracks", map[string]any{"title": "gone", "availability": "none", "genres": []string{rock}})
	saveRecord(t, app, "track_ratings", map[string]any{"user": "u1", "track": ignored, "value": "dislike"})

	found, err := NewLibrary(app).More(context.Background(), "u1", []string{chosen}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(found, chosen) || !contains(found, same) {
		t.Fatalf("tracks sharing a genre were left out: %v", found)
	}
	for _, id := range []string{ignored, other, gone} {
		if contains(found, id) {
			t.Fatalf("%s should not be in %v", id, found)
		}
	}
}

// Only the tracks handed over are looked at, and only the ones that cannot be
// played from anywhere come back.
func TestUnavailableFindsTheTracksThatCannotBePlayed(t *testing.T) {
	app := libraryApp(t)
	file := saveRecord(t, app, "tracks", map[string]any{"title": "file", "availability": "file"})
	stream := saveRecord(t, app, "tracks", map[string]any{"title": "stream", "availability": "stream"})
	gone := saveRecord(t, app, "tracks", map[string]any{"title": "gone", "availability": "none"})
	saveRecord(t, app, "tracks", map[string]any{"title": "elsewhere", "availability": "none"})

	found, err := NewLibrary(app).Unavailable([]string{file, stream, gone, "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || !found[gone] {
		t.Fatalf("unavailable = %v", found)
	}
}

func TestUnavailableWithManyTracks(t *testing.T) {
	app := libraryApp(t)
	gone := saveRecord(t, app, "tracks", map[string]any{"title": "gone", "availability": "none"})
	ids := make([]string, 0, 40000)
	for i := 0; i < 40000; i++ {
		ids = append(ids, fmt.Sprintf("track%010d", i))
	}
	ids = append(ids, gone)

	found, err := NewLibrary(app).Unavailable(ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || !found[gone] {
		t.Fatalf("unavailable = %v", found)
	}
}

func contains(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
