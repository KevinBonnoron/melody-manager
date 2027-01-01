package askmelody

import (
	"fmt"
	"maps"
	"strings"
	"unicode"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
	"golang.org/x/text/unicode/norm"
)

// Catalog lazily loads the shared music collection and one listener's activity for a single request.
type Catalog struct {
	app     core.App
	userID  string
	artists catalogIndex
	albums  catalogIndex
	genres  catalogIndex
	tracks  []catalogTrack
	ratings map[string]string
	plays   map[string]catalogPlay
}

type catalogPlay struct {
	Track string `db:"track"`
	Count int    `db:"count"`
	Last  string `db:"last"`
}

type catalogName struct {
	ID      string                  `db:"id"`
	Name    string                  `db:"name"`
	Artists types.JSONArray[string] `db:"artists"`
	Year    float64                 `db:"year"`
}

type catalogIndex struct {
	rows []catalogName
	byID map[string]*catalogName
}

type catalogTrack struct {
	ID       string                  `db:"id"`
	Title    string                  `db:"title"`
	Artists  types.JSONArray[string] `db:"artists"`
	Album    string                  `db:"album"`
	Genres   types.JSONArray[string] `db:"genres"`
	Year     float64                 `db:"year"`
	Duration float64                 `db:"duration"`
	Created  string                  `db:"created"`
}

func NewCatalog(app core.App, userID string) *Catalog {
	return &Catalog{app: app, userID: userID}
}

func (index *catalogIndex) load(app core.App, query string) error {
	if index.rows != nil {
		return nil
	}
	var rows []catalogName
	if err := app.DB().NewQuery(query).All(&rows); err != nil {
		return err
	}
	index.rows = rows
	return nil
}

func (index *catalogIndex) lookup(id string) *catalogName {
	if index.byID == nil {
		index.byID = make(map[string]*catalogName, len(index.rows))
		for i := range index.rows {
			row := &index.rows[i]
			index.byID[row.ID] = row
		}
	}
	return index.byID[id]
}

func (c *Catalog) loadArtists() error {
	return c.artists.load(c.app, `SELECT id, name FROM artists ORDER BY rowid`)
}

func (c *Catalog) loadAlbums() error {
	return c.albums.load(c.app, `SELECT id, name, artists, year FROM albums
		WHERE id IN (SELECT album FROM tracks) ORDER BY rowid`)
}

func (c *Catalog) loadTracks() error {
	if c.tracks != nil {
		return nil
	}
	var tracks []catalogTrack
	err := c.app.DB().NewQuery(`
		SELECT id, title, artists, album, genres, duration, created,
		       CASE WHEN json_type(metadata, '$.year') IN ('integer', 'real')
		            THEN json_extract(metadata, '$.year') ELSE 0 END AS year
		FROM tracks WHERE availability != 'none' ORDER BY rowid`).All(&tracks)
	if err != nil {
		return err
	}
	c.tracks = tracks
	return nil
}

func (c *Catalog) loadRatings() error {
	if c.ratings != nil {
		return nil
	}
	var ratings []struct {
		Track string `db:"track"`
		Value string `db:"value"`
	}
	err := c.app.DB().NewQuery(`SELECT track, value FROM track_ratings WHERE user = {:user}`).
		Bind(dbx.Params{"user": c.userID}).All(&ratings)
	if err != nil {
		return err
	}
	c.ratings = make(map[string]string, len(ratings))
	for _, rating := range ratings {
		c.ratings[rating.Track] = rating.Value
	}
	return nil
}

func normalized(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(strings.TrimSpace(text)))
}

func catalogStrings(value any) []string {
	if value == nil {
		return nil
	}
	if names, ok := value.([]string); ok {
		return names
	}
	values, _ := value.([]any)
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = v.(string)
	}
	return names
}

type catalogIDs map[string]bool

func (ids catalogIDs) intersects(credits []string) bool {
	if ids == nil {
		return true
	}
	for _, id := range credits {
		if ids[id] {
			return true
		}
	}
	return false
}

type musicResult struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

func resolveNames(names []string, rows []catalogName) []musicResult {
	results := make([]musicResult, 0, len(names))
	pending := make(map[string]int, len(names))
	for _, name := range names {
		key := normalized(name)
		if _, ok := pending[key]; !ok {
			pending[key] = len(results)
			results = append(results, musicResult{Name: strings.TrimSpace(name)})
		}
	}
	for i := range rows {
		row := &rows[i]
		key := normalized(row.Name)
		if at, ok := pending[key]; ok {
			results[at] = musicResult{ID: row.ID, Name: row.Name}
			delete(pending, key)
			if len(pending) == 0 {
				break
			}
		}
	}
	return results
}

func (c *Catalog) Music(block Block) (map[string]any, error) {
	props := maps.Clone(block.Props)
	results := make([]musicResult, 0, 6)
	props["results"] = results
	query, _ := props["query"].(string)
	artist, _ := props["artist"].(string)
	needle, credit := normalized(query), normalized(artist)
	if query != "" && needle == "" || artist != "" && credit == "" {
		return props, nil
	}
	var artists catalogIDs
	if credit != "" || block.Type == "Artists" {
		if err := c.loadArtists(); err != nil {
			return nil, err
		}
	}
	if credit != "" {
		artists = make(catalogIDs)
		for i := range c.artists.rows {
			row := &c.artists.rows[i]
			if strings.Contains(normalized(row.Name), credit) {
				artists[row.ID] = true
			}
		}
		if len(artists) == 0 {
			return props, nil
		}
	}
	match := func(id, name string, credits []string) bool {
		if artists.intersects(credits) && (needle == "" || strings.Contains(normalized(name), needle)) {
			results = append(results, musicResult{ID: id, Name: name})
		}
		return len(results) == 6
	}
	switch block.Type {
	case "Artists", "Albums":
		rows := c.artists.rows
		if block.Type == "Albums" {
			if err := c.loadAlbums(); err != nil {
				return nil, err
			}
			rows = c.albums.rows
		}
		if names, ok := props["names"]; ok {
			results = resolveNames(catalogStrings(names), rows)
		} else {
			for i := range rows {
				row := &rows[i]
				if match(row.ID, row.Name, row.Artists) {
					break
				}
			}
		}
	case "Tracks":
		if err := c.loadTracks(); err != nil {
			return nil, err
		}
		if err := c.loadRatings(); err != nil {
			return nil, err
		}
		for i := range c.tracks {
			track := &c.tracks[i]
			if c.ratings[track.ID] != "dislike" && match(track.ID, track.Title, track.Artists) {
				break
			}
		}
	default:
		return nil, fmt.Errorf("unsupported music block %q", block.Type)
	}
	props["results"] = results
	return props, nil
}
