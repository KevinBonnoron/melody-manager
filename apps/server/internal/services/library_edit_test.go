package services

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

func local(f *regroupFixture, rel string) string {
	return filepath.Join(f.localRoot, filepath.FromSlash(rel))
}

func originOf(f *regroupFixture, track *core.Record) string {
	return f.reload(track).GetString("origin")
}

// The migration's index: a local track is unique by origin.
func uniqueLocalOrigins(f *regroupFixture) {
	f.t.Helper()
	if _, err := f.app.DB().NewQuery("CREATE UNIQUE INDEX idx_tracks_local_origin ON tracks (origin) WHERE source = 'local' AND origin != ''").Execute(); err != nil {
		f.t.Fatal(err)
	}
}

func credits(f *regroupFixture, r *core.Record) []string {
	return f.reload(r).GetStringSlice("artists")
}

func TestInvalidAlbumEditChangesNothing(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	first, second := f.album("First"), f.album("Second")
	f.localTrack(first, "One", "Channel/First/01.flac")
	f.localTrack(second, "Two", "Channel/Second/01.flac")

	name, empty, bogus := "Renamed", "  ", "podcast"
	missing := []string{other.Id, "nosuchartist"}
	for label, edit := range map[string]AlbumEdit{
		"unknown artist": {Name: &name, Artists: missing},
		"empty name":     {Name: &empty, Artists: []string{other.Id}},
		"no artist":      {Name: &name, Artists: []string{}},
		"unknown type":   {Name: &name, Artists: []string{other.Id}, Type: &bogus},
		"negative year":  {Name: &name, Year: SetTo(-1)},
	} {
		err := EditAlbums(f.app, []string{first.Id, second.Id}, edit)
		if !errors.Is(err, ErrInvalidEdit) && !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: got %v, want an invalid edit", label, err)
		}
	}
	if err := EditAlbums(f.app, []string{first.Id, "nosuchalbum"}, AlbumEdit{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown album: got %v, want ErrNotFound", err)
	}

	for _, album := range []*core.Record{first, second} {
		if got := f.reload(album); got.GetString("name") != album.GetString("name") || !slices.Equal(got.GetStringSlice("artists"), []string{f.artist.Id}) {
			t.Fatalf("a refused edit changed %s", album.GetString("name"))
		}
	}
	if !exists(local(f, "Channel/First/01.flac")) || !exists(local(f, "Channel/Second/01.flac")) {
		t.Fatal("a refused edit moved a folder")
	}
}

func TestAlbumEditNameConflictAnswersWithTheAlbumInTheWay(t *testing.T) {
	f := newRegroupFixture(t)
	taken, mine, third := f.album("Taken"), f.album("Mine"), f.album("Third")
	f.localTrack(mine, "One", "Channel/Mine/01.flac")

	name := "Taken"
	err := EditAlbums(f.app, []string{mine.Id}, AlbumEdit{Name: &name})
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Code != ConflictAlbumExists || conflict.ID != taken.Id {
		t.Fatalf("got %v, want an album_exists conflict on %s", err, taken.Id)
	}
	if f.reload(mine).GetString("name") != "Mine" || !exists(local(f, "Channel/Mine/01.flac")) {
		t.Fatal("a conflicting edit changed the album or its folder")
	}

	other := f.artistNamed("Other")
	if err := EditAlbums(f.app, []string{mine.Id}, AlbumEdit{Name: &name, Artists: []string{other.Id}}); err != nil {
		t.Fatalf("a name already used by another artist was refused: %v", err)
	}

	same := "Same"
	err = EditAlbums(f.app, []string{taken.Id, third.Id}, AlbumEdit{Name: &same})
	if !errors.As(err, &conflict) || conflict.Code != ConflictAlbumExists || conflict.ID != min(taken.Id, third.Id) {
		t.Fatalf("two albums given one name: got %v, want a conflict on the lower id", err)
	}
	if f.reload(taken).GetString("name") != "Taken" || f.reload(third).GetString("name") != "Third" {
		t.Fatal("a conflicting bulk edit changed an album")
	}
}

func TestAlbumEditRefusesAFolderAlreadyThere(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.localTrack(album, "One", "Channel/Album/01.flac")
	writeFile(t, local(f, "Channel/Elsewhere/stranger.flac"))

	name := "Elsewhere"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("got %v, want ErrNameTaken", err)
	}
	if f.reload(album).GetString("name") != "Album" || !exists(local(f, "Channel/Album/01.flac")) {
		t.Fatal("a refused rename changed the album or its folder")
	}
}

func TestAlbumArtistChangeMovesTheLocalFolderAndKeepsTracksPlayable(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album, deluxe := f.album("Album"), f.album("Album Deluxe")
	one := f.localTrack(album, "One", "Channel/Album/01.flac")
	two := f.localTrack(album, "Two", "Channel/Album/CD2/02.flac")
	sibling := f.localTrack(deluxe, "Sibling", "Channel/Album Deluxe/01.flac")

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id, f.artist.Id}}); err != nil {
		t.Fatal(err)
	}

	if got := credits(f, album); !slices.Equal(got, []string{other.Id, f.artist.Id}) {
		t.Fatalf("credits = %v, want exactly [Other, Channel]", got)
	}
	for track, rel := range map[*core.Record]string{one: "Other/Album/01.flac", two: "Other/Album/CD2/02.flac"} {
		got := f.reload(track)
		if got.GetString("origin") != "file://"+local(f, rel) {
			t.Fatalf("%s origin = %s", track.GetString("title"), got.GetString("origin"))
		}
		if got.GetString("availability") != AvailabilityFile {
			t.Fatalf("%s availability = %s", track.GetString("title"), got.GetString("availability"))
		}
		if localFile(f.app, got, localRoots(f.app)) != local(f, rel) {
			t.Fatalf("%s cannot be found where it now is", track.GetString("title"))
		}
	}
	if originOf(f, sibling) != "file://"+local(f, "Channel/Album Deluxe/01.flac") {
		t.Fatal("a folder sharing the album's name as a prefix was touched")
	}
	if exists(local(f, "Channel/Album")) {
		t.Fatal("the old folder was left behind")
	}
}

func TestAlbumRenameKeepsDownloadedTracksFindable(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Old")
	track := f.track(album, "Song", nil)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if !f.file("New", "Song") || f.file("Old", "Song") {
		t.Fatal("the downloaded file did not follow the rename")
	}

	// A downloaded track is looked for under its own first artist, which an album artist change
	// leaves alone, so its file must stay put.
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(f.root, "Channel", "New", "01 - Song.m4a")
	if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
		t.Fatalf("the track is found at %q, want %q", got, want)
	}
}

func TestAlbumEditSetsYearTypeAndLetsThemGo(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	kind := "album"

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Year: SetTo(1999), Type: &kind}); err != nil {
		t.Fatal(err)
	}
	got := f.reload(album)
	if got.GetInt("year") != 1999 || got.GetString("type") != "album" || !got.GetBool("typeLocked") {
		t.Fatalf("year %d, type %q, locked %v", got.GetInt("year"), got.GetString("type"), got.GetBool("typeLocked"))
	}

	auto := ""
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Year: Clear[int](), Type: &auto}); err != nil {
		t.Fatal(err)
	}
	got = f.reload(album)
	if got.GetInt("year") != 0 || got.GetBool("typeLocked") || got.GetString("type") != "single" {
		t.Fatalf("after clearing: year %d, type %q, locked %v; want 0, single, unlocked", got.GetInt("year"), got.GetString("type"), got.GetBool("typeLocked"))
	}
}

var errRefused = errors.New("refused")

func TestAlbumEditThatFailsInTheDatabaseGivesTheFolderBack(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	track := f.localTrack(album, "One", "Channel/Old/01.flac")
	f.app.OnRecordUpdate("albums").BindFunc(func(e *core.RecordEvent) error {
		if !exists(local(f, "Channel/New/01.flac")) || exists(local(f, "Channel/Old/01.flac")) {
			t.Error("the folder should already have moved to New")
		}
		return errRefused
	})

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, errRefused) {
		t.Fatalf("the edit error = %v, want the database refusal", err)
	}
	if !exists(local(f, "Channel/Old/01.flac")) || exists(local(f, "Channel/New")) {
		t.Fatal("the folder was not moved back")
	}
	if originOf(f, track) != "file://"+local(f, "Channel/Old/01.flac") || f.reload(album).GetString("name") != "Old" {
		t.Fatal("the database kept part of a failed edit")
	}
}

func TestRenamingAnAlbumRefusesToMoveDownloadsAnotherAlbumPlaysFrom(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	mine, theirs := f.album("Live"), f.albumBy("Live", other)
	f.downloadedBy(mine, f.artist, 1, "Song")
	f.downloadedBy(theirs, f.artist, 2, "Encore")

	name := "Archive"
	if err := EditAlbums(f.app, []string{mine.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !exists(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")) || f.reload(mine).GetString("name") != "Live" {
		t.Fatal("a refused rename changed a file or a record")
	}
}

func TestEditsGuardTheirPathsFromTheWatcherWhileTheyMove(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	oldDir, newDir := local(f, "Channel/Old"), local(f, "Channel/New")

	var during []bool
	f.app.OnRecordUpdate("albums").BindFunc(func(e *core.RecordEvent) error {
		during = append(during, PathInMotion(oldDir+"/01.flac"), PathInMotion(newDir+"/01.flac"))
		return e.Next()
	})
	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(during, []bool{true, true}) {
		t.Fatalf("old and new path guarded during the edit = %v, want both", during)
	}
	if !PathInMotion(newDir + "/01.flac") {
		t.Fatal("the guard dropped as soon as the edit ended, before the watcher could have heard of the move")
	}
	if PathInMotion(local(f, "Channel/Newer")) || PathInMotion(local(f, "Channel/Other/01.flac")) {
		t.Fatal("the guard covers paths that were not moved")
	}
}

func TestMoveGuardExpiresAfterTheGrace(t *testing.T) {
	was, wasNow := moveGrace, moveNow
	defer func() { moveGrace, moveNow = was, wasNow }()
	now := time.Now()
	moveNow = func() time.Time { return now }

	dir := t.TempDir()
	held := filepath.Join(dir, "album", "01.flac")
	release := HoldPaths(filepath.Join(dir, "album"))
	if !PathInMotion(held) || !PathInMotion(filepath.Join(dir, "album")) {
		t.Fatal("a held folder and what is in it must be guarded")
	}
	if PathInMotion(filepath.Join(dir, "album2", "01.flac")) {
		t.Fatal("a folder sharing only a name prefix must not be guarded")
	}

	release()
	now = now.Add(moveGrace)
	if !PathInMotion(held) {
		t.Fatal("the guard must outlive the release by the whole grace")
	}
	now = now.Add(time.Nanosecond)
	if PathInMotion(held) {
		t.Fatal("the guard never expired")
	}
}

func TestRenamingAnArtistFollowsLocalOriginsAndSetsTheBio(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.localTrack(album, "One", "Channel/Album/01.flac")
	downloaded := f.track(f.album("Downloaded"), "Song", nil)

	name, bio := "  Renamed  ", " Known for things. "
	if err := EditArtist(f.app, f.artist.Id, &name, &bio); err != nil {
		t.Fatal(err)
	}

	got := f.reload(f.artist)
	if got.GetString("name") != "Renamed" || got.GetString("bio") != "Known for things." {
		t.Fatalf("name %q, bio %q", got.GetString("name"), got.GetString("bio"))
	}
	want := local(f, "Renamed/Album/01.flac")
	if originOf(f, track) != "file://"+want || !exists(want) || exists(local(f, "Channel")) {
		t.Fatalf("local track origin %q; file at the new place: %v", originOf(f, track), exists(want))
	}
	if localFile(f.app, f.reload(track), localRoots(f.app)) != want {
		t.Fatal("the local track cannot be found after the rename")
	}
	if localFile(f.app, f.reload(downloaded), localRoots(f.app)) != filepath.Join(f.root, "Renamed", "Downloaded", "01 - Song.m4a") {
		t.Fatal("the downloaded track cannot be found after the rename")
	}

	if err := EditArtist(f.app, f.artist.Id, nil, nil); err != nil {
		t.Fatalf("an empty edit should do nothing: %v", err)
	}
	empty := " "
	if err := EditArtist(f.app, f.artist.Id, &empty, nil); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("empty name: got %v, want an invalid edit", err)
	}
}

func TestRenamingAnArtistOntoAnotherAnswersWithThatArtistAndTouchesNothing(t *testing.T) {
	f := newRegroupFixture(t)
	taken := f.artistNamed("Taken")
	album := f.album("Album")
	track := f.localTrack(album, "One", "Channel/Album/01.flac")

	name := "Taken"
	err := EditArtist(f.app, f.artist.Id, &name, nil)
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Code != ConflictArtistExists || conflict.ID != taken.Id {
		t.Fatalf("got %v, want an artist_exists conflict on %s", err, taken.Id)
	}
	if f.reload(f.artist).GetString("name") != "Channel" || !exists(local(f, "Channel/Album/01.flac")) || originOf(f, track) != "file://"+local(f, "Channel/Album/01.flac") {
		t.Fatal("a refused rename changed the artist, a folder or an origin")
	}
}

func TestMergingArtistsMovesCreditsFoldersAndRatings(t *testing.T) {
	f := newRegroupFixture(t)
	from, into, guest := f.artist, f.artistNamed("Main"), f.artistNamed("Guest")
	shared := f.albumBy("Shared", from, guest)
	mine := f.albumBy("Mine", into)
	both := f.albumBy("Both", into, from)
	sharedTrack := f.localTrack(shared, "A", "Channel/Shared/a.flac")
	mineTrack := f.localTrack(mine, "B", "Main/Mine/b.flac")
	bothTrack := f.localTrack(both, "C", "Channel/Both/c.flac")
	bothTrack.Set("artists", []string{from.Id, into.Id})
	f.save(bothTrack)
	downloaded := f.track(f.album("Downloaded"), "Song", nil)
	writeFile(t, local(f, "Main/Shared/stranger.flac"))

	rating := func(artist *core.Record, user, value string) {
		c, _ := f.app.FindCollectionByNameOrId("artist_ratings")
		r := core.NewRecord(c)
		r.Set("user", user)
		r.Set("value", value)
		r.Set("artist", artist.Id)
		f.save(r)
	}
	rating(from, "u1", "like")
	rating(from, "u2", "like")
	rating(into, "u2", "dislike")

	if err := MergeArtists(f.app, from.Id, into.Id); err != nil {
		t.Fatal(err)
	}

	if _, err := f.app.FindRecordById("artists", from.Id); err == nil {
		t.Fatal("the merged artist is still there")
	}
	if got := credits(f, shared); !slices.Equal(got, []string{into.Id, guest.Id}) {
		t.Fatalf("shared album credits = %v, want [Main, Guest]: the artist takes the place of the one it replaces", got)
	}
	if got := credits(f, both); !slices.Equal(got, []string{into.Id}) {
		t.Fatalf("an album crediting both = %v, want the artist once", got)
	}
	if got := credits(f, sharedTrack); !slices.Equal(got, []string{into.Id, guest.Id}) {
		t.Fatalf("track credits = %v", got)
	}
	if got := credits(f, bothTrack); !slices.Equal(got, []string{into.Id}) {
		t.Fatalf("a track crediting both = %v, want the artist once", got)
	}
	if got := credits(f, downloaded); !slices.Equal(got, []string{into.Id}) {
		t.Fatalf("downloaded track credits = %v", got)
	}
	if got := credits(f, mineTrack); !slices.Equal(got, []string{into.Id}) {
		t.Fatalf("an untouched track changed credits: %v", got)
	}

	for track, rel := range map[*core.Record]string{sharedTrack: "Main/Shared/a.flac", bothTrack: "Main/Both/c.flac"} {
		if originOf(f, track) != "file://"+local(f, rel) || !exists(local(f, rel)) {
			t.Fatalf("%s did not follow its folder to %s", track.GetString("title"), rel)
		}
	}
	if !exists(local(f, "Main/Shared/stranger.flac")) || !exists(local(f, "Main/Mine/b.flac")) {
		t.Fatal("merging folders lost a file")
	}
	if exists(local(f, "Channel")) {
		t.Fatal("the merged artist's folder was left behind")
	}
	if got := localFile(f.app, f.reload(downloaded), localRoots(f.app)); got != filepath.Join(f.root, "Main", "Downloaded", "01 - Song.m4a") {
		t.Fatalf("the downloaded track is found at %q", got)
	}

	ratings, err := f.app.FindRecordsByFilter("artist_ratings", "artist = {:a}", "", 0, 0, map[string]any{"a": into.Id})
	if err != nil || len(ratings) != 2 {
		t.Fatalf("ratings on the kept artist = %d (%v), want 2", len(ratings), err)
	}
	for _, r := range ratings {
		if want := map[string]string{"u1": "like", "u2": "dislike"}[r.GetString("user")]; r.GetString("value") != want {
			t.Fatalf("%s's rating = %s, want %s: an existing rating wins", r.GetString("user"), r.GetString("value"), want)
		}
	}
	if left, _ := f.app.FindRecordsByFilter("artist_ratings", "artist = {:a}", "", 0, 0, map[string]any{"a": from.Id}); len(left) != 0 {
		t.Fatal("the merged artist's ratings were left behind")
	}
}

func TestMergingArtistsRefusesAFileBothHaveAndChangesNothing(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	album := f.album("Shared")
	track := f.localTrack(album, "A", "Channel/Shared/a.flac")
	writeFile(t, local(f, "Main/Shared/a.flac"))

	if err := MergeArtists(f.app, f.artist.Id, into.Id); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("got %v, want ErrNameTaken", err)
	}
	if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil {
		t.Fatalf("the artist was deleted by a refused merge: %v", err)
	}
	if !slices.Equal(credits(f, album), []string{f.artist.Id}) || originOf(f, track) != "file://"+local(f, "Channel/Shared/a.flac") || !exists(local(f, "Channel/Shared/a.flac")) {
		t.Fatal("a refused merge changed credits, an origin or a file")
	}

	if err := MergeArtists(f.app, into.Id, into.Id); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("merging into itself: got %v, want an invalid edit", err)
	}
	if err := MergeArtists(f.app, f.artist.Id, "nosuchartist"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("merging into nothing: got %v, want ErrNotFound", err)
	}
}

func TestMergingArtistsIntoOneWithoutAFolderRenamesTheFolder(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	track := f.localTrack(f.album("Album"), "A", "Channel/Album/a.flac")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	if want := local(f, "Main/Album/a.flac"); originOf(f, track) != "file://"+want || !exists(want) {
		t.Fatalf("origin %q", originOf(f, track))
	}
	if _, err := os.Stat(local(f, "Channel")); !os.IsNotExist(err) {
		t.Fatal("the old folder is still there")
	}
}

func setLocalPath(f *regroupFixture, path string) {
	f.t.Helper()
	cfg, err := f.app.FindFirstRecordByFilter("provider_config", "type = 'local'")
	if err != nil {
		f.t.Fatal(err)
	}
	cfg.Set("config", map[string]any{"path": path})
	f.save(cfg)
}

func relativeLocalRoot(f *regroupFixture) {
	f.t.Helper()
	base := f.t.TempDir()
	f.t.Chdir(base)
	f.localRoot = filepath.Join(base, "music")
	setLocalPath(f, "music")
}

func (f *regroupFixture) downloadedBy(album, artist *core.Record, number int, title string) *core.Record {
	c, _ := f.app.FindCollectionByNameOrId("tracks")
	r := core.NewRecord(c)
	r.Set("title", title)
	r.Set("origin", "https://youtu.be/"+artist.Id+title)
	r.Set("source", "youtube")
	r.Set("availability", AvailabilityFile)
	r.Set("duration", 200)
	r.Set("album", album.Id)
	r.Set("artists", []string{artist.Id})
	f.save(r)
	writeFile(f.t, filepath.Join(f.root, sanitizeFilename(artist.GetString("name")), AlbumDirectoryName(album), fmt.Sprintf("%02d - %s.m4a", number, title)))
	return r
}

func TestAlbumEditConflictDoesNotDependOnTheSelectionOrder(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	byChannel, byOther := f.album("Live"), f.albumBy("Live", other)

	third := f.artistNamed("Third")
	for _, ids := range [][]string{{byChannel.Id, byOther.Id}, {byOther.Id, byChannel.Id}} {
		for artist, owner := range map[string]string{other.Id: byOther.Id, third.Id: min(byChannel.Id, byOther.Id)} {
			err := EditAlbums(f.app, ids, AlbumEdit{Artists: []string{artist}})
			var conflict *ConflictError
			if !errors.As(err, &conflict) || conflict.Code != ConflictAlbumExists || conflict.ID != owner {
				t.Fatalf("selection %v, artist %s: got %v, want an album_exists conflict on %s", ids, artist, err, owner)
			}
		}
	}
	if !slices.Equal(credits(f, byChannel), []string{f.artist.Id}) || !slices.Equal(credits(f, byOther), []string{other.Id}) {
		t.Fatal("a refused edit changed credits")
	}

	if err := EditAlbums(f.app, []string{byChannel.Id, byOther.Id}, AlbumEdit{Year: SetTo(2001)}); err != nil {
		t.Fatalf("an edit leaving every album's identity alone was refused: %v", err)
	}
}

func TestAlbumEditRewritesOriginsUnderARelativeLocalFolder(t *testing.T) {
	f := newRegroupFixture(t)
	relativeLocalRoot(f)
	album := f.album("Old")
	track := f.localTrack(album, "One", "Channel/Old/01.flac")

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/New/01.flac")
	if originOf(f, track) != "file://"+want || !exists(want) || localFile(f.app, f.reload(track), localRoots(f.app)) != want {
		t.Fatalf("origin %q; the track cannot be found where its folder went", originOf(f, track))
	}
}

func TestMergingArtistsRefusesTracksThatWouldPlayTheSameFile(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
	theirs := f.downloadedBy(intoLive, into, 2, "Song")

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil {
		t.Fatalf("a refused merge deleted the artist: %v", err)
	}
	if !slices.Equal(credits(f, mine), []string{f.artist.Id}) || !slices.Equal(credits(f, theirs), []string{into.Id}) {
		t.Fatal("a refused merge changed credits")
	}
	if !exists(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")) || !exists(filepath.Join(f.root, "Main", "Live", "02 - Song.m4a")) {
		t.Fatal("a refused merge moved a file")
	}
}

func TestMergingArtistsChecksIncomingFilesAgainstANestedDownloadRoot(t *testing.T) {
	f := newRegroupFixture(t)
	f.localRoot = filepath.Dir(f.root)
	setLocalPath(f, f.localRoot)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	localSong := f.localTrack(fromLive, "Song", filepath.Join(filepath.Base(f.root), "Channel", "Live", "01 - Song.flac"))
	f.downloadedBy(intoLive, into, 2, "Song")

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want the incoming local recording's playback collision refused", err)
	}
	if !exists(local(f, filepath.Join(filepath.Base(f.root), "Channel", "Live", "01 - Song.flac"))) || exists(filepath.Join(f.root, "Main", "Live", "01 - Song.flac")) {
		t.Fatal("a refused merge moved the local recording")
	}
	if got := f.reload(localSong).GetString("album"); got != fromLive.Id {
		t.Fatalf("a refused merge changed the local track's album to %q", got)
	}
}

func TestMergingArtistsMergesFoldersWhoseTracksKeepTheirOwnFile(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
	theirs := f.downloadedBy(intoLive, into, 2, "Other Song")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	for track, want := range map[*core.Record]string{mine: "01 - Song.m4a", theirs: "02 - Other Song.m4a"} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != filepath.Join(f.root, "Main", "Live", want) {
			t.Fatalf("%s is found at %q", track.GetString("title"), got)
		}
	}
}

func TestPlanningFolderMergesCombinesDistinctFilesFromAllSources(t *testing.T) {
	root := t.TempDir()
	one, two, into := filepath.Join(root, "One"), filepath.Join(root, "Two"), filepath.Join(root, "Into")
	writeFile(t, filepath.Join(one, "nested", "a.flac"))
	writeFile(t, filepath.Join(two, "nested", "b.flac"))

	moves, err := planFolderMerges([]folderMerge{{root: root, from: one, to: into}, {root: root, from: two, to: into}})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkDestinations(moves); err != nil {
		t.Fatalf("the merge planned duplicate destinations: %v", err)
	}
	if err := applyMoves(moves); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.flac", "b.flac"} {
		if !exists(filepath.Join(into, "nested", name)) {
			t.Fatalf("%s did not merge into the shared nested destination", name)
		}
	}
}

func TestPlanningFolderMergesRefusesCrossSourceFilenameCollisionsBeforeMoving(t *testing.T) {
	root := t.TempDir()
	one, two, into := filepath.Join(root, "One"), filepath.Join(root, "Two"), filepath.Join(root, "Into")
	writeFile(t, filepath.Join(one, "first.flac"))
	writeFile(t, filepath.Join(one, "nested", "same.flac"))
	writeFile(t, filepath.Join(two, "nested", "same.flac"))

	moves, err := planFolderMerges([]folderMerge{{root: root, from: one, to: into}, {root: root, from: two, to: into}})
	if !errors.Is(err, ErrNameTaken) || moves != nil {
		t.Fatalf("got moves %+v and error %v, want a preflight collision", moves, err)
	}
	if exists(into) || !exists(filepath.Join(one, "first.flac")) || !exists(filepath.Join(two, "nested", "same.flac")) {
		t.Fatal("a refused merge changed a source or created its destination")
	}
}

func TestMergingArtistsDoesNotFollowDirectorySymlinksOutOfTheLibrary(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	album := f.album("Album")
	track := f.localTrack(album, "A", "Channel/Album/a.flac")
	outside := t.TempDir()
	if err := os.MkdirAll(local(f, "Main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, local(f, "Main/Album")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := MergeArtists(f.app, f.artist.Id, into.Id); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("got %v, want ErrNameTaken", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("a file was moved out of the library")
	}
	if !exists(local(f, "Channel/Album/a.flac")) || originOf(f, track) != "file://"+local(f, "Channel/Album/a.flac") {
		t.Fatal("a refused merge changed a file or an origin")
	}
}

func TestRootOfMatchesRootsEndingWithASeparator(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, "/")

	if got := rootOf(f.app, "/Artist/Album/01.flac"); got != "/" {
		t.Fatalf("rootOf = %q, want /", got)
	}
	if got := rootOf(f.app, "/"); got != "/" {
		t.Fatalf("rootOf of the root itself = %q", got)
	}
	if pathUnder("/music", "/music2/a.flac") || !pathUnder("/music", "/music/a.flac") {
		t.Fatal("a folder sharing only a name prefix must not count as under the root")
	}
}

func TestMovedLocalTrackKeepsTheOriginSpellingOfASymlinkedRoot(t *testing.T) {
	f := newRegroupFixture(t)
	base := t.TempDir()
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	mkdirs(t, real)
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	f.localRoot = link
	setLocalPath(f, link)
	from, to := f.album("Old"), f.album("New")
	track := f.localTrack(from, "One", "Channel/Old/01.flac")

	if err := f.moveTo(to.Id, track); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(link, "Channel", "New", "01.flac")
	if got := originOf(f, track); got != "file://"+want {
		t.Fatalf("origin = %q, want the spelling of the configured root %q", got, "file://"+want)
	}
	if got := localFile(f.app, f.reload(track), localRoots(f.app)); got == "" || !exists(got) {
		t.Fatalf("the moved track cannot be found: %q", got)
	}
}

func TestAlbumMoveRefusesAnArtistFolderThatLeavesTheLibrary(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Album")
	track := f.localTrack(album, "One", "Channel/Album/01.flac")
	outside := t.TempDir()
	if err := os.Symlink(outside, local(f, "Other")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("a file was moved out of the library")
	}
	if !exists(local(f, "Channel/Album/01.flac")) || originOf(f, track) != "file://"+local(f, "Channel/Album/01.flac") {
		t.Fatal("a refused edit changed a file or an origin")
	}
}

func TestAlbumMoveFollowsAnArtistFolderAliasInsideTheLibrary(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Album")
	track := f.localTrack(album, "One", "Channel/Album/01.flac")
	mkdirs(t, local(f, "Real"))
	if err := os.Symlink(local(f, "Real"), local(f, "Other")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); err != nil {
		t.Fatalf("an alias resolving inside the library was refused: %v", err)
	}
	if !exists(local(f, "Real/Album/01.flac")) {
		t.Fatal("the album did not follow the alias")
	}

	renamed := "Renamed"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &renamed}); err != nil {
		t.Fatal(err)
	}
	if want := local(f, "Real/Renamed/01.flac"); originOf(f, track) != "file://"+want || !exists(want) {
		t.Fatalf("origin %q after renaming the album through its alias, want it to follow the file to %s", originOf(f, track), want)
	}

	into := f.album("Into")
	if err := f.moveTo(into.Id, track); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/Into/01.flac")
	if originOf(f, track) != "file://"+want || !exists(want) {
		t.Fatalf("origin %q after a second move, want it to follow the file to %s", originOf(f, track), want)
	}
}

func TestAnArtistChangeRefusesToMoveDownloadsOutOfTheirCreditsFolder(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	other := f.artistNamed("Other")
	album := f.album("Old")
	f.track(album, "Song", nil)

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !f.file("Old", "Song") || !slices.Equal(credits(f, album), []string{f.artist.Id}) {
		t.Fatal("a refused edit moved the download or changed the credit")
	}
}

func TestMergingRefusesASourceFolderThatHoldsAnotherArtistsDownloads(t *testing.T) {
	f := newRegroupFixture(t)
	from, sharing, into := f.artistNamed("A:B"), f.artistNamed("A_B"), f.artistNamed("Main")
	album := f.albumBy("Album", sharing)
	f.downloadedBy(album, sharing, 1, "Song")

	if err := MergeArtists(f.app, from.Id, into.Id); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !exists(filepath.Join(f.root, "A_B", "Album", "01 - Song.m4a")) || exists(filepath.Join(f.root, "Main")) {
		t.Fatal("a refused merge moved the other artist's download")
	}
	if _, err := f.app.FindRecordById("artists", from.Id); err != nil {
		t.Fatal("a refused merge deleted the artist")
	}
}

func TestRenamingAnAlbumRefusesDownloadsThatWouldPlayAnotherAlbumsTrack(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	live, archive := f.album("Live"), f.albumBy("Archive", other)
	f.downloadedBy(live, f.artist, 1, "Song")
	streamed := f.downloadedBy(archive, f.artist, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "Channel", "Archive")); err != nil {
		t.Fatal(err)
	}

	name := "Archive"
	err := EditAlbums(f.app, []string{live.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(live).GetString("name") != "Live" || !f.file("Live", "Song") {
		t.Fatal("a refused rename changed the album or moved its downloads")
	}

	streamed.Set("title", "Other Song")
	f.save(streamed)
	if err := EditAlbums(f.app, []string{live.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename onto distinct playback keys was refused: %v", err)
	}
	if !f.file("Archive", "Song") {
		t.Fatal("the downloads did not follow the rename")
	}
}

func TestAlbumEditRefusesAFolderThatWouldHaveToMoveToTwoPlaces(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	f.localRoot = f.root
	other := f.artistNamed("Other")
	album := f.album("Old")
	f.track(album, "Song", nil)
	one := f.localTrack(album, "One", "Channel/Old/02.flac")

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name, Artists: []string{other.Id}}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if f.reload(album).GetString("name") != "Old" || !f.file("Old", "Song") || originOf(f, one) != "file://"+local(f, "Channel/Old/02.flac") {
		t.Fatal("a refused edit changed the album, a file or an origin")
	}

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename sending both kinds of files to one place was refused: %v", err)
	}
	if !f.file("New", "Song") || originOf(f, one) != "file://"+local(f, "Channel/New/02.flac") {
		t.Fatal("the files did not follow the rename")
	}
}

func TestMergingArtistsRefusesTracksOfAnArtistSharingTheTargetFolder(t *testing.T) {
	f := newRegroupFixture(t)
	into, third := f.artistNamed("Ma_in"), f.artistNamed("Ma:in")
	fromLive, thirdLive := f.album("Live"), f.albumBy("Live", third)
	mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
	theirs := f.downloadedBy(thirdLive, third, 2, "Song")

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !slices.Equal(credits(f, mine), []string{f.artist.Id}) || !slices.Equal(credits(f, theirs), []string{third.Id}) {
		t.Fatal("a refused merge changed credits")
	}
	if !exists(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")) {
		t.Fatal("a refused merge moved a file")
	}

	mine.Set("title", "Other Song")
	f.save(mine)
	if err := os.Rename(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a"), filepath.Join(f.root, "Channel", "Live", "01 - Other Song.m4a")); err != nil {
		t.Fatal(err)
	}
	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatalf("a merge onto distinct playback keys was refused: %v", err)
	}
}

func TestRenamingAndRecreditingAnAlbumRefusesToStrandDownloadsInAFolderOfTheSameName(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	f.localRoot = f.root
	other := f.artistNamed("Other")
	downloaded, onlyLocal := f.album("A:B"), f.album("C:D")
	f.track(downloaded, "Song", nil)
	one := f.localTrack(onlyLocal, "One", "Channel/C_D/01.flac")

	name := "A?B"
	if err := EditAlbums(f.app, []string{downloaded.Id}, AlbumEdit{Name: &name, Artists: []string{other.Id}}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if f.reload(downloaded).GetString("name") != "A:B" || !exists(filepath.Join(f.root, "Channel", "A_B", "01 - Song.m4a")) {
		t.Fatal("a refused edit changed the album or moved its download")
	}

	localName := "C?D"
	if err := EditAlbums(f.app, []string{onlyLocal.Id}, AlbumEdit{Name: &localName, Artists: []string{other.Id}}); err != nil {
		t.Fatalf("the same edit on a folder of local tracks was refused: %v", err)
	}
	if want := local(f, "Other/C_D/01.flac"); originOf(f, one) != "file://"+want || !exists(want) {
		t.Fatalf("origin %q, want the folder moved to %s", originOf(f, one), want)
	}
}

func TestRenamingAnArtistRefusesToMoveAFolderAnotherArtistsDownloadsAreIn(t *testing.T) {
	f := newRegroupFixture(t)
	from, sharing, solo := f.artistNamed("A:B"), f.artistNamed("A_B"), f.artistNamed("Solo")
	f.downloadedBy(f.albumBy("Album", sharing), sharing, 1, "Song")
	f.downloadedBy(f.albumBy("Single", solo), solo, 1, "Song")

	name := "Renamed"
	if err := EditArtist(f.app, from.Id, &name, nil); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if !exists(filepath.Join(f.root, "A_B", "Album", "01 - Song.m4a")) || f.reload(from).GetString("name") != "A:B" {
		t.Fatal("a refused rename moved the other artist's download or renamed the artist")
	}

	soloName := "Solo Renamed"
	if err := EditArtist(f.app, solo.Id, &soloName, nil); err != nil {
		t.Fatalf("an unshared folder was refused: %v", err)
	}
	if !exists(filepath.Join(f.root, "Solo Renamed", "Single", "01 - Song.m4a")) {
		t.Fatal("the unshared folder did not follow the rename")
	}
}

func TestRenamingAnAlbumRefusesDownloadsThatWouldPlayATrackThroughAnArtistAlias(t *testing.T) {
	f := newRegroupFixture(t)
	alias := f.artistNamed("Alias")
	live, archive := f.album("Live"), f.albumBy("Archive", alias)
	f.downloadedBy(live, f.artist, 1, "Song")
	if err := os.Symlink(filepath.Join(f.root, "Channel"), filepath.Join(f.root, "Alias")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	streamed := f.downloadedBy(archive, alias, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "Channel", "Archive")); err != nil {
		t.Fatal(err)
	}

	name := "Archive"
	err := EditAlbums(f.app, []string{live.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(live).GetString("name") != "Live" || !f.file("Live", "Song") {
		t.Fatal("a refused rename changed the album or moved its downloads")
	}
}

func TestRenamingAnAlbumRefusesDownloadsThatWouldPlayATrackThroughAnAlbumAlias(t *testing.T) {
	f := newRegroupFixture(t)
	live, aliased := f.album("Live"), f.album("Alias")
	own := f.downloadedBy(live, f.artist, 1, "Song")
	streamed := f.downloadedBy(aliased, f.artist, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	link := filepath.Join(f.root, "Channel", "Alias")
	if err := os.RemoveAll(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Archive", link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "Archive"
	err := EditAlbums(f.app, []string{live.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(live).GetString("name") != "Live" || f.reload(aliased).GetString("name") != "Alias" || !f.file("Live", "Song") {
		t.Fatal("a refused rename changed an album or moved a download")
	}
	if target, err := os.Readlink(link); err != nil || target != "Archive" || exists(filepath.Join(f.root, "Channel", "Archive")) {
		t.Fatal("a refused rename created the alias's target")
	}
	if f.reload(own).GetString("availability") != AvailabilityFile || f.reload(streamed).GetString("availability") != AvailabilityStream {
		t.Fatal("a refused rename changed a track")
	}
}

func TestRenamingAnArtistRefusesFilesThatWouldReplaceAnotherArtistsRecording(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("A:B")
	own := f.downloadedBy(f.album("Live"), f.artist, 1, "Song")
	streamed := f.downloadedBy(f.albumBy("Live", other), other, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "A_B")); err != nil {
		t.Fatal(err)
	}

	name := "A_B"
	err := EditArtist(f.app, f.artist.Id, &name, nil)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(f.artist).GetString("name") != "Channel" || !exists(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")) || !slices.Equal(credits(f, own), []string{f.artist.Id}) {
		t.Fatal("a refused rename changed the artist, a file or a credit")
	}

	streamed.Set("title", "Other Song")
	f.save(streamed)
	if err := EditArtist(f.app, f.artist.Id, &name, nil); err != nil {
		t.Fatalf("a rename no other artist's track matches was refused: %v", err)
	}
	if !exists(filepath.Join(f.root, "A_B", "Live", "01 - Song.m4a")) {
		t.Fatal("the folder did not follow the rename")
	}
}

func TestRenamingAnArtistRefusesAFolderAnotherArtistReachesThroughAnAlias(t *testing.T) {
	for _, renamed := range []string{"Real", "Alias"} {
		t.Run(renamed, func(t *testing.T) {
			f := newRegroupFixture(t)
			real, alias := f.artistNamed("Real"), f.artistNamed("Alias")
			own := f.downloadedBy(f.albumBy("Album", real), real, 1, "Song")
			link := filepath.Join(f.root, "Alias")
			if err := os.Symlink("Real", link); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			theirs := f.downloadedBy(f.albumBy("Other", alias), alias, 1, "Song")

			name := renamed + " Renamed"
			if err := EditArtist(f.app, map[string]*core.Record{"Real": real, "Alias": alias}[renamed].Id, &name, nil); !errors.Is(err, ErrInvalidEdit) {
				t.Fatalf("got %v, want a refusal", err)
			}
			if f.reload(real).GetString("name") != "Real" || f.reload(alias).GetString("name") != "Alias" {
				t.Fatal("a refused rename changed an artist")
			}
			if !slices.Equal(credits(f, own), []string{real.Id}) || !slices.Equal(credits(f, theirs), []string{alias.Id}) {
				t.Fatal("a refused rename changed credits")
			}
			if !exists(filepath.Join(f.root, "Real", "Album", "01 - Song.m4a")) || !exists(filepath.Join(f.root, "Real", "Other", "01 - Song.m4a")) || exists(filepath.Join(f.root, name)) {
				t.Fatal("a refused rename moved a folder")
			}
			if target, err := os.Readlink(link); err != nil || target != "Real" {
				t.Fatal("a refused rename moved the alias")
			}
		})
	}
}

func TestMergingArtistsRefusesTracksOfAnArtistReachedThroughAnAliasOfTheTargetFolder(t *testing.T) {
	f := newRegroupFixture(t)
	into, alias := f.artistNamed("Main"), f.artistNamed("Alias")
	mkdirs(t, filepath.Join(f.root, "Main"))
	link := filepath.Join(f.root, "Alias")
	if err := os.Symlink("Main", link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	mine := f.downloadedBy(f.album("Live"), f.artist, 1, "Song")
	theirs := f.downloadedBy(f.albumBy("Live", alias), alias, 2, "Song")

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil {
		t.Fatalf("a refused merge deleted the artist: %v", err)
	}
	if !slices.Equal(credits(f, mine), []string{f.artist.Id}) || !slices.Equal(credits(f, theirs), []string{alias.Id}) {
		t.Fatal("a refused merge changed credits")
	}
	if !exists(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")) || !exists(filepath.Join(f.root, "Main", "Live", "02 - Song.m4a")) {
		t.Fatal("a refused merge moved a file")
	}
	if target, err := os.Readlink(link); err != nil || target != "Main" {
		t.Fatal("a refused merge moved the alias")
	}

	theirs.Set("title", "Other Song")
	f.save(theirs)
	if err := os.Rename(filepath.Join(f.root, "Main", "Live", "02 - Song.m4a"), filepath.Join(f.root, "Main", "Live", "02 - Other Song.m4a")); err != nil {
		t.Fatal(err)
	}
	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatalf("a merge onto distinct playback titles was refused: %v", err)
	}
}

func TestRenamingAnAlbumMovesAFolderReachedThroughTwoRootsOnce(t *testing.T) {
	f := newRegroupFixture(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(f.root, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	setLocalPath(f, link)
	f.localRoot = link
	album := f.album("Old")
	one := f.localTrack(album, "One", "Channel/Old/01.flac")
	f.track(album, "Song", nil)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a folder reached through two roots was moved twice: %v", err)
	}
	if !exists(filepath.Join(f.root, "Channel", "New", "01.flac")) || !f.file("New", "Song") || exists(filepath.Join(f.root, "Channel", "Old")) {
		t.Fatal("the folder did not move once")
	}
	if want := "file://" + filepath.Join(link, "Channel", "New", "01.flac"); originOf(f, one) != want {
		t.Fatalf("origin %q, want the spelling of its root %q", originOf(f, one), want)
	}
}

func TestAnArtistChangeRefusesLocalFilesThatWouldReplaceARemoteTracksRecording(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("A:B")
	one := f.localTrack(album, "One", "Channel/A_B/01 - Song.flac")
	streamed := f.downloadedBy(f.albumBy("A_B", other), other, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "Other")); err != nil {
		t.Fatal(err)
	}

	err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !slices.Equal(credits(f, album), []string{f.artist.Id}) || !exists(local(f, "Channel/A_B/01 - Song.flac")) || originOf(f, one) != "file://"+local(f, "Channel/A_B/01 - Song.flac") {
		t.Fatal("a refused edit changed the credit, the file or its origin")
	}

	streamed.Set("title", "Other Song")
	f.save(streamed)
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); err != nil {
		t.Fatalf("a move no remote track matches was refused: %v", err)
	}
	if !exists(local(f, "Other/A_B/01 - Song.flac")) {
		t.Fatal("the local file did not follow the credit")
	}
}

func TestRenamingAndRecreditingAnAlbumIgnoresAStreamedTrackWithoutAFile(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	f.localRoot = f.root
	other := f.artistNamed("Other")
	album := f.album("Old")
	streamed := f.track(album, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Old", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	one := f.localTrack(album, "One", "Channel/Old/02.flac")

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name, Artists: []string{other.Id}}); err != nil {
		t.Fatalf("a streamed track with no file demanded a second move: %v", err)
	}
	if want := local(f, "Other/New/02.flac"); !exists(want) || originOf(f, one) != "file://"+want {
		t.Fatal("the local file did not follow the edit")
	}
}

func TestRenamingAnAlbumFollowsAnOriginThroughASymlinkOutsideItsFolder(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	one := f.localTrack(album, "One", "Channel/Old/01.flac")
	two := f.localTrack(f.album("Elsewhere"), "Two", "Channel/Elsewhere/02.flac")
	mkdirs(t, local(f, "Other"))
	for track, link := range map[*core.Record]string{one: "reaches-in.flac", two: "stays-out.flac"} {
		target := strings.TrimPrefix(track.GetString("origin"), "file://")
		if err := os.Symlink(target, local(f, "Other/"+link)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		track.Set("origin", "file://"+local(f, "Other/"+link))
		f.save(track)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/New/01.flac")
	if got := localFile(f.app, f.reload(one), localRoots(f.app)); got != want || originOf(f, one) != "file://"+want {
		t.Fatalf("origin %q, found at %q, want it to follow the file to %s", originOf(f, one), got, want)
	}
	if originOf(f, two) != "file://"+local(f, "Other/stays-out.flac") {
		t.Fatal("an origin resolving outside the moved folder was rewritten")
	}
}

func TestRenamingAnAlbumRefusesToTakeAwayARecordingAnotherAlbumsTrackPlaysThroughALink(t *testing.T) {
	f := newRegroupFixture(t)
	old, other := f.album("Old"), f.album("Other")
	f.track(old, "Song", nil)
	retained := f.track(other, "Encore", nil)
	link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "Channel", "Old", "01 - Song.m4a"), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "New"
	err := EditAlbums(f.app, []string{old.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: the other album's track would lose its recording", err)
	}
	if !exists(filepath.Join(f.root, "Channel", "Old", "01 - Song.m4a")) || localFile(f.app, f.reload(retained), localRoots(f.app)) == "" {
		t.Fatal("a refused rename moved the folder")
	}

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := EditAlbums(f.app, []string{old.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename nothing depends on was refused: %v", err)
	}
}

func TestRenamingAlbumsRefusesToTakeAwayARecordingTheTrackOfAnUnrenamedEditedAlbumPlaysThroughAnAlias(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	old, kept := f.album("Old"), f.albumBy("New", other)
	f.track(old, "Song", nil)
	encore := f.downloadedBy(kept, other, 1, "Encore")
	real, alias := filepath.Join(f.root, "Channel", "Old"), filepath.Join(f.root, "Other", "New")
	if err := os.Rename(filepath.Join(alias, "01 - Encore.m4a"), filepath.Join(real, "01 - Encore.m4a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "New"
	err := EditAlbums(f.app, []string{old.Id, kept.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: %s would lose its recording when the folder behind its alias moves", err, encore.GetString("title"))
	}
	if !exists(filepath.Join(real, "01 - Encore.m4a")) {
		t.Fatal("a refused edit moved the folder")
	}
}

func TestRenamingAnAlbumKeepsAnOriginWhoseChainPassesThroughALinkThatMoves(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	outer := f.localTrack(f.album("Elsewhere"), "Outer", "Channel/Elsewhere/02.flac")
	direct := f.localTrack(f.album("Elsewhere"), "Direct", "Channel/Elsewhere/03.flac")
	writeFile(t, local(f, "Shared/song.flac"))
	mkdirs(t, local(f, "Other"))
	links := [][2]string{
		{local(f, "Shared/song.flac"), local(f, "Channel/Old/inner.flac")},
		{local(f, "Channel/Old/inner.flac"), local(f, "Other/outer.flac")},
		{local(f, "Shared/song.flac"), local(f, "Other/direct.flac")},
	}
	for _, link := range links {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	for track, link := range map[*core.Record]string{outer: "outer.flac", direct: "direct.flac"} {
		track.Set("origin", "file://"+local(f, "Other/"+link))
		f.save(track)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Shared/song.flac")
	if got := localFile(f.app, f.reload(outer), localRoots(f.app)); got != want {
		t.Fatalf("the track whose chain went through the moved link plays %q (origin %q), want %q", got, originOf(f, outer), want)
	}
	if originOf(f, direct) != "file://"+local(f, "Other/direct.flac") {
		t.Fatal("an origin whose chain did not change was rewritten")
	}
}

func TestMovingAnAlbumRefusesAnAbsoluteLinkToAFileThatMovesWithIt(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Channel/Shared/real.flac"))
	if err := os.Symlink(local(f, "Channel/Shared/real.flac"), local(f, "Channel/Old/keeps.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(local(f, "Channel/Old/01.flac"), local(f, "Channel/Old/follows.flac")); err != nil {
		t.Fatal(err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the link would lead to a file that is no longer there", err)
	}
	if f.reload(album).GetString("name") != "Old" || !exists(local(f, "Channel/Old/follows.flac")) {
		t.Fatal("a refused rename changed the album or the folder")
	}

	if err := os.Remove(local(f, "Channel/Old/follows.flac")); err != nil {
		t.Fatal(err)
	}
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a link to a file that stays where it is was refused: %v", err)
	}
	if _, err := os.Stat(local(f, "Channel/New/keeps.flac")); err != nil {
		t.Errorf("the link to the shared file no longer leads anywhere: %v", err)
	}
}

func TestMovingAnAlbumRefusesALinkThatClimbsBackIntoIt(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	mkdirs(t, local(f, "Channel/Old/sub"))
	if err := os.Symlink("../../Old/01.flac", local(f, "Channel/Old/sub/back.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the link would climb back into the old folder", err)
	}
	if f.reload(album).GetString("name") != "Old" || !exists(local(f, "Channel/Old/01.flac")) {
		t.Fatal("a refused rename changed the album or the folder")
	}

	if err := os.Remove(local(f, "Channel/Old/sub/back.flac")); err != nil {
		t.Fatal(err)
	}
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename with no such link was refused: %v", err)
	}
}

func TestMovingAnAlbumRefusesARelativeLinkThatWouldPointElsewhere(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Channel/Sibling/real.flac"))
	if err := os.Symlink("../Sibling/real.flac", local(f, "Channel/Old/sibling.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink("01.flac", local(f, "Channel/Old/inner.flac")); err != nil {
		t.Fatal(err)
	}

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the folder would land beside no Sibling", err)
	}
	if !slices.Equal(credits(f, album), []string{f.artist.Id}) || !exists(local(f, "Channel/Old/sibling.flac")) || exists(local(f, "Other")) {
		t.Fatal("a refused move changed the credit or the folder")
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename that keeps the folder beside its siblings was refused: %v", err)
	}
	for _, link := range []string{"sibling.flac", "inner.flac"} {
		if _, err := os.Stat(local(f, "Channel/New/"+link)); err != nil {
			t.Errorf("%s no longer leads anywhere after the move: %v", link, err)
		}
	}
}

func TestRenamingAnArtistRefusesAFileItsStreamedTracksWouldPlay(t *testing.T) {
	f := newRegroupFixture(t)
	streamed := f.track(f.album("Live"), "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "Channel")); err != nil {
		t.Fatal(err)
	}
	stray := local(f, "A_B/Live/01 - Song.flac")
	writeFile(t, stray)

	name := "A_B"
	err := EditArtist(f.app, f.artist.Id, &name, nil)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(f.artist).GetString("name") != "Channel" || !exists(stray) {
		t.Fatal("a refused rename changed the artist or a file")
	}

	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	if err := EditArtist(f.app, f.artist.Id, &name, nil); err != nil {
		t.Fatalf("a rename no file stands in the way of was refused: %v", err)
	}
}

func TestAnArtistChangeRefusesAStrayFileThatWouldReplaceARemoteTracksRecording(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("A:B")
	f.localTrack(album, "One", "Channel/A_B/02.flac")
	writeFile(t, local(f, "Channel/A_B/01 - Song.flac"))
	streamed := f.downloadedBy(f.albumBy("A_B", other), other, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "Other")); err != nil {
		t.Fatal(err)
	}

	err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !slices.Equal(credits(f, album), []string{f.artist.Id}) || !exists(local(f, "Channel/A_B/01 - Song.flac")) {
		t.Fatal("a refused edit changed the credit or moved the file")
	}

	streamed.Set("title", "Other Song")
	f.save(streamed)
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); err != nil {
		t.Fatalf("a move no remote track matches was refused: %v", err)
	}
}

func TestRenamingAnAlbumFollowsAnOriginThroughADirectorySymlinkOutsideItsFolder(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	one := f.localTrack(album, "One", "Channel/Old/01.flac")
	two := f.localTrack(f.album("Elsewhere"), "Two", "Channel/Elsewhere/02.flac")
	mkdirs(t, local(f, "Other"))
	for track, folder := range map[*core.Record][2]string{one: {"Channel/Old", "reaches-in"}, two: {"Channel/Elsewhere", "stays-out"}} {
		if err := os.Symlink(local(f, folder[0]), local(f, "Other/"+folder[1])); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		track.Set("origin", "file://"+filepath.Join(local(f, "Other/"+folder[1]), filepath.Base(strings.TrimPrefix(track.GetString("origin"), "file://"))))
		f.save(track)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/New/01.flac")
	if got := localFile(f.app, f.reload(one), localRoots(f.app)); got != want || originOf(f, one) != "file://"+want {
		t.Fatalf("origin %q, found at %q, want it to follow the file to %s", originOf(f, one), got, want)
	}
	if originOf(f, two) != "file://"+local(f, "Other/stays-out/02.flac") {
		t.Fatal("an origin resolving outside the moved folder was rewritten")
	}
}

func TestMergingArtistsRefusesFilesThatWouldReplaceARemoteTracksRecording(t *testing.T) {
	for name, targetFolder := range map[string]bool{"target folder absent": false, "target folder present": true} {
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			into := f.artistNamed("Main")
			writeFile(t, local(f, "Channel/Live/01 - Song.flac"))
			streamed := f.downloadedBy(f.albumBy("Live", into), into, 1, "Song")
			streamed.Set("availability", AvailabilityStream)
			f.save(streamed)
			if err := os.RemoveAll(filepath.Join(f.root, "Main")); err != nil {
				t.Fatal(err)
			}
			if targetFolder {
				mkdirs(t, local(f, "Main"))
			}

			err := MergeArtists(f.app, f.artist.Id, into.Id)
			if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
				t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
			}
			if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil || !exists(local(f, "Channel/Live/01 - Song.flac")) {
				t.Fatal("a refused merge deleted the artist or moved the file")
			}

			streamed.Set("title", "Other Song")
			f.save(streamed)
			if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
				t.Fatalf("a merge no remote track matches was refused: %v", err)
			}
			if !exists(local(f, "Main/Live/01 - Song.flac")) {
				t.Fatal("the file did not follow the merge")
			}
		})
	}
}

func TestRenamingAnAlbumRefusesAFileItsStreamedTracksWouldPlay(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	streamed := f.track(album, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Old", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(f.root, "Channel", "New", "01 - Song.flac")
	writeFile(t, stray)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the renamed track would play a file it does not own", err)
	}
	if f.reload(album).GetString("name") != "Old" {
		t.Fatal("a refused rename changed the album")
	}

	if err := os.RemoveAll(filepath.Dir(stray)); err != nil {
		t.Fatal(err)
	}
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename with nothing in the way was refused: %v", err)
	}
}

func TestMovingAlbumsRefusesAnAbsoluteLinkToAFileAnotherMovingAlbumTakesAway(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	first, second := f.album("First"), f.album("Second")
	f.localTrack(first, "One", "Channel/First/01.flac")
	f.localTrack(second, "Two", "Channel/Second/01.flac")
	if err := os.Symlink(local(f, "Channel/Second/01.flac"), local(f, "Channel/First/to-second.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	edit := AlbumEdit{Artists: []string{other.Id}}
	if err := EditAlbums(f.app, []string{first.Id, second.Id}, edit); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the link would lead to a file that moved elsewhere", err)
	}
	if !exists(local(f, "Channel/First/01.flac")) || exists(local(f, "Other")) {
		t.Fatal("a refused edit moved the folders")
	}

	if err := EditAlbums(f.app, []string{first.Id}, edit); err != nil {
		t.Fatalf("a link to a file that stays where it is was refused: %v", err)
	}
	if _, err := os.Stat(local(f, "Other/First/to-second.flac")); err != nil {
		t.Errorf("the link no longer leads anywhere: %v", err)
	}
}

func TestMergingArtistsRefusesARecordingAlreadyAtTheDestinationOfAStreamedTrack(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	streamed := f.track(f.album("Live"), "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.root, "Main", "Live", "01 - Song.flac"))

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil {
		t.Fatal("a refused merge deleted the artist")
	}

	if err := os.RemoveAll(filepath.Join(f.root, "Main")); err != nil {
		t.Fatal(err)
	}
	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatalf("a merge with no recording in the way was refused: %v", err)
	}
}

func TestMovingAnAlbumRefusesAnAbsoluteLinkWhoseTextPassesThroughItsOldFolder(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Channel/Shared/real.flac"))
	if err := os.Symlink("../Shared", local(f, "Channel/Old/alias")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(local(f, "Channel/Shared/real.flac"), local(f, "Channel/Old/direct.flac")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(local(f, "Channel/Old/alias/real.flac"), local(f, "Channel/Old/via.flac")); err != nil {
		t.Fatal(err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the link's text runs through a folder that is moving", err)
	}
	if f.reload(album).GetString("name") != "Old" || !exists(local(f, "Channel/Old/via.flac")) {
		t.Fatal("a refused rename changed the album or the folder")
	}

	if err := os.Remove(local(f, "Channel/Old/via.flac")); err != nil {
		t.Fatal(err)
	}
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("direct links to files that stay put were refused: %v", err)
	}
	if _, err := os.Stat(local(f, "Channel/New/direct.flac")); err != nil {
		t.Errorf("the direct link no longer leads anywhere: %v", err)
	}
}

func TestAlbumMoveRefusesAnArtistFolderAliasLeadingOutOfTheLibrary(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Album")
	f.localTrack(album, "One", "Channel/Album/01.flac")
	outside := filepath.Join(t.TempDir(), "Channel")
	if err := os.Rename(local(f, "Channel"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, local(f, "Channel")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the folder to move lies outside the library", err)
	}
	if !exists(filepath.Join(outside, "Album", "01.flac")) || exists(local(f, "Other")) {
		t.Fatal("a refused edit moved a folder into the library")
	}
}

func TestRenamingAnAlbumRefusesAFileOfAnotherAlbumItsFolderCarriesOntoAStreamedTrack(t *testing.T) {
	f := newRegroupFixture(t)
	moving, elsewhere, streamedAlbum := f.album("X"), f.album("Elsewhere"), f.album("A_B")
	f.localTrack(elsewhere, "Local", "Channel/X/01 - Song.flac")
	f.track(moving, "Own", nil)
	streamed := f.track(streamedAlbum, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.RemoveAll(filepath.Join(f.root, "Channel", "A_B")); err != nil {
		t.Fatal(err)
	}

	name := "A:B"
	err := EditAlbums(f.app, []string{moving.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/X/01 - Song.flac")) || f.reload(moving).GetString("name") != "X" {
		t.Fatal("a refused rename moved the folder or changed the album")
	}

	streamed.Set("title", "Other Song")
	f.save(streamed)
	if err := EditAlbums(f.app, []string{moving.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename no streamed track matches was refused: %v", err)
	}
}

func TestMergingArtistsJoinsTheAlbumsThatWouldShareAnIdentity(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
	theirs := f.downloadedBy(intoLive, into, 2, "Other Song")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	albums, err := f.app.FindRecordsByFilter("albums", "name = 'Live'", "", 0, 0)
	if err != nil || len(albums) != 1 || albums[0].Id != intoLive.Id {
		t.Fatalf("got %d albums named Live (%v), want the target's alone", len(albums), err)
	}
	for _, track := range []*core.Record{mine, theirs} {
		if got := f.reload(track).GetString("album"); got != intoLive.Id {
			t.Errorf("%s is in album %q, want the merged one", track.GetString("title"), got)
		}
	}
	if got := credits(f, intoLive); len(got) != 1 || got[0] != into.Id {
		t.Errorf("album credits = %v, want the target alone", got)
	}
}

func TestMovingAnAlbumAcceptsALinkWhoseTextStillReachesItsFileThroughALinkOfTheNewParent(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Shared/x.flac"))
	mkdirs(t, local(f, "Shared/deep"), local(f, "Other"))
	for _, via := range []string{"Channel/via", "Other/via"} {
		if err := os.Symlink(local(f, "Shared/deep"), local(f, via)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	if err := os.Symlink("../via/../x.flac", local(f, "Channel/Old/l.flac")); err != nil {
		t.Fatal(err)
	}

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); err != nil {
		t.Fatalf("a link that still reaches its file after the move was refused: %v", err)
	}
	if _, err := os.Stat(local(f, "Other/Old/l.flac")); err != nil {
		t.Errorf("the link no longer leads anywhere: %v", err)
	}
}

func TestMergingArtistsPlacesTheDownloadsOfAJoinedAlbumInTheSurvivorsFolder(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	fromLive.Set("videoOrigin", "https://youtu.be/video")
	f.save(fromLive)
	mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
	theirs := f.downloadedBy(intoLive, into, 2, "Other Song")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	for track, want := range map[*core.Record]string{mine: "01 - Song.m4a", theirs: "02 - Other Song.m4a"} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != filepath.Join(f.root, "Main", "Live", want) {
			t.Errorf("%s is found at %q, want it in the surviving album's folder", track.GetString("title"), got)
		}
	}
}

func TestMergingArtistsCombinesProjectedAlbumSourcesAtAnAbsentDestination(t *testing.T) {
	for _, tc := range []struct {
		name       string
		otherTitle string
		collision  bool
	}{{"distinct files", "Other Song", false}, {"filename collision", "Song", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRegroupFixture(t)
			into := f.artistNamed("Main")
			fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
			fromLive.Set("videoOrigin", "https://youtu.be/video")
			f.save(fromLive)
			mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
			theirs := f.downloadedBy(fromLive, into, 1, tc.otherTitle)
			destination := filepath.Join(f.root, "Main", AlbumDirectoryName(intoLive))
			if exists(destination) {
				t.Fatal("the destination must be absent for this regression")
			}

			err := MergeArtists(f.app, f.artist.Id, into.Id)
			if tc.collision {
				if !errors.Is(err, ErrNameTaken) {
					t.Fatalf("got %v, want the filename collision refused", err)
				}
				for _, track := range []*core.Record{mine, theirs} {
					artist := f.artist
					if track == theirs {
						artist = into
					}
					path := filepath.Join(f.root, sanitizeFilename(artist.GetString("name")), AlbumDirectoryName(fromLive), "01 - "+track.GetString("title")+".m4a")
					if !exists(path) {
						t.Fatalf("a refused merge moved %s", path)
					}
				}
				if exists(destination) {
					t.Fatal("a refused merge created the destination")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for track, title := range map[*core.Record]string{mine: "Song", theirs: "Other Song"} {
				want := filepath.Join(destination, "01 - "+title+".m4a")
				if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
					t.Fatalf("%s is found at %q, want %q", title, got, want)
				}
			}
		})
	}
}

func TestMovingAnAlbumRefusesAnAbsoluteLinkWhoseDotDotLeadsBackThroughALinkIntoIt(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Channel/Old/x.flac"))
	mkdirs(t, local(f, "Channel/Old/sub"))
	if err := os.Symlink("Old/sub", local(f, "Channel/Alias")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(local(f, "Channel/Alias")+"/../x.flac", local(f, "Channel/Old/l.flac")); err != nil {
		t.Fatal(err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the text runs through a link into the folder that moves", err)
	}
	if f.reload(album).GetString("name") != "Old" || !exists(local(f, "Channel/Old/x.flac")) {
		t.Fatal("a refused rename changed the album or the folder")
	}
}

func TestMergingArtistsMovesTheDownloadsOfAJoinedAlbumThatAGuestIsCreditedFor(t *testing.T) {
	f := newRegroupFixture(t)
	into, guest := f.artistNamed("Main"), f.artistNamed("Guest")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	fromLive.Set("videoOrigin", "https://youtu.be/video")
	f.save(fromLive)
	f.downloadedBy(intoLive, into, 2, "Other Song")
	guested := f.downloadedBy(fromLive, guest, 1, "Song")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	if got, want := localFile(f.app, f.reload(guested), localRoots(f.app)), filepath.Join(f.root, "Guest", "Live", "01 - Song.m4a"); got != want {
		t.Fatalf("the guest's track is found at %q, want %q in the surviving album's folder", got, want)
	}
}

func TestABatchConflictNamesTheAlbumThatAlreadyHoldsTheIdentity(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	holder := f.albumBy("Live", other)
	first, second := f.album("First"), f.album("Second")

	name := "Live"
	err := EditAlbums(f.app, []string{first.Id, second.Id}, AlbumEdit{Name: &name, Artists: []string{other.Id}})
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Code != ConflictAlbumExists || conflict.ID != holder.Id {
		t.Fatalf("got %v, want an album_exists conflict naming %s, the album that already holds the identity", err, holder.Id)
	}
}

func TestAlbumsThatOnlyDifferInCaseShareOneIdentityWhenRecreditedTogether(t *testing.T) {
	f := newRegroupFixture(t)
	one, two, target := f.artistNamed("One"), f.artistNamed("Two"), f.artistNamed("Target")
	live, shout := f.albumBy("Live", one), f.albumBy("LIVE", two)

	err := EditAlbums(f.app, []string{live.Id, shout.Id}, AlbumEdit{Artists: []string{target.Id}})
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Code != ConflictAlbumExists || conflict.ID != min(live.Id, shout.Id) {
		t.Fatalf("got %v, want an album_exists conflict: track creation counts Live and LIVE as one identity", err)
	}

	holder := f.albumBy("live", target)
	name := "Live"
	err = EditAlbums(f.app, []string{live.Id}, AlbumEdit{Name: &name, Artists: []string{target.Id}})
	if !errors.As(err, &conflict) || conflict.ID != holder.Id {
		t.Fatalf("got %v, want a conflict on %s, which holds the identity in another case", err, holder.Id)
	}

	lower := "live"
	if err := EditAlbums(f.app, []string{live.Id}, AlbumEdit{Name: &lower}); err != nil {
		t.Fatalf("a rename that only changes case, with no other holder, was refused: %v", err)
	}
}

func TestRenamingAnArtistRefusesToStrandAnotherArtistsTrackThatPlaysThroughAnAlbumAlias(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("B")
	release, theirs := f.album("Release"), f.albumBy("Release", other)
	f.track(release, "Song", nil)
	encore := f.downloadedBy(theirs, other, 1, "Encore")
	real, alias := filepath.Join(f.root, "Channel", "Release"), filepath.Join(f.root, "B", "Release")
	if err := os.Rename(filepath.Join(alias, "01 - Encore.m4a"), filepath.Join(real, "01 - Encore.m4a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "Renamed"
	err := EditArtist(f.app, f.artist.Id, &name, nil)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: %s would lose its recording through the alias", err, encore.GetString("title"))
	}
	if !exists(filepath.Join(real, "01 - Encore.m4a")) || f.reload(f.artist).GetString("name") != "Channel" {
		t.Fatal("a refused rename changed something")
	}
}

func TestRenamingAnAlbumRefusesToBreakAChainOfLinksARetainedTrackPlaysThrough(t *testing.T) {
	f := newRegroupFixture(t)
	old, other := f.album("Old"), f.album("Other")
	f.track(old, "Song", nil)
	retained := f.track(other, "Encore", nil)
	recording := filepath.Join(f.root, "Shared", "recording.m4a")
	writeFile(t, recording)
	hop := filepath.Join(f.root, "Channel", "Old", "hop.m4a")
	entry := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	for _, link := range [][2]string{{recording, hop}, {hop, entry}} {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}

	name := "New"
	err := EditAlbums(f.app, []string{old.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: %s plays through hop.m4a, which the rename moves", err, retained.GetString("title"))
	}
	if !exists(hop) {
		t.Fatal("a refused rename moved the folder")
	}
}

func TestRenamingAnArtistRefusesToStrandATrackThatPlaysARecordingThroughAnAliasedFolderAndALink(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("B")
	release, theirs := f.album("Release"), f.albumBy("Release", other)
	f.track(release, "Song", nil)
	f.downloadedBy(theirs, other, 1, "Encore")
	recording := filepath.Join(f.root, "Shared", "recording.m4a")
	writeFile(t, recording)
	real, alias := filepath.Join(f.root, "Channel", "Release"), filepath.Join(f.root, "B", "Release")
	if err := os.RemoveAll(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(recording, filepath.Join(real, "01 - Encore.m4a")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}

	name := "Renamed"
	if err := EditArtist(f.app, f.artist.Id, &name, nil); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: the alias would lead to a folder that is gone", err)
	}
	if f.reload(f.artist).GetString("name") != "Channel" {
		t.Fatal("a refused rename changed the artist")
	}
}

func TestRenamingAnAlbumKeepsAnOriginWhoseChainPassesThroughADirectoryLinkThatMoves(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	viaFile := f.localTrack(f.album("Elsewhere"), "ViaFile", "Channel/Elsewhere/02.flac")
	viaAlias := f.localTrack(f.album("Elsewhere"), "ViaAlias", "Channel/Elsewhere/03.flac")
	writeFile(t, local(f, "Shared/song.flac"))
	mkdirs(t, local(f, "Other"))
	for _, link := range [][2]string{
		{local(f, "Shared"), local(f, "Channel/Old/dir")},
		{local(f, "Channel/Old/dir/song.flac"), local(f, "Other/outer.flac")},
		{local(f, "Shared"), local(f, "Channel/Old/gateway")},
		{local(f, "Channel/Old/gateway"), local(f, "Other/alias")},
	} {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}
	viaFile.Set("origin", "file://"+local(f, "Other/outer.flac"))
	f.save(viaFile)
	viaAlias.Set("origin", "file://"+local(f, "Other/alias/song.flac"))
	f.save(viaAlias)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Shared/song.flac")
	for track, via := range map[*core.Record]string{viaFile: "a file link", viaAlias: "a folder link"} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
			t.Fatalf("the track reached through %s plays %q (origin %q), want %q", via, got, originOf(f, track), want)
		}
	}
}

func TestMergingArtistsRefusesGuestTracksOfTwoJoinedAlbumsThatWouldPlayOneRecording(t *testing.T) {
	f := newRegroupFixture(t)
	into, guest := f.artistNamed("Main"), f.artistNamed("Guest")
	f.albumBy("Live", into)
	first, second := f.album("Live"), f.album("Live")
	first.Set("videoOrigin", "https://youtu.be/first")
	f.save(first)
	second.Set("videoOrigin", "https://youtu.be/second")
	f.save(second)
	f.downloadedBy(first, guest, 1, "Song")
	f.downloadedBy(second, guest, 2, "Song")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: both would play the one recording in Guest/Live", err)
	}
	if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil {
		t.Fatal("a refused merge deleted the artist")
	}
}

func TestMergingArtistsRefusesAGuestFolderThatResolvesOutsideTheLibraryEvenWhenTheWholeFolderMoves(t *testing.T) {
	f := newRegroupFixture(t)
	into, guest := f.artistNamed("Main"), f.artistNamed("Guest")
	fromLive := f.album("Live")
	fromLive.Set("videoOrigin", "https://youtu.be/video")
	f.save(fromLive)
	f.albumBy("Live", into)
	f.downloadedBy(fromLive, guest, 1, "Song")
	outside := filepath.Join(t.TempDir(), "Guest")
	if err := os.Rename(filepath.Join(f.root, "Guest"), outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.root, "Guest")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err == nil {
		t.Fatal("the merge moved a folder that lies outside the library")
	}
	if !exists(filepath.Join(outside, AlbumDirectoryName(fromLive), "01 - Song.m4a")) {
		t.Fatal("a refused merge moved the folder outside the library")
	}
}

func TestRenamingAnAlbumStopsWhenAGuestsDownloadFolderCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the permission check does not bind root")
	}
	f := newRegroupFixture(t)
	guest := f.artistNamed("Guest")
	album := f.album("Old")
	f.downloadedBy(album, guest, 1, "Song")
	folder := filepath.Join(f.root, "Guest", "Old")
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(folder, 0o755) }()

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err == nil {
		t.Fatal("the rename went ahead without knowing whether the guest's download had to move")
	}
	if f.reload(album).GetString("name") != "Old" {
		t.Fatal("a refused rename changed the album")
	}
}

func TestRenamingALocalAlbumStopsWhenItsFolderCannotBeInspected(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the permission check does not bind root")
	}
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "Song", "Channel/Old/01.flac")
	artistDir := local(f, "Channel")
	if err := os.Chmod(artistDir, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(artistDir, 0o755) })

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err == nil {
		t.Fatal("the rename went ahead without knowing whether the album folder had to move")
	}
	if f.reload(album).GetString("name") != "Old" {
		t.Fatal("a refused rename changed the album")
	}

	if err := os.Chmod(artistDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("a rename of a readable folder was refused: %v", err)
	}
	if !exists(local(f, "Channel/New/01.flac")) {
		t.Fatal("the album folder did not follow the rename")
	}
}

func TestMergingArtistsJoinsAlbumsThatOnlyDifferInCase(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("LIVE", into)
	mine := f.localTrack(fromLive, "Song", "Channel/Live/01.flac")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.FindRecordById("albums", fromLive.Id); err == nil {
		t.Fatal("the albums stayed apart: album creation counts Live and LIVE as one identity")
	}
	if f.reload(mine).GetString("album") != intoLive.Id {
		t.Fatal("the track did not join the surviving album")
	}
}

func TestMergingArtistsKeepsTheAlbumsOfDistinctVideosApart(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive, intoLive := f.album("Live"), f.albumBy("Live", into)
	fromLive.Set("videoOrigin", "https://youtu.be/first")
	f.save(fromLive)
	intoLive.Set("videoOrigin", "https://youtu.be/second")
	f.save(intoLive)
	mine := f.downloadedBy(fromLive, f.artist, 1, "Song")
	theirs := f.downloadedBy(intoLive, into, 1, "Other Song")

	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.FindRecordById("albums", fromLive.Id); err != nil {
		t.Fatalf("the album of the first video was absorbed: %v", err)
	}
	if f.reload(mine).GetString("album") != fromLive.Id || f.reload(theirs).GetString("album") != intoLive.Id {
		t.Fatal("a track left the album of its own video")
	}
}

func TestMergingArtistsRefusesARecordingAtTheDestinationOfAGuestsStreamedTrack(t *testing.T) {
	f := newRegroupFixture(t)
	into, guest := f.artistNamed("Main"), f.artistNamed("Guest")
	fromLive := f.album("Live")
	fromLive.Set("videoOrigin", "https://youtu.be/video")
	f.save(fromLive)
	f.albumBy("Live", into)
	streamed := f.downloadedBy(fromLive, guest, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Guest", AlbumDirectoryName(fromLive), "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(f.root, "Guest", "Live", "01 - Song.flac")
	writeFile(t, stray)

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if _, err := f.app.FindRecordById("artists", f.artist.Id); err != nil {
		t.Fatal("a refused merge deleted the artist")
	}

	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatalf("a merge with no recording in the way was refused: %v", err)
	}
}

func TestMergingArtistsRefusesARecordingAtTheDestinationOfATargetsStreamedTrackInAJoinedAlbum(t *testing.T) {
	f := newRegroupFixture(t)
	into := f.artistNamed("Main")
	fromLive := f.album("Live")
	fromLive.Set("videoOrigin", "https://youtu.be/video")
	f.save(fromLive)
	f.albumBy("Live", into)
	streamed := f.downloadedBy(fromLive, into, 1, "Song")
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Main", AlbumDirectoryName(fromLive), "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(f.root, "Main", "Live", "01 - Song.flac")
	writeFile(t, stray)

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}

	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	if err := MergeArtists(f.app, f.artist.Id, into.Id); err != nil {
		t.Fatalf("a merge with no recording in the way was refused: %v", err)
	}
}

func TestMergingArtistsRefusesToStrandARetainedTrackThatPlaysAGuestFolderThroughAnAlbumAlias(t *testing.T) {
	f := newRegroupFixture(t)
	into, guest := f.artistNamed("Main"), f.artistNamed("Guest")
	fromLive := f.album("Live")
	fromLive.Set("videoOrigin", "https://youtu.be/video")
	f.save(fromLive)
	f.albumBy("Live", into)
	f.downloadedBy(fromLive, guest, 1, "Song")
	alias := f.albumBy("Alias", guest)
	retained := f.downloadedBy(alias, guest, 2, "Other")
	real := filepath.Join(f.root, "Guest", AlbumDirectoryName(fromLive))
	aliased := filepath.Join(f.root, "Guest", AlbumDirectoryName(alias))
	if err := os.Rename(filepath.Join(aliased, "02 - Other.m4a"), filepath.Join(real, "02 - Other.m4a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(aliased); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, aliased); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	err := MergeArtists(f.app, f.artist.Id, into.Id)
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: the alias would lead to a folder that is gone", err)
	}
	if !exists(filepath.Join(real, "02 - Other.m4a")) || f.reload(retained).GetString("availability") != AvailabilityFile {
		t.Fatal("a refused merge changed something")
	}
}

func TestRenamingAnAlbumKeepsALinkedTracksOwnOriginWhenTheFilesOwnerTakesTheNewOne(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	owner := f.localTrack(album, "One", "Channel/Old/01.flac")
	linked := f.localTrack(f.album("Elsewhere"), "Linked", "Channel/Elsewhere/02.flac")
	mkdirs(t, local(f, "Other"))
	if err := os.Symlink(local(f, "Channel/Old/01.flac"), local(f, "Other/linked.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	linked.Set("origin", "file://"+local(f, "Other/linked.flac"))
	f.save(linked)
	uniqueLocalOrigins(f)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/New/01.flac")
	if originOf(f, owner) != "file://"+want {
		t.Fatalf("the owner's origin is %q, want the file's new place", originOf(f, owner))
	}
	if originOf(f, linked) != "file://"+local(f, "Other/linked.flac") {
		t.Fatalf("the linked track's origin is %q, want its own link kept", originOf(f, linked))
	}
	for _, track := range []*core.Record{owner, linked} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
			t.Fatalf("track %s plays %q, want %q", track.GetString("title"), got, want)
		}
	}
}

func TestMovingAnAlbumRefusesAnAbsoluteLinkWhoseTextReachesItsFileThroughALinkOfTheMovingFolder(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Shared/song.flac"))
	for _, link := range [][2]string{
		{local(f, "Shared/song.flac"), local(f, "Channel/Old/inner.flac")},
		{local(f, "Channel/Old/inner.flac"), local(f, "Shared/hop.flac")},
		{local(f, "Shared/hop.flac"), local(f, "Channel/Old/outer.flac")},
	} {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the text runs through a link of the folder that moves", err)
	}
	if f.reload(album).GetString("name") != "Old" || !exists(local(f, "Channel/Old/outer.flac")) {
		t.Fatal("a refused rename changed the album or the folder")
	}
}

func TestMovingAnAlbumAcceptsADirectAbsoluteLinkToAFileThatStaysPut(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Shared/song.flac"))
	if err := os.Symlink(local(f, "Shared/song.flac"), local(f, "Channel/Old/direct.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(local(f, "Channel/New/direct.flac")); err != nil {
		t.Fatalf("the link no longer leads to its file: %v", err)
	}
}

func TestMergingArtistsRefusesAFolderLinkWhoseFilesWouldBecomeAStreamedTracksRecording(t *testing.T) {
	for _, tc := range []struct {
		streamed string
		refused  bool
	}{{"Song", true}, {"Other", false}} {
		t.Run(tc.streamed, func(t *testing.T) {
			f := newRegroupFixture(t)
			into := f.artistNamed("Main")
			live := f.albumBy("Live", into)
			f.album("Live")
			streamed := f.track(live, tc.streamed, nil)
			streamed.Set("artists", []string{into.Id})
			streamed.Set("availability", AvailabilityStream)
			f.save(streamed)
			if err := os.Remove(filepath.Join(f.root, "Channel", "Live", "01 - "+tc.streamed+".m4a")); err != nil {
				t.Fatal(err)
			}
			writeFile(t, local(f, "Stash/01 - Song.flac"))
			mkdirs(t, local(f, "Channel"))
			if err := os.Symlink(local(f, "Stash"), local(f, "Channel/Live")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}

			err := MergeArtists(f.app, f.artist.Id, into.Id)
			if !tc.refused {
				if err != nil {
					t.Fatalf("no streamed track matches the linked files, yet the merge was refused: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
				t.Fatalf("got %v, want a refusal: Main/Live/01 - Song.flac would become the streamed track's recording", err)
			}
			if !exists(local(f, "Channel/Live")) || exists(local(f, "Main")) {
				t.Fatal("a refused merge moved a folder")
			}
		})
	}
}

func TestMergingArtistsRefusesTwoJoinedAlbumsWhoseTargetCreditedTracksWouldPlayOneRecording(t *testing.T) {
	for _, tc := range []struct {
		second  string
		refused bool
	}{{"Song", true}, {"Other", false}} {
		t.Run(tc.second, func(t *testing.T) {
			f := newRegroupFixture(t)
			into := f.artistNamed("Main")
			f.albumBy("Live", into)
			first, second := f.album("Live"), f.album("Live")
			first.Set("videoOrigin", "https://youtu.be/first")
			f.save(first)
			second.Set("videoOrigin", "https://youtu.be/second")
			f.save(second)
			f.downloadedBy(first, into, 1, "Song")
			f.downloadedBy(second, into, 2, tc.second)
			mkdirs(t, filepath.Join(f.root, "Main", "Live"))

			err := MergeArtists(f.app, f.artist.Id, into.Id)
			if !tc.refused {
				if err != nil {
					t.Fatalf("the tracks play different titles, yet the merge was refused: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
				t.Fatalf("got %v, want a refusal: both tracks would play one recording in Main/Live", err)
			}
		})
	}
}

func TestRenamingAnAlbumKeepsAnOriginNamedThroughAFolderLinkAboveItDistinctAndPlayable(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	owner := f.localTrack(album, "One", "Channel/Old/01.flac")
	linked := f.localTrack(f.album("Elsewhere"), "Linked", "Channel/Elsewhere/02.flac")
	if err := os.Symlink(local(f, "Channel"), local(f, "Via")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	linked.Set("origin", "file://"+local(f, "Via/Old/01.flac"))
	f.save(linked)
	uniqueLocalOrigins(f)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/New/01.flac")
	if originOf(f, owner) != "file://"+want || originOf(f, linked) != "file://"+local(f, "Via/New/01.flac") {
		t.Fatalf("origins %q and %q, want the file's new place and the same name through the folder link", originOf(f, owner), originOf(f, linked))
	}
	for _, track := range []*core.Record{owner, linked} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
			t.Fatalf("track %s plays %q, want %q", track.GetString("title"), got, want)
		}
	}
}

func TestALocalOriginThroughARegularFileIsBrokenRatherThanTheFileBeyondIt(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Old"), "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Shared/real.flac"))
	writeFile(t, local(f, "Shared/other.flac"))
	mkdirs(t, local(f, "Shared/dir"))
	if err := os.Symlink("real.flac/../other.flac", local(f, "Shared/alias.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink("dir/../other.flac", local(f, "Shared/via-dir.flac")); err != nil {
		t.Fatal(err)
	}

	track.Set("origin", "file://"+local(f, "Shared/alias.flac"))
	f.save(track)
	found, err := lookupLocalFile(f.app, f.reload(track), localRoots(f.app), nil, false)
	if err == nil || found != "" {
		t.Fatalf("found %q (err %v), want the broken origin reported, not the file beside it", found, err)
	}

	track.Set("origin", "file://"+local(f, "Shared/via-dir.flac"))
	f.save(track)
	if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != local(f, "Shared/other.flac") {
		t.Fatalf("a link climbing out of a real directory plays %q, want other.flac", got)
	}
}

func TestMovingAnAlbumAcceptsARelativeLinkChainWhoseSecondLinkMovesWithIt(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Channel/Shared/song.flac"))
	if err := os.Symlink("b.flac", local(f, "Channel/Old/a.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink("../Shared/song.flac", local(f, "Channel/Old/b.flac")); err != nil {
		t.Fatal(err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatalf("both links keep their text and their target stays put, yet the rename was refused: %v", err)
	}
	if !sameFile(local(f, "Channel/New/a.flac"), local(f, "Channel/Shared/song.flac")) {
		t.Fatal("the chain no longer leads to the recording")
	}
}

func TestMovingAnAlbumRefusesARelativeLinkThatOnlyResolvedThroughItsOldFolder(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	writeFile(t, local(f, "Channel/Shared/song.flac"))
	if err := os.Symlink("../Shared/song.flac", local(f, "Channel/Old/b.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink("../Old/b.flac", local(f, "Channel/Old/a.flac")); err != nil {
		t.Fatal(err)
	}

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the text climbs back into the folder that moves away", err)
	}
	if f.reload(album).GetString("name") != "Old" || !exists(local(f, "Channel/Old/a.flac")) {
		t.Fatal("a refused rename changed the album or the folder")
	}
}

func TestRelinkingAnOriginLeavesAUsersFileAtTheOldStagingNameAlone(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")
	linked := f.localTrack(f.album("Elsewhere"), "Linked", "Channel/Elsewhere/02.flac")
	mkdirs(t, local(f, "Other"))
	if err := os.Symlink(local(f, "Channel/Old/01.flac"), local(f, "Other/linked.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	linked.Set("origin", "file://"+local(f, "Other/linked.flac"))
	f.save(linked)
	staging := local(f, "Other/.linked.flac.relink")
	writeFile(t, staging)

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(staging); err != nil || string(content) != "x" {
		t.Fatalf("the user's file at the staging name was changed: %q, %v", content, err)
	}
}

func TestAnAlbumEditSeesADownloadPublishedJustBeforeItsPathsAreHeld(t *testing.T) {
	f := newRegroupFixture(t)
	f.root = f.localRoot
	cfg, err := f.app.FindFirstRecordByFilter("provider_config", "type = 'youtube'")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Set("config", map[string]any{"downloadPath": f.root})
	f.save(cfg)
	other := f.artistNamed("Other")
	album := f.album("Old")
	f.localTrack(album, "One", "Channel/Old/01.flac")

	published := 0
	beforeMoveHold = func() {
		if published++; published == 1 {
			f.track(album, "Song", nil)
		}
	}
	t.Cleanup(func() { beforeMoveHold = func() {} })

	err = EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}})
	if !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal: the download still credited to Channel must not be carried to Other", err)
	}
	if !exists(local(f, "Channel/Old/01 - Song.m4a")) || exists(local(f, "Other")) {
		t.Fatal("a refused edit moved the folder")
	}
}

func TestMovingAnAlbumFolderOutOfTheFolderAFolderLinkLeadsToKeepsAnAliasOriginPlayableAndTheScanClean(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	album := f.album("Old")
	owner := f.localTrack(album, "One", "Channel/Old/01.flac")
	linked := f.localTrack(f.album("Elsewhere"), "Linked", "Channel/Elsewhere/02.flac")
	if err := os.Remove(local(f, "Channel/Elsewhere/02.flac")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(local(f, "Channel"), local(f, "Via")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	linked.Set("origin", "file://"+local(f, "Via/Old/01.flac"))
	f.save(linked)
	uniqueLocalOrigins(f)

	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Artists: []string{other.Id}}); err != nil {
		t.Fatalf("every owner of the folder was in the edit's reach, yet it failed: %v", err)
	}
	want := local(f, "Other/Old/01.flac")
	if originOf(f, owner) != "file://"+want || originOf(f, linked) != "file://"+local(f, "Channel/Old/01.flac") {
		t.Fatalf("origins %q and %q, want the file's new place and the old name through the forwarding link", originOf(f, owner), originOf(f, linked))
	}
	for _, track := range []*core.Record{owner, linked} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
			t.Fatalf("track %s plays %q, want %q", track.GetString("title"), got, want)
		}
	}
	if result, err := ScanLocal(t.Context(), f.app); err != nil || result.Added != 0 {
		t.Fatalf("scan added %d tracks (err %v), want none", result.Added, err)
	}
}

func TestAnAlbumEditChecksLinksAddedBeforeItsPathsAreHeld(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	track := f.localTrack(album, "One", "Channel/Old/01.flac")
	was := beforeMoveHold
	t.Cleanup(func() { beforeMoveHold = was })
	beforeMoveHold = func() {
		if err := os.Symlink(local(f, "Channel/Old/01.flac"), local(f, "Channel/Old/linked.flac")); err != nil {
			t.Fatal(err)
		}
	}
	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want the newly added absolute link refused before its target moves", err)
	}
	if f.reload(album).GetString("name") != "Old" || originOf(f, track) != "file://"+local(f, "Channel/Old/01.flac") || exists(local(f, "Channel/New")) {
		t.Fatal("a refused edit changed the album or its files")
	}
}

func TestMergingArtistsChecksDanglingLinksAcrossSeparateMovesAndExistingDestination(t *testing.T) {
	for _, title := range []string{"Song", "Existing"} {
		t.Run(title, func(t *testing.T) {
			f := newRegroupFixture(t)
			into := f.artistNamed("Main")
			target := f.albumBy("Live", into)
			first, second := f.album("Live"), f.album("live")
			track := f.downloadedBy(target, into, 1, title)
			track.Set("availability", AvailabilityStream)
			f.save(track)
			if err := os.Remove(filepath.Join(f.root, "Main", "Live", "01 - "+title+".m4a")); err != nil {
				t.Fatal(err)
			}
			recording := filepath.Join(f.root, "Channel", AlbumDirectoryName(first), "02 - Real.flac")
			incomingLink := filepath.Join(f.root, "Channel", AlbumDirectoryName(second), "01 - Song.m4a")
			writeFile(t, recording)
			mkdirs(t, filepath.Dir(incomingLink))
			if err := os.Symlink("02 - Real.flac", incomingLink); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			if err := os.Symlink("02 - Real.flac", filepath.Join(f.root, "Main", "Live", "01 - Existing.m4a")); err != nil {
				t.Fatal(err)
			}

			err := MergeArtists(f.app, f.artist.Id, into.Id)
			if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
				t.Fatalf("got %v, want the newly satisfied %s link checked against its streamed track", err, title)
			}
			for _, path := range []string{recording, incomingLink} {
				if !exists(path) {
					t.Fatalf("a refused merge moved %s", path)
				}
			}
			if f.reload(track).GetString("availability") != AvailabilityStream {
				t.Fatal("a refused merge changed the streamed track")
			}
		})
	}
}

func TestIncomingEntriesProjectsOnlyRegularPlayableFiles(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "Channel", "Old"), filepath.Join(root, "Channel", "New")
	writeFile(t, filepath.Join(from, "01 - Song.flac"))
	writeFile(t, filepath.Join(from, "06 - Notes.txt"))
	mkdirs(t, filepath.Join(root, "Channel", "Folder"))
	for _, link := range [][2]string{
		{filepath.Join(to, "01 - Song.flac"), filepath.Join(from, "02 - Incoming.flac")},
		{filepath.Join(root, "Elsewhere", "missing.flac"), filepath.Join(from, "03 - Elsewhere.flac")},
		{filepath.Join(root, "Channel", "Folder"), filepath.Join(from, "04 - Folder.flac")},
		{"01 - Song.flac", filepath.Join(from, "05 - Existing.flac")},
		{"missing/../01 - Song.flac", filepath.Join(from, "07 - BrokenTraversal.flac")},
		{filepath.Join(from, "01 - Song.flac"), filepath.Join(from, "08 - OldAbsolute.flac")},
	} {
		if err := os.Symlink(link[0], link[1]); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
	}

	entries, err := incomingEntries([]incomingRequest{{root: root, move: move{from: from, to: to}}})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, entry := range entries {
		if len(entry.keys) != 1 || entry.keys[0].dir != physicalPath(to) {
			t.Fatalf("entry %s has keys %+v, want the physical incoming album directory", entry.ref, entry.keys)
		}
		titles = append(titles, entry.keys[0].title)
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"Existing", "Incoming", "Song"}) {
		t.Fatalf("projected titles = %v, want only regular files and the link satisfied by the incoming destination", titles)
	}
}

func TestIncomingEntriesProjectsAlbumFoldersOfAnArtistNamedWithLeadingDots(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "Channel"), filepath.Join(root, "..Band")
	writeFile(t, filepath.Join(from, "Live", "01 - Song.flac"))

	entries, err := incomingEntries([]incomingRequest{{root: root, move: move{from: from, to: to}}})
	if err != nil {
		t.Fatal(err)
	}
	want := physicalPath(filepath.Join(to, "Live"))
	if len(entries) != 1 || len(entries[0].keys) != 1 || entries[0].keys[0].dir != want || entries[0].keys[0].title != "Song" {
		t.Fatalf("entries = %+v, want Song projected into %s", entries, want)
	}
}

func TestAlbumBulkRetitleDoesNotExemptADisplayOnlyAlbumsDependency(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	displayOnly, moving := f.album("A:B"), f.albumBy("Old", other)
	dependent := f.track(displayOnly, "Song", nil)
	f.downloadedBy(moving, other, 2, "Own")
	recording := filepath.Join(f.root, "Other", "Old", "01 - Song.m4a")
	mkdirs(t, filepath.Dir(recording))
	if err := os.Rename(filepath.Join(f.root, "Channel", "A_B", "01 - Song.m4a"), recording); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.root, "Channel", "A_B")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "Other", "Old"), filepath.Join(f.root, "Channel", "A_B")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	name := "A?B"
	err := EditAlbums(f.app, []string{displayOnly.Id, moving.Id}, AlbumEdit{Name: &name})
	if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want the display-only retitle's dependency on the other moving album refused", err)
	}
	if f.reload(displayOnly).GetString("name") != "A:B" || f.reload(moving).GetString("name") != "Old" || !exists(recording) {
		t.Fatal("a refused bulk retitle changed an album or its recording")
	}
	if got := localFile(f.app, f.reload(dependent), localRoots(f.app)); got != recording {
		t.Fatalf("the retained track plays %q after the refusal, want %q", got, recording)
	}
}

func TestRenamingAnAlbumKeepsTwoOuterFileLinkOriginsDistinctThroughAMovedDirectoryHop(t *testing.T) {
	for _, mode := range []string{"plain", "parent after moved hop", "parent before moved hop"} {
		t.Run(mode, func(t *testing.T) {
			f := newRegroupFixture(t)
			album := f.album("Old")
			f.localTrack(album, "One", "Channel/Old/01.flac")
			direct := f.localTrack(f.album("Direct"), "Direct", "Shared/song.flac")
			first := f.localTrack(f.album("Elsewhere"), "First", "Channel/Elsewhere/02.flac")
			second := f.localTrack(f.album("Elsewhere"), "Second", "Channel/Elsewhere/03.flac")
			target := local(f, "Shared")
			outer := local(f, "Channel/Old/dir/song.flac")
			if mode == "parent after moved hop" {
				target = local(f, "Shared/Deep")
				mkdirs(t, target)
				outer = local(f, "Channel/Old") + "/dir/../song.flac"
			}
			if err := os.Symlink(target, local(f, "Channel/Old/dir")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			mkdirs(t, local(f, "Other"))
			if mode == "parent before moved hop" {
				mkdirs(t, local(f, "Channel/Deep"))
				if err := os.Symlink(local(f, "Channel/Deep"), local(f, "Other/pivot")); err != nil {
					t.Fatal(err)
				}
				outer = "pivot/../Old/dir/song.flac"
			}
			for _, name := range []string{"first.flac", "second.flac"} {
				if err := os.Symlink(outer, local(f, "Other/"+name)); err != nil {
					t.Fatal(err)
				}
			}
			first.Set("origin", "file://"+local(f, "Other/first.flac"))
			f.save(first)
			second.Set("origin", "file://"+local(f, "Other/second.flac"))
			f.save(second)
			uniqueLocalOrigins(f)

			name := "New"
			if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
				t.Fatal(err)
			}
			for _, track := range []*core.Record{first, second} {
				wantOrigin := "file://" + local(f, "Other/"+strings.ToLower(track.GetString("title"))+".flac")
				if got := originOf(f, track); got != wantOrigin {
					t.Fatalf("origin = %q, want the distinct outer link %q", got, wantOrigin)
				}
				if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != local(f, "Shared/song.flac") {
					t.Fatalf("outer origin plays %q, want the direct track's recording", got)
				}
			}
			if originOf(f, first) == originOf(f, second) || originOf(f, direct) != "file://"+local(f, "Shared/song.flac") {
				t.Fatal("the outer links and direct origin did not remain distinct")
			}
		})
	}
}

type countedMergeEntry struct {
	os.DirEntry
	names *int
}

func (entry countedMergeEntry) Name() string {
	(*entry.names)++
	return entry.DirEntry.Name()
}

func TestPlanningFolderMergesReadsEachParentSourceOncePerPlan(t *testing.T) {
	root := t.TempDir()
	source, into := filepath.Join(root, "Source"), filepath.Join(root, "Into")
	first, second := filepath.Join(root, "First"), filepath.Join(root, "Second")
	writeFile(t, filepath.Join(source, "One", "a.flac"))
	writeFile(t, filepath.Join(source, "Two", "b.flac"))
	writeFile(t, filepath.Join(first, "c.flac"))
	writeFile(t, filepath.Join(second, "d.flac"))
	requests := []folderMerge{
		{root: root, from: source, to: into},
		{root: root, from: first, to: filepath.Join(into, "One")},
		{root: root, from: second, to: filepath.Join(into, "Two")},
	}
	was := readMergeDir
	t.Cleanup(func() { readMergeDir = was })
	reads, names := 0, 0
	readMergeDir = func(path string) ([]os.DirEntry, error) {
		entries, err := os.ReadDir(path)
		if path == source {
			reads++
			for i := range entries {
				entries[i] = countedMergeEntry{DirEntry: entries[i], names: &names}
			}
		}
		return entries, err
	}

	if _, err := planFolderMerges(requests); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Fatalf("parent source reads = %d, want one for both nested destinations", reads)
	}
	if names != 2 {
		t.Fatalf("parent entry name reads = %d, want each name indexed once for both nested destinations", names)
	}
	writeFile(t, filepath.Join(source, "One", "new.flac"))
	moves, err := planFolderMerges(requests)
	if err != nil {
		t.Fatal(err)
	}
	if reads != 2 {
		t.Fatalf("parent source reads after replanning = %d, want one fresh read per plan", reads)
	}
	if names != 4 {
		t.Fatalf("parent entry name reads after replanning = %d, want one fresh index per plan", names)
	}
	if !slices.ContainsFunc(moves, func(m move) bool { return m.to == filepath.Join(into, "One", "new.flac") }) {
		t.Fatalf("the fresh plan does not carry the newly published file: %+v", moves)
	}
}

func TestPlanningFolderMergesStillRefusesANonDirectoryNestedCollision(t *testing.T) {
	root := t.TempDir()
	source, into := filepath.Join(root, "Source"), filepath.Join(root, "Into")
	writeFile(t, filepath.Join(source, "Original"))
	writeFile(t, filepath.Join(root, "Other", "a.flac"))

	moves, err := planFolderMerges([]folderMerge{
		{root: root, from: source, to: into, renames: map[string]string{"Original": "Child"}},
		{root: root, from: filepath.Join(root, "Other"), to: filepath.Join(into, "Child")},
	})
	if !errors.Is(err, ErrNameTaken) || moves != nil {
		t.Fatalf("got moves %+v and error %v, want the non-directory collision refused", moves, err)
	}
}

func TestAnUnrelatedLoopingPlaybackLinkDoesNotBlockAnAlbumRename(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.track(album, "Song", nil)
	other := filepath.Join(f.root, "Other", "Album")
	mkdirs(t, other)
	loop := filepath.Join(other, "Loop.flac")
	if err := os.Symlink("Loop.flac", loop); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(f.root, "Channel", "New", "01 - Song.m4a")) || !isLink(loop) {
		t.Fatal("the album was not moved independently of the unrelated loop")
	}
}
