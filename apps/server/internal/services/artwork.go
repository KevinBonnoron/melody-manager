package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/types"

	"github.com/KevinBonnoron/melody-manager/api/internal/covers"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
)

// ArtworkTaskType is the type of the task FetchMissingArtwork reports on.
const ArtworkTaskType = "artwork"

// artworkRetryAfter is how long a library-wide run leaves alone a record whose artwork search
// came back empty.
const artworkRetryAfter = 7 * 24 * time.Hour

// ErrArtworkCollection is returned for a collection that carries no artwork.
var ErrArtworkCollection = errors.New("only albums and artists have artwork")

// artworkRecord loads the album or artist an artwork operation targets.
func artworkRecord(app core.App, collection, id string) (*core.Record, error) {
	if collection != "albums" && collection != "artists" {
		return nil, ErrArtworkCollection
	}
	return app.FindRecordById(collection, id)
}

// SetCoverFromURL downloads the image at url and makes it the cover of an album or artist,
// replacing the current one. A failed download, a body that is not an image or a failed save is
// an error and leaves the record as it was.
func SetCoverFromURL(ctx context.Context, app core.App, collection, id, url string) error {
	rec, err := artworkRecord(app, collection, id)
	if err != nil {
		return err
	}
	return setCoverFromURL(ctx, app, rec, url)
}

// SetCoverFromFile makes an uploaded file the cover of an album or artist, replacing the current
// one.
func SetCoverFromFile(app core.App, collection, id string, file *filesystem.File) error {
	rec, err := artworkRecord(app, collection, id)
	if err != nil {
		return err
	}
	return saveCover(app, rec, file)
}

// RemoveCover deletes the cover of an album or artist.
func RemoveCover(app core.App, collection, id string) error {
	rec, err := artworkRecord(app, collection, id)
	if err != nil {
		return err
	}
	rec.IgnoreUnchangedFields(true)
	rec.Set("cover", nil)
	if err := app.Save(rec); err != nil {
		return fmt.Errorf("remove cover: %w", err)
	}
	return nil
}

// AlbumArtworkCandidates offers the album's own artwork first, then the catalogues'.
func AlbumArtworkCandidates(ctx context.Context, app core.App, id string) ([]covers.Candidate, error) {
	album, err := app.FindRecordById("albums", id)
	if err != nil {
		return nil, err
	}
	name, artist, err := albumSearchNames(app, album)
	if err != nil {
		return nil, err
	}
	own, _ := albumOriginCandidates(ctx, app, album)
	return withOrigin(own, covers.AlbumCandidates(ctx, name, artist)), nil
}

// ArtistArtworkCandidates offers the artist's channel avatars first, then the catalogues'.
func ArtistArtworkCandidates(ctx context.Context, app core.App, id string) ([]covers.Candidate, error) {
	artist, err := app.FindRecordById("artists", id)
	if err != nil {
		return nil, err
	}
	origin := make(chan []covers.Candidate, 1)
	go func() {
		own, _ := artistOriginCandidates(ctx, app, artist)
		origin <- own
	}()
	found := covers.ArtistCandidates(ctx, artist.GetString("name"))
	return withOrigin(<-origin, found), nil
}

func albumSearchNames(app core.App, album *core.Record) (name, artist string, err error) {
	credited := album.GetStringSlice("artists")
	if len(credited) == 0 {
		return "", "", errors.New("the album has no artist to search artwork on")
	}
	rec, err := app.FindRecordById("artists", credited[0])
	if err != nil {
		return "", "", err
	}
	return album.GetString("name"), rec.GetString("name"), nil
}

// artworkMissedRecently reports whether an artwork search for rec came back empty within the
// retry window.
func artworkMissedRecently(rec *core.Record, now time.Time) bool {
	missed := rec.GetDateTime("artworkMissedAt")
	return !missed.IsZero() && now.Sub(missed.Time()) < artworkRetryAfter
}

func hasArtworkMissedField(rec *core.Record) bool {
	return rec.Collection().Fields.GetByName("artworkMissedAt") != nil
}

// clearArtworkMissed forgets an earlier empty search; the caller saves rec.
func clearArtworkMissed(rec *core.Record) {
	if hasArtworkMissedField(rec) {
		rec.Set("artworkMissedAt", "")
	}
}

// markArtworkMissed records that the search for rec found nothing it could use.
func markArtworkMissed(app core.App, rec *core.Record) {
	if !hasArtworkMissedField(rec) {
		return
	}
	rec.IgnoreUnchangedFields(true)
	rec.Set("artworkMissedAt", types.NowDateTime())
	if err := app.Save(rec); err != nil {
		app.Logger().Warn("artwork miss not recorded", "collection", rec.Collection().Name, "record", rec.Id, "error", err)
	}
}

// bestAlbumArtwork and bestArtistArtwork are the confident-match searches, variables so tests
// can answer without the network.
var (
	bestAlbumArtwork  = covers.BestAlbum
	bestArtistArtwork = covers.BestArtist
)

// autoAlbumArtwork applies the album's own artwork when unambiguous, else the catalogues' best
// confident match, and records a miss otherwise.
func autoAlbumArtwork(ctx context.Context, app core.App, album *core.Record) (bool, error) {
	origin, originErr := albumOriginCandidates(ctx, app, album)
	if own, ok := sureOrigin(origin); ok {
		return applyBest(ctx, app, album, own, true, nil)
	}
	name, artist, err := albumSearchNames(app, album)
	if err != nil {
		return false, err
	}
	best, ok, searchErr := bestAlbumArtwork(ctx, name, artist)
	return applyBest(ctx, app, album, best, ok, cmp.Or(searchErr, originErr))
}

// autoArtistArtwork is autoAlbumArtwork for an artist image.
func autoArtistArtwork(ctx context.Context, app core.App, artist *core.Record) (bool, error) {
	origin, originErr := artistOriginCandidates(ctx, app, artist)
	if own, ok := sureOrigin(origin); ok {
		return applyBest(ctx, app, artist, own, true, nil)
	}
	best, ok, searchErr := bestArtistArtwork(ctx, artist.GetString("name"))
	return applyBest(ctx, app, artist, best, ok, cmp.Or(searchErr, originErr))
}

// A failed search or a transient download failure ruled nothing out, so the miss is not recorded.
func applyBest(ctx context.Context, app core.App, rec *core.Record, best covers.Candidate, ok bool, searchErr error) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !ok {
		if searchErr != nil {
			return false, searchErr
		}
		markArtworkMissed(app, rec)
		return false, nil
	}
	written, err := fillCoverFromURL(ctx, app, rec, best.URL)
	if err != nil {
		if errors.Is(err, covers.ErrUnusable) {
			markArtworkMissed(app, rec)
		}
		return false, err
	}
	return written, nil
}

// missingArtwork returns the records of a collection that have no cover. With ids it looks at
// those records only, however recently they missed; libraryWide looks at every record and skips
// the ones whose last search came back empty within the retry window.
func missingArtwork(app core.App, collection string, ids []string, libraryWide bool, now time.Time) ([]*core.Record, error) {
	var recs []*core.Record
	var err error
	switch {
	case libraryWide:
		cutoff, perr := types.ParseDateTime(now.Add(-artworkRetryAfter))
		if perr != nil {
			return nil, perr
		}
		recs, err = app.FindRecordsByFilter(collection,
			"cover = '' && (artworkMissedAt = '' || artworkMissedAt < {:cutoff})", "", 0, 0,
			dbx.Params{"cutoff": cutoff.String()})
	case len(ids) > 0:
		recs, err = app.FindRecordsByIds(collection, ids)
	}
	if err != nil {
		return nil, err
	}

	out := recs[:0]
	for _, rec := range recs {
		if rec.GetString("cover") == "" {
			out = append(out, rec)
		}
	}
	return out, nil
}

// FetchMissingArtwork looks artwork up for albums and artists that have none and applies each
// best match that clears covers.AutoThreshold, reporting through the task: Count is the covers
// applied, Skipped the records nothing confident was found for, Progress the share handled.
//
// With ids it handles those records only, retrying ones that missed recently; with none it
// handles the whole library and leaves alone what missed in the last seven days.
func FetchMissingArtwork(ctx context.Context, app core.App, taskSvc *tasks.Service, taskID string, albumIDs, artistIDs []string) {
	fail := func(err error) {
		taskSvc.Update(taskID, func(t *tasks.Task) {
			t.Status = tasks.Failed
			t.Error = err.Error()
		})
	}
	taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Running })

	now := time.Now()
	libraryWide := len(albumIDs)+len(artistIDs) == 0
	albums, err := missingArtwork(app, "albums", albumIDs, libraryWide, now)
	if err != nil {
		fail(err)
		return
	}
	artists, err := missingArtwork(app, "artists", artistIDs, libraryWide, now)
	if err != nil {
		fail(err)
		return
	}

	total := len(albums) + len(artists)
	applied, skipped, done := 0, 0, 0
	step := func(rec *core.Record, apply func(context.Context, core.App, *core.Record) (bool, error)) bool {
		ok, err := apply(ctx, app, rec)
		if ctx.Err() != nil {
			fail(ctx.Err())
			return false
		}
		if err != nil {
			app.Logger().Warn("artwork not set", "collection", rec.Collection().Name, "record", rec.Id, "error", err)
		}
		if ok {
			applied++
		} else {
			skipped++
		}
		done++
		taskSvc.Update(taskID, func(t *tasks.Task) {
			t.Progress = done * 100 / total
			t.Count = applied
			t.Skipped = skipped
		})
		return true
	}
	for _, album := range albums {
		if !step(album, autoAlbumArtwork) {
			return
		}
	}
	for _, artist := range artists {
		if !step(artist, autoArtistArtwork) {
			return
		}
	}

	taskSvc.Update(taskID, func(t *tasks.Task) {
		t.Status = tasks.Completed
		t.Progress = 100
		t.Count = applied
		t.Skipped = skipped
	})
}
