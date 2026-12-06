package covers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type deezer struct{}

func (deezer) Name() string { return SourceDeezer }

const deezerImage = 1000

type deezerAlbum struct {
	Title       string `json:"title"`
	CoverMedium string `json:"cover_medium"`
	CoverXL     string `json:"cover_xl"`
	Artist      struct {
		Name string `json:"name"`
	} `json:"artist"`
}

type deezerArtist struct {
	Name          string `json:"name"`
	PictureMedium string `json:"picture_medium"`
	PictureXL     string `json:"picture_xl"`
}

func isPlaceholder(u string) bool {
	return u == "" || strings.Contains(u, "/images/artist//") || strings.Contains(u, "/images/cover//")
}

func (deezer) Album(ctx context.Context, album, artist string) ([]Candidate, error) {
	var data struct {
		Data []deezerAlbum `json:"data"`
	}
	strict := "artist:" + luceneQuote(artist) + " album:" + luceneQuote(album)
	if err := deezerSearch(ctx, "album", strict, &data); err != nil {
		return nil, err
	}
	if len(data.Data) == 0 {
		// The fielded query is strict about punctuation; a plain one is not.
		if err := deezerSearch(ctx, "album", artist+" "+album, &data); err != nil {
			return nil, err
		}
	}

	var out []Candidate
	for _, a := range data.Data {
		if isPlaceholder(a.CoverXL) {
			continue
		}
		out = append(out, Candidate{
			Source:   SourceDeezer,
			URL:      a.CoverXL,
			ThumbURL: firstNonEmpty(a.CoverMedium, a.CoverXL),
			Title:    a.Title,
			Subtitle: a.Artist.Name,
			Width:    deezerImage,
			Height:   deezerImage,
			Score:    min(similarity(album, a.Title), similarity(artist, a.Artist.Name)),
		})
	}
	return out, nil
}

func (deezer) Artist(ctx context.Context, artist string) ([]Candidate, error) {
	var data struct {
		Data []deezerArtist `json:"data"`
	}
	if err := deezerSearch(ctx, "artist", luceneQuote(artist), &data); err != nil {
		return nil, err
	}

	var out []Candidate
	for _, a := range data.Data {
		if isPlaceholder(a.PictureXL) {
			continue
		}
		out = append(out, Candidate{
			Source:   SourceDeezer,
			URL:      a.PictureXL,
			ThumbURL: firstNonEmpty(a.PictureMedium, a.PictureXL),
			Title:    a.Name,
			Width:    deezerImage,
			Height:   deezerImage,
			Score:    similarity(artist, a.Name),
		})
	}
	return out, nil
}

// Deezer reports failures as an error object inside a 200 response.
func deezerSearch(ctx context.Context, kind, query string, out any) error {
	u := endpoints.Deezer + "/search/" + kind + "?limit=" + strconv.Itoa(perSource) + "&q=" + url.QueryEscape(query)
	var body json.RawMessage
	if err := getJSON(ctx, false, u, &body); err != nil {
		return err
	}
	var failure struct {
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &failure); err == nil && failure.Error != nil {
		return fmt.Errorf("deezer: %s (code %d): %s", failure.Error.Type, failure.Error.Code, failure.Error.Message)
	}
	return json.Unmarshal(body, out)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
