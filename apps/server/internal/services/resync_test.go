package services

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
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
	if title != "One" || meta.EndTime == nil || *meta.EndTime != 90 || meta.TrackNumber == nil || *meta.TrackNumber != 7 || meta.DiscNumber == nil || *meta.DiscNumber != 2 || meta.TotalTracks == nil || *meta.TotalTracks != 12 {
		t.Errorf("edited chapter: %q %+v, want new timing and title with track 7 on disc 2 kept", title, meta)
	}
	title, meta = read(second.Id)
	if title != "Two" || meta.StartTime == nil || *meta.StartTime != 90 || meta.TrackNumber == nil || *meta.TrackNumber != 2 || meta.DiscNumber == nil || *meta.DiscNumber != 1 || meta.TotalTracks == nil || *meta.TotalTracks != 2 {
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

	got, _ := svc.Get(task.ID)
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

	if got, _ := svc.Get(task.ID); got.Status != tasks.Completed || got.Skipped != 0 || got.Error != "" {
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

	got, _ := svc.Get(task.ID)
	if got.Status != tasks.Completed || got.Skipped != 1 || !strings.Contains(got.Error, "database unavailable") {
		t.Fatalf("task = %+v, want completed with the failed save of the second track reported", got)
	}
	if meta := metadataOf(f, first); meta["endTime"] != float64(90) || f.reload(first).GetString("title") != "One" {
		t.Errorf("the first track kept its old chapter: metadata %v", meta)
	}
}

func TestResyncPairsUntimedTracksByTheirNumbersOnlyWhenTheyAreOneToOne(t *testing.T) {
	chapters := []ytdlp.Chapter{{Title: "One", StartTime: 0, EndTime: 100}, {Title: "Two", StartTime: 100, EndTime: 200}}
	run := func(t *testing.T, numbers ...int) (*tasks.Task, []*core.Record, *regroupFixture) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		var recs []*core.Record
		for i, number := range numbers {
			var meta map[string]any
			if number > 0 {
				meta = map[string]any{"trackNumber": number}
			}
			rec := f.track(album, []string{"old a", "old b"}[i], meta)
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
		got, _ := svc.Get(task.ID)
		return &got, recs, f
	}
	untouched := func(t *testing.T, task *tasks.Task, recs []*core.Record, f *regroupFixture, skipped int) {
		t.Helper()
		if task.Skipped != skipped || task.Error == "" {
			t.Fatalf("task = %+v, want the ambiguous tracks reported", task)
		}
		for i, rec := range recs {
			if got := f.reload(rec).GetString("title"); got != []string{"old a", "old b"}[i] {
				t.Fatalf("track %d is titled %q, want it left alone: nothing says which chapter it is", i, got)
			}
		}
	}

	t.Run("numbered one to one, whatever order the rows come in", func(t *testing.T) {
		task, recs, f := run(t, 2, 1)
		if task.Skipped != 0 || f.reload(recs[0]).GetString("title") != "Two" || f.reload(recs[1]).GetString("title") != "One" {
			t.Fatalf("task = %+v, titles %q and %q; want the lower number to take the first chapter", task, f.reload(recs[0]).GetString("title"), f.reload(recs[1]).GetString("title"))
		}
	})
	t.Run("a track is missing", func(t *testing.T) {
		task, recs, f := run(t, 1)
		untouched(t, task, recs, f, 1)
	})
	t.Run("the tracks carry no numbers", func(t *testing.T) {
		task, recs, f := run(t, 0, 0)
		untouched(t, task, recs, f, 2)
	})
	t.Run("two tracks share a number", func(t *testing.T) {
		task, recs, f := run(t, 1, 1)
		untouched(t, task, recs, f, 2)
	})
}

func TestCoversAlbumNeedsEveryMemberToBeMatchedInOneVideo(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first, second := f.track(album, "a", nil), f.track(album, "b", nil)
	second.Set("origin", first.GetString("origin"))
	f.save(second)
	other := f.track(album, "c", nil)
	matches := []chapterMatch{{track: first, chapter: 0}, {track: second, chapter: 1}}

	if !coversAlbum([]*core.Record{first, second}, matches, 2) {
		t.Fatal("an album whose every track is matched was not covered")
	}
	if coversAlbum([]*core.Record{first}, matches, 2) {
		t.Fatal("an album that lost a track after the match was still covered")
	}
	if coversAlbum([]*core.Record{first, other}, matches, 2) {
		t.Fatal("an album holding a track that was never matched, or from another video, was covered")
	}
}

func TestResyncNumbersTheChaptersOfAnAlbumTheVideoCompletelyFills(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first := f.track(album, "a", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "b", map[string]any{"startTime": 100, "endTime": 200})
	second.Set("origin", first.GetString("origin"))
	f.save(second)
	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "a", StartTime: 0, EndTime: 100}, {Title: "b", StartTime: 100, EndTime: 200}}}, nil
	}
	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	for i, rec := range []*core.Record{first, second} {
		meta := metadataOf(f, rec)
		if meta["trackNumber"] != float64(i+1) || meta["totalTracks"] != float64(2) {
			t.Fatalf("track %d numbered %v of %v, want %d of 2", i, meta["trackNumber"], meta["totalTracks"], i+1)
		}
	}
}

func resyncWith(t *testing.T, f *regroupFixture, album *core.Record, chapters ...ytdlp.Chapter) tasks.Task {
	t.Helper()
	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: chapters}, nil
	}
	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	got, _ := svc.Get(task.ID)
	return got
}

func TestResyncDoesNotPickBetweenChaptersAMovedTrackFitsEqually(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	between := f.track(album, "Interlude", map[string]any{"startTime": 50, "endTime": 150})
	last := f.track(album, "C", map[string]any{"startTime": 200, "endTime": 300})
	last.Set("origin", between.GetString("origin"))
	f.save(last)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "A", StartTime: 0, EndTime: 100},
		ytdlp.Chapter{Title: "B", StartTime: 100, EndTime: 200},
		ytdlp.Chapter{Title: "C2", StartTime: 200, EndTime: 300},
	)
	if task.Skipped != 1 || !strings.Contains(task.Error, `"Interlude"`) {
		t.Fatalf("task = %+v, want the track that fits two chapters equally reported", task)
	}
	if meta := metadataOf(f, between); f.reload(between).GetString("title") != "Interlude" || meta["startTime"] != float64(50) {
		t.Fatalf("the undecided track became %q %v, want it left alone", f.reload(between).GetString("title"), meta)
	}
	if f.reload(last).GetString("title") != "C2" {
		t.Fatalf("a track with only one fit is titled %q, want the uniquely determined match applied", f.reload(last).GetString("title"))
	}
}

func TestResyncKeepsEachChapterOfACompleteAlbumWhoseBoundariesShiftedFar(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	one := f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
	two := f.track(album, "Two", map[string]any{"startTime": 100, "endTime": 200})
	two.Set("origin", one.GetString("origin"))
	f.save(two)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "One", StartTime: 0, EndTime: 30},
		ytdlp.Chapter{Title: "Two", StartTime: 30, EndTime: 90},
	)
	if task.Skipped != 0 {
		t.Fatalf("task = %+v, want a clean resync", task)
	}
	for track, want := range map[*core.Record]float64{one: 30, two: 90} {
		if meta := metadataOf(f, track); f.reload(track).GetString("title") == "" || meta["endTime"] != want {
			t.Fatalf("track %s: endTime %v, want %v: the overlap alone gave One's track to Two", track.GetString("title"), meta["endTime"], want)
		}
	}
}

func TestResyncLeavesATrackWhoseTitleNamesAChapterThatTheOverlapDoesNotPick(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	named := f.track(album, "Alpha", map[string]any{"startTime": 0, "endTime": 100})

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "Beta", StartTime: 0, EndTime: 100},
		ytdlp.Chapter{Title: "Alpha", StartTime: 100, EndTime: 200},
	)
	if task.Skipped != 1 || !strings.Contains(task.Error, `"Alpha"`) {
		t.Fatalf("task = %+v, want the track whose title and place disagree reported", task)
	}
	if meta := metadataOf(f, named); f.reload(named).GetString("title") != "Alpha" || meta["endTime"] != float64(100) {
		t.Fatalf("the track became %q %v, want it left alone", f.reload(named).GetString("title"), meta)
	}
}

func TestResyncDoesNotRetitleATrackThatWasRetitledAfterItWasStamped(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "old", map[string]any{"startTime": 0, "endTime": 100})
	once := false
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if err := e.Next(); err != nil || once {
			return err
		}
		once = true
		mine, err := e.App.FindRecordById("tracks", track.Id)
		if err != nil {
			return err
		}
		mine.Set("title", "chosen by the user")
		return e.App.Save(mine)
	})

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Chapter", StartTime: 0, EndTime: 100})
	if task.Skipped != 0 {
		t.Fatalf("task = %+v, want a retitle that lost to the user to be left silent", task)
	}
	if got := f.reload(track).GetString("title"); got != "chosen by the user" {
		t.Fatalf("the track is titled %q, want the title saved after the stamp kept", got)
	}
}

func TestResyncRedownloadsTheDownloadCutToBoundsThatChanged(t *testing.T) {
	file := func(f *regroupFixture) string { return filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a") }
	read := func(t *testing.T, f *regroupFixture) string {
		t.Helper()
		data, err := os.ReadFile(file(f))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	countCuts := func(t *testing.T, during func()) *int {
		cuts, was := 0, saveSegment
		t.Cleanup(func() { saveSegment = was })
		saveSegment = func(ctx context.Context, in string, start, end float64, out string, tags ...ffmpeg.Tag) error {
			cuts++
			if during != nil {
				during()
			}
			return was(ctx, in, start, end, out, tags...)
		}
		return &cuts
	}

	t.Run("the bounds changed", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
		cuts := countCuts(t, func() {
			if got := read(t, f); got != "Song" {
				t.Errorf("the file held %q while the new cut was made, want the old one still in place", got)
			}
		})
		task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
		if *cuts != 1 || read(t, f) != "cut 0-90" || f.reload(track).GetString("availability") != AvailabilityFile {
			t.Fatalf("%d cuts, file holds %q: want one new cut to the new bounds installed", *cuts, read(t, f))
		}
		if task.Skipped != 0 || task.Error != "" || metadataOf(f, track)["endTime"] != float64(90) {
			t.Fatalf("task = %+v, endTime %v, want a clean resync with the new bound", task, metadataOf(f, track)["endTime"])
		}
	})
	t.Run("only the tracks whose bounds changed", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		first := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
		second := f.track(album, "Other", map[string]any{"startTime": 100, "endTime": 200})
		second.Set("origin", first.GetString("origin"))
		f.save(second)
		cuts := countCuts(t, nil)
		resyncWith(t, f, album,
			ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90},
			ytdlp.Chapter{Title: "Other", StartTime: 100, EndTime: 200},
		)
		if *cuts != 1 {
			t.Fatalf("%d cuts, want only the track whose bounds changed", *cuts)
		}
	})
	t.Run("the bounds did not", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
		cuts := countCuts(t, nil)
		resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 100})
		if *cuts != 0 || read(t, f) != "Song" {
			t.Fatalf("%d cuts, file holds %q: a download whose cut is still right was touched", *cuts, read(t, f))
		}
	})
	t.Run("the new cut cannot be made", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
		working := saveSegment
		saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
			return errors.New("ffmpeg is away")
		}
		task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
		if task.Skipped != 1 || !strings.Contains(task.Error, "ffmpeg is away") || read(t, f) != "Song" || f.reload(track).GetString("availability") != AvailabilityFile {
			t.Fatalf("task = %+v, file holds %q: want the failure reported and the old cut left in place", task, read(t, f))
		}

		saveSegment = working
		task = resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
		if task.Skipped != 0 || task.Error != "" || read(t, f) != "cut 0-90" {
			t.Fatalf("task = %+v, file holds %q: want the next resync to install the cut that failed", task, read(t, f))
		}
	})
	t.Run("the new bounds cannot be saved", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
		f.app.OnRecordUpdate("tracks").BindFunc(func(*core.RecordEvent) error { return errors.New("refused") })
		cuts := countCuts(t, nil)
		task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
		if task.Skipped != 1 || *cuts != 0 || read(t, f) != "Song" || f.reload(track).GetString("availability") != AvailabilityFile {
			t.Fatalf("task = %+v, %d cuts, file holds %q: want the download kept as it was", task, *cuts, read(t, f))
		}
	})
	t.Run("another track plays the file through a link", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Chapters")
		track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
		f.track(f.album("Other"), "Encore", nil)
		link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(file(f), link); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		cuts := countCuts(t, nil)
		task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
		if task.Skipped != 1 || *cuts != 0 || read(t, f) != "Song" || metadataOf(f, track)["endTime"] != float64(100) {
			t.Fatalf("task = %+v, %d cuts: a file another track plays was replaced, or the track changed without it", task, *cuts)
		}
	})
}

func TestResyncTakesACompleteTitleMatchBeforeTheUntimedNumbers(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	one := f.track(album, "One", map[string]any{"trackNumber": 2})
	two := f.track(album, "Two", map[string]any{"trackNumber": 1})
	two.Set("origin", one.GetString("origin"))
	f.save(two)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "One", StartTime: 0, EndTime: 100},
		ytdlp.Chapter{Title: "Two", StartTime: 100, EndTime: 200},
	)
	if task.Skipped != 0 || task.Error != "" {
		t.Fatalf("task = %+v, want a clean resync", task)
	}
	for _, c := range []struct {
		track         *core.Record
		title         string
		start, number float64
	}{{one, "One", 0, 2}, {two, "Two", 100, 1}} {
		meta := metadataOf(f, c.track)
		if got := f.reload(c.track).GetString("title"); got != c.title || meta["startTime"] != c.start || meta["trackNumber"] != c.number {
			t.Fatalf("track %s is now %q with %v, want the chapter its title names, start %v, and its manual number %v", c.title, got, meta, c.start, c.number)
		}
	}
}

func TestResyncKeepsAChapterANamedTrackOwnsOutOfTheOverlapSolution(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	alpha := f.track(album, "Alpha", map[string]any{"startTime": 0, "endTime": 130})
	other := f.track(album, "Other", map[string]any{"startTime": 20, "endTime": 60})
	other.Set("origin", alpha.GetString("origin"))
	f.save(other)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "Alpha", StartTime: 0, EndTime: 40},
		ytdlp.Chapter{Title: "Beta", StartTime: 40, EndTime: 160},
		ytdlp.Chapter{Title: "Gamma", StartTime: 160, EndTime: 200},
	)
	if task.Skipped != 0 || task.Error != "" {
		t.Fatalf("task = %+v, want both tracks matched", task)
	}
	if got, meta := f.reload(alpha).GetString("title"), metadataOf(f, alpha); got != "Alpha" || meta["endTime"] != float64(40) {
		t.Fatalf("Alpha became %q %v, want its own chapter, 0-40", got, meta)
	}
	if got, meta := f.reload(other).GetString("title"), metadataOf(f, other); got != "Beta" || meta["startTime"] != float64(40) {
		t.Fatalf("the other track became %q %v, want Beta: Alpha's chapter belongs to the track titled so", got, meta)
	}
}

func TestResyncReservesTheChapterATitleNamesAndReportsTheTracksLeftOut(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	one := f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
	custom := f.track(album, "Custom", map[string]any{"startTime": 90, "endTime": 190})
	custom.Set("origin", one.GetString("origin"))
	f.save(custom)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "One", StartTime: 100, EndTime: 200},
		ytdlp.Chapter{Title: "Two", StartTime: 200, EndTime: 300},
	)
	if task.Skipped != 2 || !strings.Contains(task.Error, `"One"`) {
		t.Fatalf("task = %+v, want both tracks reported: one has no place in its chapter, the other may not take it", task)
	}
	for track, start := range map[*core.Record]float64{one: 0, custom: 90} {
		if got, meta := f.reload(track).GetString("title"), metadataOf(f, track); got != track.GetString("title") || meta["startTime"] != start {
			t.Fatalf("track %s became %q %v, want it left alone", track.GetString("title"), got, meta)
		}
	}
}

func TestResyncCutsTheDownloadThatPlaysFromAnotherRootAgain(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	provided := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
	played := filepath.Join(f.localRoot, "Channel", "Chapters", "01 - Song.m4a")
	mkdirs(t, filepath.Dir(played))
	if err := os.Rename(provided, played); err != nil {
		t.Fatal(err)
	}

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if data, err := os.ReadFile(played); err != nil || string(data) != "cut 0-90" {
		t.Fatalf("the file that plays holds %q (%v), want the new cut", data, err)
	}
	if _, err := os.Stat(provided); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a copy was installed under the download folder (%v): playback would never reach it", err)
	}
	if task.Skipped != 0 || task.Error != "" || metadataOf(f, track)["cutEnd"] != float64(90) {
		t.Fatalf("task = %+v, meta %v, want a clean resync that recorded the cut", task, metadataOf(f, track))
	}
}

func TestResyncReportsADownloadThatIsNotTheFileItCheckedWhenTheCutIsReady(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	file := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
	cut := saveSegment
	saveSegment = func(ctx context.Context, in string, start, end float64, out string, tags ...ffmpeg.Tag) error {
		// Written beside the file and renamed over it, so it is a different file even where inode numbers are reused.
		other := file + ".other"
		if err := errors.Join(os.WriteFile(other, []byte("another"), 0o644), os.Rename(other, file)); err != nil {
			t.Error(err)
		}
		return cut(ctx, in, start, end, out, tags...)
	}
	t.Cleanup(func() { saveSegment = cut })

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if data, err := os.ReadFile(file); err != nil || string(data) != "another" {
		t.Fatalf("the file holds %q (%v), want the file that took its place left alone", data, err)
	}
	if task.Skipped != 1 || f.reload(track).GetString("availability") != AvailabilityFile {
		t.Fatalf("task = %+v, want the track that could not be cut again reported", task)
	}
	if meta := metadataOf(f, track); meta["cutEnd"] != float64(100) {
		t.Fatalf("metadata %v, want the installed cut kept on record so the next resync tries again", meta)
	}
}

func TestResyncRestoresTheCutWhenTheNewOneCannotBeRecorded(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	dir := filepath.Join(f.root, "Channel", "Chapters")
	file := filepath.Join(dir, "01 - Song.m4a")
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	saves, refusing := 0, true
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if saves++; saves > 1 && refusing {
			return errors.New("refused")
		}
		return e.Next()
	})

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if task.Skipped != 1 || !strings.Contains(task.Error, "record the download") {
		t.Fatalf("task = %+v, want the unrecorded cut reported", task)
	}
	if got := read(); got != "Song" || !slices.Equal(entryNames(t, dir), []string{"01 - Song.m4a"}) {
		t.Fatalf("the file holds %q beside %v, want the earlier cut back and nothing left over", got, entryNames(t, dir))
	}

	refusing = false
	cuts, cut := 0, saveSegment
	saveSegment = func(ctx context.Context, in string, start, end float64, out string, tags ...ffmpeg.Tag) error {
		cuts++
		return cut(ctx, in, start, end, out, tags...)
	}
	t.Cleanup(func() { saveSegment = cut })

	resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 100})
	if cuts != 0 || read() != "Song" {
		t.Fatalf("%d cuts, file holds %q: the boundary that came back trusted a file cut to the refused one", cuts, read())
	}

	task = resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if task.Skipped != 0 || task.Error != "" || read() != "cut 0-90" || metadataOf(f, track)["cutEnd"] != float64(90) {
		t.Fatalf("task = %+v, file holds %q: want the retry to install the cut and record it together", task, read())
	}
}

func TestResyncRejectsAJobForAnAlbumAlreadyBeingResynced(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Chapters"), f.album("Other")
	f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
	f.track(other, "Two", map[string]any{"startTime": 0, "endTime": 100})
	wasExtract := extractTrackInfo
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	releaseFirst := func() { releaseOnce.Do(func() { close(release) }) }
	extractTrackInfo = func(_ context.Context, origin, _ string) (*ytdlp.TrackInfo, error) {
		if origin == "https://youtu.be/One" {
			select {
			case <-entered:
			default:
				close(entered)
				<-release
			}
		}
		title := strings.TrimPrefix(origin, "https://youtu.be/")
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: title, StartTime: 0, EndTime: 100}}}, nil
	}

	svc := tasks.New()
	var workers []<-chan struct{}
	t.Cleanup(func() {
		releaseFirst()
		for _, done := range workers {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("a resync worker did not finish")
			}
		}
		extractTrackInfo = wasExtract
	})
	start := func(taskID, albumID string) <-chan struct{} {
		done := make(chan struct{})
		workers = append(workers, done)
		go func() {
			defer close(done)
			ResyncAlbum(t.Context(), f.app, svc, nil, taskID, albumID)
		}()
		return done
	}
	join := func(done <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s did not finish", what)
		}
	}

	first := svc.Create("resync", "Chapters")
	firstDone := start(first.ID, album.Id)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the first resync did not start extracting")
	}

	second := svc.Create("resync", "Chapters")
	join(start(second.ID, album.Id), "the overlapping resync")
	if got, _ := svc.Get(second.ID); got.Status != tasks.Failed || !strings.Contains(got.Error, "already running") {
		t.Fatalf("second task = %+v, want the overlapping job rejected", got)
	}

	otherTask := svc.Create("resync", "Other")
	join(start(otherTask.ID, other.Id), "the unrelated resync")
	if got, _ := svc.Get(otherTask.ID); got.Status != tasks.Completed || got.Error != "" {
		t.Fatalf("other album task = %+v, want an unrelated album to proceed", got)
	}

	releaseFirst()
	join(firstDone, "the first resync")
	if got, _ := svc.Get(first.ID); got.Status != tasks.Completed || got.Error != "" {
		t.Fatalf("first task = %+v, want it to finish", got)
	}

	third := svc.Create("resync", "Chapters")
	join(start(third.ID, album.Id), "the resync after completion")
	if got, _ := svc.Get(third.ID); got.Status != tasks.Completed || got.Error != "" {
		t.Fatalf("task after completion = %+v, want the album resyncable again", got)
	}
}

func TestResyncReportsAQueuedTrackThatLeftTheAlbum(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	moved := false
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.Id == track.Id && !moved {
			// Move it as its new bounds are saved, so the follow-up no longer sees it in this album.
			moved = true
			e.Record.Set("album", elsewhere.Id)
		}
		return e.Next()
	})

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if task.Skipped != 1 || !strings.Contains(task.Error, "Song") {
		t.Fatalf("task = %+v, want the moved track counted and named", task)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")); err != nil || string(data) != "Song" {
		t.Fatalf("the file holds %q (%v), want the old cut left for the destination album to repair", data, err)
	}
}

func TestResyncDoesNotReportAnInstalledCutWhoseTrackThenMoved(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	moved := false
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.Id == track.Id && !moved {
			var meta domain.TrackMetadata
			_ = e.Record.UnmarshalJSONField("metadata", &meta)
			if meta.CutEnd != nil && *meta.CutEnd == 90 {
				// The install has just recorded the new cut; moving now must not make it look pending.
				moved = true
				e.Record.Set("album", elsewhere.Id)
			}
		}
		return e.Next()
	})

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if task.Skipped != 0 || task.Error != "" {
		t.Fatalf("task = %+v, want the installed cut counted as done even though the track moved", task)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")); err != nil || string(data) != "cut 0-90" {
		t.Fatalf("the file holds %q (%v), want the installed cut", data, err)
	}
}

func TestResyncKeepsIdentifiedTitlesInTheUntimedNumberFallback(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	one := f.track(album, "One", map[string]any{"trackNumber": 2})
	custom := f.track(album, "Custom", map[string]any{"trackNumber": 1})
	custom.Set("origin", one.GetString("origin"))
	f.save(custom)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "One", StartTime: 0, EndTime: 100},
		ytdlp.Chapter{Title: "Two", StartTime: 100, EndTime: 200},
	)
	if task.Skipped != 0 || task.Error != "" {
		t.Fatalf("task = %+v, want the fixed title match and the remaining number match", task)
	}
	if got, meta := f.reload(one).GetString("title"), metadataOf(f, one); got != "One" || meta["startTime"] != float64(0) || meta["trackNumber"] != float64(2) {
		t.Fatalf("One became %q %v, want its named chapter and manual number", got, meta)
	}
	if got, meta := f.reload(custom).GetString("title"), metadataOf(f, custom); got != "Two" || meta["startTime"] != float64(100) || meta["trackNumber"] != float64(1) {
		t.Fatalf("Custom became %q %v, want the remaining chapter and its manual number", got, meta)
	}
}

func TestResyncKeepsIdentifiedTitlesWhenTheRemainingUntimedNumbersAreAmbiguous(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	one := f.track(album, "One", map[string]any{"trackNumber": 2})
	custom := f.track(album, "Custom", nil)
	custom.Set("origin", one.GetString("origin"))
	f.save(custom)

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "One", StartTime: 0, EndTime: 100},
		ytdlp.Chapter{Title: "Two", StartTime: 100, EndTime: 200},
	)
	if task.Skipped != 1 || !strings.Contains(task.Error, "Custom") {
		t.Fatalf("task = %+v, want only the unnumbered remaining track reported", task)
	}
	if got, meta := f.reload(one).GetString("title"), metadataOf(f, one); got != "One" || meta["startTime"] != float64(0) {
		t.Fatalf("One became %q %v, want its identified chapter preserved", got, meta)
	}
	if got := f.reload(custom).GetString("title"); got != "Custom" {
		t.Fatalf("Custom became %q, want it left alone", got)
	}
}

func TestResyncCountsEveryRecutWhenAllDownloadsFail(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first := f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "Two", map[string]any{"startTime": 100, "endTime": 200})
	second.Set("origin", first.GetString("origin"))
	f.save(second)
	saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
		return errors.New("ffmpeg is away")
	}

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "One", StartTime: 0, EndTime: 90},
		ytdlp.Chapter{Title: "Two", StartTime: 100, EndTime: 190},
	)
	if task.Skipped != 2 || !strings.Contains(task.Error, "ffmpeg is away") {
		t.Fatalf("task = %+v, want both failed recuts counted", task)
	}
	for _, title := range []string{"One", "Two"} {
		path := filepath.Join(f.root, "Channel", "Chapters", "01 - "+title+".m4a")
		if data, err := os.ReadFile(path); err != nil || string(data) != title {
			t.Fatalf("%s holds %q (%v), want its old audio", title, data, err)
		}
	}
}

func TestResyncLeavesARecutPendingWhenItsTrackMovesDuringEncoding(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		moved := f.reload(track)
		moved.Set("album", elsewhere.Id)
		f.save(moved)
		return os.WriteFile(out, []byte("new cut"), 0o644)
	}

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	if task.Skipped != 1 || !strings.Contains(task.Error, "Song") {
		t.Fatalf("task = %+v, want the moved recut left pending and reported", task)
	}
	path := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
	if data, err := os.ReadFile(path); err != nil || string(data) != "Song" {
		t.Fatalf("the old audio holds %q (%v), want it left alone", data, err)
	}
	if names := entryNames(t, f.root); !slices.Equal(names, []string{"Channel"}) {
		t.Fatalf("the download root holds %v, want the staged cut discarded", names)
	}
}

type returningRecutApp struct {
	core.App
	trackID, albumID, elsewhereID string
	encoded                       *bool
	returned                      bool
}

func (a *returningRecutApp) FindRecordById(collection any, id string, options ...func(*dbx.SelectQuery) error) (*core.Record, error) {
	record, err := a.App.FindRecordById(collection, id, options...)
	if err != nil || collection != "tracks" || id != a.trackID || !*a.encoded || a.returned || record.GetString("album") != a.elsewhereID {
		return record, err
	}
	a.returned = true
	record.Set("album", a.albumID)
	if err := a.App.Save(record); err != nil {
		return nil, err
	}
	record.Set("album", a.elsewhereID)
	return record, nil
}

func TestResyncCountsAStillPendingRecutWhoseTrackReturned(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	encoded := false
	app := &returningRecutApp{App: f.app, trackID: track.Id, albumID: album.Id, elsewhereID: elsewhere.Id, encoded: &encoded}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		moved := f.reload(track)
		moved.Set("album", elsewhere.Id)
		f.save(moved)
		encoded = true
		return os.WriteFile(out, []byte("new cut"), 0o644)
	}
	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "Song", StartTime: 0, EndTime: 90}}}, nil
	}
	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), app, svc, nil, task.ID, album.Id)

	got, _ := svc.Get(task.ID)
	if !app.returned || got.Skipped != 1 || !strings.Contains(got.Error, "returned to the album") || !strings.Contains(got.Error, "new cut was not installed") {
		t.Fatalf("task = %+v, returned = %v, want the pending returned track counted once", got, app.returned)
	}
	path := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
	if data, err := os.ReadFile(path); err != nil || string(data) != "Song" {
		t.Fatalf("the old audio holds %q (%v), want it left alone", data, err)
	}
}

func TestMatchChaptersAssignsUntimedTitlesAlongsideTimedTracks(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	named := f.track(album, "Named", nil)
	conflict := f.track(album, "Conflict", map[string]any{"startTime": 0, "endTime": 100})
	timed := f.track(album, "Worker", map[string]any{"startTime": 100, "endTime": 200})
	chapters := []ytdlp.Chapter{
		{Title: "Named", StartTime: 0, EndTime: 100},
		{Title: "Other", StartTime: 100, EndTime: 200},
		{Title: "Conflict", StartTime: 200, EndTime: 300},
	}

	matches, ambiguous, unmatched := matchChapters([]*core.Record{timed, named, conflict}, chapters)
	if len(ambiguous) != 0 || len(unmatched) != 1 || unmatched[0].Id != conflict.Id {
		t.Fatalf("ambiguous = %v, unmatched = %v, want only the timed title conflict unmatched", ambiguous, unmatched)
	}
	if len(matches) != 2 || matches[0].track.Id != named.Id || matches[0].chapter != 0 || matches[1].track.Id != timed.Id || matches[1].chapter != 1 {
		t.Fatalf("matches = %+v, want the untimed title and timed overlap assigned directly", matches)
	}
}

func heaviestPairs(weight [][]float64) [][2]int {
	m := 0
	if len(weight) > 0 {
		m = len(weight[0])
	}
	pairs, _ := heaviestComponentPairs(positiveComponents(weight), len(weight), m)
	return pairs
}

func pairsWeight(weight [][]float64, pairs [][2]int) float64 {
	sum := 0.0
	for _, pair := range pairs {
		sum += weight[pair[0]][pair[1]]
	}

	return sum
}

func TestHeaviestPairsSolvesPositiveComponentsWithoutIsolatedRowsOrColumns(t *testing.T) {
	weight := [][]float64{
		{0, 0, 0, 0, 0, 0},
		{0, 5, 4, 0, 0, 0},
		{0, 3, 1, 0, 0, 0},
		{0, 0, 0, 0, 6, 5},
		{0, 0, 0, 0, 4, 2},
	}
	want := [][2]int{{2, 1}, {1, 2}, {4, 4}, {3, 5}}
	pairs := heaviestPairs(weight)
	if !slices.Equal(pairs, want) {
		t.Fatalf("pairs = %v, want %v", pairs, want)
	}
	if got := pairsWeight(weight, pairs); got != 16 {
		t.Fatalf("weight = %v, want 16", got)
	}
	if pairs := heaviestPairs([][]float64{{0, 0}, {0, 0}}); len(pairs) != 0 {
		t.Fatalf("zero-overlap pairs = %v, want none", pairs)
	}
}

type orderedResyncApp struct{ core.App }

func (a orderedResyncApp) FindRecordsByFilter(collection any, filter, sort string, limit, offset int, params ...dbx.Params) ([]*core.Record, error) {
	if collection == "tracks" && sort == "" {
		sort = "title"
	}
	return a.App.FindRecordsByFilter(collection, filter, sort, limit, offset, params...)
}

func TestResyncCountsCurrentTracksWhenExtractionFails(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
	failed := f.track(album, "Broken", map[string]any{"startTime": 0, "endTime": 100})
	moved := f.track(album, "Moved", map[string]any{"startTime": 100, "endTime": 200})
	moved.Set("origin", failed.GetString("origin"))
	f.save(moved)
	nonchapter := f.track(album, "Nonchapter", nil)
	nonchapter.Set("origin", failed.GetString("origin"))
	f.save(nonchapter)
	empty := f.track(album, "Empty", map[string]any{"startTime": 0, "endTime": 100})
	good := f.track(album, "Good", map[string]any{"startTime": 0, "endTime": 100})

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(_ context.Context, origin, _ string) (*ytdlp.TrackInfo, error) {
		switch origin {
		case failed.GetString("origin"):
			moved.Set("album", elsewhere.Id)
			f.save(moved)
			return nil, errors.New("chapter extraction failed")
		case empty.GetString("origin"):
			return &ytdlp.TrackInfo{}, nil
		case good.GetString("origin"):
			return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "Good", StartTime: 0, EndTime: 90}}}, nil
		default:
			t.Fatalf("unexpected origin %q", origin)
			return nil, nil
		}
	}
	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), orderedResyncApp{f.app}, svc, nil, task.ID, album.Id)

	got, _ := svc.Get(task.ID)
	if got.Status != tasks.Completed || got.Skipped != 2 || !strings.Contains(got.Error, "chapter extraction failed") {
		t.Fatalf("task = %+v, want the failed origin's current chapter-bearing member and the origin that returned no chapters counted", got)
	}
	if meta := metadataOf(f, good); meta["endTime"] != float64(90) {
		t.Fatalf("the later video was not processed: metadata %v", meta)
	}
	for track, want := range map[*core.Record]float64{failed: 100, moved: 200, empty: 100} {
		if meta := metadataOf(f, track); meta["endTime"] != want {
			t.Fatalf("%s changed despite having no extracted chapters: %v", track.GetString("title"), meta)
		}
	}
}

func TestResyncMissingLegacyDownloadRetainsInstalledCut(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	path := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	chapter := ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90}
	task := resyncWith(t, f, album, chapter)
	meta := metadataOf(f, track)
	if task.Skipped != 0 || meta["endTime"] != float64(90) || meta["cutStart"] != float64(0) || meta["cutEnd"] != float64(100) {
		t.Fatalf("task = %+v, metadata = %v, want the new bounds with the missing file's installed cut retained", task, meta)
	}
	if err := os.WriteFile(path, []byte("Song"), 0o644); err != nil {
		t.Fatal(err)
	}
	task = resyncWith(t, f, album, chapter)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "cut 0-90" || task.Skipped != 0 {
		t.Fatalf("task = %+v, restored file holds %q (%v), want the retained cut retried", task, data, err)
	}
}

func TestResyncMetadataOnlyTrackDoesNotInventInstalledCut(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	track.Set("availability", AvailabilityStream)
	f.save(track)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}

	task := resyncWith(t, f, album, ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90})
	meta := metadataOf(f, track)
	_, hasStart := meta["cutStart"]
	_, hasEnd := meta["cutEnd"]
	if task.Skipped != 0 || meta["endTime"] != float64(90) || hasStart || hasEnd {
		t.Fatalf("task = %+v, metadata = %v, want new bounds without a fictitious installed cut", task, meta)
	}
}

func TestResyncDoesNotDoubleCountRefusedTitleAndFailedRecut(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	first := f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "Two", map[string]any{"startTime": 100, "endTime": 200})
	second.Set("origin", first.GetString("origin"))
	f.save(second)
	saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
		return errors.New("ffmpeg is away")
	}

	task := resyncWith(t, f, album,
		ytdlp.Chapter{Title: "Same", StartTime: 0, EndTime: 90},
		ytdlp.Chapter{Title: "Same", StartTime: 100, EndTime: 190},
	)
	if task.Skipped != 2 || !strings.Contains(task.Error, "kept its title") {
		t.Fatalf("task = %+v, want two tracks skipped with the title refusal counted before, not in addition to, its recut failure", task)
	}
	if f.reload(first).GetString("title") != "Same" || f.reload(second).GetString("title") != "Two" {
		t.Fatalf("titles are %q and %q, want the first rename and the refused second title", f.reload(first).GetString("title"), f.reload(second).GetString("title"))
	}
}

func TestResyncNumberFallbackIgnoresTitleMatchedRows(t *testing.T) {
	for _, test := range []struct {
		name   string
		number any
	}{
		{name: "missing number", number: nil},
		{name: "duplicate number", number: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album := f.album("Chapters")
			metadata := map[string]any{}
			if test.number != nil {
				metadata["trackNumber"] = test.number
			}
			named := f.track(album, "One", metadata)
			rest := f.track(album, "Custom", map[string]any{"trackNumber": 1})
			rest.Set("origin", named.GetString("origin"))
			f.save(rest)

			task := resyncWith(t, f, album,
				ytdlp.Chapter{Title: "One", StartTime: 0, EndTime: 100},
				ytdlp.Chapter{Title: "Two", StartTime: 100, EndTime: 200},
			)
			if task.Skipped != 0 || task.Error != "" {
				t.Fatalf("task = %+v, want the title match excluded from number validation", task)
			}
			if got := f.reload(named).GetString("title"); got != "One" || metadataOf(f, named)["startTime"] != float64(0) {
				t.Fatalf("the title-matched track became %q with %v", got, metadataOf(f, named))
			}
			if got := f.reload(rest).GetString("title"); got != "Two" || metadataOf(f, rest)["startTime"] != float64(100) {
				t.Fatalf("the numbered track became %q with %v, want Two", got, metadataOf(f, rest))
			}
		})
	}
}

func TestResyncPendingRecutChecksInstalledCut(t *testing.T) {
	for _, returned := range []bool{false, true} {
		name := "away"
		if returned {
			name = "returned"
		}
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album, elsewhere := f.album("Chapters"), f.album("Elsewhere")
			track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
			path := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
			encoded := false
			var app core.App = f.app
			proxy := &returningRecutApp{App: f.app, trackID: track.Id, albumID: album.Id, elsewhereID: elsewhere.Id, encoded: &encoded}
			if returned {
				app = proxy
			}
			saveSegment = func(_ context.Context, _ string, start, end float64, out string, _ ...ffmpeg.Tag) error {
				current := f.reload(track)
				var meta domain.TrackMetadata
				_ = current.UnmarshalJSONField("metadata", &meta)
				meta.CutStart, meta.CutEnd = &start, &end
				current.Set("metadata", meta)
				current.Set("album", elsewhere.Id)
				f.save(current)
				if err := os.WriteFile(path, []byte("installed elsewhere"), 0o644); err != nil {
					return err
				}
				encoded = true
				return os.WriteFile(out, []byte("staged"), 0o644)
			}
			wasExtract := extractTrackInfo
			t.Cleanup(func() { extractTrackInfo = wasExtract })
			extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) {
				return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "Song", StartTime: 0, EndTime: 90}}}, nil
			}
			svc := tasks.New()
			task := svc.Create("resync", "Chapters")
			ResyncAlbum(t.Context(), app, svc, nil, task.ID, album.Id)

			got, _ := svc.Get(task.ID)
			if got.Skipped != 0 || got.Error != "" || returned && !proxy.returned {
				t.Fatalf("task = %+v, returned = %v, want a pending recut whose installed cut already matches left unreported", got, proxy.returned)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "installed elsewhere" {
				t.Fatalf("the installed file holds %q (%v), want it left alone", data, err)
			}
		})
	}
}

func TestResyncAlternateCheckKeepsUnaffectedComponentAssignment(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	middle := f.track(album, "Middle", map[string]any{"startTime": 50, "endTime": 150})
	wide := f.track(album, "Wide", map[string]any{"startTime": 200, "endTime": 360})
	narrow := f.track(album, "Narrow", map[string]any{"startTime": 220, "endTime": 260})
	for _, track := range []*core.Record{wide, narrow} {
		track.Set("origin", middle.GetString("origin"))
		f.save(track)
	}

	matches, ambiguous, unmatched := matchChapters([]*core.Record{wide, middle, narrow}, []ytdlp.Chapter{
		{Title: "A", StartTime: 0, EndTime: 100},
		{Title: "B", StartTime: 100, EndTime: 200},
		{Title: "C", StartTime: 200, EndTime: 300},
		{Title: "D", StartTime: 300, EndTime: 400},
	})
	if len(ambiguous) != 1 || ambiguous[0].Id != middle.Id || len(unmatched) != 0 {
		t.Fatalf("ambiguous = %v, unmatched = %v, want only the disconnected middle track undecided", ambiguous, unmatched)
	}
	got := map[string]int{}
	for _, match := range matches {
		got[match.track.Id] = match.chapter
	}
	if len(matches) != 2 || got[wide.Id] != 3 || got[narrow.Id] != 2 {
		t.Fatalf("matches = %+v, want the unaffected component's optimum kept", matches)
	}
}

func TestResyncReportsChapterTracksWhenTheSourceReturnsNoChapters(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	chapterTrack := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	f.track(album, "Plain", nil)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(_ context.Context, origin, _ string) (*ytdlp.TrackInfo, error) {
		return &ytdlp.TrackInfo{}, nil
	}
	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)
	got, _ := svc.Get(task.ID)
	if got.Status != tasks.Completed || got.Skipped != 1 || !strings.Contains(got.Error, "returned no chapters") {
		t.Fatalf("task = %+v, want the chapter track counted with the missing chapters explained", got)
	}
	if meta := metadataOf(f, chapterTrack); meta["endTime"] != float64(100) {
		t.Fatalf("metadata = %v, want the bounds kept", meta)
	}

	if err := f.app.Delete(f.reload(chapterTrack)); err != nil {
		t.Fatal(err)
	}
	task = svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)
	got, _ = svc.Get(task.ID)
	if got.Status != tasks.Completed || got.Skipped != 0 || got.Error != "" {
		t.Fatalf("task = %+v, want an origin without chapter tracks left alone", got)
	}
}

func TestResyncStreamOnlyTrackKeepsRecordedInstalledCut(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100, "cutStart": 0, "cutEnd": 100})
	track.Set("availability", AvailabilityStream)
	f.save(track)
	path := filepath.Join(f.root, "Channel", "Chapters", "01 - Song.m4a")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	chapter := ytdlp.Chapter{Title: "Song", StartTime: 0, EndTime: 90}
	task := resyncWith(t, f, album, chapter)
	meta := metadataOf(f, track)
	if task.Skipped != 0 || meta["endTime"] != float64(90) || meta["cutStart"] != float64(0) || meta["cutEnd"] != float64(100) {
		t.Fatalf("task = %+v, metadata = %v, want the new bounds with the recorded installed cut kept", task, meta)
	}
	if err := os.WriteFile(path, []byte("Song"), 0o644); err != nil {
		t.Fatal(err)
	}
	task = resyncWith(t, f, album, chapter)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "cut 0-90" || task.Skipped != 0 {
		t.Fatalf("task = %+v, restored file holds %q (%v), want it cut again", task, data, err)
	}
}

// nearOptimalAssignments lists every assignment, by exhaustive search, that weighs within the tie tolerance of the heaviest.
func nearOptimalAssignments(weight [][]float64) (best float64, near [][][2]int) {
	type assignment struct {
		pairs [][2]int
		total float64
	}
	var all []assignment
	used := make([]bool, len(weight[0]))
	var current [][2]int
	var walk func(row int, total float64)
	walk = func(row int, total float64) {
		if row == len(weight) {
			all = append(all, assignment{slices.Clone(current), total})
			best = max(best, total)
			return
		}
		walk(row+1, total)
		for j, w := range weight[row] {
			if used[j] || w <= 0 {
				continue
			}
			used[j] = true
			current = append(current, [2]int{row, j})
			walk(row+1, total+w)
			current = current[:len(current)-1]
			used[j] = false
		}
	}
	walk(0, 0)
	for _, a := range all {
		if best-a.total <= 1e-9 {
			near = append(near, a.pairs)
		}
	}

	return best, near
}

func TestHeaviestComponentPairsTiesMatchExhaustiveSearch(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for round := range 3000 {
		n, m := 1+random.IntN(5), 1+random.IntN(5)
		weight := make([][]float64, n)
		for i := range weight {
			weight[i] = make([]float64, m)
			for j := range weight[i] {
				if random.IntN(10) < 6 {
					weight[i][j] = float64(1+random.IntN(3)) + 3e-10*float64(random.IntN(3))
				}
			}
		}
		best, near := nearOptimalAssignments(weight)
		pairs, tied := heaviestComponentPairs(positiveComponents(weight), n, m)

		rows, cols := map[int]bool{}, map[int]bool{}
		for _, pair := range pairs {
			if rows[pair[0]] || cols[pair[1]] || weight[pair[0]][pair[1]] <= 0 {
				t.Fatalf("round %d: weight %v pairs %v are not an assignment of positive pairs", round, weight, pairs)
			}
			rows[pair[0]], cols[pair[1]] = true, true
		}
		if got := pairsWeight(weight, pairs); got < best-1e-12 {
			t.Fatalf("round %d: weight %v pairs %v weigh %v, want the exhaustive optimum %v", round, weight, pairs, got, best)
		}
		for _, pair := range pairs {
			want := slices.ContainsFunc(near, func(assignment [][2]int) bool { return !slices.Contains(assignment, pair) })
			if tied[pair] != want {
				t.Fatalf("round %d: weight %v pair %v tied = %v, want %v", round, weight, pair, tied[pair], want)
			}
		}
		for pair := range tied {
			if !slices.Contains(pairs, pair) {
				t.Fatalf("round %d: weight %v tied %v is not a selected pair of %v", round, weight, pair, pairs)
			}
		}
	}
}

func chapterTracks(n int) []*core.Record {
	collection := core.NewBaseCollection("tracks")
	collection.Fields.Add(&core.TextField{Name: "title"}, &core.JSONField{Name: "metadata"})
	tracks := make([]*core.Record, n)
	for i := range tracks {
		start, end := float64(10*i), float64(10*i+10)
		track := core.NewRecord(collection)
		track.Id = fmt.Sprintf("track%05d", i)
		track.Set("title", fmt.Sprintf("Track %d", i))
		track.Set("metadata", domain.TrackMetadata{StartTime: &start, EndTime: &end})
		tracks[i] = track
	}

	return tracks
}

func TestMatchChaptersLargeOverlapGraphIsDecidedQuickly(t *testing.T) {
	const count = 800
	chaptersFrom := func(first, shift float64, n int) []ytdlp.Chapter {
		chapters := make([]ytdlp.Chapter, n)
		for j := range chapters {
			start := first + float64(10*j) + shift
			chapters[j] = ytdlp.Chapter{Title: fmt.Sprintf("Chapter %d", j), StartTime: start, EndTime: start + 10}
		}
		return chapters
	}

	t.Run("unique pairing", func(t *testing.T) {
		const count = 300
		began := time.Now()
		matches, ambiguous, unmatched := matchChapters(chapterTracks(count), chaptersFrom(0, 5, count))
		if len(matches) != count || len(ambiguous) != 0 || len(unmatched) != 0 {
			t.Fatalf("matches = %d, ambiguous = %d, unmatched = %d, want every track matched", len(matches), len(ambiguous), len(unmatched))
		}
		for _, match := range matches {
			if want := fmt.Sprintf("track%05d", match.chapter); match.track.Id != want {
				t.Fatalf("chapter %d went to %s, want %s", match.chapter, match.track.Id, want)
			}
		}
		if elapsed := time.Since(began); elapsed > 20*time.Second {
			t.Fatalf("matching took %v", elapsed)
		}
	})

	t.Run("every pair tied", func(t *testing.T) {
		began := time.Now()
		matches, ambiguous, unmatched := matchChapters(chapterTracks(count), chaptersFrom(0, -5, count+1))
		if len(matches) != 0 || len(ambiguous) != count || len(unmatched) != 0 {
			t.Fatalf("matches = %d, ambiguous = %d, unmatched = %d, want every track left undecided", len(matches), len(ambiguous), len(unmatched))
		}
		if elapsed := time.Since(began); elapsed > 20*time.Second {
			t.Fatalf("matching took %v", elapsed)
		}
	})
}

func TestHeaviestComponentPairsTieToleranceCoversTheWholeAlternate(t *testing.T) {
	const rows = 5
	for _, tc := range []struct {
		name string
		slip float64
		tied bool
	}{
		{"exact tie", 0, true},
		{"alternate within tolerance", 1e-10, true},
		{"each edge within tolerance but the cycle is not", 3e-10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			weight := make([][]float64, rows)
			for i := range weight {
				weight[i] = make([]float64, rows)
				weight[i][i] = 10
				weight[i][(i+1)%rows] = 10 - tc.slip
			}
			pairs, tied := heaviestComponentPairs(positiveComponents(weight), rows, rows)
			if len(pairs) != rows {
				t.Fatalf("pairs = %v, want every row paired", pairs)
			}
			for _, pair := range pairs {
				if tied[pair] != tc.tied {
					t.Fatalf("pair %v tied = %v, want %v", pair, tied[pair], tc.tied)
				}
			}
		})
	}
}

func TestHeaviestComponentPairsTieToleranceIsMeasuredOnTheLoss(t *testing.T) {
	best := 16.0
	for _, tc := range []struct {
		name string
		alt  float64
		tied bool
	}{
		{"loss within tolerance", best - 5e-10, true},
		{"score rounded to best minus tolerance loses more", best - 1e-9, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			weight := [][]float64{{best, tc.alt}}
			if _, near := nearOptimalAssignments(weight); (len(near) == 2) != tc.tied {
				t.Fatalf("oracle near-optimal assignments = %v, want tied = %v", near, tc.tied)
			}
			pairs, tied := heaviestComponentPairs(positiveComponents(weight), 1, 2)
			if len(pairs) != 1 || pairs[0] != [2]int{0, 0} || tied[pairs[0]] != tc.tied {
				t.Fatalf("pairs = %v, tied = %v, want the heavier column with tied = %v", pairs, tied, tc.tied)
			}
		})
	}
}

func TestMatchChaptersTieToleranceCoversTheWholeAlternate(t *testing.T) {
	tracks := func() []*core.Record { return chapterTracks(3)[1:] }
	chapters := func(d float64) []ytdlp.Chapter {
		return []ytdlp.Chapter{
			{Title: "A", StartTime: 5, EndTime: 15 + d},
			{Title: "B", StartTime: 15 + d, EndTime: 25 + d},
			{Title: "C", StartTime: 25 + d, EndTime: 35},
		}
	}

	matches, ambiguous, unmatched := matchChapters(tracks(), chapters(3.75e-10))
	if len(unmatched) != 0 || len(ambiguous) != 1 || ambiguous[0].Id != "track00002" || len(matches) != 1 || matches[0].track.Id != "track00001" || matches[0].chapter != 0 {
		t.Fatalf("matches = %+v, ambiguous = %v, unmatched = %v, want only the track whose move costs within the tolerance undecided", matches, ambiguous, unmatched)
	}

	matches, ambiguous, unmatched = matchChapters(tracks(), chapters(0))
	if len(unmatched) != 0 || len(ambiguous) != 2 || len(matches) != 0 {
		t.Fatalf("matches = %+v, ambiguous = %v, unmatched = %v, want both tracks undecided when the shift loses nothing", matches, ambiguous, unmatched)
	}
}

func TestResyncReportsStartOnlyChapterTracksWhenTheSourceReturnsNoChapters(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Chapters")
	startOnly := f.track(album, "Start", map[string]any{"startTime": 10})
	f.track(album, "Plain", nil)

	wasExtract := extractTrackInfo
	t.Cleanup(func() { extractTrackInfo = wasExtract })
	extractTrackInfo = func(context.Context, string, string) (*ytdlp.TrackInfo, error) { return &ytdlp.TrackInfo{}, nil }
	svc := tasks.New()
	task := svc.Create("resync", "Chapters")
	ResyncAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	got, _ := svc.Get(task.ID)
	if got.Status != tasks.Completed || got.Skipped != 1 || !strings.Contains(got.Error, "returned no chapters") {
		t.Fatalf("task = %+v, want only the start-only chapter track counted", got)
	}
	if meta := metadataOf(f, startOnly); meta["startTime"] != float64(10) {
		t.Fatalf("metadata = %v, want the start kept", meta)
	}
}

type failingMembershipApp struct {
	orderedResyncApp
	origin string
	err    error
}

func (a failingMembershipApp) FindRecordsByFilter(collection any, filter, sort string, limit, offset int, params ...dbx.Params) ([]*core.Record, error) {
	if collection == "tracks" && strings.Contains(filter, "origin = {:o}") {
		for _, p := range params {
			if p["o"] == a.origin {
				return nil, a.err
			}
		}
	}
	return a.orderedResyncApp.FindRecordsByFilter(collection, filter, sort, limit, offset, params...)
}

func TestResyncLaterOriginLookupFailureStillFinalizesQueuedRecuts(t *testing.T) {
	lookupErr := errors.New("membership lookup failed")
	for _, cancelled := range []bool{false, true} {
		name := "recut runs"
		if cancelled {
			name = "recut not attempted"
		}
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album := f.album("Chapters")
			f.track(album, "Alpha", map[string]any{"startTime": 0, "endTime": 100})
			middle := f.track(album, "Middle", map[string]any{"startTime": 0, "endTime": 100})
			later := f.track(album, "Zulu", map[string]any{"startTime": 0, "endTime": 100})
			path := filepath.Join(f.root, "Channel", "Chapters", "01 - Alpha.m4a")

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wasExtract := extractTrackInfo
			t.Cleanup(func() { extractTrackInfo = wasExtract })
			extractTrackInfo = func(_ context.Context, origin, _ string) (*ytdlp.TrackInfo, error) {
				if origin == middle.GetString("origin") {
					return nil, errors.New("middle extraction failed")
				}
				if origin == later.GetString("origin") {
					if cancelled {
						cancel()
					}
					return &ytdlp.TrackInfo{}, nil
				}
				return &ytdlp.TrackInfo{Chapters: []ytdlp.Chapter{{Title: "Alpha", StartTime: 0, EndTime: 90}}}, nil
			}
			svc := tasks.New()
			task := svc.Create("resync", "Chapters")
			app := failingMembershipApp{orderedResyncApp{f.app}, later.GetString("origin"), lookupErr}
			ResyncAlbum(ctx, app, svc, nil, task.ID, album.Id)

			got, _ := svc.Get(task.ID)
			if got.Status != tasks.Failed || !strings.Contains(got.Error, lookupErr.Error()) || !strings.Contains(got.Error, "middle extraction failed") {
				t.Fatalf("task = %+v, want the lookup failure and the earlier skip reported", got)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if cancelled {
				if string(data) != "Alpha" || got.Skipped != 2 || !strings.Contains(got.Error, "not attempted") {
					t.Fatalf("task = %+v, file = %q, want the queued recut reported as not attempted and the old cut kept", got, data)
				}
				return
			}
			if string(data) != "cut 0-90" || got.Skipped != 1 {
				t.Fatalf("task = %+v, file = %q, want the queued recut finished despite the lookup failure", got, data)
			}
		})
	}
}
