package main

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type askPlaylist struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Owner  string   `json:"owner"`
	Origin string   `json:"origin"`
	Type   string   `json:"type"`
	Tracks []string `json:"tracks"`
}

func (c *client) askPlaylists(ctx context.Context) ([]askPlaylist, error) {
	rows, err := listRecordsContext[askPlaylist](ctx, c, "playlists", url.Values{
		"fields": {"id,name,owner,origin,type,tracks"}, "sort": {"name,id"},
	})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row askPlaylist) bool {
		return row.Origin == "" && (row.Owner == "" || row.Owner != c.userID)
	}), nil
}

type askLibraryProposal struct {
	kind, into, deviceID string
	alone                bool
	playlist, owner      string
	position             int
	before               []string
}

type askLibraryItem struct {
	kind, id, name, label string
	track                 *libraryTrack
	album                 *LibraryAlbum
	playlist              *askPlaylist
}

func askLibraryKey(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(strings.TrimSpace(text)))
}

func (p *askPlaylist) displayName() string {
	if p.Type == "smart" {
		switch p.Name {
		case "most-played":
			return "Most Played"
		case "liked-tracks":
			return "Liked Tracks"
		case "discovery":
			return "Discovery"
		}
	}
	return p.Name
}

func askLibraryMatches(t askTarget, library *Library, current string, playlists []askPlaylist) []askLibraryItem {
	var matches []askLibraryItem
	add := func(item askLibraryItem) {
		if validAskID(item.id) {
			item.kind = t.Kind
			item.label = askParts(t.Kind+" “"+item.name+"”", item.label)
			matches = append(matches, item)
		}
	}
	addTrack := func(row *libraryTrack) {
		add(askLibraryItem{id: row.ID, name: row.Title, label: askParts(row.artist, row.album, row.Source), track: row})
	}
	addAlbum := func(a *LibraryAlbum) {
		year := ""
		if a.Album.Year > 0 {
			year = strconv.Itoa(a.Album.Year)
		}
		add(askLibraryItem{id: a.Album.ID, name: a.Album.Name, label: askParts(a.Artist, year), album: a})
	}
	name, credit := askLibraryKey(t.Name), askLibraryKey(t.Artist)
	credited := func(ids []string) bool {
		return credit == "" || slices.ContainsFunc(ids, func(id string) bool { return askLibraryKey(library.artistNames[id]) == credit })
	}
	switch {
	case t.Current:
		if library == nil || current == "" || name != "" || credit != "" {
			return nil
		}
		i := slices.IndexFunc(library.Tracks, func(row libraryTrack) bool { return row.ID == current })
		if i < 0 {
			return nil
		}
		row := &library.Tracks[i]
		switch t.Kind {
		case "track":
			addTrack(row)
		case "album":
			if a := library.albumFor(row.Album); a != nil {
				addAlbum(a)
			}
		case "artist":
			ids := row.Artists
			if len(ids) == 0 {
				if a := library.albumFor(row.Album); a != nil {
					ids = a.Album.Artists
				}
			}
			for _, id := range ids {
				if artist := library.artistNames[id]; artist != "" {
					add(askLibraryItem{id: id, name: artist})
				}
			}
		}
	case name == "":
		return nil
	case t.Kind == "playlist":
		for i := range playlists {
			row := &playlists[i]
			display := row.displayName()
			if askLibraryKey(row.Name) == name || display != row.Name && askLibraryKey(display) == name {
				add(askLibraryItem{id: row.ID, name: display, label: askCount(len(row.Tracks), "track"), playlist: row})
			}
		}
	case library == nil:
		return nil
	case t.Kind == "track":
		for i := range library.Tracks {
			row := &library.Tracks[i]
			if askLibraryKey(row.Title) == name && credited(row.Artists) {
				addTrack(row)
			}
		}
	case t.Kind == "album":
		for i := range library.Albums {
			a := &library.Albums[i]
			if askLibraryKey(a.Album.Name) == name && credited(a.Album.Artists) {
				addAlbum(a)
			}
		}
	case t.Kind == "artist":
		for id, artist := range library.artistNames {
			if askLibraryKey(artist) == name {
				add(askLibraryItem{id: id, name: artist})
			}
		}
		slices.SortFunc(matches, func(a, b askLibraryItem) int { return cmp.Compare(a.id, b.id) })
	}
	if len(matches) > 1 {
		for i := range matches {
			matches[i].label = askParts(matches[i].label, matches[i].id)
		}
	}
	return matches
}

func (item askLibraryItem) trackIDs(library *Library, playable bool, ratings map[string]trackRating) []string {
	if library == nil {
		return nil
	}
	var ids []string
	add := func(t *libraryTrack) {
		if validAskID(t.ID) && (!playable || t.Availability != "none" && ratings[t.ID].Value != "dislike") {
			ids = append(ids, t.ID)
		}
	}
	switch item.kind {
	case "track":
		add(item.track)
	case "album":
		for i := range item.album.Tracks {
			add(&item.album.Tracks[i])
		}
	case "artist":
		for i := range library.Tracks {
			t := &library.Tracks[i]
			if slices.Contains(t.Artists, item.id) {
				add(t)
			}
		}
	case "playlist":
		tracks := make(askTracks, len(item.playlist.Tracks))
		for _, id := range item.playlist.Tracks {
			tracks[id] = nil
		}
		for i := range library.Tracks {
			t := &library.Tracks[i]
			if _, ok := tracks[t.ID]; ok {
				tracks[t.ID] = t
			}
		}
		for _, id := range item.playlist.Tracks {
			if t := tracks[id]; t != nil {
				add(t)
			}
		}
	}
	return ids
}

func (s sharedState) playingInQueue() bool {
	if s.Index < 0 || s.Index >= len(s.Order) {
		return false
	}
	at := s.Order[s.Index]
	return at >= 0 && at < len(s.List) && s.List[at] == s.Track
}

func (out *askCardLines) libraryAction(p *askProps, library *Library, targets askTargets, playlists []askPlaylist) {
	resolve := func(target askTarget) []askLibraryItem {
		items := askLibraryMatches(target, library, targets.current, playlists)
		if len(items) == 0 {
			switch {
			case target.Current:
				out.line("No current "+target.Kind+" available in the library.", true)
			case library == nil && target.Kind != "playlist":
				out.line("Library not available.", true)
			default:
				out.line(askParts("No matching "+target.Kind+" in your library", target.Name, target.Artist), true)
			}
		} else if len(items) > 1 {
			out.line("Choose the matching "+target.Kind+":", false)
		}
		return items
	}
	var items, others []askLibraryItem
	switch p.Action {
	case "createPlaylist":
		if p.Target.Kind == "" {
			items = []askLibraryItem{{}}
		} else {
			items = resolve(p.Target)
		}
	case "editPlaylist", "deletePlaylist", "renamePlaylist", "addToPlaylist", "removeFromPlaylist", "moveInPlaylist":
		others = resolve(askTarget{Kind: "playlist", Name: p.Playlist})
		if len(others) == 0 {
			return
		}
		switch p.Action {
		case "addToPlaylist", "removeFromPlaylist", "moveInPlaylist":
			items = resolve(p.Target)
		default:
			items = []askLibraryItem{{}}
		}
	case "merge":
		if p.Target.Kind != p.Other.Kind || p.Target.Kind != "album" && p.Target.Kind != "artist" {
			out.line("Choose two albums or two artists to merge.", true)
			return
		}
		items, others = resolve(p.Target), resolve(p.Other)
		if len(others) == 0 {
			return
		}
	default:
		items = resolve(p.Target)
	}
	if p.Action == "merge" {
		out.mergeChoices(items, others)
		return
	}
	for _, item := range items {
		var tracks []string
		switch p.Action {
		case "play", "shuffle", "playNext", "addToQueue":
			tracks = item.trackIDs(library, true, targets.ratings)
			if (p.Action == "playNext" || p.Action == "addToQueue") && len(tracks) > 0 && targets.shared.playingInQueue() {
				tracks = slices.DeleteFunc(tracks, func(id string) bool { return id == targets.current })
				if len(tracks) == 0 {
					out.line("Already playing: "+item.label, true)
					continue
				}
			}
		case "createPlaylist", "addToPlaylist":
			tracks = item.trackIDs(library, false, nil)
		}
		if len(others) > 0 {
			for _, dest := range others {
				out.playlistChange(p, item, dest, tracks)
			}
		} else {
			out.libraryChoice(p, item, tracks)
		}
	}
}

func (out *askCardLines) mergeChoices(items, others []askLibraryItem) {
	seen := make(map[[2]string]bool)
	merge := func(remove, keep askLibraryItem) {
		pair := [2]string{remove.id, keep.id}
		if seen[pair] || remove.id == keep.id {
			return
		}
		seen[pair] = true
		out.action(askAction{kind: "library", command: "merge", target: remove.id,
			label:    "Merge and remove " + remove.label + " → keep " + keep.label,
			proposal: &askProposal{library: &askLibraryProposal{kind: remove.kind, into: keep.id}},
		})
	}
	for _, item := range items {
		for _, other := range others {
			merge(item, other)
			merge(other, item)
		}
	}
	if len(items) > 0 && len(seen) == 0 {
		out.line("Choose two different items to merge.", true)
	}
}

func (out *askCardLines) playlistChange(p *askProps, item, dest askLibraryItem, tracks []string) {
	row := dest.playlist
	if row.Owner == "" || row.Type != "manual" || row.Origin != "" {
		out.line("Read-only "+dest.label, true)
		return
	}
	if p.Action == "editPlaylist" {
		out.action(askAction{kind: "browser", target: "/playlists/" + row.ID, label: "Open " + dest.label + " in browser to edit"})
		return
	}
	proposal := &askLibraryProposal{playlist: row.ID, owner: row.Owner, kind: item.kind}
	a := askAction{kind: "library", command: p.Action, target: item.id, proposal: &askProposal{library: proposal}}
	switch p.Action {
	case "renamePlaylist":
		a.title = strings.TrimSpace(cleanText(p.Name))
		if a.title == "" || a.title == row.Name {
			out.line("Choose a different playlist name.", true)
			return
		}
		a.label = "Rename " + dest.label + " to “" + a.title + "”"
	case "deletePlaylist":
		a.label = "Delete " + dest.label
	case "addToPlaylist":
		if len(tracks) == 0 {
			out.line("No tracks to add from "+item.label, true)
			return
		}
		existing := make(map[string]bool, len(row.Tracks))
		for _, id := range row.Tracks {
			existing[id] = true
		}
		for _, id := range tracks {
			if !existing[id] {
				a.tracks = append(a.tracks, id)
				existing[id] = true
			}
		}
		if len(a.tracks) == 0 {
			out.line("Already in "+dest.label, true)
			return
		}
		if len(row.Tracks)+len(a.tracks) > 9999 {
			out.line("A playlist can contain at most 9,999 tracks.", true)
			return
		}
		a.label = askParts("Add "+item.label+" to "+dest.label, askCount(len(a.tracks), "new track"))
	case "removeFromPlaylist", "moveInPlaylist":
		from := slices.Index(row.Tracks, item.id)
		if item.kind != "track" || from < 0 {
			out.line(item.label+" is not in "+dest.label, true)
			return
		}
		a.label = "Remove " + item.label + " from " + dest.label
		if p.Action == "moveInPlaylist" {
			if p.Position < 1 || p.Position > len(row.Tracks) || p.Position == from+1 {
				out.line(fmt.Sprintf("Choose a different position in %s (1–%d).", dest.label, len(row.Tracks)), true)
				return
			}
			proposal.before, proposal.position = row.Tracks, p.Position
			a.label = fmt.Sprintf("Move %s in %s from %d to %d", item.label, dest.label, from+1, p.Position)
		}
	}
	out.action(a)
}

func (out *askCardLines) libraryChoice(p *askProps, item askLibraryItem, tracks []string) {
	a := askAction{kind: "library", command: p.Action, target: item.id, tracks: tracks,
		proposal: &askProposal{library: &askLibraryProposal{kind: item.kind}},
	}
	switch p.Action {
	case "play", "shuffle", "playNext", "addToQueue":
		if len(tracks) == 0 {
			out.line("No playable tracks for "+item.label, true)
			return
		}
		verb := map[string]string{"play": "Play here", "shuffle": "Shuffle and play here", "playNext": "Play next", "addToQueue": "Add to queue"}
		a.label = askParts(verb[p.Action], item.label, askCount(len(tracks), "track"))
	case "like", "dislike", "clearRating":
		if item.playlist != nil && item.playlist.Type == "smart" {
			out.line("Smart playlists cannot be rated.", true)
			return
		}
		verb := map[string]string{"like": "Like", "dislike": "Dislike", "clearRating": "Remove rating for"}
		a.label = verb[p.Action] + " " + item.label
	case "share":
		if item.track == nil || item.track.Availability == "none" {
			out.line("This track is not available to share.", true)
			return
		}
		a.label = "Create a public link with no expiration for " + item.label
	case "createPlaylist":
		if item.id != "" && len(tracks) == 0 {
			out.line("No tracks to copy from "+item.label, true)
			return
		}
		if len(tracks) > 9999 {
			out.line("A playlist can contain at most 9,999 tracks.", true)
			return
		}
		a.title = strings.TrimSpace(cleanText(cmp.Or(p.Name, item.name)))
		if a.title == "" {
			out.action(askAction{kind: "browser", target: "/library?tab=playlists", label: "Open playlists in browser to create a playlist"})
			return
		}
		a.label = askParts("Create playlist “"+a.title+"”", item.label, askCount(len(tracks), "track"))
	case "edit":
		var path string
		switch item.kind {
		case "artist", "album":
			path = "/" + item.kind + "s/" + item.id
		case "track":
			path = "/library?tab=tracks"
			if validAskID(item.track.Album) {
				path = "/albums/" + item.track.Album
			}
		default:
			out.line("Only music metadata can be edited here.", true)
			return
		}
		out.action(askAction{kind: "browser", target: path, label: "Open " + item.label + " in browser to edit metadata"})
		return
	case "delete":
		if item.kind != "playlist" {
			a.label = "Permanently delete " + item.label
		}
	case "fetchArtwork":
		if item.kind == "artist" || item.kind == "album" {
			a.label = "Fetch missing artwork for " + item.label
		}
	case "check", "download", "resync":
		if item.album != nil {
			switch p.Action {
			case "check":
				a.label = "Check files for " + item.label
			case "download":
				if slices.ContainsFunc(item.album.Tracks, func(t libraryTrack) bool {
					return t.Availability != "file" && (strings.Contains(t.Origin, "youtube.com") || strings.Contains(t.Origin, "youtu.be"))
				}) {
					a.label = "Download " + item.label
				}
			case "resync":
				if slices.ContainsFunc(item.album.Tracks, func(t libraryTrack) bool { return t.Metadata.StartTime != nil }) {
					a.label = "Resync chapters for " + item.label
				}
			}
		}
	}
	if a.label == "" {
		out.line("Action unavailable for "+item.label, true)
		return
	}
	out.action(a)
}
