package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	close(leave)
	select {
	case release := <-held:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the hold never began once the update finished")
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
	if _, err := SetLocalFilePresence(f.app, file, false); !errors.Is(err, ErrPathInMotion) {
		t.Fatalf("marking gone: %v, want the update refused", err)
	}
	if err := ImportLocalPath(t.Context(), f.app, file, nil); !errors.Is(err, ErrPathInMotion) {
		t.Fatalf("importing: %v, want the update refused", err)
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q while the file was held", got)
	}

	release()
	now = now.Add(moveGrace + time.Nanosecond)
	if changed, err := SetLocalFilePresence(f.app, file, false); err != nil || changed != 1 {
		t.Fatalf("after the hold: changed %d, %v; want the record updated", changed, err)
	}
}

func TestANewFileIsNotImportedWhileAMoveHoldsIt(t *testing.T) {
	f := newRegroupFixture(t)
	file := local(f, "Channel/Album/01.flac")
	writeFile(t, file)

	defer HoldPaths(filepath.Dir(file))()
	if err := ImportLocalPath(t.Context(), f.app, file, nil); !errors.Is(err, ErrPathInMotion) {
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
	go func() { imported <- ImportLocalPath(ctx, f.app, file, nil) }()
	<-entered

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
