// Package hooks ports the PocketBase JS hooks (db/pb_hooks) to Go.
package hooks

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/pocketbase/dbx"
	validation "github.com/pocketbase/ozzo-validation/v4"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/auth"

	"github.com/KevinBonnoron/melody-manager/api/internal/config"
	"github.com/KevinBonnoron/melody-manager/api/internal/devices"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
	"github.com/KevinBonnoron/melody-manager/api/internal/watcher"
)

// roleForNewUser is the role an account is created with.
func roleForNewUser(existing int64, asked string) string {
	if existing == 0 {
		return "admin"
	}
	if asked == "" {
		return "user"
	}
	return asked
}

// mayRegister reports whether an account may be created by someone signing themselves up.
func mayRegister(existing int64, registrationAllowed bool) bool {
	return existing == 0 || registrationAllowed
}

// oauth2ProviderKey carries the provider of an OAuth2 sign-in into the account
// creation request PocketBase makes for it, which copies the event store.
const oauth2ProviderKey = "melodyOAuth2Provider"

// registrationOpen reports whether the settings let someone sign themselves up, through
// the sign-up form or, when viaOIDC, on their first OIDC sign-in.
func registrationOpen(cfg config.Config, viaOIDC bool) bool {
	return cfg.RegistrationAllowed || (viaOIDC && cfg.OIDCRegistrationAllowed)
}

// roleAfterUpdate is the role an account keeps after an update request.
func roleAfterUpdate(stored, asked, editorRole string, editingSomeoneElse bool) string {
	if editingSomeoneElse && editorRole == "admin" {
		return asked
	}
	return stored
}

// Register wires the lifecycle hooks onto the app.
func Register(app core.App, settings *config.Store) {
	app.OnRecordCreate("users").BindFunc(func(e *core.RecordEvent) error {
		return inTransaction(e, func(txApp core.App) error {
			count, err := txApp.CountRecords("users")
			if err != nil {
				return err
			}
			e.Record.Set("role", roleForNewUser(count, e.Record.GetString("role")))
			return e.Next()
		})
	})

	app.OnRecordCreateRequest("users").BindFunc(func(e *core.RecordRequestEvent) error {
		info, err := e.RequestInfo()
		if err != nil {
			return err
		}
		if _, err := readPreferencePatch(e.RequestEvent, info); err != nil {
			return err
		}
		if e.HasSuperuserAuth() || (e.Auth != nil && e.Auth.GetString("role") == "admin") {
			return e.Next()
		}

		e.Record.Set("role", "")
		provider, _ := e.Get(oauth2ProviderKey).(string)
		viaOIDC := info.Context == core.RequestInfoContextOAuth2 && provider == auth.NameOIDC
		return inRequestTransaction(e.RequestEvent, func(txApp core.App) error {
			count, err := txApp.CountRecords("users")
			if err != nil {
				return err
			}
			if !mayRegister(count, registrationOpen(settings.Get(), viaOIDC)) {
				return apis.NewForbiddenError("Registration is disabled", nil)
			}
			return e.Next()
		})
	})

	// PocketBase ignores an address the provider does not call verified, and the
	// account then fails on its required email with a generic error.
	app.OnRecordAuthWithOAuth2Request("users").BindFunc(func(e *core.RecordAuthWithOAuth2RequestEvent) error {
		e.Set(oauth2ProviderKey, e.ProviderName)
		if e.ProviderName != auth.NameOIDC {
			return e.Next()
		}
		if e.IsNewRecord && e.OAuth2User.Email == "" {
			return apis.NewBadRequestError("The provider sent no verified email address.", validation.Errors{
				core.FieldNameEmail: validation.NewError("validation_email_not_verified", "The provider did not call the email address verified."),
			})
		}
		// A sign-in reads the provider and picks its account before this hook, and a
		// link stores no issuer: both are checked again in the transaction that
		// writes the link, so a sign-in that overlapped an issuer change cannot link
		// or reach an account.
		return inRequestTransaction(e.RequestEvent, func(txApp core.App) error {
			users, err := txApp.FindCollectionByNameOrId(e.Collection.Id)
			if err != nil {
				return err
			}
			current, ok := users.OAuth2.GetProviderConfig(auth.NameOIDC)
			if !ok || !users.OAuth2.Enabled || pbx.OIDCIssuer(current.Extra) != pbx.OIDCIssuer(e.ProviderClient.Extra()) {
				return apis.NewBadRequestError("The OIDC provider changed during the sign-in.", nil)
			}
			account, err := oauth2Account(txApp, e)
			if err != nil {
				return err
			}
			if recordID(account) != recordID(e.Record) {
				return apis.NewBadRequestError("The OIDC provider changed during the sign-in.", nil)
			}
			return e.Next()
		})
	})

	app.OnRecordUpdate("users").BindFunc(func(e *core.RecordEvent) error {
		// Password resets and other auth flows save records outside the PATCH hook.
		e.Record.IgnoreUnchangedFields(true)
		return e.Next()
	})

	app.OnRecordUpdateRequest("users").BindFunc(func(e *core.RecordRequestEvent) error {
		info, err := e.RequestInfo()
		if err != nil {
			return err
		}
		patch, err := readPreferencePatch(e.RequestEvent, info)
		if err != nil {
			return err
		}

		return inRequestTransaction(e.RequestEvent, func(txApp core.App) error {
			id := e.Request.PathValue("id")
			user, err := txApp.FindRecordById("users", id)
			if err != nil {
				return err
			}

			// PocketBase loaded the form before the transaction. Rebase only submitted
			// fields so even password validation uses the latest original record.
			storedRole := user.GetString("role")
			for key := range info.Body {
				if key != "preferences" && e.Collection.Fields.GetByName(key) != nil {
					user.SetRaw(key, e.Record.GetRaw(key))
				}
			}
			if err := mergePreferences(user, patch); err != nil {
				return err
			}
			if _, asked := info.Body["role"]; asked && !e.HasSuperuserAuth() {
				editorRole := ""
				if e.Auth != nil {
					editorRole = e.Auth.GetString("role")
				}
				user.Set("role", roleAfterUpdate(storedRole, user.GetString("role"), editorRole, e.Auth != nil && e.Auth.Id != id))
				if storedRole == "admin" && user.GetString("role") != "admin" {
					if err := requireAnotherAdmin(txApp, id); err != nil {
						return err
					}
				}
			}
			e.Record = user
			return e.Next()
		})
	})

	app.OnRecordDeleteRequest("users").BindFunc(func(e *core.RecordRequestEvent) error {
		if e.Record.GetString("role") != "admin" {
			return e.Next()
		}

		return inRequestTransaction(e.RequestEvent, func(txApp core.App) error {
			if err := requireAnotherAdmin(txApp, e.Record.Id); err != nil {
				return err
			}
			return e.Next()
		})
	})

	app.OnRecordEnrich("users").BindFunc(func(e *core.RecordEnrichEvent) error {
		if e.RequestInfo != nil && e.RequestInfo.Auth != nil && e.RequestInfo.Auth.GetString("role") == "admin" {
			e.Record.IgnoreEmailVisibility(true)
		}
		return e.Next()
	})

	app.OnRecordAfterCreateSuccess("track_plays", "track_ratings").BindFunc(func(e *core.RecordEvent) error {
		if uid := e.Record.GetString("user"); uid != "" {
			go services.RefreshSmartPlaylists(e.App, uid)
		}
		return e.Next()
	})

	app.OnBootstrap().BindFunc(func(e *core.BootstrapEvent) error {
		if err := e.Next(); err != nil {
			return err
		}
		email := os.Getenv("PB_SUPERUSER_EMAIL")
		password := os.Getenv("PB_SUPERUSER_PASSWORD")
		if email == "" || password == "" {
			return nil
		}
		if n, _ := e.App.CountRecords(core.CollectionNameSuperusers); n > 0 {
			return nil
		}
		col, err := e.App.FindCollectionByNameOrId(core.CollectionNameSuperusers)
		if err != nil {
			return err
		}
		rec := core.NewRecord(col)
		rec.SetEmail(email)
		rec.SetPassword(password)
		return e.App.Save(rec)
	})

	app.OnRecordCreateRequest("provider_config").BindFunc(func(e *core.RecordRequestEvent) error {
		if err := validateProviderConfig(e.App, e.Record); err != nil {
			return err
		}
		return e.Next()
	})
	app.OnRecordUpdateRequest("provider_config").BindFunc(func(e *core.RecordRequestEvent) error {
		if err := validateProviderConfig(e.App, e.Record); err != nil {
			return err
		}
		return e.Next()
	})

	app.OnRecordCreateRequest("provider_settings").BindFunc(func(e *core.RecordRequestEvent) error {
		if !e.Record.GetBool("enabled") {
			return e.Next()
		}
		if err := validateEnabledProvider(e.App, e.Record.GetString("type")); err != nil {
			return err
		}
		return e.Next()
	})
	app.OnRecordUpdateRequest("provider_settings").BindFunc(func(e *core.RecordRequestEvent) error {
		if !e.Record.GetBool("enabled") {
			return e.Next()
		}
		if stored, err := e.App.FindRecordById("provider_settings", e.Record.Id); err == nil && stored.GetBool("enabled") {
			return e.Next()
		}
		if err := validateEnabledProvider(e.App, e.Record.GetString("type")); err != nil {
			return err
		}
		return e.Next()
	})

	app.OnRecordAfterCreateSuccess("provider_config").BindFunc(func(e *core.RecordEvent) error {
		watcher.Nudge()
		devices.Nudge()
		return e.Next()
	})
	app.OnRecordAfterUpdateSuccess("provider_config").BindFunc(func(e *core.RecordEvent) error {
		watcher.Nudge()
		devices.Nudge()
		return e.Next()
	})

	app.OnRecordAfterCreateSuccess("provider_settings").BindFunc(func(e *core.RecordEvent) error {
		devices.Nudge()
		return e.Next()
	})
	app.OnRecordAfterUpdateSuccess("provider_settings").BindFunc(func(e *core.RecordEvent) error {
		devices.Nudge()
		return e.Next()
	})
	app.OnRecordAfterDeleteSuccess("provider_settings").BindFunc(func(e *core.RecordEvent) error {
		devices.Nudge()
		return e.Next()
	})
	app.OnRecordAfterDeleteSuccess("provider_config").BindFunc(func(e *core.RecordEvent) error {
		watcher.Nudge()
		devices.Nudge()
		return e.Next()
	})

	app.OnRecordDelete("provider_config").BindFunc(func(e *core.RecordEvent) error {
		typ := e.Record.GetString("type")
		if !services.OwnsItsLibrary(typ) {
			return e.Next()
		}

		return inTransaction(e, func(txApp core.App) error {
			if err := e.Next(); err != nil {
				return err
			}

			n, err := services.DropSourceLibrary(txApp, typ)
			if err != nil {
				return err
			}
			txApp.Logger().Info("source library dropped", "source", typ, "tracks", n)
			return nil
		})
	})
}

// oauth2Account is the account PocketBase picks for an OAuth2 sign-in: the one
// linked to the provider's subject, else the signed-in one, else the one with
// the provider's email.
func oauth2Account(app core.App, e *core.RecordAuthWithOAuth2RequestEvent) (*core.Record, error) {
	link, err := app.FindFirstExternalAuthByExpr(dbx.HashExp{
		"collectionRef": e.Collection.Id,
		"provider":      e.ProviderName,
		"providerId":    e.OAuth2User.Id,
	})
	switch {
	case err == nil:
		return app.FindRecordById(e.Collection, link.RecordRef())
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	case e.Auth != nil && e.Auth.Collection().Id == e.Collection.Id:
		return e.Auth, nil
	case e.OAuth2User.Email == "":
		return nil, nil
	}
	account, err := app.FindAuthRecordByEmail(e.Collection.Id, e.OAuth2User.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return account, err
}

func recordID(record *core.Record) string {
	if record == nil {
		return ""
	}
	return record.Id
}

func inTransaction(e *core.RecordEvent, body func(core.App) error) error {
	original := e.App
	err := original.RunInTransaction(func(txApp core.App) error {
		e.App = txApp
		return body(txApp)
	})
	e.App = original
	return err
}

func inRequestTransaction(e *core.RequestEvent, body func(core.App) error) error {
	original := e.App
	err := original.RunInTransaction(func(txApp core.App) error {
		e.App = txApp
		return body(txApp)
	})
	e.App = original
	return err
}

func requireAnotherAdmin(app core.App, exceptID string) error {
	admins, err := app.CountRecords("users", dbx.NewExp("role = 'admin' AND id <> {:id}", dbx.Params{"id": exceptID}))
	if err != nil {
		return err
	}
	if admins == 0 {
		return apis.NewBadRequestError("The last administrator cannot be removed", nil)
	}
	return nil
}

func validateProviderConfig(app core.App, rec *core.Record) error {
	typ := rec.GetString("type")
	if err := checkSpeakerAddresses(rec); err != nil {
		return err
	}

	settings, err := app.FindFirstRecordByFilter("provider_settings", "type = {:t}", dbx.Params{"t": typ})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !settings.GetBool("enabled") {
		return nil
	}

	var config map[string]any
	_ = rec.UnmarshalJSONField("config", &config)
	return checkRequiredConfig(typ, config)
}

func checkSpeakerAddresses(rec *core.Record) error {
	var config map[string]any
	_ = rec.UnmarshalJSONField("config", &config)
	raw, ok := config[services.SpeakerField]
	if !ok {
		return nil
	}

	encoded, err := json.Marshal(raw)
	if err != nil {
		return apis.NewBadRequestError("speakers must be a list of addresses", nil)
	}

	var speakers []services.Speaker
	if err := json.Unmarshal(encoded, &speakers); err != nil {
		return apis.NewBadRequestError("speakers must be a list of addresses", nil)
	}

	trimmed := false
	seen := make(map[string]bool, len(speakers))
	for i := range speakers {
		address := strings.TrimSpace(speakers[i].Address)
		if !services.ValidSpeakerAddress(address) {
			return apis.NewBadRequestError(fmt.Sprintf("%q is not an IPv4 address", speakers[i].Address), nil)
		}
		if seen[address] {
			return apis.NewBadRequestError(fmt.Sprintf("%q is listed twice", address), nil)
		}
		seen[address] = true
		if address != speakers[i].Address {
			speakers[i].Address = address
			trimmed = true
		}
	}

	if trimmed {
		config[services.SpeakerField] = speakers
		rec.Set("config", config)
	}

	return nil
}

func validateEnabledProvider(app core.App, typ string) error {
	var config map[string]any
	rec, err := app.FindFirstRecordByFilter("provider_config", "type = {:t}", dbx.Params{"t": typ})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if rec != nil {
		_ = rec.UnmarshalJSONField("config", &config)
	}
	return checkRequiredConfig(typ, config)
}

func checkRequiredConfig(typ string, config map[string]any) error {
	mf, ok := providers.ManifestFor(typ)
	if !ok {
		return nil
	}
	for _, field := range mf.ConfigSchema {
		if !field.Required {
			continue
		}
		if v, ok := config[field.Name].(string); !ok || strings.TrimSpace(v) == "" {
			return apis.NewBadRequestError(fmt.Sprintf("%s is required for %s", field.Label, mf.ID), nil)
		}
	}
	return nil
}
