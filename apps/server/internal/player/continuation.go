package player

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Library follows a list with more of what it already holds: tracks sharing a
// genre with the ones the listener chose, so that a list handed over as one
// album carries on sounding like it rather than like the library.
type Library struct {
	app core.App
}

func NewLibrary(app core.App) *Library {
	return &Library{app: app}
}

// spread is how many candidates to ask for beyond what is wanted, since some
// of them will already be in the list.
const spread = 3

func (l *Library) More(_ context.Context, owner string, list []string, want int) ([]string, error) {
	if want <= 0 || len(list) == 0 {
		return nil, nil
	}

	genres, err := l.genresOf(list)
	if err != nil {
		return nil, err
	}

	query := l.app.RecordQuery("tracks").
		AndWhere(dbx.NewExp("[[tracks.availability]] != 'none'")).
		// Left out by the query rather than after it: a sample drawn first
		// could be all ignored tracks, and the list would run dry with others
		// to give. One clause however many there are, so that a long list of
		// them does not outgrow what the database will parse.
		AndWhere(dbx.NewExp("[[tracks.id]] NOT IN (SELECT [[track]] FROM {{track_ratings}} WHERE [[user]] = {:owner} AND [[value]] = 'dislike')", dbx.Params{"owner": owner}))
	if len(genres) > 0 {
		keys := make([]string, 0, len(genres))
		params := dbx.Params{}
		for i, id := range genres {
			key := fmt.Sprintf("g%d", i)
			keys = append(keys, "{:"+key+"}")
			params[key] = id
		}
		query = query.AndWhere(dbx.NewExp("EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid([[tracks.genres]]) THEN [[tracks.genres]] ELSE '[]' END) WHERE [[value]] IN ("+strings.Join(keys, ", ")+"))", params))
	}

	var found []*core.Record
	if err := query.OrderBy("RANDOM()").Limit(int64(want * spread)).All(&found); err != nil {
		return nil, err
	}

	out := make([]string, 0, len(found))
	for _, record := range found {
		out = append(out, record.Id)
	}
	return out, nil
}

// Ignored is the tracks the listener asked not to hear. Carrying on with one
// of them would bring back what they had just skipped.
func (l *Library) Ignored(owner string) (map[string]bool, error) {
	ignored := map[string]bool{}
	if owner == "" {
		return ignored, nil
	}
	records, err := l.app.FindRecordsByFilter("track_ratings", "user = {:user} && value = 'dislike'", "", 0, 0, dbx.Params{"user": owner})
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		ignored[record.GetString("track")] = true
	}
	return ignored, nil
}

// Unavailable is the tracks among ids that cannot be played from anywhere:
// starting on one of them would stop the playback with an error. One clause
// however many ids there are, as for the ignored tracks in More.
func (l *Library) Unavailable(ids []string) (map[string]bool, error) {
	unavailable := map[string]bool{}
	if len(ids) == 0 {
		return unavailable, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	var found []string
	err = l.app.DB().
		NewQuery("SELECT [[id]] FROM {{tracks}} WHERE [[availability]] = 'none' AND [[id]] IN (SELECT [[value]] FROM json_each({:ids}))").
		Bind(dbx.Params{"ids": string(list)}).
		Column(&found)
	if err != nil {
		return nil, err
	}
	for _, id := range found {
		unavailable[id] = true
	}
	return unavailable, nil
}

// genresOf reads the genres of the tracks chosen most recently, which is what
// the list is drifting towards rather than what it started as.
func (l *Library) genresOf(list []string) ([]string, error) {
	if len(list) > recentEnough {
		list = list[len(list)-recentEnough:]
	}

	where := make([]string, 0, len(list))
	params := dbx.Params{}
	for i, id := range list {
		key := fmt.Sprintf("t%d", i)
		where = append(where, fmt.Sprintf("id = {:%s}", key))
		params[key] = id
	}

	records, err := l.app.FindRecordsByFilter("tracks", strings.Join(where, " || "), "", 0, 0, params)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	genres := []string{}
	for _, record := range records {
		for _, id := range record.GetStringSlice("genres") {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			genres = append(genres, id)
		}
	}
	return genres, nil
}

const recentEnough = 20
