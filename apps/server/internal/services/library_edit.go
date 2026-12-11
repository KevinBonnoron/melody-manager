package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
)

var ErrInvalidEdit = errors.New("invalid edit")

var ErrNotFound = errors.New("record not found")

type editError struct {
	message string
	kind    error
	cause   error
}

func (e *editError) Error() string        { return e.message }
func (e *editError) Is(target error) bool { return target == e.kind }
func (e *editError) Unwrap() error        { return e.cause }

func invalidf(format string, args ...any) error {
	return &editError{message: fmt.Sprintf(format, args...), kind: ErrInvalidEdit}
}

func notFoundf(kind, id string) error {
	return &editError{message: fmt.Sprintf("%s %s not found", kind, id), kind: ErrNotFound}
}

const (
	ConflictArtistExists = "artist_exists"
	ConflictAlbumExists  = "album_exists"
)

type ConflictError struct {
	Code    string
	ID      string
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

type Nullable[T any] struct {
	Set   bool
	Value *T
}

func (n *Nullable[T]) UnmarshalJSON(data []byte) error {
	n.Set = true
	if string(data) == "null" {
		n.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	n.Value = &v
	return nil
}

func SetTo[T any](v T) Nullable[T] { return Nullable[T]{Set: true, Value: &v} }
func Clear[T any]() Nullable[T]    { return Nullable[T]{Set: true} }

type AlbumEdit struct {
	Name    *string       `json:"name"`
	Artists []string      `json:"artists"`
	Year    Nullable[int] `json:"year"`
	// "" hands the type back to the automatic classification.
	Type *string `json:"type"`
}

// editMu serializes library edits: each plans disk moves from the current state.
var editMu sync.Mutex

// folderMoves counts the edits that moved folders, so what was learnt of the folders before them can be told to be stale.
var folderMoves atomic.Uint64

// Replaceable so a test can publish right before the paths are reserved.
var beforeMoveHold = func() {}

// The plan is made again once its paths are held: a writer that finished in between changed what the edit must do.
func commitPlannedEdit(app core.App, plan func() ([]move, error), change func(tx core.App) error) error {
	moves, err := plan()
	if err != nil {
		return err
	}
	changed, err := commitEditOnce(app, moves, plan, change)
	if changed {
		return ErrEditBusy
	}
	return err
}

func commitEditOnce(app core.App, moves []move, plan func() ([]move, error), change func(tx core.App) error) (bool, error) {
	moves = dedupeMoves(moves)

	beforeMoveHold()
	release, err := holdMoves(moves)
	if err != nil {
		return false, err
	}
	defer release()
	replanned, err := plan()
	if err != nil {
		return false, err
	}
	if !sameMoves(moves, dedupeMoves(replanned)) {
		return true, nil
	}
	if err := checkDestinations(moves); err != nil {
		return false, err
	}
	if err := checkLinks(moves); err != nil {
		return false, err
	}
	if len(moves) > 0 {
		defer folderMoves.Add(1)
	}
	sources := resolvedSources(moves)
	linked, err := linkedOrigins(app, moves)
	if err != nil {
		return false, err
	}
	if links := relinkLocations(linked); len(links) > 0 {
		releaseLinks, held := hold(links, false)
		if !held {
			return false, ErrEditBusy
		}
		defer releaseLinks()
	}
	if err := applyMoves(moves); err != nil {
		pruneEmptyDirs(app, moves, false)
		return false, err
	}

	var relinks []relinked
	if err := app.RunInTransaction(func(tx core.App) error {
		// The origins go last: change saves tracks loaded before the moves, and that must not undo the rewrite.
		if err := change(tx); err != nil {
			return err
		}
		if err := rewriteOrigins(tx, moves, sources); err != nil {
			return err
		}
		var err error
		relinks, err = applyOriginRewrites(tx, linked)
		return err
	}); err != nil {
		err = errors.Join(err, restoreLinks(relinks), undoMoves(moves))
		pruneEmptyDirs(app, moves, false)
		return false, err
	}

	pruneEmptyDirs(app, moves, true)
	return false, nil
}

func sameMoves(a, b []move) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(m move) string { return m.from + "\x00" + m.to }
	slices.SortFunc(a, func(x, y move) int { return strings.Compare(key(x), key(y)) })
	slices.SortFunc(b, func(x, y move) int { return strings.Compare(key(x), key(y)) })
	return slices.Equal(a, b)
}

func pruneEmptyDirs(app core.App, moves []move, fromSource bool) {
	for _, m := range moves {
		path := m.to
		if fromSource {
			path = m.from
		}
		if root := rootOf(app, path); root != "" {
			pruneEmpty(filepath.Dir(path), root)
		}
	}
}

// The source is resolved before the move, while there is still a path to resolve.
func resolvedSources(moves []move) []string {
	resolved := make([]string, len(moves))
	for i, m := range moves {
		resolved[i] = physicalPath(m.from)
	}

	return resolved
}

func rewriteOrigins(app core.App, moves []move, resolved []string) error {
	for i, m := range moves {
		for _, spelled := range originSpellings(app, m, resolved[i]) {
			if err := rewriteOrigin(app, spelled.from, spelled.to); err != nil {
				return err
			}
		}
	}

	return nil
}

type originRewrite struct {
	id, origin, respelled, forwardOrigin string
	relink, forward                      *relink
}

type relink struct{ link, target string }

// A local track can reach a moved file through a symlink to the file or to its folder, kept outside the move; its origin follows the file.
func linkedOrigins(app core.App, moves []move) ([]originRewrite, error) {
	if len(moves) == 0 {
		return nil, nil
	}
	var rows []struct {
		ID     string `db:"id"`
		Origin string `db:"origin"`
	}
	if err := app.DB().Select("id", "origin").From("tracks").Where(dbx.NewExp("origin LIKE 'file://%'")).All(&rows); err != nil {
		return nil, err
	}

	type source struct {
		from      string
		spellings []spelling
	}
	sources := make([]source, len(moves))
	for i, m := range moves {
		from := physicalPath(m.from)
		sources[i] = source{from: from, spellings: originSpellings(app, m, from)}
	}

	roots := localRoots(app)
	movedTo := func(path string) (string, bool) {
		for i, s := range sources {
			if rel, err := filepath.Rel(s.from, path); err == nil && pathUnder(s.from, path) {
				return filepath.Join(canonicalTo(app, absPath(moves[i].to)), rel), true
			}
		}
		return "", false
	}
	// The chain's first link that stays put and points into what moves is led to the file's new place.
	movedHop := errors.New("moved symlink hop")
	relinkOf := func(origin string) *relink {
		var found *relink
		_, _ = walkPath(origin, func(step pathStep) {
			if found != nil || !step.link || slices.ContainsFunc(sources, func(s source) bool { return pathUnder(s.from, step.location) }) {
				return
			}
			text, err := os.Readlink(step.location)
			if err != nil {
				return
			}
			target := text
			if !filepath.IsAbs(target) {
				target = filepath.Dir(step.location) + string(filepath.Separator) + target
			}
			hop := ""
			remaining, walkErr := walkPathWith(target, func(path string) (pathEntry, bool, error) {
				entry, missing, err := lstatEntry(path)
				if err == nil && !missing && entry.link && slices.ContainsFunc(sources, func(s source) bool { return pathUnder(s.from, path) }) {
					hop = path
					return pathEntry{}, false, movedHop
				}
				return entry, missing, err
			}, nil, false)
			if errors.Is(walkErr, movedHop) {
				if to, ok := movedTo(hop); ok {
					found = &relink{link: step.location, target: to + strings.TrimPrefix(remaining, hop)}
				}
				return
			}
			if walkErr == nil {
				if to, ok := movedTo(immediateTarget(step.location, text)); ok {
					found = &relink{link: step.location, target: to}
				}
			}
		})
		return found
	}
	// A name that goes through a folder link above the move can name the new place through the same link.
	respellOf := func(origin string) string {
		dst, ok := movedTo(filepath.Join(physicalPath(filepath.Dir(origin)), filepath.Base(origin)))
		if !ok {
			return ""
		}
		for end := len(origin) - 1; end > 0; end-- {
			if origin[end] != filepath.Separator {
				continue
			}
			ahead := physicalPath(origin[:end])
			if slices.ContainsFunc(sources, func(s source) bool { return pathUnder(s.from, ahead) }) || !pathUnder(ahead, dst) {
				continue
			}
			rel, err := filepath.Rel(ahead, dst)
			if err != nil {
				continue
			}
			spelled := filepath.Join(origin[:end], rel)
			if spelled != dst && filepath.Join(physicalPath(filepath.Dir(spelled)), filepath.Base(spelled)) == dst {
				return "file://" + spelled
			}
		}
		return ""
	}
	// The forwarding link sits where the file was, so the track that creates it takes the name a scan will give it, or the scan imports it.
	forwardOf := func(origin string) (*relink, string) {
		loc := filepath.Join(physicalPath(filepath.Dir(origin)), filepath.Base(origin))
		for i, s := range sources {
			if !pathUnder(s.from, loc) {
				continue
			}
			scanned := ""
			if root := localProviderRoot(app); root != "" && pathUnder(physicalPath(root), s.from) {
				inRoot, errRoot := filepath.Rel(physicalPath(root), s.from)
				inSource, errSource := filepath.Rel(s.from, loc)
				if errRoot == nil && errSource == nil {
					scanned = "file://" + filepath.Join(absPath(root), inRoot, inSource)
				}
			}
			return &relink{link: s.from, target: canonicalTo(app, absPath(moves[i].to))}, scanned
		}
		return nil, ""
	}
	keepOwn := func(origin string) (r originRewrite) {
		if r.relink = relinkOf(origin); r.relink == nil {
			r.respelled = respellOf(origin)
			r.forward, r.forwardOrigin = forwardOf(origin)
		}
		return r
	}
	folders := map[string]string{}
	var rewrites []originRewrite
	for _, row := range rows {
		origin := absPath(strings.TrimPrefix(row.Origin, "file://"))
		folder, ok := folders[filepath.Dir(origin)]
		if !ok {
			folder = physicalPath(filepath.Dir(origin))
			folders[filepath.Dir(origin)] = folder
		}
		target := filepath.Join(folder, filepath.Base(origin))
		if isLink(origin) {
			target = physicalPath(origin)
		}
		before := len(rewrites)
		inMovedFolder := false
		for i, s := range sources {
			if slices.ContainsFunc(s.spellings, func(x spelling) bool { return pathUnder(x.from, origin) }) {
				inMovedFolder = true
				continue
			}
			if !pathUnder(s.from, target) {
				continue
			}
			if rel, err := filepath.Rel(s.from, target); err == nil {
				rewrite := keepOwn(origin)
				rewrite.id, rewrite.origin = row.ID, "file://"+filepath.Join(canonicalTo(app, absPath(moves[i].to)), rel)
				rewrites = append(rewrites, rewrite)
			}
			break
		}
		// A link of the chain that moves leaves the stored name dangling, while the recording it led to stays where it is.
		if len(rewrites) == before && !inMovedFolder && slices.ContainsFunc(linkHops(origin), func(hop string) bool {
			return slices.ContainsFunc(sources, func(s source) bool { return pathUnder(s.from, hop) })
		}) {
			if there, _ := regularFile(target); there && slices.ContainsFunc(roots, func(root string) bool { _, ok := withinRoot(root, target); return ok }) {
				rewrite := keepOwn(origin)
				rewrite.id, rewrite.origin = row.ID, "file://"+target
				rewrites = append(rewrites, rewrite)
			}
		}
	}

	return rewrites, nil
}

func linkHops(origin string) []string {
	var hops []string
	_, _ = walkPath(origin, func(step pathStep) {
		if step.link {
			hops = append(hops, step.location)
		}
	})

	return hops
}

type relinked struct{ link, text string }

func applyOriginRewrites(app core.App, rewrites []originRewrite) (done []relinked, err error) {
	for _, r := range rewrites {
		track, err := app.FindRecordById("tracks", r.id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return done, err
		}
		origin := r.origin
		free, err := originFree(app, origin, r.id)
		if err != nil {
			return done, err
		}
		redirect := func(l *relink) error {
			before, err := retarget(l.link, l.target)
			if before != nil {
				done = append(done, *before)
			}
			return err
		}
		if !free && r.relink != nil {
			if err := redirect(r.relink); err != nil {
				return done, err
			}
			continue
		}
		if !free && r.respelled != "" {
			origin = r.respelled
			if free, err = originFree(app, origin, r.id); err != nil {
				return done, err
			}
		}
		if !free && r.forward != nil {
			if err := redirect(r.forward); err != nil {
				return done, err
			}
			if r.forwardOrigin == "" {
				continue
			}
			origin = r.forwardOrigin
			if free, err = originFree(app, origin, r.id); err != nil {
				return done, err
			}
			if !free {
				continue
			}
		}
		if !free {
			return done, invalidf("track %s cannot keep playing its file once it moves: %s is the origin of another track", r.id, strings.TrimPrefix(origin, "file://"))
		}
		track.Set("origin", origin)
		if err := app.Save(track); err != nil {
			return done, err
		}
	}

	return done, nil
}

func originFree(app core.App, origin, except string) (bool, error) {
	taken, err := app.CountRecords("tracks", dbx.NewExp("origin = {:origin} AND id != {:id}", dbx.Params{"origin": origin, "id": except}))
	return taken == 0, err
}

// The link is replaced in one step so a player never meets it missing; an absent one is created, and nil means it already leads there.
func retarget(link, target string) (*relinked, error) {
	text, err := os.Readlink(link)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil && text == target {
		return nil, nil
	}
	// The staging name is unique in the link's directory, so nothing of the user's is removed to make room for it.
	staging, err := os.CreateTemp(filepath.Dir(link), "."+filepath.Base(link)+".relink-*")
	if err != nil {
		return nil, err
	}
	temp := staging.Name()
	if err := staging.Close(); err != nil {
		return nil, errors.Join(err, os.Remove(temp))
	}
	if err := os.Remove(temp); err != nil {
		return nil, err
	}
	if err := os.Symlink(target, temp); err != nil {
		return nil, err
	}
	if err := os.Rename(temp, link); err != nil {
		return nil, errors.Join(err, os.Remove(temp))
	}

	return &relinked{link: link, text: text}, nil
}

func restoreLinks(done []relinked) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		var err error
		if done[i].text == "" {
			err = os.Remove(done[i].link)
		} else {
			_, err = retarget(done[i].link, done[i].text)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func relinkLocations(rewrites []originRewrite) []string {
	var links []string
	for _, r := range rewrites {
		for _, l := range []*relink{r.relink, r.forward} {
			if l != nil {
				links = append(links, l.link)
			}
		}
	}

	return links
}

// The last component stays as written, so a link that is itself the target is kept.
func immediateTarget(link, text string) string {
	if !filepath.IsAbs(text) {
		text = filepath.Dir(link) + string(filepath.Separator) + text
	}
	cut := strings.LastIndex(text, string(filepath.Separator))
	switch base := text[cut+1:]; base {
	case "", ".", "..":
		return physicalPath(text)
	default:
		dir := text[:cut]
		if dir == "" {
			dir = string(filepath.Separator)
		}
		return filepath.Join(physicalPath(dir), base)
	}
}

func rewriteOrigin(app core.App, fromPath, toPath string) error {
	from := "file://" + fromPath
	prefix := from + string(filepath.Separator)

	var tracks []*core.Record
	err := app.RecordQuery("tracks").
		AndWhere(dbx.NewExp("origin = {:exact} OR substr(origin, 1, {:n}) = {:prefix}", dbx.Params{
			"exact":  from,
			"n":      utf8.RuneCountInString(prefix),
			"prefix": prefix,
		})).
		All(&tracks)
	if err != nil {
		return err
	}

	for _, track := range tracks {
		track.Set("origin", "file://"+toPath+strings.TrimPrefix(track.GetString("origin"), from))
		if err := app.Save(track); err != nil {
			return err
		}
	}

	return nil
}

type spelling struct{ from, to string }

// Origins are stored under the configured root or through a symlink while lookups resolve them, so every spelling is rewritten.
func originSpellings(app core.App, m move, resolvedFrom string) []spelling {
	to := canonicalTo(app, absPath(m.to))
	var spellings []spelling
	add := func(s spelling) {
		if !slices.Contains(spellings, s) {
			spellings = append(spellings, s)
		}
	}
	sources := []string{absPath(m.from), resolvedFrom}
	for _, from := range sources {
		if from == "" {
			continue
		}
		add(spelling{from: from, to: to})
		for _, root := range localRoots(app) {
			known := rootSpellings(root)
			for _, spelled := range known {
				fromRel, fromErr := filepath.Rel(spelled, from)
				toRel, toErr := filepath.Rel(spelled, to)
				if fromErr != nil || toErr != nil || !pathUnder(spelled, from) || !pathUnder(spelled, to) {
					continue
				}
				for _, other := range known {
					add(spelling{from: filepath.Join(other, fromRel), to: filepath.Join(other, toRel)})
				}
			}
		}
	}

	return spellings
}

func canonicalTo(app core.App, to string) string {
	for _, root := range localRoots(app) {
		for _, known := range rootSpellings(root) {
			if !pathUnder(known, to) {
				continue
			}
			rel, err := filepath.Rel(known, to)
			if err != nil {
				return to
			}
			return filepath.Join(known, canonicalRel(known, to, rel))
		}
	}
	return to
}

func canonicalRel(root, path, rel string) string {
	resolvedRoot, resolved := physicalPath(root), physicalPath(path)
	if !pathUnder(resolvedRoot, resolved) {
		return rel
	}
	if inner, err := filepath.Rel(resolvedRoot, resolved); err == nil {
		return inner
	}
	return rel
}

func dedupeMoves(moves []move) []move {
	seen := make(map[string]bool, len(moves))
	out := make([]move, 0, len(moves))
	for _, m := range moves {
		key := physicalPath(m.from)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, m)
	}

	return out
}

// Moves are deduplicated by physical source, so a source wanted in two places has to be refused first.
func checkSplitMoves(moves []move) error {
	to := make(map[string]string, len(moves))
	for _, m := range moves {
		from, dst := physicalPath(m.from), physicalPath(m.to)
		if other, ok := to[from]; ok && other != dst {
			return invalidf("the folder %s would have to move to both %s and %s", m.from, other, dst)
		}
		to[from] = dst
	}

	return nil
}

// A link keeps its text, so once the files have landed elsewhere it must still lead to the same file, or to that file's new place.
func checkLinks(moves []move) error {
	type relocation struct{ from, to string }
	var plan, entries []relocation
	for _, m := range moves {
		if m.from == m.to {
			continue
		}
		entries = append(entries, relocation{physicalPath(m.from), physicalPath(m.to)})
		if !isLink(m.from) {
			plan = append(plan, relocation{physicalPath(m.from), physicalPath(m.to)})
		}
	}
	moved := func(p string) string {
		for _, r := range plan {
			if pathUnder(r.from, p) {
				rel, _ := filepath.Rel(r.from, p)
				return filepath.Join(r.to, rel)
			}
		}
		return p
	}
	// The destination is read as it will be: entries land with the moves, and what moves away is gone.
	planned := func(p string) (pathEntry, bool, error) {
		for _, r := range entries {
			if r.to != p && pathUnder(p, r.to) {
				return pathEntry{dir: true}, false, nil
			}
		}
		for _, r := range entries {
			if pathUnder(r.to, p) {
				rel, err := filepath.Rel(r.to, p)
				if err != nil {
					return pathEntry{}, false, err
				}
				return lstatEntry(filepath.Join(r.from, rel))
			}
		}
		for _, r := range entries {
			if pathUnder(r.from, p) {
				return pathEntry{}, true, nil
			}
		}
		return lstatEntry(p)
	}

	for _, m := range moves {
		if m.from == m.to {
			continue
		}
		src := filepath.Join(physicalPath(filepath.Dir(m.from)), filepath.Base(m.from))
		err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.Type()&fs.ModeSymlink == 0 {
				return nil
			}
			target, err := os.Readlink(path)
			if err != nil {
				return nil
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				return nil
			}
			// An absolute link keeps its text, so no component it traverses, links included, may lead into a place that moves.
			if filepath.IsAbs(target) {
				var refused error
				_, _ = walkPath(target, func(step pathStep) {
					if reached := step.location; refused == nil && moved(reached) != reached {
						refused = invalidf("the link %s leads through %s, which is moving to %s while the link keeps its text", path, reached, moved(reached))
					}
				})
				return refused
			}
			// The text is followed link by link, so a `..` after a link applies to where that link leads.
			before := physicalPath(filepath.Dir(path) + string(filepath.Separator) + target)
			dst := filepath.Join(physicalPath(m.to), rel)
			after, err := walkPathWith(filepath.Dir(dst)+string(filepath.Separator)+target, planned, nil, true)
			if err != nil {
				return invalidf("the link %s cannot be followed once its folder moved to %s: %v", path, m.to, err)
			}
			if want := moved(before); after != want {
				return invalidf("the link %s would stop leading to %s once its folder moved to %s", path, want, m.to)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func escapesRoot(album *core.Record, root string, m move) error {
	if m.from == m.to {
		return nil
	}
	dir, err := dirState(m.from)
	if err != nil {
		return err
	}
	if dir && !(resolvesWithin(root, m.from) && resolvesWithin(root, m.to)) {
		return invalidf("the folder of album %s would cross the library boundary: %s to %s", album.Id, m.from, m.to)
	}

	return nil
}

func renamedPlayback(app core.App, roots []string, album *core.Record, newDir string) ([]projection, []playbackEntry, error) {
	tracks, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": album.Id})
	if err != nil {
		return nil, nil, err
	}

	var projections []projection
	var entries []playbackEntry
	for _, track := range tracks {
		if isLocalTrack(track) {
			continue
		}
		found, _ := lookupLocalFile(app, track, roots, nil, false)
		artist, title := artistName(app, track, album), track.GetString("title")
		projections = append(projections, projection{track: track, artist: artist, dir: newDir, title: title, own: found})
		entries = append(entries, playbackEntry{ref: track.Id, keys: trackKeys(roots, artist, newDir, title), changed: true, file: found != ""})
	}

	return projections, entries, nil
}

func loadRecords(app core.App, collection string, ids []string) ([]*core.Record, error) {
	if len(ids) == 0 {
		return nil, invalidf("nothing to edit")
	}

	seen := make(map[string]bool, len(ids))
	records := make([]*core.Record, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		record, err := app.FindRecordById(collection, id)
		if err != nil {
			return nil, notFoundf(strings.TrimSuffix(collection, "s"), id)
		}
		records = append(records, record)
	}

	return records, nil
}

func checkArtists(app core.App, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, invalidf("at least one artist is required")
	}

	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := app.FindRecordById("artists", id); err != nil {
			return nil, notFoundf("artist", id)
		}
		out = append(out, id)
	}

	return out, nil
}

func checkAlbumType(kind string) error {
	switch kind {
	case "", domain.AlbumSingle, domain.AlbumEP, domain.AlbumFull, domain.AlbumMix:
		return nil
	}
	return invalidf("unknown album type %q", kind)
}

func checkCount(n Nullable[int], what string) error {
	if n.Value != nil && *n.Value < 0 {
		return invalidf("%s cannot be negative", what)
	}
	return nil
}

func firstOf(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func setAlbumType(album *core.Record, kind string) {
	if kind == "" {
		album.Set("typeLocked", false)
		return
	}
	album.Set("type", kind)
	album.Set("typeLocked", true)
}

func EditAlbums(app core.App, ids []string, edit AlbumEdit) error {
	editMu.Lock()
	defer editMu.Unlock()

	albums, err := loadRecords(app, "albums", ids)
	if err != nil {
		return err
	}
	if edit.Name != nil {
		name := strings.TrimSpace(*edit.Name)
		if name == "" {
			return invalidf("the name cannot be empty")
		}
		edit.Name = &name
	}
	if edit.Artists != nil {
		if edit.Artists, err = checkArtists(app, edit.Artists); err != nil {
			return err
		}
	}
	if edit.Type != nil {
		if err := checkAlbumType(*edit.Type); err != nil {
			return err
		}
	}
	if err := checkCount(edit.Year, "the year"); err != nil {
		return err
	}

	type final struct {
		album     *core.Record
		name      string
		artist    string
		oldArtist string
		changed   bool
	}
	finals := make([]final, len(albums))
	inEdit := make(map[string]bool, len(albums))
	for i, album := range albums {
		f := final{album: album, name: album.GetString("name"), artist: firstOf(album.GetStringSlice("artists"))}
		f.oldArtist = f.artist
		if edit.Name != nil {
			f.name = *edit.Name
		}
		if edit.Artists != nil {
			f.artist = edit.Artists[0]
		}
		f.changed = f.name != album.GetString("name") || f.artist != f.oldArtist
		finals[i] = f
		inEdit[album.Id] = true
	}

	type identity struct{ key, artist string }
	groups := map[identity][]*core.Record{}
	shown := map[identity]string{}
	var order []identity
	changed := map[string]bool{}
	for _, f := range finals {
		id := identity{albumNameKey(f.name), f.artist}
		if _, seen := groups[id]; !seen {
			order = append(order, id)
			shown[id] = f.name
		}
		groups[id] = append(groups[id], f.album)
		changed[f.album.Id] = f.changed
	}
	for _, id := range order {
		group := groups[id]
		if !slices.ContainsFunc(group, func(a *core.Record) bool { return changed[a.Id] }) {
			continue
		}
		held, err := albumHolder(app, shown[id], id.artist, func(a *core.Record) bool { return inEdit[a.Id] })
		if err != nil {
			return err
		}
		if held != nil || len(group) > 1 {
			return albumConflict(identityOwner(held, group, changed), shown[id])
		}
	}

	var change func(tx core.App) error
	plan := func() (moves []move, err error) {
		err = func() error {
			roots := localRoots(app)
			folders := newPlaybackFolders(app, roots)
			localRoot := localProviderRoot(app)
			var entries []playbackEntry
			var projections []projection
			incoming := map[move]incomingRequest{}
			noteIncoming := func(root string, m move, owned map[string]bool) {
				request := incoming[m]
				request.root, request.move = root, m
				if request.owned == nil {
					request.owned = map[string]bool{}
				}
				for path := range owned {
					request.owned[path] = true
				}
				incoming[m] = request
				moves = append(moves, m)
			}
			retitled := map[string]bool{}
			for _, f := range finals {
				if !f.changed {
					continue
				}
				oldDir, newDir := AlbumDirectoryName(f.album), albumDirectoryName(f.album, f.name)

				own, err := ownedDownloads(folders, f.album)
				if err != nil {
					return err
				}
				oldArtist := albumArtistName(app, f.album)
				if localRoot != "" {
					m := dirMove(localRoot, oldArtist, oldDir, artistNameByID(app, f.artist), newDir)
					if err := escapesRoot(f.album, localRoot, m); err != nil {
						return err
					}
					if newDir == oldDir {
						if err := checkCreditedDownloads(folders, f.album, m); err != nil {
							return err
						}
					}
					noteIncoming(localRoot, m, own)
				}

				// Downloads are looked for under their track's credit, which an album edit leaves alone: only a rename moves them.
				if f.name != f.album.GetString("name") {
					if newDir != oldDir {
						retitled[f.album.Id] = true
						renamed, moved, err := renamedPlayback(app, roots, f.album, newDir)
						if err != nil {
							return err
						}
						projections = append(projections, renamed...)
						entries = append(entries, moved...)
					}
					names, err := downloadedArtistNames(folders, f.album)
					if err != nil {
						return err
					}
					owned := slices.Contains(names, oldArtist)
					if !owned {
						names = append(names, oldArtist)
					}
					for _, root := range roots {
						for _, name := range names {
							m := dirMove(root, name, oldDir, name, newDir)
							if err := escapesRoot(f.album, root, m); err != nil {
								return err
							}
							if isDir(m.from) {
								if sharer, err := downloadFolderSharer(folders, f.album, m.from, inEdit); err != nil {
									return err
								} else if sharer != "" {
									return invalidf("the downloads of album %s share a folder with album %s, which a rename would move too", f.album.Id, sharer)
								}
							}
							// With no download credited to the album artist, the local move already carries that folder.
							if !owned && name == oldArtist && slices.ContainsFunc(moves, func(x move) bool { return x.from == m.from }) {
								continue
							}
							noteIncoming(root, m, own)
						}
					}
				}
			}
			if moves, err = planned(moves); err != nil {
				return err
			}
			var requests []incomingRequest
			seenRequests := map[move]bool{}
			for _, m := range moves {
				if !seenRequests[m] {
					seenRequests[m] = true
					requests = append(requests, incoming[m])
				}
			}
			incomingFiles, err := incomingEntries(requests)
			if err != nil {
				return err
			}
			entries = append(entries, incomingFiles...)
			if err := checkRetainedAgainstMoves(app, roots, moves, func(t *core.Record) bool { return retitled[t.GetString("album")] }); err != nil {
				return err
			}
			if err := checkSplitMoves(moves); err != nil {
				return err
			}
			if err := checkForeignFiles(roots, projections, moves); err != nil {
				return err
			}
			if err := checkPlaybackKeys(folders, entries); err != nil {
				return err
			}
			return nil
		}()
		return moves, err
	}
	change = func(tx core.App) error {
		for _, f := range finals {
			album := f.album
			if edit.Name != nil {
				album.Set("name", f.name)
			}
			if edit.Artists != nil {
				album.Set("artists", edit.Artists)
			}
			if edit.Year.Set {
				if edit.Year.Value == nil {
					album.Set("year", 0)
				} else {
					album.Set("year", *edit.Year.Value)
				}
			}
			if edit.Type != nil {
				setAlbumType(album, *edit.Type)
			}
			if err := tx.Save(album); err != nil {
				return err
			}
			if edit.Type != nil && *edit.Type == "" {
				if err := RefreshAlbumType(tx, album.Id); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return commitPlannedEdit(app, plan, change)
}

func albumConflict(id, name string) error {
	return &ConflictError{Code: ConflictAlbumExists, ID: id, Message: fmt.Sprintf("an album named %q by that artist already exists", name)}
}

// Whoever already holds an identity owns it: an album outside the edit, then one the edit leaves as it is, then the lowest id.
func identityOwner(held *core.Record, group []*core.Record, changed map[string]bool) string {
	if held != nil {
		return held.Id
	}
	owner := ""
	for _, album := range group {
		if !changed[album.Id] && (owner == "" || album.Id < owner) {
			owner = album.Id
		}
	}
	if owner != "" {
		return owner
	}
	return slices.MinFunc(group, func(a, b *core.Record) int { return strings.Compare(a.Id, b.Id) }).Id
}

// Downloads are looked for under their own credit, so an artist-only edit must not carry them along with the album folder.
func checkCreditedDownloads(folders *playbackFolders, album *core.Record, m move) error {
	if m.from == m.to || !isDir(m.from) {
		return nil
	}
	folder := physicalPath(m.from)
	albums, err := folders.albumsAt([]playKey{{dir: folder}})
	if err != nil {
		return err
	}
	for _, other := range albums {
		tracks, err := folders.app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": other.Id})
		if err != nil {
			return err
		}
		for _, track := range tracks {
			if isLocalTrack(track) {
				continue
			}
			if found, _ := lookupLocalFile(folders.app, track, folders.roots, nil, false); found != "" && pathUnder(folder, found) {
				return invalidf("the folder of album %s holds the download of track %s, which an artist change would move out of its credit's folder", album.Id, track.Id)
			}
		}
	}

	return nil
}

// A retained track may play what the moves carry off through a link or alias of another folder.
func checkRetainedAgainstMoves(app core.App, roots []string, moves []move, carried func(*core.Record) bool) error {
	var sources []string
	for _, m := range moves {
		if m.from != m.to {
			sources = append(sources, resolvedDestination(m.from))
		}
	}

	return checkRetainedPlayers(app, roots, sources, carried)
}

// Another artist's downloads are found by this folder name, so moving the folder would leave them unfindable.
func checkSharedSourceFolder(folders *playbackFolders, from *core.Record) error {
	dir := sanitizeFilename(from.GetString("name"))
	artists, err := folders.artistsAt(dir)
	if err != nil {
		return err
	}
	others := map[string]bool{}
	var credits []string
	params := dbx.Params{}
	for _, artist := range artists {
		if artist.Id == from.Id {
			continue
		}
		param := fmt.Sprintf("a%d", len(credits))
		others[artist.Id] = true
		credits = append(credits, "artists ~ {:"+param+"}")
		params[param] = artist.Id
	}
	if len(credits) == 0 {
		return nil
	}
	tracks, err := folders.app.FindRecordsByFilter("tracks", strings.Join(credits, " || "), "", 0, 0, params)
	if err != nil {
		return err
	}

	var inside []string
	for _, root := range folders.roots {
		inside = append(inside, physicalPath(filepath.Join(root, dir)))
	}
	for _, track := range tracks {
		if isLocalTrack(track) || !others[firstOf(track.GetStringSlice("artists"))] {
			continue
		}
		found, _ := lookupLocalFile(folders.app, track, folders.roots, nil, false)
		if found != "" && slices.ContainsFunc(inside, func(folder string) bool { return pathUnder(folder, found) }) {
			return invalidf("the folder %s also holds the download of track %s by another artist, which moving the folder would carry along", dir, track.Id)
		}
	}

	return nil
}

func downloadFolderSharer(folders *playbackFolders, album *core.Record, from string, inEdit map[string]bool) (string, error) {
	folder := physicalPath(from)
	others, err := folders.albumsAt([]playKey{{dir: folder}})
	if err != nil {
		return "", err
	}
	for _, other := range others {
		if other.Id == album.Id || inEdit[other.Id] {
			continue
		}
		names, err := downloadedArtistNames(folders, other)
		if err != nil {
			return "", err
		}
		for _, name := range names {
			if slices.ContainsFunc(trackKeys(folders.roots, name, AlbumDirectoryName(other), ""), func(key playKey) bool { return key.dir == folder }) {
				return other.Id, nil
			}
		}
	}
	return "", nil
}

func downloadedArtistNames(folders *playbackFolders, album *core.Record) ([]string, error) {
	tracks, err := folders.app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": album.Id})
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var names []string
	for _, track := range tracks {
		if isLocalTrack(track) {
			continue
		}
		// A streamed track credited to an artist leaves nothing in that artist's folder to carry.
		found, err := lookupLocalFile(folders.app, track, folders.roots, nil, false)
		if err != nil {
			return nil, err
		}
		if found == "" {
			continue
		}
		name := artistName(folders.app, track, album)
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}

	return names, nil
}

func ownedDownloads(folders *playbackFolders, album *core.Record) (map[string]bool, error) {
	tracks, err := folders.app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": album.Id})
	if err != nil {
		return nil, err
	}

	owned := map[string]bool{}
	for _, track := range tracks {
		found, err := lookupLocalFile(folders.app, track, folders.roots, nil, false)
		if err != nil {
			return nil, err
		}
		if found != "" && !isLocalTrack(track) {
			owned[found] = true
		}
	}

	return owned, nil
}

type incomingRequest struct {
	root  string
	move  move
	owned map[string]bool
}

type projectedMove struct{ from, to string }

type incomingProjection struct{ moves []projectedMove }

func newIncomingProjection(requests []incomingRequest) incomingProjection {
	p := incomingProjection{moves: make([]projectedMove, 0, len(requests))}
	for _, request := range requests {
		m := request.move
		if m.from == m.to || !exists(m.from) {
			continue
		}
		from, to := resolvedDestination(m.from), resolvedDestination(m.to)
		if from != to {
			p.moves = append(p.moves, projectedMove{from: from, to: to})
		}
	}
	return p
}

func (p incomingProjection) destination(path string) (string, bool) {
	mapped := ""
	longest := -1
	for _, m := range p.moves {
		if len(m.to) > longest && pathUnder(m.to, path) {
			rel, err := filepath.Rel(m.to, path)
			if err == nil {
				mapped, longest = filepath.Join(m.from, rel), len(m.to)
			}
		}
	}
	return mapped, longest >= 0
}

func (p incomingProjection) hidden(path string) bool {
	return slices.ContainsFunc(p.moves, func(m projectedMove) bool { return pathUnder(m.from, path) })
}

func (p incomingProjection) inspect(path string) (pathEntry, bool, error) {
	if mapped, ok := p.destination(path); ok {
		entry, missing, err := lstatEntry(mapped)
		if err != nil || !missing {
			return entry, missing, err
		}
	}
	if !p.hidden(path) {
		entry, missing, err := lstatEntry(path)
		if err != nil || !missing {
			return entry, missing, err
		}
	}
	if slices.ContainsFunc(p.moves, func(m projectedMove) bool { return path != m.to && pathUnder(path, m.to) }) {
		return pathEntry{dir: true}, false, nil
	}
	return pathEntry{}, true, nil
}

func (p incomingProjection) regular(path string) (bool, error) {
	resolved, err := walkPathWith(path, p.inspect, nil, true)
	if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if mapped, ok := p.destination(resolved); ok {
		there, err := regularFile(mapped)
		if err != nil || there {
			return there, err
		}
	}
	if p.hidden(resolved) {
		return false, nil
	}
	return regularFile(resolved)
}

// Moves carry playable files into album folders, directly or through folder links, and can satisfy dangling links there.
func incomingEntries(requests []incomingRequest) ([]playbackEntry, error) {
	projection := newIncomingProjection(requests)
	type candidate struct {
		path, destination, albumDir string
		file                        playable
		owned                       map[string]bool
	}
	var candidates []candidate
	add := func(request incomingRequest, path, rel string) {
		file, ok := asPlayable(filepath.Base(path))
		if !ok {
			return
		}
		destination := filepath.Join(request.move.to, rel)
		albumDir := filepath.Dir(destination)
		if inRoot, err := filepath.Rel(request.root, albumDir); err == nil && inRoot != ".." && !strings.HasPrefix(inRoot, ".."+string(filepath.Separator)) && strings.Count(inRoot, string(filepath.Separator)) == 1 {
			candidates = append(candidates, candidate{path: path, destination: destination, albumDir: albumDir, file: file, owned: request.owned})
		}
	}

	roots := map[string]bool{}
	var orderedRoots []string
	for _, request := range requests {
		m := request.move
		if m.from == m.to || !exists(m.from) {
			continue
		}
		if !roots[request.root] {
			roots[request.root] = true
			orderedRoots = append(orderedRoots, request.root)
		}
		src := resolvedDestination(m.from)
		err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			// WalkDir does not enter a folder link, but playback lists what is behind it under the link's own name.
			if d.Type()&fs.ModeSymlink != 0 {
				if info, err := os.Stat(path); err == nil && info.IsDir() {
					listed, err := os.ReadDir(path)
					if err != nil {
						return err
					}
					for _, entry := range listed {
						if !entry.IsDir() {
							add(request, filepath.Join(path, entry.Name()), filepath.Join(rel, entry.Name()))
						}
					}
					return nil
				}
			}
			if !d.IsDir() {
				add(request, path, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	for _, root := range orderedRoots {
		var inspectErr error
		playbackFiles([]string{root}, func(_, path string, entry os.DirEntry) {
			if entry.Type()&fs.ModeSymlink == 0 || projection.hidden(resolvedDestination(path)) {
				return
			}
			file, ok := asPlayable(entry.Name())
			if !ok {
				return
			}
			there, err := regularFile(path)
			if err != nil && !errors.Is(err, syscall.ENOTDIR) && !errors.Is(err, syscall.ELOOP) {
				if inspectErr == nil {
					inspectErr = err
				}
				return
			}
			if !there {
				candidates = append(candidates, candidate{path: path, destination: path, albumDir: filepath.Dir(path), file: file})
			}
		})
		if inspectErr != nil {
			return nil, inspectErr
		}
	}

	var entries []playbackEntry
	type entryKey struct {
		path string
		key  playKey
	}
	seen := map[entryKey]bool{}
	for _, candidate := range candidates {
		regular, err := projection.regular(candidate.destination)
		if err != nil {
			return nil, err
		}
		if !regular || candidate.owned[physicalPath(candidate.path)] {
			continue
		}
		key := candidate.file.key(candidate.albumDir)
		identity := entryKey{path: candidate.path, key: key}
		if seen[identity] {
			continue
		}
		seen[identity] = true
		entries = append(entries, playbackEntry{ref: candidate.path, keys: []playKey{key}, changed: true, file: true, incoming: true})
	}
	return entries, nil
}

func isLocalTrack(track *core.Record) bool {
	return strings.HasPrefix(track.GetString("origin"), "file://")
}

func EditArtist(app core.App, id string, name, bio *string) error {
	editMu.Lock()
	defer editMu.Unlock()

	artist, err := app.FindRecordById("artists", id)
	if err != nil {
		return notFoundf("artist", id)
	}

	rename := ""
	if name != nil {
		rename = strings.TrimSpace(*name)
		if rename == "" {
			return invalidf("the name cannot be empty")
		}
		if oldName := artist.GetString("name"); rename != oldName {
			clash, err := app.FindRecordsByFilter("artists", "name = {:n} && id != {:id}", "", 1, 0, dbx.Params{"n": rename, "id": id})
			if err != nil {
				return err
			}
			if len(clash) > 0 {
				return &ConflictError{Code: ConflictArtistExists, ID: clash[0].Id, Message: fmt.Sprintf("an artist named %q already exists", rename)}
			}
		} else {
			rename = ""
		}
	}
	if rename == "" && bio == nil {
		return nil
	}

	plan := func() ([]move, error) {
		if rename == "" {
			return nil, nil
		}
		return artistRenameMoves(app, artist, rename)
	}
	return commitPlannedEdit(app, plan, func(tx core.App) error {
		if rename != "" {
			artist.Set("name", rename)
		}
		if bio != nil {
			artist.Set("bio", strings.TrimSpace(*bio))
		}
		return tx.Save(artist)
	})
}

func artistRenameMoves(app core.App, artist *core.Record, rename string) ([]move, error) {
	oldName := artist.GetString("name")
	roots := localRoots(app)
	folders := newPlaybackFolders(app, roots)
	projections, entries, owned, err := renamedArtistTracks(folders, artist, rename)
	if err != nil {
		return nil, err
	}

	var moves []move
	var requests []incomingRequest
	for _, root := range roots {
		m := move{from: filepath.Join(root, sanitizeFilename(oldName)), to: filepath.Join(root, sanitizeFilename(rename))}
		requests = append(requests, incomingRequest{root: root, move: m, owned: owned})
		moves = append(moves, m)
	}
	incoming, err := incomingEntries(requests)
	if err != nil {
		return nil, err
	}
	entries = append(entries, incoming...)
	if moves, err = planned(moves); err != nil {
		return nil, err
	}
	if len(moves) > 0 {
		if err := checkSharedSourceFolder(folders, artist); err != nil {
			return nil, err
		}
		// The artist's own tracks change keys with the rename and travel with the folder; any other track playing into it must not be stranded.
		credited := func(t *core.Record) bool { return firstOf(t.GetStringSlice("artists")) == artist.Id }
		if err := checkRetainedAgainstMoves(app, roots, moves, credited); err != nil {
			return nil, err
		}
	}
	// The tracks play from the new name even when no folder moves, so their new keys are checked either way.
	if sanitizeFilename(oldName) != sanitizeFilename(rename) {
		if err := checkForeignFiles(roots, projections, moves); err != nil {
			return nil, err
		}
		if err := checkPlaybackKeys(folders, entries); err != nil {
			return nil, err
		}
	}

	return moves, nil
}

func renamedArtistTracks(folders *playbackFolders, artist *core.Record, rename string) ([]projection, []playbackEntry, map[string]bool, error) {
	tracks, err := folders.app.FindRecordsByFilter("tracks", "artists ~ {:a}", "", 0, 0, dbx.Params{"a": artist.Id})
	if err != nil {
		return nil, nil, nil, err
	}

	var projections []projection
	var entries []playbackEntry
	owned := map[string]bool{}
	for _, track := range tracks {
		if isLocalTrack(track) || firstOf(track.GetStringSlice("artists")) != artist.Id {
			continue
		}
		album, err := folders.app.FindRecordById("albums", track.GetString("album"))
		if err != nil {
			return nil, nil, nil, err
		}
		found, _ := lookupLocalFile(folders.app, track, folders.roots, nil, false)
		if found != "" {
			owned[found] = true
		}
		dir, title := AlbumDirectoryName(album), track.GetString("title")
		projections = append(projections, projection{track: track, artist: rename, dir: dir, title: title, own: found})
		entries = append(entries, playbackEntry{ref: track.Id, keys: trackKeys(folders.roots, rename, dir, title), changed: true, file: found != ""})
	}

	return projections, entries, owned, nil
}

func MergeArtists(app core.App, fromID, intoID string) error {
	editMu.Lock()
	defer editMu.Unlock()

	if fromID == intoID {
		return invalidf("an artist cannot be merged into itself")
	}
	from, err := app.FindRecordById("artists", fromID)
	if err != nil {
		return notFoundf("artist", fromID)
	}
	into, err := app.FindRecordById("artists", intoID)
	if err != nil {
		return notFoundf("artist", intoID)
	}

	params := dbx.Params{"a": fromID}
	albums, err := app.FindRecordsByFilter("albums", "artists ~ {:a}", "", 0, 0, params)
	if err != nil {
		return err
	}
	tracks, err := app.FindRecordsByFilter("tracks", "artists ~ {:a}", "", 0, 0, params)
	if err != nil {
		return err
	}
	merged, err := albumsMergedAway(app, albums, fromID, intoID)
	if err != nil {
		return err
	}
	// The downloads of an album that joins another are found under the survivor's directory, so they move there.
	renames := map[string]string{}
	for _, album := range albums {
		if survivor, joins := merged[album.Id]; joins && AlbumDirectoryName(album) != AlbumDirectoryName(survivor) {
			renames[AlbumDirectoryName(album)] = AlbumDirectoryName(survivor)
		}
	}

	var change func(tx core.App) error
	plan := func() (moves []move, err error) {
		err = func() error {
			var entries []playbackEntry
			var merges []folderMerge
			roots := localRoots(app)
			folders := newPlaybackFolders(app, roots)
			fromDir, intoDir := sanitizeFilename(from.GetString("name")), sanitizeFilename(into.GetString("name"))
			if fromDir != intoDir {
				for _, root := range roots {
					merges = append(merges, folderMerge{root: root, from: filepath.Join(root, fromDir), to: filepath.Join(root, intoDir), renames: renames})
				}
				if err := checkSharedSourceFolder(folders, from); err != nil {
					return err
				}
			}
			// Downloads sit under the credit of their track, so a joined album's folder moves under each credit its tracks have beyond the merge.
			for _, album := range albums {
				survivor, joins := merged[album.Id]
				if !joins || AlbumDirectoryName(album) == AlbumDirectoryName(survivor) {
					continue
				}
				credited, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": album.Id})
				if err != nil {
					return err
				}
				var names []string
				for _, track := range credited {
					first := firstOf(track.GetStringSlice("artists"))
					if isLocalTrack(track) || (first == fromID && fromDir != intoDir) {
						continue
					}
					if name := artistNameByID(app, first); !slices.Contains(names, name) {
						names = append(names, name)
					}
				}
				for _, root := range roots {
					for _, name := range names {
						m := dirMove(root, name, AlbumDirectoryName(album), name, AlbumDirectoryName(survivor))
						merges = append(merges, folderMerge{root: root, from: m.from, to: m.to})
					}
				}
			}
			merging, err := planFolderMerges(merges)
			if err != nil {
				return err
			}
			var requests []incomingRequest
			for _, m := range merging {
				root, match := rootOf(app, m.from), -1
				for _, request := range merges {
					if pathUnder(request.from, m.from) && len(request.from) > match {
						root, match = request.root, len(request.from)
					}
				}
				requests = append(requests, incomingRequest{root: root, move: m})
			}
			incoming, err := incomingEntries(requests)
			if err != nil {
				return err
			}
			entries = append(entries, incoming...)
			moves = append(moves, merging...)
			carried := func(t *core.Record) bool {
				_, joined := merged[t.GetString("album")]
				return joined || firstOf(t.GetStringSlice("artists")) == fromID
			}
			if err := checkRetainedAgainstMoves(app, roots, moves, carried); err != nil {
				return err
			}
			if err := checkMergedLookups(folders, from, into, merged, moves); err != nil {
				return err
			}
			if err := checkPlaybackKeys(folders, entries); err != nil {
				return err
			}
			return nil
		}()
		return moves, err
	}
	change = func(tx core.App) error {
		for _, record := range append(albums, tracks...) {
			if _, gone := merged[record.Id]; gone {
				continue
			}
			if survivor, ok := merged[record.GetString("album")]; ok {
				record.Set("album", survivor.Id)
			}
			record.Set("artists", replaceCredit(record.GetStringSlice("artists"), fromID, intoID))
			if err := tx.Save(record); err != nil {
				return err
			}
		}
		for id, survivor := range merged {
			if err := absorbAlbum(tx, id, survivor); err != nil {
				return err
			}
		}
		if err := carryRatings(tx, "artist_ratings", "artist", fromID, intoID); err != nil {
			return err
		}
		return tx.Delete(from)
	}
	return commitPlannedEdit(app, plan, change)
}

// Albums of two different videos stay apart whatever their names.
func distinctVideos(a, b *core.Record) bool {
	first, second := a.GetString("videoOrigin"), b.GetString("videoOrigin")
	return first != "" && second != "" && first != second
}

// An album's identity is its name and first artist, so one that takes the target's name joins the target's album of that name.
func albumsMergedAway(app core.App, albums []*core.Record, fromID, intoID string) (map[string]*core.Record, error) {
	merged := map[string]*core.Record{}
	for _, album := range albums {
		if firstOf(album.GetStringSlice("artists")) != fromID {
			continue
		}
		held, err := albumHolder(app, album.GetString("name"), intoID, func(other *core.Record) bool {
			return other.Id == album.Id || distinctVideos(album, other)
		})
		if err != nil {
			return nil, err
		}
		if held != nil {
			merged[album.Id] = held
		}
	}

	return merged, nil
}

func absorbAlbum(tx core.App, id string, survivor *core.Record) error {
	rest, err := tx.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": id})
	if err != nil {
		return err
	}
	for _, track := range rest {
		track.Set("album", survivor.Id)
		if err := tx.Save(track); err != nil {
			return err
		}
	}
	if err := carryRatings(tx, "album_ratings", "album", id, survivor.Id); err != nil {
		return err
	}
	gone, err := tx.FindRecordById("albums", id)
	if err != nil {
		return err
	}
	if err := tx.Delete(gone); err != nil {
		return err
	}
	return RefreshAlbumType(tx, survivor.Id)
}

func replaceCredit(credits []string, from, into string) []string {
	out := make([]string, 0, len(credits))
	placed := false
	for _, id := range credits {
		if id != from && id != into {
			out = append(out, id)
			continue
		}
		if !placed {
			out = append(out, into)
			placed = true
		}
	}

	return out
}

// Playback ignores a file's number prefix, so two tracks with the same folder and title would play one recording.
func checkMergedLookups(folders *playbackFolders, from, into *core.Record, merged map[string]*core.Record, moves []move) error {
	sharing, err := folders.artistsAt(sanitizeFilename(into.GetString("name")))
	if err != nil {
		return err
	}
	// The merged tracks play under the target's name; the others under their own.
	names := map[string]string{from.Id: into.GetString("name"), into.Id: into.GetString("name")}
	for _, artist := range sharing {
		if _, ok := names[artist.Id]; !ok {
			names[artist.Id] = artist.GetString("name")
		}
	}
	var credits []string
	params := dbx.Params{}
	for id := range names {
		param := fmt.Sprintf("a%d", len(credits))
		credits = append(credits, "artists ~ {:"+param+"}")
		params[param] = id
	}
	tracks, err := folders.app.FindRecordsByFilter("tracks", strings.Join(credits, " || "), "", 0, 0, params)
	if err != nil {
		return err
	}

	type owner struct {
		track *core.Record
		moved bool
		file  bool
	}
	albums := map[string]*core.Record{}
	groups := map[playKey][]owner{}
	var projections []projection
	for _, track := range tracks {
		first := firstOf(track.GetStringSlice("artists"))
		name, shares := names[first]
		if isLocalTrack(track) || !shares {
			continue
		}
		album, ok := albums[track.GetString("album")]
		if !ok {
			if album, err = folders.app.FindRecordById("albums", track.GetString("album")); err != nil {
				return err
			}
			albums[album.Id] = album
		}
		if survivor, joins := merged[album.Id]; joins {
			album = survivor
		}
		file, _ := lookupLocalFile(folders.app, track, folders.roots, nil, false)
		dir, title := AlbumDirectoryName(album), track.GetString("title")
		was := name
		if first == from.Id {
			was = from.GetString("name")
		}
		before := trackKeys(folders.roots, was, AlbumDirectoryName(albums[track.GetString("album")]), title)
		for _, key := range trackKeys(folders.roots, name, dir, title) {
			groups[key] = append(groups[key], owner{track: track, moved: !slices.Contains(before, key), file: file != ""})
		}
		if first == from.Id || dir != AlbumDirectoryName(albums[track.GetString("album")]) {
			projections = append(projections, projection{track: track, artist: name, dir: dir, title: title, own: file})
		}
	}

	// A track of an absorbed album plays from the survivor's folder under its own credit, whoever that is.
	for id, survivor := range merged {
		original, err := folders.app.FindRecordById("albums", id)
		if err != nil {
			return err
		}
		absorbed, err := folders.app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": id})
		if err != nil {
			return err
		}
		for _, track := range absorbed {
			if _, covered := names[firstOf(track.GetStringSlice("artists"))]; covered || isLocalTrack(track) {
				continue
			}
			file, _ := lookupLocalFile(folders.app, track, folders.roots, nil, false)
			artist, dir, title := artistName(folders.app, track, survivor), AlbumDirectoryName(survivor), track.GetString("title")
			was := trackKeys(folders.roots, artist, AlbumDirectoryName(original), title)
			for _, key := range trackKeys(folders.roots, artist, dir, title) {
				groups[key] = append(groups[key], owner{track: track, moved: !slices.Contains(was, key), file: file != ""})
			}
			projections = append(projections, projection{track: track, artist: artist, dir: dir, title: title, own: file})
		}
	}

	// Playback ignores the number prefix, so tracks that end up under one key play one recording once any of them has one.
	for _, group := range groups {
		var moved bool
		var file *core.Record
		distinct := map[string]bool{}
		for _, o := range group {
			moved = moved || o.moved
			distinct[o.track.Id] = true
			if o.file {
				file = o.track
			}
		}
		if moved && file != nil && len(distinct) > 1 {
			return refuseAmbiguous(fmt.Errorf("%w for tracks %s and %s after the merge", errAmbiguousDownloadedFile, group[0].track.Id, group[len(group)-1].track.Id))
		}
	}

	return checkForeignFiles(folders.roots, projections, moves)
}

func absPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

type folderMerge struct {
	root    string
	from    string
	to      string
	renames map[string]string
}

var readMergeDir = os.ReadDir

func planFolderMerges(requests []folderMerge) ([]move, error) {
	type group struct {
		root    string
		to      string
		from    []string
		renames map[string]string
		skip    map[string]bool
	}
	groups := map[string]int{}
	var ordered []group
	for _, request := range requests {
		key := request.root + "\x00" + request.to
		i, ok := groups[key]
		if !ok {
			i = len(ordered)
			groups[key] = i
			ordered = append(ordered, group{root: request.root, to: request.to})
		}
		ordered[i].from = append(ordered[i].from, request.from)
		if len(request.renames) > 0 {
			if ordered[i].renames == nil {
				ordered[i].renames = map[string]string{}
			}
			for from, to := range request.renames {
				ordered[i].renames[from] = to
			}
		}
	}

	type indexedEntry struct {
		name string
		dir  bool
	}
	type listing struct {
		byName map[string][]indexedEntry
		err    error
	}
	type listingKey struct {
		parent int
		source string
	}
	listings := map[listingKey]listing{}
	for i := range ordered {
		parent := &ordered[i]
		for j := range ordered {
			child := &ordered[j]
			if i == j || parent.root != child.root || filepath.Dir(child.to) != parent.to {
				continue
			}
			name := filepath.Base(child.to)
			for _, src := range parent.from {
				if !isDir(src) {
					continue
				}
				if _, ok := withinRoot(parent.root, src); !ok {
					return nil, fmt.Errorf("%w: %s resolves outside the library", ErrNameTaken, src)
				}
				key := listingKey{parent: i, source: src}
				listed, known := listings[key]
				if !known {
					contents, err := readMergeDir(src)
					listed.err = err
					if err == nil {
						listed.byName = map[string][]indexedEntry{}
						for _, entry := range contents {
							original := entry.Name()
							projected := original
							if renamed, ok := parent.renames[projected]; ok {
								projected = renamed
							}
							listed.byName[projected] = append(listed.byName[projected], indexedEntry{name: original, dir: entry.IsDir()})
						}
					}
					listings[key] = listed
				}
				if listed.err != nil {
					return nil, listed.err
				}
				for _, entry := range listed.byName[name] {
					if !entry.dir {
						return nil, fmt.Errorf("%w: %s", ErrNameTaken, child.to)
					}
					child.from = append(child.from, filepath.Join(src, entry.name))
					if parent.skip == nil {
						parent.skip = map[string]bool{}
					}
					parent.skip[name] = true
				}
			}
		}
	}

	var moves []move
	for _, group := range ordered {
		merging, err := mergeMovesSkipping(group.root, group.to, group.renames, group.skip, group.from...)
		if err != nil {
			return nil, err
		}
		moves = append(moves, merging...)
	}
	return moves, nil
}

// A folder resolving outside root is refused, so a symlink cannot lead the moves out of the library; renames lead entries to other names.
func mergeMoves(root, to string, renames map[string]string, from ...string) ([]move, error) {
	return mergeMovesSkipping(root, to, renames, nil, from...)
}

func mergeMovesSkipping(root, to string, renames map[string]string, skip map[string]bool, from ...string) ([]move, error) {
	var sources []string
	seen := map[string]bool{}
	for _, src := range from {
		if !isDir(src) {
			continue
		}
		if _, ok := withinRoot(root, src); !ok {
			return nil, fmt.Errorf("%w: %s resolves outside the library", ErrNameTaken, src)
		}
		physical := physicalPath(src)
		if seen[physical] {
			continue
		}
		seen[physical] = true
		sources = append(sources, src)
	}
	if len(sources) == 0 {
		return nil, nil
	}
	if _, ok := withinRoot(root, to); !ok {
		return nil, fmt.Errorf("%w: %s resolves outside the library", ErrNameTaken, to)
	}
	if !exists(to) && len(sources) == 1 && len(renames) == 0 && len(skip) == 0 {
		return []move{{from: sources[0], to: to}}, nil
	}
	if exists(to) && !isDir(to) {
		return nil, fmt.Errorf("%w: %s", ErrNameTaken, to)
	}

	type incoming struct {
		from []string
		dirs bool
	}
	entries := map[string]*incoming{}
	for _, src := range sources {
		contents, err := os.ReadDir(src)
		if err != nil {
			return nil, err
		}
		for _, entry := range contents {
			if !entry.IsDir() && strings.HasPrefix(entry.Name(), stagedPrefix) {
				continue
			}
			name := entry.Name()
			if renamed, ok := renames[name]; ok {
				name = renamed
			}
			if skip[name] {
				continue
			}
			group := entries[name]
			if group == nil {
				group = &incoming{dirs: true}
				entries[name] = group
			}
			group.from = append(group.from, filepath.Join(src, entry.Name()))
			group.dirs = group.dirs && entry.IsDir()
		}
	}

	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	slices.Sort(names)
	var moves []move
	for _, name := range names {
		group := entries[name]
		dst := filepath.Join(to, name)
		switch {
		case exists(dst):
			if !group.dirs || !isDir(dst) {
				return nil, fmt.Errorf("%w: %s", ErrNameTaken, dst)
			}
			nested, err := mergeMoves(root, dst, nil, group.from...)
			if err != nil {
				return nil, err
			}
			moves = append(moves, nested...)
		case len(group.from) == 1:
			moves = append(moves, move{from: group.from[0], to: dst})
		case !group.dirs:
			return nil, fmt.Errorf("%w: %s", ErrNameTaken, dst)
		default:
			nested, err := mergeMoves(root, dst, nil, group.from...)
			if err != nil {
				return nil, err
			}
			if len(nested) == 0 {
				nested = []move{{from: group.from[0], to: dst}}
			}
			moves = append(moves, nested...)
		}
	}

	return moves, nil
}

func carryRatings(app core.App, collection, field, fromID, intoID string) error {
	ratings, err := app.FindRecordsByFilter(collection, field+" = {:a}", "", 0, 0, dbx.Params{"a": fromID})
	if err != nil {
		return err
	}
	for _, rating := range ratings {
		user := rating.GetString("user")
		if _, err := getOrCreate(app, collection, "user = {:u} && "+field+" = {:a}", dbx.Params{"u": user, "a": intoID}, func(r *core.Record) {
			r.Set("user", user)
			r.Set(field, intoID)
			r.Set("value", rating.GetString("value"))
		}); err != nil {
			return err
		}
	}
	return nil
}
