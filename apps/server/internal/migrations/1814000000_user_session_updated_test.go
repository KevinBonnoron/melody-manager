package migrations

import (
	"testing"

	"github.com/pocketbase/pocketbase/core"
)

func TestUserSessionUpdatedBackfillsAndFollowsSaves(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ResetBootstrapState()

	sessions := core.NewBaseCollection("user_sessions")
	sessions.Fields.Add(
		&core.TextField{Name: "ipAddress"},
		&core.DateField{Name: "expiresAt"},
		&core.AutodateField{Name: "created", OnCreate: true},
	)
	if err := app.Save(sessions); err != nil {
		t.Fatal(err)
	}
	existing := core.NewRecord(sessions)
	existing.Set("ipAddress", "::1")
	if err := app.Save(existing); err != nil {
		t.Fatal(err)
	}
	const opened = "2026-01-01 00:00:00.000Z"
	if _, err := app.DB().NewQuery("UPDATE user_sessions SET created = {:c}").Bind(map[string]any{"c": opened}).Execute(); err != nil {
		t.Fatal(err)
	}

	if err := addUserSessionUpdated(app); err != nil {
		t.Fatal(err)
	}

	record, err := app.FindRecordById("user_sessions", existing.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got := record.GetDateTime("updated").String(); got != opened {
		t.Fatalf("existing session updated = %q, want its creation time %q", got, opened)
	}

	// A token refresh saves the session again to push expiresAt forward.
	record.Set("expiresAt", "2027-01-01 00:00:00.000Z")
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	refreshed, err := app.FindRecordById("user_sessions", existing.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !refreshed.GetDateTime("updated").After(refreshed.GetDateTime("created")) {
		t.Fatalf("a refresh did not move updated past created: created=%s updated=%s", refreshed.GetDateTime("created"), refreshed.GetDateTime("updated"))
	}
}
