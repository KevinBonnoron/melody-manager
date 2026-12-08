package providers

import (
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

func TestYouTubeAlbumCompleteness(t *testing.T) {
	chapters := []ytdlp.Chapter{{Title: "First", StartTime: 0, EndTime: 120}, {Title: "Second", StartTime: 120, EndTime: 240}}
	for _, tc := range []struct {
		name            string
		info            ytdlp.TrackInfo
		wantType        string
		incomplete, own bool
	}{
		{"source album with chapters", ytdlp.TrackInfo{Title: "Video", Album: "Release", Chapters: chapters}, "", true, false},
		{"video with chapters", ytdlp.TrackInfo{Title: "Video", Chapters: chapters}, domain.AlbumSingle, false, true},
		{"standalone video", ytdlp.TrackInfo{Title: "Video"}, domain.AlbumSingle, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := ytdlp.BuildResolvedTrack(tc.info, "youtube")
			base.Duration = 240
			tracks := resolvedYouTubeTracks(tc.info, base)
			for _, track := range tracks {
				if track.AlbumType != tc.wantType || track.AlbumIncomplete != tc.incomplete || track.AlbumOwn != tc.own {
					t.Fatalf("got type %q incomplete %v own %v", track.AlbumType, track.AlbumIncomplete, track.AlbumOwn)
				}
			}
		})
	}
}

func TestChaptersAreNumberedInVideoOrder(t *testing.T) {
	info := ytdlp.TrackInfo{Title: "Video", Chapters: []ytdlp.Chapter{{Title: "A", StartTime: 0, EndTime: 60}, {Title: "B", StartTime: 60, EndTime: 90}, {Title: "C", StartTime: 90, EndTime: 200}}}
	tracks := resolvedYouTubeTracks(info, ytdlp.BuildResolvedTrack(info, "youtube"))
	for i, track := range tracks {
		number, total, disc := track.Metadata.TrackNumber, track.Metadata.TotalTracks, track.Metadata.DiscNumber
		if number == nil || *number != i+1 || total == nil || *total != 3 || disc == nil || *disc != 1 {
			t.Fatalf("%s: number %v of %v on disc %v, want %d of 3 on disc 1", track.Title, number, total, disc, i+1)
		}
	}
	// Each track holds its own number, not a pointer shared with the others.
	if *tracks[0].Metadata.TrackNumber == *tracks[2].Metadata.TrackNumber {
		t.Fatal("chapters share one track number")
	}
}
