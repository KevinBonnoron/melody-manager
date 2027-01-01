package askmelody

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

var format = buildFormat()

func buildFormat() json.RawMessage {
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
	name := schema{"type": "string", "minLength": 1, "maxLength": 200}
	suggestions := object(schema{"names": schema{"type": "array", "items": name, "minItems": 1, "maxItems": 6}}, "names")
	lookup := schema{"anyOf": []schema{
		object(schema{"query": name, "artist": name}, "query"),
		object(schema{"artist": name}, "artist"),
	}}
	item := schema{"anyOf": []schema{
		block("Text", object(schema{"text": schema{"type": "string", "minLength": 1, "maxLength": 2000}}, "text")),
		block("Artists", schema{"anyOf": []schema{suggestions, object(schema{"query": name}, "query")}}),
		block("Albums", schema{"anyOf": []schema{suggestions, lookup}}),
		block("Tracks", lookup),
	}}
	reply := object(schema{"blocks": schema{"type": "array", "minItems": 1, "maxItems": 4, "items": item}}, "blocks")
	format, err := json.Marshal(schema{"type": "json_schema", "json_schema": schema{"name": "ask_melody", "schema": reply}})
	if err != nil {
		panic(err)
	}
	return format
}

func (a *answer) valid() bool {
	if len(a.Blocks) < 1 || len(a.Blocks) > 4 {
		return false
	}
	for _, block := range a.Blocks {
		switch block.Type {
		case "Text":
			if len(block.Props) != 1 || !nonempty(block.Props["text"]) || utf8.RuneCountInString(block.Props["text"].(string)) > 2000 {
				return false
			}
		case "Artists", "Albums", "Tracks":
			if !validMusicLookup(block.Type, block.Props) {
				return false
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
