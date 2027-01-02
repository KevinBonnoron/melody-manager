package askmelody

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"
)

type LibraryResult struct {
	Search map[string]any `json:"search"`
	Total  int            `json:"total"`
	Tracks []LibraryTrack `json:"tracks"`
}

type LibraryTrack struct {
	Title   string `json:"title"`
	Artists string `json:"artists,omitempty"`
	Album   string `json:"album,omitempty"`
	Genres  string `json:"genres,omitempty"`
	Year    int    `json:"year,omitempty"`
}

const libraryPageSize = 12

var (
	unsafeLabel = regexp.MustCompile(`(?i)[\\/]|\b(?:https?|ftps?|file|data|mailto|spotify):|\b[a-z][a-z0-9+.-]*:\S|\bwww\.|\.\p{L}[\p{L}\d-]+|\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	pairedName  = regexp.MustCompile(`^\p{Lu}[\p{L}&]*/\p{Lu}\p{L}*$`)
	dottedName  = regexp.MustCompile(`^(?:(?:Dr|Mr|Mrs|Ms|St)\.\p{Lu}\p{Ll}+|Pt\.[IVXLCDM]+)$`)
)

func safeLibraryName(value string) bool {
	if !strings.ContainsAny(value, `\/:.`) || !unsafeLabel.MatchString(value) || pairedName.MatchString(value) {
		return true
	}
	if !dottedName.MatchString(value) {
		return false
	}
	_, suffix, _ := strings.Cut(value, ".")
	suffix = strings.ToLower(suffix)
	switch suffix {
	case "aac", "alac", "flac", "ogg", "opus", "wav", "wma":
		return false
	}
	_, registered := publicsuffix.PublicSuffix(suffix)
	return !registered
}

func libraryLabel(text string) string {
	value := strings.TrimSpace(text)
	if !safeLibraryName(value) {
		return ""
	}
	return limitLibraryLabel(value)
}

func limitLibraryLabel(value string) string {
	if len(value) > 160 {
		n := 0
		for i := range value {
			if n == 160 {
				return value[:i]
			}
			n++
		}
	}
	return value
}

func (index *catalogIndex) labels(ids []string, label func(string) string) string {
	var result string
	for _, id := range ids {
		row := index.lookup(id)
		if row == nil {
			continue
		}
		name := label(row.Name)
		if name == "" {
			continue
		}
		if result == "" {
			result = name
		} else {
			result += ", " + name
		}
		if len(result) >= 160 && utf8.RuneCountInString(result) >= 160 {
			return limitLibraryLabel(result)
		}
	}
	return result
}

func (track LibraryTrack) containsAll(terms []string) bool {
	text := normalizeFilter(track.Title) + " " + normalizeFilter(track.Artists) + " " + normalizeFilter(track.Album) + " " + normalizeFilter(track.Genres)
	if track.Year != 0 {
		text += " " + strconv.Itoa(track.Year)
	}
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

func (track *catalogTrack) releaseYear(album *catalogName, maxYear int) int {
	valid := func(year float64) bool {
		return year >= 1000 && year <= float64(maxYear) && year == float64(int(year))
	}
	if valid(track.Year) {
		return int(track.Year)
	}
	if album != nil && valid(album.Year) {
		return int(album.Year)
	}
	return 0
}

func (c *Catalog) Search(search map[string]any) (LibraryResult, error) {
	if err := c.loadTrackContext(true, true, true); err != nil {
		return LibraryResult{}, err
	}
	labels := make(map[string]string)
	label := func(text string) string {
		if value, ok := labels[text]; ok {
			return value
		}
		value := libraryLabel(text)
		labels[text] = value
		return value
	}
	normalizeName := func(name string) string { return normalizeFilter(label(name)) }
	artists := c.artists.matchingOne(search["artist"], normalizeName)
	albums := c.albums.matchingOne(search["album"], normalizeName)
	genres := c.genres.matchingOne(search["genre"], normalizeName)
	from, to := catalogNumber(search["fromYear"]), catalogNumber(search["toYear"])
	offset := catalogNumber(search["offset"])
	query, _ := search["query"].(string)
	terms := strings.Fields(normalizeFilter(query))
	maxYear := time.Now().Year() + 1
	result := LibraryResult{Search: search, Tracks: make([]LibraryTrack, 0, libraryPageSize)}
	for i := range c.tracks {
		t := &c.tracks[i]
		if albums != nil && !albums[t.Album] || !artists.intersects(t.Artists) || !genres.intersects(t.Genres) {
			continue
		}
		album := c.albums.lookup(t.Album)
		year := t.releaseYear(album, maxYear)
		if !withinYears(year, from, to) {
			continue
		}
		title := libraryLabel(t.Title)
		if title == "" {
			continue
		}
		onPage := result.Total >= offset && len(result.Tracks) < libraryPageSize
		if onPage || len(terms) > 0 {
			track := LibraryTrack{
				Title:   title,
				Artists: c.artists.labels(t.Artists, label),
				Genres:  c.genres.labels(t.Genres, label),
				Year:    year,
			}
			if album != nil {
				track.Album = label(album.Name)
			}
			if len(terms) > 0 && !track.containsAll(terms) {
				continue
			}
			if onPage {
				result.Tracks = append(result.Tracks, track)
			}
		}
		result.Total++
	}
	return result, nil
}
