package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/KevinBonnoron/melody-manager/api/internal/ffmpeg"
	"github.com/KevinBonnoron/melody-manager/api/internal/tasks"
)

func TestDownloadAlbumFilesTracksWhereTheyAreAfterTheDownload(t *testing.T) {
	f := newRegroupFixture(t)
	from := f.album("From")
	to := f.album("To")
	moved := f.track(from, "Moved", map[string]any{"trackNumber": 1})
	gone := f.track(from, "Gone", nil)
	gone.Set("origin", moved.GetString("origin"))
	f.save(gone)

	var written []string
	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		fresh, err := f.app.FindRecordById("tracks", moved.Id)
		if err != nil {
			t.Fatal(err)
		}
		fresh.Set("album", to.Id)
		f.save(fresh)
		dead, err := f.app.FindRecordById("tracks", gone.Id)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.app.Delete(dead); err != nil {
			t.Fatal(err)
		}
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		written = append(written, out)
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	svc := tasks.New()
	task := svc.Create("download", "From")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, from.Id)

	want := filepath.Join(f.root, "Channel", AlbumDirectoryName(to), "01 - Moved.m4a")
	if len(written) != 1 || !exists(want) {
		t.Fatalf("%d segments written, want only one, filed at %s", len(written), want)
	}
	got := svc.List()
	if len(got) != 1 || got[0].Status != tasks.Completed || got[0].Error != "" {
		t.Fatalf("task = %+v, want completed without error", got)
	}
}

func TestDownloadAlbumRemovesItsTempAudioWhenAFolderCannotBeMade(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Blocked")
	f.track(album, "Song", nil)
	artistDir := filepath.Join(f.root, "Channel")
	if err := os.RemoveAll(artistDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artistDir, []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}

	var tmp string
	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp = filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
		t.Error("a segment was saved into a folder that could not be made")
		return nil
	}

	svc := tasks.New()
	task := svc.Create("download", "Blocked")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if got := svc.List(); len(got) != 1 || got[0].Status != tasks.Failed {
		t.Fatalf("task = %+v, want failed", got)
	}
	if tmp == "" || exists(tmp) {
		t.Fatalf("the downloaded audio %q was left behind", tmp)
	}
}

func TestATitleEditDuringTheEncodeNeitherWaitsForItNorLosesTheFile(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Old", nil)
	track.Set("availability", AvailabilityStream)
	f.save(track)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Old.m4a")); err != nil {
		t.Fatal(err)
	}

	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	var encodes int
	var lastTitle string
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, tags ...ffmpeg.Tag) error {
		encodes++
		if encodes == 1 {
			title := "New"
			edited := make(chan error, 1)
			go func() {
				_, _, err := editTracks(f, TrackEdit{Title: &title}, track)
				edited <- err
			}()
			select {
			case err := <-edited:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Error("a title edit waited for the segment encode")
			}
		}
		for _, tag := range tags {
			if tag.Name == "title" {
				lastTitle = tag.Value
			}
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if encodes != 2 || lastTitle != "New" {
		t.Fatalf("%d encodes, last tagged %q: the encode made before the edit was kept", encodes, lastTitle)
	}
	if !f.file("Album", "New") || f.file("Album", "Old") {
		t.Fatal("the downloaded file did not follow the new title")
	}
	if got := svc.List(); len(got) != 1 || got[0].Status != tasks.Completed || got[0].Error != "" {
		t.Fatalf("task = %+v, want completed without error", got)
	}
	if entries, _ := os.ReadDir(f.root); len(entries) != 1 || entries[0].Name() != "Channel" {
		t.Fatalf("the download root holds %v, want only the artist folder", entries)
	}
	if names := entryNames(t, filepath.Join(f.root, "Channel", "Album")); !slices.Equal(names, []string{"01 - New.m4a"}) {
		t.Fatalf("the album folder holds %v, want only the published file", names)
	}
}

func TestDownloadAlbumRefusesToTakeAnotherTracksPlaybackKey(t *testing.T) {
	f := newRegroupFixture(t)
	other := f.artistNamed("Other")
	mine, theirs := f.album("Live"), f.albumBy("Live", other)
	first, second := f.track(mine, "Song", nil), f.track(theirs, "Song", nil)
	for _, track := range []*core.Record{first, second} {
		track.Set("availability", AvailabilityStream)
		f.save(track)
	}
	if err := os.Remove(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}

	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
		t.Error("a segment was saved for a track whose playback key another track holds")
		return nil
	}

	svc := tasks.New()
	task := svc.Create("download", "Live")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, mine.Id)

	got := svc.List()
	if len(got) != 1 || got[0].Status != tasks.Failed || !strings.Contains(got[0].Error, "same file") {
		t.Fatalf("task = %+v, want a failure naming the shared file", got)
	}
	if f.reload(first).GetString("availability") != AvailabilityStream {
		t.Fatal("a refused publication marked the track as downloaded")
	}
}

func TestDownloadAlbumReplacesTheFileOfATrackWhoseNumberChanged(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", map[string]any{"trackNumber": 2})

	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	albumDir := filepath.Join(f.root, "Channel", "Album")
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		if filepath.Dir(out) != albumDir {
			t.Errorf("segment staged in %s, want the folder it is filed in", filepath.Dir(out))
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	entries, err := os.ReadDir(albumDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "02 - Song.m4a" {
		t.Fatalf("the album folder holds %v, want only 02 - Song.m4a", entries)
	}
}

func TestAFolderRenamedDuringTheEncodeLeavesNoStagedFileBehind(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)

	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	var encodes int
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		encodes++
		if err := os.WriteFile(out, []byte("segment"), 0o644); err != nil {
			return err
		}
		if encodes == 1 {
			name := "Renamed"
			if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
				t.Error(err)
			}
		}
		return nil
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if encodes != 2 {
		t.Fatalf("%d encodes, want the voided one repeated", encodes)
	}
	entries, err := os.ReadDir(filepath.Join(f.root, "Channel", "Renamed"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "01 - Song.m4a" {
		t.Fatalf("the renamed folder holds %v, want only 01 - Song.m4a", entries)
	}
	if exists(filepath.Join(f.root, "Channel", "Album")) {
		t.Fatal("the old folder is still there")
	}
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

func stubDownloads(t *testing.T) {
	t.Helper()
	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		return os.WriteFile(out, []byte("segment"), 0o644)
	}
}

func runDownload(t *testing.T, f *regroupFixture, album *core.Record) tasks.Task {
	t.Helper()
	svc := tasks.New()
	task := svc.Create("download", album.GetString("name"))
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)
	return svc.List()[0]
}

func TestDownloadAlbumKeepsTheSidecarOfAnEarlierNumber(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", map[string]any{"trackNumber": 2})
	albumDir := filepath.Join(f.root, "Channel", "Album")
	writeFile(t, filepath.Join(albumDir, "01 - Song.lrc"))
	stubDownloads(t)

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want completed without error", task)
	}
	if names := entryNames(t, albumDir); !slices.Equal(names, []string{"01 - Song.lrc", "02 - Song.m4a"}) {
		t.Fatalf("the album folder holds %v, want the lyrics kept and the audio renumbered", names)
	}
}

func TestDownloadAlbumLeavesAnEarlierFileItCannotAttributeToTheTrack(t *testing.T) {
	cases := map[string]func(t *testing.T, f *regroupFixture, track *core.Record){
		"never downloaded": func(_ *testing.T, f *regroupFixture, track *core.Record) {
			track.Set("availability", AvailabilityStream)
			f.save(track)
		},
		"a local track's file": func(t *testing.T, f *regroupFixture, _ *core.Record) {
			elsewhere := f.album("Elsewhere")
			rel, err := filepath.Rel(f.localRoot, filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a"))
			if err != nil {
				t.Fatal(err)
			}
			f.localTrack(elsewhere, "Song", rel)
		},
		"two audio files": func(t *testing.T, f *regroupFixture, _ *core.Record) {
			writeFile(t, filepath.Join(f.root, "Channel", "Album", "01 - Song.flac"))
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album := f.album("Album")
			track := f.track(album, "Song", map[string]any{"trackNumber": 2})
			arrange(t, f, track)
			before := entryNames(t, filepath.Join(f.root, "Channel", "Album"))
			stubDownloads(t)

			task := runDownload(t, f, album)
			if task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
				t.Fatalf("task = %+v, want the conflict reported", task)
			}
			if names := entryNames(t, filepath.Join(f.root, "Channel", "Album")); !slices.Equal(names, before) {
				t.Fatalf("the album folder holds %v, want it untouched: %v", names, before)
			}
		})
	}
}

func TestDownloadAlbumReportsAnEarlierFileItCannotRemove(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", map[string]any{"trackNumber": 2})
	stubDownloads(t)
	was := removeReplaced
	t.Cleanup(func() { removeReplaced = was })
	removeReplaced = func(string) error { return os.ErrPermission }

	task := runDownload(t, f, album)
	if task.Status != tasks.Failed || !strings.Contains(task.Error, "remove replaced file") {
		t.Fatalf("task = %+v, want the removal failure reported", task)
	}
	if names := entryNames(t, filepath.Join(f.root, "Channel", "Album")); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the album folder holds %v, want the earlier file alone", names)
	}
}

func TestDownloadAlbumReportsAnAlbumFolderItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the permission check does not bind root")
	}
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", map[string]any{"trackNumber": 2})
	albumDir := filepath.Join(f.root, "Channel", "Album")
	stubDownloads(t)
	t.Cleanup(func() { _ = os.Chmod(albumDir, 0o755) })
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		if err := os.WriteFile(out, []byte("segment"), 0o644); err != nil {
			return err
		}
		return os.Chmod(albumDir, 0o300)
	}

	task := runDownload(t, f, album)
	if task.Status != tasks.Failed {
		t.Fatalf("task = %+v, want the unreadable folder reported", task)
	}
	if err := os.Chmod(albumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if names := entryNames(t, albumDir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the album folder holds %v, want the earlier file alone", names)
	}
}

func TestAnEncodeFailingAfterAFolderMoveLeavesNoStagedFileBehind(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		if err := os.WriteFile(out, []byte("partial"), 0o644); err != nil {
			return err
		}
		name := "Renamed"
		if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
			t.Error(err)
		}
		return os.ErrInvalid
	}

	if task := runDownload(t, f, album); task.Status != tasks.Failed {
		t.Fatalf("task = %+v, want the failed encode reported", task)
	}
	if names := entryNames(t, filepath.Join(f.root, "Channel", "Renamed")); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the renamed folder holds %v, want the earlier file alone", names)
	}
}

func TestDownloadAlbumRefusesToTakeAKeyAnotherAlbumHoldsThroughAnAlias(t *testing.T) {
	for _, downloaded := range []string{"Real", "Alias"} {
		t.Run(downloaded, func(t *testing.T) {
			f := newRegroupFixture(t)
			albums := map[string]*core.Record{"Real": f.album("Real"), "Alias": f.album("Alias")}
			tracks := map[string]*core.Record{"Real": f.track(albums["Real"], "Song", nil)}
			if err := os.Symlink("Real", filepath.Join(f.root, "Channel", "Alias")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			tracks["Alias"] = f.track(albums["Alias"], "Song", nil)
			streamed := tracks[downloaded]
			streamed.Set("availability", AvailabilityStream)
			f.save(streamed)
			stubDownloads(t)
			saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
				t.Error("a segment was saved for a track whose playback key another album holds through an alias")
				return nil
			}

			task := runDownload(t, f, albums[downloaded])
			if task.Status != tasks.Failed || !strings.Contains(task.Error, "same file") {
				t.Fatalf("task = %+v, want a failure naming the shared file", task)
			}
			if f.reload(streamed).GetString("availability") != AvailabilityStream {
				t.Fatal("a refused publication marked the track as downloaded")
			}
			if names := entryNames(t, filepath.Join(f.root, "Channel", "Real")); !slices.Equal(names, []string{"01 - Song.m4a"}) {
				t.Fatalf("the shared folder holds %v, want the shared file alone", names)
			}
		})
	}
}

func TestDownloadAlbumLeavesTheTargetOfAnEarlierSymlinkAlone(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	f.track(album, "Song", map[string]any{"trackNumber": 2})
	f.track(other, "Other song", nil)
	albumDir, target := filepath.Join(f.root, "Channel", "Album"), filepath.Join(f.root, "Channel", "Other", "01 - Other song.m4a")
	if err := os.Remove(filepath.Join(albumDir, "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(albumDir, "01 - Song.m4a")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	stubDownloads(t)

	task := runDownload(t, f, album)
	if task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
		t.Fatalf("task = %+v, want the symlink reported as ambiguous", task)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "Other song" {
		t.Fatalf("another album's recording was removed or changed: %q, %v", data, err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatal("the link was changed")
	}
}

func TestDownloadAlbumLeavesTheFileALocalTrackOwnsAtItsOwnOutput(t *testing.T) {
	f := newRegroupFixture(t)
	album, elsewhere := f.album("Album"), f.album("Elsewhere")
	track := f.track(album, "Song", nil)
	track.Set("availability", AvailabilityStream)
	f.save(track)
	path := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	rel, err := filepath.Rel(f.localRoot, path)
	if err != nil {
		t.Fatal(err)
	}
	f.localTrack(elsewhere, "Local", rel)
	stubDownloads(t)

	task := runDownload(t, f, album)
	if task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
		t.Fatalf("task = %+v, want the owned file reported as ambiguous", task)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "x" {
		t.Fatalf("the local track's file was replaced: %q, %v", data, err)
	}
}

func TestDownloadAlbumReplacesAFileAtItsOwnOutputOnlyWhenNothingElseClaimsIt(t *testing.T) {
	t.Run("an interrupted download is retried", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		track := f.track(album, "Song", nil)
		track.Set("availability", AvailabilityStream)
		f.save(track)
		stubDownloads(t)

		if task := runDownload(t, f, album); task.Status != tasks.Completed {
			t.Fatalf("task = %+v, want the leftover file replaced in place", task)
		}
		if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")); err != nil || string(data) != "segment" {
			t.Fatalf("the file holds %q, %v; want the new segment", data, err)
		}
		if f.reload(track).GetString("availability") != AvailabilityFile {
			t.Fatal("the retried download was not recorded")
		}
	})

	t.Run("another track reaches the file", func(t *testing.T) {
		f := newRegroupFixture(t)
		mine, theirs := f.album("Live"), f.albumBy("Live", f.artistNamed("Other"))
		track := f.track(mine, "Song", nil)
		track.Set("availability", AvailabilityStream)
		f.save(track)
		f.track(theirs, "Song", nil)
		stubDownloads(t)

		if task := runDownload(t, f, mine); task.Status != tasks.Failed || !strings.Contains(task.Error, "same file") {
			t.Fatalf("task = %+v, want the shared file reported", task)
		}
		if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Live", "01 - Song.m4a")); err != nil || string(data) != "Song" {
			t.Fatalf("a file another track plays was replaced: %q, %v", data, err)
		}
	})

	t.Run("a symlink", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		f.track(album, "Song", nil)
		dir := filepath.Join(f.root, "Channel", "Album")
		if err := os.Remove(filepath.Join(dir, "01 - Song.m4a")); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, "original.m4a"))
		if err := os.Symlink("original.m4a", filepath.Join(dir, "01 - Song.m4a")); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		stubDownloads(t)

		if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
			t.Fatalf("task = %+v, want the symlink reported as ambiguous", task)
		}
		if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a", "original.m4a"}) || !isLink(filepath.Join(dir, "01 - Song.m4a")) {
			t.Fatalf("the album folder holds %v, want the link and its target as they were", names)
		}
	})
}

func TestDownloadAlbumRefusesAnOutputThatIsNotARegularFileOrCannotBeInspected(t *testing.T) {
	t.Run("a folder", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		f.track(album, "Song", nil)
		out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
		if err := os.Remove(out); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(out, "inside.txt"))
		stubDownloads(t)

		if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
			t.Fatalf("task = %+v, want the folder reported as ambiguous", task)
		}
		if !exists(filepath.Join(out, "inside.txt")) {
			t.Fatal("a folder at the output was touched")
		}
	})

	t.Run("an inspection that fails", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		f.track(album, "Song", nil)
		stubDownloads(t)
		was := inspectOutput
		t.Cleanup(func() { inspectOutput = was })
		inspectOutput = func(string) (os.FileInfo, error) { return nil, os.ErrPermission }

		task := runDownload(t, f, album)
		if task.Status != tasks.Failed || !strings.Contains(task.Error, "inspect") {
			t.Fatalf("task = %+v, want the failed inspection reported", task)
		}
		if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")); err != nil || string(data) != "Song" {
			t.Fatalf("the output was replaced without being inspected: %q, %v", data, err)
		}
	})
}

func TestDownloadAlbumDoesNotCountADownloadWhoseAvailabilityWasNotSaved(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", nil)
	track.Set("availability", AvailabilityStream)
	f.save(track)
	stubDownloads(t)
	failing := true
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if failing {
			return errors.New("database unavailable")
		}
		return e.Next()
	})

	if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, "record the download") {
		t.Fatalf("task = %+v, want the failed save reported, not a completed download", task)
	}

	failing = false
	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the retry to record the file already in place", task)
	}
	if f.reload(track).GetString("availability") != AvailabilityFile {
		t.Fatal("the retry did not record the download")
	}
}

func TestDownloadAlbumRetriesAnEncodeAnEditInvalidated(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Old", nil)
	stubDownloads(t)
	encodes := 0
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		encodes++
		if encodes == 1 {
			title := "New"
			if _, _, err := editTracks(f, TrackEdit{Title: &title}, track); err != nil {
				t.Error(err)
			}
			return errors.New("the encoder stopped")
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the encode retried under the new title", task)
	}
	if encodes != 2 || !f.file("Album", "New") {
		t.Fatalf("%d encodes, new file present = %v; want the encode repeated", encodes, f.file("Album", "New"))
	}
}

func TestDownloadAlbumSkipsWhatItCannotFetchAndGoesOn(t *testing.T) {
	t.Run("a local track beside a downloadable one", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		f.localTrack(album, "Local", "Channel/Album/01.flac")
		song := f.track(album, "Song", map[string]any{"trackNumber": 2})
		stubDownloads(t)
		downloadAudio = func(_ context.Context, origin string) (string, error) {
			if strings.HasPrefix(origin, "file://") {
				return "", errors.New("unsupported URL")
			}
			tmp := filepath.Join(t.TempDir(), "audio.m4a")
			return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
		}

		if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
			t.Fatalf("task = %+v, want the download of the other track completed", task)
		}
		if !exists(filepath.Join(f.root, "Channel", "Album", "02 - Song.m4a")) || f.reload(song).GetString("availability") != AvailabilityFile || !exists(local(f, "Channel/Album/01.flac")) {
			t.Fatal("the downloadable track was not downloaded or the local one changed")
		}
	})

	t.Run("a source that fails beside one that works", func(t *testing.T) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		broken := f.track(album, "Broken", map[string]any{"trackNumber": 1})
		f.track(album, "Fine", map[string]any{"trackNumber": 2})
		broken.Set("availability", AvailabilityStream)
		f.save(broken)
		stubDownloads(t)
		downloadAudio = func(_ context.Context, origin string) (string, error) {
			if origin == broken.GetString("origin") {
				return "", errors.New("video unavailable")
			}
			tmp := filepath.Join(t.TempDir(), "audio.m4a")
			return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
		}

		task := runDownload(t, f, album)
		if task.Status != tasks.Completed || !strings.Contains(task.Error, "1 of 2 tracks failed") {
			t.Fatalf("task = %+v, want completed with the failed track counted", task)
		}
		if !exists(filepath.Join(f.root, "Channel", "Album", "02 - Fine.m4a")) || f.reload(broken).GetString("availability") != AvailabilityStream {
			t.Fatal("the working source was not downloaded, or the broken one was marked as downloaded")
		}
	})
}

func TestDownloadAlbumSeesAnAliasThatAppearedWhileItEncoded(t *testing.T) {
	f := newRegroupFixture(t)
	real, alias := f.album("Real"), f.album("Alias")
	track := f.track(real, "Song", nil)
	stubDownloads(t)
	encodes := 0
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		encodes++
		if err := os.Symlink("Real", filepath.Join(f.root, "Channel", "Alias")); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		f.track(alias, "Song", nil)
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	task := runDownload(t, f, real)
	if task.Status != tasks.Failed || !strings.Contains(task.Error, "same file") {
		t.Fatalf("task = %+v, want the track another album now reaches reported", task)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Real", "01 - Song.m4a")); err != nil || string(data) != "Song" {
		t.Fatalf("the file another album plays was replaced: %q, %v", data, err)
	}
	if f.reload(track).GetString("availability") != AvailabilityFile {
		t.Fatal("the track changed")
	}
}

func TestAnExistingOutputThatIsNotTheTracksFileIsNeverReplaced(t *testing.T) {
	f := newRegroupFixture(t)
	track := f.track(f.album("Album"), "Song", nil)
	dir := filepath.Join(f.root, "Channel", "Album")
	if err := os.Remove(filepath.Join(dir, "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	occupied := filepath.Join(dir, "Unrelated.m4a")
	writeFile(t, occupied)

	if _, err := replacedDownload(f.app, track, dir, occupied); !errors.Is(err, errAmbiguousDownloadedFile) {
		t.Fatalf("got %v, want a refusal: the output is no file of the track", err)
	}
	if earlier, err := replacedDownload(f.app, track, dir, filepath.Join(dir, "01 - Song.m4a")); err != nil || earlier != "" {
		t.Fatalf("got %q, %v; want nothing to replace when the output is free", earlier, err)
	}
}

func TestDownloadAlbumDoesNotCountADeletedTrackAsPublished(t *testing.T) {
	setup := func(t *testing.T) (*regroupFixture, *core.Record, []*core.Record) {
		f := newRegroupFixture(t)
		album := f.album("Album")
		tracks := []*core.Record{f.track(album, "Gone", map[string]any{"trackNumber": 1}), f.track(album, "Other", map[string]any{"trackNumber": 2})}
		stubDownloads(t)
		return f, album, tracks
	}
	remove := func(f *regroupFixture, track *core.Record) {
		if err := f.app.Delete(f.reload(track)); err != nil {
			f.t.Error(err)
		}
	}

	t.Run("the track left fails to encode", func(t *testing.T) {
		f, album, tracks := setup(t)
		downloadAudio = func(_ context.Context, origin string) (string, error) {
			if origin == tracks[0].GetString("origin") {
				remove(f, tracks[0])
			}
			tmp := filepath.Join(t.TempDir(), "audio.m4a")
			return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
		}
		saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
			return errors.New("the encoder stopped")
		}

		if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, "the encoder stopped") {
			t.Fatalf("task = %+v, want a failure: nothing was published", task)
		}
	})

	t.Run("every track was deleted", func(t *testing.T) {
		f, album, tracks := setup(t)
		downloadAudio = func(context.Context, string) (string, error) {
			for _, track := range tracks {
				if _, err := f.app.FindRecordById("tracks", track.Id); err == nil {
					remove(f, track)
				}
			}
			tmp := filepath.Join(t.TempDir(), "audio.m4a")
			return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
		}

		if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
			t.Fatalf("task = %+v, want a clean completion: there was nothing left to publish", task)
		}
	})
}

func TestDownloadAlbumRebuildsItsFolderIndexAfterAnEditMovedAFolder(t *testing.T) {
	f := newRegroupFixture(t)
	mine, aliased := f.album("Mine"), f.album("Aliased")
	f.track(mine, "Intro", map[string]any{"trackNumber": 1})
	f.track(mine, "Song", map[string]any{"trackNumber": 2})
	f.track(aliased, "Song", nil)
	if err := os.RemoveAll(filepath.Join(f.root, "Channel", "Aliased")); err != nil {
		t.Fatal(err)
	}
	stubDownloads(t)
	renamed := false
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, tags ...ffmpeg.Tag) error {
		if slices.ContainsFunc(tags, func(tag ffmpeg.Tag) bool { return tag.Name == "title" && tag.Value == "Song" }) {
			t.Error("a segment was encoded for a track whose playback key another album now holds through an alias")
			return nil
		}
		if !renamed {
			renamed = true
			name := "Renamed"
			if err := EditArtist(f.app, f.artist.Id, &name, nil); err != nil {
				t.Error(err)
			}
			if err := os.Symlink("Mine", filepath.Join(f.root, "Renamed", "Aliased")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			return nil
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	task := runDownload(t, f, mine)
	if task.Status != tasks.Completed || !strings.Contains(task.Error, "same file") {
		t.Fatalf("task = %+v, want the second track refused for the shared file", task)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "Renamed", "Mine", "01 - Song.m4a")); err != nil || string(data) != "Song" {
		t.Fatalf("the file both albums play was replaced: %q, %v", data, err)
	}
}

func TestDownloadAlbumRetriesAnEncodeWhoseFolderAnEditMoved(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	encodes := 0
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		encodes++
		if encodes == 1 {
			name := "Renamed"
			if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
				t.Error(err)
			}
			return &os.PathError{Op: "open", Path: out, Err: os.ErrNotExist}
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the encode retried in the moved folder", task)
	}
	dir := filepath.Join(f.root, "Channel", "Renamed")
	if data, err := os.ReadFile(filepath.Join(dir, "01 - Song.m4a")); err != nil || string(data) != "segment" || encodes != 2 {
		t.Fatalf("the file holds %q (%v) after %d encodes, want the new segment from the second", data, err, encodes)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the moved folder holds %v, want the audio alone", names)
	}
}

func TestDownloadAlbumRefusesAFolderThatResolvesOutsideTheDownloadFolder(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", nil)
	track.Set("availability", AvailabilityStream)
	f.save(track)
	outside := t.TempDir()
	if err := os.RemoveAll(filepath.Join(f.root, "Channel")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(f.root, "Channel")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	stubDownloads(t)
	saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
		t.Error("a segment was encoded for a folder outside the download folder")
		return nil
	}

	if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, "outside the download folder") {
		t.Fatalf("task = %+v, want the escape reported", task)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("the download wrote %d entries outside its folder", len(entries))
	}

	if err := os.Remove(filepath.Join(f.root, "Channel")); err != nil {
		t.Fatal(err)
	}
	mkdirs(t, filepath.Join(f.root, "Real"))
	if err := os.Symlink(filepath.Join(f.root, "Real"), filepath.Join(f.root, "Channel")); err != nil {
		t.Fatal(err)
	}
	stubDownloads(t)
	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want an alias that stays inside the folder allowed", task)
	}
}
