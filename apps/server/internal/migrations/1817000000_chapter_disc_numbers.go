package migrations

import (
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

// discOneForChapterAlbums puts disc 1 on the tracks of albums cut from a single video, which is
// one disc. Albums mixing videos or other tracks are left alone.
func discOneForChapterAlbums(app core.App) error {
	tracks, err := app.FindAllRecords("tracks")
	if err != nil {
		return err
	}

	byAlbum := map[string][]*core.Record{}
	mixed := map[string]bool{}
	for _, track := range tracks {
		album := track.GetString("album")
		var meta domain.TrackMetadata
		_ = track.UnmarshalJSONField("metadata", &meta)
		if meta.StartTime == nil {
			mixed[album] = true
			continue
		}
		if group := byAlbum[album]; len(group) > 0 && group[0].GetString("origin") != track.GetString("origin") {
			mixed[album] = true
		}
		byAlbum[album] = append(byAlbum[album], track)
	}

	for album, group := range byAlbum {
		if mixed[album] {
			continue
		}
		for _, track := range group {
			var meta domain.TrackMetadata
			_ = track.UnmarshalJSONField("metadata", &meta)
			if meta.DiscNumber != nil {
				continue
			}
			disc := 1
			meta.DiscNumber = &disc
			track.Set("metadata", meta)
			if err := app.SaveNoValidate(track); err != nil {
				return err
			}
		}
	}
	return nil
}

func init() {
	m.Register(discOneForChapterAlbums, nil)
}
