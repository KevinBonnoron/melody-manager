package services

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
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

type scanOutcome struct {
	result ScanResult
	err    error
}

// scanInBackground runs a scan and returns a bounded wait for its outcome; teardown releases the stalled probe before joining the worker.
func scanInBackground(t *testing.T, ctx context.Context, app core.App, cancel context.CancelFunc, releaseProbe func()) func() scanOutcome {
	t.Helper()
	done := make(chan scanOutcome, 1)
	go func() {
		result, err := ScanLocal(ctx, app)
		done <- scanOutcome{result, err}
	}()
	var got scanOutcome
	joined := false
	t.Cleanup(func() {
		cancel()
		releaseProbe()
		if joined {
			return
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the scan worker was not joined")
		}
	})
	return func() scanOutcome {
		t.Helper()
		if !joined {
			select {
			case got = <-done:
				joined = true
			case <-time.After(10 * time.Second):
				t.Fatal("the scan did not finish")
			}
		}
		return got
	}
}

func TestAStalledMediaReadDoesNotHoldUpAnEdit(t *testing.T) {
	f := newRegroupFixture(t)
	file := local(f, "Channel/Album/01.flac")
	writeFile(t, file)
	other := f.album("Other")
	started, releaseProbe := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	imported := make(chan error, 1)
	edited := make(chan error, 1)
	importPending, editPending, holdPending := true, false, false
	holdDone := make(chan struct{})
	defer func() {
		cancel()
		releaseProbe()
		if importPending {
			select {
			case <-imported:
			case <-time.After(10 * time.Second):
				t.Error("the import worker was not joined")
			}
		}
		if holdPending {
			select {
			case <-holdDone:
			case <-time.After(10 * time.Second):
				t.Error("the path hold worker was not joined")
			}
		}
		if editPending {
			select {
			case <-edited:
			case <-time.After(10 * time.Second):
				t.Error("the edit worker was not joined")
			}
		}
	}()
	defer cancel()
	go func() {
		_, err := ImportLocalPath(ctx, f.app, file, nil)
		imported <- err
	}()
	started()

	held := make(chan struct{})
	holdPending = true
	go func() {
		defer close(holdDone)
		release := HoldPaths(local(f, "Channel/Elsewhere"))
		close(held)
		release()
	}()
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		t.Error("an unrelated edit could not begin while a file was being read")
	}

	editPending = true
	go func() { edited <- EditAlbums(f.app, []string{other.Id}, AlbumEdit{Year: SetTo(2021)}) }()
	select {
	case err := <-edited:
		editPending = false
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a metadata-only edit waited for a stalled media read")
	}
	if got := f.reload(other).GetInt("year"); got != 2021 {
		t.Fatalf("year = %d, want the metadata-only edit's 2021", got)
	}

	cancel()
	select {
	case <-imported:
		importPending = false
	case <-time.After(10 * time.Second):
		t.Fatal("the import never finished")
	}
}

func TestAKnownFileIsInspectedBeforeTheGateIsTaken(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	track.Set("availability", AvailabilityNone)
	f.save(track)
	file := local(f, "Channel/Album/01.flac")

	oldInspect := presenceRegularFile
	defer func() { presenceRegularFile = oldInspect }()
	checks := 0
	presenceRegularFile = func(path string) (bool, error) {
		checks++
		return oldInspect(path)
	}
	inspectedFirst := func(write func() error) error {
		if checks != 2 {
			t.Errorf("%d filesystem inspections happened before the gate, want both", checks)
		}
		return write()
	}
	if _, err := ImportLocalPath(t.Context(), f.app, file, inspectedFirst); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q: the file was not restored after both inspections", got)
	}
}

func TestScanSkipsAFileThatWentWhileItWasRead(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.localRoot)
	file := local(f, "Aaa/Single/01.flac")
	writeFile(t, file)
	started, releaseProbe := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	scanned := scanInBackground(t, ctx, f.app, cancel, releaseProbe)
	started()

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	cancel()
	got := scanned()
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
	unrelated, err := filepath.Abs(filepath.Join(f.root, "Aaa", "Single", "01.flac"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, unrelated)
	started, releaseProbe := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	scanned := scanInBackground(t, ctx, f.app, cancel, releaseProbe)
	started()

	name := "New"
	if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
		t.Fatal(err)
	}
	wasNow := moveNow
	t.Cleanup(func() { moveNow = wasNow })
	moveNow = func() time.Time { return time.Now().Add(time.Hour) }
	cancel()
	if got := scanned(); got.err != nil {
		t.Fatalf("scan = %+v, %v", got.result, got.err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 2 {
		t.Fatalf("got %d tracks (%v), want the download and the one new file: the renamed download was imported as a local track", count, err)
	}
	localRecs, err := f.app.FindRecordsByFilter("tracks", "origin ~ {:p}", "", 0, 0, dbx.Params{"p": "file://"})
	if err != nil {
		t.Fatal(err)
	}
	if len(localRecs) != 1 || localRecs[0].GetString("origin") != "file://"+unrelated {
		t.Fatalf("local records = %d, want only %s: the renamed download acquired a local record", len(localRecs), unrelated)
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
	started, releaseProbe := stallingProbe(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	scanned := scanInBackground(t, ctx, f.app, cancel, releaseProbe)
	started()

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("a different recording"), 0o644); err != nil {
		t.Fatal(err)
	}
	cancel()
	if got := scanned(); got.result.Added != 0 {
		t.Fatalf("scan = %+v, %v; want nothing taken from a file that changed while it was read", got.result, got.err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 0 {
		t.Fatalf("got %d tracks (%v), want none", count, err)
	}
}

func TestScanDoesNotProbeTheFilesOfADownloadFolder(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	f.track(f.album("Album"), "Song", nil)
	stallingProbe(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	if result, err := ScanLocal(ctx, f.app); err != nil || result.Added != 0 {
		t.Fatalf("scan = %+v, %v; want the download left alone", result, err)
	}
	if exists(os.Getenv("PROBE_MARK")) {
		t.Fatal("a file of a download folder was probed before the folder was excluded")
	}
}

func TestScanRecognisesADownloadFolderReachedThroughAnAlias(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	f.track(f.album("Alias"), "Song", nil)
	alias, real := filepath.Join(f.root, "Channel", "Alias"), filepath.Join(f.root, "Channel", "Real")
	if err := os.Rename(alias, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	_, release := stallingProbe(t)
	release()

	if result, err := ScanLocal(t.Context(), f.app); err != nil || result.Added != 0 {
		t.Fatalf("scan = %+v, %v; want the download found through its alias left alone", result, err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 1 {
		t.Fatalf("got %d tracks (%v), want the download only", count, err)
	}
}

func TestAPipeNamedLikeADownloadIsNoRecording(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	pipe := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.Remove(pipe); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no pipes here: %v", err)
	}

	for _, mode := range []lookupMode{lookupPlay, lookupExact, lookupMove} {
		if found, _ := findLocalFile(f.app, track, localRoots(f.app), nil, mode); found.path != "" {
			t.Fatalf("mode %d: lookup returned %q, a pipe", mode, found.path)
		}
	}
}

func TestAKnownTrackWhoseFileBecameAPipeIsNotReportedPresent(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	track.Set("availability", AvailabilityNone)
	f.save(track)
	file := local(f, "Channel/Album/01.flac")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(file, 0o644); err != nil {
		t.Skipf("no pipes here: %v", err)
	}

	if _, err := ImportLocalPath(t.Context(), f.app, file, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityNone {
		t.Fatalf("availability = %q, want %q: a pipe is not the recording", got, AvailabilityNone)
	}
}

func TestMarkingAFilePresentKeepsATitleEditedAfterTheRecordWasRead(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "Old", "Channel/Album/01.flac")
	track.Set("availability", AvailabilityNone)
	f.save(track)
	read := f.reload(track)

	edited := f.reload(track)
	edited.Set("title", "New")
	f.save(edited)

	if changed, err := setLocalPresence(f.app, []*core.Record{read}, true); err != nil || changed != 1 {
		t.Fatalf("changed %d, %v; want the one record restored", changed, err)
	}
	fresh := f.reload(track)
	if got := fresh.GetString("title"); got != "New" {
		t.Fatalf("title = %q, want New: restoring the file wrote the stale title back", got)
	}
	if got := fresh.GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q, want %q", got, AvailabilityFile)
	}
}

func TestAnImportThatCouldNotProbeItsDurationIsMeasuredByTheNextScan(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.localRoot)
	file := local(f, "Aaa/Single/01.flac")
	writeFile(t, file)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(file, past, past); err != nil {
		t.Fatal(err)
	}
	tracks, err := f.app.FindCollectionByNameOrId("tracks")
	if err != nil {
		t.Fatal(err)
	}
	tracks.Fields.Add(&core.AutodateField{Name: "updated", OnCreate: true, OnUpdate: true})
	if err := f.app.Save(tracks); err != nil {
		t.Fatal(err)
	}
	_, release := stallingProbe(t)
	release()
	refused, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := ImportLocalPath(refused, f.app, file, nil); err != nil {
		t.Fatal(err)
	}
	track, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+file)
	if err != nil {
		t.Fatal(err)
	}
	var meta domain.TrackMetadata
	if err := track.UnmarshalJSONField("metadata", &meta); err != nil || !meta.Unmeasured || track.GetInt("duration") != 0 {
		t.Fatalf("duration %d, metadata %+v (%v); want an unmeasured record", track.GetInt("duration"), meta, err)
	}

	if _, err := ScanLocal(t.Context(), f.app); err != nil {
		t.Fatal(err)
	}
	track = f.reload(track)
	meta = domain.TrackMetadata{}
	if err := track.UnmarshalJSONField("metadata", &meta); err != nil {
		t.Fatal(err)
	}
	if got := track.GetInt("duration"); got != 1 || meta.Unmeasured || meta.MeasuredFrom == nil {
		t.Fatalf("duration %d, metadata %+v; want the 1 the probe measured, recorded as measured", got, meta)
	}
}

func TestAFileThatIsThereIsNotMarkedGoneAndTheGateIsNotEntered(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	file := local(f, "Channel/Album/01.flac")
	gate := func(write func() error) error {
		t.Error("the generation gate was entered for a file that is on the disk")
		return write()
	}

	if changed, err := SetLocalFilePresence(f.app, file, false, gate); err != nil || changed != 0 {
		t.Fatalf("changed %d, %v; want nothing changed for a file that is there", changed, err)
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q, want %q", got, AvailabilityFile)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	passed := false
	open := func(write func() error) error { passed = true; return write() }
	if changed, err := SetLocalFilePresence(f.app, file, false, open); err != nil || changed != 1 || !passed {
		t.Fatalf("changed %d, %v, gate entered %v; want the missing file marked gone through the gate", changed, err, passed)
	}
}

func TestAFileThatReappearsBeforeThePresenceSaveIsNotMarkedGone(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	file := local(f, "Channel/Album/01.flac")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	oldInspect := presenceRegularFile
	defer func() { presenceRegularFile = oldInspect }()
	checks := 0
	presenceRegularFile = func(path string) (bool, error) {
		checks++
		if checks == 2 {
			writeFile(t, file)
		}
		return oldInspect(path)
	}
	gate := func(write func() error) error {
		t.Error("the presence save was entered after the file reappeared")
		return write()
	}

	if changed, err := SetLocalFilePresence(f.app, file, false, gate); err != nil || changed != 0 {
		t.Fatalf("changed %d, %v; want the reappeared file left alone", changed, err)
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q, want the reappeared file kept present", got)
	}
}

func TestAnUnchangedPresenceRecordDoesNotHideTheSecondInspectionError(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	track.Set("availability", AvailabilityNone)
	f.save(track)
	file := local(f, "Channel/Album/01.flac")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	oldInspect := presenceRegularFile
	defer func() { presenceRegularFile = oldInspect }()
	calls := 0
	presenceRegularFile = func(path string) (bool, error) {
		calls++
		if calls == 2 {
			return false, os.ErrPermission
		}
		return oldInspect(path)
	}

	if changed, err := SetLocalFilePresence(f.app, file, false, nil); err == nil || changed != 0 {
		t.Fatalf("changed %d, err %v; want the second inspection error reported", changed, err)
	}
	if calls != 2 {
		t.Fatalf("inspections = %d, want both presence checks", calls)
	}
}

func TestANewFilesFoldersAreResolvedOutsideTheGateAndRecheckedAtAdmission(t *testing.T) {
	setup := func(t *testing.T) (*regroupFixture, string, *downloadFolders, *bool) {
		f := newRegroupFixture(t)
		file := local(f, "Aaa/Single/01.flac")
		writeFile(t, file)
		_, release := stallingProbe(t)
		release()
		inGate := false
		folders := &downloadFolders{
			load: func([]string) (map[string]bool, error) {
				if inGate {
					t.Error("the download folders were read under the gate")
				}
				return map[string]bool{}, nil
			},
			place: func(dir string) string {
				if inGate {
					t.Error("a folder was resolved on the filesystem under the gate")
				}
				return dir
			},
		}
		return f, file, folders, &inGate
	}

	t.Run("folders moved before admission and the file now sits in a download folder", func(t *testing.T) {
		f, file, folders, inGate := setup(t)
		gate := func(write func() error) error {
			folderMoves.Add(1)
			folders.load = func([]string) (map[string]bool, error) {
				if *inGate {
					t.Error("the download folders were read under the gate")
				}
				return map[string]bool{filepath.Dir(file): true}, nil
			}
			*inGate = true
			defer func() { *inGate = false }()
			return write()
		}

		if _, err := importFile(t.Context(), f.app, file, gate, folders); err != nil {
			t.Fatal(err)
		}
		if _, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+file); err == nil {
			t.Fatal("a download was imported as a local track")
		}
	})

	t.Run("folders moved before admission and the file is still no download", func(t *testing.T) {
		f, file, folders, inGate := setup(t)
		moved := false
		gate := func(write func() error) error {
			if !moved {
				moved = true
				folderMoves.Add(1)
			}
			*inGate = true
			defer func() { *inGate = false }()
			return write()
		}

		if _, err := importFile(t.Context(), f.app, file, gate, folders); err != nil {
			t.Fatal(err)
		}
		track, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+file)
		if err != nil {
			t.Fatalf("the file was not imported: %v", err)
		}
		if track.GetString("title") != "01" || track.GetInt("duration") != 1 || track.GetString("source") != localSource {
			t.Fatalf("imported title %q, duration %d, source %q; want 01, 1, local", track.GetString("title"), track.GetInt("duration"), track.GetString("source"))
		}
	})
}

func TestDownloadFolderRevisionIncludesPlaybackLayoutMetadata(t *testing.T) {
	tests := []struct {
		name   string
		change func(f *regroupFixture, track, album, other *core.Record)
	}{
		{name: "track title", change: func(f *regroupFixture, track, _, _ *core.Record) {
			track.Set("title", "Renamed")
			f.save(track)
		}},
		{name: "track artists", change: func(f *regroupFixture, track, _, other *core.Record) {
			track.Set("artists", []string{other.Id})
			f.save(track)
		}},
		{name: "track album including merge relocation", change: func(f *regroupFixture, track, _, _ *core.Record) {
			into := f.album("Into")
			track.Set("album", into.Id)
			f.save(track)
		}},
		{name: "album name", change: func(f *regroupFixture, _, album, _ *core.Record) {
			album.Set("name", "Renamed")
			f.save(album)
		}},
		{name: "album artists", change: func(f *regroupFixture, track, album, other *core.Record) {
			album.Set("artists", []string{other.Id})
			f.save(album)
		}},
		{name: "album video origin", change: func(f *regroupFixture, _, album, _ *core.Record) {
			album.Set("videoOrigin", "https://example.com/video")
			f.save(album)
		}},
		{name: "artist name", change: func(f *regroupFixture, _, _, _ *core.Record) {
			artist := f.reload(f.artist)
			artist.Set("name", "Renamed")
			f.save(artist)
		}},
		{name: "track source", change: func(f *regroupFixture, track, _, _ *core.Record) {
			track.Set("source", localSource)
			f.save(track)
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album := f.album("Album")
			track := f.downloadedBy(album, f.artist, 1, "Song")
			other := f.artistNamed("Other")
			folders := newDownloadFolders(f.app)
			loads := 0
			load := folders.load
			folders.load = func(roots []string) (map[string]bool, error) {
				loads++
				return load(roots)
			}
			if _, err := folders.refresh(); err != nil {
				t.Fatal(err)
			}
			if _, err := folders.refresh(); err != nil || loads != 1 {
				t.Fatalf("loads = %d, %v; want an unchanged snapshot reused", loads, err)
			}
			moves := folderMoves.Load()
			test.change(f, f.reload(track), f.reload(album), other)
			if folderMoves.Load() != moves {
				t.Fatal("the metadata-only change was counted as a disk move")
			}
			if folders.current() {
				t.Fatal("the playback layout change left the old folder snapshot current")
			}
			if _, err := folders.refresh(); err != nil || loads != 2 {
				t.Fatalf("loads = %d, %v; want the changed layout reloaded", loads, err)
			}
		})
	}
}

func TestDownloadFolderRevisionIncludesConfiguredPlaybackRoots(t *testing.T) {
	for _, test := range []struct {
		name, provider, field string
	}{
		{name: "local playback root", provider: "local", field: "path"},
		{name: "provider download path", provider: "youtube", field: "downloadPath"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newRegroupFixture(t)
			folders := newDownloadFolders(f.app)
			loads := 0
			load := folders.load
			folders.load = func(roots []string) (map[string]bool, error) {
				loads++
				return load(roots)
			}
			if _, err := folders.refresh(); err != nil {
				t.Fatal(err)
			}
			if _, err := folders.refresh(); err != nil || loads != 1 {
				t.Fatalf("loads = %d, %v; want an unchanged snapshot reused", loads, err)
			}

			cfg, err := f.app.FindFirstRecordByFilter("provider_config", "type = {:t}", dbx.Params{"t": test.provider})
			if err != nil {
				t.Fatal(err)
			}
			cfg.Set("config", map[string]any{test.field: t.TempDir()})
			f.save(cfg)
			if folders.current() {
				t.Fatal("the configured root change left the old folder snapshot current")
			}
			if _, err := folders.refresh(); err != nil || loads != 2 {
				t.Fatalf("loads = %d, %v; want the changed roots reloaded without playback tracks", loads, err)
			}
		})
	}
}

func TestAConfiguredRootEditBeforeImportAdmissionRefreshesFoldersOutsideTheGate(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("New")
	f.downloadedBy(album, f.artist, 1, "Song")
	newRoot := t.TempDir()
	file := filepath.Join(newRoot, "Channel", "New", "01.flac")
	writeFile(t, file)
	_, releaseProbe := stallingProbe(t)
	releaseProbe()
	folders := newDownloadFolders(f.app)
	inGate := false
	load := folders.load
	folders.load = func(roots []string) (map[string]bool, error) {
		if inGate {
			t.Error("the download folders were read under the gate")
		}
		return load(roots)
	}
	place := folders.place
	folders.place = func(dir string) string {
		if inGate {
			t.Error("a folder was resolved on the filesystem under the gate")
		}
		return place(dir)
	}
	gate := func(write func() error) error {
		cfg, err := f.app.FindFirstRecordByFilter("provider_config", "type = 'youtube'")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Set("config", map[string]any{"downloadPath": newRoot})
		f.save(cfg)
		inGate = true
		defer func() { inGate = false }()
		return write()
	}

	if albumID, err := importFile(t.Context(), f.app, file, gate, folders); err != nil || albumID != "" {
		t.Fatalf("album %q, %v; want the new download folder left out of the local library", albumID, err)
	}
	if _, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+file); err == nil {
		t.Fatal("a download was imported as a local track after its configured root changed")
	}
}

func TestAPlaybackLayoutEditBeforeImportAdmissionRefreshesFolders(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Old")
	f.downloadedBy(album, f.artist, 1, "Song")
	file := filepath.Join(f.root, "Channel", "New", "01.flac")
	writeFile(t, file)
	_, releaseProbe := stallingProbe(t)
	releaseProbe()
	folders := newDownloadFolders(f.app)
	oldSpellings := scanGuardSpellings
	defer func() { scanGuardSpellings = oldSpellings }()
	scanGuardSpellings = func(path string) []string {
		changed := f.reload(album)
		changed.Set("name", "New")
		f.save(changed)
		return oldSpellings(path)
	}

	if albumID, err := importFile(t.Context(), f.app, file, nil, folders); err != nil || albumID != "" {
		t.Fatalf("album %q, %v; want the new download folder left out of the local library", albumID, err)
	}
	if _, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+file); err == nil {
		t.Fatal("a download was imported as a local track after a metadata-only rename")
	}
}

func TestAStalledBackfillInspectionDoesNotHoldUpAnUnrelatedEdit(t *testing.T) {
	for _, step := range []string{"guard resolution", "content recheck"} {
		t.Run(step, func(t *testing.T) {
			f, _, track, path := localTypeFixture(t)
			other := f.album("Other")
			_, releaseProbe := stallingProbe(t)
			releaseProbe()
			entered, release := make(chan struct{}), make(chan struct{})
			oldSpellings, oldStat := scanGuardSpellings, scanRestat
			if step == "guard resolution" {
				scanGuardSpellings = func(path string) []string {
					close(entered)
					<-release
					return oldSpellings(path)
				}
			} else {
				stalled := false
				scanRestat = func(path string) (os.FileInfo, error) {
					if !stalled {
						stalled = true
						close(entered)
						<-release
					}
					return oldStat(path)
				}
			}
			done := make(chan error, 1)
			edited := make(chan error, 1)
			editPending := false
			go func() {
				if step == "guard resolution" {
					done <- updateTracksAt(f.app, path, []string{track.Id}, func(*core.Record) bool { return false })
				} else {
					done <- remeasureChanged(t.Context(), f.app, path, []*core.Record{track})
				}
			}()
			defer func() {
				close(release)
				if err := <-done; err != nil {
					t.Errorf("backfill failed: %v", err)
				}
				if editPending {
					<-edited
				}
				scanGuardSpellings, scanRestat = oldSpellings, oldStat
			}()

			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("the inspection did not start")
			}
			editPending = true
			go func() { edited <- EditAlbums(f.app, []string{other.Id}, AlbumEdit{Year: SetTo(2021)}) }()
			select {
			case err := <-edited:
				editPending = false
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("an unrelated edit waited for a stalled scan inspection")
			}
			if got := f.reload(other).GetInt("year"); got != 2021 {
				t.Fatalf("year = %d, want the unrelated edit's 2021", got)
			}
		})
	}
}

func TestDownloadFolderLoadUsesTheRootsOfItsRevisionAcrossAConfigurationRoundTrip(t *testing.T) {
	f := newRegroupFixture(t)
	f.downloadedBy(f.album("Album"), f.artist, 1, "Song")
	folders := newDownloadFolders(f.app)
	config, err := f.app.FindFirstRecordByFilter("provider_config", "type = 'youtube'")
	if err != nil {
		t.Fatal(err)
	}
	old := config.Get("config")
	replacement := t.TempDir()
	load := folders.load
	folders.load = func(roots []string) (map[string]bool, error) {
		config.Set("config", map[string]any{"downloadPath": replacement})
		f.save(config)
		dirs, err := load(roots)
		config.Set("config", old)
		f.save(config)
		return dirs, err
	}
	if _, err := folders.refresh(); err != nil {
		t.Fatal(err)
	}
	if !folders.current() || !folders.holds(filepath.Join(f.root, "Channel", "Album", "Song.m4a")) {
		t.Fatal("a configuration round trip admitted folders from a different root")
	}
	if folders.holds(filepath.Join(replacement, "Channel", "Album", "Song.m4a")) {
		t.Fatal("the snapshot contains the transient playback root")
	}
}
