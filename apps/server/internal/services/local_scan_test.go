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
