package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	validation "github.com/pocketbase/ozzo-validation/v4"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/auth"
	"github.com/pocketbase/pocketbase/tools/router"

	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
)

const oidcDiscoveryTimeout = 10 * time.Second

// oidcSettings is the admin-facing view of the users collection's OIDC
// provider. The client secret is write-only: an empty one keeps the stored one.
type oidcSettings struct {
	Enabled      bool   `json:"enabled"`
	DisplayName  string `json:"displayName"`
	Issuer       string `json:"issuer"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
	HasSecret    bool   `json:"hasSecret"`
}

type oidcDiscovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

func registerOIDC(g *router.RouterGroup[*core.RequestEvent]) {
	g.GET("/auth/oidc", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		users, err := e.App.FindCollectionByNameOrId("users")
		if err != nil {
			return e.InternalServerError("the users collection is missing", err)
		}
		return e.JSON(http.StatusOK, oidcSettingsOf(users))
	})

	g.PUT("/auth/oidc", func(e *core.RequestEvent) error {
		if !isAdmin(e) {
			return e.ForbiddenError("admin only", nil)
		}
		var body oidcSettings
		if err := e.BindBody(&body); err != nil {
			return e.BadRequestError("invalid body", err)
		}
		body.Issuer = strings.TrimSpace(body.Issuer)
		body.ClientID = strings.TrimSpace(body.ClientID)
		body.DisplayName = strings.TrimSpace(body.DisplayName)

		var discovery oidcDiscovery
		if body.Enabled {
			users, err := e.App.FindCollectionByNameOrId("users")
			if err != nil {
				return e.InternalServerError("the users collection is missing", err)
			}
			stored, _ := users.OAuth2.GetProviderConfig(auth.NameOIDC)
			if err := requireOIDCFields(body, stored); err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(e.Request.Context(), oidcDiscoveryTimeout)
			defer cancel()
			discovery, err = discoverOIDC(ctx, body.Issuer)
			if err != nil {
				e.App.Logger().Warn("OIDC discovery failed", "issuer", body.Issuer, "error", err)
				return e.BadRequestError("The provider configuration could not be read.", validation.Errors{
					"issuer": validation.NewError("validation_oidc_discovery_failed", err.Error()),
				})
			}
		}

		// The stored configuration is read again here: another save may have
		// replaced it during discovery, and the links to drop depend on it.
		var saved oidcSettings
		err := e.App.RunInTransaction(func(txApp core.App) error {
			users, err := txApp.FindCollectionByNameOrId("users")
			if err != nil {
				return err
			}
			stored, _ := users.OAuth2.GetProviderConfig(auth.NameOIDC)
			providers := slices.DeleteFunc(slices.Clone(users.OAuth2.Providers), func(p core.OAuth2ProviderConfig) bool {
				return p.Name == auth.NameOIDC
			})

			issuer := ""
			if body.Enabled {
				if err := requireOIDCFields(body, stored); err != nil {
					return err
				}
				secret := body.ClientSecret
				if secret == "" {
					secret = stored.ClientSecret
				}
				issuer = discovery.Issuer
				providers = append(providers, core.OAuth2ProviderConfig{
					Name:         auth.NameOIDC,
					ClientId:     body.ClientID,
					ClientSecret: secret,
					AuthURL:      discovery.AuthorizationEndpoint,
					TokenURL:     discovery.TokenEndpoint,
					UserInfoURL:  discovery.UserinfoEndpoint,
					DisplayName:  body.DisplayName,
					Extra: map[string]any{
						"issuers": []string{discovery.Issuer},
						"jwksURL": discovery.JWKSURI,
					},
				})
			}

			users.OAuth2.Providers = providers
			switch {
			case body.Enabled:
				users.OAuth2.Enabled = true
			case len(providers) == 0:
				users.OAuth2.Enabled = false
			}

			// A link holds only the provider name and the subject, so subjects of an
			// issuer that is no longer configured could sign in as someone else.
			if pbx.OIDCIssuer(stored.Extra) != issuer {
				if err := deleteOIDCLinks(txApp, users); err != nil {
					return err
				}
			}
			if err := txApp.Save(users); err != nil {
				return e.BadRequestError("The OIDC settings are invalid.", err)
			}
			saved = oidcSettingsOf(users)
			return nil
		})
		if err != nil {
			if apiErr, ok := errors.AsType[*router.ApiError](err); ok {
				return apiErr
			}
			return e.InternalServerError("the OIDC settings could not be saved", err)
		}
		return e.JSON(http.StatusOK, saved)
	})
}

func requireOIDCFields(body oidcSettings, stored core.OAuth2ProviderConfig) error {
	missing := validation.Errors{}
	if body.Issuer == "" {
		missing["issuer"] = validation.ErrRequired
	}
	if body.ClientID == "" {
		missing["clientId"] = validation.ErrRequired
	}
	if body.ClientSecret == "" && stored.ClientSecret == "" {
		missing["clientSecret"] = validation.ErrRequired
	}
	if len(missing) > 0 {
		return router.NewBadRequestError("The issuer, client ID and client secret are required.", missing)
	}
	return nil
}

func deleteOIDCLinks(app core.App, users *core.Collection) error {
	links, err := app.FindAllExternalAuthsByCollection(users)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.Provider() != auth.NameOIDC {
			continue
		}
		if err := app.Delete(link); err != nil {
			return err
		}
	}
	return nil
}

func oidcSettingsOf(users *core.Collection) oidcSettings {
	cfg, ok := users.OAuth2.GetProviderConfig(auth.NameOIDC)
	if !ok {
		return oidcSettings{}
	}
	return oidcSettings{
		Enabled:     users.OAuth2.Enabled,
		DisplayName: cfg.DisplayName,
		Issuer:      pbx.OIDCIssuer(cfg.Extra),
		ClientID:    cfg.ClientId,
		HasSecret:   cfg.ClientSecret != "",
	}
}

func discoverOIDC(ctx context.Context, issuer string) (oidcDiscovery, error) {
	var discovery oidcDiscovery
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(issuer, "/")+"/.well-known/openid-configuration", nil)
	if err != nil {
		return discovery, err
	}
	req.Header.Set("Accept", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return discovery, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return discovery, fmt.Errorf("discovery document answered %s", res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&discovery); err != nil {
		return discovery, fmt.Errorf("discovery document unreadable: %w", err)
	}
	if discovery.AuthorizationEndpoint == "" || discovery.TokenEndpoint == "" {
		return discovery, errors.New("discovery document has no authorization or token endpoint")
	}
	if discovery.Issuer == "" {
		discovery.Issuer = issuer
	}
	return discovery, nil
}
