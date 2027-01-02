package askmelody

import "slices"

var appPanels = []string{
	"account", "security", "appearance", "playback", "librarySettings", "region",
	"tasks", "shares", "sources", "devices", "quickSearch", "toggleSidebar", "signOut",
}

var appPages = []string{"home", "library", "search", "history", "stats", "encore", "profile", "shares", "sources", "devices"}
var appTabs = []string{"all", "artists", "albums", "tracks", "playlists"}
var appSwitches = []string{"showMetadata", "progressCursor", "normalizeLoudness"}

var appChoices = []struct {
	action string
	field  string
	values []string
}{
	{"library", "tab", appTabs},
	{"source", "tab", []string{"all", "artists", "albums", "tracks"}},
	{"history", "period", []string{"all", "today", "week", "month"}},
	{"defaultTab", "value", appTabs},
	{"coverSize", "value", []string{"auto", "small", "medium", "large"}},
	{"density", "value", []string{"auto", "compact", "comfortable"}},
	{"language", "value", []string{"browser", "en", "fr"}},
	{"dateFormat", "value", []string{"auto", "dmy", "mdy", "iso"}},
	{"progressShape", "value", []string{"auto", "bars", "columns", "wave", "plain"}},
	{"waveStyle", "value", []string{"filled", "stroked"}},
	{"loudnessTarget", "value", []string{"quiet", "normal", "loud"}},
}

func appActionSchema(admin bool) map[string]any {
	type schema = map[string]any
	panels, pages := appPanels, appPages
	if admin {
		panels = slices.Concat(panels, []string{"adminUsers"})
		pages = slices.Concat(pages, []string{"adminUsers", "adminSettings"})
	}
	variant := func(actions []string, field string, spec schema) schema {
		properties := schema{"action": schema{"enum": actions}}
		required := []string{"action"}
		if field != "" {
			properties[field] = spec
			required = append(required, field)
		}
		return schema{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	}
	options := []schema{
		variant(panels, "", nil),
		variant([]string{"open"}, "page", schema{"enum": pages}),
		variant(appSwitches, "value", schema{"type": "boolean"}),
		variant([]string{"encore"}, "year", schema{"type": "integer", "minimum": 1971, "maximum": 9999}),
	}
	for _, choice := range appChoices {
		options = append(options, variant([]string{choice.action}, choice.field, schema{"enum": choice.values}))
	}
	return schema{"anyOf": options}
}

func validAppAction(props map[string]any, admin bool) bool {
	action, _ := props["action"].(string)
	if len(props) == 1 {
		return slices.Contains(appPanels, action) || admin && action == "adminUsers"
	}
	if len(props) != 2 {
		return false
	}
	switch action {
	case "open":
		page, _ := props["page"].(string)
		return slices.Contains(appPages, page) || admin && (page == "adminUsers" || page == "adminSettings")
	case "encore":
		year, ok := props["year"].(float64)
		return ok && year >= 1971 && year <= 9999 && year == float64(int(year))
	}
	if slices.Contains(appSwitches, action) {
		_, ok := props["value"].(bool)
		return ok
	}
	for _, choice := range appChoices {
		if choice.action == action {
			value, _ := props[choice.field].(string)
			return slices.Contains(choice.values, value)
		}
	}
	return false
}

func appActionInstructions(admin bool) string {
	guidance := `Use AppAction for app navigation, management and preference proposals. Only the user's click or form submission acts. Do not claim completion or infer current values or results. Never solicit or include passwords, credentials, addresses, IDs, share links or private settings; people choose targets and enter details locally.
For a screen use {"action":"open","page":"stats"} (activity = history). Use {"action":"library","tab":"albums"} for liked items/playlists or {"action":"source","tab":"tracks"} to choose a music source locally. For listening history and filters use {"action":"history","period":"week"} (all, today, week or month); for a year recap use {"action":"encore","year":2026}. quickSearch opens search and URL import.
For tasks including clearing completed tasks, shares including copy/revoke, sources including connection changes, devices (speaker management, not player output), account (name/photo), security (password or sessions), region, appearance (including reset), playback, librarySettings or signOut, use the action alone, e.g. {"action":"security"}.
For a specific preference use action and value, e.g. {"action":"language","value":"fr"}, {"action":"coverSize","value":"large"}, {"action":"showMetadata","value":false}. For waveStyle first offer progressShape wave; plain progress has no progressCursor. loudnessTarget quiet/normal/loud = -18/-14/-11 LUFS and requires normalizeLoudness.`
	if admin {
		guidance += ` For this administrator, use {"action":"adminUsers"} for managing users and roles, {"action":"open","page":"adminSettings"} for registration, OIDC, server or Ask Melody configuration, sources for provider setup, scans or missing artwork, devices for discovery and speaker configuration.`
	}
	return guidance
}
