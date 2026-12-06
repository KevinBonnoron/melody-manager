package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

var unsafeFilenameChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

func sanitizeFilename(name string) string {
	name = unsafeFilenameChars.ReplaceAllString(name, "_")
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "Unknown"
	}
	return name
}

// AlbumDirectoryName keeps separate video-derived albums with the same title
// from sharing downloaded tracks.
func AlbumDirectoryName(album *core.Record) string {
	return albumDirectoryName(album, album.GetString("name"))
}

func albumDirectoryName(album *core.Record, title string) string {
	name := sanitizeFilename(title)
	if album.GetString("videoOrigin") != "" {
		name += " [" + sanitizeFilename(album.Id) + "]"
	}
	return name
}

func artistName(app core.App, track, album *core.Record) string {
	return artistNameCached(app, track, album, nil)
}

func artistNameCached(app core.App, track, album *core.Record, cache map[string]string) string {
	for _, ids := range [][]string{track.GetStringSlice("artists"), album.GetStringSlice("artists")} {
		if len(ids) == 0 {
			continue
		}
		name, ok := cache[ids[0]]
		if !ok {
			artist, err := app.FindRecordById("artists", ids[0])
			if err != nil {
				continue
			}
			name = artist.GetString("name")
			if cache != nil {
				cache[ids[0]] = name
			}
		}
		if name != "" {
			return name
		}
	}
	return "Unknown Artist"
}

func trackArtists(app core.App, track, album *core.Record) string {
	ids := track.GetStringSlice("artists")
	if len(ids) == 0 {
		ids = album.GetStringSlice("artists")
	}

	var names []string
	for _, id := range ids {
		if a, err := app.FindRecordById("artists", id); err == nil {
			if n := a.GetString("name"); n != "" {
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		return "Unknown Artist"
	}

	return strings.Join(names, "; ")
}

type publication struct {
	track      *core.Record
	out        string
	start, end float64
	tags       []ffmpeg.Tag
}

const maxPublishAttempts = 3

var (
	downloadAudio  = ytdlp.DownloadAudio
	saveSegment    = ffmpeg.SaveSegmentCopy
	removeReplaced = os.Remove
	inspectOutput  = os.Lstat
)

// A same-titled file that cannot be attributed to the track, or more than one, is an error and is left alone.
func replacedDownload(app core.App, track *core.Record, dir, out string) (string, error) {
	info, err := inspectOutput(out)
	exists := err == nil
	switch {
	case exists && !info.Mode().IsRegular():
		return "", fmt.Errorf("%w: %s is not a regular file", errAmbiguousDownloadedFile, out)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("inspect %s: %w", out, err)
	}
	earlier, err := findLocalFile(app, track, []string{dir}, nil, true)
	if err != nil {
		return "", err
	}
	if exists && (earlier.path == "" || !sameFile(earlier.path, out)) {
		return "", fmt.Errorf("%w: %s is not the file of track %s", errAmbiguousDownloadedFile, out, track.Id)
	}
	if earlier.path == "" {
		return "", nil
	}
	owners, err := localOwners(app, localRoots(app), earlier.path)
	if err != nil {
		return "", err
	}
	if holders := owners[earlier.path]; len(holders) > 0 {
		return "", fmt.Errorf("%w: %s is the file of track %s", errAmbiguousDownloadedFile, earlier.path, holders[0].Id)
	}
	if earlier.link {
		return "", fmt.Errorf("%w: %s is a symlink", errAmbiguousDownloadedFile, earlier.path)
	}
	// The plan has already refused a track whose key another reaches, so a file at the track's own output is its own.
	if sameFile(earlier.path, out) {
		return "", nil
	}
	if track.GetString("availability") != AvailabilityFile {
		return "", fmt.Errorf("%w: %s is not known to be the download of track %s", errAmbiguousDownloadedFile, earlier.path, track.Id)
	}
	return earlier.path, nil
}

// DownloadAlbum downloads an album's tracks to the provider's configured downloadPath and
// points each track at the local file.
func DownloadAlbum(ctx context.Context, app core.App, taskSvc *tasks.Service, audio *cache.Cache, taskID, albumID string) {
	fail := func(err error) {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Failed; t.Error = err.Error() })
	}

	if _, err := app.FindRecordById("albums", albumID); err != nil {
		fail(err)
		return
	}
	trackRecs, err2 := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": albumID})
	if err2 != nil {
		fail(err2)
		return
	}
	if len(trackRecs) == 0 {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Completed; t.Progress = 100 })
		return
	}

	groups := map[string][]*core.Record{}
	var order []string
	total := 0
	for _, t := range trackRecs {
		// A local file has no source to download from.
		if isLocalTrack(t) || t.GetString("source") == localSource {
			continue
		}
		u := t.GetString("origin")
		if _, ok := groups[u]; !ok {
			order = append(order, u)
		}
		groups[u] = append(groups[u], t)
		total++
	}
	if total == 0 {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Completed; t.Progress = 100 })
		return
	}

	done, gone := 0, 0
	var firstErr error
	taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Running; t.Progress = 5 })

	// A deleted record is skipped, not published; any other lookup failure is reported and the loop goes on.
	lookupFailed := func(what, id string, err error) {
		if errors.Is(err, sql.ErrNoRows) {
			gone++
			return
		}
		app.Logger().Warn("album download: lookup failed", "record", what+" "+id, "error", err)
		if firstErr == nil {
			firstErr = fmt.Errorf("%s %s: %w", what, id, err)
		}
	}

	// The index is reused until an edit moves a folder.
	layout := folderMoves.Load()
	folders := newPlaybackFolders(app, localRoots(app))

	downloadGroup := func(u string, grp []*core.Record) bool {
		src := grp[0].GetString("source")
		dir := pbx.EffectiveConfig(app, "", src).String("downloadPath")
		if dir == "" {
			fail(fmt.Errorf("no download path set for %s, set it in Admin › Providers › %s", src, src))
			return false
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fail(err)
			return false
		}

		tmp, err := downloadAudio(ctx, u)
		if err != nil {
			if ctx.Err() != nil {
				fail(err)
				return false
			}
			app.Logger().Warn("album download: source failed", "origin", u, "error", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", grp[0].GetString("title"), err)
			}
			return true
		}
		defer os.Remove(tmp)
		ext := filepath.Ext(tmp)
		if ext == "" {
			ext = ".m4a"
		}

		skipTrack := func(t *core.Record, err error) {
			app.Logger().Warn("album download: segment failed", "track", t.Id, "error", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", t.GetString("title"), err)
			}
		}

		// Called under editMu: the reload decides the filename a concurrent edit may have changed.
		plan := func(i int, stale *core.Record, folders *playbackFolders) (*publication, bool) {
			t, err := app.FindRecordById("tracks", stale.Id)
			if err != nil {
				lookupFailed("track", stale.Id, err)
				return nil, false
			}
			trackAlbum, err := app.FindRecordById("albums", t.GetString("album"))
			if err != nil {
				lookupFailed("album", t.GetString("album"), err)
				return nil, false
			}
			if err := sharedKeyError(folders, t, trackAlbum); err != nil {
				skipTrack(t, err)
				return nil, false
			}
			albumDir := playbackDir(dir, artistName(app, t, trackAlbum), AlbumDirectoryName(trackAlbum))
			if _, inside := withinRoot(dir, albumDir); !inside {
				skipTrack(t, fmt.Errorf("the folder %s resolves outside the download folder", albumDir))
				return nil, false
			}
			if err := os.MkdirAll(albumDir, 0o755); err != nil {
				fail(err)
				return nil, true
			}

			var meta domain.TrackMetadata
			_ = t.UnmarshalJSONField("metadata", &meta)
			start, end := 0.0, 0.0
			if meta.StartTime != nil {
				start = *meta.StartTime
			}
			if meta.EndTime != nil {
				end = *meta.EndTime
			}
			number := i + 1
			if meta.TrackNumber != nil && *meta.TrackNumber > 0 {
				number = *meta.TrackNumber
			}
			tags := []ffmpeg.Tag{
				{Name: "title", Value: t.GetString("title")},
				{Name: "artist", Value: trackArtists(app, t, trackAlbum)},
				{Name: "album", Value: trackAlbum.GetString("name")},
				{Name: "album_artist", Value: artistName(app, t, trackAlbum)},
				{Name: "track", Value: strconv.Itoa(number)},
			}
			if year := trackAlbum.GetInt("year"); year > 0 {
				tags = append(tags, ffmpeg.Tag{Name: "date", Value: strconv.Itoa(year)})
			}
			return &publication{
				track: t,
				out:   filepath.Join(albumDir, fmt.Sprintf("%02d - %s%s", number, playTitle(t.GetString("title")), ext)),
				start: start,
				end:   end,
				tags:  tags,
			}, false
		}

		// The staged file is reserved with the plan, under editMu, so an edit cannot move the folder in between.
		stage := func(p *publication) (string, error) {
			part, err := os.CreateTemp(filepath.Dir(p.out), stagedPrefix+"*"+ext)
			if err != nil {
				return "", err
			}
			name := part.Name()
			if err := part.Close(); err != nil {
				_ = os.Remove(name)
				return "", err
			}
			return name, nil
		}

		// Reload under editMu again: an edit made during the encode either moves the target or, when it changed the tags, voids the encode.
		install := func(part string, i int, want *publication, encodeErr error) (voided, abort bool) {
			editMu.Lock()
			defer editMu.Unlock()

			// Aliases can appear while the encode runs, so the index is scanned again.
			p, abort := plan(i, want.track, newPlaybackFolders(app, localRoots(app)))
			if p == nil {
				_ = os.Remove(part)
				return false, abort
			}
			// A folder moved by an edit carried the staged file with it.
			discard := func() {
				_ = os.Remove(part)
				_ = os.Remove(filepath.Join(filepath.Dir(p.out), filepath.Base(part)))
			}
			changed := p.start != want.start || p.end != want.end || !slices.Equal(p.tags, want.tags) || filepath.Dir(p.out) != filepath.Dir(want.out)
			if changed && (encodeErr == nil || ctx.Err() == nil) {
				discard()
				return true, false
			}
			if encodeErr != nil {
				discard()
				skipTrack(p.track, encodeErr)
				return false, false
			}
			// A track whose number changed has its earlier file replaced, not duplicated.
			stale, err := replacedDownload(app, p.track, dir, p.out)
			if err != nil {
				discard()
				skipTrack(p.track, err)
				return false, false
			}
			if err := os.Rename(part, p.out); err != nil {
				discard()
				skipTrack(p.track, err)
				return false, false
			}
			if stale != "" {
				if err := removeReplaced(stale); err != nil {
					skipTrack(p.track, errors.Join(fmt.Errorf("remove replaced file %s: %w", stale, err), os.Remove(p.out)))
					return false, false
				}
			}
			p.track.Set("availability", AvailabilityFile)
			p.track.IgnoreUnchangedFields(true)
			if err := app.Save(p.track); err != nil {
				skipTrack(p.track, fmt.Errorf("record the download: %w", err))
				return false, false
			}
			if audio != nil {
				audio.Forget(segmentKey(u, p.start, p.end))
			}
			done++
			progress := 5 + (done+gone)*90/total
			taskSvc.Update(taskID, func(tk *tasks.Task) { tk.Progress = progress })
			return false, false
		}

		publish := func(i int, stale *core.Record) bool {
			for range maxPublishAttempts {
				editMu.Lock()
				if now := folderMoves.Load(); now != layout {
					folders, layout = newPlaybackFolders(app, localRoots(app)), now
				}
				folders.members = nil
				p, abort := plan(i, stale, folders)
				var part string
				var err error
				if p != nil {
					part, err = stage(p)
				}
				editMu.Unlock()
				if p == nil {
					return !abort
				}
				if err != nil {
					skipTrack(p.track, err)
					return true
				}
				// The encode runs without editMu so a stalled FFmpeg cannot block library edits.
				encodeErr := saveSegment(ctx, tmp, p.start, p.end, part, p.tags...)
				voided, abort := install(part, i, p, encodeErr)
				if abort {
					return false
				}
				if !voided {
					return true
				}
			}
			skipTrack(stale, errors.New("edited again and again while downloading"))
			return true
		}
		for i, stale := range grp {
			if !publish(i, stale) {
				return false
			}
		}
		return true
	}

	for _, u := range order {
		if !downloadGroup(u, groups[u]) {
			return
		}
	}

	if done == 0 && firstErr != nil {
		fail(firstErr)
		return
	}
	taskSvc.Update(taskID, func(t *tasks.Task) {
		t.Status = tasks.Completed
		t.Progress = 100
		if firstErr != nil {
			t.Error = fmt.Sprintf("%d of %d tracks failed, first: %v", total-gone-done, total-gone, firstErr)
		}
	})
}
