package askmelody

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/pocketbase/dbx"
)

func catalogNumber(value any) int {
	if n, ok := value.(int); ok {
		return n
	}
	n, _ := value.(float64)
	return int(n)
}

func normalizeFilter(text string) string {
	name := normalized(text)
	parts := strings.FieldsFunc(name, func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	})
	if len(parts) == 0 {
		return name
	}
	return strings.Join(parts, " ")
}

func (c *Catalog) loadTrackContext(artists, albums, genres bool) error {
	if err := c.loadTracks(); err != nil {
		return err
	}
	if artists {
		if err := c.loadArtists(); err != nil {
			return err
		}
	}
	if albums {
		if err := c.loadAlbums(); err != nil {
			return err
		}
	}
	if genres {
		return c.genres.load(c.app, `SELECT id, name FROM genres ORDER BY rowid`)
	}
	return nil
}

func (index *catalogIndex) matching(terms []string, normalizeName func(string) string) catalogIDs {
	if len(terms) == 0 {
		return nil
	}
	needles := make([]string, 0, len(terms))
	for _, term := range terms {
		if needle := normalizeFilter(term); needle != "" {
			needles = append(needles, needle)
		}
	}
	ids := make(catalogIDs)
	for i := range index.rows {
		row := &index.rows[i]
		name := normalizeName(row.Name)
		for _, needle := range needles {
			if strings.Contains(name, needle) {
				ids[row.ID] = true
				break
			}
		}
	}
	return ids
}

func (index *catalogIndex) matchingOne(value any, normalizeName func(string) string) catalogIDs {
	term, _ := value.(string)
	if term == "" {
		return nil
	}
	return index.matching([]string{term}, normalizeName)
}

func withinYears(year float64, from, to int) bool {
	return (from == 0 || year >= float64(from)) && (to == 0 || year != 0 && year <= float64(to))
}

func (c *Catalog) loadPlays() error {
	if c.plays != nil {
		return nil
	}
	var plays []catalogPlay
	err := c.app.DB().NewQuery(`SELECT track, COUNT(*) AS count, MAX(created) AS last
		FROM track_plays WHERE user = {:user} GROUP BY track`).Bind(dbx.Params{"user": c.userID}).All(&plays)
	if err != nil {
		return err
	}
	c.plays = make(map[string]catalogPlay, len(plays))
	for _, play := range plays {
		c.plays[play.Track] = play
	}
	return nil
}

func (c *Catalog) Playlist(block Block) (map[string]any, error) {
	props := block.Props
	artistNames, genreNames := catalogStrings(props["artists"]), catalogStrings(props["genres"])
	from, to := catalogNumber(props["fromYear"]), catalogNumber(props["toYear"])
	if err := c.loadTrackContext(len(artistNames) > 0, props["album"] != nil || from != 0 || to != 0, len(genreNames) > 0); err != nil {
		return nil, err
	}
	if err := c.loadRatings(); err != nil {
		return nil, err
	}
	if props["order"] == "popular" || props["order"] == "forgotten" {
		if err := c.loadPlays(); err != nil {
			return nil, err
		}
	}

	artists := c.artists.matching(artistNames, normalizeFilter)
	genres := c.genres.matching(genreNames, normalizeFilter)
	albums := c.albums.matchingOne(props["album"], normalizeFilter)
	track, _ := props["track"].(string)
	title := normalizeFilter(track)
	liked, checkLiked := props["liked"].(bool)
	minutes := catalogNumber(props["minutes"])
	matches := func(t *catalogTrack, rating string) bool {
		if minutes != 0 && t.Duration == 0 || checkLiked && liked != (rating == "like") {
			return false
		}
		if albums != nil && !albums[t.Album] || !artists.intersects(t.Artists) || !genres.intersects(t.Genres) {
			return false
		}
		if from != 0 || to != 0 {
			year := t.Year
			if year == 0 {
				if album := c.albums.lookup(t.Album); album != nil {
					year = album.Year
				}
			}
			if !withinYears(year, from, to) {
				return false
			}
		}
		return title == "" || strings.Contains(normalizeFilter(t.Title), title)
	}

	ids := c.selectTracks(props, minutes, matches)
	resolved := maps.Clone(props)
	resolved["trackIds"] = ids
	if len(ids) == 0 && (artists != nil || albums != nil || genres != nil || track != "" || from != 0 || to != 0 || checkLiked || minutes != 0) {
		resolved["fallbackTrackIds"] = c.selectTracks(props, 0, nil)
	}
	return resolved, nil
}

// The original shuffle hashes JavaScript UTF-16 code units and sorts signed 32-bit ranks.
func playlistHash(text string, value uint32) uint32 {
	for _, r := range text {
		if r > 0xffff {
			hi, lo := utf16.EncodeRune(r)
			value = (value ^ uint32(hi)) * 16777619
			r = lo
		}
		value = (value ^ uint32(r)) * 16777619
	}
	return (value ^ (value >> 16)) * 0x45d9f3b
}

type rankedTrack struct {
	track *catalogTrack
	rank  int
	date  string
}

func (c *Catalog) selectTracks(props map[string]any, minutes int, matches func(*catalogTrack, string) bool) []string {
	order, _ := props["order"].(string)
	var seed uint32
	if order == "" || order == "shuffle" {
		seed = playlistHash(strings.TrimSpace(props["title"].(string)), 2166136261)
	}
	var ranked []rankedTrack
	for i := range c.tracks {
		t := &c.tracks[i]
		rating := c.ratings[t.ID]
		if rating == "dislike" || matches != nil && !matches(t, rating) {
			continue
		}
		r := rankedTrack{track: t}
		switch order {
		case "popular":
			r.rank = -c.plays[t.ID].Count
		case "forgotten":
			r.date = c.plays[t.ID].Last
		case "recent":
			r.date = t.Created
		default:
			r.rank = int(int32(playlistHash(t.ID, seed)))
		}
		ranked = append(ranked, r)
	}
	slices.SortFunc(ranked, func(a, b rankedTrack) int {
		if a.rank != b.rank {
			return cmp.Compare(a.rank, b.rank)
		}
		if a.date != b.date {
			if order == "recent" {
				return cmp.Compare(b.date, a.date)
			}
			return cmp.Compare(a.date, b.date)
		}
		return cmp.Compare(a.track.ID, b.track.ID)
	})

	limit := catalogNumber(props["limit"])
	if limit == 0 {
		limit = 20
		if minutes != 0 {
			limit = 100
		}
	}
	selected := make([]string, 0, min(limit, len(ranked)))
	remaining := float64(minutes * 60)
	var extra *catalogTrack
	var extraAt int
	for _, r := range ranked {
		t := r.track
		if minutes != 0 && t.Duration > remaining {
			if extra == nil || t.Duration < extra.Duration {
				extra, extraAt = t, len(selected)
			}
			continue
		}
		selected = append(selected, t.ID)
		remaining -= t.Duration
		if len(selected) == limit || minutes != 0 && remaining <= 0 {
			break
		}
	}
	if extra != nil && len(selected) < limit && (len(selected) == 0 || extra.Duration-remaining < remaining) {
		selected = slices.Insert(selected, extraAt, extra.ID)
	}
	return selected
}
