package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type askResponse struct {
	Context              string      `json:"context"`
	RequestLibraryAccess bool        `json:"requestLibraryAccess"`
	Blocks               []askBlock  `json:"blocks"`
	Activity             []askLookup `json:"activity"`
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

type askProps struct {
	Text             string      `json:"text"`
	Query            string      `json:"query"`
	Artist           string      `json:"artist"`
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
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Provider      string `json:"provider"`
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
	*out = append(*out, askLine{action: &a})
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

func (r askResponse) lines(library *Library) []askLine {
	var out askCardLines
	for _, lookup := range r.Activity {
		s := lookup.Search
		text := askParts("Searched library", s.Query, s.Artist, s.Album, s.Genre)
		if s.FromYear > 0 {
			text += fmt.Sprintf(" · from %d", s.FromYear)
		}
		if s.ToYear > 0 {
			text += fmt.Sprintf(" · through %d", s.ToYear)
		}
		text += " · " + askCount(lookup.Total, "result")
		if s.Offset > 0 {
			text += fmt.Sprintf(" · starting at %d", s.Offset+1)
		}
		out.line(text, true)
	}
	tracks := r.trackLabels(library)
	for i := range r.Blocks {
		b := &r.Blocks[i]
		p := &b.Props
		switch b.Type {
		case "Text":
			for line := range strings.SplitSeq(strings.TrimSpace(p.Text), "\n") {
				out.line(line, false)
			}
		case "Stats":
			out.stats(&p.Summary)
		case "Artists", "Albums", "Tracks":
			out.music(b.Type, p, tracks)
		case "Playlist":
			out.playlist(p, tracks)
		case "ExternalSearch":
			out.external(p)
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

func (r askResponse) trackLabels(library *Library) map[string]string {
	if library == nil || len(library.Tracks) == 0 {
		return nil
	}
	labels := make(map[string]string)
	for i := range r.Blocks {
		b := &r.Blocks[i]
		switch b.Type {
		case "Playlist":
			for _, id := range b.Props.playlistIDs() {
				labels[id] = ""
			}
		case "Tracks":
			for _, result := range b.Props.Results {
				labels[result.ID] = ""
			}
		}
	}
	remaining := len(labels)
	for i := 0; i < len(library.Tracks) && remaining > 0; i++ {
		t := &library.Tracks[i]
		if _, ok := labels[t.ID]; ok {
			labels[t.ID] = askParts(cmp.Or(t.Title, t.ID), t.artist, t.album)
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

func (out *askCardLines) music(kind string, p *askProps, tracks map[string]string) {
	out.line(askParts(kind, p.Query, p.Artist), false)
	if len(p.Results) == 0 {
		out.line("No matches in your library.", true)
	}
	for _, result := range p.Results {
		name := strings.TrimSpace(cleanText(result.Name))
		switch {
		case result.ID == "":
			out.line(name+" · not in your library", true)
		case kind == "Tracks":
			label := cmp.Or(tracks[result.ID], name, result.ID)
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

func (out *askCardLines) playlist(p *askProps, tracks map[string]string) {
	title := strings.TrimSpace(cleanText(p.Title))
	out.line("Playlist: "+title, false)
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
	out.action(askAction{kind: "play", label: "Play " + what + " · " + askCount(len(ids), "track"), tracks: ids})
	out.action(askAction{kind: "save", label: "Save " + what, title: title, tracks: ids})
	for i, id := range ids {
		out.line(fmt.Sprintf("%d. %s", i+1, cmp.Or(tracks[id], id)), false)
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
				if item.Origin != "" {
					out.action(askAction{kind: item.Type, label: "Import " + item.Type + ": " + label, origin: item.Origin, title: title})
					continue
				}
			}
			out.line(label, false)
		}
	}
}
