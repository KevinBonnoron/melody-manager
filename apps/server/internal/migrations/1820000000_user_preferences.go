package migrations

import (
	"encoding/json"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func migrateUserPreferences(app core.App) error {
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}

	choices := []struct{ column, section, key string }{
		{"theme", "appearance", "mode"},
		{"skin", "appearance", "theme"},
		{"accent", "appearance", "accent"},
		{"density", "appearance", "density"},
		{"progressShape", "playback", "progressShape"},
		{"progressCursor", "playback", "progressCursor"},
		{"waveStyle", "playback", "waveStyle"},
		{"libraryTab", "library", "defaultTab"},
		{"coverSize", "library", "coverSize"},
		{"showMetadata", "library", "showMetadata"},
		{"language", "regional", "language"},
		{"dateFormat", "regional", "dateFormat"},
	}
	columns := []string{"id"}
	for _, choice := range choices {
		if users.Fields.GetByName(choice.column) != nil {
			columns = append(columns, choice.column)
		}
	}
	var rows []dbx.NullStringMap
	if err := app.DB().Select(columns...).From("users").All(&rows); err != nil {
		return err
	}

	for _, column := range columns[1:] {
		users.Fields.RemoveByName(column)
	}
	users.Fields.Add(&core.JSONField{Name: "preferences", MaxSize: 8192})
	users.Fields = orderFields(users.Fields)
	if err := app.Save(users); err != nil {
		return err
	}

	for _, row := range rows {
		preferences := map[string]map[string]any{}
		for _, choice := range choices {
			raw := row[choice.column].String
			if raw == "" {
				continue
			}
			var value any = raw
			switch choice.column {
			case "progressCursor":
				value = raw == "on"
			case "showMetadata":
				value = raw == "show"
			}
			if preferences[choice.section] == nil {
				preferences[choice.section] = map[string]any{}
			}
			preferences[choice.section][choice.key] = value
		}
		if len(preferences) == 0 {
			continue
		}
		data, err := json.Marshal(preferences)
		if err != nil {
			return err
		}
		_, err = app.DB().NewQuery("UPDATE users SET preferences = {:preferences} WHERE id = {:id}").
			Bind(dbx.Params{"preferences": string(data), "id": row["id"].String}).Execute()
		if err != nil {
			return err
		}
	}
	return nil
}

func init() {
	m.Register(migrateUserPreferences, nil)
}
