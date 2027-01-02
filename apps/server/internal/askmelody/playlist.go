package askmelody

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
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

func withinYears(year, from, to int) bool {
	return (from == 0 || year >= from) && (to == 0 || year != 0 && year <= to)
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

func (c *Catalog) trackCard(block Block) (map[string]any, error) {
	p := block.Props
	album, _ := p["album"].(string)
	if !rankedTracks(block) || album == "" {
		return c.Selection(block)
	}
	if track, ok := p["track"].(string); ok && normalizeFilter(track) == normalizeFilter(album) {
		p = maps.Clone(p)
		delete(p, "track")
		block.Props = p
	}
	result, err := c.Selection(block)
	if err != nil || len(result["results"].([]musicResult)) != 0 || len(p) == 2 || len(p) == 3 && p["limit"] != nil {
		return result, err
	}
	scope := map[string]any{"order": p["order"], "album": album}
	if limit, ok := p["limit"]; ok {
		scope["limit"] = limit
	}
	albumRanking, err := c.Selection(Block{Type: "Tracks", Props: scope})
	if err != nil || len(albumRanking["results"].([]musicResult)) == 0 {
		return result, err
	}
	albumRanking["albumOnly"] = true
	return albumRanking, nil
}

func (c *Catalog) Selection(block Block) (map[string]any, error) {
	props := block.Props
	artistNames, genreNames := catalogStrings(props["artists"]), catalogStrings(props["genres"])
	from, to := catalogNumber(props["fromYear"]), catalogNumber(props["toYear"])
	if err := c.loadTrackContext(len(artistNames) > 0, props["album"] != nil || from != 0 || to != 0, len(genreNames) > 0); err != nil {
		return nil, err
	}
	if err := c.loadRatings(); err != nil {
		return nil, err
	}
	if playCountOrder(props["order"]) || props["order"] == "forgotten" {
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
	maxYear := time.Now().Year() + 1
	matches := func(t *catalogTrack, rating string) bool {
		if minutes != 0 && t.Duration == 0 || checkLiked && liked != (rating == "like") || track != "" && title == "" {
			return false
		}
		if albums != nil && !albums[t.Album] || !artists.intersects(t.Artists) || !genres.intersects(t.Genres) {
			return false
		}
		if (from != 0 || to != 0) && !withinYears(t.releaseYear(c.albums.lookup(t.Album), maxYear), from, to) {
			return false
		}
		return title == "" || strings.Contains(normalizeFilter(t.Title), title)
	}

	selected, tied := c.selectTracks(block, minutes, matches)
	resolved := maps.Clone(props)
	if block.Type == "Tracks" {
		if tied > 1 {
			resolved["tied"] = tied
		}
		results := make([]musicResult, len(selected))
		for i, r := range selected {
			results[i] = musicResult{ID: r.track.ID, Name: r.track.Title}
			if playCountOrder(props["order"]) {
				results[i].Plays = c.plays[r.track.ID].Count
			}
		}
		resolved["results"] = results
		return resolved, nil
	}
	ids := func(rows []rankedTrack) []string {
		ids := make([]string, len(rows))
		for i, r := range rows {
			ids[i] = r.track.ID
		}
		return ids
	}
	resolved["trackIds"] = ids(selected)
	if len(selected) == 0 && (artists != nil || albums != nil || genres != nil || track != "" || from != 0 || to != 0 || checkLiked || minutes != 0) {
		fallback, _ := c.selectTracks(block, 0, nil)
		resolved["fallbackTrackIds"] = ids(fallback)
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

func (c *Catalog) selectTracks(block Block, minutes int, matches func(*catalogTrack, string) bool) ([]rankedTrack, int) {
	order, _ := block.Props["order"].(string)
	title, _ := block.Props["title"].(string)
	if order == "" && block.Type == "Playlist" {
		order = "shuffle"
	}
	limit := catalogNumber(block.Props["limit"])
	if limit == 0 {
		switch {
		case minutes != 0:
			limit = 100
		case block.Type == "Playlist":
			limit = 20
		case playCountOrder(order):
			limit = 1
		default:
			limit = 6
		}
	}
	var seed uint32
	if order == "shuffle" {
		seed = playlistHash(strings.TrimSpace(title), 2166136261)
	}
	compare := func(a, b rankedTrack) int {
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
	}
	var ranked []rankedTrack
	tied := 0
	for i := range c.tracks {
		t := &c.tracks[i]
		rating := c.ratings[t.ID]
		if rating == "dislike" || matches != nil && !matches(t, rating) {
			continue
		}
		r := rankedTrack{track: t}
		switch order {
		case "popular", "leastPlayed":
			r.rank = c.plays[t.ID].Count
			if r.rank == 0 {
				continue
			}
			if order == "popular" {
				r.rank = -r.rank
			}
			if limit == 1 && minutes == 0 {
				if len(ranked) == 0 || r.rank < ranked[0].rank {
					tied = 1
				} else if r.rank == ranked[0].rank {
					tied++
				}
			}
		case "forgotten":
			r.date = c.plays[t.ID].Last
		case "recent":
			r.date = t.Created
		case "shuffle":
			r.rank = int(int32(playlistHash(t.ID, seed)))
		}
		if limit == 1 && minutes == 0 && len(ranked) == 1 {
			if compare(r, ranked[0]) < 0 {
				ranked[0] = r
			}
			continue
		}
		ranked = append(ranked, r)
		if order == "" && minutes == 0 && len(ranked) == limit {
			return ranked, tied
		}
	}
	if order != "" {
		slices.SortFunc(ranked, compare)
	}
	if minutes == 0 {
		return ranked[:min(limit, len(ranked))], tied
	}
	selected := ranked[:0]
	remaining := float64(minutes * 60)
	var extra rankedTrack
	var extraAt int
	for _, r := range ranked {
		t := r.track
		if t.Duration > remaining {
			if extra.track == nil || t.Duration < extra.track.Duration {
				extra, extraAt = r, len(selected)
			}
			continue
		}
		selected = append(selected, r)
		remaining -= t.Duration
		if len(selected) == limit || remaining <= 0 {
			break
		}
	}
	if extra.track != nil && len(selected) < limit && (len(selected) == 0 || extra.track.Duration-remaining < remaining) {
		selected = slices.Insert(selected, extraAt, extra)
	}
	return selected, tied
}
