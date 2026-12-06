package migrations

import (
	"database/sql"
	"errors"

	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(addArtworkMissedAt, removeArtworkMissedAt)
}

var artworkCollections = []string{"albums", "artists"}

func addArtworkMissedAt(app core.App) error {
	for _, name := range artworkCollections {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			return err
		}
		if col.Fields.GetByName("artworkMissedAt") == nil {
			col.Fields.Add(&core.DateField{Name: "artworkMissedAt"})
		}
		col.Fields = orderFields(col.Fields)
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}

func removeArtworkMissedAt(app core.App) error {
	for _, name := range artworkCollections {
		col, err := app.FindCollectionByNameOrId(name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		col.Fields.RemoveByName("artworkMissedAt")
		if err := app.Save(col); err != nil {
			return err
		}
	}
	return nil
}
