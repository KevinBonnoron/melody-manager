package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

// extractTrackInfo is a variable so tests can answer without yt-dlp.
var extractTrackInfo = ytdlp.ExtractTrackInfo

// ResyncAlbum re-extracts chapter boundaries for an album's source video(s) and updates each
// track's startTime/endTime/title.
func ResyncAlbum(ctx context.Context, app core.App, taskSvc *tasks.Service, audio *cache.Cache, taskID, albumID string) {
	fail := func(err error) {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Failed; t.Error = err.Error() })
	}
	trackRecs, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": albumID})
	if err != nil {
		fail(err)
		return
	}
	if len(trackRecs) == 0 {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Completed; t.Progress = 100 })
		return
	}
	taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Running; t.Progress = 10 })

	var order []string
	for _, t := range trackRecs {
		if u := t.GetString("origin"); !slices.Contains(order, u) {
			order = append(order, u)
		}
	}
	skipped := 0
	var firstSkip error
	for _, u := range order {
		info, err := extractTrackInfo(ctx, u, "")
		if err != nil || len(info.Chapters) == 0 {
			continue
		}
		// Tracks come and go while the video is read, so its chapters are matched with who is in the album now.
		members, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": albumID})
		if err != nil {
			fail(err)
			return
		}
		var grp []*core.Record
		origins := map[string]bool{}
		for _, t := range members {
			origins[t.GetString("origin")] = true
			if t.GetString("origin") == u {
				grp = append(grp, t)
			}
		}
		if len(grp) == 0 {
			continue
		}
		matches, ambiguous := matchChapters(grp, info.Chapters)
		if ambiguous {
			skipped += len(grp)
			if firstSkip == nil {
				firstSkip = fmt.Errorf("the %d tracks from %s have no times and the video has %d chapters, so none can be told apart by position", len(grp), u, len(info.Chapters))
			}
			continue
		}
		// A chapter's position is the album's only when one video holds every track of it.
		numbered := len(origins) == 1 && len(members) == len(info.Chapters) && len(matches) == len(info.Chapters)
		for _, match := range matches {
			ch := info.Chapters[match.chapter]
			title, ok, err := stampChapter(app, audio, albumID, match.track.Id, ch, match.chapter+1, len(info.Chapters), numbered)
			if err != nil {
				skipped++
				if firstSkip == nil {
					firstSkip = fmt.Errorf("%q kept its chapter: %w", match.track.GetString("title"), err)
				}
				continue
			}
			if !ok {
				continue
			}
			// The title goes through the edit path so a downloaded file follows it; a refused retitle keeps both as they were.
			if ch.Title != title {
				_, _, err := EditTracks(ctx, app, []string{match.track.Id}, TrackEdit{Title: &ch.Title, inAlbum: albumID})
				switch {
				case errors.Is(err, errTrackLeftAlbum):
					// A track that moved on is no longer this album's to retitle.
				case err != nil:
					skipped++
					if firstSkip == nil {
						firstSkip = fmt.Errorf("%q kept its title: %w", title, err)
					}
				}
			}
		}
	}
	taskSvc.Update(taskID, func(t *tasks.Task) {
		t.Status = tasks.Completed
		t.Progress = 100
		t.Skipped = skipped
		if firstSkip != nil {
			t.Error = firstSkip.Error()
		}
	})
}

// The track is read again under the edit lock so later edits survive; false with no error means it is gone or moved on.
func stampChapter(app core.App, audio *cache.Cache, albumID, id string, ch ytdlp.Chapter, number, total int, numbered bool) (string, bool, error) {
	editMu.Lock()
	defer editMu.Unlock()

	t, err := app.FindRecordById("tracks", id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if t.GetString("album") != albumID {
		return "", false, nil
	}
	var meta domain.TrackMetadata
	_ = t.UnmarshalJSONField("metadata", &meta)
	if audio != nil && meta.StartTime != nil && meta.EndTime != nil {
		audio.Forget(segmentKey(t.GetString("origin"), *meta.StartTime, *meta.EndTime))
	}
	st, et := ch.StartTime, ch.EndTime
	disc := 1
	meta.StartTime = &st
	meta.EndTime = &et
	// Manual edits and catalogue numbering stay; only what was never numbered gets a position.
	if numbered {
		if meta.TotalTracks == nil {
			meta.TotalTracks = &total
		}
		if meta.TrackNumber == nil {
			meta.TrackNumber = &number
		}
		if meta.DiscNumber == nil {
			meta.DiscNumber = &disc
		}
	}
	t.Set("metadata", meta)
	t.Set("duration", int(et-st))
	if err := app.Save(t); err != nil {
		return "", false, err
	}

	return t.GetString("title"), true, nil
}

type chapterMatch struct {
	track   *core.Record
	chapter int
}

// A track belongs to a chapter it overlaps; as many tracks as can be keep one, and among those the overlap is the greatest.
func matchChapters(tracks []*core.Record, chapters []ytdlp.Chapter) (matches []chapterMatch, ambiguous bool) {
	sort.SliceStable(tracks, func(i, j int) bool { return trackSpan(tracks[i]).start < trackSpan(tracks[j]).start })

	overlaps := make([][]float64, len(tracks))
	total, timed := 0.0, false
	for i, t := range tracks {
		overlaps[i] = make([]float64, len(chapters))
		span := trackSpan(t)
		if !span.timed {
			continue
		}
		timed = true
		for j, ch := range chapters {
			if overlap := min(span.end, ch.EndTime) - max(span.start, ch.StartTime); overlap > 0 {
				overlaps[i][j] = overlap
				total += overlap
			}
		}
	}

	if !timed {
		// Without times only the order says which track is which chapter, and that holds only when none is missing.
		if len(tracks) != len(chapters) {
			return nil, true
		}
		for i := range tracks {
			matches = append(matches, chapterMatch{track: tracks[i], chapter: i})
		}
		return matches, false
	}

	// Each pairing weighs more than every overlap together, so the count of pairings is maximised first.
	for i := range overlaps {
		for j, overlap := range overlaps[i] {
			if overlap > 0 {
				overlaps[i][j] = overlap + total + 1
			}
		}
	}
	for _, pair := range heaviestPairs(overlaps) {
		matches = append(matches, chapterMatch{track: tracks[pair[0]], chapter: pair[1]})
	}
	sort.Slice(matches, func(a, b int) bool { return matches[a].chapter < matches[b].chapter })

	return matches, false
}

// heaviestPairs is the Hungarian algorithm: rows and columns pair once each for the greatest total weight; weightless pairs are dropped.
func heaviestPairs(weight [][]float64) [][2]int {
	n := len(weight)
	if n == 0 || len(weight[0]) == 0 {
		return nil
	}
	m := len(weight[0])
	if n > m {
		transposed := make([][]float64, m)
		for j := range transposed {
			transposed[j] = make([]float64, n)
			for i := range weight {
				transposed[j][i] = weight[i][j]
			}
		}
		pairs := heaviestPairs(transposed)
		for k := range pairs {
			pairs[k][0], pairs[k][1] = pairs[k][1], pairs[k][0]
		}
		return pairs
	}

	rowCost, colCost := make([]float64, n+1), make([]float64, m+1)
	owner, way := make([]int, m+1), make([]int, m+1)
	for i := 1; i <= n; i++ {
		owner[0] = i
		column := 0
		slack, used := make([]float64, m+1), make([]bool, m+1)
		for j := range slack {
			slack[j] = math.Inf(1)
		}
		for {
			used[column] = true
			row, delta, next := owner[column], math.Inf(1), 0
			for j := 1; j <= m; j++ {
				if used[j] {
					continue
				}
				if cost := -weight[row-1][j-1] - rowCost[row] - colCost[j]; cost < slack[j] {
					slack[j], way[j] = cost, column
				}
				if slack[j] < delta {
					delta, next = slack[j], j
				}
			}
			for j := 0; j <= m; j++ {
				if used[j] {
					rowCost[owner[j]] += delta
					colCost[j] -= delta
				} else {
					slack[j] -= delta
				}
			}
			column = next
			if owner[column] == 0 {
				break
			}
		}
		for column != 0 {
			previous := way[column]
			owner[column] = owner[previous]
			column = previous
		}
	}

	var pairs [][2]int
	for j := 1; j <= m; j++ {
		if owner[j] != 0 && weight[owner[j]-1][j-1] > 0 {
			pairs = append(pairs, [2]int{owner[j] - 1, j - 1})
		}
	}
	return pairs
}

type trackTimes struct {
	start, end float64
	timed      bool
}

func trackSpan(t *core.Record) trackTimes {
	var meta domain.TrackMetadata
	_ = t.UnmarshalJSONField("metadata", &meta)
	var span trackTimes
	if meta.StartTime != nil {
		span.start = *meta.StartTime
	}
	if meta.StartTime != nil && meta.EndTime != nil {
		span.end, span.timed = *meta.EndTime, true
	}
	return span
}
