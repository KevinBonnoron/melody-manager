package covers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fakeServices(t *testing.T) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	saved, savedInterval := endpoints, mbInterval
	endpoints.MusicBrainz = srv.URL + "/mb"
	endpoints.CoverArt = srv.URL + "/caa"
	endpoints.Deezer = srv.URL + "/deezer"
	endpoints.Wikidata = srv.URL + "/wikidata"
	endpoints.Commons = srv.URL + "/commons"
	mbInterval = 0
	t.Cleanup(func() { endpoints, mbInterval = saved, savedInterval })
	return mux
}

func credit(name string) []map[string]any {
	return []map[string]any{{"name": name, "joinphrase": "", "artist": map[string]any{"name": name}}}
}

func TestNormalizeIgnoresCaseAccentsPunctuationAndQualifiers(t *testing.T) {
	same := [][2]string{
		{"Beyoncé", "beyonce"},
		{"Discovery (Deluxe Edition)", "DISCOVERY"},
		{"Abbey Road [Remastered]", "Abbey Road"},
		{"AC/DC", "ac dc"},
		{"Simon & Garfunkel", "Simon and Garfunkel"},
		{"  Spaced   Out ", "spaced out"},
	}
	for _, c := range same {
		if got := similarity(c[0], c[1]); got != 100 {
			t.Errorf("similarity(%q, %q) = %d, want 100", c[0], c[1], got)
		}
	}
	if got := normalizeName("(What's the Story) Morning Glory?"); got != "what s the story morning glory" {
		t.Errorf("a leading group must be kept, got %q", got)
	}
	if got := normalizeName("(Untitled)"); got != "untitled" {
		t.Errorf("a name that is only a group must be kept, got %q", got)
	}
}

func TestSimilarityKeepsNumberedVolumesApart(t *testing.T) {
	for _, c := range [][2]string{
		{"Greatest Hits (Vol. 1)", "Greatest Hits (Vol. 2)"},
		{"Greatest Hits [Volume 1]", "Greatest Hits [Volume 2]"},
		{"Soundtrack (Disc 1)", "Soundtrack (Disc 2)"},
		{"Soundtrack (Deluxe Edition) (Disc 1)", "Soundtrack (Disc 2)"},
		{"Soundtrack (Part 1)", "Soundtrack"},
	} {
		if got := similarity(c[0], c[1]); got >= AutoThreshold {
			t.Errorf("similarity(%q, %q) = %d, want below the auto threshold", c[0], c[1], got)
		}
	}
	for _, c := range [][2]string{
		{"Greatest Hits (Vol. 2) (Remastered)", "Greatest Hits (Vol. 2)"},
		{"Soundtrack (Deluxe Edition) (Disc 2)", "Soundtrack (Disc 2)"},
		{"Abbey Road (Remastered 2009)", "Abbey Road"},
	} {
		if got := similarity(c[0], c[1]); got != 100 {
			t.Errorf("similarity(%q, %q) = %d, want 100", c[0], c[1], got)
		}
	}
}

func TestSimilarityRejectsDifferentWorks(t *testing.T) {
	if got := similarity("Greatest Hits Volume 1", "Greatest Hits Volume 2"); got >= AutoThreshold {
		t.Errorf("different volumes scored %d, want below the auto threshold", got)
	}
	if got := similarity("Discovery", "Homework"); got >= minShown {
		t.Errorf("unrelated names scored %d, want below %d", got, minShown)
	}
	if got := similarity("Colour", "Color"); got >= 100 || got < 70 {
		t.Errorf("near spelling scored %d, want high but not exact", got)
	}
	if similarity("", "x") != 0 {
		t.Error("an empty name matches nothing")
	}
}

func albumRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/mb/release-group/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"release-groups": []map[string]any{
			{"id": "rg1", "score": 100, "title": "Discovery", "first-release-date": "2001-03-12", "artist-credit": credit("Daft Punk")},
			{"id": "rg2", "score": 85, "title": "Discovery (Deluxe Edition)", "artist-credit": credit("Daft Punk")},
			{"id": "rg3", "score": 70, "title": "Discovery Live", "artist-credit": credit("Daft Punk")},
		}})
	})
	mux.HandleFunc("/caa/release-group/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/caa/release-group/rg1/front-500", "/caa/release-group/rg1/front-1200", "/caa/release-group/rg2/front-500":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/deezer/search/album", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"data": []map[string]any{
			{"title": "Discovery", "cover_medium": "https://cdn.example/images/cover/aaa/250x250.jpg", "cover_xl": "https://cdn.example/images/cover/aaa/1000x1000.jpg", "artist": map[string]any{"name": "Daft Punk"}},
			{"title": "Discovery", "cover_medium": "https://cdn.example/images/cover//250x250.jpg", "cover_xl": "https://cdn.example/images/cover//1000x1000-000000-80-0-0.jpg", "artist": map[string]any{"name": "Daft Punk"}},
			{"title": "Alive 2007", "cover_xl": "https://cdn.example/images/cover/bbb/1000x1000.jpg", "artist": map[string]any{"name": "Daft Punk"}},
		}})
	})
}

func TestAlbumCandidatesMergeSourcesAndDropWhatHasNoArtwork(t *testing.T) {
	mux := fakeServices(t)
	albumRoutes(mux)

	got := AlbumCandidates(t.Context(), "Discovery", "Daft Punk")

	type brief struct {
		source string
		score  int
	}
	var order []brief
	for _, c := range got {
		order = append(order, brief{c.Source, c.Score})
	}
	want := []brief{{SourceCoverArt, 100}, {SourceDeezer, 100}, {SourceCoverArt, 85}}
	if len(order) != len(want) {
		t.Fatalf("candidates = %+v, want %d (release without art, placeholder and unrelated title dropped)", got, len(want))
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %+v, want %+v", order, want)
		}
	}

	full := got[0]
	if !strings.HasSuffix(full.URL, "/caa/release-group/rg1/front-1200") || !strings.HasSuffix(full.ThumbURL, "/caa/release-group/rg1/front-500") {
		t.Errorf("cover art urls = %q / %q", full.URL, full.ThumbURL)
	}
	if full.Title != "Discovery" || full.Subtitle != "Daft Punk · 2001" {
		t.Errorf("title/subtitle = %q / %q", full.Title, full.Subtitle)
	}
	if got[2].URL != got[2].ThumbURL {
		t.Errorf("a release without a 1200px image falls back to the 500px one, got %q", got[2].URL)
	}

	deezer := got[1]
	if deezer.URL != "https://cdn.example/images/cover/aaa/1000x1000.jpg" || deezer.ThumbURL != "https://cdn.example/images/cover/aaa/250x250.jpg" {
		t.Errorf("deezer urls = %q / %q", deezer.URL, deezer.ThumbURL)
	}
	if deezer.Width != 1000 || deezer.Height != 1000 {
		t.Errorf("deezer size = %dx%d", deezer.Width, deezer.Height)
	}
}

func TestBestAlbumNeedsAConfidentMatch(t *testing.T) {
	mux := fakeServices(t)
	albumRoutes(mux)

	best, ok, err := BestAlbum(t.Context(), "Discovery", "Daft Punk")
	if !ok || err != nil || best.Source != SourceCoverArt || best.Score != 100 {
		t.Fatalf("best = %+v, %v, %v; want the Cover Art Archive hit", best, ok, err)
	}

	if _, ok, err := BestAlbum(t.Context(), "Discovery 2", "Daft Punk"); ok || err != nil {
		t.Errorf("a different numbered release must not be auto-applied (ok=%v, err=%v)", ok, err)
	}
}

func TestBestAlbumReportsAFailingSourceApartFromNoMatch(t *testing.T) {
	mux := fakeServices(t)
	mux.HandleFunc("/mb/release-group/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/deezer/search/album", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"data": []map[string]any{
			{"title": "Discovery", "cover_xl": "https://cdn.example/images/cover/aaa/1000x1000.jpg", "artist": map[string]any{"name": "Daft Punk"}},
		}})
	})

	if _, ok, err := BestAlbum(t.Context(), "Homework", "Daft Punk"); ok || err == nil {
		t.Errorf("a failed source with no match elsewhere: ok=%v, err=%v; want a reported failure", ok, err)
	}
	best, ok, err := BestAlbum(t.Context(), "Discovery", "Daft Punk")
	if !ok || best.Source != SourceDeezer || err == nil {
		t.Errorf("best = %+v, %v, %v; want the Deezer match kept alongside the failure", best, ok, err)
	}
}

func probeRoutes(mux *http.ServeMux, caa func(path string) int) {
	mux.HandleFunc("/mb/release-group/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"release-groups": []map[string]any{
			{"id": "rg1", "score": 100, "title": "Discovery", "artist-credit": credit("Daft Punk")},
		}})
	})
	mux.HandleFunc("/caa/release-group/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(caa(r.URL.Path))
	})
	mux.HandleFunc("/deezer/search/album", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"data": []map[string]any{}})
	})
}

func TestAFailedFullSizeProbeKeepsTheConfirmedThumbnailAndReportsTheFailure(t *testing.T) {
	mux := fakeServices(t)
	probeRoutes(mux, func(path string) int {
		if strings.HasSuffix(path, "front-500") {
			return http.StatusOK
		}
		return http.StatusServiceUnavailable
	})

	best, ok, err := BestAlbum(t.Context(), "Discovery", "Daft Punk")
	if !ok || err == nil || best.URL != best.ThumbURL || !strings.HasSuffix(best.URL, "/caa/release-group/rg1/front-500") {
		t.Fatalf("best = %+v, %v, %v; want the 500px image kept alongside the failed probe", best, ok, err)
	}
}

func TestAFailedCoverProbeIsNotAMissingCover(t *testing.T) {
	for name, status := range map[string]int{"missing": http.StatusNotFound, "failing": http.StatusServiceUnavailable} {
		t.Run(name, func(t *testing.T) {
			mux := fakeServices(t)
			probeRoutes(mux, func(string) int { return status })

			_, ok, err := BestAlbum(t.Context(), "Discovery", "Daft Punk")
			if ok || (err != nil) != (status == http.StatusServiceUnavailable) {
				t.Fatalf("ok = %v, err = %v; want a miss, reported as a failure only when the probe failed", ok, err)
			}
		})
	}
}

func TestAnArtistImageIsKeptWhenAnotherLookupFails(t *testing.T) {
	mux := fakeServices(t)
	mux.HandleFunc("/deezer/search/artist", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"data": []map[string]any{}})
	})
	mux.HandleFunc("/mb/artist/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mb/artist/":
			writeJSON(w, map[string]any{"artists": []map[string]any{
				{"id": "mb1", "name": "Daft Punk", "score": 100},
				{"id": "mb2", "name": "Daft Punk", "score": 95},
			}})
		case "/mb/artist/mb1":
			writeJSON(w, map[string]any{"relations": []map[string]any{
				{"type": "wikidata", "url": map[string]any{"resource": "https://www.wikidata.org/wiki/Q1"}},
			}})
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
		}
	})
	mux.HandleFunc("/wikidata/wiki/Special:EntityData/Q1.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"entities": map[string]any{"Q1": map[string]any{"claims": map[string]any{
			"P18": []map[string]any{{"rank": "normal", "mainsnak": map[string]any{"datavalue": map[string]any{"value": "Daft Punk.jpg"}}}},
		}}}})
	})

	best, ok, err := BestArtist(t.Context(), "Daft Punk")
	if !ok || err == nil || best.Source != SourceWikimedia {
		t.Fatalf("best = %+v, %v, %v; want the Wikimedia image kept alongside the failed lookup", best, ok, err)
	}
}

func TestDeezerErrorInsideA200ResponseIsAnError(t *testing.T) {
	mux := fakeServices(t)
	searches := 0
	mux.HandleFunc("/deezer/search/", func(w http.ResponseWriter, r *http.Request) {
		searches++
		writeJSON(w, map[string]any{"error": map[string]any{"type": "Exception", "message": "Quota limit exceeded", "code": 4}})
	})

	if _, err := (deezer{}).Album(t.Context(), "Discovery", "Daft Punk"); err == nil || !strings.Contains(err.Error(), "Quota limit exceeded") {
		t.Errorf("album error = %v, want the quota failure", err)
	}
	if searches != 1 {
		t.Errorf("%d searches, want the failure to stop the fallback request", searches)
	}
	if _, err := (deezer{}).Artist(t.Context(), "Daft Punk"); err == nil {
		t.Error("artist search swallowed the error")
	}
}

func TestAlbumCandidatesSurviveAFailingAndAGarbledSource(t *testing.T) {
	mux := fakeServices(t)
	mux.HandleFunc("/mb/release-group/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/deezer/search/album", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data": "not a list"}`))
	})
	if got := AlbumCandidates(t.Context(), "Discovery", "Daft Punk"); len(got) != 0 {
		t.Fatalf("candidates = %+v, want none", got)
	}

	mux.HandleFunc("/mb/artist/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[1, 2`))
	})
	if got := ArtistCandidates(t.Context(), "Daft Punk"); len(got) != 0 {
		t.Fatalf("artist candidates = %+v, want none", got)
	}
}

func TestAlbumCandidatesNeedBothNames(t *testing.T) {
	if got := AlbumCandidates(t.Context(), "", "Daft Punk"); got != nil {
		t.Errorf("no album name: %+v", got)
	}
	if got := AlbumCandidates(t.Context(), "Discovery", ""); got != nil {
		t.Errorf("no artist name: %+v", got)
	}
	if got := ArtistCandidates(t.Context(), ""); got != nil {
		t.Errorf("no artist name: %+v", got)
	}
}

func TestArtistCandidatesFromDeezerAndWikimedia(t *testing.T) {
	mux := fakeServices(t)
	mux.HandleFunc("/deezer/search/artist", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"data": []map[string]any{
			{"name": "Daft Punk", "picture_medium": "https://cdn.example/images/artist/abc/250x250-000000-80-0-0.jpg", "picture_xl": "https://cdn.example/images/artist/abc/1000x1000-000000-80-0-0.jpg"},
			{"name": "Daft Punk", "picture_medium": "https://cdn.example/images/artist//250x250-000000-80-0-0.jpg", "picture_xl": "https://cdn.example/images/artist//1000x1000-000000-80-0-0.jpg"},
		}})
	})
	mux.HandleFunc("/mb/artist/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mb/artist/":
			writeJSON(w, map[string]any{"artists": []map[string]any{
				{"id": "mb1", "name": "Daft Punk", "score": 100, "disambiguation": "French duo"},
				{"id": "mb2", "name": "Daft Punk Tribute", "score": 60},
			}})
		case "/mb/artist/mb1":
			if r.URL.Query().Get("inc") != "url-rels" {
				t.Errorf("artist lookup query = %q", r.URL.RawQuery)
			}
			writeJSON(w, map[string]any{"relations": []map[string]any{
				{"type": "official homepage", "url": map[string]any{"resource": "https://daftpunk.com"}},
				{"type": "wikidata", "url": map[string]any{"resource": "https://www.wikidata.org/wiki/Q1"}},
			}})
		case "/mb/artist/mb2":
			writeJSON(w, map[string]any{"relations": []map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/wikidata/wiki/Special:EntityData/Q1.json", func(w http.ResponseWriter, r *http.Request) {
		claim := func(rank, file string) map[string]any {
			return map[string]any{"rank": rank, "mainsnak": map[string]any{"datavalue": map[string]any{"value": file}}}
		}
		writeJSON(w, map[string]any{"entities": map[string]any{"Q1": map[string]any{"claims": map[string]any{
			"P18": []map[string]any{claim("deprecated", "Old.jpg"), claim("normal", "Daft Punk in 2013.jpg")},
			"P31": []map[string]any{{"mainsnak": map[string]any{"datavalue": map[string]any{"value": map[string]any{"id": "Q5"}}}}},
		}}}})
	})

	got := ArtistCandidates(t.Context(), "Daft Punk")
	if len(got) != 2 {
		t.Fatalf("candidates = %+v, want the Deezer picture and the Wikimedia image only", got)
	}
	if got[0].Source != SourceDeezer || got[0].URL != "https://cdn.example/images/artist/abc/1000x1000-000000-80-0-0.jpg" {
		t.Errorf("first = %+v", got[0])
	}
	wiki := got[1]
	if wiki.Source != SourceWikimedia || wiki.Score != 100 || wiki.Title != "Daft Punk" || wiki.Subtitle != "French duo" {
		t.Errorf("wikimedia = %+v", wiki)
	}
	if !strings.HasSuffix(wiki.URL, "/commons/wiki/Special:FilePath/Daft%20Punk%20in%202013.jpg?width=1000") ||
		!strings.HasSuffix(wiki.ThumbURL, "/commons/wiki/Special:FilePath/Daft%20Punk%20in%202013.jpg?width=300") {
		t.Errorf("wikimedia urls = %q / %q", wiki.URL, wiki.ThumbURL)
	}

	if best, ok, err := BestArtist(t.Context(), "Daft Punk"); !ok || err != nil || best.Source != SourceDeezer {
		t.Errorf("best = %+v, %v, %v", best, ok, err)
	}
	if _, ok, err := BestArtist(t.Context(), "Daft Funk"); ok || err != nil {
		t.Errorf("a near miss on the name must not be auto-applied (ok=%v, err=%v)", ok, err)
	}
}

func TestMergeDropsDuplicatesWeakHitsAndKeepsSourceOrderOnTies(t *testing.T) {
	got := merge([][]Candidate{
		{{Source: SourceCoverArt, URL: "a", Score: 90}, {Source: SourceCoverArt, URL: "weak", Score: minShown - 1}},
		{{Source: SourceDeezer, URL: "a", Score: 95}, {Source: SourceDeezer, URL: "b", Score: 90}, {Source: SourceDeezer, URL: ""}},
	})
	if len(got) != 2 || got[0].URL != "a" || got[0].Source != SourceCoverArt || got[1].URL != "b" {
		t.Fatalf("merged = %+v", got)
	}
}

func TestMusicBrainzRequestsWaitTheirTurn(t *testing.T) {
	mux := fakeServices(t)
	mbInterval = 80 * time.Millisecond
	mux.HandleFunc("/mb/artist/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"artists": []any{}})
	})

	start := time.Now()
	for range 3 {
		if _, err := searchMBArtists(t.Context(), "x", 1); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < 2*mbInterval {
		t.Errorf("3 requests took %v, want at least %v", elapsed, 2*mbInterval)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := searchMBArtists(ctx, "x", 1); err == nil {
		t.Error("a cancelled context must stop the wait")
	}
}

func allowPrivateHosts(t *testing.T) {
	t.Helper()
	AllowPrivateHosts = true
	t.Cleanup(func() { AllowPrivateHosts = false })
}

func TestDownloadReturnsAnImageAndRejectsEverythingElse(t *testing.T) {
	allowPrivateHosts(t)
	image := pngBytes(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != userAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write(image)
	})
	mux.HandleFunc("/mislabelled", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(image)
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("<html><body>not here</body></html>"))
	})
	mux.HandleFunc("/svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	f, err := Download(t.Context(), srv.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.OriginalName, ".png") || f.Size != int64(len(image)) {
		t.Errorf("file = %q (%d bytes)", f.OriginalName, f.Size)
	}
	if _, err := Download(t.Context(), srv.URL+"/mislabelled"); err != nil {
		t.Errorf("the bytes decide, not the header: %v", err)
	}
	if f, err := Download(t.Context(), srv.URL+"/svg"); err != nil || !strings.HasSuffix(f.OriginalName, ".svg") {
		t.Errorf("svg: %v", err)
	}

	for _, path := range []string{"/html", "/missing"} {
		if _, err := Download(t.Context(), srv.URL+path); err == nil {
			t.Errorf("%s: want an error", path)
		}
	}
	for _, bad := range []string{"", "ftp://x/y.png", "/relative.png", "javascript:alert(1)"} {
		if _, err := Download(t.Context(), bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestDownloadRefusesNonPublicDestinations(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(pngBytes(t))
	}))
	defer srv.Close()

	if _, err := Download(t.Context(), srv.URL); !errors.Is(err, ErrUnusable) {
		t.Fatalf("got %v, want a loopback server refused as unusable", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the loopback server was asked")
	}
}

func TestDownloadChecksEveryRedirect(t *testing.T) {
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write(pngBytes(t))
	}))
	defer target.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer front.Close()

	was := dialGuard
	t.Cleanup(func() { dialGuard = was })
	frontAddress := strings.TrimPrefix(front.URL, "http://")
	dialGuard = func(network, address string, c syscall.RawConn) error {
		if address == frontAddress {
			return nil
		}
		return publicOnly(network, address, c)
	}

	if _, err := Download(t.Context(), front.URL); !errors.Is(err, ErrUnusable) {
		t.Fatalf("got %v, want the redirect to a loopback server refused", err)
	}
	if hits.Load() != 0 {
		t.Fatal("the redirect target was asked")
	}
}

func TestDownloadsAreNotSentThroughAProxy(t *testing.T) {
	if guardedTransport().Proxy != nil {
		t.Fatal("a proxy would be the only address the dial guard sees")
	}
}

func TestPublicOnlyAnswersPerAddress(t *testing.T) {
	for address, public := range map[string]bool{
		"93.184.216.34:443":       true,
		"[2606:2800:220:1::1]:80": true,
		"127.0.0.1:80":            false,
		"[::1]:80":                false,
		"10.0.0.5:80":             false,
		"172.16.3.4:80":           false,
		"192.168.1.1:80":          false,
		"169.254.169.254:80":      false,
		"[fe80::1]:80":            false,
		"[fd00::1]:80":            false,
		"100.64.0.1:80":           false,
		"0.0.0.0:80":              false,
		"[::ffff:127.0.0.1]:80":   false,
		"224.0.0.1:80":            false,
	} {
		if err := publicOnly("tcp", address, nil); (err == nil) != public {
			t.Errorf("%s: err = %v, want public = %v", address, err, public)
		}
	}
}
