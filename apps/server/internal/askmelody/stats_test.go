package askmelody

import (
	"reflect"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func statsApp(t *testing.T) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.ResetBootstrapState() })
	_, err := app.DB().NewQuery(`
		CREATE TABLE artists (id TEXT PRIMARY KEY, name TEXT);
		CREATE TABLE genres (id TEXT PRIMARY KEY, name TEXT);
		CREATE TABLE albums (id TEXT PRIMARY KEY, name TEXT, artists TEXT);
		CREATE TABLE tracks (id TEXT PRIMARY KEY, title TEXT, duration INTEGER, album TEXT, artists TEXT, genres TEXT);
		CREATE TABLE track_plays (user TEXT, track TEXT, created TEXT DEFAULT '2026-01-01');
		INSERT INTO artists VALUES ('a', 'Alex'), ('b', 'Blair'), ('c', 'Casey');
		INSERT INTO genres VALUES ('g', 'Jazz'), ('h', 'Ambient');
		INSERT INTO albums VALUES ('one', 'Sunrise', '["a","b"]'), ('two', 'Night', '["c"]');
		INSERT INTO tracks VALUES
			('dawn', 'Dawn', 120, 'one', '["b","a"]', '["g"]'),
			('noon', 'Noon', 60, 'removed', '["a"]', '["g"]'),
			('dusk', 'Dusk', 90, 'two', '["c"]', '["h"]');
		INSERT INTO track_plays (user, track) VALUES
			('listener', 'noon'), ('listener', 'dawn'), ('listener', 'dawn'),
			('other', 'dawn'), ('other', 'dusk');
	`).Execute()
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestStatsOnlySummarizesTheListenersPlays(t *testing.T) {
	app := statsApp(t)
	proposal := Block{Type: "Stats", Props: map[string]any{}}
	props, err := Stats(app, "listener", proposal)
	if err != nil {
		t.Fatal(err)
	}
	want := listeningSummary{
		TotalPlays: 3, TotalSeconds: 300, UniqueTracks: 2, UniqueArtists: 2, PlaysPerTrack: 1.5,
		Rankings: []listeningRanking{
			{Category: "artists", Entries: []rankingEntry{{ID: "a", Name: "Alex", Count: 3}, {ID: "b", Name: "Blair", Count: 2}}},
			{Category: "genres", Entries: []rankingEntry{{ID: "g", Name: "Jazz", Count: 3}}},
		},
	}
	if !reflect.DeepEqual(props["summary"], want) {
		t.Fatalf("summary = %+v, want %+v", props["summary"], want)
	}
	if len(proposal.Props) != 0 {
		t.Fatalf("listening data leaked into conversation history: %v", proposal.Props)
	}
	props, err = Stats(app, "new", proposal)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(props["summary"], listeningSummary{Rankings: []listeningRanking{}}) {
		t.Fatalf("new listener received %+v", props["summary"])
	}
}

func TestStatsFocusKeepsRankAndArtistOrderAndSkipsMissingRecords(t *testing.T) {
	app := statsApp(t)
	for _, want := range []listeningRanking{
		{Category: "tracks", Entries: []rankingEntry{{ID: "dawn", Name: "Dawn", Detail: "Blair, Alex", Count: 2}, {ID: "noon", Name: "Noon", Detail: "Alex", Count: 1}}},
		{Category: "albums", Entries: []rankingEntry{{ID: "one", Name: "Sunrise", Detail: "Alex, Blair", Count: 2}}},
	} {
		props, err := Stats(app, "listener", Block{Type: "Stats", Props: map[string]any{"focus": want.Category}})
		if err != nil {
			t.Fatal(err)
		}
		if props["focus"] != want.Category || !reflect.DeepEqual(props["summary"].(listeningSummary).Rankings, []listeningRanking{want}) {
			t.Errorf("%s focus returned %+v", want.Category, props)
		}
	}
}

func TestStatsBoundsOverviewAndFocusedRankingsAfterResolvingNames(t *testing.T) {
	app := statsApp(t)
	_, err := app.DB().NewQuery(`
		INSERT INTO genres VALUES ('i', 'Rock'), ('j', 'Pop'), ('k', 'Folk'), ('l', 'Soul');
		UPDATE tracks SET genres = '["g","h","i","j","k","l","missing"]' WHERE id = 'dawn';
		UPDATE tracks SET genres = '["missing","l"]' WHERE id = 'noon';
	`).Execute()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		focus string
		limit int
	}{
		{"overview", 3},
		{"genres", 5},
	} {
		props, err := Stats(app, "listener", Block{Type: "Stats", Props: map[string]any{"focus": tc.focus}})
		if err != nil {
			t.Fatal(err)
		}
		rankings := props["summary"].(listeningSummary).Rankings
		genres := rankings[len(rankings)-1]
		if genres.Category != "genres" || len(genres.Entries) != tc.limit || genres.Entries[0].Name != "Soul" {
			t.Errorf("%s ranking = %+v, want the top %d known genres led by Soul", tc.focus, genres, tc.limit)
		}
	}
}
