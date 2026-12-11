package services

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dhowden/tag"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
)

var audioExts = map[string]bool{
	".mp3": true, ".flac": true, ".m4a": true, ".ogg": true,
	".opus": true, ".wav": true, ".aac": true, ".alac": true, ".wma": true,
}

const stagedPrefix = ".segment-"

// A download encodes into a staged file and renames it once complete, so the scan and the watcher must not take it for a track.
func isImportable(path string) bool {
	return audioExts[strings.ToLower(filepath.Ext(path))] && !strings.HasPrefix(filepath.Base(path), stagedPrefix)
}

// LocalScanOptions pins a scan to one root and its path admission.
type LocalScanOptions struct {
	Root     string
	PathLock func(path string) (unlock func())
	Gate     func(write func() error) error
}

// ScanLocalTask runs a scan as a reported task, so a walk nobody asked for still shows up where
// every other long job does.
func ScanLocalTask(ctx context.Context, app core.App, taskSvc *tasks.Service, options ...LocalScanOptions) *tasks.Task {
	task := taskSvc.Create("scan", "")
	go func() {
		taskSvc.Update(task.ID, func(t *tasks.Task) { t.Status = tasks.Running; t.Progress = 10 })
		res, err := ScanLocal(ctx, app, options...)
		taskSvc.Update(task.ID, func(t *tasks.Task) {
			if err != nil {
				t.Status = tasks.Failed
				t.Error = err.Error()
				return
			}
			t.Status = tasks.Completed
			t.Progress = 100
			t.Count = res.Added + res.Restored
		})
	}()
	return task
}

// ScanResult is what a walk did.
type ScanResult struct {
	Added    int
	Restored int
}

// ErrLocalRootChanging reports that the watcher has not admitted the configured local root yet.
var ErrLocalRootChanging = errors.New("local folder configuration is changing, try again")

// ScanLocal walks the local provider's configured directory, reads tags and persists any audio
// files not yet in the library.
func ScanLocal(ctx context.Context, app core.App, overrides ...LocalScanOptions) (ScanResult, error) {
	options := localScanOptions(overrides)
	dir := options.Root
	manual := len(overrides) == 0
	if manual || dir == "" {
		configured := pbx.EffectiveConfig(app, "", "local").String("path")
		if manual && options.Gate != nil && dir != configured {
			return ScanResult{}, ErrLocalRootChanging
		}
		dir = configured
	}
	if dir == "" {
		return ScanResult{}, nil
	}

	added := 0
	restored := 0
	albumIDs := map[string]bool{}
	folders := newDownloadFolders(app)
	if _, err := folders.refresh(); err != nil {
		return ScanResult{}, err
	}
	var firstErr error
	note := func(err error) {
		if err != nil && !errors.Is(err, ErrPathInMotion) && firstErr == nil {
			firstErr = err
		}
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isImportable(path) {
			return nil
		}
		abs, _ := filepath.Abs(path)
		recs, err := app.FindRecordsByFilter("tracks", "origin = {:u}", "", 0, 0, dbx.Params{"u": "file://" + abs})
		if err != nil {
			note(err)
			return nil
		}
		if len(recs) > 0 {
			note(remeasureChangedGated(ctx, app, abs, recs, options.Gate))
			note(numberKnownTrackGated(app, abs, recs, options.Gate))
			back, serr := setScannedFilePresence(app, path, options.PathLock, options.Gate)
			restored += back
			note(serr)
			return nil
		}
		albumID, ierr := importFile(ctx, app, path, options.Gate, folders, options.PathLock)
		note(ierr)
		if albumID != "" {
			albumIDs[albumID] = true
			added++
		}
		return nil
	})

	albumList := make([]string, 0, len(albumIDs))
	for id := range albumIDs {
		albumList = append(albumList, id)
	}
	fetchNewArtwork(ctx, app, albumList)

	if err == nil {
		err = firstErr
	}
	return ScanResult{Added: added, Restored: restored}, err
}

type trackPlace struct {
	number *int
	total  *int
	disc   *int
}

func placeOf(m tag.Metadata) trackPlace {
	var place trackPlace
	if n, total := m.Track(); n > 0 {
		place.number = &n
		if total > 0 {
			place.total = &total
		}
	}
	if n, _ := m.Disc(); n > 0 {
		place.disc = &n
	}
	return place
}

var scanGuardSpellings = writeSpellings
var scanRestat = os.Stat
var presenceRegularFile = regularFile

func noLocalPathLock(string) func() { return func() {} }

var scanPathLock = noLocalPathLock
var localScanDefaults = func() LocalScanOptions {
	return LocalScanOptions{PathLock: scanPathLock}
}

// SetLocalScanDefaults supplies a fresh admission snapshot for scans without explicit options.
func SetLocalScanDefaults(defaults func() LocalScanOptions) {
	if defaults == nil {
		defaults = func() LocalScanOptions { return LocalScanOptions{PathLock: scanPathLock} }
	}
	localScanDefaults = defaults
}

func localScanOptions(overrides []LocalScanOptions) LocalScanOptions {
	var options LocalScanOptions
	if len(overrides) > 0 {
		options = overrides[0]
	} else {
		options = localScanDefaults()
	}
	if options.PathLock == nil {
		options.PathLock = noLocalPathLock
	}
	return options
}

func setScannedFilePresence(app core.App, path string, lock func(string) func(), gate func(func() error) error) (int, error) {
	unlock := lock(path)
	defer unlock()
	return SetLocalFilePresence(app, path, true, gate)
}

var errMeasurementDeferred = errors.New("local scan measurement deferred by sustained edit contention")

const measurementAdmissionRetries = 5

func updateTracksAt(app core.App, path string, ids []string, change func(rec *core.Record) bool) error {
	return updateTracksAtCheckedGated(app, path, ids, nil, nil, change)
}

func updateTracksAtCheckedGated(app core.App, path string, ids []string, expected os.FileInfo, gate func(func() error) error, change func(rec *core.Record) bool) error {
	abs, _ := filepath.Abs(path)
	spelled := scanGuardSpellings(path)
	if expected != nil {
		for attempt := 0; ; attempt++ {
			now, err := scanRestat(abs)
			if err != nil || !sameContent(now, expected) {
				return nil
			}
			if editMu.TryLock() {
				break
			}
			if attempt == measurementAdmissionRetries {
				return errMeasurementDeferred
			}
			runtime.Gosched()
		}
	} else {
		editMu.Lock()
	}
	defer editMu.Unlock()
	return unlessInMotionSpellings(spelled, func() error {
		return gated(gate, func() error {
			var firstErr error
			for _, id := range ids {
				rec, err := app.FindRecordById("tracks", id)
				if errors.Is(err, sql.ErrNoRows) || (err == nil && rec.GetString("origin") != "file://"+abs) {
					continue
				}
				if err == nil && change(rec) {
					if err = app.Save(rec); err == nil {
						err = refreshTrackAlbum(app, rec.Id)
					}
				}
				if err != nil && firstErr == nil {
					firstErr = err
				}
			}
			return firstErr
		})
	})
}

func numberKnownTrack(app core.App, abs string, recs []*core.Record) error {
	return numberKnownTrackGated(app, abs, recs, nil)
}

func numberKnownTrackGated(app core.App, abs string, recs []*core.Record, gate func(func() error) error) error {
	var wanting []string
	for _, rec := range recs {
		var meta domain.TrackMetadata
		_ = rec.UnmarshalJSONField("metadata", &meta)
		if meta.TrackNumber == nil {
			wanting = append(wanting, rec.Id)
		}
	}
	if len(wanting) == 0 {
		return nil
	}

	place, info, ok := tagPlace(abs)
	if !ok {
		return nil
	}
	return updateTracksAtCheckedGated(app, abs, wanting, info, gate, func(rec *core.Record) bool {
		var meta domain.TrackMetadata
		_ = rec.UnmarshalJSONField("metadata", &meta)
		if meta.TrackNumber != nil {
			return false
		}
		meta.TrackNumber, meta.TotalTracks = place.number, place.total
		if meta.DiscNumber == nil {
			meta.DiscNumber = place.disc
		}
		rec.Set("metadata", meta)
		return true
	})
}

func tagPlace(abs string) (trackPlace, os.FileInfo, bool) {
	if there, err := regularFile(abs); err != nil || !there {
		return trackPlace{}, nil, false
	}
	f, err := os.Open(abs)
	if err != nil {
		return trackPlace{}, nil, false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return trackPlace{}, nil, false
	}
	m, err := tag.ReadFrom(f)
	if err != nil {
		return trackPlace{}, nil, false
	}
	place := placeOf(m)
	return place, info, place.number != nil
}

func remeasureChanged(ctx context.Context, app core.App, abs string, recs []*core.Record) error {
	return remeasureChangedGated(ctx, app, abs, recs, nil)
}

func remeasureChangedGated(ctx context.Context, app core.App, abs string, recs []*core.Record, gate func(func() error) error) error {
	info, err := os.Stat(abs)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}

	mtime := info.ModTime().Unix()
	var stale []string
	for _, rec := range recs {
		var meta domain.TrackMetadata
		_ = rec.UnmarshalJSONField("metadata", &meta)
		if fileMovedOn(rec, meta, info, mtime) {
			stale = append(stale, rec.Id)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	seconds, err := ffmpeg.ProbeDuration(ffmpeg.WithProbeGroup(ctx, rootOf(app, abs)), abs)
	if err != nil {
		return nil
	}
	// A probe of a file that was replaced since describes the old one.
	if now, err := scanRestat(abs); err != nil || !sameContent(now, info) {
		return nil
	}

	return updateTracksAtCheckedGated(app, abs, stale, info, gate, func(rec *core.Record) bool {
		var meta domain.TrackMetadata
		_ = rec.UnmarshalJSONField("metadata", &meta)
		if !fileMovedOn(rec, meta, info, mtime) {
			return false
		}
		meta.MeasuredFrom, meta.Unmeasured = &mtime, false
		rec.Set("duration", int(seconds))
		rec.Set("metadata", meta)
		return true
	})
}

func refreshTrackAlbum(app core.App, trackID string) error {
	var album string
	if err := app.DB().Select("album").From("tracks").Where(dbx.HashExp{"id": trackID}).Row(&album); err != nil {
		return err
	}
	return RefreshAlbumType(app, album)
}

func fileMovedOn(rec *core.Record, meta domain.TrackMetadata, info os.FileInfo, mtime int64) bool {
	if meta.Unmeasured {
		return true
	}
	if meta.MeasuredFrom != nil {
		return *meta.MeasuredFrom != mtime
	}
	return info.ModTime().After(rec.GetDateTime("updated").Time())
}

const artistBatch = 500

type playbackLayoutRevision struct{ value atomic.Uint64 }

const playbackLayoutRevisionKey = "localScanPlaybackLayoutRevision"

type playbackLayoutChangeContextKey struct{}

func playbackLayoutRevisionFor(app core.App) *playbackLayoutRevision {
	return app.Store().GetOrSet(playbackLayoutRevisionKey, func() any {
		revision := &playbackLayoutRevision{}
		bump := func(e *core.RecordEvent) error {
			revision.value.Add(1)
			return e.Next()
		}
		mark := func(e *core.RecordEvent, changed bool) error {
			ctx := e.Context
			if ctx == nil {
				ctx = context.Background()
			}
			e.Context = context.WithValue(ctx, playbackLayoutChangeContextKey{}, changed)
			return e.Next()
		}
		bumpMarked := func(e *core.RecordEvent) error {
			if e.Context != nil && e.Context.Value(playbackLayoutChangeContextKey{}) == true {
				return bump(e)
			}
			return e.Next()
		}
		app.OnRecordAfterCreateSuccess("tracks").BindFunc(func(e *core.RecordEvent) error {
			if e.Record.GetString("source") == localSource {
				return e.Next()
			}
			return bump(e)
		})
		app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
			original := e.Record.Original()
			sourceChanged := e.Record.GetString("source") != original.GetString("source")
			changed := sourceChanged || (e.Record.GetString("source") != localSource && layoutFieldsChanged(e.Record, "title", "artists", "album"))
			return mark(e, changed)
		})
		app.OnRecordAfterUpdateSuccess("tracks").BindFunc(bumpMarked)
		app.OnRecordAfterDeleteSuccess("tracks").BindFunc(func(e *core.RecordEvent) error {
			if e.Record.GetString("source") == localSource {
				return e.Next()
			}
			return bump(e)
		})
		app.OnRecordUpdate("albums").BindFunc(func(e *core.RecordEvent) error {
			return mark(e, layoutFieldsChanged(e.Record, "name", "artists", "videoOrigin"))
		})
		app.OnRecordAfterUpdateSuccess("albums").BindFunc(bumpMarked)
		app.OnRecordAfterDeleteSuccess("albums").BindFunc(bump)
		app.OnRecordUpdate("artists").BindFunc(func(e *core.RecordEvent) error {
			return mark(e, layoutFieldsChanged(e.Record, "name"))
		})
		app.OnRecordAfterUpdateSuccess("artists").BindFunc(bumpMarked)
		app.OnRecordAfterDeleteSuccess("artists").BindFunc(bump)
		return revision
	}).(*playbackLayoutRevision)
}

func layoutFieldsChanged(rec *core.Record, fields ...string) bool {
	original := rec.Original()
	for _, field := range fields {
		if field == "artists" {
			if !slices.Equal(rec.GetStringSlice(field), original.GetStringSlice(field)) {
				return true
			}
		} else if rec.GetString(field) != original.GetString(field) {
			return true
		}
	}
	return false
}

type downloadFolderRevision struct {
	moves, layout uint64
	roots         string
}

type downloadFolders struct {
	epoch    downloadFolderRevision
	dirs     map[string]bool
	load     func(roots []string) (map[string]bool, error)
	place    func(dir string) string
	revision func() downloadFolderRevision
}

func newDownloadFolders(app core.App) *downloadFolders {
	layout := playbackLayoutRevisionFor(app)
	return &downloadFolders{
		load:  func(roots []string) (map[string]bool, error) { return downloadedDirs(app, roots) },
		place: physicalPath,
		revision: func() downloadFolderRevision {
			return downloadFolderRevision{moves: folderMoves.Load(), layout: layout.value.Load(), roots: strings.Join(localRoots(app), "\x00")}
		},
	}
}

// The revision is read before the folders, so an edit during the read counts as later.
func (d *downloadFolders) refresh() (map[string]bool, error) {
	if d.dirs != nil && d.current() {
		return d.dirs, nil
	}
	epoch := d.currentRevision()
	dirs, err := d.load(strings.Split(epoch.roots, "\x00"))
	if err != nil {
		return nil, err
	}
	d.dirs, d.epoch = dirs, epoch
	return dirs, nil
}

func (d *downloadFolders) currentRevision() downloadFolderRevision {
	if d.revision != nil {
		return d.revision()
	}
	return downloadFolderRevision{moves: folderMoves.Load()}
}

func (d *downloadFolders) current() bool { return d.currentRevision() == d.epoch }

// Resolves on the filesystem, so never under the gate.
func (d *downloadFolders) holds(file string) bool {
	return d.dirs[d.place(filepath.Dir(file))]
}

// downloadedDirs are the physical folders playback looks in for downloaded tracks: each track's own credit and album, wherever edits left them.
func downloadedDirs(app core.App, roots []string) (map[string]bool, error) {
	var tracks []*core.Record
	if err := app.RecordQuery("tracks").AndWhere(dbx.NewExp("tracks.source != {:s}", dbx.Params{"s": localSource})).All(&tracks); err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var albumIDs []string
	for _, track := range tracks {
		if id := track.GetString("album"); !seen[id] {
			seen[id] = true
			albumIDs = append(albumIDs, id)
		}
	}
	albums := make(map[string]*core.Record, len(albumIDs))
	for start := 0; start < len(albumIDs); start += artistBatch {
		found, err := app.FindRecordsByIds("albums", albumIDs[start:min(start+artistBatch, len(albumIDs))])
		if err != nil {
			return nil, err
		}
		for _, album := range found {
			albums[album.Id] = album
		}
	}

	type place struct{ album, artist string }
	places := map[place]bool{}
	wanted := map[string]bool{}
	for _, track := range tracks {
		album := albums[track.GetString("album")]
		if album == nil {
			continue
		}
		artist := firstOf(track.GetStringSlice("artists"))
		if artist == "" {
			artist = firstOf(album.GetStringSlice("artists"))
		}
		if artist == "" {
			continue
		}
		places[place{album.Id, artist}] = true
		wanted[artist] = true
	}
	artistIDs := make([]string, 0, len(wanted))
	for id := range wanted {
		artistIDs = append(artistIDs, id)
	}
	names := make(map[string]string, len(artistIDs))
	for start := 0; start < len(artistIDs); start += artistBatch {
		artists, err := app.FindRecordsByIds("artists", artistIDs[start:min(start+artistBatch, len(artistIDs))])
		if err != nil {
			return nil, err
		}
		for _, artist := range artists {
			names[artist.Id] = artist.GetString("name")
		}
	}

	dirs := map[string]bool{}
	for p := range places {
		name, ok := names[p.artist]
		if !ok {
			continue
		}
		for _, root := range roots {
			if root != "" {
				dirs[physicalPath(playbackDir(root, name, AlbumDirectoryName(albums[p.album])))] = true
			}
		}
	}

	return dirs, nil
}

func fetchNewArtwork(ctx context.Context, app core.App, albumIDs []string) {
	seenArtists := map[string]bool{}
	for _, id := range albumIDs {
		if ctx.Err() != nil {
			return
		}
		album, err := app.FindRecordById("albums", id)
		if err != nil {
			continue
		}
		if album.GetString("cover") == "" {
			if _, err := autoAlbumArtwork(ctx, app, album); err != nil {
				app.Logger().Debug("album artwork not set", "album", id, "error", err)
			}
		}
		for _, artistID := range album.GetStringSlice("artists") {
			if seenArtists[artistID] {
				continue
			}
			seenArtists[artistID] = true
			artist, err := app.FindRecordById("artists", artistID)
			if err != nil || artist.GetString("cover") != "" || artworkMissedRecently(artist, time.Now()) {
				continue
			}
			if _, err := autoArtistArtwork(ctx, app, artist); err != nil {
				app.Logger().Debug("artist artwork not set", "artist", artistID, "error", err)
			}
		}
	}
}

func gated(gate func(write func() error) error, write func() error) error {
	if gate == nil {
		return write()
	}
	return gate(write)
}

func sameContent(a, b os.FileInfo) bool {
	return a.Mode().IsRegular() && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// The read comes first so a stalled share cannot hold edits up; the write then rechecks what is true by that time.
func importFile(ctx context.Context, app core.App, path string, gate func(write func() error) error, folders *downloadFolders, pathLocks ...func(string) func()) (string, error) {
	pathLock := noLocalPathLock
	if len(pathLocks) > 0 && pathLocks[0] != nil {
		pathLock = pathLocks[0]
	}
	abs, _ := filepath.Abs(path)
	sourceURL := "file://" + abs
	if _, err := folders.refresh(); err != nil || folders.holds(abs) {
		return "", err
	}
	media, err := readLocalMedia(ffmpeg.WithProbeGroup(ctx, rootOf(app, abs)), abs)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errNotRegularFile) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	for {
		var albumID string
		foldersMoved := false
		spelled := scanGuardSpellings(path)
		err = func() error {
			unlock := pathLock(path)
			defer unlock()
			// Path admission precedes editMu; a wait always leads to a fresh check outside editMu.
			for {
				current, statErr := os.Stat(abs)
				if errors.Is(statErr, fs.ErrNotExist) || (statErr == nil && !sameContent(current, media.seen)) {
					return nil
				}
				if statErr != nil {
					return statErr
				}
				if editMu.TryLock() {
					break
				}
				editMu.Lock()
				editMu.Unlock()
			}
			defer editMu.Unlock()
			return unlessInMotionSpellings(spelled, func() error {
				return gated(gate, func() error {
					known, err := app.FindRecordsByFilter("tracks", "origin = {:u}", "", 0, 0, dbx.Params{"u": sourceURL})
					if err != nil {
						return err
					}
					if len(known) > 0 {
						_, err = setLocalPresence(app, known, true)
						return err
					}
					if !folders.current() {
						foldersMoved = true
						return nil
					}
					albumID, err = saveLocalFile(app, abs, sourceURL, media)
					return err
				})
			})
		}()
		if !foldersMoved || err != nil {
			return albumID, err
		}
		if _, err := folders.refresh(); err != nil || folders.holds(abs) {
			return "", err
		}
	}
}

// ImportLocalPath imports a single local audio file if it's not already in the library (used by
// the filesystem watcher). It hands back the artwork fetch, nil when no album was added, so a caller
// holding path admission can release it before the remote requests.
func ImportLocalPath(ctx context.Context, app core.App, path string, gate func(write func() error) error) (fetchArtwork func(), err error) {
	if !isImportable(path) {
		return nil, nil
	}
	abs, _ := filepath.Abs(path)
	if known, err := app.FindRecordsByFilter("tracks", "origin = {:u}", "", 0, 0, dbx.Params{"u": "file://" + abs}); err == nil && len(known) > 0 {
		_, err := SetLocalFilePresence(app, path, true, gate)
		return nil, err
	}
	albumID, err := importFile(ctx, app, path, gate, newDownloadFolders(app))
	if err != nil || albumID == "" {
		return nil, err
	}
	return func() { fetchNewArtwork(ctx, app, []string{albumID}) }, nil
}

// SetLocalFilePresence records that the file behind a path appeared or went away; only the write waits on gate, which may be nil.
func SetLocalFilePresence(app core.App, path string, present bool, gate func(write func() error) error) (int, error) {
	abs, _ := filepath.Abs(path)
	changed := 0
	err := UnlessInMotion(path, func() error {
		if there, err := presenceRegularFile(abs); err != nil || there != present {
			return err
		}
		recs, err := app.FindRecordsByFilter("tracks", "origin = {:u}", "", 0, 0, dbx.Params{"u": "file://" + abs})
		if err != nil {
			return err
		}
		there, err := presenceRegularFile(abs)
		if err != nil || there != present {
			return err
		}
		return gated(gate, func() error {
			changed, err = setLocalPresence(app, recs, present)
			return err
		})
	})
	return changed, err
}

// Only the availability is written, so a title edited since the record was read is not put back.
func setLocalPresence(app core.App, recs []*core.Record, present bool) (int, error) {
	changed := 0
	var firstErr error
	for _, r := range recs {
		next := AvailabilityFile
		if !present {
			next = AvailabilityStream
			if r.GetString("source") == localSource {
				next = AvailabilityNone
			}
		}
		if r.GetString("availability") == next {
			continue
		}
		r.IgnoreUnchangedFields(true)
		r.Set("availability", next)
		if err := app.Save(r); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		changed++
	}

	return changed, firstErr
}

// localMedia is what a file says about itself, read with no lock held because a stalled share can make the read block.
type localMedia struct {
	seen                        os.FileInfo
	title, artist, album, genre string
	year                        *int
	picture                     *tag.Picture
	place                       trackPlace
	duration                    int
	unmeasured                  bool
}

var errNotRegularFile = errors.New("not a regular file")

// readLocalMedia refuses anything but a regular file, which a pipe or a device would make the open wait on.
func readLocalMedia(ctx context.Context, path string) (localMedia, error) {
	info, err := os.Stat(path)
	if err != nil {
		return localMedia{}, err
	}
	if !info.Mode().IsRegular() {
		return localMedia{}, errNotRegularFile
	}

	media := localMedia{seen: info, title: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), artist: "Unknown Artist", album: "Unknown Album"}
	if f, err := os.Open(path); err == nil {
		if m, err := tag.ReadFrom(f); err == nil {
			if v := m.Title(); v != "" {
				media.title = v
			}
			if v := m.Artist(); v != "" {
				media.artist = v
			}
			if v := m.Album(); v != "" {
				media.album = v
			}
			if y := m.Year(); y != 0 {
				media.year = &y
			}
			media.genre = strings.TrimSpace(m.Genre())
			media.picture = m.Picture()
			media.place = placeOf(m)
		}
		_ = f.Close()
	}
	d, err := ffmpeg.ProbeDuration(ctx, path)
	switch {
	case err == nil:
		media.duration = int(d)
	case errors.Is(err, ffmpeg.ErrProbesBusy), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		media.unmeasured = true
	}

	return media, nil
}

func saveLocalFile(app core.App, path, sourceURL string, media localMedia) (string, error) {
	title, artistName, albumName, genreName := media.title, media.artist, media.album, media.genre
	year, picture, place, duration := media.year, media.picture, media.place, media.duration

	names := splitArtistName(artistOnRecord(app), artistName, albumName, filepath.Base(filepath.Dir(path)))
	artistIDs := make([]string, 0, len(names))
	var artist *core.Record
	for _, name := range names {
		rec, err := getOrCreate(app, "artists", "name = {:n}", dbx.Params{"n": name}, func(r *core.Record) {
			r.Set("name", name)
		})
		if err != nil {
			return "", err
		}
		if artist == nil {
			artist = rec
		}
		artistIDs = append(artistIDs, rec.Id)
	}
	if artist == nil {
		return "", errors.New("the file names no artist")
	}
	album, err := getOrCreate(app, "albums", "name = {:n} && artists ~ {:a}", dbx.Params{"n": albumName, "a": artist.Id}, func(r *core.Record) {
		r.Set("name", albumName)
		r.Set("artists", []string{artist.Id})
		if year != nil {
			r.Set("year", *year)
		}
	})
	if err != nil {
		return "", err
	}
	creditOnAlbum(app, album, artistIDs)
	setEmbeddedCover(app, album, picture)

	genreIDs := []string{}
	if genreName != "" {
		if genre, err := getOrCreate(app, "genres", "name = {:n}", dbx.Params{"n": genreName}, func(r *core.Record) {
			r.Set("name", genreName)
		}); err == nil {
			genreIDs = append(genreIDs, genre.Id)
		}
	}

	meta := domain.TrackMetadata{
		Format:      strings.TrimPrefix(filepath.Ext(path), "."),
		Year:        year,
		TrackNumber: place.number,
		TotalTracks: place.total,
		DiscNumber:  place.disc,
		Unmeasured:  media.unmeasured,
	}
	rec, err := getOrCreate(app, "tracks", "origin = {:u}", dbx.Params{"u": sourceURL}, func(r *core.Record) {
		r.Set("title", title)
		r.Set("duration", duration)
		r.Set("origin", sourceURL)
		r.Set("source", "local")
		r.Set("availability", AvailabilityFile)
		r.Set("artists", artistIDs)
		r.Set("album", album.Id)
		r.Set("genres", genreIDs)
		r.Set("metadata", meta)
	})
	if err != nil {
		return "", err
	}

	if rec.GetString("availability") != AvailabilityFile {
		rec.IgnoreUnchangedFields(true)
		rec.Set("availability", AvailabilityFile)
		if err := app.Save(rec); err != nil {
			return "", err
		}
	}

	if err := RefreshAlbumType(app, album.Id); err != nil {
		app.Logger().Warn("album type refresh failed", "album", album.Id, "error", err)
	}
	return album.Id, nil
}

func creditOnAlbum(app core.App, album *core.Record, artistIDs []string) {
	current := album.GetStringSlice("artists")
	known := map[string]bool{}
	for _, id := range current {
		known[id] = true
	}

	added := false
	for _, id := range artistIDs {
		if known[id] {
			continue
		}
		known[id] = true
		current = append(current, id)
		added = true
	}
	if !added {
		return
	}

	album.Set("artists", current)
	_ = app.Save(album)
}

func setEmbeddedCover(app core.App, album *core.Record, picture *tag.Picture) {
	if picture == nil || len(picture.Data) == 0 || album.GetString("cover") != "" {
		return
	}
	ext := picture.Ext
	if ext == "" {
		ext = "jpg"
	}
	f, err := filesystem.NewFileFromBytes(picture.Data, "cover."+ext)
	if err != nil {
		return
	}
	album.Set("cover", f)
	_ = app.Save(album)
}
