package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
)

type AlbumTarget struct {
	AlbumID string `json:"albumId"`
	Name    string `json:"name"`
}

type TrackEdit struct {
	Title       *string       `json:"title"`
	Artists     []string      `json:"artists"`
	Album       *AlbumTarget  `json:"album"`
	TrackNumber Nullable[int] `json:"trackNumber"`
	DiscNumber  Nullable[int] `json:"discNumber"`
	Year        Nullable[int] `json:"year"`
	Genres      []string      `json:"genres"`
	// inAlbum limits the edit to tracks still in that album, for callers that chose the tracks before taking the edit lock.
	inAlbum string
}

var errTrackLeftAlbum = errors.New("the track is no longer in the album")

func EditTracks(ctx context.Context, app core.App, ids []string, edit TrackEdit) (string, []string, error) {
	albumID, removed, coverURL, err := editTracksLocked(app, ids, edit)
	if err != nil {
		return "", nil, err
	}
	// The artwork fetch is a network call: it runs after editMu is released and re-checks the album is still bare.
	if coverURL != "" {
		if album, err := app.FindRecordById("albums", albumID); err == nil && album.GetString("cover") == "" {
			setImportCover(ctx, app, album, coverURL)
		}
	}
	return albumID, removed, nil
}

func editTracksLocked(app core.App, ids []string, edit TrackEdit) (string, []string, string, error) {
	editMu.Lock()
	defer editMu.Unlock()

	tracks, err := loadRecords(app, "tracks", ids)
	if err != nil {
		return "", nil, "", err
	}
	if edit.inAlbum != "" && slices.ContainsFunc(tracks, func(t *core.Record) bool { return t.GetString("album") != edit.inAlbum }) {
		return "", nil, "", errTrackLeftAlbum
	}
	if edit.Title != nil {
		title := strings.TrimSpace(*edit.Title)
		if title == "" {
			return "", nil, "", invalidf("the title cannot be empty")
		}
		edit.Title = &title
	}
	if edit.Artists != nil {
		if edit.Artists, err = checkArtists(app, edit.Artists); err != nil {
			return "", nil, "", err
		}
	}
	for label, value := range map[string]Nullable[int]{"the track number": edit.TrackNumber, "the disc number": edit.DiscNumber, "the year": edit.Year} {
		if err := checkCount(value, label); err != nil {
			return "", nil, "", err
		}
	}
	if edit.Genres != nil {
		edit.Genres = cleanNames(edit.Genres)
	}

	var meta domain.TrackMetadata
	_ = tracks[0].UnmarshalJSONField("metadata", &meta)

	var target *core.Record
	if edit.Album != nil {
		if target, err = trackTarget(app, tracks, edit); err != nil {
			return "", nil, "", err
		}
	}
	created := target != nil && target.IsNew()

	removed, err := applyTrackEdit(app, tracks, trackChange{edit: edit, target: target})
	if err != nil {
		return "", nil, "", err
	}
	if removed == nil {
		removed = []string{}
	}
	albumID := ""
	if target != nil {
		albumID = target.Id
	}
	coverURL := ""
	if created {
		coverURL = meta.CoverArtURL
	}
	return albumID, removed, coverURL, nil
}

func trackTarget(app core.App, tracks []*core.Record, edit TrackEdit) (*core.Record, error) {
	want := edit.Album
	name := strings.TrimSpace(want.Name)
	switch {
	case want.AlbumID != "" && name != "":
		return nil, invalidf("give an album or the name of a new one, not both")
	case want.AlbumID != "":
		album, err := app.FindRecordById("albums", want.AlbumID)
		if err != nil {
			return nil, notFoundf("album", want.AlbumID)
		}
		return album, nil
	case name == "":
		return nil, invalidf("give an album or the name of a new one")
	}

	credits := edit.Artists
	if credits == nil {
		credits = tracks[0].GetStringSlice("artists")
	}
	if len(credits) == 0 {
		return nil, invalidf("the first track has no artist to credit the album to")
	}
	clashes, err := app.FindRecordsByFilter("albums", "artists ~ {:a}", "", 0, 0, dbx.Params{"a": credits[0]})
	if err != nil {
		return nil, err
	}
	for _, other := range clashes {
		if firstOf(other.GetStringSlice("artists")) == credits[0] && strings.ToLower(other.GetString("name")) == strings.ToLower(name) {
			return nil, fmt.Errorf("%w: %s", ErrNameTaken, name)
		}
	}

	collection, err := app.FindCollectionByNameOrId("albums")
	if err != nil {
		return nil, err
	}
	album := core.NewRecord(collection)
	album.Set("name", name)
	album.Set("artists", credits)
	return album, nil
}

func cleanNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

type trackChange struct {
	edit      TrackEdit
	target    *core.Record
	mergeFrom string
}

func moveTracks(app core.App, trackIDs []string, albumID, mergeFrom string) error {
	editMu.Lock()
	defer editMu.Unlock()

	tracks := make([]*core.Record, 0, len(trackIDs))
	for _, id := range trackIDs {
		track, err := app.FindRecordById("tracks", id)
		if err != nil {
			return err
		}
		if mergeFrom != "" && track.GetString("album") != mergeFrom {
			return invalidf("track %s is no longer in album %s", id, mergeFrom)
		}
		tracks = append(tracks, track)
	}

	return moveTracksLocked(app, tracks, albumID, mergeFrom)
}

func moveTracksLocked(app core.App, tracks []*core.Record, albumID, mergeFrom string) error {
	target, err := app.FindRecordById("albums", albumID)
	if err != nil {
		return err
	}
	if len(tracks) == 0 && mergeFrom == "" {
		return nil
	}

	_, err = applyTrackEdit(app, tracks, trackChange{target: target, mergeFrom: mergeFrom})
	return err
}

func applyTrackEdit(app core.App, tracks []*core.Record, ch trackChange) ([]string, error) {
	edit := ch.edit
	roots := localRoots(app)
	folders := newPlaybackFolders(app, roots)

	albums := map[string]*core.Record{}
	albumOf := func(id string) (*core.Record, error) {
		if album, ok := albums[id]; ok {
			return album, nil
		}
		album, err := app.FindRecordById("albums", id)
		if err != nil {
			return nil, err
		}
		albums[id] = album
		return album, nil
	}

	// These edits can change which file a downloaded track is played from.
	keyEdit := edit.Title != nil || edit.Artists != nil || ch.target != nil

	var moves []move
	var entries []playbackEntry
	var projections []projection
	sources := map[string]bool{}
	relocated := map[string]bool{}
	selected := make(map[string]bool, len(tracks))
	for _, track := range tracks {
		selected[track.Id] = true
	}
	// A selected track keeps its file only when it stays in its album; the rest travel with the edit.
	moving := func(t *core.Record) bool {
		return selected[t.Id] && ch.target != nil && t.GetString("album") != ch.target.Id
	}
	var leaving []string
	// Local files move with their tracks, so each one is found, and who else holds it, before anything changes.
	files := map[string]foundFile{}
	var paths []string
	for _, track := range tracks {
		if !isLocalTrack(track) || ch.target == nil || track.GetString("album") == ch.target.Id {
			continue
		}
		src, err := findLocalFile(app, track, roots, nil, false)
		if err != nil {
			return nil, err
		}
		if src.link {
			return nil, refuseAmbiguous(fmt.Errorf("%w: the file of track %s is reached through a symlink, which a move would leave dangling", errAmbiguousDownloadedFile, track.Id))
		}
		files[track.Id] = src
		if src.path != "" {
			paths = append(paths, src.path)
		}
	}
	holders, err := localOwners(app, roots, paths...)
	if err != nil {
		return nil, err
	}
	// Downloaded files are renamed or moved with their tracks; who else owns them is asked once for all.
	var remote []*core.Record
	for _, track := range tracks {
		retitled := edit.Title != nil && *edit.Title != track.GetString("title")
		reartisted := edit.Artists != nil && firstOf(edit.Artists) != firstOf(track.GetStringSlice("artists"))
		if !isLocalTrack(track) && (retitled || reartisted || (ch.target != nil && track.GetString("album") != ch.target.Id)) {
			remote = append(remote, track)
		}
	}
	sourced, err := downloadedFilesForMove(app, remote, roots)
	if err != nil {
		return nil, err
	}
	downloads := make(map[string]moveSource, len(remote))
	for i, track := range remote {
		downloads[track.Id] = sourced[i]
	}
	for _, track := range tracks {
		current := track.GetString("album")
		relocate := ch.target != nil && current != ch.target.Id
		if relocate {
			relocated[track.Id] = true
			sources[current] = true
		}

		title := track.GetString("title")
		if edit.Title != nil {
			title = *edit.Title
		}
		retitled := title != track.GetString("title")
		reartisted := edit.Artists != nil && firstOf(edit.Artists) != firstOf(track.GetStringSlice("artists"))

		// Look the file up before the record changes: it is found by where the track is now.
		local := isLocalTrack(track)
		var src foundFile
		var err error
		switch {
		case local && relocate:
			src = files[track.Id]
			for _, owner := range holders[src.path] {
				if !selected[owner.Id] {
					return nil, refuseAmbiguous(fmt.Errorf("%w: track %s shares the file of track %s, which is not part of the edit", errAmbiguousDownloadedFile, owner.Id, track.Id))
				}
			}
		case !local && (relocate || retitled || reartisted):
			if got := downloads[track.Id]; errors.Is(got.err, errAmbiguousDownloadedFile) {
				return nil, refuseAmbiguous(got.err)
			} else if got.err != nil {
				return nil, got.err
			} else {
				src = got.file
			}
		}

		var album *core.Record
		if src.path != "" || (keyEdit && !local) {
			if album, err = albumOf(current); err != nil {
				return nil, err
			}
		}
		entry := playbackEntry{ref: track.Id}
		if keyEdit && !local {
			entry.keys = playbackKeys(app, roots, track, album, track.GetString("title"))
			found, _ := lookupLocalFile(app, track, roots, nil, false)
			entry.file = found != ""
			if src.path != "" {
				if err := sharedKeyError(folders, track, album); errors.Is(err, errAmbiguousDownloadedFile) {
					return nil, refuseAmbiguous(err)
				} else if err != nil {
					return nil, err
				}
			}
		}

		if edit.Title != nil {
			track.Set("title", title)
		}
		if edit.Artists != nil {
			track.Set("artists", edit.Artists)
		}

		into := album
		if relocate {
			into = ch.target
		}
		proj := -1
		if keyEdit && !local {
			before := entry.keys
			entry.keys = playbackKeys(app, roots, track, into, title)
			entry.changed = !slices.Equal(before, entry.keys)
			entries = append(entries, entry)
			if entry.changed {
				projections = append(projections, projection{track: track, artist: artistName(app, track, into), dir: AlbumDirectoryName(into), title: title, own: src.path})
				proj = len(projections) - 1
			}
		}

		if src.path == "" {
			continue
		}
		base := filepath.Base(src.path)
		var dst string
		if local {
			dst = filepath.Join(playbackDir(src.root, albumArtistName(app, into), AlbumDirectoryName(into)), base)
		} else {
			if retitled {
				base = retitledFile(base, title)
			}
			dst = filepath.Join(playbackDir(src.root, artistName(app, track, into), AlbumDirectoryName(into)), base)
		}
		if proj >= 0 {
			projections[proj].dst = dst
		}
		if dst == src.path {
			continue
		}
		if !resolvesWithin(src.root, dst) {
			return nil, invalidf("the folder for track %s resolves outside the library: %s", track.Id, filepath.Dir(dst))
		}
		// A moved local file can become what a downloaded or streamed track of its new folder plays, and stop being what a retained one plays.
		if file, ok := asPlayable(base); local && ok {
			leaving = append(leaving, src.path)
			entries = append(entries, playbackEntry{ref: track.Id, keys: []playKey{file.key(filepath.Dir(dst))}, changed: true, file: true, incoming: true})
		}
		moves = append(moves, move{from: src.path, to: dst})
	}
	if err := checkRetainedPlayers(app, roots, leaving, moving); err != nil {
		return nil, err
	}
	if err := checkForeignFiles(roots, projections, moves); err != nil {
		return nil, err
	}
	if err := checkPlaybackKeys(folders, entries); err != nil {
		return nil, err
	}

	editsFields := edit.Title != nil || edit.Artists != nil || edit.Genres != nil ||
		edit.TrackNumber.Set || edit.DiscNumber.Set || edit.Year.Set

	var removed []string
	err = commitEdit(app, moves, func(tx core.App) error {
		removed = nil
		target := ch.target
		if target != nil && target.IsNew() {
			if err := tx.Save(target); err != nil {
				return err
			}
		}

		var genres []string
		for _, name := range edit.Genres {
			genre, err := getOrCreate(tx, "genres", "name = {:n}", dbx.Params{"n": name}, func(r *core.Record) {
				r.Set("name", name)
			})
			if err != nil {
				return err
			}
			genres = append(genres, genre.Id)
		}

		for _, track := range tracks {
			if !editsFields && !relocated[track.Id] {
				continue
			}
			if relocated[track.Id] {
				track.Set("album", target.Id)
			}
			if edit.Genres != nil {
				track.Set("genres", genres)
			}
			setMetadataNumbers(track, edit)
			if err := tx.Save(track); err != nil {
				return err
			}
		}

		if ch.mergeFrom != "" {
			if err := carryRatings(tx, "album_ratings", "album", ch.mergeFrom, target.Id); err != nil {
				return err
			}
			sources[ch.mergeFrom] = true
		}
		for id := range sources {
			if id == "" {
				continue
			}
			remaining, err := tx.FindRecordsByFilter("tracks", "album = {:id}", "", 1, 0, dbx.Params{"id": id})
			if err != nil {
				return err
			}
			if len(remaining) > 0 {
				if err := RefreshAlbumType(tx, id); err != nil {
					return err
				}
				continue
			}
			source, err := tx.FindRecordById("albums", id)
			if err != nil {
				return err
			}
			if err := tx.Delete(source); err != nil {
				return err
			}
			removed = append(removed, id)
		}
		if target != nil {
			return RefreshAlbumType(tx, target.Id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	slices.Sort(removed)
	return removed, nil
}

type playbackEntry struct {
	// ref is the track the entry stands for, or the file when no track does.
	ref     string
	keys    []playKey
	changed bool
	file    bool
	// incoming marks a local file about to land in the folder; it plays by its origin, so it only clashes with remote tracks.
	incoming bool
}

func playbackKeys(app core.App, roots []string, track, album *core.Record, title string) []playKey {
	return trackKeys(roots, artistName(app, track, album), AlbumDirectoryName(album), title)
}

// sharedKeyError refuses a track another track, in a folder reaching the same place, would play the same file as.
func sharedKeyError(folders *playbackFolders, track, album *core.Record) error {
	sharer, err := keySharer(folders, track, album)
	if err != nil || sharer == nil {
		return err
	}
	return fmt.Errorf("%w: tracks %s and %s would be played from the same file", errAmbiguousDownloadedFile, track.Id, sharer.Id)
}

func keySharer(folders *playbackFolders, track, album *core.Record) (*core.Record, error) {
	keys := playbackKeys(folders.app, folders.roots, track, album, track.GetString("title"))
	albums, err := folders.albumsAt(keys)
	if err != nil {
		return nil, err
	}
	for _, other := range albums {
		members, err := folders.membersOf(other)
		if err != nil {
			return nil, err
		}
		for _, candidate := range members {
			if candidate.track.Id != track.Id && slices.ContainsFunc(candidate.keys, func(key playKey) bool { return slices.Contains(keys, key) }) {
				return candidate.track, nil
			}
		}
	}
	return nil, nil
}

// A non-local track plays whatever file its folder and title lead to, links included, so no leaving file may be one a retained track plays.
func checkRetainedPlayers(app core.App, roots, leaving []string, moving func(*core.Record) bool) error {
	if len(leaving) == 0 {
		return nil
	}
	wanted, titles := make(map[string]bool, len(leaving)), make(map[string]bool, len(leaving))
	for _, path := range leaving {
		wanted[path] = true
		if file, ok := asPlayable(filepath.Base(path)); ok {
			titles[file.title] = true
		}
	}
	// A link plays under its own name, which can differ from its target's, so those names count as titles too.
	playbackFiles(roots, func(root, path string, entry os.DirEntry) {
		if entry.Type()&fs.ModeSymlink == 0 {
			return
		}
		if file, ok := asPlayable(entry.Name()); ok {
			if target, inside := withinRoot(root, path); inside && wanted[target] {
				titles[file.title] = true
			}
		}
	})

	var rows []struct {
		ID    string `db:"id"`
		Title string `db:"title"`
	}
	if err := app.DB().Select("id", "title").From("tracks").Where(dbx.NewExp("origin NOT LIKE 'file://%'")).All(&rows); err != nil {
		return err
	}
	for _, row := range rows {
		if !titles[playTitle(row.Title)] {
			continue
		}
		track, err := app.FindRecordById("tracks", row.ID)
		if err != nil {
			return err
		}
		if moving(track) {
			continue
		}
		if found, _ := lookupLocalFile(app, track, roots, nil, false); wanted[found] {
			return refuseAmbiguous(fmt.Errorf("%w: track %s plays the file of a local track that would move away", errAmbiguousDownloadedFile, track.Id))
		}
	}

	return nil
}

// localOwners maps each given path to the local tracks whose origin leads to it, scanning the local tracks once for all of them.
func localOwners(app core.App, roots []string, paths ...string) (map[string][]*core.Record, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	wanted, bases := make(map[string]bool, len(paths)), make(map[string]bool, len(paths))
	for _, path := range paths {
		wanted[path], bases[filepath.Base(path)] = true, true
	}

	var rows []struct {
		ID     string `db:"id"`
		Origin string `db:"origin"`
	}
	if err := app.DB().Select("id", "origin").From("tracks").Where(dbx.NewExp("origin LIKE 'file://%'")).All(&rows); err != nil {
		return nil, err
	}

	owners := map[string][]*core.Record{}
	for _, row := range rows {
		stored := strings.TrimPrefix(row.Origin, "file://")
		if !bases[filepath.Base(stored)] && !isLink(stored) {
			continue
		}
		track, err := app.FindRecordById("tracks", row.ID)
		if err != nil {
			return nil, err
		}
		if owned, _ := lookupLocalFile(app, track, roots, nil, false); wanted[owned] {
			owners[owned] = append(owners[owned], track)
		}
	}
	return owners, nil
}

func refuseAmbiguous(err error) error {
	return &editError{message: err.Error(), kind: ErrInvalidEdit, cause: err}
}

// The database only drops names that cannot sanitize to a folder; the survivors are compared exactly.
func albumsInFolders(app core.App, dirs []string) ([]*core.Record, error) {
	if len(dirs) == 0 {
		return nil, nil
	}
	var candidates []*core.Record
	var err error
	if slices.Contains(dirs, "Unknown") {
		candidates, err = app.FindAllRecords("albums")
	} else {
		clauses := make([]string, len(dirs))
		params := dbx.Params{}
		for i, dir := range dirs {
			clauses[i] = fmt.Sprintf(`name LIKE {:p%d} ESCAPE '\' OR (COALESCE(videoOrigin, '') != '' AND instr({:d%d}, ' [' || id || ']') > 0)`, i, i)
			params[fmt.Sprintf("p%d", i)] = folderPattern(dir)
			params[fmt.Sprintf("d%d", i)] = dir
		}
		candidates, err = app.FindAllRecords("albums", dbx.NewExp(strings.Join(clauses, " OR "), params))
	}
	if err != nil {
		return nil, err
	}
	in := candidates[:0]
	for _, album := range candidates {
		if slices.Contains(dirs, AlbumDirectoryName(album)) {
			in = append(in, album)
		}
	}
	return in, nil
}

func folderPattern(dir string) string {
	var pattern strings.Builder
	pattern.WriteByte('%')
	for _, r := range dir {
		switch r {
		case '_', ' ':
			pattern.WriteByte('%')
		case '%', '\\':
			pattern.WriteByte('\\')
			pattern.WriteRune(r)
		default:
			pattern.WriteRune(r)
		}
	}
	pattern.WriteByte('%')

	return pattern.String()
}

// The roots are scanned once, on first use, for every artist and album folder name that leads to the same place.
type playbackFolders struct {
	app     core.App
	roots   []string
	artists map[string][]string
	albums  map[string][]string
	members map[string][]member
}

type member struct {
	track *core.Record
	keys  []playKey
}

func newPlaybackFolders(app core.App, roots []string) *playbackFolders {
	return &playbackFolders{app: app, roots: roots}
}

// A batch asks about the same album once per track, and no record has changed yet.
func (p *playbackFolders) membersOf(album *core.Record) ([]member, error) {
	if known, ok := p.members[album.Id]; ok {
		return known, nil
	}
	tracks, err := p.app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": album.Id})
	if err != nil {
		return nil, err
	}
	var listed []member
	for _, track := range tracks {
		if !isLocalTrack(track) {
			listed = append(listed, member{track, playbackKeys(p.app, p.roots, track, album, track.GetString("title"))})
		}
	}
	if p.members == nil {
		p.members = map[string][]member{}
	}
	p.members[album.Id] = listed
	return listed, nil
}

func (p *playbackFolders) albumsAt(keys []playKey) ([]*core.Record, error) {
	p.scan()
	var names []string
	for _, key := range keys {
		for _, name := range append([]string{filepath.Base(key.dir)}, p.albums[key.dir]...) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}

	return albumsInFolders(p.app, names)
}

func (p *playbackFolders) artistsAt(dir string) ([]*core.Record, error) {
	p.scan()
	names := []string{dir}
	for _, root := range p.roots {
		if root == "" {
			continue
		}
		for _, name := range p.artists[physicalPath(filepath.Join(root, dir))] {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	artists, err := p.app.FindAllRecords("artists")
	if err != nil {
		return nil, err
	}
	at := artists[:0]
	for _, artist := range artists {
		if slices.Contains(names, sanitizeFilename(artist.GetString("name"))) {
			at = append(at, artist)
		}
	}

	return at, nil
}

func (p *playbackFolders) scan() {
	if p.albums != nil {
		return
	}
	p.artists, p.albums = map[string][]string{}, map[string][]string{}
	note := func(known map[string][]string, folder, name string) {
		if !slices.Contains(known[folder], name) {
			known[folder] = append(known[folder], name)
		}
	}
	for _, root := range p.roots {
		artists, err := os.ReadDir(root)
		if root == "" || err != nil {
			continue
		}
		physical := physicalPath(root)
		for _, artist := range artists {
			artistPath, artistFolder, ok := folderOf(root, physical, artist)
			if !ok {
				continue
			}
			note(p.artists, artistFolder, artist.Name())
			albums, err := os.ReadDir(artistPath)
			if err != nil {
				continue
			}
			for _, album := range albums {
				if _, folder, ok := folderOf(artistPath, artistFolder, album); ok {
					note(p.albums, folder, album.Name())
				}
			}
		}
	}
}

// playbackFiles visits the files playback looks at, root/artist/album/file, through any symlinked folder on the way.
func playbackFiles(roots []string, visit func(root, path string, entry os.DirEntry)) {
	for _, root := range roots {
		artists, err := os.ReadDir(root)
		if root == "" || err != nil {
			continue
		}
		physical := physicalPath(root)
		for _, artist := range artists {
			artistPath, artistFolder, ok := folderOf(root, physical, artist)
			if !ok {
				continue
			}
			albums, err := os.ReadDir(artistPath)
			if err != nil {
				continue
			}
			for _, album := range albums {
				albumPath, _, ok := folderOf(artistPath, artistFolder, album)
				if !ok {
					continue
				}
				files, err := os.ReadDir(albumPath)
				if err != nil {
					continue
				}
				for _, file := range files {
					visit(root, filepath.Join(albumPath, file.Name()), file)
				}
			}
		}
	}
}

// Only a symlink needs resolving: a real folder lies where its parent does.
func folderOf(dir, physical string, entry os.DirEntry) (path, folder string, ok bool) {
	path = filepath.Join(dir, entry.Name())
	switch {
	case entry.IsDir():
		return path, filepath.Join(physical, entry.Name()), true
	case entry.Type()&fs.ModeSymlink != 0:
		return path, physicalPath(path), true
	}
	return "", "", false
}

type projection struct {
	track              *core.Record
	artist, dir, title string
	own, dst           string
}

// A track plays from whatever file its folder and title match, so no file but its own may match after an edit.
func checkForeignFiles(roots []string, projections []projection, moves []move) error {
	leaving := make(map[string]bool, len(moves))
	for _, m := range moves {
		leaving[m.from] = true
	}
	for _, p := range projections {
		clash, err := foreignFile(roots, p, leaving)
		if err != nil {
			return err
		}
		if clash != "" {
			return refuseAmbiguous(fmt.Errorf("%w: track %s would be played from %s", errAmbiguousDownloadedFile, p.track.Id, clash))
		}
	}

	return nil
}

func foreignFile(roots []string, p projection, leaving map[string]bool) (string, error) {
	want := playTitle(p.title)
	for _, root := range roots {
		dir := playbackDir(root, p.artist, p.dir)
		files, err := playableFiles(dir, func(f playable) bool { return f.matches(want) })
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("inspect %s: %w", dir, err)
		}
		for _, file := range files {
			if !file.matches(want) {
				continue
			}
			path, ok := withinRoot(root, filepath.Join(dir, file.name))
			if !ok || path == p.own || leaving[path] || (p.dst != "" && sameFile(path, p.dst)) {
				continue
			}
			return path, nil
		}
	}

	return "", nil
}

func checkPlaybackKeys(folders *playbackFolders, edited []playbackEntry) error {
	if len(edited) == 0 {
		return nil
	}

	byKey := map[playKey][]playbackEntry{}
	editedIDs := make(map[string]bool, len(edited))
	for _, e := range edited {
		editedIDs[e.ref] = true
		for _, key := range e.keys {
			byKey[key] = append(byKey[key], e)
		}
	}
	keys := make([]playKey, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	albums, err := folders.albumsAt(keys)
	if err != nil {
		return err
	}
	for _, album := range albums {
		others, err := folders.app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": album.Id})
		if err != nil {
			return err
		}
		for _, other := range others {
			if editedIDs[other.Id] || isLocalTrack(other) {
				continue
			}
			found, _ := lookupLocalFile(folders.app, other, folders.roots, nil, false)
			sibling := playbackEntry{ref: other.Id, keys: playbackKeys(folders.app, folders.roots, other, album, other.GetString("title")), file: found != ""}
			for _, key := range sibling.keys {
				byKey[key] = append(byKey[key], sibling)
			}
		}
	}

	for _, group := range byKey {
		if len(group) < 2 {
			continue
		}
		var changed, file, remote bool
		for _, e := range group {
			changed = changed || e.changed
			file = file || e.file
			remote = remote || !e.incoming
		}
		if remote && changed && file {
			return refuseAmbiguous(fmt.Errorf("%w: %s and %s would be played from the same file", errAmbiguousDownloadedFile, group[0].ref, group[1].ref))
		}
	}

	return nil
}

func retitledFile(base, title string) string {
	ext := filepath.Ext(base)
	number, _, ok := strings.Cut(strings.TrimSuffix(base, ext), " - ")
	if !ok {
		return playTitle(title) + ext
	}
	return number + " - " + playTitle(title) + ext
}

// A symlinked artist or album folder must not carry a move out of the library.
func resolvesWithin(root, dst string) bool {
	_, ok := withinRoot(root, filepath.Dir(dst))
	return ok
}

func setMetadataNumbers(track *core.Record, edit TrackEdit) {
	if !edit.TrackNumber.Set && !edit.DiscNumber.Set && !edit.Year.Set {
		return
	}

	meta := map[string]any{}
	_ = track.UnmarshalJSONField("metadata", &meta)
	if meta == nil {
		meta = map[string]any{}
	}
	for key, n := range map[string]Nullable[int]{"trackNumber": edit.TrackNumber, "discNumber": edit.DiscNumber, "year": edit.Year} {
		switch {
		case !n.Set:
		case n.Value == nil:
			delete(meta, key)
		default:
			meta[key] = *n.Value
		}
	}
	track.Set("metadata", meta)
}
