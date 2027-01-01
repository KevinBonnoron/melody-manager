package askmelody

import (
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/services"
)

type listeningSummary struct {
	TotalPlays    int                `json:"totalPlays"`
	TotalSeconds  int                `json:"totalSeconds"`
	UniqueTracks  int                `json:"uniqueTracks"`
	UniqueArtists int                `json:"uniqueArtists"`
	PlaysPerTrack float64            `json:"playsPerTrack"`
	Rankings      []listeningRanking `json:"rankings"`
}

type listeningRanking struct {
	Category string         `json:"category"`
	Entries  []rankingEntry `json:"entries"`
}

type rankingEntry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count"`
}

func Stats(app core.App, userID string, block Block) (map[string]any, error) {
	overview := services.Overview(app, userID)
	summary := listeningSummary{
		TotalPlays:    overview["totalPlays"].(int),
		TotalSeconds:  overview["totalSeconds"].(int),
		UniqueTracks:  overview["uniqueTracks"].(int),
		UniqueArtists: overview["uniqueArtists"].(int),
		Rankings:      []listeningRanking{},
	}
	props := map[string]any{}
	focus, _ := block.Props["focus"].(string)
	if focus != "" {
		props["focus"] = focus
	}
	if summary.TotalPlays > 0 {
		summary.PlaysPerTrack = float64(summary.TotalPlays) / float64(summary.UniqueTracks)
		categories, limit := []string{focus}, 5
		compact := focus == "" || focus == "overview"
		if compact {
			categories, limit = []string{"artists", "genres"}, 3
		}
		for _, category := range categories {
			entries, err := namedRanking(app, overview, category, limit)
			if err != nil {
				return nil, err
			}
			if !compact || len(entries) > 0 {
				summary.Rankings = append(summary.Rankings, listeningRanking{Category: category, Entries: entries})
			}
		}
	}
	props["summary"] = summary
	return props, nil
}

var rankingFields = map[string]struct{ key, id, label string }{
	"artists": {"topArtists", "artistId", "name"},
	"genres":  {"topGenres", "genreId", "name"},
	"albums":  {"topAlbums", "albumId", "name"},
	"tracks":  {"topTracks", "trackId", "title"},
}

func namedRanking(app core.App, overview map[string]any, category string, limit int) ([]rankingEntry, error) {
	fields := rankingFields[category]
	rows := overview[fields.key].([]map[string]any)
	if len(rows) == 0 {
		return []rankingEntry{}, nil
	}
	ids := make([]any, len(rows))
	for i, row := range rows {
		ids[i] = row[fields.id]
	}
	query := app.DB().Select("item.id", fields.label+" AS name").From(category + " AS item").Where(dbx.In("item.id", ids...))
	if category == "tracks" || category == "albums" {
		query.AndSelect(`COALESCE((SELECT group_concat(a.name, ', ' ORDER BY j.key)
			FROM json_each(item.artists) j JOIN artists a ON a.id = j.value), '') AS detail`)
	}
	var labels []struct {
		ID     string `db:"id"`
		Name   string `db:"name"`
		Detail string `db:"detail"`
	}
	if err := query.All(&labels); err != nil {
		return nil, err
	}
	byID := make(map[string]rankingEntry, len(labels))
	for _, label := range labels {
		byID[label.ID] = rankingEntry{ID: label.ID, Name: label.Name, Detail: label.Detail}
	}
	entries := make([]rankingEntry, 0, min(limit, len(labels)))
	for _, row := range rows {
		entry := byID[row[fields.id].(string)]
		if entry.Name == "" {
			continue
		}
		entry.Count = row["count"].(int)
		entries = append(entries, entry)
		if len(entries) == limit {
			break
		}
	}
	return entries, nil
}
