package migrations

import (
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/pocketbase/pocketbase/core"
)

func TestChapterAlbumsGetDiscOneOnlyWhenCutFromOneVideo(t *testing.T) {
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	defer app.ResetBootstrapState()

	collection := core.NewBaseCollection("tracks")
	collection.Fields.Add(
		&core.TextField{Name: "origin"},
		&core.TextField{Name: "album"},
		&core.JSONField{Name: "metadata", MaxSize: 1 << 20},
	)
	if err := app.Save(collection); err != nil {
		t.Fatal(err)
	}

	at := func(s float64) *float64 { return &s }
	n := func(i int) *int { return &i }
	create := func(album, origin string, meta domain.TrackMetadata) *core.Record {
		t.Helper()
		r := core.NewRecord(collection)
		r.Set("origin", origin)
		r.Set("album", album)
		r.Set("metadata", meta)
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		return r
	}

	video := create("video", "yt:a", domain.TrackMetadata{StartTime: at(0)})
	edited := create("edited", "yt:b", domain.TrackMetadata{StartTime: at(0), DiscNumber: n(3)})
	merged := create("merged", "yt:c", domain.TrackMetadata{StartTime: at(0)})
	create("merged", "yt:d", domain.TrackMetadata{StartTime: at(0)})
	local := create("local", "file:///a.flac", domain.TrackMetadata{})

	if err := discOneForChapterAlbums(app); err != nil {
		t.Fatal(err)
	}

	discOf := func(r *core.Record) *int {
		t.Helper()
		fresh, err := app.FindRecordById("tracks", r.Id)
		if err != nil {
			t.Fatal(err)
		}
		var meta domain.TrackMetadata
		_ = fresh.UnmarshalJSONField("metadata", &meta)
		return meta.DiscNumber
	}
	if d := discOf(video); d == nil || *d != 1 {
		t.Errorf("one video: disc %v, want 1", d)
	}
	if d := discOf(edited); d == nil || *d != 3 {
		t.Errorf("a disc someone set must stay: got %v", d)
	}
	for _, r := range []*core.Record{merged, local} {
		if d := discOf(r); d != nil {
			t.Errorf("album %s got disc %d without a single video behind it", r.GetString("album"), *d)
		}
	}
}
