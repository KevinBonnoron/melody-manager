package services

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/KevinBonnoron/melody-manager/api/internal/covers"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
)

type artworkFixture struct {
	t      *testing.T
	app    core.App
	artist *core.Record
	png    []byte
	server *httptest.Server
}

func allowLocalArtwork(t *testing.T) {
	t.Helper()
	covers.AllowPrivateHosts = true
	t.Cleanup(func() { covers.AllowPrivateHosts = false })
}

func newArtworkFixture(t *testing.T) *artworkFixture {
	t.Helper()
	allowLocalArtwork(t)
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir()})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.ResetBootstrapState() })

	artists := core.NewBaseCollection("artists")
	artists.Fields.Add(
		&core.TextField{Name: "name", Required: true},
		&core.FileField{Name: "cover", MaxSelect: 1},
		&core.DateField{Name: "artworkMissedAt"},
	)
	albums := core.NewBaseCollection("albums")
	albums.Fields.Add(
		&core.TextField{Name: "name", Required: true},
		&core.FileField{Name: "cover", MaxSelect: 1},
		&core.DateField{Name: "artworkMissedAt"},
	)
	for _, c := range []*core.Collection{artists, albums} {
		if err := app.Save(c); err != nil {
			t.Fatal(err)
		}
	}
	albums.Fields.Add(&core.RelationField{Name: "artists", CollectionId: artists.Id, MaxSelect: 10})
	if err := app.Save(albums); err != nil {
		t.Fatal(err)
	}

	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	f := &artworkFixture{t: t, app: app, png: img.Bytes()}

	mux := http.NewServeMux()
	mux.HandleFunc("/cover.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(f.png)
	})
	mux.HandleFunc("/page.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>sorry</html>"))
	})
	mux.HandleFunc("/unavailable.png", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)

	f.artist = f.newArtist("Main Artist")
	return f
}

func (f *artworkFixture) save(r *core.Record) *core.Record {
	f.t.Helper()
	if err := f.app.Save(r); err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *artworkFixture) newArtist(name string) *core.Record {
	c, _ := f.app.FindCollectionByNameOrId("artists")
	r := core.NewRecord(c)
	r.Set("name", name)
	return f.save(r)
}

func (f *artworkFixture) newAlbum(name string) *core.Record {
	c, _ := f.app.FindCollectionByNameOrId("albums")
	r := core.NewRecord(c)
	r.Set("name", name)
	r.Set("artists", []string{f.artist.Id})
	return f.save(r)
}

func (f *artworkFixture) missed(r *core.Record, ago time.Duration) {
	f.t.Helper()
	r.Set("artworkMissedAt", time.Now().Add(-ago))
	f.save(r)
}

func (f *artworkFixture) withCover(r *core.Record) *core.Record {
	f.t.Helper()
	file, err := filesystem.NewFileFromBytes(f.png, "cover.png")
	if err != nil {
		f.t.Fatal(err)
	}
	r.Set("cover", file)
	return f.save(r)
}

func (f *artworkFixture) reload(r *core.Record) *core.Record {
	f.t.Helper()
	fresh, err := f.app.FindRecordById(r.Collection().Name, r.Id)
	if err != nil {
		f.t.Fatal(err)
	}
	return fresh
}

type searches struct {
	mu      sync.Mutex
	albums  []string
	artists []string
}

func (f *artworkFixture) stubSearch(t *testing.T, albumHits, artistHits []string, imageURL string) *searches {
	t.Helper()
	asked := &searches{}
	savedAlbum, savedArtist := bestAlbumArtwork, bestArtistArtwork
	t.Cleanup(func() { bestAlbumArtwork, bestArtistArtwork = savedAlbum, savedArtist })
	bestAlbumArtwork = func(_ context.Context, album, _ string) (covers.Candidate, bool, error) {
		asked.mu.Lock()
		defer asked.mu.Unlock()
		asked.albums = append(asked.albums, album)
		return covers.Candidate{URL: imageURL, Score: 100}, slices.Contains(albumHits, album), nil
	}
	bestArtistArtwork = func(_ context.Context, artist string) (covers.Candidate, bool, error) {
		asked.mu.Lock()
		defer asked.mu.Unlock()
		asked.artists = append(asked.artists, artist)
		return covers.Candidate{URL: imageURL, Score: 100}, slices.Contains(artistHits, artist), nil
	}
	return asked
}

func runMissing(t *testing.T, ctx context.Context, app core.App, albumIDs, artistIDs []string) tasks.Task {
	t.Helper()
	svc := tasks.New()
	task := svc.Create(ArtworkTaskType, "")
	FetchMissingArtwork(ctx, app, svc, task.ID, albumIDs, artistIDs)
	for _, got := range svc.List() {
		if got.ID == task.ID {
			return got
		}
	}
	t.Fatal("task vanished")
	return tasks.Task{}
}

func sorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func TestLibraryWideRunSkipsRecentMissesAndClearsOldOnes(t *testing.T) {
	f := newArtworkFixture(t)
	fresh := f.newAlbum("Fresh")
	recent := f.newAlbum("Recent Miss")
	f.missed(recent, 24*time.Hour)
	stale := f.newAlbum("Stale Miss")
	f.missed(stale, 8*24*time.Hour)
	f.withCover(f.newAlbum("Has Cover"))
	other := f.newArtist("Recently Missed Artist")
	f.missed(other, time.Hour)
	f.withCover(f.newArtist("Pictured Artist"))

	asked := f.stubSearch(t, []string{"Fresh", "Stale Miss"}, []string{"Main Artist"}, f.server.URL+"/cover.png")
	task := runMissing(t, t.Context(), f.app, nil, nil)

	if got, want := sorted(asked.albums), []string{"Fresh", "Stale Miss"}; !slices.Equal(got, want) {
		t.Errorf("albums searched = %v, want %v", got, want)
	}
	if got, want := asked.artists, []string{"Main Artist"}; !slices.Equal(got, want) {
		t.Errorf("artists searched = %v, want %v", got, want)
	}
	if task.Status != tasks.Completed || task.Progress != 100 || task.Count != 3 || task.Skipped != 0 {
		t.Errorf("task = %+v, want completed with 3 covers applied", task)
	}

	for _, rec := range []*core.Record{fresh, stale, f.artist} {
		got := f.reload(rec)
		if got.GetString("cover") == "" {
			t.Errorf("%s has no cover", got.GetString("name"))
		}
		if !got.GetDateTime("artworkMissedAt").IsZero() {
			t.Errorf("%s keeps its miss mark after a success", got.GetString("name"))
		}
	}
	if f.reload(recent).GetString("cover") != "" || f.reload(other).GetString("cover") != "" {
		t.Error("records that missed recently must be left alone")
	}
}

func TestExplicitIdsRetryRecentMissesAndRecordNewOnes(t *testing.T) {
	f := newArtworkFixture(t)
	retried := f.newAlbum("Retried")
	f.missed(retried, 2*time.Hour)
	untouched := f.newAlbum("Untouched")
	covered := f.withCover(f.newAlbum("Covered"))

	asked := f.stubSearch(t, nil, nil, f.server.URL+"/cover.png")
	task := runMissing(t, t.Context(), f.app, []string{retried.Id, covered.Id}, nil)

	if got, want := asked.albums, []string{"Retried"}; !slices.Equal(got, want) {
		t.Errorf("albums searched = %v, want %v (covered albums are not processed)", got, want)
	}
	if len(asked.artists) != 0 {
		t.Errorf("artists searched = %v, want none: only albums were named", asked.artists)
	}
	if task.Status != tasks.Completed || task.Count != 0 || task.Skipped != 1 || task.Progress != 100 {
		t.Errorf("task = %+v, want completed with the one miss skipped", task)
	}

	got := f.reload(retried)
	if age := time.Since(got.GetDateTime("artworkMissedAt").Time()); age > time.Minute {
		t.Errorf("miss mark is %v old, want it refreshed by this run", age)
	}
	if !f.reload(untouched).GetDateTime("artworkMissedAt").IsZero() {
		t.Error("an album the run did not look at must not be marked")
	}
}

func TestMissOnLibraryRunIsRememberedNextRunSkipsIt(t *testing.T) {
	f := newArtworkFixture(t)
	album := f.newAlbum("Nobody Knows")

	f.stubSearch(t, nil, nil, f.server.URL+"/cover.png")
	first := runMissing(t, t.Context(), f.app, nil, nil)
	if first.Skipped != 2 || first.Count != 0 {
		t.Fatalf("first run = %+v, want the album and the artist skipped", first)
	}
	if f.reload(album).GetDateTime("artworkMissedAt").IsZero() || f.reload(f.artist).GetDateTime("artworkMissedAt").IsZero() {
		t.Fatal("misses were not recorded")
	}

	asked := f.stubSearch(t, nil, nil, f.server.URL+"/cover.png")
	second := runMissing(t, t.Context(), f.app, nil, nil)
	if len(asked.albums)+len(asked.artists) != 0 || second.Count != 0 || second.Skipped != 0 {
		t.Errorf("second run searched %v %v, task %+v; want nothing to do", asked.albums, asked.artists, second)
	}
}

func TestUndownloadableCandidateIsAMissNotASuccess(t *testing.T) {
	f := newArtworkFixture(t)
	album := f.newAlbum("Broken Link")

	f.stubSearch(t, []string{"Broken Link"}, nil, f.server.URL+"/page.html")
	task := runMissing(t, t.Context(), f.app, []string{album.Id}, nil)

	if task.Count != 0 || task.Skipped != 1 || task.Status != tasks.Completed {
		t.Errorf("task = %+v, want one skipped", task)
	}
	got := f.reload(album)
	if got.GetString("cover") != "" {
		t.Error("a cover was recorded from a page that is not an image")
	}
	if got.GetDateTime("artworkMissedAt").IsZero() {
		t.Error("the failed attempt was not remembered")
	}
}

func TestTransientDownloadFailureIsNotRememberedAsAMiss(t *testing.T) {
	f := newArtworkFixture(t)
	album := f.newAlbum("Image Server Down")

	f.stubSearch(t, []string{"Image Server Down"}, nil, f.server.URL+"/unavailable.png")
	task := runMissing(t, t.Context(), f.app, []string{album.Id}, nil)

	if task.Count != 0 || task.Skipped != 1 {
		t.Errorf("task = %+v, want one skipped", task)
	}
	if !f.reload(album).GetDateTime("artworkMissedAt").IsZero() {
		t.Error("a 503 from the image server was recorded as a miss")
	}
}

func TestFailedSearchIsNotRememberedAsAMiss(t *testing.T) {
	f := newArtworkFixture(t)
	album := f.newAlbum("Source Down")

	f.stubSearch(t, nil, nil, f.server.URL+"/cover.png")
	bestAlbumArtwork = func(context.Context, string, string) (covers.Candidate, bool, error) {
		return covers.Candidate{}, false, errors.New("deezer: 503")
	}
	task := runMissing(t, t.Context(), f.app, []string{album.Id}, nil)

	if task.Count != 0 || task.Skipped != 1 || task.Status != tasks.Completed {
		t.Errorf("task = %+v, want one skipped", task)
	}
	if !f.reload(album).GetDateTime("artworkMissedAt").IsZero() {
		t.Error("a search that failed must not be recorded as a miss")
	}
}

func TestCoverSaveKeepsConcurrentEdits(t *testing.T) {
	f := newArtworkFixture(t)
	stale := f.reload(f.newAlbum("Old Name"))

	edited := f.reload(stale)
	edited.Set("name", "Renamed")
	f.save(edited)

	if err := setCoverFromURL(t.Context(), f.app, stale, f.server.URL+"/cover.png"); err != nil {
		t.Fatal(err)
	}
	got := f.reload(stale)
	if got.GetString("name") != "Renamed" || got.GetString("cover") == "" {
		t.Errorf("name = %q, cover = %q", got.GetString("name"), got.GetString("cover"))
	}
}

func TestAutomaticArtworkDoesNotReplaceACoverSetMeanwhile(t *testing.T) {
	f := newArtworkFixture(t)
	stale := f.reload(f.newAlbum("Raced"))
	f.withCover(f.reload(stale))
	before := f.reload(stale).GetString("cover")

	applied, err := applyBest(t.Context(), f.app, stale, covers.Candidate{URL: f.server.URL + "/cover.png"}, true, nil)
	if err != nil || applied {
		t.Fatalf("applied = %v, err = %v; want the automatic write skipped", applied, err)
	}
	got := f.reload(stale)
	if got.GetString("cover") != before || !got.GetDateTime("artworkMissedAt").IsZero() {
		t.Errorf("cover = %q (was %q), missedAt = %v", got.GetString("cover"), before, got.GetDateTime("artworkMissedAt"))
	}

	if err := SetCoverFromURL(t.Context(), f.app, "albums", stale.Id, f.server.URL+"/cover.png"); err != nil {
		t.Fatal(err)
	}
	if f.reload(stale).GetString("cover") == before {
		t.Error("an explicit replacement must still succeed")
	}
}

func TestCancelledRunFails(t *testing.T) {
	f := newArtworkFixture(t)
	f.newAlbum("Anything")
	f.stubSearch(t, nil, nil, f.server.URL+"/cover.png")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	task := runMissing(t, ctx, f.app, nil, nil)
	if task.Status != tasks.Failed || task.Error == "" {
		t.Errorf("task = %+v, want failed with the reason", task)
	}
}

func TestSetCoverFromURLRejectsWhatIsNotAnImage(t *testing.T) {
	f := newArtworkFixture(t)
	album := f.withCover(f.newAlbum("Keeps Its Cover"))
	before := f.reload(album).GetString("cover")
	f.missed(album, time.Hour)

	for _, path := range []string{"/page.html", "/nothing-here"} {
		if err := SetCoverFromURL(t.Context(), f.app, "albums", album.Id, f.server.URL+path); err == nil {
			t.Errorf("%s: want an error", path)
		}
	}
	if err := setCoverFromURL(t.Context(), f.app, f.reload(album), f.server.URL+"/page.html"); err == nil {
		t.Error("setCoverFromURL swallowed a non-image response")
	}
	got := f.reload(album)
	if got.GetString("cover") != before {
		t.Errorf("cover changed to %q after failed downloads", got.GetString("cover"))
	}
	if got.GetDateTime("artworkMissedAt").IsZero() {
		t.Error("a failed download must not clear the miss mark")
	}
}

func TestSetCoverFromURLRefusesAPrivateHost(t *testing.T) {
	f := newArtworkFixture(t)
	covers.AllowPrivateHosts = false
	album := f.withCover(f.newAlbum("Keeps Its Cover"))
	before := f.reload(album).GetString("cover")

	if err := SetCoverFromURL(t.Context(), f.app, "albums", album.Id, f.server.URL+"/cover.png"); !errors.Is(err, covers.ErrUnusable) {
		t.Fatalf("got %v, want a loopback server refused as unusable", err)
	}
	if err := setCoverFromURL(t.Context(), f.app, f.reload(album), f.server.URL+"/cover.png"); !errors.Is(err, covers.ErrUnusable) {
		t.Fatalf("an import fetched from a loopback server: %v", err)
	}
	if f.reload(album).GetString("cover") != before {
		t.Fatal("a refused download changed the cover")
	}
}

func TestSetCoverFromURLReplacesAndClearsTheMissMark(t *testing.T) {
	f := newArtworkFixture(t)
	album := f.newAlbum("Needs One")
	f.missed(album, time.Hour)

	if err := SetCoverFromURL(t.Context(), f.app, "albums", album.Id, f.server.URL+"/cover.png"); err != nil {
		t.Fatal(err)
	}
	got := f.reload(album)
	if got.GetString("cover") == "" || !got.GetDateTime("artworkMissedAt").IsZero() {
		t.Errorf("cover = %q, missedAt = %v", got.GetString("cover"), got.GetDateTime("artworkMissedAt"))
	}
}

func TestSetCoverFromFileAndRemoveCover(t *testing.T) {
	f := newArtworkFixture(t)
	f.missed(f.artist, time.Hour)

	file, err := filesystem.NewFileFromBytes(f.png, "upload.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetCoverFromFile(f.app, "artists", f.artist.Id, file); err != nil {
		t.Fatal(err)
	}
	got := f.reload(f.artist)
	if got.GetString("cover") == "" || !got.GetDateTime("artworkMissedAt").IsZero() {
		t.Fatalf("cover = %q, missedAt = %v", got.GetString("cover"), got.GetDateTime("artworkMissedAt"))
	}

	if err := RemoveCover(f.app, "artists", f.artist.Id); err != nil {
		t.Fatal(err)
	}
	if f.reload(f.artist).GetString("cover") != "" {
		t.Error("the cover is still there after RemoveCover")
	}
}

func TestArtworkOperationsRejectUnknownTargets(t *testing.T) {
	f := newArtworkFixture(t)
	if err := RemoveCover(f.app, "tracks", "x"); !errors.Is(err, ErrArtworkCollection) {
		t.Errorf("collection error = %v", err)
	}
	if err := SetCoverFromURL(t.Context(), f.app, "albums", "nope", f.server.URL+"/cover.png"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("missing record error = %v", err)
	}
	if err := RemoveCover(f.app, "artists", "nope"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("missing record error = %v", err)
	}
}
