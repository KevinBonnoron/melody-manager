package services

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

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
	stageDir   string
	start, end float64
	tags       []ffmpeg.Tag
}

type downloadResult struct {
	failed int
	err    error
}

const maxPublishAttempts = 3

// Soft flush threshold: one active source and its current cut can carry usage past it.
var tempBytes int64 = 256 << 20

var (
	downloadAudio    = ytdlp.DownloadAudio
	saveSegment      = ffmpeg.SaveSegmentCopy
	removeReplaced   = os.Remove
	inspectOutput    = os.Lstat
	checkRetained    = checkRetainedDownloads
	createStaged     = os.CreateTemp
	stagedFilesystem = sameStagedFilesystem
	copyStaged       = copyStagedFile
	stagedRename     = os.Rename
)

// A same-titled file that cannot be attributed to the track, or more than one, is an error and is left alone.
func replacedDownload(app core.App, track *core.Record, dir, out string) (string, error) {
	earlier, err := earlierDownload(app, track, []string{dir}, out)
	if err != nil || earlier.path == "" {
		return "", err
	}
	owners, err := localOwners(app, localRoots(app), earlier.path)
	if err != nil {
		return "", err
	}
	return supersededDownload(track, earlier, out, owners[earlier.path])
}

func earlierDownload(app core.App, track *core.Record, roots []string, out string) (foundFile, error) {
	info, err := inspectOutput(out)
	exists := err == nil
	switch {
	case exists && !info.Mode().IsRegular():
		return foundFile{}, fmt.Errorf("%w: %s is not a regular file", errAmbiguousDownloadedFile, out)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return foundFile{}, fmt.Errorf("inspect %s: %w", out, err)
	}
	earlier, err := findLocalFile(app, track, roots, nil, lookupExact)
	if err != nil {
		return foundFile{}, err
	}
	if exists && (earlier.path == "" || !sameFile(earlier.path, out)) {
		return foundFile{}, fmt.Errorf("%w: %s is not the file of track %s", errAmbiguousDownloadedFile, out, track.Id)
	}

	return earlier, nil
}

func supersededDownload(track *core.Record, earlier foundFile, out string, holders []*core.Record) (string, error) {
	if earlier.path == "" {
		return "", nil
	}
	if len(holders) > 0 {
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

type recutFiles map[string]os.FileInfo

func sameIdentity(path string, want os.FileInfo) bool {
	info, err := os.Stat(path)
	return err == nil && os.SameFile(info, want)
}

// Identity, not path: an edit between the stamp and the cut may have renamed the file.
func playingFile(app core.App, track *core.Record, want os.FileInfo) (foundFile, error) {
	held, err := findLocalFile(app, track, localRoots(app), nil, lookupExact)
	if err != nil {
		return foundFile{}, err
	}
	if held.path == "" || !sameIdentity(held.path, want) {
		return foundFile{}, fmt.Errorf("%w: the file track %s plays is not the one that was to be cut again", errAmbiguousDownloadedFile, track.Id)
	}

	return held, nil
}

// Source audio stays until publication because a concurrent edit can invalidate an encoded cut.
type source struct {
	origin, dir, tmp, ext string
	open                  int
	size                  int64
}

type pendingTrack struct {
	i        int
	track    *core.Record
	src      *source
	attempts int
}

type stagedPart struct {
	path string
	dir  *os.Root
}

func (p *stagedPart) discard() {
	if p != nil && p.dir != nil {
		_ = p.dir.Remove(filepath.Base(p.path))
		_ = p.dir.Close()
		p.dir = nil
	}
}

type encodedPart struct {
	pendingTrack
	pub  *publication
	part *stagedPart
	size int64
	err  error
}

type installation struct {
	src     *source
	pub     *publication
	part    *stagedPart
	earlier foundFile
	stale   string
	discard func()
}

type retention struct {
	id    string
	paths []string
}

// Replacing files needs only their own titles and file symlinks that reach them; folder aliases are already refused by the plan's key check.
func checkRetainedDownloads(app core.App, roots, moved []string, keeps func(*core.Record, string) bool) error {
	if len(moved) == 0 {
		return nil
	}
	titles := map[string]bool{}
	for _, source := range moved {
		err := filepath.WalkDir(source, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if file, ok := asPlayable(entry.Name()); ok && !entry.IsDir() {
				titles[file.title] = true
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("inspect %s: %w", source, err)
		}
	}
	playbackFiles(roots, func(_, path string, entry os.DirEntry) {
		if entry.Type()&fs.ModeSymlink == 0 {
			return
		}
		if file, ok := asPlayable(entry.Name()); ok && len(crossedMoves(path, moved)) > 0 {
			titles[file.title] = true
		}
	})
	candidates, err := titleCandidates(app, titles)
	if err != nil {
		return err
	}
	for _, track := range candidates {
		if !titles[playTitle(track.GetString("title"))] {
			continue
		}
		found, _ := findLocalFile(app, track, roots, nil, lookupPlay)
		if found.entry == "" {
			continue
		}
		for _, path := range crossedMoves(found.entry, moved) {
			if !keeps(track, path) {
				return refuseAmbiguous(fmt.Errorf("%w: track %s plays through what would move away", errAmbiguousDownloadedFile, track.Id))
			}
		}
	}

	return nil
}

func refusedRetentions(app core.App, roots []string, batch []retention) map[string]error {
	owner := map[string]string{}
	var moved []string
	for _, r := range batch {
		for _, path := range r.paths {
			owner[path] = r.id
			moved = append(moved, path)
		}
	}
	if len(moved) == 0 {
		return nil
	}
	err := checkRetained(app, roots, moved, func(player *core.Record, path string) bool { return owner[path] == player.Id })
	if err == nil {
		return nil
	}
	if len(batch) == 1 {
		return map[string]error{batch[0].id: err}
	}
	refused := map[string]error{}
	maps.Copy(refused, refusedRetentions(app, roots, batch[:len(batch)/2]))
	maps.Copy(refused, refusedRetentions(app, roots, batch[len(batch)/2:]))

	return refused
}

func setAside(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	holder, err := os.CreateTemp(filepath.Dir(path), stagedPrefix+"*"+filepath.Ext(path))
	if err != nil {
		return "", err
	}
	name := holder.Name()
	if err := errors.Join(holder.Close(), os.Remove(name)); err != nil {
		return "", err
	}
	if os.Link(path, name) == nil {
		return name, nil
	}
	err = copyMove(path, name, info.Mode(), func(removed string) error {
		if removed == path {
			return nil
		}
		return os.Remove(removed)
	})

	return name, err
}

func tempInRoot(dir *os.Root, ext string, mode os.FileMode) (string, *os.File, error) {
	for {
		name := stagedPrefix + rand.Text() + ext
		file, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, mode.Perm())
		if !errors.Is(err, os.ErrExist) {
			return name, file, err
		}
	}
}

func sameStagedFilesystem(part *stagedPart, to string) (bool, error) {
	if filepath.Dir(part.path) == filepath.Dir(to) {
		return true, nil
	}
	destination, err := os.OpenRoot(filepath.Dir(to))
	if err != nil {
		return false, err
	}
	defer destination.Close()
	sourceName, source, err := tempInRoot(part.dir, "", 0o600)
	if err != nil {
		return false, err
	}
	defer part.dir.Remove(sourceName)
	if err := source.Close(); err != nil {
		return false, err
	}
	destinationName, holder, err := tempInRoot(destination, "", 0o600)
	if err != nil {
		return false, err
	}
	defer destination.Remove(destinationName)
	if err := holder.Close(); err != nil {
		return false, err
	}
	err = stagedRename(filepath.Join(part.dir.Name(), sourceName), filepath.Join(destination.Name(), destinationName))
	if errors.Is(err, syscall.EXDEV) {
		return false, nil
	}
	return err == nil, err
}

func copyStagedFile(part *stagedPart, to string) (*stagedPart, error) {
	source, err := part.dir.Open(filepath.Base(part.path))
	if err != nil {
		return nil, err
	}
	info, err := source.Stat()
	if err != nil {
		return nil, errors.Join(err, source.Close())
	}
	destination, err := os.OpenRoot(filepath.Dir(to))
	if err != nil {
		return nil, errors.Join(err, source.Close())
	}
	name, holder, err := tempInRoot(destination, filepath.Ext(to), info.Mode())
	if err != nil {
		return nil, errors.Join(err, source.Close(), destination.Close())
	}
	cleanup := func(err error) (*stagedPart, error) {
		return nil, errors.Join(err, destination.Remove(name), destination.Close())
	}
	_, copyErr := io.Copy(holder, source)
	var syncErr error
	if copyErr == nil {
		syncErr = holder.Sync()
	}
	if err := errors.Join(copyErr, syncErr, holder.Close(), source.Close()); err != nil {
		return cleanup(fmt.Errorf("copy %s: %w", part.path, err))
	}
	if err := part.dir.Remove(filepath.Base(part.path)); err != nil {
		return cleanup(fmt.Errorf("remove source %s: %w", part.path, err))
	}
	return &stagedPart{path: filepath.Join(filepath.Dir(to), name), dir: destination}, nil
}

// Preparation never touches the output; the copy lands beside it for an atomic final rename.
func prepareStagedFile(part *stagedPart, to string) error {
	same, err := stagedFilesystem(part, to)
	if err != nil || same {
		return err
	}
	prepared, err := copyStaged(part, to)
	if err != nil {
		return err
	}
	_ = part.dir.Close()
	*part = *prepared
	return nil
}

// DownloadAlbum downloads an album's tracks to the provider's configured downloadPath and
// points each track at the local file.
func DownloadAlbum(ctx context.Context, app core.App, taskSvc *tasks.Service, audio *cache.Cache, taskID, albumID string) {
	_ = downloadTracks(ctx, app, taskSvc, audio, taskID, albumID, nil)
}

func downloadTracks(ctx context.Context, app core.App, taskSvc *tasks.Service, audio *cache.Cache, taskID, albumID string, only recutFiles) (result downloadResult) {
	requested := len(only)
	total := requested
	done, gone := 0, 0
	var firstErr error
	defer func() {
		if only == nil {
			result.failed = max(total-gone-done, 0)
		} else {
			result.failed = max(requested-done-len(only), 0)
		}
		if result.err == nil {
			result.err = firstErr
		}
	}()

	// Failed recuts are removed from the pending set; tracks that moved or were deleted stay for resync to reconcile.
	forgetFailed := func(id string) {
		if only == nil {
			return
		}
		track, err := app.FindRecordById("tracks", id)
		if err == nil && track.GetString("album") == albumID {
			delete(only, id)
		}
	}
	fail := func(err error) {
		for id := range only {
			forgetFailed(id)
		}
		result.err = err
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

	// Numbers follow the track's place among all of its video's tracks, wanted or not.
	wanted := func(t *core.Record) bool {
		_, ok := only[t.Id]
		return only == nil || ok
	}
	groups := map[string][]*core.Record{}
	var order []string
	total = 0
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
		if wanted(t) {
			total++
		}
	}
	if total == 0 {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Completed; t.Progress = 100 })
		return
	}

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

	skipTrack := func(t *core.Record, err error) {
		app.Logger().Warn("album download: segment failed", "track", t.Id, "error", err)
		if firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", t.GetString("title"), err)
		}
		// A reported failure is no longer pending, so resync does not count it again.
		delete(only, t.Id)
	}

	var queue []*encodedPart
	var heldBytes int64
	var sources []*source
	defer func() {
		for _, s := range sources {
			_ = os.Remove(s.tmp)
		}
	}()

	settle := func(src *source) {
		if src.open--; src.open == 0 {
			_ = os.Remove(src.tmp)
			heldBytes -= src.size
			src.size = 0
		}
	}

	// Called under editMu: the reload decides the filename a concurrent edit may have changed.
	plan := func(src *source, i int, stale *core.Record) (*publication, bool) {
		t, err := app.FindRecordById("tracks", stale.Id)
		if err != nil {
			lookupFailed("track", stale.Id, err)
			if !errors.Is(err, sql.ErrNoRows) {
				delete(only, stale.Id)
			}
			return nil, false
		}
		if only != nil && t.GetString("album") != albumID {
			return nil, false
		}
		trackAlbum, err := app.FindRecordById("albums", t.GetString("album"))
		if err != nil {
			lookupFailed("album", t.GetString("album"), err)
			delete(only, stale.Id)
			return nil, false
		}
		if err := sharedKeyError(newPlaybackFolders(app, localRoots(app)), t, trackAlbum); err != nil {
			skipTrack(t, err)
			return nil, false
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

		// A file playing from another root is cut again where it is; a copy in the download folder would never be played.
		out := ""
		if want := only[t.Id]; want != nil {
			held, err := playingFile(app, t, want)
			if err != nil {
				skipTrack(t, err)
				return nil, false
			}
			if held.root != physicalPath(src.dir) {
				out = filepath.Join(filepath.Dir(held.path), strings.TrimSuffix(filepath.Base(held.path), filepath.Ext(held.path))+src.ext)
			}
		}
		if out == "" {
			albumDir := playbackDir(src.dir, artistName(app, t, trackAlbum), AlbumDirectoryName(trackAlbum))
			if _, inside := withinRoot(src.dir, albumDir); !inside {
				skipTrack(t, fmt.Errorf("the folder %s resolves outside the download folder", albumDir))
				return nil, false
			}
			if err := os.MkdirAll(albumDir, 0o755); err != nil {
				skipTrack(t, fmt.Errorf("create the folder %s: %w", albumDir, err))
				return nil, false
			}
			out = filepath.Join(albumDir, fmt.Sprintf("%02d - %s%s", number, playTitle(t.GetString("title")), src.ext))
		}

		stageDir := src.dir
		stageDepth := -1
		for _, root := range localRoots(app) {
			if _, inside := withinRoot(root, out); inside {
				if depth := len(physicalPath(root)); depth > stageDepth {
					stageDir, stageDepth = root, depth
				}
			}
		}

		return &publication{track: t, out: out, stageDir: stageDir, start: start, end: end, tags: tags}, false
	}

	// The root usually stays put when an edit moves an artist or album folder.
	stage := func(src *source, p *publication) (*stagedPart, error) {
		part, err := createStaged(p.stageDir, stagedPrefix+"*"+src.ext)
		if err != nil && filepath.Dir(p.out) != p.stageDir {
			part, err = createStaged(filepath.Dir(p.out), stagedPrefix+"*"+src.ext)
		}
		if err != nil {
			return nil, err
		}
		name := part.Name()
		dir, err := os.OpenRoot(filepath.Dir(name))
		if err != nil {
			return nil, errors.Join(err, part.Close(), os.Remove(name))
		}
		if err := part.Close(); err != nil {
			return nil, errors.Join(err, dir.Remove(filepath.Base(name)), dir.Close())
		}
		return &stagedPart{path: name, dir: dir}, nil
	}

	complete := func(in *installation) {
		p := in.pub
		predecessor := in.stale
		if predecessor == "" {
			if _, err := inspectOutput(p.out); err == nil {
				predecessor = p.out
			}
		}
		aside := ""
		if predecessor != "" {
			var err error
			if aside, err = setAside(predecessor); err != nil {
				in.discard()
				skipTrack(p.track, fmt.Errorf("keep %s while it is replaced: %w", predecessor, err))
				return
			}
		}
		dropAside := func() error {
			if aside == "" {
				return nil
			}
			return os.Remove(aside)
		}
		if err := stagedRename(in.part.path, p.out); err != nil {
			in.discard()
			skipTrack(p.track, errors.Join(err, dropAside()))
			return
		}
		_ = in.part.dir.Close()
		in.part.dir = nil
		if in.stale != "" {
			if err := removeReplaced(in.stale); err != nil {
				skipTrack(p.track, errors.Join(fmt.Errorf("remove replaced file %s: %w", in.stale, err), os.Remove(p.out), dropAside()))
				return
			}
		}
		p.track.Set("availability", AvailabilityFile)
		var meta domain.TrackMetadata
		_ = p.track.UnmarshalJSONField("metadata", &meta)
		cutStart, cutEnd := p.start, p.end
		meta.CutStart, meta.CutEnd = &cutStart, &cutEnd
		p.track.Set("metadata", meta)
		p.track.IgnoreUnchangedFields(true)
		if err := app.Save(p.track); err != nil {
			// A cut the record does not name must not stay installed, whether or not an earlier file can come back.
			var restoreErr error
			switch {
			case aside == "":
				restoreErr = os.Remove(p.out)
			case in.stale != "":
				restoreErr = errors.Join(os.Remove(p.out), os.Rename(aside, in.stale))
			default:
				restoreErr = os.Rename(aside, p.out)
			}
			skipTrack(p.track, errors.Join(fmt.Errorf("record the download: %w", err), restoreErr))
			return
		}
		_ = dropAside()
		delete(only, p.track.Id)
		if audio != nil {
			audio.Forget(segmentKey(in.src.origin, p.start, p.end))
		}
		done++
		progress := 5 + (done+gone)*90/total
		taskSvc.Update(taskID, func(tk *tasks.Task) { tk.Progress = progress })
	}

	// Cross-filesystem copies finish before editMu; the locked revalidation below leaves only a local rename.
	install := func(batch []*encodedPart) (voided []pendingTrack, abort bool) {
		for _, e := range batch {
			if e.err == nil {
				e.err = prepareStagedFile(e.part, e.pub.out)
			}
		}

		editMu.Lock()
		defer editMu.Unlock()

		roots := localRoots(app)
		var ready []*installation
		for k, e := range batch {
			p, stop := plan(e.src, e.i, e.track)
			if p == nil {
				e.part.discard()
				if stop {
					for _, rest := range batch[k+1:] {
						rest.part.discard()
					}
					for _, in := range ready {
						in.discard()
					}
					return nil, true
				}
				continue
			}
			discard := e.part.discard
			changed := p.start != e.pub.start || p.end != e.pub.end || !slices.Equal(p.tags, e.pub.tags) || filepath.Dir(p.out) != filepath.Dir(e.pub.out)
			if info, err := e.part.dir.Stat(filepath.Base(e.part.path)); err == nil && !sameIdentity(e.part.path, info) {
				changed = true
			}
			if changed && (e.err == nil || ctx.Err() == nil) {
				discard()
				voided = append(voided, e.pendingTrack)
				continue
			}
			if e.err != nil {
				discard()
				skipTrack(p.track, e.err)
				continue
			}
			// A track whose number changed has its earlier file replaced, not duplicated.
			lookup := []string{e.src.dir}
			want := only[p.track.Id]
			if want != nil {
				lookup = roots
			}
			earlier, err := earlierDownload(app, p.track, lookup, p.out)
			if err == nil && want != nil && (earlier.path == "" || !sameIdentity(earlier.path, want)) {
				err = fmt.Errorf("%w: the file track %s plays is not the one that was to be cut again", errAmbiguousDownloadedFile, p.track.Id)
			}
			if err != nil {
				discard()
				skipTrack(p.track, err)
				continue
			}
			ready = append(ready, &installation{src: e.src, pub: p, part: e.part, earlier: earlier, discard: discard})
		}

		var earlierPaths []string
		for _, in := range ready {
			if in.earlier.path != "" {
				earlierPaths = append(earlierPaths, in.earlier.path)
			}
		}
		owners, err := localOwners(app, roots, earlierPaths...)
		if err != nil {
			for _, in := range ready {
				in.discard()
				skipTrack(in.pub.track, err)
			}
			return voided, false
		}
		var settled []*installation
		var retained []retention
		for _, in := range ready {
			stale, err := supersededDownload(in.pub.track, in.earlier, in.pub.out, owners[in.earlier.path])
			if err != nil {
				in.discard()
				skipTrack(in.pub.track, err)
				continue
			}
			in.stale = stale
			var overwritten []string
			if stale != "" {
				overwritten = append(overwritten, stale)
			}
			if _, err := inspectOutput(in.pub.out); err == nil {
				overwritten = append(overwritten, physicalPath(in.pub.out))
			}
			settled = append(settled, in)
			retained = append(retained, retention{id: in.pub.track.Id, paths: overwritten})
		}
		refused := refusedRetentions(app, roots, retained)
		for _, in := range settled {
			if err := refused[in.pub.track.Id]; err != nil {
				in.discard()
				skipTrack(in.pub.track, err)
				continue
			}
			complete(in)
		}

		return voided, false
	}

	// The encode runs without editMu so a stalled FFmpeg cannot block library edits.
	encode := func(it pendingTrack) (abort bool) {
		editMu.Lock()
		p, stop := plan(it.src, it.i, it.track)
		var part *stagedPart
		var err error
		if p != nil {
			part, err = stage(it.src, p)
		}
		editMu.Unlock()
		switch {
		case p == nil:
			settle(it.src)
			return stop
		case err != nil:
			skipTrack(p.track, err)
			settle(it.src)
			return false
		}
		e := &encodedPart{pendingTrack: it, pub: p, part: part, err: saveSegment(ctx, it.src.tmp, p.start, p.end, part.path, p.tags...)}
		if info, statErr := part.dir.Stat(filepath.Base(part.path)); statErr == nil {
			e.size = info.Size()
		}
		heldBytes += e.size
		queue = append(queue, e)

		return false
	}

	abandon := func() {
		for _, e := range queue {
			e.part.discard()
			heldBytes -= e.size
		}
		queue = nil
	}

	// True means the job is over; an aborted install has already removed its own parts.
	flush := func() bool {
		for len(queue) > 0 {
			batch := queue
			queue = nil
			voided, abort := install(batch)
			for _, e := range batch {
				heldBytes -= e.size
			}
			if abort {
				return true
			}
			again := make(map[*core.Record]bool, len(voided))
			for _, v := range voided {
				again[v.track] = true
			}
			for _, e := range batch {
				if !again[e.track] {
					settle(e.src)
				}
			}
			for _, v := range voided {
				if v.attempts++; v.attempts >= maxPublishAttempts {
					skipTrack(v.track, errors.New("edited again and again while downloading"))
					settle(v.src)
					continue
				}
				if encode(v) {
					return true
				}
			}
		}
		return false
	}

	// What is encoded is still installed when a later source fails the job, as before batching.
	giveUp := func(err error) {
		if flush() {
			abandon()
			return
		}
		fail(err)
	}

	for _, u := range order {
		grp := groups[u]
		if !slices.ContainsFunc(grp, wanted) {
			continue
		}
		provider := grp[0].GetString("source")
		dir := pbx.EffectiveConfig(app, "", provider).String("downloadPath")
		if dir == "" {
			giveUp(fmt.Errorf("no download path set for %s, set it in Admin › Providers › %s", provider, provider))
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			giveUp(err)
			return
		}

		tmp, err := downloadAudio(ctx, u)
		if err != nil {
			if ctx.Err() != nil {
				giveUp(err)
				return
			}
			app.Logger().Warn("album download: source failed", "origin", u, "error", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", grp[0].GetString("title"), err)
			}
			for _, track := range grp {
				if wanted(track) {
					forgetFailed(track.Id)
				}
			}
			continue
		}
		ext := filepath.Ext(tmp)
		if ext == "" {
			ext = ".m4a"
		}
		src := &source{origin: u, dir: dir, tmp: tmp, ext: ext}
		if info, statErr := os.Stat(tmp); statErr == nil {
			src.size = info.Size()
		}
		heldBytes += src.size
		sources = append(sources, src)
		for _, t := range grp {
			if wanted(t) {
				src.open++
			}
		}
		for i, t := range grp {
			if !wanted(t) {
				continue
			}
			if encode(pendingTrack{i: i, track: t, src: src}) || (heldBytes >= tempBytes && flush()) {
				abandon()
				return
			}
		}
	}
	if flush() {
		abandon()
		return
	}

	if done == 0 && firstErr != nil {
		fail(firstErr)
		return
	}
	taskSvc.Update(taskID, func(t *tasks.Task) {
		t.Status = tasks.Completed
		t.Progress = 100
		if firstErr != nil {
			t.Skipped = total - gone - done
			t.Error = fmt.Sprintf("%d of %d tracks failed, first: %v", total-gone-done, total-gone, firstErr)
		}
	})
	return result
}
