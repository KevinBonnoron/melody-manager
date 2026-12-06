package covers

import (
	"context"
	"net/url"
	"strings"
)

type wikimedia struct{}

func (wikimedia) Name() string { return SourceWikimedia }

func (wikimedia) Album(context.Context, string, string) ([]Candidate, error) { return nil, nil }

const wikimediaArtists = 3

func (wikimedia) Artist(ctx context.Context, artist string) ([]Candidate, error) {
	hits, err := searchMBArtists(ctx, artist, wikimediaArtists)
	if err != nil {
		return nil, err
	}

	var out []Candidate
	var firstErr error
	for _, hit := range hits {
		if hit.ID == "" || hit.Score < minShown {
			continue
		}
		file, err := commonsImage(ctx, hit.ID)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if file == "" {
			continue
		}
		path := endpoints.Commons + "/wiki/Special:FilePath/" + url.PathEscape(file)
		out = append(out, Candidate{
			Source:   SourceWikimedia,
			URL:      path + "?width=1000",
			ThumbURL: path + "?width=300",
			Title:    hit.Name,
			Subtitle: hit.Disambiguation,
			Score:    min(hit.Score, similarity(artist, hit.Name)),
		})
	}
	return out, firstErr
}

func commonsImage(ctx context.Context, mbid string) (string, error) {
	var artist struct {
		Relations []struct {
			Type string `json:"type"`
			URL  struct {
				Resource string `json:"resource"`
			} `json:"url"`
		} `json:"relations"`
	}
	if err := getJSON(ctx, true, endpoints.MusicBrainz+"/artist/"+url.PathEscape(mbid)+"?fmt=json&inc=url-rels", &artist); err != nil {
		return "", err
	}
	var entity string
	for _, rel := range artist.Relations {
		if rel.Type != "wikidata" {
			continue
		}
		entity = rel.URL.Resource[strings.LastIndex(rel.URL.Resource, "/")+1:]
		break
	}
	if entity == "" {
		return "", nil
	}

	var doc struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				Rank     string `json:"rank"`
				Mainsnak struct {
					Datavalue struct {
						Value any `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
		} `json:"entities"`
	}
	if err := getJSON(ctx, false, endpoints.Wikidata+"/wiki/Special:EntityData/"+url.PathEscape(entity)+".json", &doc); err != nil {
		return "", err
	}
	item, ok := doc.Entities[entity]
	if !ok {
		for _, other := range doc.Entities {
			item = other
			break
		}
	}

	var normal string
	for _, claim := range item.Claims["P18"] {
		file, _ := claim.Mainsnak.Datavalue.Value.(string)
		if file == "" || claim.Rank == "deprecated" {
			continue
		}
		if claim.Rank == "preferred" {
			return file, nil
		}
		if normal == "" {
			normal = file
		}
	}
	return normal, nil
}
