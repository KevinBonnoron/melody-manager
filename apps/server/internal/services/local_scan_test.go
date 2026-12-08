package services

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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
	if err := ImportLocalPath(t.Context(), f.app, staged, nil); err != nil {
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
