package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/covers"
)

func stubYouTube(t *testing.T, author string, sdOnly ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oembed" {
			video, _ := url.Parse(r.URL.Query().Get("url"))
			_ = json.NewEncoder(w).Encode(map[string]string{"author_name": author, "author_url": "https://www.youtube.com/@" + video.Query().Get("v")})
			return
		}
		for _, id := range sdOnly {
			if r.URL.Path == "/vi/"+id+"/maxresdefault.jpg" {
				http.NotFound(w, r)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	savedThumb, savedOEmbed, savedAvatar := youtubeThumbBase, youtubeOEmbed, channelAvatar
	t.Cleanup(func() { youtubeThumbBase, youtubeOEmbed, channelAvatar = savedThumb, savedOEmbed, savedAvatar })
	youtubeThumbBase = srv.URL + "/vi/"
	youtubeOEmbed = srv.URL + "/oembed"
	channelAvatar = func(_ context.Context, channelURL string) (string, error) { return channelURL + "/avatar.jpg", nil }
	return srv
}

func TestYoutubeVideoID(t *testing.T) {
	for raw, want := range map[string]string{
		"https://www.youtube.com/watch?v=abc123&t=10": "abc123",
		"https://youtu.be/abc123":                     "abc123",
		"https://music.youtube.com/watch?v=abc123":    "abc123",
		"https://www.youtube.com/shorts/abc123":       "abc123",
		"https://soundcloud.com/someone/track":        "",
		"file:///music/a.flac":                        "",
	} {
		if got := youtubeVideoID(raw); got != want {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}
}

func TestAnAlbumCutFromOneVideoIsSureOfItsThumbnail(t *testing.T) {
	f := newRegroupFixture(t)
	srv := stubYouTube(t, "Channel", "sd")
	hd := f.album("HD video")
	f.track(hd, "hd", nil)
	f.track(hd, "hd", nil)
	sd := f.album("SD video")
	f.track(sd, "sd", nil)

	found, err := albumOriginCandidates(t.Context(), f.app, hd)
	own, ok := sureOrigin(found)
	if err != nil || !ok || own.URL != srv.URL+"/vi/hd/maxresdefault.jpg" || own.Source != "youtube" {
		t.Fatalf("one HD video: %+v sure=%v err=%v", own, ok, err)
	}
	found, err = albumOriginCandidates(t.Context(), f.app, sd)
	own, ok = sureOrigin(found)
	if err != nil || !ok || own.URL != srv.URL+"/vi/sd/hqdefault.jpg" {
		t.Fatalf("an SD video falls back to hqdefault: %+v sure=%v err=%v", own, ok, err)
	}
}

func TestAnAlbumOfSeveralVideosOffersEachButAppliesNone(t *testing.T) {
	f := newRegroupFixture(t)
	stubYouTube(t, "Channel")
	album := f.album("Compilation")
	f.track(album, "one", nil)
	f.track(album, "two", nil)

	found, err := albumOriginCandidates(t.Context(), f.app, album)
	if err != nil || len(found) != 2 {
		t.Fatalf("got %d candidates (err %v), want one per video", len(found), err)
	}
	if _, ok := sureOrigin(found); ok {
		t.Fatal("several videos must not be applied unattended")
	}
}

func stubThumbnails(t *testing.T, status int, ids ...string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, id := range ids {
			if strings.HasPrefix(r.URL.Path, "/vi/"+id+"/") {
				w.WriteHeader(status)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	youtubeThumbBase = srv.URL + "/vi/"
}

func TestAnAlbumStaysAmbiguousWhenOnlyOneThumbnailIsReachable(t *testing.T) {
	f := newRegroupFixture(t)
	stubYouTube(t, "Channel")
	stubThumbnails(t, http.StatusNotFound, "gone")
	album := f.album("Compilation")
	f.track(album, "kept", nil)
	f.track(album, "gone", nil)

	found, err := albumOriginCandidates(t.Context(), f.app, album)
	if err != nil || len(found) != 1 {
		t.Fatalf("got %d candidates (err %v), want the reachable thumbnail only", len(found), err)
	}
	if _, ok := sureOrigin(found); ok {
		t.Fatal("an album of two videos was applied from one thumbnail")
	}
}

func TestAFailedThumbnailProbeIsAnErrorNotAMiss(t *testing.T) {
	f := newRegroupFixture(t)
	stubYouTube(t, "Channel")
	stubThumbnails(t, http.StatusServiceUnavailable, "down")
	album := f.album("Unreachable")
	f.track(album, "down", nil)

	if found, err := albumOriginCandidates(t.Context(), f.app, album); err == nil || len(found) != 0 {
		t.Fatalf("got %d candidates, err %v; want the failed probe reported", len(found), err)
	}

	stubThumbnails(t, http.StatusNotFound, "down")
	if _, err := albumOriginCandidates(t.Context(), f.app, album); err != nil {
		t.Fatalf("a thumbnail that does not exist is an answer, got %v", err)
	}
}

func TestFailedOriginProbeWithoutCatalogueMatchRecordsNoMiss(t *testing.T) {
	f := newRegroupFixture(t)
	stubYouTube(t, "Channel")
	stubThumbnails(t, http.StatusServiceUnavailable, "down")
	albums, _ := f.app.FindCollectionByNameOrId("albums")
	albums.Fields.Add(&core.FileField{Name: "cover", MaxSelect: 1}, &core.DateField{Name: "artworkMissedAt"})
	if err := f.app.Save(albums); err != nil {
		t.Fatal(err)
	}
	album := f.album("Unreachable")
	f.track(album, "down", nil)

	saved := bestAlbumArtwork
	t.Cleanup(func() { bestAlbumArtwork = saved })
	bestAlbumArtwork = func(context.Context, string, string) (covers.Candidate, bool, error) {
		return covers.Candidate{}, false, nil
	}
	if ok, err := autoAlbumArtwork(t.Context(), f.app, album); ok || err == nil {
		t.Fatalf("applied = %v, err = %v; want the failed probe reported", ok, err)
	}
	if !f.reload(album).GetDateTime("artworkMissedAt").IsZero() {
		t.Fatal("a failed origin probe was recorded as a miss")
	}

	stubThumbnails(t, http.StatusNotFound, "down")
	if ok, err := autoAlbumArtwork(t.Context(), f.app, album); ok || err != nil {
		t.Fatalf("applied = %v, err = %v; want a plain miss", ok, err)
	}
	if f.reload(album).GetDateTime("artworkMissedAt").IsZero() {
		t.Fatal("a genuine miss was not recorded")
	}
}

func TestAnArtistIsSureOfTheAvatarOfTheChannelNamedLikeIt(t *testing.T) {
	f := newRegroupFixture(t)
	f.track(f.album("Upload"), "vid", nil)

	stubYouTube(t, "channel ")
	found, err := artistOriginCandidates(t.Context(), f.app, f.artist)
	own, ok := sureOrigin(found)
	if err != nil || !ok || !strings.HasSuffix(own.URL, "/@vid/avatar.jpg") {
		t.Fatalf("matching channel: %+v sure=%v err=%v", own, ok, err)
	}

	stubYouTube(t, "Some Label")
	found, err = artistOriginCandidates(t.Context(), f.app, f.artist)
	if err != nil || len(found) != 1 {
		t.Fatalf("got %d candidates (err %v), want the label's channel offered", len(found), err)
	}
	if _, ok := sureOrigin(found); ok {
		t.Fatal("a channel named otherwise must not be applied unattended")
	}
}

func TestAnArtistWhoseAvatarLookupFailsReportsTheFailure(t *testing.T) {
	f := newRegroupFixture(t)
	f.track(f.album("Upload"), "vid", nil)
	stubYouTube(t, "Channel")

	channelAvatar = func(context.Context, string) (string, error) { return "", errors.New("yt-dlp failed") }
	if found, err := artistOriginCandidates(t.Context(), f.app, f.artist); err == nil || len(found) != 0 {
		t.Fatalf("got %d candidates, err %v; want the failed lookup reported", len(found), err)
	}

	channelAvatar = func(context.Context, string) (string, error) { return "", nil }
	if found, err := artistOriginCandidates(t.Context(), f.app, f.artist); err != nil || len(found) != 0 {
		t.Fatalf("got %d candidates, err %v; a channel without avatar is an answer", len(found), err)
	}
}

func TestAnArtistWithAnAvatarlessSecondChannelIsNotSure(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Uploads")
	f.track(album, "one", nil)
	f.track(album, "two", nil)
	stubYouTube(t, "Channel")
	channelAvatar = func(_ context.Context, channelURL string) (string, error) {
		if strings.HasSuffix(channelURL, "@two") {
			return "", nil
		}
		return channelURL + "/avatar.jpg", nil
	}

	found, err := artistOriginCandidates(t.Context(), f.app, f.artist)
	if err != nil || len(found) != 1 {
		t.Fatalf("got %d candidates (err %v), want the usable one offered", len(found), err)
	}
	if _, ok := sureOrigin(found); ok {
		t.Fatal("two channels were applied unattended")
	}
}

func TestChaptersOfOneVideoSpendOneChannelLookup(t *testing.T) {
	f := newRegroupFixture(t)
	stubYouTube(t, "Some Label")
	album := f.album("Chapters")
	for range maxOriginVideos {
		f.track(album, "chapters", nil)
	}
	f.track(album, "second", nil)

	found, err := artistOriginCandidates(t.Context(), f.app, f.artist)
	if err != nil || len(found) != 2 {
		t.Fatalf("got %d channels (err %v), want both videos' channels", len(found), err)
	}
}
