package askmelody

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var invalidLibraryName = regexp.MustCompile(`(?i)://|^//|^www\.|^(javascript|data|mailto|file|spotify):|\p{Cc}`)

func validLibraryName(value any) bool {
	name, ok := value.(string)
	trimmed := strings.TrimSpace(name)
	return ok && trimmed != "" && utf8.RuneCountInString(name) <= 200 && !invalidLibraryName.MatchString(trimmed)
}

func validLibraryTarget(value any, kinds ...string) bool {
	target, ok := value.(map[string]any)
	kind, _ := target["kind"].(string)
	if !ok || !slices.Contains(kinds, kind) {
		return false
	}
	if target["current"] == true {
		return kind != "playlist" && len(target) == 2
	}
	return validLibraryName(target["name"]) && (len(target) == 2 || len(target) == 3 && (kind == "track" || kind == "album") && validLibraryName(target["artist"]))
}

func validLibraryAction(props map[string]any, admin bool) bool {
	target := props["target"]
	all := func() bool { return validLibraryTarget(target, "track", "album", "artist", "playlist") }
	switch props["action"] {
	case "play", "shuffle", "addToQueue", "playNext", "like", "dislike", "clearRating":
		return len(props) == 2 && all()
	case "share":
		return len(props) == 2 && validLibraryTarget(target, "track")
	case "createPlaylist":
		for key, value := range props {
			if key != "action" && !(key == "name" && validLibraryName(value)) && !(key == "target" && all()) {
				return false
			}
		}
		return true
	case "editPlaylist", "deletePlaylist":
		return len(props) == 2 && validLibraryName(props["playlist"])
	case "renamePlaylist":
		return len(props) == 3 && validLibraryName(props["playlist"]) && validLibraryName(props["name"])
	case "addToPlaylist":
		return len(props) == 3 && validLibraryName(props["playlist"]) && all()
	case "removeFromPlaylist":
		return len(props) == 3 && validLibraryName(props["playlist"]) && validLibraryTarget(target, "track")
	case "moveInPlaylist":
		position, ok := props["position"].(float64)
		return len(props) == 4 && validLibraryName(props["playlist"]) && validLibraryTarget(target, "track") && ok && position >= 1 && position <= 9999 && position == float64(int(position))
	case "edit", "delete":
		return admin && len(props) == 2 && validLibraryTarget(target, "track", "album", "artist")
	case "download", "resync", "check":
		return admin && len(props) == 2 && validLibraryTarget(target, "album")
	case "fetchArtwork":
		return admin && len(props) == 2 && validLibraryTarget(target, "album", "artist")
	case "merge":
		return admin && len(props) == 3 && validLibraryTarget(target, "album", "artist") && validLibraryTarget(props["other"], target.(map[string]any)["kind"].(string))
	}
	return false
}

func libraryActionSchema(admin bool) map[string]any {
	type schema = map[string]any
	object := func(properties schema, required ...string) schema {
		return schema{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	}
	name := schema{"type": "string", "minLength": 1, "maxLength": 200}
	target := func(kinds ...string) schema {
		var names, credits, current []string
		for _, kind := range kinds {
			if kind == "track" || kind == "album" {
				credits = append(credits, kind)
			} else {
				names = append(names, kind)
			}
			if kind != "playlist" {
				current = append(current, kind)
			}
		}
		var options []schema
		if len(credits) > 0 {
			options = append(options, object(schema{"kind": schema{"enum": credits}, "name": name, "artist": name}, "kind", "name"))
		}
		if len(names) > 0 {
			options = append(options, object(schema{"kind": schema{"enum": names}, "name": name}, "kind", "name"))
		}
		if len(current) > 0 {
			options = append(options, object(schema{"kind": schema{"enum": current}, "current": schema{"const": true}}, "kind", "current"))
		}
		return schema{"anyOf": options}
	}
	all := target("track", "album", "artist", "playlist")
	track := target("track")
	var options []schema
	variant := func(actions []string, fields schema, required ...string) {
		fields["action"] = schema{"enum": actions}
		options = append(options, object(fields, append([]string{"action"}, required...)...))
	}
	variant([]string{"play", "shuffle", "addToQueue", "playNext", "like", "dislike", "clearRating"}, schema{"target": all}, "target")
	variant([]string{"share"}, schema{"target": track}, "target")
	variant([]string{"createPlaylist"}, schema{"name": name, "target": all})
	variant([]string{"editPlaylist", "deletePlaylist"}, schema{"playlist": name}, "playlist")
	variant([]string{"renamePlaylist"}, schema{"playlist": name, "name": name}, "playlist", "name")
	variant([]string{"addToPlaylist"}, schema{"playlist": name, "target": all}, "playlist", "target")
	variant([]string{"removeFromPlaylist"}, schema{"playlist": name, "target": track}, "playlist", "target")
	variant([]string{"moveInPlaylist"}, schema{"playlist": name, "target": track, "position": schema{"type": "integer", "minimum": 1, "maximum": 9999}}, "playlist", "target", "position")
	if admin {
		variant([]string{"edit", "delete"}, schema{"target": target("track", "album", "artist")}, "target")
		variant([]string{"download", "resync", "check"}, schema{"target": target("album")}, "target")
		variant([]string{"fetchArtwork"}, schema{"target": target("album", "artist")}, "target")
		for _, kind := range []string{"album", "artist"} {
			item := target(kind)
			variant([]string{"merge"}, schema{"target": item, "other": item}, "target", "other")
		}
	}
	return schema{"anyOf": options}
}

func libraryActionInstructions(admin bool) string {
	guidance := `LibraryAction proposes a local action for user confirmation; never claim it ran. Use exact user-provided names, never URLs, IDs or guessed names. target is {"kind":"track","name":"Song","artist":"Band"} (artist optional for tracks/albums), {"kind":"artist","name":"Band"}, {"kind":"playlist","name":"Mix"}, or {"kind":"track","current":true} for the track at request time (also album or artist). Actions with target: play, shuffle, addToQueue, playNext, like, dislike, clearRating (also undo dislike), share (track only). Example props: {"action":"addToPlaylist","playlist":"Road","target":{"kind":"track","current":true}}. To change an existing owned manual playlist use playlist (its name): addToPlaylist with target, removeFromPlaylist or moveInPlaylist with track target (move also needs 1-based position), renamePlaylist with new name in name, editPlaylist or deletePlaylist. createPlaylist takes optional name and optional target to copy tracks from. Use Playlist instead for a generated mix.`
	if admin {
		guidance += ` Admin LibraryAction with target: edit (opens metadata editor), delete for tracks/albums/artists; fetchArtwork or merge for albums/artists (merge requires other, a second target of the same kind); download, resync chapters or check files for albums. Example: {"action":"check","target":{"kind":"album","current":true}}.`
	}
	return guidance
}
