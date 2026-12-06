package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

func TestResyncKeepsManualNumbersAndNumbersTheRest(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first := f.track(album, "video", map[string]any{"startTime": 0, "endTime": 100, "trackNumber": 7, "discNumber": 2, "totalTracks": 12})
	second := f.track(album, "other", map[string]any{"startTime": 100, "endTime": 200})
	second.Set("origin", first.GetString("origin"))
	f.save(second)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "One", StartTime: 0, EndTime: 90},
			{Title: "Two", StartTime: 90, EndTime: 200},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	read := func(id string) (title string, meta domain.TrackMetadata) {
		rec := f.reload(first)
		if id == second.Id {
			rec = f.reload(second)
		}
		_ = rec.UnmarshalJSONField("metadata", &meta)
		return rec.GetString("title"), meta
	}
	title, meta := read(first.Id)
	if title != "One" || *meta.EndTime != 90 || *meta.TrackNumber != 7 || *meta.DiscNumber != 2 || *meta.TotalTracks != 12 {
		t.Errorf("edited chapter: %q %+v, want new timing and title with track 7 on disc 2 kept", title, meta)
	}
	title, meta = read(second.Id)
	if title != "Two" || *meta.StartTime != 90 || *meta.TrackNumber != 2 || *meta.DiscNumber != 1 || *meta.TotalTracks != 2 {
		t.Errorf("legacy chapter: %q %+v, want it numbered by position on disc 1", title, meta)
	}
}

func TestResyncRenamesTheDownloadedFileWithTheTitle(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Intro", map[string]any{"startTime": 0, "endTime": 100})

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "Overture", StartTime: 0, EndTime: 100}}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if f.reload(track).GetString("title") != "Overture" || !f.file("Chapters", "Overture") || f.file("Chapters", "Intro") {
		t.Fatal("the title and the downloaded file name disagree after a resync")
	}
}

func TestResyncReportsATitleThatCouldNotBeApplied(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first := f.track(album, "Intro", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "Outro", map[string]any{"startTime": 100, "endTime": 200})
	second.Set("origin", first.GetString("origin"))
	f.save(second)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "Same", StartTime: 0, EndTime: 100},
			{Title: "Same", StartTime: 100, EndTime: 200},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	got := svc.List()[0]
	if got.Status != tasks.Completed || got.Skipped != 1 || !strings.Contains(got.Error, "Outro") {
		t.Fatalf("task = %+v, want completed with the refused retitle of Outro reported", got)
	}
	if f.reload(first).GetString("title") != "Same" || f.reload(second).GetString("title") != "Outro" || !f.file("Chapters", "Outro") {
		t.Fatal("a refused retitle changed the title or the file")
	}
}

func TestResyncKeepsWhatWasEditedWhileTheExtractionRan(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Intro", map[string]any{"startTime": 0, "endTime": 100})
	other := f.artistNamed("Other")

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		if _, _, err := editTracks(f, TrackEdit{TrackNumber: SetTo(9), Artists: []string{other.Id}}, track); err != nil {
			t.Error(err)
		}
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "Intro", StartTime: 0, EndTime: 90}}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	meta := metadataOf(f, track)
	if meta["trackNumber"] != float64(9) || meta["endTime"] != float64(90) {
		t.Errorf("metadata = %v, want the manual number 9 kept with the new timing", meta)
	}
	if got := credits(f, track); len(got) != 1 || got[0] != other.Id {
		t.Errorf("credits = %v, want the manual artist kept", got)
	}
}

func TestResyncPairsAPartialAlbumByWhereEachTrackPlays(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	second := f.track(album, "old second", map[string]any{"startTime": 100, "endTime": 200})
	third := f.track(album, "old third", map[string]any{"startTime": 200, "endTime": 300})
	third.Set("origin", second.GetString("origin"))
	f.save(third)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "One", StartTime: 0, EndTime: 100},
			{Title: "Two", StartTime: 100, EndTime: 205},
			{Title: "Three", StartTime: 205, EndTime: 300},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	for track, want := range map[*core.Record]struct {
		title string
		start float64
	}{second: {"Two", 100}, third: {"Three", 205}} {
		if got := f.reload(track).GetString("title"); got != want.title {
			t.Errorf("%s: title %q, want %q", track.GetString("title"), got, want.title)
		}
		meta := metadataOf(f, track)
		if meta["startTime"] != want.start {
			t.Errorf("%s: metadata %v, want the chapter's timing", track.GetString("title"), meta)
		}
		if _, set := meta["trackNumber"]; set {
			t.Errorf("%s: metadata %v, want no position: the album holds only some of the video's chapters", track.GetString("title"), meta)
		}
		if _, set := meta["totalTracks"]; set {
			t.Errorf("%s: metadata %v, want no total taken from the video", track.GetString("title"), meta)
		}
	}
}

func TestResyncKeepsEveryAssignmentItCanBeforeMaximisingOverlap(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	wide := f.track(album, "old wide", map[string]any{"startTime": 0, "endTime": 200})
	narrow := f.track(album, "old narrow", map[string]any{"startTime": 60, "endTime": 100})
	narrow.Set("origin", wide.GetString("origin"))
	f.save(narrow)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "Alpha", StartTime: 0, EndTime: 110},
			{Title: "Beta", StartTime: 195, EndTime: 300},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if got := f.reload(narrow).GetString("title"); got != "Alpha" {
		t.Errorf("the narrow track is titled %q, want the only chapter it overlaps, Alpha", got)
	}
	if got := f.reload(wide).GetString("title"); got != "Beta" {
		t.Errorf("the wide track is titled %q, want the chapter left to it, Beta", got)
	}
}

func TestResyncLeavesATrackThatMovedToAnotherAlbumDuringTheExtraction(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	moved := f.track(album, "Intro", map[string]any{"startTime": 0, "endTime": 100})
	stays := f.track(album, "Outro", map[string]any{"startTime": 100, "endTime": 200})
	stays.Set("origin", moved.GetString("origin"))
	f.save(stays)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		if err := f.moveTo(elsewhere.Id, moved); err != nil {
			t.Error(err)
		}
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "First", StartTime: 0, EndTime: 90},
			{Title: "Second", StartTime: 100, EndTime: 190},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if got := svc.List()[0]; got.Status != tasks.Completed || got.Skipped != 0 || got.Error != "" {
		t.Fatalf("task = %+v, want a clean completion: the moved track is not this album's", got)
	}
	if meta := metadataOf(f, moved); meta["endTime"] != float64(100) || f.reload(moved).GetString("title") != "Intro" {
		t.Errorf("the moved track got the old album's chapter: metadata %v, title %q", meta, f.reload(moved).GetString("title"))
	}
	if got := f.reload(stays).GetString("title"); got != "Second" {
		t.Errorf("the track that stayed is titled %q, want Second", got)
	}
}

func TestAnEditLimitedToAnAlbumRefusesATrackThatLeftIt(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	track := f.track(elsewhere, "Intro", nil)

	title := "Renamed"
	if _, _, err := editTracks(f, TrackEdit{Title: &title, inAlbum: album.Id}, track); !errors.Is(err, errTrackLeftAlbum) {
		t.Fatalf("got %v, want the edit refused", err)
	}
	if f.reload(track).GetString("title") != "Intro" || !f.file("Elsewhere", "Intro") {
		t.Fatal("a refused edit changed the title or the file")
	}
	if _, _, err := editTracks(f, TrackEdit{Title: &title, inAlbum: elsewhere.Id}, track); err != nil {
		t.Fatalf("an edit of a track still in the album was refused: %v", err)
	}
}

func TestResyncMatchesTheTracksTheAlbumHoldsAfterTheExtraction(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	first := f.track(album, "old first", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "old second", map[string]any{"startTime": 100, "endTime": 200})
	arrived := f.track(elsewhere, "old third", map[string]any{"startTime": 200, "endTime": 300})
	for _, track := range []*core.Record{second, arrived} {
		track.Set("origin", first.GetString("origin"))
		f.save(track)
	}

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		if err := f.moveTo(album.Id, arrived); err != nil {
			t.Error(err)
		}
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "One", StartTime: 0, EndTime: 100},
			{Title: "Two", StartTime: 100, EndTime: 200},
			{Title: "Three", StartTime: 200, EndTime: 300},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	for track, want := range map[*core.Record]string{first: "One", second: "Two", arrived: "Three"} {
		if got := f.reload(track).GetString("title"); got != want {
			t.Errorf("%s is titled %q, want %q", track.GetString("title"), got, want)
		}
	}
}

func TestResyncReportsAChapterThatCouldNotBeSaved(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first := f.track(album, "old first", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "old second", map[string]any{"startTime": 100, "endTime": 200})
	second.Set("origin", first.GetString("origin"))
	f.save(second)
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.Id == second.Id {
			return errors.New("database unavailable")
		}
		return e.Next()
	})

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{
			{Title: "One", StartTime: 0, EndTime: 90},
			{Title: "Two", StartTime: 100, EndTime: 190},
		}}, nil
	}

	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	got := svc.List()[0]
	if got.Status != tasks.Completed || got.Skipped != 1 || !strings.Contains(got.Error, "database unavailable") {
		t.Fatalf("task = %+v, want completed with the failed save of the second track reported", got)
	}
	if meta := metadataOf(f, first); meta["endTime"] != float64(90) || f.reload(first).GetString("title") != "One" {
		t.Errorf("the first track kept its old chapter: metadata %v", meta)
	}
}

func TestResyncPairsUntimedTracksByPositionOnlyWhenNoneIsMissing(t *testing.T) {
	chapters := []ytdlp.Chapter{{Title: "One", StartTime: 0, EndTime: 100}, {Title: "Two", StartTime: 100, EndTime: 200}}
	run := func(t *testing.T, tracks int) (*tasks.Task, []*core.Record, *regroupFixture) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		var recs []*core.Record
		for i := range tracks {
			rec := f.track(album, []string{"old one", "old two"}[i], nil)
			if i > 0 {
				rec.Set("origin", recs[0].GetString("origin"))
				f.save(rec)
			}
			recs = append(recs, rec)
		}
		wasExtract := extractTrackInfo
		t.Cleanup(func() { extractTrackInfo = wasExtract })
		extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
			return &ytdlp.TrackInfo{Chapters: chapters}, nil
		}
		svc := tasks.New()
		task := svc.Create("resync", "Chapters")
		ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)
		got := svc.List()[0]
		return &got, recs, f
	}

	t.Run("every chapter has its track", func(t *testing.T) {
		task, recs, f := run(t, 2)
		if task.Skipped != 0 || f.reload(recs[0]).GetString("title") != "One" || f.reload(recs[1]).GetString("title") != "Two" {
			t.Fatalf("task = %+v, titles %q and %q; want the tracks paired in order", task, f.reload(recs[0]).GetString("title"), f.reload(recs[1]).GetString("title"))
		}
	})

	t.Run("a track is missing", func(t *testing.T) {
		task, recs, f := run(t, 1)
		if task.Skipped != 1 || task.Error == "" {
			t.Fatalf("task = %+v, want the ambiguous track reported", task)
		}
		if got := f.reload(recs[0]).GetString("title"); got != "old one" {
			t.Fatalf("the track is titled %q, want it left alone: nothing says it is the first chapter", got)
		}
	})
}
