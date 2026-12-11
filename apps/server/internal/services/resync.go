package services

import (
	"container/heap"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/cache"
	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

// extractTrackInfo is a variable so tests can answer without yt-dlp.
var extractTrackInfo = ytdlp.ExtractTrackInfo

// One resync per album at a time keeps stamping and retitling from interleaving; other albums are unaffected.
var resyncJobs = struct {
	sync.Mutex
	running map[string]bool
}{running: map[string]bool{}}

// ResyncAlbum re-extracts chapter boundaries for an album's source video(s) and updates each
// track's startTime/endTime/title.
func ResyncAlbum(ctx context.Context, app core.App, taskSvc *tasks.Service, audio *cache.Cache, taskID, albumID string) {
	fail := func(err error) {
		taskSvc.Update(taskID, func(t *tasks.Task) { t.Status = tasks.Failed; t.Error = err.Error() })
	}
	resyncJobs.Lock()
	if resyncJobs.running[albumID] {
		resyncJobs.Unlock()
		fail(fmt.Errorf("another resync of this album is already running"))
		return
	}
	resyncJobs.running[albumID] = true
	resyncJobs.Unlock()
	defer func() {
		resyncJobs.Lock()
		delete(resyncJobs.running, albumID)
		resyncJobs.Unlock()
	}()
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
	skippedTracks := map[string]bool{}
	markSkipped := func(id string) bool {
		if skippedTracks[id] {
			return false
		}
		skippedTracks[id] = true
		skipped++
		return true
	}
	var firstSkip, unattempted error
	recut := recutFiles{}
	queued := map[string]string{}
	requested := map[string][2]float64{}
	var abort error
	skipChapterTracks := func(origin string) (count int, err error) {
		affected, err := app.FindRecordsByFilter("tracks", "album = {:a} && origin = {:o}", "", 0, 0, dbx.Params{"a": albumID, "o": origin})
		if err != nil {
			return 0, err
		}
		for _, track := range affected {
			var meta domain.TrackMetadata
			_ = track.UnmarshalJSONField("metadata", &meta)
			if meta.StartTime != nil {
				markSkipped(track.Id)
				count++
			}
		}
		return count, nil
	}
	for _, u := range order {
		info, err := extractTrackInfo(ctx, u, "")
		if err != nil {
			if _, lookupErr := skipChapterTracks(u); lookupErr != nil {
				abort = lookupErr
				break
			}
			if firstSkip == nil {
				firstSkip = fmt.Errorf("extracting chapters of %s: %w", u, err)
			}
			continue
		}
		if len(info.Chapters) == 0 {
			count, lookupErr := skipChapterTracks(u)
			if lookupErr != nil {
				abort = lookupErr
				break
			}
			if count > 0 && firstSkip == nil {
				firstSkip = fmt.Errorf("%s returned no chapters, so its tracks kept their chapter", u)
			}
			continue
		}
		// Tracks come and go while the video is read, so its chapters are matched with who is in the album now.
		stamps, ambiguous, unmatched, err := stampOrigin(app, audio, albumID, u, info.Chapters)
		if err != nil {
			abort = err
			break
		}
		for _, t := range ambiguous {
			markSkipped(t.Id)
			if firstSkip == nil {
				firstSkip = fmt.Errorf("%q cannot be told from another track of %s by its times or number, so it kept its chapter", t.GetString("title"), u)
			}
		}
		for _, t := range unmatched {
			markSkipped(t.Id)
			if firstSkip == nil {
				firstSkip = fmt.Errorf("%q matches none of the chapters of %s that its title or times leave to it, so it kept its chapter", t.GetString("title"), u)
			}
		}
		for _, s := range stamps {
			ch := info.Chapters[s.chapter]
			if s.err != nil {
				markSkipped(s.track.Id)
				if firstSkip == nil {
					firstSkip = fmt.Errorf("%q kept its chapter: %w", s.track.GetString("title"), s.err)
				}
				continue
			}
			if !s.ok {
				continue
			}
			if s.download != nil {
				recut[s.track.Id] = s.download
				queued[s.track.Id] = s.title
				requested[s.track.Id] = [2]float64{ch.StartTime, ch.EndTime}
			}
			// The title goes through the edit path so a downloaded file follows it; a refused retitle keeps both as they were.
			if ch.Title != s.title {
				_, _, err := EditTracks(ctx, app, []string{s.track.Id}, TrackEdit{Title: &ch.Title, inAlbum: albumID, titled: &s.title})
				switch {
				case errors.Is(err, errTrackLeftAlbum), errors.Is(err, errTrackEdited):
					// A track that moved on or was retitled since is no longer this resync's to retitle.
				case err != nil:
					markSkipped(s.track.Id)
					if firstSkip == nil {
						firstSkip = fmt.Errorf("%q kept its title: %w", s.title, err)
					}
				}
			}
		}
	}
	if len(recut) > 0 && abort != nil && ctx.Err() != nil {
		unattempted = fmt.Errorf("%d new cuts were not attempted, so their files kept the old bounds", len(recut))
	} else if len(recut) > 0 {
		// The files stay in place until their new cuts are installed, so a failure leaves the old cut playing.
		name := albumID
		if album, err := app.FindRecordById("albums", albumID); err == nil {
			name = album.GetString("name")
		}
		follow := taskSvc.Create("download", name)
		outcome := downloadTracks(ctx, app, taskSvc, audio, follow.ID, albumID, recut)
		failed := outcome.failed
		for _, id := range outcome.failedIDs {
			if skippedTracks[id] {
				failed--
			} else {
				skippedTracks[id] = true
			}
		}
		skipped += max(failed, 0)
		if outcome.err != nil && firstSkip == nil {
			firstSkip = fmt.Errorf("re-downloading the new cuts: %w", outcome.err)
		}
	}
	// Only tracks still pending were never installed or already reported by the follow-up.
	for id := range recut {
		title := queued[id]
		want := requested[id]
		track, err := app.FindRecordById("tracks", id)
		switch {
		case err == nil:
			var meta domain.TrackMetadata
			_ = track.UnmarshalJSONField("metadata", &meta)
			start, end := installedCut(meta)
			if start == want[0] && end == want[1] {
				continue
			}
			if !markSkipped(id) {
				continue
			}
			if track.GetString("album") == albumID {
				if firstSkip == nil {
					firstSkip = fmt.Errorf("%q returned to the album, but its new cut was not installed, so its file kept the old bounds", title)
				}
			} else if firstSkip == nil {
				firstSkip = fmt.Errorf("%q left the album before its new cut was installed, so its file kept the old bounds", title)
			}
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			if markSkipped(id) && firstSkip == nil {
				firstSkip = fmt.Errorf("check whether %q is still in the album: %w", title, err)
			}
		default:
			if markSkipped(id) && firstSkip == nil {
				firstSkip = fmt.Errorf("%q left the album before its new cut was installed, so its file kept the old bounds", title)
			}
		}
	}
	taskSvc.Update(taskID, func(t *tasks.Task) {
		t.Skipped = skipped
		if abort != nil {
			t.Status = tasks.Failed
			t.Error = abort.Error()
			for _, reason := range []error{firstSkip, unattempted} {
				if reason != nil {
					t.Error += "; " + reason.Error()
				}
			}
			return
		}
		t.Status = tasks.Completed
		t.Progress = 100
		if firstSkip != nil {
			t.Error = firstSkip.Error()
		}
	})
}

type stamped struct {
	track    *core.Record
	chapter  int
	title    string
	ok       bool
	download os.FileInfo
	err      error
}

// The album is read and stamped in one hold of the edit lock, so the numbering is decided on the members it is written to.
func stampOrigin(app core.App, audio *cache.Cache, albumID, origin string, chapters []ytdlp.Chapter) (stamps []stamped, ambiguous, unmatched []*core.Record, err error) {
	editMu.Lock()
	defer editMu.Unlock()

	members, err := app.FindRecordsByFilter("tracks", "album = {:a}", "", 0, 0, dbx.Params{"a": albumID})
	if err != nil {
		return nil, nil, nil, err
	}
	var grp []*core.Record
	for _, t := range members {
		if t.GetString("origin") == origin {
			grp = append(grp, t)
		}
	}
	if len(grp) == 0 {
		return nil, nil, nil, nil
	}
	matches, ambiguous, unmatched := matchChapters(grp, chapters)
	numbered := coversAlbum(members, matches, len(chapters))
	var moved []*core.Record
	for _, match := range matches {
		if needsRecut(match.track, chapters[match.chapter]) {
			moved = append(moved, match.track)
		}
	}
	downloads := downloadsToRecut(app, moved)
	for _, match := range matches {
		title, ok, download, err := stampChapter(app, audio, albumID, match.track.Id, chapters[match.chapter], match.chapter+1, len(chapters), numbered, downloads)
		stamps = append(stamps, stamped{track: match.track, chapter: match.chapter, title: title, ok: ok, download: download, err: err})
	}

	return stamps, ambiguous, unmatched, nil
}

// A chapter's position is the album's only when one video holds every track of it.
func coversAlbum(members []*core.Record, matches []chapterMatch, chapters int) bool {
	if len(members) == 0 || len(members) != chapters || len(matches) != chapters {
		return false
	}
	matched := make(map[string]bool, len(matches))
	for _, m := range matches {
		matched[m.track.Id] = true
	}
	for _, t := range members {
		if t.GetString("origin") != members[0].GetString("origin") || !matched[t.Id] {
			return false
		}
	}

	return true
}

// Called under the edit lock, with the track read again so later edits survive; false with no error means it is gone or moved on.
// download is the file to cut again, set when the track has one and its bounds moved.
func stampChapter(app core.App, audio *cache.Cache, albumID, id string, ch ytdlp.Chapter, number, total int, numbered bool, downloads map[string]recutSource) (title string, ok bool, download os.FileInfo, err error) {
	t, err := app.FindRecordById("tracks", id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil, nil
	}
	if err != nil {
		return "", false, nil, err
	}
	if t.GetString("album") != albumID {
		return "", false, nil, nil
	}
	var meta domain.TrackMetadata
	_ = t.UnmarshalJSONField("metadata", &meta)
	cutStart, cutEnd := installedCut(meta)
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
	if needsRecut(t, ch) {
		src, known := downloads[t.Id]
		if !known {
			src = downloadsToRecut(app, []*core.Record{t})[t.Id]
		}
		if src.err != nil {
			return "", false, nil, src.err
		}
		// The cut that is still installed is kept on record, so a failed re-download is tried again by the next resync.
		if download = src.info; (download != nil || src.downloaded) && meta.CutStart == nil {
			meta.CutStart, meta.CutEnd = &cutStart, &cutEnd
		}
	}
	t.Set("metadata", meta)
	t.Set("duration", int(et-st))
	if err := app.Save(t); err != nil {
		return "", false, nil, err
	}

	return t.GetString("title"), true, download, nil
}

func installedCut(meta domain.TrackMetadata) (start, end float64) {
	switch {
	case meta.CutStart != nil && meta.CutEnd != nil:
		return *meta.CutStart, *meta.CutEnd
	case meta.StartTime != nil && meta.EndTime != nil:
		return *meta.StartTime, *meta.EndTime
	}

	return 0, 0
}

type recutSource struct {
	info       os.FileInfo
	err        error
	downloaded bool
}

func needsRecut(t *core.Record, ch ytdlp.Chapter) bool {
	if isLocalTrack(t) {
		return false
	}
	var meta domain.TrackMetadata
	_ = t.UnmarshalJSONField("metadata", &meta)
	start, end := installedCut(meta)

	return start != ch.StartTime || end != ch.EndTime
}

// A download holds the cut it was made with, so it is replaced once the new bounds are saved; whatever else plays it must not see that.
// The file is named by its identity, so publication replaces that file wherever it lives and refuses a different one.
func downloadsToRecut(app core.App, tracks []*core.Record) map[string]recutSource {
	found := make(map[string]recutSource, len(tracks))
	if len(tracks) == 0 {
		return found
	}
	roots := localRoots(app)
	sources, err := downloadedFilesForMove(app, tracks, roots)
	if err != nil {
		for _, t := range tracks {
			found[t.Id] = recutSource{err: err}
		}
		return found
	}
	var held []retention
	for i, t := range tracks {
		src := sources[i]
		switch {
		case errors.Is(src.err, errDownloadedFileMissing):
			found[t.Id] = recutSource{downloaded: true}
			continue
		case src.err == nil && src.file.path == "":
			found[t.Id] = recutSource{}
			continue
		case src.err != nil:
			found[t.Id] = recutSource{err: src.err}
			continue
		}
		info, err := os.Stat(src.file.path)
		if err != nil {
			found[t.Id] = recutSource{err: err}
			continue
		}
		found[t.Id] = recutSource{info: info}
		held = append(held, retention{id: t.Id, paths: []string{src.file.path}})
	}
	for id, err := range refusedRetentions(app, roots, held) {
		found[id] = recutSource{err: err}
	}

	return found
}

type chapterMatch struct {
	track   *core.Record
	chapter int
}

// Title-identified chapters stay reserved even when overlap would give them to another track.
func matchChapters(tracks []*core.Record, chapters []ytdlp.Chapter) (matches []chapterMatch, ambiguous, unmatched []*core.Record) {
	sort.SliceStable(tracks, func(i, j int) bool { return trackSpan(tracks[i]).start < trackSpan(tracks[j]).start })

	identified, complete := identifiedByTitle(tracks, chapters)
	if complete {
		for i, t := range tracks {
			matches = append(matches, chapterMatch{track: t, chapter: identified[i]})
		}
		sort.Slice(matches, func(a, b int) bool { return matches[a].chapter < matches[b].chapter })
		return matches, nil, nil
	}

	overlaps := make([][]float64, len(tracks))
	total, timed := 0.0, false
	reserved := make(map[int]bool, len(identified))
	for _, chapter := range identified {
		reserved[chapter] = true
	}
	for i, t := range tracks {
		overlaps[i] = make([]float64, len(chapters))
		span := trackSpan(t)
		if !span.timed {
			continue
		}
		timed = true
		want, named := identified[i]
		for j, ch := range chapters {
			if named && j != want || !named && reserved[j] {
				continue
			}
			if overlap := min(span.end, ch.EndTime) - max(span.start, ch.StartTime); overlap > 0 {
				overlaps[i][j] = overlap
				total += overlap
			}
		}
	}

	if !timed {
		fixed := func() {
			for i, chapter := range identified {
				matches = append(matches, chapterMatch{track: tracks[i], chapter: chapter})
			}
		}
		// Without times only the numbers say which track is which chapter, and that holds only when none is missing or repeated.
		var rest []*core.Record
		for i, t := range tracks {
			if _, ok := identified[i]; !ok {
				rest = append(rest, t)
			}
		}
		numbers := make(map[string]int, len(rest))
		seen := make(map[int]bool, len(rest))
		valid := true
		for _, t := range rest {
			var meta domain.TrackMetadata
			_ = t.UnmarshalJSONField("metadata", &meta)
			if meta.TrackNumber == nil || seen[*meta.TrackNumber] {
				valid = false
				break
			}
			seen[*meta.TrackNumber] = true
			numbers[t.Id] = *meta.TrackNumber
		}
		if !valid {
			if len(identified) == 0 {
				return nil, tracks, nil
			}
			fixed()
			return matches, rest, nil
		}
		if len(identified) == 0 {
			if len(tracks) != len(chapters) {
				return nil, tracks, nil
			}
			sort.Slice(tracks, func(i, j int) bool { return numbers[tracks[i].Id] < numbers[tracks[j].Id] })
			for i := range tracks {
				matches = append(matches, chapterMatch{track: tracks[i], chapter: i})
			}
			return matches, nil, nil
		}

		// A title-identified track keeps its chapter; only the remaining tracks and chapters are numbered.
		fixed()
		var remaining []int
		for j := range chapters {
			if !reserved[j] {
				remaining = append(remaining, j)
			}
		}
		if len(rest) != len(remaining) {
			return matches, rest, nil
		}
		sort.Slice(rest, func(i, j int) bool { return numbers[rest[i].Id] < numbers[rest[j].Id] })
		for i, t := range rest {
			matches = append(matches, chapterMatch{track: t, chapter: remaining[i]})
		}
		sort.Slice(matches, func(a, b int) bool { return matches[a].chapter < matches[b].chapter })
		return matches, nil, nil
	}

	// Each pairing weighs more than every overlap together, so the count of pairings is maximised first.
	for i := range overlaps {
		for j, overlap := range overlaps[i] {
			if overlap > 0 {
				overlaps[i][j] = overlap + total + 1
			}
		}
	}
	components := positiveComponents(overlaps)
	pairs, tied := heaviestComponentPairs(components, len(tracks), len(chapters))
	paired := make(map[int]bool, len(pairs)+len(identified))
	for i, chapter := range identified {
		if !trackSpan(tracks[i]).timed {
			paired[i] = true
			matches = append(matches, chapterMatch{track: tracks[i], chapter: chapter})
		}
	}
	for _, pair := range pairs {
		paired[pair[0]] = true
		if _, named := identified[pair[0]]; named {
			matches = append(matches, chapterMatch{track: tracks[pair[0]], chapter: pair[1]})
			continue
		}
		if tied[pair] {
			ambiguous = append(ambiguous, tracks[pair[0]])
			continue
		}
		matches = append(matches, chapterMatch{track: tracks[pair[0]], chapter: pair[1]})
	}
	for i, t := range tracks {
		if !paired[i] {
			unmatched = append(unmatched, t)
		}
	}
	sort.Slice(matches, func(a, b int) bool { return matches[a].chapter < matches[b].chapter })

	return matches, ambiguous, unmatched
}

func identifiedByTitle(tracks []*core.Record, chapters []ytdlp.Chapter) (byTrack map[int]int, complete bool) {
	named := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	byTrack = map[int]int{}
	for i, t := range tracks {
		title, chapter, chaptersNamed, tracksNamed := named(t.GetString("title")), -1, 0, 0
		for j, ch := range chapters {
			if named(ch.Title) == title {
				chapter, chaptersNamed = j, chaptersNamed+1
			}
		}
		for _, other := range tracks {
			if named(other.GetString("title")) == title {
				tracksNamed++
			}
		}
		if chaptersNamed == 1 && tracksNamed == 1 {
			byTrack[i] = chapter
		}
	}

	return byTrack, len(byTrack) == len(tracks) && len(tracks) == len(chapters)
}

type weightComponent struct {
	rows, cols []int
	weight     [][]float64
}

func positiveComponents(weight [][]float64) []weightComponent {
	n := len(weight)
	if n == 0 || len(weight[0]) == 0 {
		return nil
	}
	m := len(weight[0])
	rowEdges := make([][]int, n)
	colEdges := make([][]int, m)
	for i, row := range weight {
		for j, w := range row {
			if w > 0 {
				rowEdges[i] = append(rowEdges[i], j)
				colEdges[j] = append(colEdges[j], i)
			}
		}
	}

	rowSeen := make([]bool, n)
	colSeen := make([]bool, m)
	var components []weightComponent
	for start := range n {
		if len(rowEdges[start]) == 0 || rowSeen[start] {
			continue
		}
		rowSeen[start] = true
		rowStack := []int{start}
		var colStack, rows, cols []int
		for len(rowStack) > 0 || len(colStack) > 0 {
			for len(rowStack) > 0 {
				i := rowStack[len(rowStack)-1]
				rowStack = rowStack[:len(rowStack)-1]
				rows = append(rows, i)
				for _, j := range rowEdges[i] {
					if !colSeen[j] {
						colSeen[j] = true
						colStack = append(colStack, j)
					}
				}
			}
			for len(colStack) > 0 {
				j := colStack[len(colStack)-1]
				colStack = colStack[:len(colStack)-1]
				cols = append(cols, j)
				for _, i := range colEdges[j] {
					if !rowSeen[i] {
						rowSeen[i] = true
						rowStack = append(rowStack, i)
					}
				}
			}
		}
		slices.Sort(rows)
		slices.Sort(cols)
		component := weightComponent{rows: rows, cols: cols, weight: make([][]float64, len(rows))}
		for a, i := range rows {
			component.weight[a] = make([]float64, len(cols))
			for b, j := range cols {
				component.weight[a][b] = weight[i][j]
			}
		}
		components = append(components, component)
	}
	return components
}

// heaviestComponentPairs solves each positive-weight component separately; tied holds the pairs that another assignment of equal weight avoids.
func heaviestComponentPairs(components []weightComponent, n, m int) (pairs [][2]int, tied map[[2]int]bool) {
	tied = map[[2]int]bool{}
	for _, component := range components {
		componentPairs, componentTied := heaviestPairsDense(component.weight)
		for k, pair := range componentPairs {
			global := [2]int{component.rows[pair[0]], component.cols[pair[1]]}
			pairs = append(pairs, global)
			if componentTied[k] {
				tied[global] = true
			}
		}
	}

	// The dense solver emits by column, or by the original row when transposed.
	sort.Slice(pairs, func(a, b int) bool {
		if n > m {
			return pairs[a][0] < pairs[b][0]
		}
		return pairs[a][1] < pairs[b][1]
	})
	return pairs, tied
}

// heaviestPairsDense is the Hungarian algorithm: rows and columns pair once each for the greatest total weight; weightless pairs are dropped.
// tied[k] says pairs[k] is avoided by some other assignment of the same weight, read from the optimal duals without solving again.
func heaviestPairsDense(weight [][]float64) (pairs [][2]int, tied []bool) {
	n := len(weight)
	if n == 0 || len(weight[0]) == 0 {
		return nil, nil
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
		pairs, tied := heaviestPairsDense(transposed)
		for k := range pairs {
			pairs[k][0], pairs[k][1] = pairs[k][1], pairs[k][0]
		}
		return pairs, tied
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

	tiedRow := tiedRows(weight, owner, rowCost, colCost)
	for j := 1; j <= m; j++ {
		if owner[j] != 0 && weight[owner[j]-1][j-1] > 0 {
			pairs = append(pairs, [2]int{owner[j] - 1, j - 1})
			tied = append(tied, tiedRow[owner[j]-1])
		}
	}
	return pairs, tied
}

// tiedTolerance is what an alternate assignment may lose in total and still count as equal to the chosen one.
const tiedTolerance = 1e-9

type tieEdge struct {
	to   int
	cost float64
}

type tieItem struct {
	row  int
	dist float64
}

type tieQueue []tieItem

func (q tieQueue) Len() int           { return len(q) }
func (q tieQueue) Less(a, b int) bool { return q[a].dist < q[b].dist }
func (q tieQueue) Swap(a, b int)      { q[a], q[b] = q[b], q[a] }
func (q *tieQueue) Push(x any)        { *q = append(*q, x.(tieItem)) }
func (q *tieQueue) Pop() any {
	old := *q
	item := old[len(old)-1]
	*q = old[:len(old)-1]
	return item
}

// tightDistances is the cheapest cost of reaching each row from the start costs over edges, with +Inf beyond the tolerance.
func tightDistances(adj [][]tieEdge, start []float64) []float64 {
	dist := make([]float64, len(adj))
	var queue tieQueue
	for a, d := range start {
		dist[a] = math.Inf(1)
		if d <= tiedTolerance {
			dist[a] = d
			queue = append(queue, tieItem{a, d})
		}
	}
	heap.Init(&queue)
	for queue.Len() > 0 {
		item := heap.Pop(&queue).(tieItem)
		if item.dist > dist[item.row] {
			continue
		}
		for _, e := range adj[item.row] {
			if d := item.dist + e.cost; d <= tiedTolerance && d < dist[e.to] {
				dist[e.to] = d
				heap.Push(&queue, tieItem{e.to, d})
			}
		}
	}
	return dist
}

// tiedRows marks the rows whose assigned column some other assignment, losing no more than the tolerance in total, gives up.
// Optimal assignments use only tight edges (reduced cost zero) and leave no column with a negative dual free, so one that
// drops a row's column is an alternating cycle through that row, or a path through it from a row that frees a column to a free column.
// What the alternate loses is the sum of the reduced costs along it plus the dual of the column it frees, so the tolerance is applied to that sum.
func tiedRows(weight [][]float64, owner []int, rowCost, colCost []float64) []bool {
	n, m := len(weight), len(weight[0])
	colOf := make([]int, n)
	for j := 1; j <= m; j++ {
		if owner[j] != 0 {
			colOf[owner[j]-1] = j
		}
	}
	// An edge a -> b means row a could take the column of row b, at the cost of its reduced cost.
	next := make([][]tieEdge, n)
	previous := make([][]tieEdge, n)
	freeing := make([]float64, n)
	toFree := make([]float64, n)
	for a := range n {
		freeing[a], toFree[a] = math.Abs(colCost[colOf[a]]), math.Inf(1)
		for j := 1; j <= m; j++ {
			if j == colOf[a] {
				continue
			}
			cost := max(0, -weight[a][j-1]-rowCost[a+1]-colCost[j])
			if cost > tiedTolerance {
				continue
			}
			if owner[j] == 0 {
				toFree[a] = min(toFree[a], cost)
				continue
			}
			b := owner[j] - 1
			next[a] = append(next[a], tieEdge{b, cost})
			previous[b] = append(previous[b], tieEdge{a, cost})
		}
	}

	fromFreeing := tightDistances(next, freeing)
	untilFree := tightDistances(previous, toFree)
	tied := make([]bool, n)
	start := make([]float64, n)
	for a := range n {
		if fromFreeing[a]+untilFree[a] <= tiedTolerance {
			tied[a] = true
			continue
		}
		if len(next[a]) == 0 || len(previous[a]) == 0 {
			continue
		}
		for b := range start {
			start[b] = math.Inf(1)
		}
		for _, e := range next[a] {
			start[e.to] = min(start[e.to], e.cost)
		}
		tied[a] = tightDistances(next, start)[a] <= tiedTolerance
	}
	return tied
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
