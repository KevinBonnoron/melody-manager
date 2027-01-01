package services

import (
	"context"
	"slices"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

// SearchLibrary searches the local database (tracks, albums, artists).
func SearchLibrary(app core.App, query string) []domain.SearchResult {
	var out []domain.SearchResult

	if recs, err := app.FindRecordsByFilter("tracks", "title ~ {:q}", "-created", 20, 0, dbx.Params{"q": query}); err == nil {
		for _, r := range recs {
			out = append(out, domain.SearchResult{
				Type: domain.ResultTrack, ID: r.Id, Title: r.GetString("title"),
				Source: r.GetString("source"), Origin: r.GetString("origin"),
				Duration: r.GetInt("duration"), InLibrary: true,
			})
		}
	}
	if recs, err := app.FindRecordsByFilter("albums", "name ~ {:q}", "-created", 20, 0, dbx.Params{"q": query}); err == nil {
		for _, r := range recs {
			out = append(out, domain.SearchResult{Type: domain.ResultAlbum, ID: r.Id, Title: r.GetString("name"), InLibrary: true})
		}
	}
	if recs, err := app.FindRecordsByFilter("artists", "name ~ {:q}", "-created", 20, 0, dbx.Params{"q": query}); err == nil {
		for _, r := range recs {
			out = append(out, domain.SearchResult{Type: domain.ResultArtist, ID: r.Id, Title: r.GetString("name"), InLibrary: true})
		}
	}
	return out
}

// ProviderError reports a provider that could not answer, in the shape the client renders as a
// "connect this source" prompt (ProviderError in src/shared/types/search-result.type.ts).
type ProviderError struct {
	Provider string `json:"provider"`
	Code     string `json:"code"`
}

const (
	codeCookiesRequired     = "COOKIES_REQUIRED"
	codeCredentialsRequired = "CREDENTIALS_REQUIRED"
)

func CanSearch(app core.App, userID string, mf providers.Manifest) bool {
	return len(mf.SearchTypes) > 0 && slices.Contains(mf.Features, "search") && pbx.ProviderUsable(app, userID, mf.ID, "search")
}

// SearchProviders searches one usable source, or all usable sources when source is empty.
func SearchProviders(ctx context.Context, app core.App, reg *providers.Registry, query string, typ domain.SearchResultType, userID, source string) ([]domain.SearchResult, []ProviderError, error) {
	var out []domain.SearchResult
	errs := make([]ProviderError, 0)
	for _, mf := range providers.Manifests() {
		if source != "" && mf.ID != source {
			continue
		}
		if !slices.Contains(mf.SearchTypes, string(typ)) || !CanSearch(app, userID, mf) {
			continue
		}
		s := reg.Searcher(mf.ID)
		if s == nil {
			continue
		}
		cfg := pbx.EffectiveConfig(app, userID, mf.ID)
		results, err := s.Search(ctx, query, typ, cfg)
		if err != nil {
			if code := authErrorCode(mf.ID, err); code != "" {
				errs = append(errs, ProviderError{Provider: mf.ID, Code: code})
				if source != "" {
					return nil, errs, nil
				}
			} else if source != "" {
				return nil, nil, err
			} else {
				app.Logger().Warn("provider search failed", "provider", mf.ID, "error", err)
			}
			continue
		}
		for i := range results {
			results[i].InLibrary = inLibrary(app, results[i].Origin)
		}
		if source != "" {
			return results, errs, nil
		}
		out = append(out, results...)
	}
	if source != "" {
		return nil, nil, ErrProviderUnavailable
	}
	return out, errs, nil
}

func SearchResults(results []domain.SearchResult) []map[string]any {
	mapped := make([]map[string]any, 0, len(results))
	for _, r := range results {
		m := map[string]any{
			"type":          string(r.Type),
			"provider":      r.Source,
			"origin":        r.Origin,
			"coverUrl":      r.CoverURL,
			"libraryStatus": map[string]any{"isInLibrary": r.InLibrary},
		}
		if r.Type == domain.ResultTrack {
			m["title"] = r.Title
			m["artist"] = r.Subtitle
			m["duration"] = r.Duration
		} else {
			m["name"] = r.Title
			if r.Type == domain.ResultAlbum {
				m["artist"] = r.Subtitle
			} else if r.Type == domain.ResultPlaylist {
				m["owner"] = r.Subtitle
			}
		}
		mapped = append(mapped, m)
	}
	return mapped
}

func authErrorCode(provider string, err error) string {
	msg := strings.ToLower(err.Error())
	switch provider {
	case "spotify":
		if strings.Contains(msg, "client") || strings.Contains(msg, "401") || strings.Contains(msg, "credential") {
			return codeCredentialsRequired
		}
	case "youtube", "soundcloud":
		if strings.Contains(msg, "sign in") || strings.Contains(msg, "cookie") || strings.Contains(msg, "bot") || strings.Contains(msg, "403") {
			return codeCookiesRequired
		}
	}
	return ""
}

func inLibrary(app core.App, sourceURL string) bool {
	if sourceURL == "" {
		return false
	}
	n, _ := app.CountRecords("tracks", dbx.NewExp("origin = {:u}", dbx.Params{"u": sourceURL}))
	return n > 0
}
