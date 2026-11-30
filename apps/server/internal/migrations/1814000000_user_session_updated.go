package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// A session is saved again on every token refresh, which pushes expiresAt
// forward, so updated tells when the device last refreshed. Sessions opened
// before the field existed start from their creation time rather than empty.
func init() {
	m.Register(addUserSessionUpdated, func(app core.App) error {
		sessions, err := app.FindCollectionByNameOrId("user_sessions")
		if err != nil {
			return nil
		}
		sessions.Fields.RemoveByName("updated")
		return app.Save(sessions)
	})
}

func addUserSessionUpdated(app core.App) error {
	sessions, err := app.FindCollectionByNameOrId("user_sessions")
	if err != nil {
		return err
	}
	if sessions.Fields.GetByName("updated") == nil {
		sessions.Fields.Add(&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true})
	}
	sessions.Fields = orderFields(sessions.Fields)
	if err := app.Save(sessions); err != nil {
		return err
	}
	_, err = app.DB().NewQuery("UPDATE user_sessions SET updated = created WHERE updated = '' OR updated IS NULL").Execute()
	return err
}
