package askmelody

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

type libraryMode int

const (
	libraryPrivate libraryMode = iota
	libraryAsk
	librarySearch
)

var searchKinds = []string{"track", "album", "artist", "playlist"}

var themeChoices = map[string][]string{
	"theme":  {"melody", "studio", "vinyl", "prism"},
	"mode":   {"light", "dark", "system"},
	"accent": {"violet", "fuchsia", "rose", "orange", "amber", "lime", "emerald", "cyan", "sky"},
}

type playerValue struct {
	action string
	max    int
}

type playerControls struct {
	actions      []string
	values       []playerValue
	instructions string
	formats      [librarySearch + 1]json.RawMessage
}

var webControls = newPlayerControls(
	[]string{"shuffleOn", "shuffleOff", "clearQueue", "mute", "unmute", "queue", "devices", "audioFormat"},
	[]playerValue{{"volume", 100}, {"seekTo", 86400}},
	webInstructions,
)

var cliControls = newPlayerControls(
	[]string{"stop", "search", "help", "commands", "playSelection", "openSelection", "switchFocus", "likeSelection", "dislikeSelection", "quit"},
	[]playerValue{{"seekTo", 86400}},
	cliInstructions,
)

func newPlayerControls(extra []string, values []playerValue, guidance string) *playerControls {
	actions := append([]string{
		"like", "dislike", "clearRating", "pause", "resume", "next", "previous",
		"seekForward", "seekBackward", "repeatOne", "repeatAll", "repeatOff",
	}, extra...)
	controls := &playerControls{
		actions:      actions,
		values:       values,
		instructions: instructions + "\nPlayer actions with only the action property: " + strings.Join(actions, ", ") + ". " + guidance,
	}
	for mode := range controls.formats {
		controls.formats[mode] = buildFormat(libraryMode(mode), controls)
	}
	return controls
}

func (p *playerControls) valid(props map[string]any) bool {
	action, ok := props["action"].(string)
	if !ok {
		return false
	}
	if len(props) == 1 {
		return slices.Contains(p.actions, action)
	}
	value, ok := props["value"].(float64)
	if len(props) != 2 || !ok || value < 0 || value != float64(int(value)) {
		return false
	}
	for _, spec := range p.values {
		if action == spec.action {
			return value <= float64(spec.max)
		}
	}
	return false
}

func buildFormat(mode libraryMode, controls *playerControls) json.RawMessage {
	type schema = map[string]any
	object := func(properties schema, required ...string) schema {
		result := schema{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			result["required"] = required
		}
		return result
	}
	block := func(kind string, props schema) schema {
		return object(schema{"type": schema{"const": kind}, "props": props}, "type", "props")
	}
	integer := func(min, max int) schema {
		return schema{"type": "integer", "minimum": min, "maximum": max}
	}
	name := schema{"type": "string", "minLength": 1, "maxLength": 200}
	names := schema{"type": "array", "items": name, "minItems": 1, "maxItems": 12}
	suggestions := object(schema{"names": schema{"type": "array", "items": name, "minItems": 1, "maxItems": 6}}, "names")
	lookup := schema{"anyOf": []schema{
		object(schema{"query": name, "artist": name}, "query"),
		object(schema{"artist": name}, "artist"),
	}}
	playlist := object(schema{
		"title": name, "artists": names, "genres": names, "album": name, "track": name,
		"fromYear": integer(1000, 2999), "toYear": integer(1000, 2999), "liked": schema{"type": "boolean"},
		"limit": integer(1, 100), "minutes": integer(1, 480),
		"order": schema{"enum": []string{"shuffle", "recent", "popular", "forgotten"}},
	}, "title")
	theme := schema{}
	for key, choices := range themeChoices {
		theme[key] = schema{"enum": choices}
	}
	player := object(schema{"action": schema{"enum": controls.actions}}, "action")
	if len(controls.values) > 0 {
		options := []schema{player}
		for _, spec := range controls.values {
			options = append(options, object(schema{
				"action": schema{"const": spec.action}, "value": integer(0, spec.max),
			}, "action", "value"))
		}
		player = schema{"anyOf": options}
	}
	item := schema{"anyOf": []schema{
		block("Text", object(schema{"text": schema{"type": "string", "minLength": 1, "maxLength": 2000}}, "text")),
		block("Artists", schema{"anyOf": []schema{suggestions, object(schema{"query": name}, "query")}}),
		block("Albums", schema{"anyOf": []schema{suggestions, lookup}}),
		block("Tracks", lookup),
		block("ExternalSearch", object(schema{"query": name, "kind": schema{"enum": searchKinds}, "source": name}, "query")),
		block("Stats", object(schema{"focus": schema{"enum": []string{"overview", "artists", "genres", "albums", "tracks"}}}, "focus")),
		block("Player", player),
		block("Theme", object(theme)),
		block("Playlist", playlist),
	}}
	reply := object(schema{"blocks": schema{"type": "array", "minItems": 1, "maxItems": 4, "items": item}}, "blocks")
	switch mode {
	case libraryAsk:
		request := object(schema{"requestLibraryAccess": schema{"const": true}}, "requestLibraryAccess")
		reply = schema{"anyOf": []schema{reply, request}}
	case librarySearch:
		search := object(schema{
			"query": name, "artist": name, "album": name, "genre": name,
			"fromYear": integer(1000, 2999), "toYear": integer(1000, 2999), "offset": integer(0, 2147483647),
		})
		reply = schema{"anyOf": []schema{reply, object(schema{"searchLibrary": search}, "searchLibrary")}}
	}
	format, err := json.Marshal(schema{"type": "json_schema", "json_schema": schema{"name": "ask_melody", "schema": reply}})
	if err != nil {
		panic(err)
	}
	return format
}

func (a *answer) valid(controls *playerControls) bool {
	if len(a.Blocks) < 1 || len(a.Blocks) > 4 {
		return false
	}
	for i, block := range a.Blocks {
		switch block.Type {
		case "Text":
			if len(block.Props) != 1 || !nonempty(block.Props["text"]) || utf8.RuneCountInString(block.Props["text"].(string)) > 2000 {
				return false
			}
		case "Artists", "Albums", "Tracks":
			if !validMusicLookup(block.Type, block.Props) {
				return false
			}
		case "ExternalSearch":
			if !validExternalSearch(block.Props) || slices.ContainsFunc(a.Blocks[:i], func(previous Block) bool {
				return previous.Type == "ExternalSearch" && maps.Equal(previous.Props, block.Props)
			}) {
				return false
			}
		case "Player":
			if !controls.valid(block.Props) {
				return false
			}
		case "Theme":
			if block.Props == nil {
				return false
			}
			for key, value := range block.Props {
				choice, ok := value.(string)
				if !ok || !slices.Contains(themeChoices[key], choice) {
					return false
				}
			}
		case "Stats":
			if block.Props == nil || len(block.Props) > 1 {
				return false
			}
			if len(block.Props) != 0 {
				switch block.Props["focus"] {
				case "overview", "artists", "genres", "albums", "tracks":
				default:
					return false
				}
			}
		case "Playlist":
			if !nonempty(block.Props["title"]) {
				return false
			}
			for key, value := range block.Props {
				if !validPlaylistProp(key, value) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func nonempty(value any) bool {
	s, ok := value.(string)
	return ok && strings.TrimSpace(s) != ""
}

func validNames(names []any, limit int) bool {
	if len(names) > limit {
		return false
	}
	for _, name := range names {
		if !nonempty(name) || utf8.RuneCountInString(name.(string)) > 200 {
			return false
		}
	}
	return true
}

func validExternalSearch(props map[string]any) bool {
	query, _ := props["query"].(string)
	if strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > 200 {
		return false
	}
	kind := "track"
	fields := 1
	if value, ok := props["kind"]; ok {
		kind, _ = value.(string)
		if !slices.Contains(searchKinds, kind) {
			return false
		}
		fields++
	}
	if value, ok := props["source"]; ok {
		source, _ := value.(string)
		mf := providers.ManifestByID(source)
		if mf == nil || !slices.Contains(mf.SearchTypes, kind) {
			return false
		}
		fields++
	}
	return len(props) == fields
}

func validMusicLookup(kind string, props map[string]any) bool {
	if names, ok := props["names"].([]any); ok {
		return kind != "Tracks" && len(props) == 1 && len(names) > 0 && validNames(names, 6)
	}
	for key, value := range props {
		if (key != "query" && (key != "artist" || kind == "Artists")) || !nonempty(value) || utf8.RuneCountInString(value.(string)) > 200 {
			return false
		}
	}
	return len(props) > 0
}

func validPlaylistProp(key string, value any) bool {
	switch key {
	case "title", "album", "track":
		return nonempty(value) && utf8.RuneCountInString(value.(string)) <= 200
	case "artists", "genres":
		names, ok := value.([]any)
		return ok && validNames(names, 12)
	case "liked":
		_, ok := value.(bool)
		return ok
	case "order":
		return value == "shuffle" || value == "recent" || value == "popular" || value == "forgotten"
	case "limit", "minutes", "fromYear", "toYear":
		n, ok := value.(float64)
		if !ok || n != float64(int(n)) {
			return false
		}
		switch key {
		case "limit":
			return n >= 1 && n <= 100
		case "minutes":
			return n >= 1 && n <= 480
		default:
			return n >= 1000 && n <= 2999
		}
	}
	return false
}

type libraryQuery map[string]any

func (search libraryQuery) valid() bool {
	if search == nil {
		return false
	}
	for key, value := range search {
		switch key {
		case "query", "artist", "album", "genre":
			if !nonempty(value) || utf8.RuneCountInString(value.(string)) > 200 {
				return false
			}
		case "fromYear", "toYear":
			if !validPlaylistProp(key, value) {
				return false
			}
		case "offset":
			n, ok := value.(float64)
			if !ok || n < 0 || n > 2147483647 || n != float64(int(n)) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
