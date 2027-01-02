package askmelody

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	_ "github.com/KevinBonnoron/melody-manager/api/internal/migrations"
)

type catalogFixture struct {
	app                  core.App
	artist, album, genre string
}

func newCatalogFixture(t *testing.T) catalogFixture {
	t.Helper()
	t.Setenv("CONFIG_FILE", filepath.Join(t.TempDir(), "config.json"))
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.ResetBootstrapState() })
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}
	f := catalogFixture{app: app}
	f.artist = f.create(t, "artists", map[string]any{"name": "Björk"})
	f.genre = f.create(t, "genres", map[string]any{"name": "Trip-Hop"})
	f.album = f.create(t, "albums", map[string]any{"name": "Homogenic", "artists": []string{f.artist}, "year": 1997})
	return f
}

func (f catalogFixture) create(t *testing.T, name string, fields map[string]any) string {
	t.Helper()
	collection, err := f.app.FindCollectionByNameOrId(name)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(collection)
	for k, v := range fields {
		r.Set(k, v)
	}
	if err := f.app.Save(r); err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	return r.Id
}

func (f catalogFixture) user(t *testing.T, name string) string {
	t.Helper()
	return f.create(t, "users", map[string]any{
		"email": name + "@example.com", "role": "user", "password": "1234567890", "passwordConfirm": "1234567890",
	})
}

func (f catalogFixture) track(t *testing.T, title string, fields map[string]any) string {
	t.Helper()
	values := map[string]any{
		"title": title, "duration": 180, "availability": "file", "origin": "private:" + title,
		"artists": []string{f.artist}, "album": f.album, "genres": []string{f.genre},
	}
	maps.Copy(values, fields)
	return f.create(t, "tracks", values)
}

func TestCatalogMusic(t *testing.T) {
	f := newCatalogFixture(t)
	user := f.user(t, "listener")
	other := f.user(t, "other")
	air := f.create(t, "artists", map[string]any{"name": "Air"})
	f.create(t, "albums", map[string]any{"name": "Empty", "artists": []string{air}})
	solo := f.create(t, "albums", map[string]any{"name": "Début", "artists": []string{air}})
	duet := f.create(t, "albums", map[string]any{"name": "Début", "artists": []string{air, f.artist}})
	f.track(t, "Love solo", map[string]any{"album": solo, "artists": []string{air}})
	f.track(t, "Jóga", map[string]any{"album": duet, "artists": []string{air, f.artist}})
	f.track(t, "Love missing", map[string]any{"availability": "none"})
	disliked := f.track(t, "Love disliked", nil)
	f.create(t, "track_ratings", map[string]any{"user": user, "track": disliked, "value": "dislike"})
	var playable []musicResult
	for i := range 7 {
		title := fmt.Sprintf("Love %d", i)
		id := f.track(t, title, map[string]any{"availability": "stream"})
		playable = append(playable, musicResult{ID: id, Name: title})
	}
	f.create(t, "track_ratings", map[string]any{"user": other, "track": playable[0].ID, "value": "dislike"})

	catalog := NewCatalog(f.app, user)
	check := func(kind string, props map[string]any, want ...musicResult) {
		t.Helper()
		resolve := catalog.Music
		if kind == "Tracks" {
			resolve = catalog.Selection
		}
		got, err := resolve(Block{Type: kind, Props: props})
		if err != nil {
			t.Fatal(err)
		}
		results := got["results"].([]musicResult)
		if results == nil || !slices.Equal(results, want) {
			t.Errorf("%s %v: got %v, want %v", kind, props, results, want)
		}
		if _, ok := props["results"]; ok {
			t.Error("resolved results leaked into the model proposal")
		}
	}
	check("Artists", map[string]any{"names": []any{"AIR", "Björ", "bjo\u0308rk", "BJOR", "Bjork"}},
		musicResult{ID: air, Name: "Air"}, musicResult{Name: "Björ"}, musicResult{ID: f.artist, Name: "Björk"})
	check("Artists", map[string]any{"query": "JOR"}, musicResult{ID: f.artist, Name: "Björk"})
	check("Albums", map[string]any{"names": []any{"Empty", "debut"}}, musicResult{Name: "Empty"}, musicResult{ID: solo, Name: "Début"})
	check("Albums", map[string]any{"query": "deb", "artist": "JOR"}, musicResult{ID: duet, Name: "Début"})
	check("Albums", map[string]any{"query": "air"})
	check("Albums", map[string]any{"artist": "missing"})
	check("Tracks", map[string]any{"track": "LOVE", "artists": []any{"bjork"}}, playable[:6]...)
	check("Tracks", map[string]any{"track": "\u0308"})
}
