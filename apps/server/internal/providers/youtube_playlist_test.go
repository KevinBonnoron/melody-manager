package providers

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

func TestChannelAvatarIsLookedUpOncePerChannel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		release := make(chan struct{})
		avatars := newChannelAvatars(func(_ context.Context, channelURL string) string {
			calls.Add(1)
			<-release
			return channelURL + "/avatar.jpg"
		})

		const workers = 8
		var done sync.WaitGroup
		got := make([]string, workers)
		for i := range workers {
			done.Go(func() {
				got[i] = avatars.of(context.Background(), "https://youtube.com/@one")
			})
		}
		synctest.Wait()
		close(release)
		done.Wait()

		if n := calls.Load(); n != 1 {
			t.Fatalf("%d lookups for one channel, want 1", n)
		}
		for _, avatar := range got {
			if avatar != "https://youtube.com/@one/avatar.jpg" {
				t.Fatalf("avatars = %v, want every worker to get the one lookup's answer", got)
			}
		}
		if avatars.of(context.Background(), "https://youtube.com/@two"); calls.Load() != 2 {
			t.Fatalf("another channel was not looked up: %d lookups", calls.Load())
		}
	})
}

func TestYouTubeLinkNamesTheListOrTheVideo(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		list     string
		listOnly bool
	}{
		{"https://www.youtube.com/playlist?list=PLabc", "PLabc", true},
		{"https://music.youtube.com/playlist?list=OLAK5uy_abc", "OLAK5uy_abc", true},
		{"https://www.youtube.com/watch?list=PLabc", "PLabc", true},
		{"https://www.youtube.com/watch?v=vid&list=PLabc", "PLabc", false},
		{"https://youtu.be/vid?list=PLabc", "PLabc", false},
		{"https://www.youtube.com/watch?v=vid", "", false},
		{"https://www.youtube.com/playlist", "", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			got := parseYouTubeLink(tc.raw)
			if got.list != tc.list || got.listOnly != tc.listOnly {
				t.Fatalf("got list %q listOnly %v, want %q %v", got.list, got.listOnly, tc.list, tc.listOnly)
			}
		})
	}
}

func TestYouTubePlaylistOriginIsTheListWhicheverLinkWasUsed(t *testing.T) {
	const want = "https://www.youtube.com/playlist?list=PLabc"
	for _, raw := range []string{
		"https://www.youtube.com/playlist?list=PLabc",
		"https://www.youtube.com/watch?v=one&list=PLabc",
		"https://www.youtube.com/watch?v=two&list=PLabc&index=2",
		"https://music.youtube.com/playlist?list=PLabc",
		"https://youtu.be/one?list=PLabc",
	} {
		if got := (YouTube{}).PlaylistOrigin(raw); got != want {
			t.Errorf("PlaylistOrigin(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, raw := range []string{"https://www.youtube.com/watch?v=one", "https://www.youtube.com/watch?v=one&list=RDone"} {
		if got := (YouTube{}).PlaylistOrigin(raw); got != raw {
			t.Errorf("PlaylistOrigin(%q) = %q, want the link itself", raw, got)
		}
	}
}

func TestYouTubeMixIsRefusedButAlbumListsAreNot(t *testing.T) {
	for list, mix := range map[string]bool{
		"RDvid":              true,
		"RDMMvid":            true,
		"RDCLAK5uy_abc":      false,
		"PLRBp0Fe2Gpgka059W": false,
		"OLAK5uy_abc":        false,
	} {
		if got := isYouTubeMix(list); got != mix {
			t.Errorf("isYouTubeMix(%q) = %v, want %v", list, got, mix)
		}
	}
	_, _, err := YouTube{}.ResolvePlaylist(context.Background(), "https://www.youtube.com/watch?v=vid&list=RDvid", nil, true)
	if !errors.Is(err, ErrEndlessPlaylist) {
		t.Fatalf("a mix imported as a playlist: err = %v, want ErrEndlessPlaylist", err)
	}
}

func TestResolveEachSkipsWhatItCannotResolveAndKeepsTheOrder(t *testing.T) {
	entries := []ytdlp.TrackInfo{{ID: "a"}, {ID: "private"}, {ID: "b"}, {ID: "removed"}, {ID: "c"}}
	resolve := func(e ytdlp.TrackInfo) ([]domain.ResolvedTrack, error) {
		if e.ID == "private" || e.ID == "removed" {
			return nil, errors.New("unavailable")
		}
		return []domain.ResolvedTrack{{Title: e.ID}}, nil
	}

	tracks, skipped, err := resolveEach(context.Background(), entries, 3, resolve)
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 2 {
		t.Fatalf("skipped = %d, want 2", skipped)
	}
	var titles []string
	for _, track := range tracks {
		titles = append(titles, track.Title)
	}
	if len(titles) != 3 || titles[0] != "a" || titles[1] != "b" || titles[2] != "c" {
		t.Fatalf("tracks = %v, want [a b c] in playlist order", titles)
	}
}

func TestResolveEachFailsWhenNothingResolves(t *testing.T) {
	unavailable := errors.New("unavailable")
	_, skipped, err := resolveEach(context.Background(), []ytdlp.TrackInfo{{ID: "a"}, {ID: "b"}}, 2, func(ytdlp.TrackInfo) ([]domain.ResolvedTrack, error) {
		return nil, unavailable
	})
	if !errors.Is(err, unavailable) || skipped != 2 {
		t.Fatalf("err = %v skipped = %d, want the entries' failure and 2", err, skipped)
	}

	if _, _, err := resolveEach(context.Background(), nil, 2, nil); !errors.Is(err, ErrEmptyPlaylist) {
		t.Fatalf("an empty playlist: err = %v, want ErrEmptyPlaylist", err)
	}
}

func TestChaptersOfVideosInOneUploaderNamedAlbumAreNumberedTogether(t *testing.T) {
	chapters := []ytdlp.Chapter{{Title: "A", StartTime: 0, EndTime: 60}, {Title: "B", StartTime: 60, EndTime: 120}}
	for name, info := range map[string]ytdlp.TrackInfo{
		"uploader-named": {ID: "x", Title: "Video", Album: "Real Album", Artist: "Band", Chapters: chapters},
		"video-named":    {ID: "x", Title: "Video", Artist: "Band", Chapters: chapters},
	} {
		t.Run(name, func(t *testing.T) {
			tracks, _, err := resolveEach(context.Background(), []ytdlp.TrackInfo{{ID: "first"}, {ID: "second"}}, 1, func(ytdlp.TrackInfo) ([]domain.ResolvedTrack, error) {
				return resolvedYouTubeTracks(info, ytdlp.BuildResolvedTrack(info, "youtube")), nil
			})
			if err != nil {
				t.Fatal(err)
			}
			var numbers, totals []int
			for _, track := range tracks {
				numbers = append(numbers, *track.Metadata.TrackNumber)
				totals = append(totals, *track.Metadata.TotalTracks)
			}
			wantNumbers, wantTotals := []int{1, 2, 3, 4}, []int{4, 4, 4, 4}
			if name == "video-named" {
				wantNumbers, wantTotals = []int{1, 2, 1, 2}, []int{2, 2, 2, 2}
			}
			if !slices.Equal(numbers, wantNumbers) || !slices.Equal(totals, wantTotals) {
				t.Fatalf("numbers %v of %v, want %v of %v", numbers, totals, wantNumbers, wantTotals)
			}
		})
	}
}
