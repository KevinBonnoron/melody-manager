// Package covers finds artwork for albums and artists on external services.
package covers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
)

const (
	SourceCoverArt  = "coverartarchive"
	SourceDeezer    = "deezer"
	SourceWikimedia = "wikimedia"
)

// AutoThreshold is the lowest score (0..100) at which a candidate is applied without a person looking.
const AutoThreshold = 90

const minShown = 60

const perSource = 6

type Candidate struct {
	Source   string `json:"source"`
	URL      string `json:"url"`
	ThumbURL string `json:"thumbUrl"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Score    int    `json:"score"`
}

type source interface {
	Name() string
	Album(ctx context.Context, album, artist string) ([]Candidate, error)
	Artist(ctx context.Context, artist string) ([]Candidate, error)
}

var sources = []source{coverArtArchive{}, deezer{}, wikimedia{}}

// AlbumCandidates lists the artwork the sources offer for an album, best first; a failing source is skipped.
func AlbumCandidates(ctx context.Context, album, artist string) []Candidate {
	found, _ := searchAlbum(ctx, album, artist)
	return found
}

// ArtistCandidates is AlbumCandidates for an artist image.
func ArtistCandidates(ctx context.Context, artist string) []Candidate {
	found, _ := searchArtist(ctx, artist)
	return found
}

func searchAlbum(ctx context.Context, album, artist string) ([]Candidate, error) {
	if album == "" || artist == "" {
		return nil, nil
	}
	return gather(ctx, func(s source) ([]Candidate, error) { return s.Album(ctx, album, artist) })
}

func searchArtist(ctx context.Context, artist string) ([]Candidate, error) {
	if artist == "" {
		return nil, nil
	}
	return gather(ctx, func(s source) ([]Candidate, error) { return s.Artist(ctx, artist) })
}

// BestAlbum returns the candidate to apply unattended; an error means a source failed, so no match proves nothing.
func BestAlbum(ctx context.Context, album, artist string) (Candidate, bool, error) {
	return best(searchAlbum(ctx, album, artist))
}

// BestArtist is BestAlbum for an artist image.
func BestArtist(ctx context.Context, artist string) (Candidate, bool, error) {
	return best(searchArtist(ctx, artist))
}

func best(found []Candidate, err error) (Candidate, bool, error) {
	if len(found) == 0 || found[0].Score < AutoThreshold {
		return Candidate{}, false, err
	}
	return found[0], true, err
}

func gather(ctx context.Context, ask func(source) ([]Candidate, error)) ([]Candidate, error) {
	results := make([][]Candidate, len(sources))
	errs := make([]error, len(sources))
	var wg sync.WaitGroup
	for i, s := range sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found, err := ask(s)
			results[i] = found
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("artwork source failed", "source", s.Name(), "error", err)
				}
				errs[i] = fmt.Errorf("%s: %w", s.Name(), err)
			}
		}()
	}
	wg.Wait()
	return merge(results), errors.Join(errs...)
}

func merge(results [][]Candidate) []Candidate {
	var all []Candidate
	seen := map[string]bool{}
	for _, found := range results {
		for _, c := range found {
			if c.URL == "" || c.Score < minShown || seen[c.URL] {
				continue
			}
			seen[c.URL] = true
			all = append(all, c)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Score > all[j].Score })
	return all
}
