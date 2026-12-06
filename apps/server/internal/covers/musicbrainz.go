package covers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const userAgent = "MelodyManager/0.0.1 (https://github.com/melody-manager)"

// endpoints are variables so tests can point them at httptest servers.
var endpoints = struct {
	MusicBrainz string
	CoverArt    string
	Deezer      string
	Wikidata    string
	Commons     string
}{
	MusicBrainz: "https://musicbrainz.org/ws/2",
	CoverArt:    "https://coverartarchive.org",
	Deezer:      "https://api.deezer.com",
	Wikidata:    "https://www.wikidata.org",
	Commons:     "https://commons.wikimedia.org",
}

var mbInterval = 1100 * time.Millisecond

var (
	rateMu   sync.Mutex
	rateLast time.Time
)

var client = &http.Client{Timeout: 15 * time.Second}

var noRedirectClient = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// maxJSON bounds a decoded response; a Wikidata entity runs to a few MB.
const maxJSON = 16 << 20

func waitTurn(ctx context.Context) error {
	rateMu.Lock()
	defer rateMu.Unlock()
	if wait := mbInterval - time.Since(rateLast); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	rateLast = time.Now()
	return nil
}

func do(ctx context.Context, method, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	return client.Do(req)
}

const mbRetries = 2

func getJSON(ctx context.Context, limited bool, u string, out any) error {
	for attempt := 0; ; attempt++ {
		if limited {
			if err := waitTurn(ctx); err != nil {
				return err
			}
		}
		res, err := do(ctx, http.MethodGet, u)
		if err != nil {
			return err
		}
		if limited && res.StatusCode == http.StatusServiceUnavailable && attempt < mbRetries {
			_ = res.Body.Close()
			continue
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", requestHost(u), res.Status)
		}
		return json.NewDecoder(io.LimitReader(res.Body, maxJSON)).Decode(out)
	}
}

func requestHost(u string) string {
	if parsed, err := url.Parse(u); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return u
}

func luceneQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

type mbCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     struct {
		Name string `json:"name"`
	} `json:"artist"`
}

func creditNames(credits []mbCredit) (full, first string) {
	var b strings.Builder
	for i, c := range credits {
		name := c.Name
		if name == "" {
			name = c.Artist.Name
		}
		if i == 0 {
			first = name
		}
		b.WriteString(name)
		b.WriteString(c.JoinPhrase)
	}
	return strings.TrimSpace(b.String()), first
}

type coverArtArchive struct{}

func (coverArtArchive) Name() string { return SourceCoverArt }

func (coverArtArchive) Artist(context.Context, string) ([]Candidate, error) { return nil, nil }

type mbReleaseGroup struct {
	ID           string     `json:"id"`
	Score        int        `json:"score"`
	Title        string     `json:"title"`
	FirstRelease string     `json:"first-release-date"`
	ArtistCredit []mbCredit `json:"artist-credit"`
}

func (coverArtArchive) Album(ctx context.Context, album, artist string) ([]Candidate, error) {
	q := "releasegroup:" + luceneQuote(album) + " AND artist:" + luceneQuote(artist)
	var data struct {
		Groups []mbReleaseGroup `json:"release-groups"`
	}
	if err := getJSON(ctx, true, endpoints.MusicBrainz+"/release-group/?fmt=json&limit="+strconv.Itoa(perSource)+"&query="+url.QueryEscape(q), &data); err != nil {
		return nil, err
	}

	found := make([]*Candidate, len(data.Groups))
	errs := make([]error, len(data.Groups))
	var wg sync.WaitGroup
	for i, g := range data.Groups {
		if g.ID == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i], errs[i] = coverArtCandidate(ctx, g, album, artist)
		}()
	}
	wg.Wait()

	var out []Candidate
	for _, c := range found {
		if c != nil {
			out = append(out, *c)
		}
	}
	return out, errors.Join(errs...)
}

// The error comes with whatever was confirmed: a failed probe is not a miss, and does not discard what another proved.
func coverArtCandidate(ctx context.Context, g mbReleaseGroup, album, artist string) (*Candidate, error) {
	base := endpoints.CoverArt + "/release-group/" + url.PathEscape(g.ID) + "/front"
	thumb := base + "-500"
	if found, err := exists(ctx, thumb); !found {
		return nil, err
	}
	full := base + "-1200"
	hasFull, probeErr := exists(ctx, full)
	if !hasFull {
		full = thumb
	}

	credited, first := creditNames(g.ArtistCredit)
	score := min(g.Score, similarity(album, g.Title), max(similarity(artist, credited), similarity(artist, first)))
	subtitle := credited
	if year := yearOf(g.FirstRelease); year != "" {
		if subtitle != "" {
			subtitle += " · "
		}
		subtitle += year
	}
	return &Candidate{
		Source:   SourceCoverArt,
		URL:      full,
		ThumbURL: thumb,
		Title:    g.Title,
		Subtitle: subtitle,
		Score:    score,
	}, probeErr
}

func yearOf(date string) string {
	if len(date) >= 4 {
		if _, err := strconv.Atoi(date[:4]); err == nil {
			return date[:4]
		}
	}
	return ""
}

// The redirect to archive.org is not followed: it can take minutes to answer.
func exists(ctx context.Context, u string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := noRedirectClient.Do(req)
	if err != nil {
		return false, err
	}
	_ = res.Body.Close()
	switch {
	case res.StatusCode == http.StatusOK || (res.StatusCode >= 300 && res.StatusCode < 400 && res.Header.Get("Location") != ""):
		return true, nil
	case res.StatusCode >= 500 || res.StatusCode == http.StatusRequestTimeout || res.StatusCode == http.StatusTooManyRequests:
		return false, fmt.Errorf("cover art probe %s answered %s", requestHost(u), res.Status)
	}
	return false, nil
}

type mbArtist struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Score          int    `json:"score"`
	Disambiguation string `json:"disambiguation"`
}

func searchMBArtists(ctx context.Context, name string, limit int) ([]mbArtist, error) {
	var data struct {
		Artists []mbArtist `json:"artists"`
	}
	q := "artist:" + luceneQuote(name)
	if err := getJSON(ctx, true, endpoints.MusicBrainz+"/artist/?fmt=json&limit="+strconv.Itoa(limit)+"&query="+url.QueryEscape(q), &data); err != nil {
		return nil, err
	}
	return data.Artists, nil
}
