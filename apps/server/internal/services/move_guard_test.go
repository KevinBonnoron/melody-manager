package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

func TestMoveGuardSeesThroughASymlinkedLibraryRoot(t *testing.T) {
	real, link := t.TempDir(), filepath.Join(t.TempDir(), "library")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	mkdirs(t, filepath.Join(real, "Artist", "Album"), filepath.Join(real, "Other"))

	defer HoldPaths(filepath.Join(link, "Artist", "Album"))()
	if !PathInMotion(filepath.Join(real, "Artist", "Album", "01.flac")) {
		t.Fatal("an event named through the resolved root escaped a hold named through the link")
	}

	defer HoldPaths(filepath.Join(real, "Other"))()
	if !PathInMotion(filepath.Join(link, "Other", "01.flac")) {
		t.Fatal("an event named through the link escaped a hold named through the resolved root")
	}
}

func TestAGuardedUpdateIsRefusedWhileThePathIsHeld(t *testing.T) {
	dir := t.TempDir()
	defer HoldPaths(dir)()

	ran := false
	err := UnlessInMotion(filepath.Join(dir, "01.flac"), func() error { ran = true; return nil })
	if !errors.Is(err, ErrPathInMotion) || ran {
		t.Fatalf("err = %v, ran = %v; want the update refused", err, ran)
	}
}

func TestAHoldWaitsForAGuardedUpdateToFinish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "01.flac")
	entered, leave, held := make(chan struct{}), make(chan struct{}), make(chan func(), 1)
	var leaveOnce sync.Once
	releaseWriter := func() { leaveOnce.Do(func() { close(leave) }) }
	defer releaseWriter()
	go func() {
		_ = UnlessInMotion(path, func() error {
			close(entered)
			<-leave
			return nil
		})
	}()
	<-entered
	go func() { held <- HoldPaths(path) }()

	select {
	case release := <-held:
		release()
		t.Fatal("a hold began while a guarded update was running")
	case <-time.After(100 * time.Millisecond):
	}
	releaseWriter()
	select {
	case release := <-held:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the hold never began once the update finished")
	}
}

func TestAMoveThatOverlapsAStalledGuardedWriteIsRefusedInsteadOfHoldingTheEditLock(t *testing.T) {
	f := newRegroupFixture(t)
	old, other := f.album("Old"), f.album("Other")
	f.localTrack(old, "One", "Channel/Old/01.flac")
	entered, leave := make(chan struct{}), make(chan struct{})
	go func() {
		_ = UnlessInMotion(local(f, "Channel/Old/01.flac"), func() error {
			close(entered)
			<-leave
			return nil
		})
	}()
	<-entered

	name := "New"
	renamed := make(chan error, 1)
	go func() { renamed <- EditAlbums(f.app, []string{old.Id}, AlbumEdit{Name: &name}) }()
	select {
	case err := <-renamed:
		if !errors.Is(err, ErrEditBusy) {
			t.Fatalf("got %v, want the rename refused as busy", err)
		}
	case <-time.After(5 * time.Second):
		close(leave)
		t.Fatal("the rename waited for the stalled write while holding the edit lock")
	}

	year := 2020
	edited := make(chan error, 1)
	go func() {
		edited <- EditAlbums(f.app, []string{other.Id}, AlbumEdit{Year: Nullable[int]{Set: true, Value: &year}})
	}()
	select {
	case err := <-edited:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		close(leave)
		t.Fatal("an unrelated edit waited behind the refused rename")
	}

	close(leave)
	if f.reload(old).GetString("name") != "Old" {
		t.Fatal("a refused rename changed the album")
	}
}

func TestAMoveOverlappingAnIntermediateLinkOfAGuardedWriteIsRefusedWhileDisjointEditsProceed(t *testing.T) {
	f := newRegroupFixture(t)
	old, other := f.album("Old"), f.album("Other")
	f.localTrack(old, "One", "Channel/Old/01.flac")
	f.localTrack(other, "Two", "Channel/Other/02.flac")
	writeFile(t, local(f, "Stable/real.flac"))
	mkdirs(t, local(f, "Links"))
	if err := os.Symlink(local(f, "Stable/real.flac"), local(f, "Channel/Old/hop.flac")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(local(f, "Channel/Old/hop.flac"), local(f, "Links/alias.flac")); err != nil {
		t.Fatal(err)
	}
	entered, leave := make(chan struct{}), make(chan struct{})
	defer close(leave)
	go func() {
		_ = UnlessInMotion(local(f, "Links/alias.flac"), func() error {
			close(entered)
			<-leave
			return nil
		})
	}()
	<-entered

	name := "New"
	if err := EditAlbums(f.app, []string{old.Id}, AlbumEdit{Name: &name}); !errors.Is(err, ErrEditBusy) {
		t.Fatalf("got %v, want the rename refused as busy: the write reaches its file through a link in the folder", err)
	}
	if !exists(local(f, "Channel/Old/hop.flac")) || f.reload(old).GetString("name") != "Old" {
		t.Fatal("a refused rename changed the album or the folder")
	}

	renamed := "Renamed"
	if err := EditAlbums(f.app, []string{other.Id}, AlbumEdit{Name: &renamed}); err != nil {
		t.Fatalf("a rename of a folder the write does not touch was refused: %v", err)
	}
	if !exists(local(f, "Channel/Renamed/02.flac")) {
		t.Fatal("the disjoint rename did not move its folder")
	}
}

func TestAStalledGuardedUpdateHoldsUpNoHoldOnOtherPaths(t *testing.T) {
	entered, leave := make(chan struct{}), make(chan struct{})
	defer close(leave)
	go func() {
		_ = UnlessInMotion(filepath.Join(t.TempDir(), "01.flac"), func() error {
			close(entered)
			<-leave
			return nil
		})
	}()
	<-entered

	held := make(chan func(), 1)
	go func() { held <- HoldPaths(filepath.Join(t.TempDir(), "Other")) }()
	select {
	case release := <-held:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("a hold on unrelated paths waited for a stalled update")
	}
}

func TestAnEditThatMovesNothingDoesNotWaitForAStalledGuardedUpdate(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	entered, leave := make(chan struct{}), make(chan struct{})
	defer close(leave)
	go func() {
		_ = UnlessInMotion(local(f, "Channel/Album/01.flac"), func() error {
			close(entered)
			<-leave
			return nil
		})
	}()
	<-entered

	year := 2020
	done := make(chan error, 1)
	go func() {
		done <- EditAlbums(f.app, []string{album.Id}, AlbumEdit{Year: Nullable[int]{Set: true, Value: &year}})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an edit that moves nothing waited for a stalled update")
	}
}

func TestPresenceIsNotChangedWhileAMoveHoldsTheFile(t *testing.T) {
	was, wasNow := moveGrace, moveNow
	defer func() { moveGrace, moveNow = was, wasNow }()
	now := time.Now()
	moveNow = func() time.Time { return now }

	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.localTrack(album, "One", "Channel/Album/01.flac")
	file := local(f, "Channel/Album/01.flac")

	release := HoldPaths(filepath.Dir(file))
	if _, err := SetLocalFilePresence(f.app, file, false, nil); !errors.Is(err, ErrPathInMotion) {
		t.Fatalf("marking gone: %v, want the update refused", err)
	}
	if _, err := ImportLocalPath(t.Context(), f.app, file, nil); !errors.Is(err, ErrPathInMotion) {
		t.Fatalf("importing: %v, want the update refused", err)
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q while the file was held", got)
	}

	release()
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	now = now.Add(moveGrace + time.Nanosecond)
	if changed, err := SetLocalFilePresence(f.app, file, false, nil); err != nil || changed != 1 {
		t.Fatalf("after the hold: changed %d, %v; want the record updated", changed, err)
	}
}

func TestANewFileIsNotImportedWhileAMoveHoldsIt(t *testing.T) {
	f := newRegroupFixture(t)
	file := local(f, "Channel/Album/01.flac")
	writeFile(t, file)

	defer HoldPaths(filepath.Dir(file))()
	if _, err := ImportLocalPath(t.Context(), f.app, file, nil); !errors.Is(err, ErrPathInMotion) {
		t.Fatalf("got %v, want the import refused", err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 0 {
		t.Fatalf("got %d tracks (%v), want none: the file was imported while held", count, err)
	}
}

func TestAHoldWaitsForTheImportOfANewFileToBePersisted(t *testing.T) {
	f := newRegroupFixture(t)
	file := local(f, "Channel/Album/01.flac")
	writeFile(t, file)
	entered, leave := make(chan struct{}), make(chan struct{})
	f.app.OnRecordCreate("artists").BindFunc(func(e *core.RecordEvent) error {
		close(entered)
		<-leave
		return e.Next()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	imported := make(chan error, 1)
	go func() {
		_, err := ImportLocalPath(ctx, f.app, file, nil)
		imported <- err
	}()
	select {
	case <-entered:
	case err := <-imported:
		t.Fatalf("the import ended before persisting its artist: %v", err)
	case <-time.After(5 * time.Second):
		cancel()
		close(leave)
		select {
		case <-imported:
		case <-time.After(5 * time.Second):
		}
		t.Fatal("the import never reached the artist save")
	}

	held := make(chan func(), 1)
	go func() { held <- HoldPaths(filepath.Dir(file)) }()
	select {
	case release := <-held:
		release()
		t.Error("a hold began while the new file was being persisted")
	case <-time.After(100 * time.Millisecond):
	}

	cancel()
	close(leave)
	if err := <-imported; err != nil {
		t.Fatal(err)
	}
	select {
	case release := <-held:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the hold never began once the import finished")
	}
}
