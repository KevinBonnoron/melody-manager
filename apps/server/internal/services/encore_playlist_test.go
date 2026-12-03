package services

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

func encorePlaylistApp(t *testing.T) (*tests.TestApp, string, func(times int) string) {
	t.Helper()
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	tracks := core.NewBaseCollection("tracks")
	tracks.Fields.Add(
		&core.NumberField{Name: "duration"},
		&core.TextField{Name: "album"},
		&core.JSONField{Name: "artists"},
		&core.JSONField{Name: "genres"},
	)
	plays := core.NewBaseCollection("track_plays")
	plays.Fields.Add(&core.TextField{Name: "user"}, &core.TextField{Name: "track"}, &core.AutodateField{Name: "created", OnCreate: true})
	for _, c := range []*core.Collection{tracks, plays} {
		if err := app.Save(c); err != nil {
			t.Fatal(err)
		}
	}
	playlists := core.NewBaseCollection("playlists")
	playlists.Fields.Add(
		&core.TextField{Name: "name"},
		&core.TextField{Name: "description"},
		&core.TextField{Name: "type"},
		&core.JSONField{Name: "metadata"},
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

	listen := func(times int) string {
		t.Helper()
		track := core.NewRecord(tracks)
		track.Set("duration", 180)
		track.Set("artists", []string{})
		track.Set("genres", []string{})
		if err := app.Save(track); err != nil {
			t.Fatal(err)
		}
		for range times {
			play := core.NewRecord(plays)
			play.Set("user", alice.Id)
			play.Set("track", track.Id)
			if err := app.Save(play); err != nil {
				t.Fatal(err)
			}
		}
		return track.Id
	}
	return app, alice.Id, listen
}

func TestSavingAnEncoreTwiceKeepsOnePlaylistInRankingOrder(t *testing.T) {
	app, alice, listen := encorePlaylistApp(t)

	if _, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", ""); !errors.Is(err, ErrEncoreEmpty) {
		t.Fatalf("saving without plays: err = %v, want ErrEncoreEmpty", err)
	}
	rare := listen(1)
	loved := listen(5)

	first, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := first.GetStringSlice("tracks"); !reflect.DeepEqual(got, []string{loved, rare}) {
		t.Fatalf("tracks = %v, want the most played first: %v", got, []string{loved, rare})
	}

	newcomer := listen(9)
	second, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", "")
	if err != nil {
		t.Fatal(err)
	}
	if second.Id != first.Id {
		t.Fatalf("saving again made playlist %q, want %q updated", second.Id, first.Id)
	}
	if got := second.GetStringSlice("tracks"); !reflect.DeepEqual(got, []string{newcomer, loved, rare}) {
		t.Fatalf("tracks after saving again = %v, want %v", got, []string{newcomer, loved, rare})
	}
	if count, err := app.CountRecords("playlists"); err != nil || count != 1 {
		t.Fatalf("got %d playlists, want 1: %v", count, err)
	}
}

func TestSavingAnEncoreAgainPutsItBackInTheLibrary(t *testing.T) {
	app, alice, listen := encorePlaylistApp(t)
	listen(3)
	playlist, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", "")
	if err != nil {
		t.Fatal(err)
	}
	rating := func() *core.Record {
		t.Helper()
		found, err := app.FindFirstRecordByFilter("playlist_ratings", "user = {:u} && playlist = {:p}", dbx.Params{"u": alice, "p": playlist.Id})
		if err != nil {
			return nil
		}
		return found
	}

	if err := app.Delete(rating()); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", ""); err != nil {
		t.Fatal(err)
	}
	if r := rating(); r == nil || r.GetString("value") != "like" {
		t.Fatalf("after unliking and saving again, rating = %v, want a like", r)
	}

	disliked := rating()
	disliked.Set("value", "dislike")
	if err := app.Save(disliked); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", ""); err != nil {
		t.Fatal(err)
	}
	if r := rating(); r == nil || r.GetString("value") != "like" {
		t.Fatalf("after disliking and saving again, rating = %v, want a like", r)
	}
}

func TestASaveStartedWhileTheEncorePlaylistIsBeingCreatedFindsIt(t *testing.T) {
	app, alice, listen := encorePlaylistApp(t)
	listen(3)

	var once sync.Once
	var second sync.WaitGroup
	var secondErr error
	entering := make(chan struct{})
	t.Cleanup(func() { beforeEncorePlaylistTransaction = func() {} })
	app.OnRecordCreate("playlists").BindFunc(func(e *core.RecordEvent) error {
		once.Do(func() {
			beforeEncorePlaylistTransaction = func() { close(entering) }
			second.Go(func() {
				_, secondErr = SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", "")
			})
			<-entering
		})
		return e.Next()
	})

	first, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", "")
	if err != nil {
		t.Fatal(err)
	}
	second.Wait()
	if secondErr != nil {
		t.Fatalf("the second save failed: %v", secondErr)
	}
	if count, err := app.CountRecords("playlists"); err != nil || count != 1 {
		t.Fatalf("got %d playlists, want only %q: %v", count, first.Id, err)
	}
}

func TestAFailedEncoreMarkerLeavesNoPlaylistBehind(t *testing.T) {
	app, alice, listen := encorePlaylistApp(t)
	listen(3)
	app.OnRecordUpdate("playlists").BindFunc(func(e *core.RecordEvent) error {
		return errors.New("refused")
	})

	if _, err := SaveEncorePlaylist(app, alice, 0, time.UTC, "Encore", ""); err == nil {
		t.Fatal("the save succeeded although marking the playlist was refused")
	}
	if count, err := app.CountRecords("playlists"); err != nil || count != 0 {
		t.Fatalf("got %d playlists after a failed save, want none: %v", count, err)
	}
}
