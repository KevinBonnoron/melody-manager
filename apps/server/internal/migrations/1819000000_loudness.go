package migrations

import (
	"database/sql"
	"errors"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// addLoudness gives each track the loudness measured on its audio, zero until
// it has been measured, and each account whether it wants playback evened out
// and to which level. A target of zero is the default one.
func addLoudness(app core.App) error {
	added := map[string][]core.Field{
		"tracks": {
			&core.NumberField{Name: "loudness"},
			&core.NumberField{Name: "loudnessPeak"},
		},
		"users": {
			&core.BoolField{Name: "normalizeLoudness"},
			&core.NumberField{Name: "loudnessTarget"},
		},
	}
	for _, name := range []string{"tracks", "users"} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		for _, field := range added[name] {
			if col.Fields.GetByName(field.GetName()) == nil {
				col.Fields.Add(field)
			}
		}
		col.Fields = orderFields(col.Fields)
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}

func removeLoudness(app core.App) error {
	removed := map[string][]string{
		"tracks": {"loudness", "loudnessPeak"},
		"users":  {"normalizeLoudness", "loudnessTarget"},
	}
	for _, name := range []string{"tracks", "users"} {
		col, err := app.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		for _, field := range removed[name] {
			col.Fields.RemoveByName(field)
		}
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}

func init() {
	m.Register(addLoudness, removeLoudness)
}
