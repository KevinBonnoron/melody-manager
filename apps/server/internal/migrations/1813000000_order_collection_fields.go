package migrations

import (
	"slices"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// Collections created or extended before ADR 0004 still list relations before
// plain fields, or fields after their timestamps. Put every application
// collection in the documented order; PocketBase's own system collections are
// left as PocketBase defines them.
func init() {
	m.Register(orderCollectionFields, nil)
}

func orderCollectionFields(app core.App) error {
	collections, err := app.FindAllCollections()
	if err != nil {
		return err
	}
	for _, col := range collections {
		if col.System {
			continue
		}
		ordered := orderFields(col.Fields)
		if slices.Equal(fieldNames(ordered), fieldNames(col.Fields)) {
			continue
		}
		col.Fields = ordered
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}

func fieldNames(fields core.FieldsList) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.GetName()
	}
	return names
}
