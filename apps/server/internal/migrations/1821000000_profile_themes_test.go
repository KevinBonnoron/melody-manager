package migrations

import (
	"reflect"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func TestProfileThemesAnnouncement(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ResetBootstrapState()
	if err := migrateUserPreferences(app); err != nil {
		t.Fatal(err)
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	type choices map[string]map[string]any
	create := func(name string, prefs choices) string {
		t.Helper()
		r := core.NewRecord(users)
		r.SetEmail(name + "@example.com")
		r.SetPassword("1234567890")
		if prefs != nil {
			r.Set("preferences", prefs)
		}
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		return r.Id
	}
	existing := create("existing", nil)
	custom := create("custom", choices{"appearance": {"theme": "prism"}})
	seen := create("seen", choices{"seen": {"profileThemes": true}})
	if err := announceProfileThemes(app); err != nil {
		t.Fatal(err)
	}
	joined := create("joined", nil)
	for id, want := range map[string]choices{
		existing: {"seen": {"profileThemes": false}},
		custom:   {"appearance": {"theme": "prism"}, "seen": {"profileThemes": false}},
		seen:     {"seen": {"profileThemes": true}},
		joined:   nil,
	} {
		r, err := app.FindRecordById("users", id)
		if err != nil {
			t.Fatal(err)
		}
		var got choices
		if err := r.UnmarshalJSONField("preferences", &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: preferences = %#v, want %#v", r.Email(), got, want)
		}
	}
}
