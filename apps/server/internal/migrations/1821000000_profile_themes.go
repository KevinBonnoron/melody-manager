package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func announceProfileThemes(app core.App) error {
	_, err := app.DB().NewQuery(`
		UPDATE users SET preferences = json_insert(
			CASE WHEN preferences IS NULL OR preferences IN ('', 'null') THEN '{}' ELSE preferences END,
			'$.seen.profileThemes', json('false')
		)
	`).Execute()
	return err
}

func init() {
	m.Register(announceProfileThemes, nil)
}
