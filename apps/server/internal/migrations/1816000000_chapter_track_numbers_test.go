package migrations

import (
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/pocketbase/pocketbase/core"
)

func TestChapterTracksAreNumberedByStartTimeOnlyWhereTheOrderIsKnown(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ResetBootstrapState()

	collection := core.NewBaseCollection("tracks")
	collection.Fields.Add(
		&core.TextField{Name: "title"},
		&core.TextField{Name: "origin"},
		&core.TextField{Name: "album"},
		&core.JSONField{Name: "metadata", MaxSize: 1 << 20},
	)
	if err := app.Save(collection); err != nil {
		t.Fatal(err)
	}

	create := func(album, origin, title string, start *float64, number *int) *core.Record {
		t.Helper()
		r := core.NewRecord(collection)
		r.Set("title", title)
		r.Set("origin", origin)
		r.Set("album", album)
		r.Set("metadata", domain.TrackMetadata{StartTime: start, TrackNumber: number})
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	at := func(s float64) *float64 { return &s }
	n := func(i int) *int { return &i }

	// Created out of order: the start time decides, not the creation order.
	third := create("video", "yt:a", "Third", at(400), nil)
	first := create("video", "yt:a", "First", at(0), nil)
	second := create("video", "yt:a", "Second", at(120), nil)
	mixedA := create("merged", "yt:b", "B", at(0), nil)
	create("merged", "yt:c", "C", at(0), nil)
	untouched := create("edited", "yt:d", "Kept", at(60), nil)
	create("edited", "yt:d", "Numbered", at(0), n(7))

	if err := numberChapterTracks(app); err != nil {
		t.Fatal(err)
	}

	numberOf := func(r *core.Record) (number, total *int) {
		t.Helper()
		fresh, err := app.FindRecordById("tracks", r.Id)
		if err != nil {
			t.Fatal(err)
		}
		var meta domain.TrackMetadata
		if err := fresh.UnmarshalJSONField("metadata", &meta); err != nil {
			t.Fatal(err)
		}
		return meta.TrackNumber, meta.TotalTracks
	}
	for want, r := range []*core.Record{first, second, third} {
		number, total := numberOf(r)
		if number == nil || *number != want+1 || total == nil || *total != 3 {
			t.Errorf("%s: number %v of %v, want %d of 3", r.GetString("title"), number, total, want+1)
		}
	}
	for _, r := range []*core.Record{mixedA, untouched} {
		if number, _ := numberOf(r); number != nil {
			t.Errorf("%s was numbered %d in an album with no recoverable order", r.GetString("title"), *number)
		}
	}
}
