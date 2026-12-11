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

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
)

func TestScanLocalRestoresKnownFilesAndLeavesDownloadsAlone(t *testing.T) {
	f, release, known, _ := localTypeFixture(t)
	if err := os.Remove(filepath.Join(f.root, "Channel", AlbumDirectoryName(release), "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	known.Set("availability", AvailabilityNone)
	f.save(known)
	f.track(f.album("Downloaded"), "Clip", nil)

	configs, err := f.app.FindCollectionByNameOrId("provider_config")
	if err != nil {
		t.Fatal(err)
	}
	local := core.NewRecord(configs)
	local.Set("type", "local")
	local.Set("config", map[string]any{"path": f.root})
	f.save(local)

	result, err := ScanLocal(t.Context(), f.app)
	if err != nil {
		t.Fatal(err)
	}
	if result.Added != 0 || result.Restored != 1 {
		t.Fatalf("scan = %+v, want the known file restored and the downloaded one left alone", result)
	}
	fresh, err := f.app.FindRecordById("tracks", known.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got := fresh.GetString("availability"); got != AvailabilityFile {
		t.Fatalf("availability = %q, want %q", got, AvailabilityFile)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 2 {
		t.Fatalf("got %d tracks, want the two that were there: %v", count, err)
	}
}

func TestStagedSegmentsAreNeverImported(t *testing.T) {
	f := newRegroupFixture(t)
	staged := filepath.Join(f.localRoot, "Channel", "Album", stagedPrefix+"123.m4a")
	writeFile(t, staged)

	result, err := ScanLocal(t.Context(), f.app)
	if err != nil || result.Added != 0 {
		t.Fatalf("scan = %+v, %v; want the staged file left alone", result, err)
	}
	if _, err := ImportLocalPath(t.Context(), f.app, staged, nil); err != nil {
		t.Fatal(err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 0 {
		t.Fatalf("got %d tracks, want none: %v", count, err)
	}
}

func TestAFailedRemeasureLeavesTheRecordAsItWas(t *testing.T) {
	f, _, known, path := localTypeFixture(t)
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		return errors.New("refused")
	})

	if err := remeasureChanged(t.Context(), f.app, path, []*core.Record{known}); err == nil {
		t.Fatal("the refused save was not reported")
	}
	if got := known.GetInt("duration"); got != 1800 {
		t.Fatalf("duration in memory = %d after a refused save, want the stored 1800", got)
	}
}

func TestARemeasureAfterAMoveRefreshesTheAlbumTheTrackIsIn(t *testing.T) {
	f, _, known, path := localTypeFixture(t)
	elsewhere := f.album("Elsewhere")
	elsewhere.Set("type", "mix")
	f.save(elsewhere)
	moved, err := f.app.FindRecordById("tracks", known.Id)
	if err != nil {
		t.Fatal(err)
	}
	moved.Set("album", elsewhere.Id)
	f.save(moved)

	if err := remeasureChanged(t.Context(), f.app, path, []*core.Record{f.reload(moved)}); err != nil {
		t.Fatal(err)
	}
	fresh, err := f.app.FindRecordById("albums", elsewhere.Id)
	if err != nil {
		t.Fatal(err)
	}
	if got := fresh.GetString("type"); got != "single" {
		t.Fatalf("type of the album the track moved to = %q, want single", got)
	}
}

func TestAProbeOfAFileThatWasReplacedDoesNotOverwriteTheReplacementsMeasure(t *testing.T) {
	measured := func(t *testing.T) (*regroupFixture, *core.Record, string) {
		f := newRegroupFixture(t)
		known := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
		known.Set("duration", 1800)
		known.Set("metadata", map[string]any{"measuredFrom": 1})
		f.save(known)
		return f, known, local(f, "Channel/Album/01.flac")
	}

	t.Run("replaced while it was probed", func(t *testing.T) {
		f, known, path := measured(t)
		started, release := stallingProbe(t)
		done := make(chan error, 1)
		go func() { done <- remeasureChanged(t.Context(), f.app, path, []*core.Record{f.reload(known)}) }()
		started()
		if err := os.WriteFile(path, []byte("a longer replacement recording"), 0o644); err != nil {
			t.Fatal(err)
		}
		release()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := f.reload(known).GetInt("duration"); got != 1800 {
			t.Fatalf("duration = %d, want the stored 1800: the probe described the file that was replaced", got)
		}
	})

	t.Run("replaced after the probe while admission is delayed", func(t *testing.T) {
		f, known, path := measured(t)
		_, releaseProbe := stallingProbe(t)
		releaseProbe()
		oldStat := scanRestat
		second, releaseSecond := make(chan struct{}), make(chan struct{})
		var releaseOnce, unlockOnce sync.Once
		calls := 0
		scanRestat = func(path string) (os.FileInfo, error) {
			calls++
			if calls == 2 {
				close(second)
				<-releaseSecond
			}
			return oldStat(path)
		}
		editMu.Lock()
		unlock := func() { unlockOnce.Do(editMu.Unlock) }
		release := func() { releaseOnce.Do(func() { close(releaseSecond) }) }
		done := make(chan error, 1)
		finished := false
		defer func() {
			release()
			unlock()
			if !finished {
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("the delayed measurement worker was not joined")
				}
			}
			scanRestat = oldStat
		}()
		go func() { done <- remeasureChanged(t.Context(), f.app, path, []*core.Record{f.reload(known)}) }()
		select {
		case <-second:
		case <-time.After(5 * time.Second):
			t.Fatal("the measurement did not reach its admission recheck")
		}
		if err := os.WriteFile(path, []byte("a longer replacement recording"), 0o644); err != nil {
			t.Fatal(err)
		}
		release()
		unlock()
		err := <-done
		finished = true
		if err != nil {
			t.Fatal(err)
		}
		if got := f.reload(known).GetInt("duration"); got != 1800 {
			t.Fatalf("duration = %d, want the stored 1800 after the delayed admission saw a replacement", got)
		}
	})

	t.Run("unchanged while it was probed", func(t *testing.T) {
		f, known, path := measured(t)
		_, release := stallingProbe(t)
		release()
		if err := remeasureChanged(t.Context(), f.app, path, []*core.Record{f.reload(known)}); err != nil {
			t.Fatal(err)
		}
		if got := f.reload(known).GetInt("duration"); got != 1 {
			t.Fatalf("duration = %d, want the 1 the probe measured", got)
		}
	})
}

func TestAFailedNumberingLeavesTheRecordAsItWas(t *testing.T) {
	f, _, known, path := localTypeFixture(t, "track=1", "tracktotal=8")
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		return errors.New("refused")
	})

	if err := numberKnownTrack(f.app, path, []*core.Record{known}); err == nil {
		t.Fatal("the refused save was not reported")
	}
	var meta domain.TrackMetadata
	if err := known.UnmarshalJSONField("metadata", &meta); err != nil {
		t.Fatal(err)
	}
	if meta.TrackNumber != nil || meta.TotalTracks != nil {
		t.Fatalf("numbering kept in memory after a refused save: %+v", meta)
	}
}

func TestScanLeavesADownloadAloneAfterTheFirstCreditOfItsTrackChanged(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.root)
	other := f.artistNamed("Other")
	album := f.album("Album")
	f.downloadedBy(album, other, 1, "Song")

	result, err := ScanLocal(t.Context(), f.app)
	if err != nil || result.Added != 0 {
		t.Fatalf("scan = %+v, %v; want the download left alone: its track is credited to another artist than its album", result, err)
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 1 {
		t.Fatalf("got %d tracks (%v), want the one that was there", count, err)
	}
}

func TestNumberBackfillKeepsStoredDiscNumber(t *testing.T) {
	f, _, track, path := localTypeFixture(t, "track=1", "tracktotal=8")
	track.Set("metadata", map[string]any{"measuredFrom": 0, "discNumber": 2})
	f.save(track)

	if err := numberKnownTrack(f.app, path, []*core.Record{f.reload(track)}); err != nil {
		t.Fatal(err)
	}
	var meta domain.TrackMetadata
	if err := f.reload(track).UnmarshalJSONField("metadata", &meta); err != nil {
		t.Fatal(err)
	}
	if meta.DiscNumber == nil || *meta.DiscNumber != 2 || meta.TrackNumber == nil || *meta.TrackNumber != 1 || meta.TotalTracks == nil || *meta.TotalTracks != 8 {
		t.Fatalf("metadata %+v, want the stored disc 2 with the file's track 1 of 8", meta)
	}
}

func TestABackfillDoesNotOverwriteAnEditThatCommitsDuringItsRead(t *testing.T) {
	f, _, track, path := localTypeFixture(t)
	track.Set("metadata", map[string]any{"year": 2020})
	f.save(track)
	setYear := func(year int) {
		fresh := f.reload(track)
		var meta domain.TrackMetadata
		_ = fresh.UnmarshalJSONField("metadata", &meta)
		meta.Year = &year
		fresh.Set("metadata", meta)
		f.save(fresh)
	}

	editedDuring := false
	tried := false
	saveChecked := false
	backfillSaving := true
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if backfillSaving && e.Record.Id == track.Id {
			saveChecked = true
			if editMu.TryLock() {
				editMu.Unlock()
				t.Error("the backfill released editMu before app.Save")
			}
		}
		return e.Next()
	})
	err := updateTracksAt(f.app, path, []string{track.Id}, func(rec *core.Record) bool {
		// A concurrent edit can only interleave where the edit lock is free.
		if !tried {
			tried = true
			if editMu.TryLock() {
				setYear(2021)
				editMu.Unlock()
				editedDuring = true
			}
		}
		var meta domain.TrackMetadata
		_ = rec.UnmarshalJSONField("metadata", &meta)
		if meta.TrackNumber != nil {
			return false
		}
		number := 1
		meta.TrackNumber = &number
		rec.Set("metadata", meta)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	backfillSaving = false
	if !saveChecked {
		t.Fatal("the backfill never reached its track save hook")
	}
	if !editedDuring {
		setYear(2021)
	}

	var meta domain.TrackMetadata
	if err := f.reload(track).UnmarshalJSONField("metadata", &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Year == nil || *meta.Year != 2021 {
		t.Fatalf("year %+v, want the edit that overlapped the backfill kept", meta.Year)
	}
	if meta.TrackNumber == nil || *meta.TrackNumber != 1 {
		t.Fatalf("track number %+v, want the backfilled 1", meta.TrackNumber)
	}
}

func TestABackfillReadFromAFileThatWasReplacedIsNotSaved(t *testing.T) {
	f, _, track, path := localTypeFixture(t, "track=1", "tracktotal=8")
	oldStat := scanRestat
	defer func() { scanRestat = oldStat }()
	scanRestat = func(p string) (os.FileInfo, error) {
		if err := os.WriteFile(p, []byte("a replacement recording"), 0o644); err != nil {
			t.Error(err)
		}
		return oldStat(p)
	}

	if err := numberKnownTrack(f.app, path, []*core.Record{f.reload(track)}); err != nil {
		t.Fatal(err)
	}
	var meta domain.TrackMetadata
	if err := f.reload(track).UnmarshalJSONField("metadata", &meta); err != nil {
		t.Fatal(err)
	}
	if meta.TrackNumber != nil || meta.TotalTracks != nil {
		t.Fatalf("metadata %+v, want no numbering taken from the file that was replaced", meta)
	}
}

func TestScanAndRemovalSharePathAdmission(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, f.localRoot)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	path := local(f, "Channel/Album/01.flac")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	track.Set("availability", AvailabilityNone)
	track.Set("metadata", map[string]any{"measuredFrom": info.ModTime().Unix(), "trackNumber": 1})
	f.save(track)

	oldLock, oldInspect := scanPathLock, presenceRegularFile
	var admission sync.Mutex
	scanPathLock = func(string) func() {
		admission.Lock()
		return admission.Unlock
	}
	checking, releaseCheck := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseCheck) }) }
	calls := 0
	presenceRegularFile = func(path string) (bool, error) {
		there, err := oldInspect(path)
		if there {
			calls++
			if calls == 2 {
				close(checking)
				<-releaseCheck
			}
		}
		return there, err
	}
	type outcome struct {
		result ScanResult
		err    error
	}
	scanned := make(chan outcome, 1)
	removed := make(chan error, 1)
	scanPending, removalPending := true, false
	defer func() {
		release()
		if scanPending {
			select {
			case <-scanned:
			case <-time.After(5 * time.Second):
				t.Error("the scan worker was not joined")
			}
		}
		if removalPending {
			select {
			case <-removed:
			case <-time.After(5 * time.Second):
				t.Error("the removal worker was not joined")
			}
		}
		scanPathLock, presenceRegularFile = oldLock, oldInspect
	}()

	go func() {
		result, err := ScanLocal(t.Context(), f.app)
		scanned <- outcome{result: result, err: err}
	}()
	select {
	case <-checking:
	case <-time.After(5 * time.Second):
		t.Fatal("the scan did not reach its presence save")
	}
	if admission.TryLock() {
		admission.Unlock()
		t.Fatal("the scan paused at its presence save without holding path admission")
	}

	removalWaiting := make(chan struct{})
	removalPending = true
	go func() {
		if err := os.Remove(path); err != nil {
			removed <- err
			return
		}
		close(removalWaiting)
		admission.Lock()
		_, err := SetLocalFilePresence(f.app, path, false, nil)
		admission.Unlock()
		removed <- err
	}()
	select {
	case <-removalWaiting:
	case <-time.After(5 * time.Second):
		t.Fatal("the removal did not start")
	}
	release()

	select {
	case got := <-scanned:
		scanPending = false
		if got.err != nil || got.result.Restored != 1 {
			t.Fatalf("scan = %+v, %v; want the present file restored before the later removal", got.result, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the scan did not finish")
	}
	select {
	case err := <-removed:
		removalPending = false
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the removal did not finish")
	}
	if got := f.reload(track).GetString("availability"); got != AvailabilityNone {
		t.Fatalf("availability = %q, want the later removal to win", got)
	}
}

func TestScanSkipsAFileAnEditIsMoving(t *testing.T) {
	f, _, known, path := localTypeFixture(t)
	setLocalPath(f, f.root)
	known.Set("availability", AvailabilityNone)
	f.save(known)
	fresh := filepath.Join(filepath.Dir(path), "new.flac")
	writeFile(t, fresh)

	release := HoldPaths(filepath.Dir(path))
	defer release()
	result, err := ScanLocal(t.Context(), f.app)
	if err != nil || result.Added != 0 || result.Restored != 0 {
		t.Fatalf("scan = %+v, %v; want nothing done to files an edit holds", result, err)
	}
	if f.reload(known).GetString("availability") != AvailabilityNone {
		t.Fatal("a held file was restored")
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 1 {
		t.Fatalf("got %d tracks (%v), want the one that was there: a held file was imported", count, err)
	}
}

func TestScanReportsMeasurementDeferredBySustainedContention(t *testing.T) {
	f := newRegroupFixture(t)
	known := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	known.Set("duration", 1800)
	known.Set("metadata", map[string]any{"measuredFrom": 1, "trackNumber": 1})
	f.save(known)
	setLocalPath(f, f.localRoot)
	_, releaseProbe := stallingProbe(t)
	releaseProbe()

	editMu.Lock()
	result, err := ScanLocal(t.Context(), f.app)
	editMu.Unlock()
	if !errors.Is(err, errMeasurementDeferred) {
		t.Fatalf("scan = %+v, %v; want deferred measurement reported", result, err)
	}
	if got := f.reload(known).GetInt("duration"); got != 1800 {
		t.Fatalf("duration = %d, want the discarded probe to leave 1800 stored", got)
	}
}

func TestMeasurementAdmissionRechecksContentAfterContention(t *testing.T) {
	f := newRegroupFixture(t)
	known := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	path := local(f, "Channel/Album/01.flac")
	expected, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	oldStat := scanRestat
	defer func() { scanRestat = oldStat }()
	checks := 0
	var replacementErr error
	scanRestat = func(path string) (os.FileInfo, error) {
		checks++
		if checks == 2 {
			if replacementErr = os.WriteFile(path, []byte("a replacement recording"), 0o644); replacementErr != nil {
				return nil, replacementErr
			}
		}
		return oldStat(path)
	}
	changed := false
	editMu.Lock()
	err = updateTracksAtCheckedGated(f.app, path, []string{known.Id}, expected, nil, func(*core.Record) bool {
		changed = true
		return true
	})
	editMu.Unlock()
	if replacementErr != nil {
		t.Fatal(replacementErr)
	}
	if err != nil || checks != 2 || changed {
		t.Fatalf("admission = %v, checks = %d, changed = %v; want changed content discarded on the fresh check", err, checks, changed)
	}
}

func TestManualScanRejectsARootOutsideTheWatcherAdmissionSnapshot(t *testing.T) {
	f := newRegroupFixture(t)
	setLocalPath(f, t.TempDir())
	previous := localScanDefaults
	t.Cleanup(func() { SetLocalScanDefaults(previous) })
	admissions := 0
	SetLocalScanDefaults(func() LocalScanOptions {
		return LocalScanOptions{
			Root: f.localRoot,
			Gate: func(write func() error) error {
				admissions++
				return write()
			},
		}
	})

	result, err := ScanLocal(t.Context(), f.app)
	if !errors.Is(err, ErrLocalRootChanging) {
		t.Fatalf("scan = %+v, %v; want the root transition reported", result, err)
	}
	if admissions != 0 {
		t.Fatalf("admissions = %d, want none for a root outside the watcher snapshot", admissions)
	}
}

func TestExplicitScanRootKeepsItsGenerationAdmission(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	track.Set("availability", AvailabilityNone)
	f.save(track)
	setLocalPath(f, t.TempDir())
	admissions := 0
	options := LocalScanOptions{
		Root: f.localRoot,
		Gate: func(write func() error) error {
			admissions++
			return write()
		},
	}

	result, err := ScanLocal(t.Context(), f.app, options)
	if err != nil || result.Restored != 1 {
		t.Fatalf("scan = %+v, %v; want the explicit root restored through its own admission", result, err)
	}
	if admissions == 0 {
		t.Fatal("the explicit root did not use its generation admission")
	}
}

func TestScanRejectsWritesThroughStaleAdmission(t *testing.T) {
	f := newRegroupFixture(t)
	known := f.localTrack(f.album("Album"), "One", "Channel/Album/01.flac")
	knownPath := local(f, "Channel/Album/01.flac")
	info, err := os.Stat(knownPath)
	if err != nil {
		t.Fatal(err)
	}
	known.Set("availability", AvailabilityNone)
	known.Set("metadata", map[string]any{"measuredFrom": info.ModTime().Unix(), "trackNumber": 1})
	f.save(known)
	newPath := local(f, "Aaa/Single/01.flac")
	writeFile(t, newPath)
	_, releaseProbe := stallingProbe(t)
	releaseProbe()

	gateCalls := 0
	options := LocalScanOptions{
		Root: f.localRoot,
		Gate: func(func() error) error {
			gateCalls++
			return nil
		},
	}
	result, err := ScanLocal(t.Context(), f.app, options)
	if err != nil || result.Added != 0 || result.Restored != 0 {
		t.Fatalf("scan = %+v, %v; want every stale write rejected", result, err)
	}
	if gateCalls < 2 {
		t.Fatalf("gate calls = %d, want both presence and import admission", gateCalls)
	}
	if got := f.reload(known).GetString("availability"); got != AvailabilityNone {
		t.Fatalf("availability = %q, want stale presence rejected", got)
	}
	if _, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+newPath); err == nil {
		t.Fatal("a stale scan published its new track")
	}
}

func TestPlaybackLayoutRevisionWaitsForCommit(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.downloadedBy(album, f.artist, 1, "Song")
	revision := playbackLayoutRevisionFor(f.app)
	before := revision.value.Load()

	rollback := errors.New("rollback")
	err := f.app.RunInTransaction(func(txApp core.App) error {
		changed, err := txApp.FindRecordById("tracks", track.Id)
		if err != nil {
			return err
		}
		changed.Set("title", "Rolled back")
		if err := txApp.Save(changed); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction error = %v, want rollback", err)
	}
	if got := revision.value.Load(); got != before {
		t.Fatalf("revision = %d after rollback, want %d", got, before)
	}

	refusing := true
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if refusing && e.Record.Id == track.Id {
			return errors.New("refused")
		}
		return e.Next()
	})
	changed := f.reload(track)
	changed.Set("title", "Refused")
	if err := f.app.Save(changed); err == nil {
		t.Fatal("the pre-write refusal was ignored")
	}
	if got := revision.value.Load(); got != before {
		t.Fatalf("revision = %d after refused write, want %d", got, before)
	}

	var afterCommit uint64
	f.app.OnRecordAfterUpdateSuccess("tracks").BindFunc(func(e *core.RecordEvent) error {
		afterCommit = revision.value.Load()
		return e.Next()
	})
	refusing = false
	changed = f.reload(track)
	changed.Set("title", "Committed")
	if err := f.app.Save(changed); err != nil {
		t.Fatal(err)
	}
	if got := revision.value.Load(); got != before+1 || afterCommit != before+1 {
		t.Fatalf("revision = %d, after-commit observer = %d; want %d", got, afterCommit, before+1)
	}
}

func TestScanRechecksANewFileAfterPathAdmissionDelay(t *testing.T) {
	f := newRegroupFixture(t)
	path := local(f, "Aaa/Single/01.flac")
	writeFile(t, path)
	_, releaseProbe := stallingProbe(t)
	releaseProbe()

	oldLock := scanPathLock
	defer func() { scanPathLock = oldLock }()
	var admission sync.Mutex
	entered := make(chan struct{})
	scanPathLock = func(string) func() {
		close(entered)
		admission.Lock()
		return admission.Unlock
	}
	admission.Lock()
	locked := true
	type outcome struct {
		result ScanResult
		err    error
	}
	done := make(chan outcome, 1)
	workerDone := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer func() {
		cancel()
		if locked {
			admission.Unlock()
		}
		select {
		case <-workerDone:
		case <-time.After(5 * time.Second):
			t.Error("the delayed scan worker was not joined")
		}
	}()
	go func() {
		defer close(workerDone)
		result, err := ScanLocal(ctx, f.app, LocalScanOptions{Root: f.localRoot, PathLock: scanPathLock})
		done <- outcome{result, err}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the scan never reached new-file admission")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	admission.Unlock()
	locked = false

	select {
	case got := <-done:
		if got.err != nil || got.result.Added != 0 {
			t.Fatalf("scan = %+v, %v; want the file removed during admission left out", got.result, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the delayed scan did not finish")
	}
	if count, err := f.app.CountRecords("tracks"); err != nil || count != 0 {
		t.Fatalf("tracks = %d (%v), want none", count, err)
	}
}

func TestRemovalAfterANewFileScanPublishesMarksItGone(t *testing.T) {
	f := newRegroupFixture(t)
	path := local(f, "Aaa/Single/01.flac")
	writeFile(t, path)
	_, releaseProbe := stallingProbe(t)
	releaseProbe()

	oldLock := scanPathLock
	defer func() { scanPathLock = oldLock }()
	var admission sync.Mutex
	scanPathLock = func(string) func() {
		admission.Lock()
		return admission.Unlock
	}
	saving, releaseSave := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSave) }) }
	defer release()
	f.app.OnRecordCreate("tracks").BindFunc(func(e *core.RecordEvent) error {
		close(saving)
		<-releaseSave
		return e.Next()
	})
	type outcome struct {
		result ScanResult
		err    error
	}
	scanned := make(chan outcome, 1)
	ctx, cancel := context.WithCancel(t.Context())
	var workers sync.WaitGroup
	defer func() {
		cancel()
		release()
		done := make(chan struct{})
		go func() { workers.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the scan and removal workers were not joined")
		}
	}()
	workers.Add(1)
	go func() {
		defer workers.Done()
		result, err := ScanLocal(ctx, f.app, LocalScanOptions{Root: f.localRoot, PathLock: scanPathLock})
		scanned <- outcome{result, err}
	}()
	select {
	case <-saving:
	case <-time.After(5 * time.Second):
		t.Fatal("the scan never reached its new-track save")
	}
	if admission.TryLock() {
		admission.Unlock()
		t.Fatal("the scan paused at its new-track save without holding path admission")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	workers.Add(1)
	go func() {
		defer workers.Done()
		admission.Lock()
		defer admission.Unlock()
		_, err := SetLocalFilePresence(f.app, path, false, nil)
		removed <- err
	}()
	cancel()
	release()

	select {
	case got := <-scanned:
		if got.err != nil || got.result.Added != 1 {
			t.Fatalf("scan = %+v, %v; want the read file published before removal", got.result, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the scan did not publish")
	}
	select {
	case err := <-removed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the later removal did not finish")
	}
	track, err := f.app.FindFirstRecordByData("tracks", "origin", "file://"+path)
	if err != nil {
		t.Fatal(err)
	}
	if got := track.GetString("availability"); got != AvailabilityNone {
		t.Fatalf("availability = %q, want the later removal to win", got)
	}
}
