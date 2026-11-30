package migrations

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

// ADR 0004: once every migration has run, each application collection lists
// id, plain fields, relations, then created and updated. A later migration that
// appends a field without calling orderFields fails here.
func TestEveryCollectionFollowsTheFieldOrder(t *testing.T) {
	t.Setenv("CONFIG_FILE", filepath.Join(t.TempDir(), "config.json"))
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ResetBootstrapState()
	if err := app.RunAppMigrations(); err != nil {
		t.Fatal(err)
	}

	collections, err := app.FindAllCollections()
	if err != nil {
		t.Fatal(err)
	}
	group := func(field core.Field) int {
		switch {
		case field.GetName() == core.FieldNameId:
			return 0
		case field.Type() == core.FieldTypeAutodate:
			return 3
		case field.Type() == core.FieldTypeRelation:
			return 2
		default:
			return 1
		}
	}
	for _, col := range collections {
		if col.System {
			continue
		}
		previous := 0
		for _, field := range col.Fields {
			if g := group(field); g < previous {
				t.Errorf("%s: field %q is out of order: %v", col.Name, field.GetName(), fieldNames(col.Fields))
				break
			} else {
				previous = g
			}
		}
		names := fieldNames(col.Fields)
		if created, updated := slices.Index(names, "created"), slices.Index(names, "updated"); created >= 0 && updated >= 0 && created > updated {
			t.Errorf("%s: created must come before updated: %v", col.Name, names)
		}
	}
}
