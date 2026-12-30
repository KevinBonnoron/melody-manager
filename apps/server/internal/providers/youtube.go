package providers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	neturl "net/url"
	"strings"
	"sync"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

// YouTube uses yt-dlp for search, resolution and streaming.
type YouTube struct{}

func (YouTube) ID() string { return "youtube" }

func (YouTube) Search(ctx context.Context, query string, typ domain.SearchResultType, cfg Config) ([]domain.SearchResult, error) {
	if typ != domain.ResultTrack {
		return nil, nil
	}
	cookiesFile, cleanup := writeCookies(cfg)
	defer cleanup()
	entries, err := ytdlp.SearchEntries(ctx, "ytsearch20:"+query, cookiesFile)
	if err != nil {
		return nil, err
	}
	return mapSearchResults(entries, "youtube"), nil
}

func (y YouTube) ResolveTracks(ctx context.Context, url string, cfg Config) ([]domain.ResolvedTrack, error) {
	tracks, _, err := y.ResolvePlaylist(ctx, url, cfg, false)
	return tracks, err
}

var ErrEndlessPlaylist = errors.New("a YouTube mix is generated for each viewer and never ends, so it cannot be imported as a playlist")

var ErrEmptyPlaylist = errors.New("the playlist has no entries")

func (YouTube) ResolvePlaylist(ctx context.Context, url string, cfg Config, whole bool) ([]domain.ResolvedTrack, int, error) {
	cookiesFile, cleanup := writeCookies(cfg)
	defer cleanup()
	avatars := newChannelAvatars(func(ctx context.Context, channelURL string) string {
		avatar, _ := ytdlp.ChannelAvatar(ctx, channelURL, cookiesFile)
		return avatar
	})

	link := parseYouTubeLink(url)
	if link.list == "" || (!whole && !link.listOnly) {
		tracks, err := resolveYouTubeVideo(ctx, url, cookiesFile, avatars)
		return tracks, 0, err
	}
	if isYouTubeMix(link.list) {
		return nil, 0, ErrEndlessPlaylist
	}

	entries, err := ytdlp.ExtractPlaylistTracks(ctx, youtubePlaylistURL(link.list), cookiesFile)
	if err != nil {
		return nil, 0, err
	}
	return resolveEach(ctx, entries, playlistWorkers, func(entry ytdlp.TrackInfo) ([]domain.ResolvedTrack, error) {
		if entry.ID == "" {
			return nil, errors.New("the entry names no video")
		}
		return resolveYouTubeVideo(ctx, "https://www.youtube.com/watch?v="+neturl.QueryEscape(entry.ID), cookiesFile, avatars)
	})
}

func (YouTube) PlaylistOrigin(url string) string {
	link := parseYouTubeLink(url)
	if link.list == "" || isYouTubeMix(link.list) {
		return url
	}
	return youtubePlaylistURL(link.list)
}

func youtubePlaylistURL(list string) string {
	return "https://www.youtube.com/playlist?list=" + neturl.QueryEscape(list)
}

type youtubeLink struct {
	list     string
	listOnly bool
}

func parseYouTubeLink(raw string) youtubeLink {
	u, err := neturl.Parse(raw)
	if err != nil {
		return youtubeLink{}
	}
	q := u.Query()
	list := q.Get("list")
	if list == "" {
		return youtubeLink{}
	}
	path := strings.TrimSuffix(u.Path, "/")
	return youtubeLink{list: list, listOnly: path == "/playlist" || (path == "/watch" && q.Get("v") == "")}
}

func isYouTubeMix(list string) bool {
	return strings.HasPrefix(list, "RD") && !strings.HasPrefix(list, "RDCLAK5uy_")
}

const playlistWorkers = 4

func resolveEach(ctx context.Context, entries []ytdlp.TrackInfo, workers int, resolve func(ytdlp.TrackInfo) ([]domain.ResolvedTrack, error)) ([]domain.ResolvedTrack, int, error) {
	if len(entries) == 0 {
		return nil, 0, ErrEmptyPlaylist
	}

	resolved := make([][]domain.ResolvedTrack, len(entries))
	failures := make([]error, len(entries))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(workers, len(entries)) {
		wg.Go(func() {
			for i := range jobs {
				resolved[i], failures[i] = resolve(entries[i])
			}
		})
	}
	for i := range entries {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	var tracks []domain.ResolvedTrack
	skipped := 0
	var lastFailure error
	for i, err := range failures {
		if err != nil {
			skipped++
			lastFailure = err
			slog.Info("a playlist entry was skipped", "video", entries[i].ID, "reason", ytdlp.Reason(err))
			continue
		}
		tracks = append(tracks, resolved[i]...)
	}
	if len(tracks) == 0 {
		return nil, skipped, fmt.Errorf("none of the playlist's %d entries could be resolved: %w", skipped, lastFailure)
	}
	numberSharedAlbums(tracks)
	return tracks, skipped, nil
}

// Chapters number the album they land in, so videos landing in one uploader-named album count on from each other.
func numberSharedAlbums(tracks []domain.ResolvedTrack) {
	type album struct{ artist, name string }
	at := map[album][]int{}
	for i, t := range tracks {
		if !t.AlbumOwn && t.Metadata.StartTime != nil && t.Metadata.TrackNumber != nil {
			key := album{t.ArtistName, t.AlbumName}
			at[key] = append(at[key], i)
		}
	}
	for _, indexes := range at {
		for n, i := range indexes {
			number, total := n+1, len(indexes)
			tracks[i].Metadata.TrackNumber = &number
			tracks[i].Metadata.TotalTracks = &total
		}
	}
}

func resolveYouTubeVideo(ctx context.Context, url, cookiesFile string, avatars *channelAvatars) ([]domain.ResolvedTrack, error) {
	info, err := ytdlp.ExtractTrackInfo(ctx, url, cookiesFile)
	if err != nil {
		return nil, err
	}
	base := ytdlp.BuildResolvedTrack(*info, "youtube")
	base.ArtistImageURL = avatars.of(ctx, firstNonEmpty(info.ChannelURL, info.UploaderURL))
	return resolvedYouTubeTracks(*info, base), nil
}

type channelAvatars struct {
	fetch func(ctx context.Context, channelURL string) string
	mu    sync.Mutex
	known map[string]*avatarLookup
}

type avatarLookup struct {
	done   chan struct{}
	avatar string
}

func newChannelAvatars(fetch func(ctx context.Context, channelURL string) string) *channelAvatars {
	return &channelAvatars{fetch: fetch, known: map[string]*avatarLookup{}}
}

func (c *channelAvatars) of(ctx context.Context, channelURL string) string {
	c.mu.Lock()
	lookup, started := c.known[channelURL]
	if !started {
		lookup = &avatarLookup{done: make(chan struct{})}
		c.known[channelURL] = lookup
	}
	c.mu.Unlock()

	if !started {
		lookup.avatar = c.fetch(ctx, channelURL)
		close(lookup.done)
		return lookup.avatar
	}
	select {
	case <-lookup.done:
		return lookup.avatar
	case <-ctx.Done():
		return ""
	}
}

func resolvedYouTubeTracks(info ytdlp.TrackInfo, base domain.ResolvedTrack) []domain.ResolvedTrack {
	// An album the uploader names is a real release we may only see one track of; one we
	// name after the video is whole by construction, so we know what kind of release it is.
	ownAlbum := info.Album == "" && info.Title != ""
	base.AlbumIncomplete = !ownAlbum
	if len(info.Chapters) > 1 {
		if ownAlbum {
			base.AlbumName = info.Title
			base.AlbumOwn = true
		}
		tracks := make([]domain.ResolvedTrack, 0, len(info.Chapters))
		seconds := 0
		total, disc := len(info.Chapters), 1
		for i, ch := range info.Chapters {
			t := base
			st, et := ch.StartTime, ch.EndTime
			number := i + 1
			t.Title = ch.Title
			t.Duration = int(et - st)
			t.Metadata.StartTime = &st
			t.Metadata.EndTime = &et
			t.Metadata.TrackNumber = &number
			t.Metadata.TotalTracks = &total
			t.Metadata.DiscNumber = &disc
			seconds += t.Duration
			tracks = append(tracks, t)
		}
		if ownAlbum {
			kind := domain.ClassifyAlbum(len(tracks), seconds)
			for i := range tracks {
				tracks[i].AlbumType = kind
			}
		}
		return tracks
	}
	if ownAlbum {
		base.AlbumName = info.Title
		base.AlbumType = domain.ClassifyAlbum(1, base.Duration)
		base.AlbumOwn = true
	}
	return []domain.ResolvedTrack{base}
}

func (YouTube) ResolveStream(ctx context.Context, sourceURL string, cfg Config) (*Stream, error) {
	cookiesFile, cleanup := writeCookies(cfg)
	defer cleanup()
	url, err := ytdlp.StreamURL(ctx, sourceURL, cookiesFile)
	if err != nil {
		return nil, err
	}
	return &Stream{Kind: "url", URL: url}, nil
}

// ForgetStream drops the address held for this source under these credentials.
func (YouTube) ForgetStream(sourceURL string, cfg Config) {
	cookiesFile, cleanup := writeCookies(cfg)
	defer cleanup()
	ytdlp.InvalidateStreamURL(sourceURL, cookiesFile)
}

var (
	_ Searcher         = YouTube{}
	_ StreamForgetter  = YouTube{}
	_ TrackResolver    = YouTube{}
	_ PlaylistResolver = YouTube{}
	_ StreamResolver   = YouTube{}
)

func mapSearchResults(entries []ytdlp.TrackInfo, source string) []domain.SearchResult {
	out := make([]domain.SearchResult, 0, len(entries))
	for _, e := range entries {
		// Flat YouTube results also contain channels and playlists (YoutubeTab).
		if source == "youtube" && e.IEKey != "Youtube" {
			continue
		}
		out = append(out, domain.SearchResult{
			Type:     domain.ResultTrack,
			Title:    e.Title,
			Subtitle: firstNonEmpty(e.Artist, e.Uploader, e.Channel),
			Source:   source,
			Origin:   e.WebpageURL,
			CoverURL: e.Thumbnail,
			Duration: int(e.Duration),
		})
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func (YouTube) PlaylistName(ctx context.Context, url string, cfg Config) (string, error) {
	cookiesFile, cleanup := writeCookies(cfg)
	defer cleanup()
	info, err := ytdlp.ExtractPlaylistInfo(ctx, url, cookiesFile)
	if err != nil {
		return "", err
	}
	return info.Title, nil
}
