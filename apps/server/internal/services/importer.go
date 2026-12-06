// Package services holds the business logic ported from server/src/services.
package services

import (
	"context"
	"fmt"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/KevinBonnoron/melody-manager/api/internal/covers"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/providers"
)

// ImportKind is what the caller asked to import.
type ImportKind string

const (
	KindTrack    ImportKind = "tracks"
	KindAlbum    ImportKind = "albums"
	KindArtist   ImportKind = "artists"
	KindPlaylist ImportKind = "playlists"
)

// Import resolves a URL via its provider and persists the resulting tracks (creating
// artists/albums as needed).
func Import(ctx context.Context, app core.App, reg *providers.Registry, url string, kind ImportKind, userID string) (records []*core.Record, skipped int, err error) {
	providerID := providers.DetectFromURL(url)
	if providerID == "" {
		return nil, 0, fmt.Errorf("no provider matches URL: %s", url)
	}
	if !pbx.ProviderUsable(app, userID, providerID, "import") {
		return nil, 0, fmt.Errorf("%w: %s", ErrProviderUnavailable, providerID)
	}
	cfg := pbx.EffectiveConfig(app, userID, providerID)

	resolver := reg.TrackResolver(providerID)
	if resolver == nil {
		catalog := reg.CatalogResolver(providerID)
		if catalog == nil {
			return nil, 0, fmt.Errorf("provider %q cannot resolve tracks", providerID)
		}

		meta, err := catalog.ResolveCatalogTrack(ctx, url, cfg)
		if err != nil {
			return nil, 0, err
		}

		playable, err := resolvePlayable(ctx, app, reg, meta, userID)
		if err != nil {
			return nil, 0, err
		}

		rec, err := persistTrack(ctx, app, playable)
		if err != nil {
			return nil, 0, err
		}
		if userID != "" {
			autoLikeAlbums(app, userID, []*core.Record{rec})
		}
		return []*core.Record{rec}, 0, nil
	}

	var resolved []domain.ResolvedTrack
	if lister, ok := resolver.(providers.PlaylistResolver); ok {
		resolved, skipped, err = lister.ResolvePlaylist(ctx, url, cfg, kind == KindPlaylist)
	} else {
		resolved, err = resolver.ResolveTracks(ctx, url, cfg)
	}
	if err != nil {
		return nil, 0, err
	}

	out := make([]*core.Record, 0, len(resolved))
	if err := app.RunInTransaction(func(txApp core.App) error {
		out = out[:0]
		for _, rt := range resolved {
			rt.Source = providerID
			rec, err := persistTrack(ctx, txApp, rt)
			if err != nil {
				return err
			}
			out = append(out, rec)
		}
		return nil
	}); err != nil {
		return nil, 0, err
	}

	if kind == KindPlaylist {
		origin := url
		if lister, ok := resolver.(providers.PlaylistResolver); ok {
			origin = lister.PlaylistOrigin(url)
		}
		if err := persistPlaylist(ctx, app, resolver, cfg, origin, out, userID); err != nil {
			return nil, 0, err
		}
	}
	if userID != "" {
		autoLikeAlbums(app, userID, out)
	}
	return out, skipped, nil
}

func persistPlaylist(ctx context.Context, app core.App, resolver providers.TrackResolver, cfg providers.Config, url string, tracks []*core.Record, userID string) error {
	if len(tracks) == 0 {
		return nil
	}
	name := url
	if namer, ok := resolver.(providers.PlaylistNamer); ok {
		if title, err := namer.PlaylistName(ctx, url, cfg); err == nil && title != "" {
			name = title
		}
	}
	ids := make([]string, 0, len(tracks))
	for _, t := range tracks {
		ids = append(ids, t.Id)
	}
	playlist, err := getOrCreate(app, "playlists", "origin = {:u}", dbx.Params{"u": url}, func(r *core.Record) {
		r.Set("name", name)
		r.Set("type", "manual")
		r.Set("origin", url)
		r.Set("tracks", ids)
	})
	if err != nil {
		return err
	}
	if userID == "" {
		return nil
	}
	_, err = getOrCreate(app, "playlist_ratings", "user = {:u} && playlist = {:p}",
		dbx.Params{"u": userID, "p": playlist.Id}, func(r *core.Record) {
			r.Set("user", userID)
			r.Set("playlist", playlist.Id)
			r.Set("value", "like")
		})
	return err
}

func autoLikeAlbums(app core.App, userID string, tracks []*core.Record) {
	seen := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		albumID := t.GetString("album")
		if albumID == "" || seen[albumID] {
			continue
		}
		seen[albumID] = true
		if _, err := getOrCreate(app, "album_ratings", "user = {:u} && album = {:a}",
			dbx.Params{"u": userID, "a": albumID}, func(r *core.Record) {
				r.Set("user", userID)
				r.Set("album", albumID)
				r.Set("value", "like")
			}); err != nil {
			app.Logger().Warn("auto-like album failed", "album", albumID, "error", err)
		}
	}
}

func persistTrack(ctx context.Context, app core.App, rt domain.ResolvedTrack) (*core.Record, error) {
	filter := "origin = {:u}"
	params := dbx.Params{"u": rt.Origin}
	if rt.Metadata.StartTime != nil {
		filter += " && metadata.startTime = {:start}"
		params["start"] = *rt.Metadata.StartTime
	}
	if existing, err := app.FindFirstRecordByFilter("tracks", filter, params); err == nil {
		return existing, nil
	}
	artist, err := getOrCreate(app, "artists", "name = {:n}", dbx.Params{"n": rt.ArtistName}, func(r *core.Record) {
		r.Set("name", rt.ArtistName)
	})
	if err != nil {
		return nil, err
	}

	setAlbum := func(r *core.Record) {
		r.Set("name", rt.AlbumName)
		r.Set("artists", []string{artist.Id})
		if rt.Metadata.Year != nil {
			r.Set("year", *rt.Metadata.Year)
		}
		r.Set("typeIncomplete", rt.AlbumIncomplete || rt.AlbumType == "")
		if rt.AlbumOwn {
			r.Set("videoOrigin", rt.Origin)
		}
		if rt.AlbumType != "" {
			r.Set("type", rt.AlbumType)
		}
	}
	var album *core.Record
	if rt.AlbumOwn {
		album, err = getOrCreate(app, "albums", "videoOrigin = {:origin}", dbx.Params{"origin": rt.Origin}, setAlbum)
	} else {
		album, err = getOrCreate(app, "albums", "name = {:n} && artists ~ {:a} && videoOrigin = ''", dbx.Params{"n": rt.AlbumName, "a": artist.Id}, setAlbum)
	}
	if err != nil {
		return nil, err
	}
	if rt.CoverURL != "" && album.GetString("cover") == "" {
		setImportCover(ctx, app, album, rt.CoverURL)
	}

	if rt.ArtistImageURL != "" && artist.GetString("cover") == "" {
		setImportCover(ctx, app, artist, rt.ArtistImageURL)
	}

	track, err := getOrCreate(app, "tracks", filter, params, func(r *core.Record) {
		r.Set("title", rt.Title)
		r.Set("duration", rt.Duration)
		r.Set("origin", rt.Origin)
		r.Set("source", rt.Source)
		r.Set("artists", []string{artist.Id})
		r.Set("album", album.Id)
		r.Set("metadata", rt.Metadata)
	})
	if err != nil {
		return nil, err
	}
	return track, nil
}

func getOrCreate(app core.App, collection, filter string, params dbx.Params, set func(*core.Record)) (*core.Record, error) {
	if rec, err := app.FindFirstRecordByFilter(collection, filter, params); err == nil {
		return rec, nil
	}
	col, err := app.FindCollectionByNameOrId(collection)
	if err != nil {
		return nil, err
	}
	rec := core.NewRecord(col)
	set(rec)
	if err := app.Save(rec); err != nil {
		// A concurrent import may have won the insert after our first lookup.
		// Reuse its record; otherwise preserve the original save error.
		if existing, findErr := app.FindFirstRecordByFilter(collection, filter, params); findErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return rec, nil
}

func setCoverFromURL(ctx context.Context, app core.App, rec *core.Record, u string) error {
	f, err := covers.Download(ctx, u)
	if err != nil {
		return err
	}
	return saveCover(app, rec, f)
}

func saveCover(app core.App, rec *core.Record, f *filesystem.File) error {
	previous := rec.Get("cover")
	rec.Set("cover", f)
	rec.IgnoreUnchangedFields(true)
	clearArtworkMissed(rec)
	if err := app.Save(rec); err != nil {
		rec.Set("cover", previous)
		return fmt.Errorf("save cover: %w", err)
	}
	return nil
}

// Writes only if the record still has no cover inside the save transaction, so one set during the lookup survives.
func fillCoverFromURL(ctx context.Context, app core.App, rec *core.Record, u string) (bool, error) {
	f, err := covers.Download(ctx, u)
	if err != nil {
		return false, err
	}
	written := false
	err = app.RunInTransaction(func(tx core.App) error {
		fresh, err := tx.FindRecordById(rec.Collection().Name, rec.Id)
		if err != nil {
			return err
		}
		if fresh.GetString("cover") != "" {
			return nil
		}
		if err := saveCover(tx, rec, f); err != nil {
			return err
		}
		written = true
		return nil
	})
	return written, err
}

func setImportCover(ctx context.Context, app core.App, rec *core.Record, u string) {
	if _, err := fillCoverFromURL(ctx, app, rec, u); err != nil {
		app.Logger().Warn("cover not set", "collection", rec.Collection().Name, "record", rec.Id, "url", u, "error", err)
	}
}

const playbackProvider = "youtube"

func resolvePlayable(ctx context.Context, app core.App, reg *providers.Registry, meta domain.ResolvedTrack, userID string) (domain.ResolvedTrack, error) {
	searcher := reg.Searcher(playbackProvider)
	resolver := reg.TrackResolver(playbackProvider)
	if searcher == nil || resolver == nil {
		return domain.ResolvedTrack{}, fmt.Errorf("no playable source for %q", meta.Source)
	}

	cfg := pbx.EffectiveConfig(app, userID, playbackProvider)
	query := strings.TrimSpace(meta.ArtistName + " " + meta.Title)
	hits, err := searcher.Search(ctx, query, domain.ResultTrack, cfg)
	if err != nil {
		return domain.ResolvedTrack{}, err
	}
	if len(hits) == 0 {
		return domain.ResolvedTrack{}, fmt.Errorf("no playable match for %q", query)
	}

	resolved, err := resolver.ResolveTracks(ctx, hits[0].Origin, cfg)
	if err != nil {
		return domain.ResolvedTrack{}, err
	}
	if len(resolved) == 0 {
		return domain.ResolvedTrack{}, fmt.Errorf("no playable match for %q", query)
	}

	out := resolved[0]
	out.Title = meta.Title
	out.ArtistName = meta.ArtistName
	out.AlbumName = meta.AlbumName
	out.AlbumType = meta.AlbumType
	out.AlbumIncomplete = true
	out.AlbumOwn = false
	if meta.CoverURL != "" {
		out.CoverURL = meta.CoverURL
	}
	out.Metadata.SpotifyID = meta.Metadata.SpotifyID
	out.Metadata.TrackNumber = meta.Metadata.TrackNumber
	out.Metadata.DiscNumber = meta.Metadata.DiscNumber
	out.Metadata.TotalTracks = meta.Metadata.TotalTracks
	out.Source = playbackProvider
	return out, nil
}
