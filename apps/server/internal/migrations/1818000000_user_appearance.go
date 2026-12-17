package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// addUserAppearance gives each account the appearance it picks, and the
// language it reads the interface in. Every field starts empty, which the
// client reads as "never chosen" and fills from what the browser had
// remembered. A language of "browser" is a deliberate choice to follow the
// browser, which a remembered language must not overwrite.
func addUserAppearance(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}

	choices := []*core.SelectField{
		{Name: "theme", MaxSelect: 1, Values: []string{"dark", "light", "system"}},
		{Name: "accent", MaxSelect: 1, Values: []string{"violet", "fuchsia", "rose", "orange", "amber", "lime", "emerald", "cyan", "sky"}},
		{Name: "progressShape", MaxSelect: 1, Values: []string{"bars", "columns", "wave", "plain"}},
		{Name: "progressCursor", MaxSelect: 1, Values: []string{"on", "off"}},
		{Name: "waveStyle", MaxSelect: 1, Values: []string{"filled", "stroked"}},
		{Name: "language", MaxSelect: 1, Values: []string{"en", "fr", "browser"}},
	}
	for _, field := range choices {
		if users.Fields.GetByName(field.Name) == nil {
			users.Fields.Add(field)
		}
	}
	users.Fields = orderFields(users.Fields)
	return app.Save(users)
}

func init() {
	m.Register(addUserAppearance, nil)
}
