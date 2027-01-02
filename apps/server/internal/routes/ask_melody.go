package routes

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/KevinBonnoron/melody-manager/api/internal/askmelody"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

const askMelodyConsentVersion = "v2:"

func loadAskMelodyConfig(app core.App) (askmelody.Config, *core.Param, error) {
	var cfg askmelody.Config
	param := &core.Param{}
	err := app.ModelQuery(param).Model("askMelody", param)
	if errors.Is(err, sql.ErrNoRows) {
		param.Id = "askMelody"
		return cfg, param, nil
	}
	if err == nil {
		err = json.Unmarshal(param.Value, &cfg)
		if cfg.Revision == "" {
			cfg.Revision = param.Updated.String()
		}
		if !strings.HasPrefix(cfg.Revision, askMelodyConsentVersion) {
			cfg.Revision = askMelodyConsentVersion + cfg.Revision
		}
	}
	return cfg, param, err
}

func askEnabled(cfg askmelody.Config) bool {
	return cfg.BaseURL != "" && !cfg.Disabled
}

func askSettings(cfg askmelody.Config) map[string]any {
	settings := map[string]any{"enabled": askEnabled(cfg), "baseUrl": cfg.BaseURL, "model": cfg.Model, "hasKey": cfg.APIKey != ""}
	if cfg.NativeTools != nil {
		settings["nativeTools"] = *cfg.NativeTools
	}
	return settings
}

type askMelodySettingsInput struct {
	Enabled     *bool   `json:"enabled"`
	BaseURL     string  `json:"baseUrl"`
	Model       string  `json:"model"`
	APIKey      *string `json:"apiKey"`
	NativeTools *bool   `json:"nativeTools"`
}

func readAskMelodySettings(e *core.RequestEvent) (askMelodySettingsInput, error) {
	var body askMelodySettingsInput
	if !isAdmin(e) {
		return body, e.ForbiddenError("admin only", nil)
	}
	if err := decodeAskRequest(e, 16<<10, &body); err != nil || body.Enabled == nil {
		return body, e.BadRequestError("Invalid Ask Melody settings.", nil)
	}
	if body.BaseURL != "" || body.Model != "" || body.APIKey != nil {
		base, err := url.Parse(strings.TrimSpace(body.BaseURL))
		body.Model = strings.TrimSpace(body.Model)
		if err != nil || base.Hostname() == "" || (base.Scheme != "https" && base.Scheme != "http") ||
			base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
			return body, e.BadRequestError("A valid API base URL is required.", nil)
		}
		body.BaseURL = strings.TrimRight(base.String(), "/")
	}
	return body, nil
}

func (body askMelodySettingsInput) config(stored askmelody.Config) askmelody.Config {
	cfg := askmelody.Config{BaseURL: body.BaseURL, Model: body.Model, Disabled: !*body.Enabled}
	if body.APIKey != nil {
		cfg.APIKey = strings.TrimSpace(*body.APIKey)
	} else if cfg.BaseURL == stored.BaseURL {
		cfg.APIKey = stored.APIKey
	}
	cfg.NativeTools = body.NativeTools
	if cfg.NativeTools == nil && cfg.BaseURL == stored.BaseURL && cfg.Model == stored.Model && cfg.APIKey == stored.APIKey {
		cfg.NativeTools = stored.NativeTools
	}
	return cfg
}

func askMelodyDraft(e *core.RequestEvent) (askmelody.Config, error) {
	body, err := readAskMelodySettings(e)
	if err != nil {
		return askmelody.Config{}, err
	}
	if !*body.Enabled || body.BaseURL == "" {
		return askmelody.Config{}, e.BadRequestError("A connection is required.", nil)
	}
	stored, _, err := loadAskMelodyConfig(e.App)
	if err != nil {
		return askmelody.Config{}, e.InternalServerError("Could not load Ask Melody settings.", nil)
	}
	return body.config(stored), nil
}

func listAskMelodyModels(e *core.RequestEvent) error {
	cfg, err := askMelodyDraft(e)
	if err != nil {
		return err
	}
	models, err := cfg.Models(e.Request.Context())
	if err != nil {
		return e.Error(http.StatusBadGateway, "Could not list models.", nil)
	}
	e.Response.Header().Set("Cache-Control", "no-store")
	return e.JSON(http.StatusOK, map[string]any{"models": models})
}

func (limits *askLimits) testAskMelodyConfig(e *core.RequestEvent) error {
	cfg, err := askMelodyDraft(e)
	if err != nil {
		return err
	}
	if cfg.Model == "" {
		return e.BadRequestError("A model is required.", nil)
	}
	if err := limits.start(e); err != nil {
		return err
	}
	defer limits.finish(e.Auth.Id)
	native, err := cfg.Test(e.Request.Context())
	if err != nil {
		return askMelodyFailure(e, err)
	}
	return e.JSON(http.StatusOK, map[string]bool{"success": true, "nativeTools": native})
}

func saveAskMelodyConfig(e *core.RequestEvent) error {
	body, err := readAskMelodySettings(e)
	if err != nil {
		return err
	}
	if body.BaseURL != "" && body.Model == "" {
		return e.BadRequestError("A model is required.", nil)
	}
	return persistAskMelodyConfig(e, body, nil)
}

func connectOpenRouter(e *core.RequestEvent) error {
	if !isAdmin(e) {
		return e.ForbiddenError("admin only", nil)
	}
	var body struct {
		Code         string  `json:"code"`
		CodeVerifier string  `json:"codeVerifier"`
		Revision     *string `json:"revision"`
	}
	if decodeAskRequest(e, 8<<10, &body) != nil || strings.TrimSpace(body.Code) == "" || len(body.CodeVerifier) < 43 || len(body.CodeVerifier) > 128 || body.Revision == nil {
		return e.BadRequestError("Invalid OpenRouter authorization.", nil)
	}
	stored, _, err := loadAskMelodyConfig(e.App)
	if err != nil {
		return e.InternalServerError("Could not load Ask Melody settings.", nil)
	}
	if *body.Revision != stored.Revision {
		return e.Error(http.StatusConflict, "Ask Melody settings changed during authorization.", nil)
	}
	cfg, err := askmelody.ConnectOpenRouter(e.Request.Context(), body.Code, body.CodeVerifier)
	if err != nil {
		return e.Error(http.StatusBadGateway, "Could not connect OpenRouter.", nil)
	}
	return persistAskMelodyConfig(e, askMelodySettingsInput{Enabled: new(!stored.Disabled), BaseURL: cfg.BaseURL, Model: cfg.Model, APIKey: &cfg.APIKey}, body.Revision)
}

func persistAskMelodyConfig(e *core.RequestEvent, body askMelodySettingsInput, expected *string) error {
	var cfg askmelody.Config
	err := e.App.RunInTransaction(func(tx core.App) error {
		stored, param, err := loadAskMelodyConfig(tx)
		if err != nil {
			return err
		}
		if expected != nil && *expected != stored.Revision {
			return e.Error(http.StatusConflict, "Ask Melody settings changed during authorization.", nil)
		}
		if body.BaseURL == "" {
			if stored.BaseURL == "" {
				return e.BadRequestError("Configure Ask Melody first.", nil)
			}
			cfg = stored
			cfg.Disabled = !*body.Enabled
		} else {
			cfg = body.config(stored)
		}
		cfg.Revision = stored.Revision
		if expected != nil || cfg.Revision == "" || cfg.BaseURL != stored.BaseURL || cfg.Model != stored.Model || cfg.APIKey != stored.APIKey || cfg.Disabled != stored.Disabled {
			cfg.Revision = askMelodyConsentVersion + rand.Text()
		}
		param.Value, err = json.Marshal(cfg)
		if err != nil {
			return err
		}
		return tx.Save(param)
	})
	if err != nil {
		if apiErr, ok := errors.AsType[*router.ApiError](err); ok {
			return apiErr
		}
		return e.InternalServerError("Could not save Ask Melody settings.", nil)
	}
	return e.JSON(http.StatusOK, askSettings(cfg))
}

func registerAskMelody(g *router.RouterGroup[*core.RequestEvent], reg *providers.Registry) {
	g.GET("/ask-melody/settings", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		cfg, _, err := loadAskMelodyConfig(e.App)
		if err != nil {
			return e.InternalServerError("Could not load Ask Melody settings.", nil)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		return e.JSON(http.StatusOK, askSettings(cfg))
	})
	g.PUT("/ask-melody/settings", saveAskMelodyConfig)
	g.DELETE("/ask-melody/settings", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		err := e.App.RunInTransaction(func(tx core.App) error {
			_, param, err := loadAskMelodyConfig(tx)
			if err != nil || param.IsNew() {
				return err
			}
			return tx.Delete(param)
		})
		if err != nil {
			return e.InternalServerError("Could not delete Ask Melody settings.", nil)
		}
		return e.NoContent(http.StatusNoContent)
	})
	limits := &askLimits{active: make(map[string]bool), fullAt: make(map[string]time.Time)}
	g.POST("/ask-melody/settings/test", limits.testAskMelodyConfig)
	g.POST("/ask-melody/settings/openrouter", connectOpenRouter)
	g.POST("/ask-melody/settings/models", listAskMelodyModels)
	g.GET("/ask-melody", func(e *core.RequestEvent) error {
		cfg, _, err := loadAskMelodyConfig(e.App)
		if err != nil {
			return e.InternalServerError("Could not load Ask Melody settings.", nil)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		return e.JSON(http.StatusOK, map[string]any{"configured": askEnabled(cfg), "revision": cfg.Revision})
	})
	g.POST("/ask-melody", func(e *core.RequestEvent) error {
		cfg, _, err := loadAskMelodyConfig(e.App)
		if err != nil {
			return e.InternalServerError("Could not load Ask Melody settings.", nil)
		}
		if !askEnabled(cfg) {
			return e.Error(http.StatusServiceUnavailable, "Ask Melody is not configured.", nil)
		}
		var body askmelody.Request
		if err := decodeAskRequest(e, 256<<10, &body); err != nil {
			return e.BadRequestError("Invalid Ask Melody request.", nil)
		}
		if body.Revision == "" || body.Revision != cfg.Revision {
			return e.Error(http.StatusConflict, "The Ask Melody provider or model has changed.", nil)
		}
		if err := limits.start(e); err != nil {
			return err
		}
		defer limits.finish(e.Auth.Id)
		result, err := cfg.Ask(e.Request.Context(), e.App, reg, userID(e), isAdmin(e), body)
		switch {
		case errors.Is(err, askmelody.ErrPrompt):
			return e.BadRequestError("Invalid Ask Melody request.", nil)
		case errors.Is(err, askmelody.ErrContext):
			return e.Error(http.StatusGone, "Start a new conversation.", nil)
		case err != nil:
			return askMelodyFailure(e, err)
		}
		e.Response.Header().Set("Cache-Control", "no-store")
		return e.JSON(http.StatusOK, result)
	})
}

func decodeAskRequest(e *core.RequestEvent, limit int64, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(e.Response, e.Request.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("expected a single JSON object")
	}
	return nil
}

func askMelodyFailure(e *core.RequestEvent, err error) error {
	if errors.Is(err, askmelody.ErrBusy) {
		return e.TooManyRequestsError("Ask Melody is busy. Try again shortly.", nil)
	}
	e.App.Logger().Warn("Ask Melody request failed", "reason", err.Error())
	return e.Error(http.StatusBadGateway, "Ask Melody could not get a valid response from the provider.", nil)
}
