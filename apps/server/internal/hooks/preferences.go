package hooks

import (
	"maps"
	"slices"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

type preferences map[string]map[string]any

var preferenceChoices = map[string]map[string][]any{
	"appearance": {
		"mode":    {"light", "dark", "system"},
		"theme":   {"melody", "studio", "vinyl", "prism"},
		"accent":  {"violet", "fuchsia", "rose", "orange", "amber", "lime", "emerald", "cyan", "sky"},
		"density": {"auto", "compact", "comfortable"},
	},
	"playback": {
		"progressShape":  {"auto", "bars", "wave", "columns", "plain"},
		"progressCursor": {true, false},
		"waveStyle":      {"filled", "stroked"},
	},
	"library": {
		"defaultTab":   {"all", "artists", "albums", "playlists", "tracks"},
		"coverSize":    {"auto", "small", "medium", "large"},
		"showMetadata": {true, false},
	},
	"regional": {
		"language":   {"en", "fr", "browser"},
		"dateFormat": {"auto", "dmy", "mdy", "iso"},
	},
	"seen": {
		"profileThemes":     {true, false},
		"askMelody":         {true, false},
		"askMelodySettings": {true, false},
	},
}

func readPreferencePatch(e *core.RequestEvent, info *core.RequestInfo) (preferences, error) {
	if _, supplied := info.Body["preferences"]; !supplied {
		return nil, nil
	}

	// PocketBase has already coerced JSON-looking strings in RequestInfo.Body.
	var body struct {
		Preferences preferences `json:"preferences,case:strict" form:"preferences"`
	}
	if err := e.BindBody(&body); err != nil || body.Preferences == nil {
		return nil, apis.NewBadRequestError("Preferences must be an object of sections.", err)
	}
	for section, values := range body.Preferences {
		choices, ok := preferenceChoices[section]
		if !ok || values == nil {
			return nil, apis.NewBadRequestError("Invalid preferences section.", nil)
		}
		for key, value := range values {
			if !slices.Contains(choices[key], value) {
				return nil, apis.NewBadRequestError("Invalid preference in "+section+".", nil)
			}
		}
	}
	return body.Preferences, nil
}

func mergePreferences(user *core.Record, patch preferences) error {
	if len(patch) == 0 {
		return nil
	}
	var current preferences
	if err := user.UnmarshalJSONField("preferences", &current); err != nil {
		return err
	}
	if current == nil {
		user.Set("preferences", patch)
		return nil
	}
	for section, values := range patch {
		if current[section] == nil {
			current[section] = values
		} else {
			maps.Copy(current[section], values)
		}
	}
	user.Set("preferences", current)
	return nil
}
