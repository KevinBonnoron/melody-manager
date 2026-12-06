package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/KevinBonnoron/melody-manager/api/internal/covers"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

var originSources = map[string]bool{"youtube": true, "spotify": true, "soundcloud": true, "bandcamp": true}

const maxOriginVideos = 4

var originClient = &http.Client{Timeout: 10 * time.Second}

var (
	youtubeThumbBase = "https://i.ytimg.com/vi/"
	youtubeOEmbed    = "https://www.youtube.com/oembed"
	channelAvatar    = func(ctx context.Context, channelURL string) (string, error) {
		return ytdlp.ChannelAvatar(ctx, channelURL, "")
	}
)

func youtubeVideoID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch {
	case host == "youtu.be":
		return strings.Trim(u.Path, "/")
	case host == "youtube.com" || host == "m.youtube.com" || host == "music.youtube.com":
		if id := u.Query().Get("v"); id != "" {
			return id
		}
		if rest, ok := strings.CutPrefix(u.Path, "/shorts/"); ok {
			return strings.Trim(rest, "/")
		}
	}
	return ""
}

func originTracks(app core.App, filter string, params dbx.Params) []*core.Record {
	recs, err := app.FindRecordsByFilter("tracks", filter, "", 0, 0, params)
	if err != nil {
		return nil
	}
	return recs
}

// Provider covers know fan uploads no catalogue does; a failed probe makes a no-match prove nothing.
func albumOriginCandidates(ctx context.Context, app core.App, album *core.Record) ([]covers.Candidate, error) {
	var out []covers.Candidate
	var probeErr error
	videos := map[string]bool{}
	seen := map[string]bool{}
	for _, track := range originTracks(app, "album = {:album}", dbx.Params{"album": album.Id}) {
		source := track.GetString("source")
		if id := youtubeVideoID(track.GetString("origin")); id != "" {
			if videos[id] || len(videos) >= maxOriginVideos {
				continue
			}
			videos[id] = true
			c, ok, err := youtubeThumbnail(ctx, id, album.GetString("name"))
			if ok {
				out = append(out, c)
			} else if err != nil && probeErr == nil {
				probeErr = err
			}
			continue
		}
		var meta domain.TrackMetadata
		_ = track.UnmarshalJSONField("metadata", &meta)
		if !originSources[source] || meta.CoverArtURL == "" || seen[meta.CoverArtURL] {
			continue
		}
		seen[meta.CoverArtURL] = true
		out = append(out, covers.Candidate{Source: source, URL: meta.CoverArtURL, ThumbURL: meta.CoverArtURL, Title: album.GetString("name"), Score: 100})
	}
	// A video whose thumbnail could not be fetched still makes the album ambiguous.
	if len(videos)+len(seen) > 1 {
		for i := range out {
			out[i].Score = covers.AutoThreshold - 1
		}
	}
	return out, probeErr
}

// maxresdefault only exists for HD uploads.
func youtubeThumbnail(ctx context.Context, id, title string) (covers.Candidate, bool, error) {
	base := youtubeThumbBase + url.PathEscape(id) + "/"
	c := covers.Candidate{Source: "youtube", ThumbURL: base + "hqdefault.jpg", Title: title, Score: 100}
	found, maxErr := originExists(ctx, base+"maxresdefault.jpg")
	if found {
		c.URL, c.Width, c.Height = base+"maxresdefault.jpg", 1280, 720
		return c, true, nil
	}
	found, err := originExists(ctx, c.ThumbURL)
	if found {
		c.URL, c.Width, c.Height = c.ThumbURL, 480, 360
		return c, true, nil
	}
	return covers.Candidate{}, false, errors.Join(maxErr, err)
}

// originExists reports whether u is there; a 404 or 403 answers no, any other failure is an error.
func originExists(ctx context.Context, u string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return false, err
	}
	res, err := originClient.Do(req)
	if err != nil {
		return false, err
	}
	_ = res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound, http.StatusForbidden:
		return false, nil
	}
	return false, fmt.Errorf("%s: %s", req.URL.Host, res.Status)
}

// Imports name the artist after the channel, so a channel of the same name is a sure match.
func artistOriginCandidates(ctx context.Context, app core.App, artist *core.Record) ([]covers.Candidate, error) {
	name := artist.GetString("name")
	var out []covers.Candidate
	var lookupErr error
	channels := map[string]bool{}
	visited := map[string]bool{}
	for _, track := range originTracks(app, "artists ~ {:artist} && source = 'youtube'", dbx.Params{"artist": artist.Id}) {
		id := youtubeVideoID(track.GetString("origin"))
		if id == "" || visited[id] {
			continue
		}
		if len(visited) >= maxOriginVideos || ctx.Err() != nil {
			break
		}
		visited[id] = true
		channel, author, err := youtubeChannel(ctx, id)
		if err != nil && lookupErr == nil {
			lookupErr = err
		}
		if channel == "" || channels[channel] {
			continue
		}
		channels[channel] = true
		avatar, err := channelAvatar(ctx, channel)
		if err != nil && lookupErr == nil {
			lookupErr = err
		}
		if avatar == "" {
			continue
		}
		score := covers.AutoThreshold - 1
		if strings.EqualFold(strings.TrimSpace(author), strings.TrimSpace(name)) {
			score = 100
		}
		out = append(out, covers.Candidate{Source: "youtube", URL: avatar, ThumbURL: avatar, Title: author, Score: score})
	}
	if len(channels) > 1 {
		for i := range out {
			out[i].Score = min(out[i].Score, covers.AutoThreshold-1)
		}
	}
	return out, lookupErr
}

// oEmbed answers 404, 401 or 403 for a video it does not describe: that is no channel, not a failure.
func youtubeChannel(ctx context.Context, videoID string) (channelURL, author string, err error) {
	q := url.Values{"format": {"json"}, "url": {"https://www.youtube.com/watch?v=" + videoID}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, youtubeOEmbed+"?"+q.Encode(), nil)
	if err != nil {
		return "", "", err
	}
	res, err := originClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		return "", "", nil
	default:
		return "", "", fmt.Errorf("%s: %s", req.URL.Host, res.Status)
	}
	var body struct {
		AuthorName string `json:"author_name"`
		AuthorURL  string `json:"author_url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", "", err
	}
	return body.AuthorURL, body.AuthorName, nil
}

func withOrigin(origin, found []covers.Candidate) []covers.Candidate {
	out := append([]covers.Candidate{}, origin...)
	seen := map[string]bool{}
	for _, c := range origin {
		seen[c.URL] = true
	}
	for _, c := range found {
		if !seen[c.URL] {
			out = append(out, c)
		}
	}
	return out
}

func sureOrigin(origin []covers.Candidate) (covers.Candidate, bool) {
	if len(origin) == 1 && origin[0].Score >= covers.AutoThreshold {
		return origin[0], true
	}
	return covers.Candidate{}, false
}
