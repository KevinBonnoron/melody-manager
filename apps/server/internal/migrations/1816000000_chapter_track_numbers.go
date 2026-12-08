package migrations

import (
	"sort"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func numberChapterTracks(app core.App) error {
	tracks, err := app.FindAllRecords("tracks")
	if err != nil {
		return err
	}

	type chapter struct {
		record *core.Record
		meta   domain.TrackMetadata
	}
	byAlbum := map[string][]chapter{}
	mixed := map[string]bool{}
	for _, track := range tracks {
		album := track.GetString("album")
		var meta domain.TrackMetadata
		_ = track.UnmarshalJSONField("metadata", &meta)
		if meta.StartTime == nil || meta.TrackNumber != nil {
			mixed[album] = true
			continue
		}
		if group := byAlbum[album]; len(group) > 0 && group[0].record.GetString("origin") != track.GetString("origin") {
			mixed[album] = true
		}
		byAlbum[album] = append(byAlbum[album], chapter{record: track, meta: meta})
	}

	for album, group := range byAlbum {
		if mixed[album] {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool { return *group[i].meta.StartTime < *group[j].meta.StartTime })
		total := len(group)
		for i, c := range group {
			number := i + 1
			c.meta.TrackNumber = &number
			c.meta.TotalTracks = &total
			c.record.Set("metadata", c.meta)
			if err := app.SaveNoValidate(c.record); err != nil {
				return err
			}
		}
	}
	return nil
}

func init() {
	// Numbers are data people may edit afterwards; going back leaves them.
	m.Register(numberChapterTracks, nil)
}
