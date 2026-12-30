package migrations

import (
	"reflect"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func TestMigrateUserPreferences(t *testing.T) {
	for _, schema := range []string{"appearance", "interface"} {
		t.Run(schema, func(t *testing.T) {
			app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
			if err := app.Bootstrap(); err != nil {
				t.Fatal(err)
			}
			defer app.ResetBootstrapState()
			if err := addUserAppearance(app); err != nil {
				t.Fatal(err)
			}
			users, err := app.FindCollectionByNameOrId("users")
			if err != nil {
				t.Fatal(err)
			}
			users.Fields.Add(&core.SelectField{Name: "role", Required: true, MaxSelect: 1, Values: []string{"user", "admin"}})
			choices := map[string]string{
				"theme": "system", "accent": "sky", "progressShape": "wave",
				"progressCursor": "off", "waveStyle": "stroked", "language": "browser",
			}
			want := map[string]map[string]any{
				"appearance": {"mode": "system", "accent": "sky"},
				"playback":   {"progressShape": "wave", "progressCursor": false, "waveStyle": "stroked"},
				"regional":   {"language": "browser"},
			}
			if schema == "interface" {
				for name, value := range map[string]string{
					"skin": "vinyl", "density": "compact", "libraryTab": "albums",
					"coverSize": "large", "showMetadata": "hide", "dateFormat": "iso",
				} {
					users.Fields.Add(&core.SelectField{Name: name, MaxSelect: 1, Values: []string{value}})
					choices[name] = value
				}
				shape := users.Fields.GetByName("progressShape").(*core.SelectField)
				shape.Values = append(shape.Values, "auto")
				choices["progressShape"] = "auto"
				want["appearance"]["theme"] = "vinyl"
				want["appearance"]["density"] = "compact"
				want["playback"]["progressShape"] = "auto"
				want["library"] = map[string]any{"defaultTab": "albums", "coverSize": "large", "showMetadata": false}
				want["regional"]["dateFormat"] = "iso"
			}
			if err := app.Save(users); err != nil {
				t.Fatal(err)
			}
			create := func(role string, values map[string]string) string {
				t.Helper()
				r := core.NewRecord(users)
				r.SetEmail(role + "@example.com")
				r.SetPassword("1234567890")
				r.Set("role", role)
				for key, value := range values {
					r.Set(key, value)
				}
				if err := app.Save(r); err != nil {
					t.Fatal(err)
				}
				return r.Id
			}
			admin := create("admin", choices)
			untouched := create("user", nil)
			if err := migrateUserPreferences(app); err != nil {
				t.Fatal(err)
			}

			account, err := app.FindRecordById("users", admin)
			if err != nil {
				t.Fatal(err)
			}
			for name := range choices {
				if account.Collection().Fields.GetByName(name) != nil {
					t.Errorf("legacy field %s still exists", name)
				}
			}
			if role := account.GetString("role"); role != "admin" {
				t.Errorf("role = %q, want admin", role)
			}
			var got map[string]map[string]any
			if err := account.UnmarshalJSONField("preferences", &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("preferences = %#v, want %#v", got, want)
			}
			blank, err := app.FindRecordById("users", untouched)
			if err != nil {
				t.Fatal(err)
			}
			if raw := blank.GetString("preferences"); raw != "" && raw != "null" && raw != "{}" {
				t.Errorf("account without choices got preferences %s", raw)
			}
		})
	}
}
