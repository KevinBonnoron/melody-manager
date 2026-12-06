package services

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// stallingProbe puts an ffprobe on the path that waits for a file to appear, and tells when it was started.
func stallingProbe(t *testing.T) (started func(), release func()) {
	t.Helper()
	bin, marks := t.TempDir(), t.TempDir()
	script := "#!/bin/sh\nif [ ! -e \"$PROBE_RELEASE\" ]; then\n  touch \"$PROBE_MARK\"\n  while [ ! -e \"$PROBE_RELEASE\" ]; do sleep 0.02; done\nfi\necho 1\n"
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	mark, gate := filepath.Join(marks, "mark"), filepath.Join(marks, "release")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PROBE_MARK", mark)
	t.Setenv("PROBE_RELEASE", gate)

	started = func() {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for !exists(mark) {
			select {
			case <-deadline:
				t.Fatal("the media was never read")
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	release = func() { writeFile(t, gate) }
	t.Cleanup(release)
	return started, release
}

func TestAStalledMediaReadDoesNotHoldUpAnEdit(t *testing.T) {
	f := newRegroupFixture(t)
	file := local(f, "Channel/Album/01.flac")
	writeFile(t, file)
	started, _ := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	imported := make(chan error, 1)
	go func() { imported <- ImportLocalPath(ctx, f.app, file, nil) }()
	started()

	held := make(chan func(), 1)
	go func() { held <- HoldPaths(local(f, "Channel/Elsewhere")) }()
	select {
	case release := <-held:
		release()
	case <-time.After(2 * time.Second):
		t.Error("an unrelated edit could not begin while a file was being read")
	}

	cancel()
	select {
	case <-imported:
	case <-time.After(10 * time.Second):
		t.Fatal("the import never finished")
	}
}

func TestScanSkipsAFileThatWentWhileItWasRead(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.localRoot)
	file := local(f, "Aaa/Single/01.flac")
	writeFile(t, file)
	started, _ := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type outcome struct {
		result ScanResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := ScanLocal(ctx, f.app)
		done <- outcome{result, err}
	}()
	started()

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	cancel()
	got := <-done
	if got.err != nil || got.result.Added != 0 {
		t.Fatalf("scan = %+v, %v; want the vanished file left out", got.result, got.err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 0 {
		t.Fatalf("got %d tracks (%v), want none: a file that is gone was imported", count, err)
	}
}

func TestScanLeavesADownloadAloneWhoseFolderAnEditRenamedDuringTheWalk(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	zed := f.artistNamed("Zed")
	album := f.albumBy("Old", zed)
	f.downloadedBy(album, zed, 1, "Song")
	writeFile(t, filepath.Join(f.root, "Aaa", "Single", "01.flac"))
	started, _ := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan ScanResult, 1)
	go func() {
		result, _ := ScanLocal(ctx, f.app)
		done <- result
	}()
	started()

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	wasNow := moveNow
	t.Cleanup(func() { moveNow = wasNow })
	moveNow = func() time.Time { return time.Now().Add(time.Hour) }
	cancel()
	<-done
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 2 {
		t.Fatalf("got %d tracks (%v), want the download and the one new file: the renamed download was imported as a local track", count, err)
	}
}

func TestScanDoesNotWaitOnAPipeThatIsNamedLikeAudio(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.localRoot)
	pipe := local(f, "Aaa/Single/pipe.flac")
	mkdirs(t, filepath.Dir(pipe))
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no pipes here: %v", err)
	}

	done := make(chan ScanResult, 1)
	go func() {
		result, _ := ScanLocal(t.Context(), f.app)
		done <- result
	}()
	select {
	case result := <-done:
		if result.Added != 0 {
			t.Fatalf("scan = %+v, want the pipe left out", result)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the scan waited on a pipe")
	}
}

func TestScanDoesNotKeepWhatItReadFromAFileThatWasReplaced(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.localRoot)
	file := local(f, "Aaa/Single/01.flac")
	writeFile(t, file)
	started, _ := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan ScanResult, 1)
	go func() {
		result, _ := ScanLocal(ctx, f.app)
		done <- result
	}()
	started()

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("a different recording"), 0o644); err != nil {
		t.Fatal(err)
	}
	cancel()
	if result := <-done; result.Added != 0 {
		t.Fatalf("scan = %+v, want nothing taken from a file that changed while it was read", result)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 0 {
		t.Fatalf("got %d tracks (%v), want none", count, err)
	}
}
