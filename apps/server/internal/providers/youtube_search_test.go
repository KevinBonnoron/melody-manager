package providers

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/KevinBonnoron/melody-manager/api/internal/domain"
	"github.com/KevinBonnoron/melody-manager/api/internal/ytdlp"
)

func TestYouTubeTrackSearchSkipsChannelsAndPlaylists(t *testing.T) {
	const results = `[
		{"ie_key":"YoutubeTab","webpage_url":"https://www.youtube.com/channel/UC2ne9XqtBWKJKLfIAKtmjAg"},
		{"ie_key":"Youtube","webpage_url":"https://www.youtube.com/watch?v=fixture0001","title":"Morning","duration":123},
		{"ie_key":"YoutubeTab","webpage_url":"https://www.youtube.com/@artist"},
		{"ie_key":"YoutubeTab","webpage_url":"https://www.youtube.com/playlist?list=PLabc"},
		{"ie_key":"Youtube","webpage_url":"https://www.youtube.com/shorts/fixture0002","title":"Night"}
	]`
	var entries []ytdlp.TrackInfo
	if err := json.Unmarshal([]byte(results), &entries); err != nil {
		t.Fatal(err)
	}
	got := mapSearchResults(entries, "youtube")
	want := []domain.SearchResult{
		{Type: domain.ResultTrack, Source: "youtube", Title: "Morning", Origin: "https://www.youtube.com/watch?v=fixture0001", Duration: 123},
		{Type: domain.ResultTrack, Source: "youtube", Title: "Night", Origin: "https://www.youtube.com/shorts/fixture0002"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("search results = %+v, want %+v", got, want)
	}
}

func TestSoundCloudTrackSearchKeepsItsOwnExtractor(t *testing.T) {
	const origin = "https://soundcloud.com/artist/track"
	got := mapSearchResults([]ytdlp.TrackInfo{{IEKey: "Soundcloud", WebpageURL: origin}}, "soundcloud")
	if len(got) != 1 || got[0].Origin != origin || got[0].Source != "soundcloud" {
		t.Errorf("unexpected SoundCloud results: %+v", got)
	}
}
