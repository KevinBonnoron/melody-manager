package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func metadataOf(f *regroupFixture, track *core.Record) map[string]any {
	var meta map[string]any
	_ = f.reload(track).UnmarshalJSONField("metadata", &meta)
	return meta
}

func genreNames(f *regroupFixture, track *core.Record) []string {
	var names []string
	for _, id := range f.reload(track).GetStringSlice("genres") {
		genre, err := f.app.FindRecordById("genres", id)
		if err != nil {
			f.t.Fatal(err)
		}
		names = append(names, genre.GetString("name"))
	}
	slices.Sort(names)
	return names
}

func editTracks(f *regroupFixture, edit TrackEdit, tracks ...*core.Record) (string, []string, error) {
	ids := make([]string, len(tracks))
	for i, track := range tracks {
		ids[i] = track.Id
	}
	return EditTracks(context.Background(), f.app, ids, edit)
}

func TestNewAlbumNameOnlyClashesWithAlbumsOfTheSameFirstArtist(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	f.albumBy("Shared", other, f.artist)
	from := f.album("From")
	track := f.track(from, "Song", nil)

	id, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{Name: "Shared"}}, track)
	if err != nil {
		t.Fatalf("a secondary credit on another album blocked the name: %v", err)
	}
	if got := f.albumsNamed("Shared"); len(got) != 2 {
		t.Fatalf("got %d albums named Shared, want a new one next to the other artist's", len(got))
	}
	if got := f.reload(track).GetString("album"); got != id {
		t.Fatalf("track is on %q, want the new album %q", got, id)
	}

	again := f.track(f.album("Elsewhere"), "Second", nil)
	if _, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{Name: "Shared"}}, again); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("got %v, want ErrNameTaken for an album of the same first artist", err)
	}
}

func TestTrackEditJSONTellsAbsentFromNullFromAValue(t *testing.T) {
	var edit TrackEdit
	if err := json.Unmarshal([]byte(`{"trackNumber":null,"year":2001,"genres":[],"title":"T"}`), &edit); err != nil {
		t.Fatal(err)
	}
	if !edit.TrackNumber.Set || edit.TrackNumber.Value != nil {
		t.Fatalf("null track number = %+v, want set to nothing", edit.TrackNumber)
	}
	if !edit.Year.Set || edit.Year.Value == nil || *edit.Year.Value != 2001 {
		t.Fatalf("year = %+v, want 2001", edit.Year)
	}
	if edit.DiscNumber.Set {
		t.Fatalf("an absent disc number reads as set: %+v", edit.DiscNumber)
	}
	if edit.Genres == nil || len(edit.Genres) != 0 {
		t.Fatalf("an empty genre list must stay empty, not absent: %#v", edit.Genres)
	}
	if edit.Artists != nil || edit.Album != nil {
		t.Fatal("absent artists or album read as present")
	}
}

func TestEditTracksSetsMetadataAndGenresOnEveryTrackAndClearsWithNull(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	a := f.track(album, "A", map[string]any{"totalTracks": 9, "trackNumber": 1})
	b := f.track(album, "B", nil)
	genres, _ := f.app.FindCollectionByNameOrId("genres")
	rock := core.NewRecord(genres)
	rock.Set("name", "Rock")
	f.save(rock)

	_, _, err := editTracks(f, TrackEdit{
		TrackNumber: SetTo(3), DiscNumber: SetTo(2), Year: SetTo(1999),
		Genres: []string{"Rock", "Jazz", " ", "Rock"},
	}, a, b)
	if err != nil {
		t.Fatal(err)
	}

	for _, track := range []*core.Record{a, b} {
		meta := metadataOf(f, track)
		if meta["trackNumber"] != float64(3) || meta["discNumber"] != float64(2) || meta["year"] != float64(1999) {
			t.Fatalf("%s metadata = %v", track.GetString("title"), meta)
		}
		if got := genreNames(f, track); !slices.Equal(got, []string{"Jazz", "Rock"}) {
			t.Fatalf("%s genres = %v", track.GetString("title"), got)
		}
	}
	if meta := metadataOf(f, a); meta["totalTracks"] != float64(9) {
		t.Fatalf("an edit dropped metadata it was not asked about: %v", meta)
	}
	if n, _ := f.app.CountRecords("genres"); n != 2 {
		t.Fatalf("%d genres, want the existing Rock reused and Jazz created", n)
	}

	if _, _, err := editTracks(f, TrackEdit{TrackNumber: Clear[int](), Genres: []string{}}, a); err != nil {
		t.Fatal(err)
	}
	meta := metadataOf(f, a)
	if _, there := meta["trackNumber"]; there || meta["discNumber"] != float64(2) {
		t.Fatalf("after clearing the track number: %v", meta)
	}
	if got := genreNames(f, a); len(got) != 0 {
		t.Fatalf("genres after clearing = %v", got)
	}
	if got := genreNames(f, b); len(got) != 2 {
		t.Fatalf("clearing one track's genres touched another's: %v", got)
	}
}

func TestInvalidTrackEditChangesNothing(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	a, b := f.track(album, "A", nil), f.track(album, "B", nil)

	empty := "  "
	title := "Renamed"
	for label, edit := range map[string]TrackEdit{
		"empty title":    {Title: &empty},
		"no artists":     {Title: &title, Artists: []string{}},
		"unknown artist": {Title: &title, Artists: []string{"nosuchartist"}},
		"unknown album":  {Title: &title, Album: &AlbumTarget{AlbumID: "nosuchalbum"}},
		"two albums":     {Title: &title, Album: &AlbumTarget{AlbumID: album.Id, Name: "Both"}},
		"no album":       {Title: &title, Album: &AlbumTarget{}},
		"negative disc":  {Title: &title, DiscNumber: SetTo(-2)},
	} {
		_, _, err := editTracks(f, edit, a, b)
		if !errors.Is(err, ErrInvalidEdit) && !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: got %v, want an invalid edit", label, err)
		}
	}
	if _, _, err := EditTracks(context.Background(), f.app, []string{a.Id, "nosuchtrack"}, TrackEdit{Title: &title}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown track: got %v, want ErrNotFound", err)
	}

	for _, track := range []*core.Record{a, b} {
		if f.reload(track).GetString("title") != track.GetString("title") || !f.file("Album", track.GetString("title")) {
			t.Fatalf("a refused edit changed %s", track.GetString("title"))
		}
	}
}

func TestRenamingADownloadedTrackKeepsItsFileFindable(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", nil)
	other := f.artistNamed("Other")

	title := "Better Song"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(f.root, "Channel", "Album", "01 - Better Song.m4a")
	if f.file("Album", "Song") || !exists(renamed) {
		t.Fatal("the file was not renamed after the title, keeping its number")
	}
	if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != renamed {
		t.Fatalf("the track is found at %q, want %q", got, renamed)
	}

	if _, _, err := editTracks(f, TrackEdit{Artists: []string{other.Id, f.artist.Id}}, track); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(f.root, "Other", "Album", "01 - Better Song.m4a")
	if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != moved {
		t.Fatalf("after changing the artist the track is found at %q, want %q", got, moved)
	}
	if exists(filepath.Join(f.root, "Channel")) {
		t.Fatal("the emptied artist folder was left behind")
	}
}

func TestRetitlingATrackWithoutAFileOnlyChangesTheRecord(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	streamed := f.track(album, "Streamed", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Streamed.m4a")); err != nil {
		t.Fatal(err)
	}

	title := "Renamed"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, streamed); err != nil {
		t.Fatal(err)
	}
	if f.reload(streamed).GetString("title") != "Renamed" {
		t.Fatal("the title was not changed")
	}
}

func TestRetitlingALocalTrackLeavesItsFileAlone(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")

	title := "Uno"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(track); got.GetString("title") != "Uno" || got.GetString("origin") != "file://"+local(f, "Channel/Album/01.flac") || !exists(local(f, "Channel/Album/01.flac")) {
		t.Fatalf("a local track's file name is its own: origin %q", got.GetString("origin"))
	}
}

func TestMovingALocalTrackMovesItsFileAndRewritesItsOrigin(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	from, into := f.album("From"), f.albumBy("Into", other)
	moved := f.localTrack(from, "One", "Channel/From/CD1/01.flac")
	f.localTrack(into, "Resident", "Other/Into/09.flac")

	albumID, removed, err := editTracks(f, TrackEdit{Album: &AlbumTarget{AlbumID: into.Id}}, moved)
	if err != nil {
		t.Fatal(err)
	}

	want := local(f, "Other/Into/01.flac")
	got := f.reload(moved)
	if got.GetString("album") != into.Id || got.GetString("origin") != "file://"+want || got.GetString("availability") != AvailabilityFile || !exists(want) {
		t.Fatalf("album %s, origin %q, availability %s", got.GetString("album"), got.GetString("origin"), got.GetString("availability"))
	}
	if localFile(f.app, got, localRoots(f.app)) != want {
		t.Fatal("the moved local track can no longer be found")
	}
	if albumID != into.Id || !slices.Equal(removed, []string{from.Id}) {
		t.Fatalf("album %q, removed %v; want %s and the emptied source", albumID, removed, from.Id)
	}
	if exists(local(f, "Channel")) {
		t.Fatal("the emptied folders were left behind")
	}
}

func TestMovingTracksIntoANewAlbumCreditsItToTheFirstTrack(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	source := f.albumBy("Source", other)
	first := f.localTrack(source, "One", "Other/Source/01.flac")
	second := f.localTrack(source, "Two", "Other/Source/02.flac")
	f.localTrack(source, "Stays", "Other/Source/03.flac")

	albumID, removed, err := editTracks(f, TrackEdit{Album: &AlbumTarget{Name: "  Fresh  "}}, first, second)
	if err != nil {
		t.Fatal(err)
	}

	album := f.albumsNamed("Fresh")
	if len(album) != 1 || album[0].Id != albumID || !slices.Equal(album[0].GetStringSlice("artists"), []string{other.Id}) {
		t.Fatalf("new album = %v for id %s", album, albumID)
	}
	if len(removed) != 0 {
		t.Fatalf("removed %v, but the source still has a track", removed)
	}
	for track, rel := range map[*core.Record]string{first: "Other/Fresh/01.flac", second: "Other/Fresh/02.flac"} {
		got := f.reload(track)
		if got.GetString("album") != albumID || got.GetString("origin") != "file://"+local(f, rel) || !exists(local(f, rel)) {
			t.Fatalf("%s: album %s, origin %q", track.GetString("title"), got.GetString("album"), got.GetString("origin"))
		}
	}
	if !exists(local(f, "Other/Source/03.flac")) {
		t.Fatal("a track that did not move lost its file")
	}
}

func TestMovingATrackOntoItsOwnFileThroughAnAlbumAliasOnlyChangesItsRelation(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	track := f.track(from, "Song", nil)
	if err := os.Symlink("From", filepath.Join(f.root, "Channel", "Into")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	source := filepath.Join(f.root, "Channel", "From", "01 - Song.m4a")
	destination := filepath.Join(f.root, "Channel", "Into", "01 - Song.m4a")

	if err := f.moveTo(into.Id, track); err != nil {
		t.Fatalf("the destination already names the track's own file: %v", err)
	}
	if got := f.reload(track); got.GetString("album") != into.Id {
		t.Fatalf("album = %q, want %q", got.GetString("album"), into.Id)
	}
	if !sameFile(source, destination) || !exists(source) {
		t.Fatal("the same-entry move changed the file on disk")
	}
}

func TestMovingALocalTrackOntoAFileAlreadyThereChangesNothing(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	track := f.localTrack(from, "One", "Channel/From/01.flac")
	f.localTrack(into, "Resident", "Channel/Into/01.flac")

	if err := f.moveTo(into.Id, track); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("got %v, want ErrNameTaken", err)
	}
	got := f.reload(track)
	if got.GetString("album") != from.Id || got.GetString("origin") != "file://"+local(f, "Channel/From/01.flac") || !exists(local(f, "Channel/From/01.flac")) {
		t.Fatal("a refused move changed the track or its file")
	}
}

func TestTrackEditThatFailsInTheDatabaseGivesTheFilesBack(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	local1 := f.localTrack(from, "One", "Channel/From/01.flac")
	f.localTrack(from, "Two", "Channel/From/02.flac")
	downloaded := f.track(from, "Song", nil)
	var reached bool
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		reached = true
		if !exists(local(f, "Channel/Into/01.flac")) || !f.file("Into", "Song") {
			t.Error("the files were not at their destinations when the database refused")
		}
		return errRefused
	})

	if err := f.moveTo(into.Id, local1, downloaded); !errors.Is(err, errRefused) || !reached {
		t.Fatalf("got %v (database reached: %v), want the database refusal", err, reached)
	}
	if !exists(local(f, "Channel/From/01.flac")) || exists(local(f, "Channel/Into")) || !f.file("From", "Song") || f.file("Into", "Song") {
		t.Fatal("files were not moved back")
	}
	if got := f.reload(local1); got.GetString("album") != from.Id || got.GetString("origin") != "file://"+local(f, "Channel/From/01.flac") {
		t.Fatal("the database kept part of a failed edit")
	}
}

func TestRetitlingATrackOntoAnotherTracksFileIsRefused(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Finale", nil)
	intro := f.track(album, "Intro", nil)
	intro.Set("availability", AvailabilityStream)
	f.save(intro)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Intro.m4a")); err != nil {
		t.Fatal(err)
	}

	title := "Finale"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, intro); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(intro).GetString("title") != "Intro" || !f.file("Album", "Finale") {
		t.Fatal("a refused edit changed the title or a file")
	}

	unused := "Outro"
	if _, _, err := editTracks(f, TrackEdit{Title: &unused}, intro); err != nil {
		t.Fatalf("a rename to an unused title was refused: %v", err)
	}
}

func TestMovingALocalTrackUnderARelativeFolderMovesItsFile(t *testing.T) {
	f := newRegroupFixture(t)
	relativeLocalRoot(f)
	other := f.artistNamed("Other")
	from, into := f.album("From"), f.albumBy("Into", other)
	track := f.localTrack(from, "One", "Channel/From/01.flac")

	if _, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{AlbumID: into.Id}}, track); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Other/Into/01.flac")
	if !exists(want) || originOf(f, track) != "file://"+want || localFile(f.app, f.reload(track), localRoots(f.app)) != want {
		t.Fatalf("the file did not follow its track: origin %q", originOf(f, track))
	}
}

func TestNewAlbumNameClashesWithTheSameFirstArtistWhateverTheCase(t *testing.T) {
	f := newRegroupFixture(t)
	f.album("Live")
	track := f.track(f.album("From"), "Song", nil)

	if _, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{Name: "LIVE"}}, track); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("got %v, want ErrNameTaken for a case variant", err)
	}
}

func TestMovingATrackFileRefusesAFolderThatLeavesTheLibrary(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	track := f.track(f.album("Album"), "Song", nil)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.root, "Other")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	if _, _, err := editTracks(f, TrackEdit{Artists: []string{other.Id}}, track); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 || !f.file("Album", "Song") {
		t.Fatal("a refused edit moved the file")
	}
}

func TestRetitlingAStreamedTrackRefusesAFileOfASiblingAlbumInTheSameFolder(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	mine, theirs := f.album("Live"), f.albumBy("Live", other)
	streamed := f.track(mine, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	f.downloadedBy(theirs, f.artist, 2, "Encore")

	title := "Encore"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, streamed); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(streamed).GetString("title") != "Song" {
		t.Fatal("a refused edit changed the title")
	}
}

func TestNewAlbumNameClashesLikeTheClientDoes(t *testing.T) {
	f := newRegroupFixture(t)
	f.album("σ")
	track := f.track(f.album("From"), "Song", nil)

	id, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{Name: "ς"}}, track)
	if err != nil {
		t.Fatalf("a final sigma clashed with a sigma: %v", err)
	}
	if got := f.albumsNamed("ς"); len(got) != 1 || got[0].Id != id {
		t.Fatalf("got %d albums named ς, want the new one", len(got))
	}
}

func TestRetitlingAStreamedTrackRefusesAFileAnotherAlbumOwns(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	owner, streamed := f.album("Live"), f.albumBy("Live", other)
	f.track(owner, "Intro", nil)
	track := f.track(streamed, "Intro", nil)
	track.Set("availability", AvailabilityStream)
	f.save(track)

	title := "Finale"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !f.file("Live", "Intro") || f.file("Live", "Finale") || f.reload(track).GetString("title") != "Intro" {
		t.Fatal("a refused edit moved another album's file or changed the title")
	}
}

func TestRetitlingAStreamedTrackRefusesALocalFileItWouldPlay(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	streamed := f.track(album, "Intro", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Intro.m4a")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.root, "Channel", "Album", "01 - Finale.flac"))

	title := "Finale"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, streamed); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(streamed).GetString("title") != "Intro" {
		t.Fatal("a refused edit changed the title")
	}

	unused := "Outro"
	if _, _, err := editTracks(f, TrackEdit{Title: &unused}, streamed); err != nil {
		t.Fatalf("a rename to a title with no file was refused: %v", err)
	}
}

func TestAlbumsSharingAFolderAreThoseWhoseNamesSanitizeToIt(t *testing.T) {
	f := newRegroupFixture(t)
	colon, underscore, question := f.album("A:B"), f.album("A_B"), f.album("A?B")
	f.album("A B")
	f.album("Other")

	got, err := albumsInFolders(f.app, []string{AlbumDirectoryName(colon)})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, album := range got {
		ids = append(ids, album.Id)
	}
	slices.Sort(ids)
	want := []string{colon.Id, underscore.Id, question.Id}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Fatalf("got albums %v, want %v", ids, want)
	}
}

func TestAlbumsSharingAFolderIncludeAVideoAlbumWhoseDirectoryCarriesItsID(t *testing.T) {
	f := newRegroupFixture(t)
	c, _ := f.app.FindCollectionByNameOrId("albums")
	video := core.NewRecord(c)
	video.Id = "video1234567890"
	video.Set("name", "Live")
	video.Set("artists", []string{f.artist.Id})
	video.Set("videoOrigin", "https://youtu.be/live")
	f.save(video)
	plain := f.album("Live [video1234567890]")
	f.album("Live")

	want := []string{video.Id, plain.Id}
	slices.Sort(want)
	for _, album := range []*core.Record{plain, video} {
		got, err := albumsInFolders(f.app, []string{AlbumDirectoryName(album)})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, other := range got {
			ids = append(ids, other.Id)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Fatalf("albums sharing the folder of %q = %v, want %v", album.GetString("name"), ids, want)
		}
	}
}

func TestMovingALocalFileIntoAFolderRefusesToReplaceAStreamedTracksRecording(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	streamed := f.track(into, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Into", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	one := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	other := f.localTrack(from, "Two", "Channel/From/02 - Other.flac")

	if err := f.moveTo(into.Id, one); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/From/01 - Song.flac")) || f.reload(one).GetString("album") != from.Id {
		t.Fatal("a refused move changed the file or the track")
	}

	if err := f.moveTo(into.Id, other); err != nil {
		t.Fatalf("a file no streamed track would play was refused: %v", err)
	}
}

func TestMovingAndRetitlingATrackUsesItsOriginalPlaybackOwnership(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	moving := f.track(from, "Song", nil)
	f.track(from, "Retitled", nil)

	title := "Retitled"
	if _, _, err := editTracks(f, TrackEdit{Title: &title, Album: &AlbumTarget{AlbumID: into.Id}}, moving); err != nil {
		t.Fatalf("the source had no sharer at its original key: %v", err)
	}
	if got := f.reload(moving); got.GetString("album") != into.Id || got.GetString("title") != title {
		t.Fatalf("the move and retitle were not saved: album %q, title %q", got.GetString("album"), got.GetString("title"))
	}
	if !exists(filepath.Join(f.root, "Channel", "Into", "01 - Retitled.m4a")) || !exists(filepath.Join(f.root, "Channel", "From", "01 - Retitled.m4a")) {
		t.Fatal("the moving file and the unselected track's file did not stay distinct")
	}
}

func TestMovingTracksRefusesToSplitTheirSharedSourceBeforeDeduplication(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	from, aliased, into := f.album("From"), f.albumBy("From", other), f.album("Into")
	one := f.track(from, "Song", nil)
	mkdirs(t, filepath.Join(f.root, "Other"))
	if err := os.Symlink(filepath.Join("..", "Channel", "From"), filepath.Join(f.root, "Other", "From")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	two := f.track(aliased, "Song", nil)
	two.Set("artists", []string{other.Id})
	f.save(two)

	_, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{AlbumID: into.Id}}, one, two)
	if !errors.Is(err, ErrInvalidEdit) || !strings.Contains(err.Error(), "both") {
		t.Fatalf("got %v, want the shared source's conflicting destinations refused", err)
	}
	if !exists(filepath.Join(f.root, "Channel", "From", "01 - Song.m4a")) || f.reload(one).GetString("album") != from.Id || f.reload(two).GetString("album") != aliased.Id {
		t.Fatal("a refused split move changed a file or track")
	}
}

func TestMovingALocalFileWithAStreamedTrackIntoAFolderRefusesTheSharedRecording(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	streamed := f.track(from, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "From", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	one := f.localTrack(from, "One", "Channel/From/01 - Song.flac")

	if _, _, err := editTracks(f, TrackEdit{Album: &AlbumTarget{AlbumID: into.Id}}, streamed, one); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/From/01 - Song.flac")) || f.reload(streamed).GetString("album") != from.Id {
		t.Fatal("a refused move changed a file or a track")
	}
}

func TestMovingLocalFilesOfOneTitleIntoAFolderIsAllowed(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	one := f.localTrack(from, "A", "Channel/From/01 - Song.flac")
	two := f.localTrack(from, "B", "Channel/From/02 - Song.flac")

	if err := f.moveTo(into.Id, one, two); err != nil {
		t.Fatalf("local tracks play by origin, yet the move was refused: %v", err)
	}
}

func TestRetitlingAStreamedTrackRefusesAFileALocalTrackOwns(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Live"), f.album("Elsewhere")
	streamed := f.track(album, "Intro", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Live", "01 - Intro.m4a")); err != nil {
		t.Fatal(err)
	}
	f.localTrack(elsewhere, "Local", "Channel/Live/01 - Intro.flac")

	title := "Finale"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, streamed); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/Live/01 - Intro.flac")) || exists(local(f, "Channel/Live/01 - Finale.flac")) || f.reload(streamed).GetString("title") != "Intro" {
		t.Fatal("a refused edit moved another track's file or changed the title")
	}
}

func TestRetitlingADownloadedTrackKeepsItsFileInTheRootThatSuppliedIt(t *testing.T) {
	f := newRegroupFixture(t)
	f.root = filepath.Join(f.localRoot, "downloads")
	cfg, err := f.app.FindFirstRecordByFilter("provider_config", "type = 'youtube'")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Set("config", map[string]any{"downloadPath": f.root})
	f.save(cfg)
	track := f.track(f.album("Album"), "Song", nil)

	title := "Retitled"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(f.root, "Channel", "Album", "01 - Retitled.m4a")) || exists(local(f, "Channel")) {
		t.Fatal("the downloaded file left the folder of the root that supplied it")
	}
}

func TestRetitlingAStreamedTrackIgnoresASidecarOfTheNewTitle(t *testing.T) {
	f := newRegroupFixture(t)
	streamed := f.track(f.album("Album"), "Intro", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Intro.m4a")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.root, "Channel", "Album", "01 - Finale.lrc"))

	title := "Finale"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, streamed); err != nil {
		t.Fatalf("lyrics are no recording playback would pick, yet the retitle was refused: %v", err)
	}
}

func TestMovingALocalFileKeepsItsLiteralTitleWhenComparingWithAStreamedTrack(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	streamed := f.track(into, "Song: Live", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Into", "01 - Song: Live.m4a")); err != nil {
		t.Fatal(err)
	}
	one := f.localTrack(from, "One", "Channel/From/01 - Song: Live.flac")

	if err := f.moveTo(into.Id, one); err != nil {
		t.Fatalf("playback looks for %q, which this file's title is not, yet the move was refused: %v", "Song_ Live", err)
	}
	if !exists(local(f, "Channel/Into/01 - Song: Live.flac")) {
		t.Fatal("the file did not move")
	}
}

func linkedLocalTracks(f *regroupFixture, album *core.Record) (one, two *core.Record) {
	one = f.localTrack(album, "One", "Channel/From/real.flac")
	two = f.localTrack(album, "Two", "Channel/From/real.flac")
	for track, name := range map[*core.Record]string{one: "one.flac", two: "two.flac"} {
		if err := os.Symlink(local(f, "Channel/From/real.flac"), local(f, "Channel/From/"+name)); err != nil {
			f.t.Skipf("no symlinks here: %v", err)
		}
		track.Set("origin", "file://"+local(f, "Channel/From/"+name))
		f.save(track)
	}
	return one, two
}

func TestMovingTwoLocalTracksSharingAFileThroughLinksKeepsDistinctPlayableOriginsUnderTheProductionIndex(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	one, two := linkedLocalTracks(f, from)
	uniqueLocalOrigins(f)

	if err := f.moveTo(into.Id, one, two); err != nil {
		t.Fatalf("both owners of the file were selected, yet the move failed: %v", err)
	}
	moved := local(f, "Channel/Into/real.flac")
	if originOf(f, one) == originOf(f, two) {
		t.Fatalf("both tracks have the origin %q", originOf(f, one))
	}
	for _, track := range []*core.Record{one, two} {
		if f.reload(track).GetString("album") != into.Id {
			t.Fatalf("track %s did not move to the album", track.GetString("title"))
		}
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != moved {
			t.Fatalf("track %s plays %q (origin %q), want %q", track.GetString("title"), got, originOf(f, track), moved)
		}
	}
	if !exists(moved) || exists(local(f, "Channel/From/real.flac")) {
		t.Fatal("the file did not move")
	}
}

func TestMovingTheFileOfALocalTrackLinkedByAnUnselectedTrackIsRefused(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	real := f.localTrack(from, "Real", "Channel/From/real.flac")
	linked := f.localTrack(from, "Linked", "Channel/From/real.flac")
	if err := os.Symlink(local(f, "Channel/From/real.flac"), local(f, "Channel/From/linked.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	linked.Set("origin", "file://"+local(f, "Channel/From/linked.flac"))
	f.save(linked)

	if err := f.moveTo(into.Id, real); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: the unselected track reaches the file through a link", err)
	}
	if !exists(local(f, "Channel/From/real.flac")) || exists(local(f, "Channel/Into")) || f.reload(real).GetString("album") != from.Id {
		t.Fatal("a refused move changed something")
	}
}

func TestMovingOneOfTwoLocalTracksSharingAFileIsRefused(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	one, two := linkedLocalTracks(f, from)

	if err := f.moveTo(into.Id, one); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous file refusal", err)
	}
	for track, name := range map[*core.Record]string{one: "one.flac", two: "two.flac"} {
		if originOf(f, track) != "file://"+local(f, "Channel/From/"+name) || f.reload(track).GetString("album") != from.Id {
			t.Fatalf("a refused move changed track %s", track.GetString("title"))
		}
	}
	if !exists(local(f, "Channel/From/real.flac")) || exists(local(f, "Channel/Into")) {
		t.Fatal("a refused move moved the file")
	}
}

func TestRetitlingADownloadReachedThroughAFileSymlinkIsRefused(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Remove(filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "original.m4a"))
	if err := os.Symlink("original.m4a", filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	title := "New"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a", "original.m4a"}) || f.reload(track).GetString("title") != "Song" {
		t.Fatalf("a refused retitle changed the folder (%v) or the title", names)
	}

	regular := f.track(f.album("Regular"), "Song", nil)
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, regular); err != nil {
		t.Fatalf("a regular download was refused: %v", err)
	}
}

func TestRetitlingAStreamedTrackRefusesAFileALocalTrackReachesThroughASymlink(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Live"), f.album("Elsewhere")
	streamed := f.track(album, "Intro", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Live", "01 - Intro.m4a")); err != nil {
		t.Fatal(err)
	}
	owner := f.localTrack(elsewhere, "Local", "Channel/Live/01 - Intro.flac")
	if err := os.Symlink("01 - Intro.flac", local(f, "Channel/Live/take.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	owner.Set("origin", "file://"+local(f, "Channel/Live/take.flac"))
	f.save(owner)

	title := "Finale"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, streamed); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/Live/01 - Intro.flac")) || f.reload(streamed).GetString("title") != "Intro" {
		t.Fatal("a refused retitle moved the local track's file or changed the title")
	}
}

func TestMovingTracksOutOfAnAlbumTheyLeftIsRefused(t *testing.T) {
	f := newRegroupFixture(t)
	from, elsewhere, into := f.album("From"), f.album("Elsewhere"), f.album("Into")
	track := f.track(elsewhere, "Song", nil)

	if err := moveTracks(f.app, []string{track.Id}, into.Id, from.Id); !errors.Is(err, ErrInvalidEdit) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if f.reload(track).GetString("album") != elsewhere.Id || !f.file("Elsewhere", "Song") {
		t.Fatal("a refused merge moved a track that was not in the album")
	}
}

func TestMergingAlbumsListsTheMembersOnceTheEditLockIsHeld(t *testing.T) {
	f := newRegroupFixture(t)
	from, other, into := f.album("From"), f.album("Other"), f.album("Into")
	a, b := f.track(from, "A", nil), f.track(from, "B", nil)

	done := make(chan error, 1)
	func() {
		editMu.Lock()
		defer editMu.Unlock()
		go func() { done <- MergeAlbums(f.app, from.Id, into.Id) }()
		time.Sleep(100 * time.Millisecond)
		b.Set("album", other.Id)
		f.save(b)
	}()

	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f.reload(a).GetString("album") != into.Id || f.reload(b).GetString("album") != other.Id {
		t.Fatal("the merge moved a track that left the album while it waited for the lock")
	}
}

func TestMovingALocalFileRefusesARemoteTrackReachingTheFolderThroughAnAlbumAlias(t *testing.T) {
	f := newRegroupFixture(t)
	from, into, alias := f.album("From"), f.album("Into"), f.album("Alias")
	streamed := f.track(alias, "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Alias", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	one := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	if err := os.Symlink("Into", local(f, "Channel/Alias")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := f.moveTo(into.Id, one); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/From/01 - Song.flac")) || f.reload(one).GetString("album") != from.Id || exists(local(f, "Channel/Into")) {
		t.Fatal("a refused move changed the file or the track")
	}

	streamed.Set("title", "Other Song")
	f.save(streamed)
	if err := f.moveTo(into.Id, one); err != nil {
		t.Fatalf("a move no remote track matches was refused: %v", err)
	}
}

func TestRetitlingATrackRefusesAFileAnotherTrackReachesThroughAnArtistAlias(t *testing.T) {
	f := newRegroupFixture(t)
	alias := f.artistNamed("Alias")
	mine := f.album("Live")
	track := f.track(mine, "Song", nil)
	if err := os.Symlink(filepath.Join(f.root, "Channel"), filepath.Join(f.root, "Alias")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	f.downloadedBy(f.albumBy("Live", alias), alias, 1, "Song")

	title := "Renamed"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if f.reload(track).GetString("title") != "Song" || !f.file("Live", "Song") {
		t.Fatal("a refused edit changed the title or moved the file both tracks play")
	}
}

func TestRetitlingATrackRefusesAFileAnotherTrackReachesThroughAnAlbumAlias(t *testing.T) {
	f := newRegroupFixture(t)
	real, alias := f.album("Real"), f.album("Alias")
	track := f.track(real, "Song", nil)
	if err := os.Symlink("Real", filepath.Join(f.root, "Channel", "Alias")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	other := f.track(alias, "Song", nil)

	title := "Renamed"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	for _, r := range []*core.Record{track, other} {
		got := f.reload(r)
		if got.GetString("title") != "Song" || got.GetString("album") != r.GetString("album") || got.GetString("availability") != AvailabilityFile {
			t.Fatalf("a refused edit changed track %s", r.Id)
		}
	}
	if names := entryNames(t, filepath.Join(f.root, "Channel", "Real")); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the shared folder holds %v, want the shared file alone", names)
	}
}

func TestMovingATrackRefusesADestinationFolderItCannotInspect(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the permission check does not bind root")
	}
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	streamed := f.track(f.album("Album"), "Song", nil)
	streamed.Set("availability", AvailabilityStream)
	f.save(streamed)
	destination := filepath.Join(f.root, "Other", "Album")
	mkdirs(t, destination)
	if err := os.Chmod(destination, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(destination, 0o755) })

	if _, _, err := editTracks(f, TrackEdit{Artists: []string{other.Id}}, streamed); err == nil || !strings.Contains(err.Error(), "inspect") {
		t.Fatalf("got %v, want the unreadable destination reported", err)
	}
	if !slices.Equal(f.reload(streamed).GetStringSlice("artists"), []string{f.artist.Id}) {
		t.Fatal("a refused edit changed the credit")
	}

	if err := os.Chmod(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := editTracks(f, TrackEdit{Artists: []string{other.Id}}, streamed); err != nil {
		t.Fatalf("a readable destination was refused: %v", err)
	}
}

func TestMovingManyLocalTracksScansTheLocalTracksNoMoreOftenThanMovingOne(t *testing.T) {
	f := newRegroupFixture(t)
	db, ok := f.app.ConcurrentDB().(*dbx.DB)
	if !ok {
		t.Skip("the database does not log its queries")
	}
	from, into := f.album("From"), f.album("Into")
	one := f.localTrack(from, "One", "Channel/From/01.flac")
	many := []*core.Record{f.localTrack(from, "A", "Channel/From/02.flac"), f.localTrack(from, "B", "Channel/From/03.flac"), f.localTrack(from, "C", "Channel/From/04.flac")}
	scans := 0
	db.QueryLogFunc = func(_ context.Context, _ time.Duration, query string, _ *sql.Rows, _ error) {
		if strings.Contains(query, "origin LIKE 'file://%'") {
			scans++
		}
	}

	if err := f.moveTo(into.Id, one); err != nil {
		t.Fatal(err)
	}
	single := scans
	scans = 0
	if err := f.moveTo(into.Id, many...); err != nil {
		t.Fatal(err)
	}
	if scans != single || single == 0 {
		t.Fatalf("moving three tracks scanned the local tracks %d times, moving one took %d", scans, single)
	}
}

func TestMovingALocalTrackWhoseFileCannotBeInspectedChangesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the permission check does not bind root")
	}
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	track := f.localTrack(from, "One", "Channel/From/01.flac")
	folder := local(f, "Channel/From")
	if err := os.Chmod(folder, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })

	if err := f.moveTo(into.Id, track); err == nil {
		t.Fatal("the track left its album although its file could not be looked up")
	}
	if f.reload(track).GetString("album") != from.Id {
		t.Fatal("a failed lookup changed the album")
	}

	if err := os.Chmod(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.moveTo(into.Id, track); err != nil {
		t.Fatalf("a readable folder was refused: %v", err)
	}
	if !exists(local(f, "Channel/Into/01.flac")) {
		t.Fatal("the file did not follow its track")
	}
}

func TestMovingTwoTracksSharingAFileKeepsTheOriginOfTheOneAlreadyInTheTargetAlbum(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	moving := f.localTrack(from, "Moving", "Channel/From/real.flac")
	staying := f.localTrack(into, "Staying", "Channel/From/real.flac")
	if err := os.Symlink(local(f, "Channel/From/real.flac"), local(f, "Channel/From/staying.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	staying.Set("origin", "file://"+local(f, "Channel/From/staying.flac"))
	f.save(staying)

	if err := f.moveTo(into.Id, moving, staying); err != nil {
		t.Fatal(err)
	}
	want := local(f, "Channel/Into/real.flac")
	for _, track := range []*core.Record{moving, staying} {
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != want {
			t.Errorf("%s is found at %q, want the moved file %s (origin %q)", track.GetString("title"), got, want, originOf(f, track))
		}
	}
}

func TestRetitlingADownloadWhoseNumberedLinkAndTargetBothMatchIsRefused(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Remove(filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "02 - Song.m4a"))
	if err := os.Symlink("02 - Song.m4a", filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	title := "New"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a", "02 - Song.m4a"}) || f.reload(track).GetString("title") != "Song" {
		t.Fatalf("a refused retitle changed the folder (%v) or the title", names)
	}
}

func TestMovingManyDownloadedTracksScansTheLocalTracksNoMoreOftenThanMovingOne(t *testing.T) {
	f := newRegroupFixture(t)
	db, ok := f.app.ConcurrentDB().(*dbx.DB)
	if !ok {
		t.Skip("the database does not log its queries")
	}
	from, into := f.album("From"), f.album("Into")
	one := f.track(from, "One", nil)
	many := []*core.Record{f.track(from, "A", nil), f.track(from, "B", nil), f.track(from, "C", nil)}
	scans := 0
	db.QueryLogFunc = func(_ context.Context, _ time.Duration, query string, _ *sql.Rows, _ error) {
		if strings.Contains(query, "origin LIKE 'file://%'") {
			scans++
		}
	}

	if err := f.moveTo(into.Id, one); err != nil {
		t.Fatal(err)
	}
	single := scans
	scans = 0
	if err := f.moveTo(into.Id, many...); err != nil {
		t.Fatal(err)
	}
	if scans != single || single == 0 {
		t.Fatalf("moving three downloads scanned the local tracks %d times, moving one took %d", scans, single)
	}
}

func TestMovingManyDownloadedTracksSearchesForTracksSharingTheirTitleNoMoreOftenThanMovingOne(t *testing.T) {
	f := newRegroupFixture(t)
	db, ok := f.app.ConcurrentDB().(*dbx.DB)
	if !ok {
		t.Skip("the database does not log its queries")
	}
	from, into := f.album("From"), f.album("Into")
	one := f.track(from, "One", nil)
	many := []*core.Record{f.track(from, "A", nil), f.track(from, "B", nil), f.track(from, "C", nil)}
	searches := 0
	db.QueryLogFunc = func(_ context.Context, _ time.Duration, query string, _ *sql.Rows, _ error) {
		if strings.Contains(query, "title LIKE") {
			searches++
		}
	}

	if err := f.moveTo(into.Id, one); err != nil {
		t.Fatal(err)
	}
	single := searches
	searches = 0
	if err := f.moveTo(into.Id, many...); err != nil {
		t.Fatal(err)
	}
	if searches != single || single == 0 {
		t.Fatalf("moving three downloads made %d title searches, moving one took %d", searches, single)
	}
}

func TestTitleCandidatesOverAThousandTitlesFindsTheMatchingTrackOnce(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	titles := map[string]bool{"Song": true, "song": true}
	for i := range 1200 {
		titles[fmt.Sprintf("filler %04d", i)] = true
	}

	found, err := titleCandidates(f.app, titles)
	if err != nil {
		t.Fatalf("%d titles: %v", len(titles), err)
	}
	if len(found) != 1 || found[0].Id != track.Id {
		t.Fatalf("got %d records, want only the matching one, once", len(found))
	}
}

func TestMovingALocalTrackRefusesToTakeAwayTheFileARetainedTrackPlays(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.album("Into")
	mine := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	retained := f.track(from, "Song", nil)
	retained.Set("availability", AvailabilityStream)
	f.save(retained)
	if err := os.Remove(filepath.Join(f.root, "Channel", "From", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}

	if err := f.moveTo(into.Id, mine); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want an ambiguous downloaded file refusal", err)
	}
	if !exists(local(f, "Channel/From/01 - Song.flac")) || f.reload(mine).GetString("album") != from.Id {
		t.Fatal("a refused move took the file or the track away")
	}

	retained.Set("title", "Other Song")
	f.save(retained)
	if err := f.moveTo(into.Id, mine); err != nil {
		t.Fatalf("a move no retained track depends on was refused: %v", err)
	}
}

func TestMovingALocalTrackRefusesToTakeAwayAFileARetainedTrackPlaysThroughAnotherAlbumsLink(t *testing.T) {
	f := newRegroupFixture(t)
	from, into, other := f.album("From"), f.album("Into"), f.album("Other")
	mine := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	retained := f.track(other, "Song", nil)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Other", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	mkdirs(t, local(f, "Channel/Other"))
	if err := os.Symlink(local(f, "Channel/From/01 - Song.flac"), local(f, "Channel/Other/01 - Song.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := f.moveTo(into.Id, mine); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: %s plays the file through a link in its own album", err, retained.GetString("title"))
	}
	if !exists(local(f, "Channel/From/01 - Song.flac")) || f.reload(mine).GetString("album") != from.Id {
		t.Fatal("a refused move took the file or the track away")
	}
}

func TestMovingALocalTrackRefusesToTakeAwayAFileARetainedTrackPlaysUnderAnotherTitle(t *testing.T) {
	f := newRegroupFixture(t)
	from, into, other := f.album("From"), f.album("Into"), f.album("Other")
	mine := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	f.track(other, "Different", nil)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Other", "01 - Different.m4a")); err != nil {
		t.Fatal(err)
	}
	mkdirs(t, local(f, "Channel/Other"))
	if err := os.Symlink(local(f, "Channel/From/01 - Song.flac"), local(f, "Channel/Other/01 - Different.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := f.moveTo(into.Id, mine); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: a track plays the file under a name of its own", err)
	}
	if !exists(local(f, "Channel/From/01 - Song.flac")) {
		t.Fatal("a refused move took the file away")
	}
}

func TestMovingALocalTrackWithAnUnnumberedFileRefusesToTakeItFromARetainedTrackThatPlaysItThroughALink(t *testing.T) {
	f := newRegroupFixture(t)
	from, into, other := f.album("From"), f.album("Into"), f.album("Other")
	mine := f.localTrack(from, "One", "Channel/From/recording.flac")
	f.track(other, "Song", nil)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Other", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	mkdirs(t, local(f, "Channel/Other"))
	if err := os.Symlink(local(f, "Channel/From/recording.flac"), local(f, "Channel/Other/01 - Song.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	if err := f.moveTo(into.Id, mine); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: a track plays the file through a numbered link", err)
	}
	if !exists(local(f, "Channel/From/recording.flac")) {
		t.Fatal("a refused move took the file away")
	}
}

func TestFindingATrackThatSharesAKeyNeitherScansTheLayoutNorListsAlbums(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", nil)
	other := f.track(f.album("Other"), "Song", nil)
	folders := newPlaybackFolders(f.app, localRoots(f.app))

	if sharer, err := keySharer(folders, track, album); err != nil || sharer != nil {
		t.Fatalf("got %v (%v), want no sharer: the two tracks are in folders of their own", sharer, err)
	}
	if folders.albums != nil || folders.artists != nil || len(folders.members) != 0 {
		t.Fatal("the lookup scanned the folders or listed the members of albums instead of asking for tracks of that title")
	}

	if err := os.RemoveAll(filepath.Join(f.root, "Channel", "Other")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "Channel", "Album"), filepath.Join(f.root, "Channel", "Other")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if sharer, err := keySharer(folders, track, album); err != nil || sharer == nil || sharer.Id != other.Id {
		t.Fatalf("got %v (%v), want the track whose folder became an alias made after the folders were first looked at", sharer, err)
	}
}

func TestRetitlingADownloadRefusesToTakeItFromARetainedRemoteTrackThatPlaysItThroughALink(t *testing.T) {
	f := newRegroupFixture(t)
	song := f.track(f.album("Album"), "Song", nil)
	f.track(f.album("Other"), "Encore", nil)
	link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a"), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	title := "Renamed"
	if _, _, err := editTracks(f, TrackEdit{Title: &title}, song); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: another track plays the file through a link", err)
	}
	if !exists(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")) || f.reload(song).GetString("title") != "Song" {
		t.Fatal("a refused retitle changed something")
	}
}

func TestMovingALocalTrackSeesLinksUnderASymlinkedLibraryRoot(t *testing.T) {
	f := newRegroupFixture(t)
	base := t.TempDir()
	real, link := filepath.Join(base, "real"), filepath.Join(base, "link")
	mkdirs(t, real)
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	f.localRoot = link
	setLocalPath(f, link)
	from, into, other := f.album("From"), f.album("Into"), f.album("Other")
	mine := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	f.track(other, "Different", nil)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Other", "01 - Different.m4a")); err != nil {
		t.Fatal(err)
	}
	mkdirs(t, local(f, "Channel/Other"))
	if err := os.Symlink(local(f, "Channel/From/01 - Song.flac"), local(f, "Channel/Other/01 - Different.flac")); err != nil {
		t.Fatal(err)
	}

	if err := f.moveTo(into.Id, mine); !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: a track plays the file through a link under the library root", err)
	}
}

func TestMovingManyDownloadedTracksReadsTheSourceAlbumNoMoreOftenThanMovingOne(t *testing.T) {
	f := newRegroupFixture(t)
	db, ok := f.app.ConcurrentDB().(*dbx.DB)
	if !ok {
		t.Skip("the database does not log its queries")
	}
	from, into := f.album("From"), f.album("Into")
	one := f.track(from, "One", nil)
	many := []*core.Record{f.track(from, "A", nil), f.track(from, "B", nil), f.track(from, "C", nil)}
	reads := 0
	db.QueryLogFunc = func(_ context.Context, _ time.Duration, query string, _ *sql.Rows, _ error) {
		if strings.HasSuffix(query, "[[tracks.album]] = '"+from.Id+"'") {
			reads++
		}
	}

	if err := f.moveTo(into.Id, one); err != nil {
		t.Fatal(err)
	}
	single := reads
	reads = 0
	if err := f.moveTo(into.Id, many...); err != nil {
		t.Fatal(err)
	}
	if reads != single || single == 0 {
		t.Fatalf("moving three tracks read the source album %d times, moving one %d", reads, single)
	}
}

func TestMovingALocalFileRefusesToMakeADanglingLinkOfItsNewFolderPlayableForAStreamedTrack(t *testing.T) {
	for _, tc := range []struct {
		target  string
		refused bool
	}{{"01 - Song.flac", true}, {"09 - Missing.flac", false}} {
		t.Run(tc.target, func(t *testing.T) {
			f := newRegroupFixture(t)
			from, into := f.album("From"), f.album("Into")
			one := f.localTrack(from, "One", "Channel/From/01 - Song.flac")
			streamed := f.track(into, "Encore", nil)
			streamed.Set("availability", AvailabilityStream)
			f.save(streamed)
			if err := os.Remove(filepath.Join(f.root, "Channel", "Into", "01 - Encore.m4a")); err != nil {
				t.Fatal(err)
			}
			mkdirs(t, local(f, "Channel/Into"))
			if err := os.Symlink(tc.target, local(f, "Channel/Into/02 - Encore.flac")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}

			err := f.moveTo(into.Id, one)
			if !tc.refused {
				if err != nil || !exists(local(f, "Channel/Into/01 - Song.flac")) {
					t.Fatalf("no link of the folder leads to the incoming file, yet the move failed: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidEdit) || !errors.Is(err, errAmbiguousDownloadedFile) {
				t.Fatalf("got %v, want a refusal: the move makes the dangling link play the streamed track's title", err)
			}
			if !exists(local(f, "Channel/From/01 - Song.flac")) || f.reload(one).GetString("album") != from.Id {
				t.Fatal("a refused move changed a file or a track")
			}
		})
	}
}

func TestCheckingRetainedPlayersReportsAMovedSourceThatCannotBeInspected(t *testing.T) {
	f := newRegroupFixture(t)

	err := checkRetainedPlayers(f.app, localRoots(f.app), []string{local(f, "Channel/Gone/01 - Song.flac")}, func(*core.Record) bool { return false })
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("got %v, want the missing source reported", err)
	}
}

func TestRetainedPlayersAreJudgedPerMovedPathTheyPlayThrough(t *testing.T) {
	f := newRegroupFixture(t)
	from, other := f.album("From"), f.album("Other")
	moving := local(f, "Channel/From/01 - Song.flac")
	f.localTrack(from, "One", "Channel/From/01 - Song.flac")
	elsewhere := local(f, "Channel/Elsewhere/02 - Else.flac")
	writeFile(t, elsewhere)
	retained := f.track(other, "Song", nil)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Other", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	mkdirs(t, local(f, "Channel/Other"))
	if err := os.Symlink(moving, local(f, "Channel/Other/01 - Song.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	var crossed []string
	keepsOnly := func(kept string) func(*core.Record, string) bool {
		return func(player *core.Record, path string) bool {
			if player.Id == retained.Id {
				crossed = append(crossed, path)
			}
			return path == kept
		}
	}
	if err := checkRetainedPlayersFor(f.app, localRoots(f.app), []string{moving, elsewhere}, keepsOnly(elsewhere)); !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: the track is not kept with the path it plays through", err)
	}
	if !slices.Equal(crossed, []string{moving}) {
		t.Fatalf("the player was judged against %v, want only the path it plays through", crossed)
	}
	if err := checkRetainedPlayersFor(f.app, localRoots(f.app), []string{moving, elsewhere}, keepsOnly(moving)); err != nil {
		t.Fatalf("the track goes with the path it plays through, yet: %v", err)
	}
}

func TestMovingSelectedTracksOutOfTheFolderAFolderLinkLeadsToKeepsOriginsDistinctPlayableAndOwnsTheForwardLink(t *testing.T) {
	f := newRegroupFixture(t)
	from, into := f.album("From"), f.albumBy("Into", f.artistNamed("Other"))
	one := f.localTrack(from, "One", "Channel/From/real.flac")
	two := f.localTrack(from, "Two", "Channel/From/real.flac")
	three := f.localTrack(from, "Three", "Channel/From/real.flac")
	for track, via := range map[*core.Record]string{two: "Via", three: "Via2"} {
		if err := os.Symlink(local(f, "Channel"), local(f, via)); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		track.Set("origin", "file://"+local(f, via+"/From/real.flac"))
		f.save(track)
	}
	uniqueLocalOrigins(f)

	if err := f.moveTo(into.Id, one, two, three); err != nil {
		t.Fatalf("every owner of the file was selected, yet the move failed: %v", err)
	}
	moved := local(f, "Other/Into/real.flac")
	origins := map[string]bool{}
	for _, track := range []*core.Record{one, two, three} {
		origins[originOf(f, track)] = true
		if got := localFile(f.app, f.reload(track), localRoots(f.app)); got != moved {
			t.Fatalf("track %s plays %q (origin %q), want %q", track.GetString("title"), got, originOf(f, track), moved)
		}
	}
	if len(origins) != 3 {
		t.Fatalf("the tracks share origins: %v", origins)
	}
	if !origins["file://"+local(f, "Channel/From/real.flac")] {
		t.Fatalf("no track owns the forwarding link, origins %v", origins)
	}

	result, err := ScanLocal(t.Context(), f.app)
	if err != nil || result.Added != 0 {
		t.Fatalf("scan added %d tracks (err %v), want none: the forwarding link has an owner", result.Added, err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 3 {
		t.Fatalf("%d tracks (err %v), want the 3 selected ones", count, err)
	}
}
