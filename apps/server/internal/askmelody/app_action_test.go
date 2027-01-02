package askmelody

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAppActionRoleBoundary(t *testing.T) {
	for _, admin := range []bool{true, false} {
		for _, props := range []map[string]any{
			{"action": "adminUsers"},
			{"action": "open", "page": "adminUsers"},
			{"action": "open", "page": "adminSettings"},
		} {
			if validAppAction(props, admin) != admin {
				t.Errorf("unexpected access for admin=%t: %v", admin, props)
			}
		}
		schema, err := json.Marshal(appActionSchema(admin))
		if err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"adminUsers", "adminSettings"} {
			if strings.Contains(string(schema), action) != admin || strings.Contains(appActionInstructions(admin), action) != admin {
				t.Errorf("unexpected %s exposure for admin=%t", action, admin)
			}
		}
	}
}

func TestAppActionValidation(t *testing.T) {
	for _, props := range []map[string]any{
		{"action": "security"},
		{"action": "shares"},
		{"action": "open", "page": "stats"},
		{"action": "library", "tab": "playlists"},
		{"action": "source", "tab": "tracks"},
		{"action": "history", "period": "week"},
		{"action": "encore", "year": 2026.0},
		{"action": "language", "value": "browser"},
		{"action": "coverSize", "value": "large"},
		{"action": "showMetadata", "value": false},
	} {
		if !validAppAction(props, false) {
			t.Errorf("valid proposal rejected: %v", props)
		}
		props["id"] = "other"
		if validAppAction(props, true) {
			t.Errorf("accepted extra target: %v", props)
		}
	}
	for _, props := range []map[string]any{
		nil,
		{"action": []string{"signOut"}},
		{"action": "security", "password": "example"},
		{"action": "sources", "config": map[string]any{}},
		{"action": "open", "page": "https://example.test/"},
		{"action": "open", "page": "/admin/users"},
		{"action": "adminUsers", "role": "admin"},
		{"action": "library"},
		{"action": "source", "tab": "playlists"},
		{"action": "history", "period": "year"},
		{"action": "encore", "year": 2026.5},
		{"action": "encore", "year": 1970.0},
		{"action": "encore", "year": "2026"},
		{"action": "coverSize", "value": "comfortable"},
		{"action": "language", "value": "de"},
		{"action": "progressCursor", "value": "false"},
		{"action": "normalizeLoudness", "enabled": true},
		{"action": "loudnessTarget", "value": -1.0},
	} {
		if validAppAction(props, true) {
			t.Errorf("unsafe or malformed proposal accepted: %v", props)
		}
	}
}
