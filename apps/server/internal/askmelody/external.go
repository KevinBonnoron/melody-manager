package askmelody

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
)

func External(ctx context.Context, app core.App, reg *providers.Registry, userID string, block Block) map[string]any {
	props := maps.Clone(block.Props)
	query := strings.TrimSpace(props["query"].(string))
	source, _ := props["source"].(string)
	kind := domain.ResultTrack
	if value, ok := props["kind"].(string); ok {
		kind = domain.SearchResultType(value)
	}

	results, failures, err := services.SearchProviders(ctx, app, reg, query, kind, userID, source)
	if errors.Is(err, services.ErrProviderUnavailable) {
		props["error"] = "unavailable"
		return props
	}
	results = slices.DeleteFunc(results, func(r domain.SearchResult) bool {
		return r.Type != kind || source != "" && r.Source != source
	})
	if err != nil || len(results) == 0 && len(failures) > 0 {
		props["error"] = "error"
	} else {
		props["results"] = services.SearchResults(results)
	}
	return props
}
