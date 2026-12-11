package services

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/pbx"
)

// ErrNameTaken is returned when a rename would land on a directory that is already someone
// else's.
var ErrNameTaken = errors.New("a folder of that name already exists")

type move struct {
	from string
	to   string
}

func planned(moves []move) ([]move, error) {
	out := make([]move, 0, len(moves))
	for _, m := range moves {
		if m.from == m.to {
			continue
		}
		dir, err := dirState(m.from)
		if err != nil {
			return nil, err
		}
		if dir {
			out = append(out, m)
		}
	}

	return out, nil
}

func checkDestinations(moves []move) error {
	seen := make(map[string]bool, len(moves))
	for _, m := range moves {
		dst := resolvedDestination(m.to)
		if seen[dst] || exists(m.to) {
			return fmt.Errorf("%w: %s", ErrNameTaken, m.to)
		}
		seen[dst] = true
	}

	return nil
}

func resolvedDestination(path string) string {
	return filepath.Join(physicalPath(filepath.Dir(path)), filepath.Base(path))
}

func applyMoves(moves []move) error {
	done := make([]move, 0, len(moves))
	for _, m := range moves {
		if err := os.MkdirAll(filepath.Dir(m.to), 0o755); err != nil {
			return errors.Join(err, undoMoves(done))
		}
		if err := movePath(m.from, m.to); err != nil {
			return errors.Join(err, undoMoves(done))
		}
		done = append(done, m)
	}

	return nil
}

func undoMoves(done []move) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		if err := movePath(done[i].to, done[i].from); err != nil {
			errs = append(errs, fmt.Errorf("rollback %s to %s: %w", done[i].to, done[i].from, err))
		}
	}
	return errors.Join(errs...)
}

// movePath uses an atomic no-replace operation for files. Directory renames
// retain their existing destination check.
func movePath(from, to string) error {
	return movePathWithOps(from, to, os.Link, os.Remove)
}

// The operations are injectable to exercise filesystem failures deterministically.
func movePathWithOps(from, to string, link func(string, string) error, remove func(string) error) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if _, err := os.Lstat(to); err == nil {
			return fmt.Errorf("%w: %s", ErrNameTaken, to)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Rename(from, to)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("cannot move non-regular file: %s", from)
	}
	if err := link(from, to); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%w: %s", ErrNameTaken, to)
		}
		// Some filesystems report EPERM when hard links are unsupported.
		if !errors.Is(err, syscall.EXDEV) && !errors.Is(err, syscall.ENOSYS) && !errors.Is(err, syscall.EOPNOTSUPP) && !errors.Is(err, syscall.EPERM) {
			return err
		}
		return copyMove(from, to, info.Mode(), remove)
	}
	if err := remove(from); err != nil {
		return cleanupMoveDestination(to, fmt.Errorf("remove source %s: %w", from, err), remove)
	}
	return nil
}

func cleanupMoveDestination(to string, cause error, remove func(string) error) error {
	if err := remove(to); err != nil {
		return errors.Join(cause, fmt.Errorf("remove destination %s: %w", to, err))
	}
	return cause
}

func copyMove(from, to string, mode os.FileMode, remove func(string) error) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
	if err != nil {
		closeErr := src.Close()
		if errors.Is(err, os.ErrExist) {
			err = fmt.Errorf("%w: %s", ErrNameTaken, to)
		}
		return errors.Join(err, closeErr)
	}
	_, copyErr := io.Copy(dst, src)
	var syncErr error
	if copyErr == nil {
		syncErr = dst.Sync()
	}
	err = errors.Join(copyErr, syncErr, dst.Close(), src.Close())
	if err != nil {
		return cleanupMoveDestination(to, fmt.Errorf("copy %s to %s: %w", from, to, err), remove)
	}
	if err := remove(from); err != nil {
		return cleanupMoveDestination(to, fmt.Errorf("remove source %s: %w", from, err), remove)
	}
	return nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// An unreadable folder is not a missing one: only confirmed absence lets a move be dropped.
func dirState(path string) (bool, error) {
	info, err := os.Stat(path)
	switch {
	case err == nil:
		return info.IsDir(), nil
	case errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR):
		return false, nil
	}
	return false, fmt.Errorf("inspect folder %s: %w", path, err)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func pruneEmpty(dir string, stopAt string) {
	for dir != stopAt && dir != string(filepath.Separator) && dir != "." {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func dirMove(root, fromArtist, fromAlbum, toArtist, toAlbum string) move {
	return move{from: playbackDir(root, fromArtist, fromAlbum), to: playbackDir(root, toArtist, toAlbum)}
}

// File lookups return absolute, symlink-resolved paths, so every spelling of a root is tried.
func rootOf(app core.App, path string) string {
	for _, root := range localRoots(app) {
		for _, spelling := range rootSpellings(root) {
			if pathUnder(spelling, path) {
				return spelling
			}
		}
	}

	return ""
}

const maxLinkDepth = 40

// Equal physical paths name the same place; a dangling link leads where its target will be created.
func physicalPath(path string) string {
	resolved, _ := resolvePhysical(path)
	return resolved
}

// An uninspectable component, or a link that cannot be followed, is an error; the path as far as it got comes back with it.
func resolvePhysical(path string) (string, error) { return walkPath(path, nil) }

type pathStep struct {
	location string
	link     bool
	namedBy  string
}

type pathPart struct{ name, namedBy string }

type pathEntry struct {
	link bool
	dir  bool
	text string
}

// A missing entry stays as written, so a path can be resolved before its target exists.
type inspector func(path string) (entry pathEntry, missing bool, err error)

func lstatEntry(path string) (pathEntry, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return pathEntry{}, true, nil
	}
	if err != nil {
		return pathEntry{}, false, err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return pathEntry{dir: info.IsDir()}, false, nil
	}
	text, err := os.Readlink(path)
	if err != nil {
		return pathEntry{}, false, err
	}
	return pathEntry{link: true, text: text}, false, nil
}

func walkPath(path string, visit func(pathStep)) (string, error) {
	return walkPathWith(path, lstatEntry, visit, false)
}

func walkPathWith(path string, inspect inspector, visit func(pathStep), requireDirs bool) (string, error) {
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return filepath.Clean(path), err
		}
		path = cwd + string(filepath.Separator) + path
	}

	// The components are walked in order, so a `..` applies to where the links before it lead, not to their names.
	var pending []pathPart
	for _, name := range strings.Split(path, string(filepath.Separator)) {
		pending = append(pending, pathPart{name: name})
	}
	unresolved := func(first string) string {
		names := []string{first}
		for _, part := range pending {
			names = append(names, part.name)
		}
		return strings.Join(names, string(filepath.Separator))
	}
	show := func(step pathStep) {
		if visit != nil {
			visit(step)
		}
	}
	resolved := string(filepath.Separator)
	links := 0
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		switch part.name {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}

		next := filepath.Join(resolved, part.name)
		entry, missing, err := inspect(next)
		if err != nil {
			return unresolved(next), err
		}
		if missing {
			if requireDirs && slices.ContainsFunc(pending, func(p pathPart) bool { return p.name != "" && p.name != "." }) {
				return unresolved(next), syscall.ENOTDIR
			}
			show(pathStep{location: next, namedBy: part.namedBy})
			resolved = next
			continue
		}
		if !entry.link {
			// Only a directory can be traversed: `file.flac/..` is broken, not the folder beside the file.
			if !entry.dir && slices.ContainsFunc(pending, func(p pathPart) bool { return p.name != "" && p.name != "." }) {
				return unresolved(next), syscall.ENOTDIR
			}
			show(pathStep{location: next, namedBy: part.namedBy})
			resolved = next
			continue
		}
		show(pathStep{location: next, link: true, namedBy: part.namedBy})
		if links++; links > maxLinkDepth {
			return unresolved(next), syscall.ELOOP
		}
		target := entry.text
		if filepath.IsAbs(target) {
			resolved = string(filepath.Separator)
		}
		var text []pathPart
		for _, name := range strings.Split(target, string(filepath.Separator)) {
			text = append(text, pathPart{name: name, namedBy: next})
		}
		pending = append(text, pending...)
	}

	return resolved, nil
}

func rootSpellings(root string) []string {
	if root == "" {
		return nil
	}
	spellings := []string{root}
	for _, spelling := range []string{absPath(root), physicalPath(root)} {
		if !slices.Contains(spellings, spelling) {
			spellings = append(spellings, spelling)
		}
	}

	return spellings
}

func pathUnder(root, path string) bool {
	if path == root {
		return true
	}
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}

	return strings.HasPrefix(path, root)
}

func localProviderRoot(app core.App) string {
	path := pbx.EffectiveConfig(app, "", "local").String("path")
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}

func artistNameByID(app core.App, id string) string {
	artist, err := app.FindRecordById("artists", id)
	if err != nil || artist.GetString("name") == "" {
		return "Unknown Artist"
	}

	return artist.GetString("name")
}

func albumArtistName(app core.App, album *core.Record) string {
	ids := album.GetStringSlice("artists")
	if len(ids) == 0 {
		return "Unknown Artist"
	}

	return artistNameByID(app, ids[0])
}
