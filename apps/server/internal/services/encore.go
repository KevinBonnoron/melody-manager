package services

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"
	_ "time/tzdata"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

const (
	encoreTopTracks = 25
	encoreTop       = 5
	dateLayout      = "2006-01-02"
)

type Encore struct {
	Year          int           `json:"year"`
	Years         []int         `json:"years"`
	TotalPlays    int           `json:"totalPlays"`
	TotalSeconds  int           `json:"totalSeconds"`
	UniqueTracks  int           `json:"uniqueTracks"`
	UniqueArtists int           `json:"uniqueArtists"`
	UniqueAlbums  int           `json:"uniqueAlbums"`
	TopTracks     []EncoreTrack `json:"topTracks"`
	TopArtists    []EncoreCount `json:"topArtists"`
	TopAlbums     []EncoreCount `json:"topAlbums"`
	TopGenres     []EncoreCount `json:"topGenres"`
	NewArtists    int           `json:"newArtists"`
	TopDiscovery  *EncoreCount  `json:"topDiscovery"`
	FirstPlay     *EncoreMoment `json:"firstPlay"`
	Months        [12]int       `json:"months"`
	Hours         [24]int       `json:"hours"`
	Weekdays      [7]int        `json:"weekdays"`
	BusiestDay    *EncoreDay    `json:"busiestDay"`
	LongestStreak *EncoreStreak `json:"longestStreak"`
	Persona       string        `json:"persona"`
}

type EncoreCount struct {
	ID      string `json:"id"`
	Count   int    `json:"count"`
	Seconds int    `json:"seconds"`
}

type EncoreTrack struct {
	EncoreCount
	FirstPlayed string `json:"firstPlayed"`
}

type EncoreMoment struct {
	TrackID string `json:"trackId"`
	At      string `json:"at"`
}

type EncoreDay struct {
	Date    string `json:"date"`
	Plays   int    `json:"plays"`
	Seconds int    `json:"seconds"`
}

type EncoreStreak struct {
	Days  int    `json:"days"`
	Start string `json:"start"`
	End   string `json:"end"`
}

type encorePlay struct {
	Track   string
	At      time.Time
	Seconds int
	Album   string
	Artists []string
	Genres  []string
}

func EncoreFor(app core.App, userID string, year int, loc *time.Location) (Encore, error) {
	var rows []struct {
		Track    string  `db:"track"`
		Created  string  `db:"created"`
		Duration float64 `db:"duration"`
		Album    string  `db:"album"`
		Artists  string  `db:"artists"`
		Genres   string  `db:"genres"`
	}
	err := app.DB().NewQuery(`
		SELECT tp.track AS track, tp.created AS created, t.duration AS duration,
		       t.album AS album, t.artists AS artists, t.genres AS genres
		FROM track_plays tp JOIN tracks t ON t.id = tp.track
		WHERE tp.user = {:u}
		ORDER BY tp.created`).Bind(dbx.Params{"u": userID}).All(&rows)
	if err != nil {
		return Encore{}, err
	}

	plays := make([]encorePlay, 0, len(rows))
	for _, r := range rows {
		at, err := types.ParseDateTime(r.Created)
		if err != nil || at.IsZero() {
			continue
		}
		plays = append(plays, encorePlay{
			Track:   r.Track,
			At:      at.Time(),
			Seconds: int(r.Duration),
			Album:   r.Album,
			Artists: relationIDs(r.Artists),
			Genres:  relationIDs(r.Genres),
		})
	}
	return buildEncore(plays, year, loc, time.Now()), nil
}

var ErrEncoreEmpty = errors.New("no plays to save for this year")

var beforeEncorePlaylistTransaction = func() {}

func SaveEncorePlaylist(app core.App, userID string, year int, loc *time.Location, name, description string) (*core.Record, error) {
	encore, err := EncoreFor(app, userID, year, loc)
	if err != nil {
		return nil, err
	}
	trackIDs := make([]string, 0, len(encore.TopTracks))
	for _, track := range encore.TopTracks {
		trackIDs = append(trackIDs, track.ID)
	}
	if len(trackIDs) == 0 {
		return nil, ErrEncoreEmpty
	}

	var playlist *core.Record
	beforeEncorePlaylistTransaction()
	err = app.RunInTransaction(func(txApp core.App) error {
		existing, err := txApp.FindFirstRecordByFilter("playlists", "owner = {:u} && metadata.encoreYear = {:y}", dbx.Params{"u": userID, "y": encore.Year})
		if err == nil {
			existing.Set("tracks", trackIDs)
			playlist = existing
			if err := txApp.Save(existing); err != nil {
				return err
			}
			rating, err := getOrCreate(txApp, "playlist_ratings", "user = {:u} && playlist = {:p}", dbx.Params{"u": userID, "p": existing.Id}, func(r *core.Record) {
				r.Set("user", userID)
				r.Set("playlist", existing.Id)
				r.Set("value", "like")
			})
			if err != nil || rating.GetString("value") == "like" {
				return err
			}
			rating.Set("value", "like")
			return txApp.Save(rating)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		created, err := CreatePlaylist(txApp, userID, name, description, trackIDs)
		if err != nil {
			return err
		}
		created.Set("metadata", map[string]any{"encoreYear": encore.Year})
		playlist = created
		return txApp.Save(created)
	})
	if err != nil {
		return nil, err
	}
	return playlist, nil
}

func relationIDs(raw string) []string {
	if raw == "" {
		return nil
	}
	var ids []string
	if json.Unmarshal([]byte(raw), &ids) != nil {
		return []string{raw}
	}
	return ids
}

func buildEncore(plays []encorePlay, year int, loc *time.Location, now time.Time) Encore {
	seenYears := map[int]bool{}
	firstArtistYear := map[string]int{}
	for _, p := range plays {
		y := p.At.In(loc).Year()
		seenYears[y] = true
		for _, a := range p.Artists {
			if first, ok := firstArtistYear[a]; !ok || y < first {
				firstArtistYear[a] = y
			}
		}
	}
	years := make([]int, 0, len(seenYears))
	for y := range seenYears {
		years = append(years, y)
	}
	slices.SortFunc(years, func(a, b int) int { return b - a })
	if year == 0 {
		year = now.In(loc).Year()
		if len(years) > 0 {
			year = years[0]
		}
	}

	w := Encore{Year: year, Years: years}
	tracks := tally{}
	artists := tally{}
	albums := tally{}
	genres := tally{}
	firstPlayed := map[string]string{}
	days := map[string]*EncoreDay{}

	for _, p := range plays {
		local := p.At.In(loc)
		if local.Year() != year {
			continue
		}
		date := local.Format(dateLayout)
		if w.FirstPlay == nil {
			w.FirstPlay = &EncoreMoment{TrackID: p.Track, At: local.Format(time.RFC3339)}
		}
		w.TotalPlays++
		w.TotalSeconds += p.Seconds
		w.Months[local.Month()-1]++
		w.Hours[local.Hour()]++
		w.Weekdays[local.Weekday()]++

		tracks.add(p.Track, p.Seconds)
		if _, ok := firstPlayed[p.Track]; !ok {
			firstPlayed[p.Track] = date
		}
		if p.Album != "" {
			albums.add(p.Album, p.Seconds)
		}
		for _, a := range p.Artists {
			artists.add(a, p.Seconds)
		}
		for _, g := range p.Genres {
			genres.add(g, p.Seconds)
		}

		day := days[date]
		if day == nil {
			day = &EncoreDay{Date: date}
			days[date] = day
		}
		day.Plays++
		day.Seconds += p.Seconds
	}

	w.UniqueTracks = len(tracks)
	w.UniqueArtists = len(artists)
	w.UniqueAlbums = len(albums)
	for _, t := range tracks.top(encoreTopTracks) {
		w.TopTracks = append(w.TopTracks, EncoreTrack{EncoreCount: t, FirstPlayed: firstPlayed[t.ID]})
	}
	w.TopArtists = artists.top(encoreTop)
	w.TopAlbums = albums.top(encoreTop)
	w.TopGenres = genres.top(encoreTop)

	discoveries := tally{}
	for id, c := range artists {
		if firstArtistYear[id] == year {
			discoveries[id] = c
		}
	}
	w.NewArtists = len(discoveries)
	if top := discoveries.top(1); len(top) == 1 {
		w.TopDiscovery = &top[0]
	}

	w.BusiestDay = busiestDay(days)
	w.LongestStreak = longestStreak(days)
	w.Persona = persona(w)
	return w
}

type tally map[string]EncoreCount

func (t tally) add(id string, seconds int) {
	c := t[id]
	c.ID = id
	c.Count++
	c.Seconds += seconds
	t[id] = c
}

func (t tally) top(n int) []EncoreCount {
	out := make([]EncoreCount, 0, len(t))
	for _, c := range t {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b EncoreCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.ID, b.ID))
	})
	return out[:min(n, len(out))]
}

func busiestDay(days map[string]*EncoreDay) *EncoreDay {
	var best *EncoreDay
	for _, d := range days {
		if best == nil || d.Plays > best.Plays || (d.Plays == best.Plays && d.Date < best.Date) {
			best = d
		}
	}
	return best
}

func longestStreak(days map[string]*EncoreDay) *EncoreStreak {
	dates := make([]time.Time, 0, len(days))
	for date := range days {
		d, _ := time.Parse(dateLayout, date)
		dates = append(dates, d)
	}
	if len(dates) == 0 {
		return nil
	}
	slices.SortFunc(dates, func(a, b time.Time) int { return a.Compare(b) })

	best := EncoreStreak{Days: 1, Start: dates[0].Format(dateLayout), End: dates[0].Format(dateLayout)}
	start, run := dates[0], 1
	for i := 1; i < len(dates); i++ {
		if dates[i].Sub(dates[i-1]) == 24*time.Hour {
			run++
		} else {
			start, run = dates[i], 1
		}
		if run > best.Days {
			best = EncoreStreak{Days: run, Start: start.Format(dateLayout), End: dates[i].Format(dateLayout)}
		}
	}
	return &best
}

const (
	PersonaNightOwl  = "nightOwl"
	PersonaEarlyBird = "earlyBird"
	PersonaLoyal     = "loyal"
	PersonaRepeater  = "repeater"
	PersonaExplorer  = "explorer"
	PersonaDevoted   = "devoted"
	PersonaEclectic  = "eclectic"
)

func persona(w Encore) string {
	if w.TotalPlays == 0 {
		return PersonaEclectic
	}
	plays := float64(w.TotalPlays)
	night, morning := 0, 0
	for h, n := range w.Hours {
		switch {
		case h >= 22 || h < 5:
			night += n
		case h < 9:
			morning += n
		}
	}
	share := func(c []EncoreCount) float64 {
		if len(c) == 0 {
			return 0
		}
		return float64(c[0].Count) / plays
	}
	trackShare := 0.0
	if len(w.TopTracks) > 0 && w.TopTracks[0].Count >= 10 {
		trackShare = float64(w.TopTracks[0].Count) / plays
	}
	streak := 0
	if w.LongestStreak != nil {
		streak = w.LongestStreak.Days
	}
	explore := 0.0
	if w.UniqueArtists >= 15 {
		explore = float64(w.UniqueArtists) / plays
	}

	scores := []struct {
		name  string
		score float64
	}{
		{PersonaNightOwl, float64(night) / plays / 0.30},
		{PersonaEarlyBird, float64(morning) / plays / 0.25},
		{PersonaLoyal, share(w.TopArtists) / 0.35},
		{PersonaRepeater, trackShare / 0.08},
		{PersonaExplorer, explore / 0.30},
		{PersonaDevoted, float64(streak) / 30},
	}
	best, bestScore := PersonaEclectic, 1.0
	for _, s := range scores {
		if s.score >= bestScore {
			best, bestScore = s.name, s.score
		}
	}
	return best
}
