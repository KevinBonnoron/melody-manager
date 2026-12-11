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
	failed    int
	failedIDs []string
	err       error
}

const maxPublishAttempts = 3

// Soft flush thresholds: one active source and its current cut can carry usage past them.
var (
	tempBytes int64 = 256 << 20
	tempParts       = 64
)

var (
	downloadAudio    = ytdlp.DownloadAudio
	saveSegment      = ffmpeg.SaveSegmentCopy
	removeReplaced   = os.Remove
	inspectOutput    = os.Lstat
	checkRetained    = checkRetainedDownloads
	walkRoots        = playbackFiles
	createStaged     = os.CreateTemp
	stagedFilesystem = sameStagedFilesystem
	copyStaged       = copyStagedFile
	stagedRename     = os.Rename
	linkAside        = (*os.Root).Link
	copyAside        = copyAsideFile
)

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

func samePredecessor(path string, want os.FileInfo) bool {
	info, err := os.Stat(path)
	return err == nil && sameContent(info, want)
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

type predecessorSnapshot struct {
	output string
	path   string
	info   os.FileInfo
}

type encodedPart struct {
	pendingTrack
	pub      *publication
	part     *stagedPart
	snapshot predecessorSnapshot
	size     int64
	err      error
}

type predecessorBackup struct {
	aside string
	dir   *os.Root
	info  os.FileInfo
	err   error
}

func (b *predecessorBackup) discard() {
	if b == nil || b.dir == nil {
		return
	}
	if b.aside != "" {
		_ = b.dir.Remove(filepath.Base(b.aside))
		b.aside = ""
	}
	_ = b.dir.Close()
	b.dir = nil
}

type installation struct {
	encoded *encodedPart
	src     *source
	pub     *publication
	part    *stagedPart
	earlier foundFile
	stale   string
	aside   string
	discard func()
}

type retention struct {
	id    string
	paths []string
}

type danglingLink struct {
	path, target, title string
	key                 playKey
}

// danglingScan is a walk of the playback roots made without editMu; a nil scan makes the check walk the roots itself.
// layout is read before the walk: the app only creates links in edits that move folders, so an edit finishing after the walk changes it.
type danglingScan struct {
	layout downloadFolderRevision
	links  []danglingLink
}

var scanDanglingLinks = func(roots []string) *danglingScan {
	scan := &danglingScan{}
	walkRoots(roots, func(root, path string, entry os.DirEntry) {
		if entry.Type()&fs.ModeSymlink == 0 {
			return
		}
		if file, ok := asPlayable(entry.Name()); ok {
			if link, ok := danglingLinkAt(root, path, file); ok {
				scan.links = append(scan.links, link)
			}
		}
	})

	return scan
}

// A link whose target lies outside its root is not followed by playback, so it cannot start playing a file there.
func danglingLinkAt(root, path string, file playable) (danglingLink, bool) {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return danglingLink{}, false
	}
	if _, inside, err := containedPath(root, path); err == nil && !inside {
		return danglingLink{}, false
	}

	return danglingLink{path: path, target: physicalPath(path), title: file.title, key: file.key(filepath.Dir(path))}, true
}

func stillDangling(link danglingLink) bool {
	info, err := os.Lstat(link.path)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	_, err = os.Stat(link.path)

	return errors.Is(err, fs.ErrNotExist) && physicalPath(link.path) == link.target
}

func isArriving(path string) bool {
	_, err := os.Lstat(path)

	return errors.Is(err, fs.ErrNotExist)
}

// Replacing files needs only their own titles and file symlinks that reach them; folder aliases are already refused by the plan's key check.
// A moved path that does not exist yet is an arriving output: a dangling link to it plays once it is installed, under the link's own title.
// A batch of arriving outputs only needs the links the caller's scan found outside editMu; replaced files need the walk to find who plays through them.
func checkRetainedDownloads(app core.App, roots, moved []string, scan *danglingScan, keeps func(*core.Record, string) bool) error {
	if len(moved) == 0 {
		return nil
	}
	titles := map[string]bool{}
	var arriving []string
	for _, source := range moved {
		if isArriving(source) {
			arriving = append(arriving, source)
			continue
		}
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
	var links []danglingLink
	if scan != nil && len(arriving) == len(moved) {
		links = scan.links
	} else {
		walkRoots(roots, func(root, path string, entry os.DirEntry) {
			if entry.Type()&fs.ModeSymlink == 0 {
				return
			}
			file, ok := asPlayable(entry.Name())
			if !ok {
				return
			}
			if len(crossedMoves(path, moved)) > 0 {
				titles[file.title] = true
			}
			if len(arriving) > 0 {
				if link, ok := danglingLinkAt(root, path, file); ok {
					links = append(links, link)
				}
			}
		})
	}
	var dangling []danglingLink
	for _, link := range links {
		if slices.Contains(arriving, link.target) && stillDangling(link) {
			titles[link.title] = true
			dangling = append(dangling, link)
		}
	}
	candidates, err := titleCandidates(app, titles)
	if err != nil {
		return err
	}
	for _, track := range candidates {
		if !titles[playTitle(track.GetString("title"))] {
			continue
		}
		found, _ := findLocalFile(app, track, roots, nil, lookupPlay)
		if found.entry != "" {
			for _, path := range crossedMoves(found.entry, moved) {
				if !keeps(track, path) {
					return refuseAmbiguous(fmt.Errorf("%w: track %s plays through what would move away", errAmbiguousDownloadedFile, track.Id))
				}
			}
		}
		if len(dangling) == 0 {
			continue
		}
		album, err := app.FindRecordById("albums", track.GetString("album"))
		if err != nil {
			return err
		}
		keys := playbackKeys(app, roots, track, album, track.GetString("title"))
		for _, link := range dangling {
			if slices.Contains(keys, link.key) && !keeps(track, link.target) {
				return refuseAmbiguous(fmt.Errorf("%w: track %s would play the file about to be installed at %s", errAmbiguousDownloadedFile, track.Id, link.target))
			}
		}
	}

	return nil
}

func refusedRetentions(app core.App, roots []string, batch []retention) map[string]error {
	return refusedRetentionsFrom(app, roots, nil, batch)
}

func refusedRetentionsFrom(app core.App, roots []string, scan *danglingScan, batch []retention) map[string]error {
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
	err := checkRetained(app, roots, moved, scan, func(player *core.Record, path string) bool { return owner[path] == player.Id })
	if err == nil {
		return nil
	}
	if len(batch) == 1 {
		return map[string]error{batch[0].id: err}
	}
	refused := map[string]error{}
	maps.Copy(refused, refusedRetentionsFrom(app, roots, scan, batch[:len(batch)/2]))
	maps.Copy(refused, refusedRetentionsFrom(app, roots, scan, batch[len(batch)/2:]))

	return refused
}

var errPredecessorChanged = errors.New("the file to replace changed while it was backed up")

// The backup is taken before editMu, so the file at the path can be another publication's uncommitted cut; only the snapshot's own file is kept.
func setAside(dir *os.Root, path string, want os.FileInfo) (string, error) {
	base := filepath.Base(path)
	info, err := dir.Stat(base)
	if err != nil {
		return "", err
	}
	if !sameContent(info, want) {
		return "", errPredecessorChanged
	}
	name, holder, err := tempInRoot(dir, filepath.Ext(path), info.Mode())
	if err != nil {
		return "", err
	}
	aside := filepath.Join(filepath.Dir(path), name)
	if err := errors.Join(holder.Close(), dir.Remove(name)); err != nil {
		return aside, err
	}
	if linkAside(dir, base, name) == nil {
		linked, err := dir.Lstat(name)
		if err == nil && !sameContent(linked, want) {
			err = errPredecessorChanged
		}
		return aside, err
	}
	return aside, copyAside(dir, base, name, info.Mode(), want)
}

func copyAsideFile(dir *os.Root, from, to string, mode os.FileMode, want os.FileInfo) error {
	src, err := dir.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	if opened, err := src.Stat(); err != nil || !sameContent(opened, want) {
		return errors.Join(errPredecessorChanged, err)
	}
	dst, err := dir.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	syncErr := dst.Sync()
	return errors.Join(copyErr, syncErr, dst.Close())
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
	reportFailed := func(id string) {
		if only == nil {
			return
		}
		if _, pending := only[id]; !pending {
			return
		}
		delete(only, id)
		result.failedIDs = append(result.failedIDs, id)
	}
	forgetFailed := func(id string) {
		if only == nil {
			return
		}
		track, err := app.FindRecordById("tracks", id)
		if err == nil && track.GetString("album") == albumID {
			reportFailed(id)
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
		reportFailed(t.Id)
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
				reportFailed(stale.Id)
			}
			return nil, false
		}
		if only != nil && t.GetString("album") != albumID {
			return nil, false
		}
		trackAlbum, err := app.FindRecordById("albums", t.GetString("album"))
		if err != nil {
			lookupFailed("album", t.GetString("album"), err)
			reportFailed(stale.Id)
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

	predecessor := func(p *publication, stale string) string {
		if stale != "" {
			return stale
		}
		if _, err := inspectOutput(p.out); err == nil {
			return p.out
		}
		return ""
	}
	snapshotPredecessor := func(src *source, p *publication) predecessorSnapshot {
		snapshot := predecessorSnapshot{output: p.out}
		lookup := []string{src.dir}
		if only[p.track.Id] != nil {
			lookup = localRoots(app)
		}
		earlier, err := earlierDownload(app, p.track, lookup, p.out)
		if err != nil {
			return snapshot
		}
		stale := earlier.path
		if stale != "" && sameFile(stale, p.out) {
			stale = ""
		}
		snapshot.path = predecessor(p, stale)
		if snapshot.path != "" {
			snapshot.info, _ = os.Stat(snapshot.path)
		}
		return snapshot
	}
	prepareBackup := func(e *encodedPart) *predecessorBackup {
		backup := &predecessorBackup{info: e.snapshot.info}
		if e.snapshot.path == "" || backup.info == nil {
			return backup
		}
		backup.dir, backup.err = os.OpenRoot(filepath.Dir(e.snapshot.path))
		if backup.err != nil {
			return backup
		}
		backup.aside, backup.err = setAside(backup.dir, e.snapshot.path, backup.info)
		return backup
	}

	complete := func(in *installation) string {
		p := in.pub
		aside := in.aside
		if err := stagedRename(in.part.path, p.out); err != nil {
			in.discard()
			skipTrack(p.track, err)
			return aside
		}
		_ = in.part.dir.Close()
		in.part.dir = nil
		if in.stale != "" {
			if err := removeReplaced(in.stale); err != nil {
				skipTrack(p.track, errors.Join(fmt.Errorf("remove replaced file %s: %w", in.stale, err), os.Remove(p.out)))
				return aside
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
			return ""
		}
		delete(only, p.track.Id)
		if audio != nil {
			audio.Forget(segmentKey(in.src.origin, p.start, p.end))
		}
		done++
		progress := 5 + (done+gone)*90/total
		taskSvc.Update(taskID, func(tk *tasks.Task) { tk.Progress = progress })
		return aside
	}

	// Cross-filesystem copies and predecessor backups finish before editMu; the locked revalidation below leaves only local renames.
	install := func(batch []*encodedPart) (voided []pendingTrack, abort bool) {
		for _, e := range batch {
			if e.err == nil {
				e.err = prepareStagedFile(e.part, e.pub.out)
			}
		}

		backupAttempts, scanAttempts := map[string]int{}, map[string]int{}
		for len(batch) > 0 {
			limit, held := 0, int64(0)
			for i, e := range batch {
				size := int64(0)
				if e.err == nil && e.snapshot.info != nil {
					size = e.snapshot.info.Size()
				}
				if i > 0 && size > tempBytes-held {
					break
				}
				held += size
				limit = i + 1
			}
			later := batch[limit:]
			batch = batch[:limit]
			backups := make(map[*encodedPart]*predecessorBackup, len(batch))
			for _, e := range batch {
				if e.err == nil {
					backups[e] = prepareBackup(e)
				}
			}

			// Walking the roots can stall on a mount, so it happens here, and only when an output may be new; the locked check revalidates the links it found.
			var scan *danglingScan
			if slices.ContainsFunc(batch, func(e *encodedPart) bool { return e.err == nil && isArriving(physicalPath(e.pub.out)) }) {
				layout := playbackLayout(app)
				if scan = scanDanglingLinks(localRoots(app)); scan != nil {
					scan.layout = layout
				}
			}
			again, stop := func() (again []*encodedPart, stop bool) {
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
					changed := p.start != e.pub.start || p.end != e.pub.end || !slices.Equal(p.tags, e.pub.tags) || p.out != e.snapshot.output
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
					ready = append(ready, &installation{encoded: e, src: e.src, pub: p, part: e.part, earlier: earlier, discard: discard})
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
					return nil, false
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
					// A link that dangles to a new output starts playing once the output exists.
					if _, err := inspectOutput(in.pub.out); err == nil || errors.Is(err, fs.ErrNotExist) {
						overwritten = append(overwritten, physicalPath(in.pub.out))
					}
					settled = append(settled, in)
					retained = append(retained, retention{id: in.pub.track.Id, paths: overwritten})
				}
				// A new output is checked against links found outside editMu; an edit since that walk may have made more, so the walk is redone outside the lock.
				if slices.ContainsFunc(retained, func(r retention) bool { return slices.ContainsFunc(r.paths, isArriving) }) && (scan == nil || scan.layout != playbackLayout(app)) {
					for _, in := range settled {
						if scanAttempts[in.pub.track.Id]++; scanAttempts[in.pub.track.Id] >= maxPublishAttempts {
							in.discard()
							skipTrack(in.pub.track, errors.New("the library changed again and again while downloading"))
							continue
						}
						again = append(again, in.encoded)
					}
					return again, false
				}
				refused := refusedRetentionsFrom(app, roots, scan, retained)
				for _, in := range settled {
					if err := refused[in.pub.track.Id]; err != nil {
						in.discard()
						skipTrack(in.pub.track, err)
						continue
					}
					path := predecessor(in.pub, in.stale)
					backup := backups[in.encoded]
					if path != "" && (backup.info == nil || !samePredecessor(path, backup.info) || errors.Is(backup.err, errPredecessorChanged) || (backup.err != nil && in.encoded.snapshot.path != path)) {
						backupAttempts[in.pub.track.Id]++
						if backupAttempts[in.pub.track.Id] >= maxPublishAttempts {
							in.discard()
							skipTrack(in.pub.track, errors.New("the file to replace changed again and again while downloading"))
							continue
						}
						info, _ := os.Stat(path)
						in.encoded.snapshot = predecessorSnapshot{output: in.pub.out, path: path, info: info}
						again = append(again, in.encoded)
						continue
					}
					if path == "" {
						complete(in)
						continue
					}
					if backup.err != nil {
						in.discard()
						skipTrack(in.pub.track, fmt.Errorf("keep %s while it is replaced: %w", path, backup.err))
						continue
					}
					in.aside = backup.aside
					if complete(in) == "" {
						backup.aside = ""
					}
				}

				return again, false
			}()
			for _, backup := range backups {
				backup.discard()
			}
			if stop {
				for _, e := range later {
					e.part.discard()
				}
				return voided, true
			}
			batch = append(again, later...)
		}

		return voided, false
	}

	// The encode runs without editMu so a stalled FFmpeg cannot block library edits.
	encode := func(it pendingTrack) (abort bool) {
		editMu.Lock()
		p, stop := plan(it.src, it.i, it.track)
		var part *stagedPart
		var snapshot predecessorSnapshot
		var err error
		if p != nil {
			snapshot = snapshotPredecessor(it.src, p)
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
		e := &encodedPart{pendingTrack: it, pub: p, part: part, snapshot: snapshot, err: saveSegment(ctx, it.src.tmp, p.start, p.end, part.path, p.tags...)}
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
			if encode(pendingTrack{i: i, track: t, src: src}) || ((heldBytes >= tempBytes || len(queue) >= tempParts) && flush()) {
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
