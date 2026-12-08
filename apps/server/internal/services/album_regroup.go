package services

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
)

var errAmbiguousDownloadedFile = errors.New("ambiguous downloaded file")

var errDownloadedFileMissing = fmt.Errorf("%w: a track marked downloaded has no file where it plays from", errAmbiguousDownloadedFile)

// RefreshAlbumType gives an album the kind of release its tracks make up, unless a person
// chose that kind (typeLocked). A local album's tags say how many tracks it should hold, which
// outweighs how many of them are in the library.
func RefreshAlbumType(app core.App, albumID string) error {
	album, err := app.FindRecordById("albums", albumID)
	if err != nil {
		return err
	}
	if album.GetBool("typeLocked") {
		return nil
	}
	if album.GetBool("typeIncomplete") {
		if album.GetString("type") == "" {
			return nil
		}
		album.Set("type", "")
		return app.Save(album)
	}

	tracks, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": albumID})
	if err != nil {
		return err
	}

	count, seconds, declared := len(tracks), 0, 0
	for _, track := range tracks {
		seconds += track.GetInt("duration")
		var meta domain.TrackMetadata
		_ = track.UnmarshalJSONField("metadata", &meta)
		if meta.TotalTracks != nil && *meta.TotalTracks > declared {
			declared = *meta.TotalTracks
		}
	}
	if declared > count {
		count = declared
	}

	kind := domain.ClassifyAlbum(count, seconds)
	if album.GetString("type") == kind {
		return nil
	}
	album.Set("type", kind)
	return app.Save(album)
}

// MergeAlbums moves every track of an album into another and removes the emptied album,
// keeping the likes it had where the other has none.
func MergeAlbums(app core.App, fromID, intoID string) error {
	if fromID == intoID {
		return errors.New("an album cannot be merged into itself")
	}

	editMu.Lock()
	defer editMu.Unlock()

	if _, err := app.FindRecordById("albums", fromID); err != nil {
		return err
	}
	if _, err := app.FindRecordById("albums", intoID); err != nil {
		return err
	}
	tracks, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": fromID})
	if err != nil {
		return err
	}

	return moveTracksLocked(app, tracks, intoID, fromID)
}

type moveSource struct {
	file foundFile
	err  error
}

// downloadedFilesForMove finds each track's file with one local-owner scan; err is only a failure of that scan.
func downloadedFilesForMove(app core.App, tracks []*core.Record, roots []string) ([]moveSource, error) {
	sources := make([]moveSource, len(tracks))
	folders := newPlaybackFolders(app, roots)
	albums := map[string]*core.Record{}
	var paths []string
	for i, track := range tracks {
		album, ok := albums[track.GetString("album")]
		if !ok {
			var err error
			if album, err = app.FindRecordById("albums", track.GetString("album")); err != nil {
				sources[i].err = err
				continue
			}
			albums[album.Id] = album
		}
		sources[i].file, sources[i].err = downloadedSource(folders, album, track)
		if sources[i].err == nil && sources[i].file.path != "" {
			paths = append(paths, sources[i].file.path)
		}
	}
	owners, err := localOwners(app, roots, paths...)
	if err != nil {
		return nil, err
	}
	for i, track := range tracks {
		if holders := owners[sources[i].file.path]; sources[i].err == nil && len(holders) > 0 {
			sources[i] = moveSource{err: fmt.Errorf("%w: track %s would take the file of track %s", errAmbiguousDownloadedFile, track.Id, holders[0].Id)}
		}
	}
	return sources, nil
}

func downloadedSource(folders *playbackFolders, album, track *core.Record) (foundFile, error) {
	if strings.HasPrefix(track.GetString("origin"), "file://") {
		return foundFile{}, nil
	}
	src, err := findLocalFile(folders.app, track, folders.roots, nil, lookupMove)
	if err != nil {
		return foundFile{}, err
	}
	if src.path == "" {
		if track.GetString("availability") == AvailabilityFile {
			return foundFile{}, fmt.Errorf("%w: track %s", errDownloadedFileMissing, track.Id)
		}
		return foundFile{}, nil
	}
	members, err := folders.membersOf(album)
	if err != nil {
		return foundFile{}, err
	}
	keys := playbackKeys(folders.app, folders.roots, track, album, track.GetString("title"))
	for _, sibling := range members {
		if sibling.track.Id != track.Id && slices.ContainsFunc(sibling.keys, func(key playKey) bool { return slices.Contains(keys, key) }) {
			return foundFile{}, fmt.Errorf("%w for tracks %s and %s in album %s", errAmbiguousDownloadedFile, track.Id, sibling.track.Id, album.Id)
		}
	}
	if src.link {
		return foundFile{}, fmt.Errorf("%w: the file of track %s is a symlink, which a move would break", errAmbiguousDownloadedFile, track.Id)
	}
	return src, nil
}
