package askmelody

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
	"github.com/KevinBonnoron/melody-manager/api/internal/services"
)

var ErrPrompt = errors.New("invalid Ask Melody request")

const maxLibrarySearches = 4

type Request struct {
	Client   string `json:"client"`
	Revision string `json:"revision"`
	Prompt   string `json:"prompt"`
	Context  string `json:"context,omitempty"`
}

type Response struct {
	Blocks   []Block  `json:"blocks"`
	Context  string   `json:"context"`
	Activity []Lookup `json:"activity,omitempty"`
}

type Lookup struct {
	Search map[string]any `json:"search"`
	Total  int            `json:"total"`
}

func (cfg Config) Ask(ctx context.Context, app core.App, reg *providers.Registry, userID string, admin bool, request Request) (*Response, error) {
	prompt := strings.TrimSpace(request.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 1000 {
		return nil, ErrPrompt
	}
	controls := webControls
	switch request.Client {
	case "cli":
		controls = cliControls
		if admin {
			controls = cliAdminControls
		}
	case "web":
		if admin {
			controls = adminControls
		}
	default:
		return nil, ErrPrompt
	}
	scope := []byte(userID + "\x00" + cfg.Revision)
	h, err := resume(request.Context, scope)
	if err != nil {
		return nil, err
	}
	messages := make([]message, 1, len(h.Prompts)+3)
	messages[0] = message{Role: "system", Content: controls.instructions + externalSources(app, userID)}
	for _, text := range h.Prompts {
		messages = append(messages, message{Role: "user", Content: text})
	}
	if h.Previous != "" {
		messages = append(messages, message{Role: "assistant", Content: h.Previous})
	}
	messages = append(messages, message{Role: "user", Content: prompt})
	catalog := NewCatalog(app, userID)
	result, err := cfg.respond(ctx, controls, catalog, messages)
	if err != nil {
		return nil, err
	}
	result.Blocks = uniqueSelections(result.Blocks)
	h.continueRanking(result.Blocks)
	slices.SortStableFunc(result.Blocks, func(a, b Block) int {
		if (a.Type == "Text") == (b.Type == "Text") {
			return 0
		}
		if a.Type == "Text" {
			return -1
		}
		return 1
	})
	result.Blocks = uniqueSelections(result.Blocks)
	// Seal the model's proposal before adding any private results for the UI.
	result.Context, err = h.next(scope, prompt, &answer{Blocks: result.Blocks})
	if err != nil {
		return nil, err
	}
	for i, block := range result.Blocks {
		switch block.Type {
		case "Theme":
			delete(block.Props, "show")
		case "Artists", "Albums":
			result.Blocks[i].Props, err = catalog.Music(block)
		case "Tracks":
			delete(block.Props, "scope")
			result.Blocks[i].Props, err = catalog.trackCard(block)
		case "Playlist":
			result.Blocks[i].Props, err = catalog.Selection(block)
		case "Stats":
			result.Blocks[i].Props, err = Stats(app, userID, block)
		case "ExternalSearch":
			result.Blocks[i].Props = External(ctx, app, reg, userID, block)
		}
		if err != nil {
			return nil, err
		}
	}
	return &result, nil
}

func playCountOrder(order any) bool {
	return order == "popular" || order == "leastPlayed"
}

func rankedTracks(block Block) bool {
	return block.Type == "Tracks" && playCountOrder(block.Props["order"])
}

func sameAlbumSelection(lookup, ranking map[string]any) bool {
	album, _ := ranking["album"].(string)
	if album == "" {
		return false
	}
	for _, key := range []string{"artists", "genres", "fromYear", "toYear", "liked", "minutes"} {
		if !reflect.DeepEqual(lookup[key], ranking[key]) {
			return false
		}
	}
	if lookup["album"] == ranking["album"] {
		return lookup["track"] == ranking["track"]
	}
	// Some providers repeat the album title as a preliminary track search.
	title, _ := lookup["track"].(string)
	return lookup["album"] == nil && title != "" && normalizeFilter(title) == normalizeFilter(album) &&
		(ranking["track"] == nil || ranking["track"] == title)
}

func uniqueSelections(blocks []Block) []Block {
	if len(blocks) < 2 {
		return blocks
	}
	kept := blocks[:0]
	for _, block := range blocks {
		if block.Type == "Tracks" {
			if slices.ContainsFunc(kept, func(other Block) bool {
				return other.Type == block.Type && reflect.DeepEqual(other.Props, block.Props)
			}) {
				continue
			}
			if block.Props["order"] == nil && slices.ContainsFunc(blocks, func(other Block) bool {
				return rankedTracks(other) && sameAlbumSelection(block.Props, other.Props)
			}) {
				continue
			}
		}
		kept = append(kept, block)
	}
	return kept
}

func externalSources(app core.App, userID string) string {
	var sources strings.Builder
	for _, mf := range providers.Manifests() {
		if !services.CanSearch(app, userID, mf) {
			continue
		}
		sources.WriteString("\n- " + mf.Name + " (id: " + mf.ID + "): " + strings.Join(mf.SearchTypes, ", "))
	}
	if sources.Len() == 0 {
		return "\nNo external music sources are connected."
	}
	return "\nConnected external music sources and searchable kinds:" + sources.String()
}
