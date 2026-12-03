package services

import (
	"testing"
	"time"
)

func encoreAt(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestEncoreReadsTheYearInTheListenersTimeZone(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	plays := []encorePlay{
		{Track: "eve", At: encoreAt(t, "2025-12-31T23:30:00Z"), Seconds: 200},
		{Track: "late", At: encoreAt(t, "2026-12-31T23:30:00Z"), Seconds: 200},
	}

	encore := buildEncore(plays, 2026, paris, time.Now())
	if encore.TotalPlays != 1 || encore.TopTracks[0].ID != "eve" {
		t.Fatalf("2026 in Paris holds %d plays, top %v; want only the play at 00:30 on 1 January", encore.TotalPlays, encore.TopTracks)
	}
	if encore.FirstPlay == nil || encore.FirstPlay.At != "2026-01-01T00:30:00+01:00" {
		t.Fatalf("first play = %+v, want 00:30 local on 1 January", encore.FirstPlay)
	}
	if encore.Hours[0] != 1 {
		t.Fatalf("hours = %v, want the play counted at midnight local", encore.Hours)
	}
	if len(encore.Years) != 2 || encore.Years[0] != 2027 || encore.Years[1] != 2026 {
		t.Fatalf("years = %v, want [2027 2026] newest first", encore.Years)
	}
}

func TestEncoreDefaultsToTheLatestYearWithPlays(t *testing.T) {
	plays := []encorePlay{{Track: "a", At: encoreAt(t, "2024-06-01T12:00:00Z")}}
	if got := buildEncore(plays, 0, time.UTC, encoreAt(t, "2026-03-01T00:00:00Z")).Year; got != 2024 {
		t.Fatalf("year = %d, want 2024", got)
	}
	if got := buildEncore(nil, 0, time.UTC, encoreAt(t, "2026-03-01T00:00:00Z")).Year; got != 2026 {
		t.Fatalf("year without plays = %d, want the current year", got)
	}
}

func TestEncoreLongestStreakAndBusiestDay(t *testing.T) {
	var plays []encorePlay
	for _, at := range []string{
		"2026-02-01T10:00:00Z",
		"2026-02-02T10:00:00Z",
		"2026-02-28T10:00:00Z",
		"2026-03-01T10:00:00Z",
		"2026-03-01T11:00:00Z",
		"2026-03-02T10:00:00Z",
		"2026-03-05T10:00:00Z",
	} {
		plays = append(plays, encorePlay{Track: "a", At: encoreAt(t, at), Seconds: 60})
	}

	encore := buildEncore(plays, 2026, time.UTC, time.Now())
	if s := encore.LongestStreak; s == nil || s.Days != 3 || s.Start != "2026-02-28" || s.End != "2026-03-02" {
		t.Fatalf("streak = %+v, want 3 days from 2026-02-28 across the month end", s)
	}
	if d := encore.BusiestDay; d == nil || d.Date != "2026-03-01" || d.Plays != 2 || d.Seconds != 120 {
		t.Fatalf("busiest day = %+v, want 2026-03-01 with 2 plays", d)
	}
}

func TestEncoreCountsOnlyArtistsHeardForTheFirstTimeAsDiscoveries(t *testing.T) {
	plays := []encorePlay{
		{Track: "old", At: encoreAt(t, "2025-05-01T10:00:00Z"), Artists: []string{"known"}},
		{Track: "old", At: encoreAt(t, "2026-05-03T10:00:00Z"), Artists: []string{"known"}},
		{Track: "old", At: encoreAt(t, "2026-05-01T10:00:00Z"), Artists: []string{"known"}},
		{Track: "old", At: encoreAt(t, "2026-05-02T10:00:00Z"), Artists: []string{"known"}},
		{Track: "new1", At: encoreAt(t, "2026-06-01T10:00:00Z"), Artists: []string{"fresh"}},
		{Track: "new2", At: encoreAt(t, "2026-06-02T10:00:00Z"), Artists: []string{"fresh", "guest"}},
	}

	encore := buildEncore(plays, 2026, time.UTC, time.Now())
	if encore.NewArtists != 2 {
		t.Fatalf("new artists = %d, want fresh and guest", encore.NewArtists)
	}
	if encore.TopDiscovery == nil || encore.TopDiscovery.ID != "fresh" || encore.TopDiscovery.Count != 2 {
		t.Fatalf("top discovery = %+v, want fresh with 2 plays", encore.TopDiscovery)
	}
	if encore.TopArtists[0].ID != "known" {
		t.Fatalf("top artist = %+v, want known, discovered or not", encore.TopArtists[0])
	}
}

func TestEncorePersona(t *testing.T) {
	at := func(hour int, day int) time.Time {
		return time.Date(2026, 4, day, hour, 0, 0, 0, time.UTC)
	}
	spread := func(n int, hour func(int) int, track func(int) string, artist func(int) string) []encorePlay {
		plays := make([]encorePlay, 0, n)
		for i := range n {
			plays = append(plays, encorePlay{Track: track(i), At: at(hour(i), 1+i%3), Artists: []string{artist(i)}})
		}
		return plays
	}
	afternoon := func(int) int { return 15 }
	distinct := func(prefix string) func(int) string {
		return func(i int) string { return prefix + string(rune('a'+i%26)) + string(rune('a'+i/26)) }
	}

	for _, tc := range []struct {
		name  string
		plays []encorePlay
		want  string
	}{
		{"most plays after ten at night", spread(40, func(i int) int { return []int{23, 1, 15}[i%3] }, distinct("t"), func(i int) string { return []string{"p", "q", "r", "s", "u"}[i%5] }), PersonaNightOwl},
		{"one artist above everything", spread(40, afternoon, distinct("t"), func(i int) string { return []string{"star", "star", "x" + distinct("")(i)}[i%3] }), PersonaLoyal},
		{"one song on repeat", spread(40, afternoon, func(i int) string { return []string{"loop", "loop", "loop", "loop", "o" + distinct("")(i)}[i%5] }, distinct("a")), PersonaRepeater},
		{"nothing stands out", spread(9, afternoon, distinct("t"), func(i int) string { return []string{"p", "q", "r"}[i%3] }), PersonaEclectic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildEncore(tc.plays, 2026, time.UTC, time.Now()).Persona; got != tc.want {
				t.Fatalf("persona = %q, want %q", got, tc.want)
			}
		})
	}
}
