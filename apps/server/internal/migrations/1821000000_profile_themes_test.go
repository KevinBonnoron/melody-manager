package migrations

import (
	"reflect"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

type announcementPreferences map[string]map[string]any

type announcementCase struct {
	before, after announcementPreferences
}

func TestProfileThemesAnnouncement(t *testing.T) {
	testAnnouncement(t, announceProfileThemes, map[string]announcementCase{
		"existing": {nil, announcementPreferences{"seen": {"profileThemes": false}}},
		"custom":   {announcementPreferences{"appearance": {"theme": "prism"}}, announcementPreferences{"appearance": {"theme": "prism"}, "seen": {"profileThemes": false}}},
		"seen":     {announcementPreferences{"seen": {"profileThemes": true}}, announcementPreferences{"seen": {"profileThemes": true}}},
	})
}

func testAnnouncement(t *testing.T, announce func(core.App) error, cases map[string]announcementCase) {
	t.Helper()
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
	create := func(name string, prefs announcementPreferences) string {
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
	expected := make(map[string]announcementPreferences, len(cases)+1)
	for name, c := range cases {
		expected[create(name, c.before)] = c.after
	}
	if err := announce(app); err != nil {
		t.Fatal(err)
	}
	expected[create("joined", nil)] = nil
	for id, want := range expected {
		r, err := app.FindRecordById("users", id)
		if err != nil {
			t.Fatal(err)
		}
		var got announcementPreferences
		if err := r.UnmarshalJSONField("preferences", &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: preferences = %#v, want %#v", r.Email(), got, want)
		}
	}
}
