package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type askResponse struct {
	Context              string      `json:"context"`
	Blocks               []askBlock  `json:"blocks"`
	Activity             []askLookup `json:"activity"`
	playlists            []askPlaylist
	playlistsUnavailable bool
}

type askLookup struct {
	Search struct {
		Query    string `json:"query"`
		Artist   string `json:"artist"`
		Album    string `json:"album"`
		Genre    string `json:"genre"`
		FromYear int    `json:"fromYear"`
		ToYear   int    `json:"toYear"`
		Offset   int    `json:"offset"`
	} `json:"search"`
	Total int `json:"total"`
}

type askBlock struct {
	Type  string   `json:"type"`
	Props askProps `json:"props"`
}

func (b *askBlock) needsPlaylists() bool {
	return b.Type == "LibraryAction" && (b.Props.Playlist != "" || b.Props.Target.Kind == "playlist")
}

type askTarget struct {
	Kind    string `json:"kind"`
	Current bool   `json:"current"`
	Name    string `json:"name"`
	Artist  string `json:"artist"`
}

type askProps struct {
	Action           string      `json:"action"`
	Value            any         `json:"value"`
	Target           askTarget   `json:"target"`
	Other            askTarget   `json:"other"`
	Name             string      `json:"name"`
	Playlist         string      `json:"playlist"`
	Position         int         `json:"position"`
	Tab              string      `json:"tab"`
	Page             string      `json:"page"`
	Period           string      `json:"period"`
	Year             int         `json:"year"`
	Text             string      `json:"text"`
	Query            string      `json:"query"`
	Artist           string      `json:"artist"`
	Artists          []string    `json:"artists"`
	Album            string      `json:"album"`
	AlbumOnly        bool        `json:"albumOnly"`
	Tied             int         `json:"tied"`
	Track            string      `json:"track"`
	Order            string      `json:"order"`
	Kind             string      `json:"kind"`
	Source           string      `json:"source"`
	Error            string      `json:"error"`
	Results          []askResult `json:"results"`
	Summary          askSummary  `json:"summary"`
	Title            string      `json:"title"`
	TrackIDs         []string    `json:"trackIds"`
	FallbackTrackIDs []string    `json:"fallbackTrackIds"`
	Theme            string      `json:"theme"`
	Mode             string      `json:"mode"`
	Accent           string      `json:"accent"`
}

type askResult struct {
	Plays         int    `json:"plays"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Provider      string `json:"provider"`
	Importable    bool   `json:"importable"`
	Origin        string `json:"origin"`
	Title         string `json:"title"`
	Artist        string `json:"artist"`
	Owner         string `json:"owner"`
	LibraryStatus struct {
		IsInLibrary bool `json:"isInLibrary"`
	} `json:"libraryStatus"`
}

type askSummary struct {
	TotalPlays    int     `json:"totalPlays"`
	TotalSeconds  int     `json:"totalSeconds"`
	UniqueTracks  int     `json:"uniqueTracks"`
	UniqueArtists int     `json:"uniqueArtists"`
	PlaysPerTrack float64 `json:"playsPerTrack"`
	Rankings      []struct {
		Category string `json:"category"`
		Entries  []struct {
			Name   string `json:"name"`
			Detail string `json:"detail"`
			Count  int    `json:"count"`
		} `json:"entries"`
	} `json:"rankings"`
}

type askCardLines []askLine

func (out *askCardLines) line(text string, muted bool) {
	*out = append(*out, askLine{text: cleanText(text), muted: muted})
}

func (out *askCardLines) action(a askAction) {
	a.label = cleanText(a.label)
	*out = append(*out, askLine{actions: []askAction{a}})
}

func askParts(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

func askCount(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func (r askResponse) lines(library *Library, targets askTargets) []askLine {
	var out askCardLines
	for _, lookup := range r.Activity {
		s := lookup.Search
		text := askParts("Library search", s.Query, s.Artist, s.Album, s.Genre)
		if s.FromYear > 0 {
			text += fmt.Sprintf(" · from %d", s.FromYear)
		}
		if s.ToYear > 0 {
			text += fmt.Sprintf(" · through %d", s.ToYear)
		}
		text += " · " + askCount(lookup.Total, "result") + " found"
		if s.Offset > 0 {
			text += fmt.Sprintf(" · starting at %d", s.Offset+1)
		}
		out.line(text, true)
	}
	tracks := r.trackLabels(library, targets)
	for i := range r.Blocks {
		b := &r.Blocks[i]
		p := &b.Props
		switch b.Type {
		case "Text":
			for line := range strings.SplitSeq(strings.TrimSpace(p.Text), "\n") {
				out.line(line, false)
			}
			if i+1 < len(r.Blocks) {
				out.line("", false)
			}
		case "Stats":
			out.stats(&p.Summary)
		case "Artists", "Albums", "Tracks":
			out.music(b.Type, p, tracks, library)
		case "Playlist":
			out.playlist(p, tracks)
		case "ExternalSearch":
			out.external(p)
		case "Player":
			value, _ := p.Value.(float64)
			out.player(p.Action, int(value), targets, tracks)
		case "LibraryAction":
			if r.playlistsUnavailable && b.needsPlaylists() {
				out.line(askParts("Could not load playlists. Action unavailable.", cmp.Or(p.Playlist, p.Target.Name)), true)
				continue
			}
			out.libraryAction(p, library, targets, r.playlists)
		case "AppAction":
			out.appAction(p)
		case "Theme":
			out.line(askParts("Theme", p.Theme, p.Mode, p.Accent), false)
			palette := "melody-" + p.Accent
			if _, ok := palettes[palette]; ok {
				out.action(askAction{kind: "theme", label: "Use CLI palette " + palette, theme: palette})
			} else {
				out.action(askAction{kind: "themes", label: "Choose a CLI theme"})
			}
		}
	}
	return out
}

type askTracks map[string]*libraryTrack

func (tracks askTracks) label(id string) string {
	if t := tracks[id]; t != nil {
		return askParts(cmp.Or(t.Title, id), t.artist, t.album)
	}
	return ""
}

func (r askResponse) trackLabels(library *Library, targets askTargets) askTracks {
	if library == nil || len(library.Tracks) == 0 {
		return nil
	}
	labels := make(askTracks)
	for i := range r.Blocks {
		b := &r.Blocks[i]
		switch b.Type {
		case "Player":
			switch b.Props.Action {
			case "queue":
				for _, id := range targets.shared.List {
					labels[id] = nil
				}
			case "like", "dislike", "clearRating":
				if targets.current != "" {
					labels[targets.current] = nil
				}
			case "likeSelection", "dislikeSelection", "playSelection":
				if targets.selected != "" {
					labels[targets.selected] = nil
				}
			}
		case "Playlist":
			for _, id := range b.Props.playlistIDs() {
				labels[id] = nil
			}
		case "Tracks":
			for _, result := range b.Props.Results {
				labels[result.ID] = nil
			}
		}
	}
	remaining := len(labels)
	for i := 0; i < len(library.Tracks) && remaining > 0; i++ {
		t := &library.Tracks[i]
		if _, ok := labels[t.ID]; ok {
			labels[t.ID] = t
			remaining--
		}
	}
	return labels
}

func (out *askCardLines) stats(s *askSummary) {
	if s.TotalPlays == 0 {
		out.line("No listening history yet.", true)
		return
	}
	out.line(askParts("Listening history", askCount(s.TotalPlays, "play"), formatPlaybackTime(float64(s.TotalSeconds))), false)
	out.line(askParts(askCount(s.UniqueTracks, "track"), askCount(s.UniqueArtists, "artist"), fmt.Sprintf("%.1f plays per track", s.PlaysPerTrack)), true)
	for _, ranking := range s.Rankings {
		out.line("Top "+ranking.Category, false)
		if len(ranking.Entries) == 0 {
			out.line("No ranking available.", true)
		}
		for i, entry := range ranking.Entries {
			out.line(fmt.Sprintf("%d. %s", i+1, askParts(entry.Name, entry.Detail, askCount(entry.Count, "play"))), false)
		}
	}
}

func (l *Library) askAlbum(id string) *LibraryAlbum {
	if l == nil {
		return nil
	}
	item := l.albumFor(id)
	if item == nil || len(item.Tracks) == 0 {
		return nil
	}
	return item
}

func (out *askCardLines) music(kind string, p *askProps, tracks askTracks, library *Library) {
	heading := kind
	if kind == "Tracks" {
		switch p.Order {
		case "popular":
			heading = "Most played"
		case "leastPlayed":
			heading = "Least played"
		}
	}
	out.line(askParts(heading, p.Query, p.Artist, p.Track, p.Album, strings.Join(p.Artists, ", ")), false)
	if p.AlbumOnly {
		out.line("No plays match all filters. Showing this album alone.", true)
	}
	if p.Tied > 1 {
		out.line(fmt.Sprintf("%d tracks are tied. Showing one.", p.Tied), true)
	}
	if len(p.Results) == 0 {
		if p.Order == "popular" || p.Order == "leastPlayed" {
			out.line("No plays found for matching tracks.", true)
		} else {
			out.line("No matches in your library.", true)
		}
	}
	for _, result := range p.Results {
		name := strings.TrimSpace(cleanText(result.Name))
		switch {
		case result.ID == "":
			out.line(name+" · not in your library", true)
		case kind == "Albums":
			item := library.askAlbum(result.ID)
			if item == nil {
				out.line(name+" · unavailable", true)
				continue
			}
			out.line(askParts(name, item.Artist, askCount(len(item.Tracks), "track")), false)
			*out = append(*out, askLine{actions: []askAction{
				{kind: "playAlbum", label: "Play album", target: result.ID},
				{kind: "openAlbum", label: "Open album", target: result.ID},
			}})
		case kind == "Tracks":
			label := cmp.Or(tracks.label(result.ID), name, result.ID)
			if result.Plays > 0 {
				out.line(askParts(name, askCount(result.Plays, "play")), false)
				label = name
			}
			out.action(askAction{kind: "play", label: "Play " + label, tracks: []string{result.ID}})
		default:
			out.action(askAction{kind: "search", label: "Search library for " + name, title: name})
		}
	}
}

func (p *askProps) playlistIDs() []string {
	if len(p.TrackIDs) == 0 {
		return p.FallbackTrackIDs
	}
	return p.TrackIDs
}

const askPreviewSize = 4

func (out *askCardLines) playlist(p *askProps, tracks askTracks) {
	title := strings.TrimSpace(cleanText(p.Title))
	ids := p.playlistIDs()
	if len(ids) == 0 {
		out.line("No matching tracks in your library.", true)
		return
	}
	what := "playlist"
	if len(p.TrackIDs) == 0 {
		out.line("No matching tracks. This alternative is unfiltered.", false)
		what = "unfiltered alternative"
	}
	list := &askTrackList{rows: make([]askLine, len(ids))}
	var duration float64
	complete := true
	for i, id := range ids {
		name, timing := id, ""
		if t := tracks[id]; t != nil {
			name = askParts(cmp.Or(t.Title, id), t.artist)
			if t.Duration > 0 {
				duration += t.Duration
				timing = formatPlaybackTime(t.Duration)
			}
		}
		complete = complete && timing != ""
		list.rows[i] = askLine{text: fmt.Sprintf("%2d. %s", i+1, cleanText(name)), detail: timing, compact: true}
	}
	count := askCount(len(ids), "track")
	meta := count
	if complete {
		meta = askParts(count, formatPlaybackTime(duration))
	}
	if len(*out) > 0 && (*out)[len(*out)-1].text != "" {
		out.line("", false)
	}
	*out = append(*out, askLine{text: title, detail: meta, heading: true, compact: true})
	actions := make([]askAction, 2, 3)
	actions[0] = askAction{kind: "play", label: "Play " + what, tracks: ids}
	actions[1] = askAction{kind: "save", label: "Save " + what, title: title, tracks: ids}
	if len(ids) > askPreviewSize {
		actions = append(actions, askAction{kind: "preview", label: "Show all " + count, list: list})
	}
	*out = append(*out, askLine{actions: actions})
	if len(ids) <= askPreviewSize {
		*out = append(*out, list.rows...)
	}
}

func (out *askCardLines) external(p *askProps) {
	out.line(askParts("External search", p.Source, cmp.Or(p.Kind, "track")+"s", p.Query), false)
	switch {
	case p.Error == "unavailable":
		out.line("Music source unavailable.", true)
	case p.Error != "":
		out.line("External search failed.", true)
	case len(p.Results) == 0:
		out.line("No external results.", true)
	default:
		for _, item := range p.Results {
			title := strings.TrimSpace(cleanText(cmp.Or(item.Title, item.Name)))
			label := askParts(title, item.Artist, item.Owner, item.Provider)
			if item.LibraryStatus.IsInLibrary {
				out.line(label+" · already in your library", true)
				continue
			}
			switch item.Type {
			case "track", "artist", "album", "playlist":
				if item.Importable && item.Origin != "" {
					out.action(askAction{kind: item.Type, label: "Import " + item.Type + ": " + label, origin: item.Origin, title: title})
					continue
				}
			}
			out.line(label, false)
		}
	}
}
