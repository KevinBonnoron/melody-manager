package askmelody

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pocketbase/pocketbase/core"
)

var ErrPrompt = errors.New("invalid Ask Melody request")

type Request struct {
	Revision string `json:"revision"`
	Prompt   string `json:"prompt"`
	Context  string `json:"context"`
}

type Response struct {
	Blocks  []Block `json:"blocks,omitempty"`
	Context string  `json:"context,omitempty"`
}

func (cfg Config) Ask(ctx context.Context, app core.App, userID string, request Request) (*Response, error) {
	prompt := strings.TrimSpace(request.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 1000 {
		return nil, ErrPrompt
	}
	scope := []byte(userID + "\x00" + cfg.Revision)
	h, err := resume(request.Context, scope)
	if err != nil {
		return nil, err
	}
	system := instructions
	messages := make([]message, 1, len(h.Prompts)+3)
	for _, text := range h.Prompts {
		messages = append(messages, message{Role: "user", Content: text})
	}
	if h.Previous != "" {
		messages = append(messages, message{Role: "assistant", Content: h.Previous})
	}
	messages = append(messages, message{Role: "user", Content: prompt})
	catalog := NewCatalog(app, userID)
	var result Response
	messages[0] = message{Role: "system", Content: system}
	response, err := cfg.complete(ctx, messages)
	if err != nil {
		return nil, err
	}
	result.Blocks = response.Blocks
	slices.SortStableFunc(result.Blocks, func(a, b Block) int {
		if (a.Type == "Text") == (b.Type == "Text") {
			return 0
		}
		if a.Type == "Text" {
			return -1
		}
		return 1
	})
	// Seal the model's proposal before adding any private results for the UI.
	result.Context, err = h.next(scope, prompt, &answer{Blocks: result.Blocks})
	if err != nil {
		return nil, err
	}
	for i, block := range result.Blocks {
		switch block.Type {
		case "Artists", "Albums", "Tracks":
			result.Blocks[i].Props, err = catalog.Music(block)
		}
		if err != nil {
			return nil, err
		}
	}
	return &result, nil
}
