package pbx

import (
	"slices"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
)

func newProviderApp(t *testing.T) (*tests.TestApp, *core.Collection, *core.Collection) {
	t.Helper()

	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	settings := core.NewBaseCollection("provider_settings")
	settings.Fields.Add(&core.TextField{Name: "type", Required: true}, &core.BoolField{Name: "enabled"})
	configs := core.NewBaseCollection("provider_config")
	configs.Fields.Add(&core.TextField{Name: "type", Required: true}, &core.JSONField{Name: "config", MaxSize: 2_000_000})
	for _, collection := range []*core.Collection{settings, configs} {
		if err := app.Save(collection); err != nil {
			t.Fatal(err)
		}
	}
	return app, settings, configs
}

func saveConfig(t *testing.T, app core.App, collection *core.Collection, typ string, config map[string]any) *core.Record {
	t.Helper()

	record := core.NewRecord(collection)
	record.Set("type", typ)
	record.Set("config", config)
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	return record
}

func TestAFailedConfigReadSaysSoAndIsNotKept(t *testing.T) {
	app, err := tests.NewTestApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)

	if _, err := ReadServerConfig(app, "local"); err == nil {
		t.Fatal("reading a config the database cannot give reported no error")
	}

	configs := core.NewBaseCollection("provider_config")
	configs.Fields.Add(&core.TextField{Name: "type", Required: true}, &core.JSONField{Name: "config"})
	if err := app.Save(configs); err != nil {
		t.Fatal(err)
	}
	saveConfig(t, app, configs, "local", map[string]any{"path": "/music"})

	cfg, err := ReadServerConfig(app, "local")
	if err != nil || cfg["path"] != "/music" {
		t.Fatalf("read after the database came back = %v, %v; want /music", cfg, err)
	}
}

func TestServerConfigFollowsRecordChanges(t *testing.T) {
	app, settings, configs := newProviderApp(t)

	if EffectiveConfig(app, "", "local").String("path") != "" {
		t.Fatal("no config record should read as empty")
	}
	if got := MissingConfig(app, "local")["import"]; !slices.Equal(got, []string{"path"}) {
		t.Fatalf("missing = %v, want [path]", got)
	}

	record := saveConfig(t, app, configs, "local", map[string]any{"path": "/music"})
	if got := EffectiveConfig(app, "", "local").String("path"); got != "/music" {
		t.Fatalf("path after create = %q, want /music", got)
	}
	if got := MissingConfig(app, "local"); got != nil {
		t.Fatalf("missing after create = %v, want none", got)
	}

	record.Set("config", map[string]any{"path": "/other"})
	if err := app.Save(record); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveConfig(app, "", "local").String("path"); got != "/other" {
		t.Fatalf("path after update = %q, want /other", got)
	}

	if err := app.Delete(record); err != nil {
		t.Fatal(err)
	}
	if got := EffectiveConfig(app, "", "local").String("path"); got != "" {
		t.Fatalf("path after delete = %q, want empty", got)
	}
	if got := MissingConfig(app, "local")["import"]; !slices.Equal(got, []string{"path"}) {
		t.Fatalf("missing after delete = %v, want [path]", got)
	}

	if ProviderEnabled(app, "local") {
		t.Fatal("a provider without settings must not be enabled")
	}
	setting := core.NewRecord(settings)
	setting.Set("type", "local")
	setting.Set("enabled", true)
	if err := app.Save(setting); err != nil {
		t.Fatal(err)
	}
	if !ProviderEnabled(app, "local") {
		t.Fatal("provider should be enabled after create")
	}
	setting.Set("enabled", false)
	if err := app.Save(setting); err != nil {
		t.Fatal(err)
	}
	if ProviderEnabled(app, "local") {
		t.Fatal("provider should be disabled after update")
	}
	setting.Set("enabled", true)
	if err := app.Save(setting); err != nil {
		t.Fatal(err)
	}
	if !ProviderEnabled(app, "local") {
		t.Fatal("provider should be enabled again")
	}
	if err := app.Delete(setting); err != nil {
		t.Fatal(err)
	}
	if ProviderEnabled(app, "local") {
		t.Fatal("provider should not be enabled after its settings are deleted")
	}
}

func TestServerConfigSeesWritesOfItsTransaction(t *testing.T) {
	app, settings, configs := newProviderApp(t)

	saveConfig(t, app, configs, "local", map[string]any{"path": "/music"})
	if got := EffectiveConfig(app, "", "local").String("path"); got != "/music" {
		t.Fatalf("path = %q, want /music", got)
	}
	if ProviderEnabled(app, "local") {
		t.Fatal("provider should start disabled")
	}

	err := app.RunInTransaction(func(txApp core.App) error {
		record, err := txApp.FindFirstRecordByFilter("provider_config", "type = 'local'")
		if err != nil {
			return err
		}
		record.Set("config", map[string]any{"path": "/changed"})
		if err := txApp.Save(record); err != nil {
			return err
		}
		if got := EffectiveConfig(txApp, "", "local").String("path"); got != "/changed" {
			t.Errorf("path inside the transaction = %q, want /changed", got)
		}

		setting := core.NewRecord(settings)
		setting.Set("type", "local")
		setting.Set("enabled", true)
		if err := txApp.Save(setting); err != nil {
			return err
		}
		if !ProviderEnabled(txApp, "local") {
			t.Error("provider should be enabled inside the transaction")
		}
		if got := EffectiveConfig(app, "", "local").String("path"); got != "/music" {
			t.Errorf("path outside the transaction = %q, want the committed /music", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := EffectiveConfig(app, "", "local").String("path"); got != "/changed" {
		t.Fatalf("path after commit = %q, want /changed", got)
	}
	if !ProviderEnabled(app, "local") {
		t.Fatal("provider should be enabled after commit")
	}
}

func TestServerConfigHandsOutCopies(t *testing.T) {
	app, _, configs := newProviderApp(t)

	saveConfig(t, app, configs, "sonos", map[string]any{
		"name":     "kept",
		"speakers": []any{map[string]any{"address": "10.0.0.2", "enabled": true}},
	})

	got := ServerConfig(app, "sonos")
	got["name"] = "mutated"
	got["speakers"].([]any)[0].(map[string]any)["address"] = "mutated"
	effective := EffectiveConfig(app, "", "sonos")
	effective["name"] = "mutated"

	again := ServerConfig(app, "sonos")
	if again["name"] != "kept" {
		t.Fatalf("name = %v, want kept", again["name"])
	}
	if address := again["speakers"].([]any)[0].(map[string]any)["address"]; address != "10.0.0.2" {
		t.Fatalf("speaker address = %v, want 10.0.0.2", address)
	}
}
