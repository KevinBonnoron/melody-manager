package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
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
	setLocalPath(f, filepath.Dir(f.root))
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
		if filepath.Dir(out) != f.root {
			t.Errorf("segment staged in %s, want the destination root %s", filepath.Dir(out), f.root)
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

func TestDownloadAlbumKeepsTheOldFileOfARenumberedTrackWhenAnotherTrackPlaysItThroughALink(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	f.track(album, "Song", map[string]any{"trackNumber": 2})
	f.track(other, "Live recording", nil)
	albumDir := filepath.Join(f.root, "Channel", "Album")
	link := filepath.Join(f.root, "Channel", "Other", "01 - Live recording.m4a")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(albumDir, "01 - Song.m4a"), link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}

	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if names := entryNames(t, albumDir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the album folder holds %v, want the old file kept for the track that plays it", names)
	}
}

func TestDownloadAlbumKeepsTheFileAtItsOutputWhenAnotherTrackPlaysItThroughALink(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	f.track(album, "Song", nil)
	f.track(other, "Encore", nil)
	out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	before, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	wasDownload, wasSave := downloadAudio, saveSegment
	t.Cleanup(func() { downloadAudio, saveSegment = wasDownload, wasSave })
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		return tmp, os.WriteFile(tmp, []byte("audio"), 0o644)
	}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		return os.WriteFile(out, []byte("new audio from the album"), 0o644)
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if after, err := os.ReadFile(out); err != nil || string(after) != string(before) {
		t.Fatalf("the file another track plays was replaced: %q (%v)", after, err)
	}
}

func TestDownloadAlbumPublishesATrackWhoseTitleEndsAnotherTracksTitle(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Opening - Song", nil)
	song := f.track(album, "Song", nil)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)

	if got, _ := svc.Get(task.ID); got.Status != tasks.Completed || got.Error != "" {
		t.Fatalf("task = %+v, want both tracks downloaded: the longer title is not a playback match for Song", got)
	}
	if localFile(f.app, f.reload(song), localRoots(f.app)) == "" {
		t.Fatal("Song was not downloaded")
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
	if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")); err != nil || string(data) != "Song" {
		t.Fatalf("the file holds %q (%v), want the earlier one back after the failed save", data, err)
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

func TestPrepareStagedFileCopiesAcrossFilesystemsAtomically(t *testing.T) {
	dir := t.TempDir()
	sourceDir, outputDir := filepath.Join(dir, "source"), filepath.Join(dir, "output")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	from, to := filepath.Join(sourceDir, "source.m4a"), filepath.Join(outputDir, "output.m4a")
	if err := os.WriteFile(from, []byte("new audio"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("old audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	part := &stagedPart{path: from, dir: root}
	defer part.discard()
	was := stagedRename
	t.Cleanup(func() { stagedRename = was })
	calls := 0
	stagedRename = func(oldPath, newPath string) error {
		calls++
		if calls == 1 {
			if oldPath == from || newPath == to {
				t.Error("the filesystem probe touched a user path")
			}
			return syscall.EXDEV
		}
		return os.Rename(oldPath, newPath)
	}

	if err := prepareStagedFile(part, to); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(to); err != nil || string(data) != "old audio" {
		t.Fatalf("preparation changed the output to %q (%v)", data, err)
	}
	if err := stagedRename(part.path, to); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(to); err != nil || string(data) != "new audio" {
		t.Fatalf("the output holds %q (%v), want the copied audio", data, err)
	}
	if _, err := os.Stat(from); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the staged source remains (%v)", err)
	}
	if names := entryNames(t, sourceDir); len(names) != 0 {
		t.Fatalf("the source folder retains %v", names)
	}
	if names := entryNames(t, outputDir); !slices.Equal(names, []string{"output.m4a"}) {
		t.Fatalf("the output folder holds %v, want only the replaced output", names)
	}
}

func TestPrepareStagedFileOnOneFilesystemLeavesBothPathsAlone(t *testing.T) {
	dir := t.TempDir()
	sourceDir, outputDir := filepath.Join(dir, "source"), filepath.Join(dir, "output")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	from, to := filepath.Join(sourceDir, "source.m4a"), filepath.Join(outputDir, "output.m4a")
	if err := os.WriteFile(from, []byte("new audio"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("old audio"), 0o600); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	part := &stagedPart{path: from, dir: root}
	defer part.discard()
	if err := prepareStagedFile(part, to); err != nil || part.path != from {
		t.Fatalf("prepared = %q, %v, want the original staged path", part.path, err)
	}
	if data, err := os.ReadFile(from); err != nil || string(data) != "new audio" {
		t.Fatalf("the staged source holds %q (%v)", data, err)
	}
	if data, err := os.ReadFile(to); err != nil || string(data) != "old audio" {
		t.Fatalf("preparation changed the output to %q (%v)", data, err)
	}
	if names := entryNames(t, sourceDir); !slices.Equal(names, []string{"source.m4a"}) {
		t.Fatalf("the source folder retains probe files: %v", names)
	}
	if names := entryNames(t, outputDir); !slices.Equal(names, []string{"output.m4a"}) {
		t.Fatalf("the output folder retains probe files: %v", names)
	}
}

func TestDownloadAlbumPreparesACrossFilesystemCopyWithoutTheEditLock(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	f.track(album, "Song", nil)
	stubDownloads(t)
	wasFilesystem, wasCopy := stagedFilesystem, copyStaged
	t.Cleanup(func() { stagedFilesystem, copyStaged = wasFilesystem, wasCopy })
	stagedFilesystem = func(*stagedPart, string) (bool, error) { return false, nil }
	started, release := make(chan struct{}, 1), make(chan struct{})
	copyStaged = func(from *stagedPart, to string) (*stagedPart, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return wasCopy(from, to)
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	done := make(chan struct{})
	edited := make(chan error, 1)
	released, downloadJoined, editStarted, editJoined := false, false, false, false
	unblock := func() {
		if !released {
			close(release)
			released = true
		}
	}
	defer func() {
		unblock()
		if !downloadJoined {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("the download worker was not joined")
			}
		}
		if editStarted && !editJoined {
			select {
			case <-edited:
			case <-time.After(5 * time.Second):
				t.Error("the edit worker was not joined")
			}
		}
	}()
	go func() {
		defer close(done)
		DownloadAlbum(t.Context(), f.app, svc, nil, task.ID, album.Id)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the prepared copy did not start")
	}

	name := "Renamed"
	editStarted = true
	go func() { edited <- EditAlbums(f.app, []string{other.Id}, AlbumEdit{Name: &name}) }()
	select {
	case err := <-edited:
		editJoined = true
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an unrelated album edit waited for the prepared copy")
	}
	unblock()
	select {
	case <-done:
		downloadJoined = true
	case <-time.After(5 * time.Second):
		t.Fatal("the download did not finish after its prepared copy was released")
	}
	if got, _ := svc.Get(task.ID); got.Status != tasks.Completed || got.Error != "" {
		t.Fatalf("task = %+v, want the prepared copy published", got)
	}
}

func TestDownloadAlbumCopiesAPredecessorBackupWithoutTheEditLock(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	wasLink, wasCopy := linkAside, copyAside
	t.Cleanup(func() { linkAside, copyAside = wasLink, wasCopy })
	editDone := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-editDone:
		case <-time.After(5 * time.Second):
			t.Error("the metadata edit did not finish after publication returned")
		}
	})
	linkAside = func(*os.Root, string, string) error { return syscall.EPERM }
	copies := 0
	copyAside = func(dir *os.Root, from, to string, mode os.FileMode, want os.FileInfo) error {
		copies++
		if copies == 1 {
			if err := wasCopy(dir, from, to, mode, want); err != nil {
				return err
			}
			name := "Renamed"
			edited := make(chan error, 1)
			go func() {
				defer close(editDone)
				edited <- EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name})
			}()
			select {
			case err := <-edited:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Error("an album edit waited for the predecessor backup copy")
			}
			return nil
		}
		return wasCopy(dir, from, to, mode, want)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the edited track published", task)
	}
	if copies < 2 {
		t.Fatalf("%d backup copies, want the edited predecessor prepared again", copies)
	}
	dir := filepath.Join(f.root, "Channel", "Renamed")
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the renamed album folder holds %v, want only the new download", names)
	}
}

func TestDownloadAlbumRevalidatesAPredecessorAfterCopyingItsBackup(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	wasLink, wasCopy := linkAside, copyAside
	t.Cleanup(func() { linkAside, copyAside = wasLink, wasCopy })
	linkAside = func(*os.Root, string, string) error { return syscall.EPERM }
	copies := 0
	copyAside = func(dir *os.Root, from, to string, mode os.FileMode, want os.FileInfo) error {
		copies++
		if copies == 1 {
			if err := dir.WriteFile(from, []byte("changed"), 0o644); err != nil {
				t.Error(err)
			}
		}
		return wasCopy(dir, from, to, mode, want)
	}
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		return errors.New("database unavailable")
	})

	out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, "record the download") {
		t.Fatalf("task = %+v, want the failed save reported", task)
	}
	if copies != 2 {
		t.Fatalf("%d backup copies, want the changed predecessor backed up again", copies)
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "changed" {
		t.Fatalf("the restored output holds %q (%v), want the changed predecessor", data, err)
	}
	if names := entryNames(t, filepath.Dir(out)); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the album folder holds %v, want no staged or backup files", names)
	}
}

func TestPredecessorBackupsStayInTheirPinnedDirectoryAfterItsPathIsReplaced(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		name := "hardlink"
		if fallback {
			name = "copy"
		}
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			original, moved := filepath.Join(parent, "Album"), filepath.Join(parent, "Moved")
			path := filepath.Join(original, "Song.m4a")
			mkdirs(t, original)
			if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
				t.Fatal(err)
			}
			want, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			dir, err := os.OpenRoot(original)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = dir.Close() })
			if err := os.Rename(original, moved); err != nil {
				t.Fatal(err)
			}
			mkdirs(t, original)
			if err := os.WriteFile(path, []byte("replacement"), 0o644); err != nil {
				t.Fatal(err)
			}
			if fallback {
				was := linkAside
				t.Cleanup(func() { linkAside = was })
				linkAside = func(*os.Root, string, string) error { return syscall.EPERM }
			}
			aside, err := setAside(dir, path, want)
			if err != nil {
				t.Fatal(err)
			}
			backup := &predecessorBackup{aside: aside, dir: dir}
			t.Cleanup(backup.discard)
			if data, err := dir.ReadFile(filepath.Base(aside)); err != nil || string(data) != "original" {
				t.Fatalf("backup = %q, %v; want the pinned predecessor", data, err)
			}
			if names := entryNames(t, original); !slices.Equal(names, []string{"Song.m4a"}) {
				t.Fatalf("replacement directory contains %v, want its file only", names)
			}
			backup.discard()
			if names := entryNames(t, moved); !slices.Equal(names, []string{"Song.m4a"}) {
				t.Fatalf("moved directory contains %v after cleanup", names)
			}
		})
	}
}

func TestDownloadAlbumDoesNotRestoreAnotherPublicationsCutFromABackupTakenDuringIt(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		name := "hardlink"
		if fallback {
			name = "copy"
		}
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			if !fallback {
				requireHardLinks(t, f.root)
			}
			album := f.album("Album")
			f.track(album, "Song", nil)
			stubDownloads(t)
			wasLink, wasCopy := linkAside, copyAside
			t.Cleanup(func() { linkAside, copyAside = wasLink, wasCopy })
			out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
			// Another publication's cut sits at the output while the backup is taken, then it rolls back to the original.
			during := func(dir *os.Root, from string, capture func() error) error {
				path, parked := filepath.Join(dir.Name(), from), filepath.Join(dir.Name(), "parked")
				if err := os.Rename(path, parked); err != nil {
					t.Error(err)
				}
				if err := os.WriteFile(path, []byte("another publication's cut"), 0o644); err != nil {
					t.Error(err)
				}
				err := capture()
				if rollback := errors.Join(os.Remove(path), os.Rename(parked, path)); rollback != nil {
					t.Error(rollback)
				}
				return err
			}
			backups := 0
			if fallback {
				linkAside = func(*os.Root, string, string) error { return syscall.EPERM }
				copyAside = func(dir *os.Root, from, to string, mode os.FileMode, want os.FileInfo) error {
					if backups++; backups > 1 {
						return wasCopy(dir, from, to, mode, want)
					}
					return during(dir, from, func() error { return wasCopy(dir, from, to, mode, want) })
				}
			} else {
				linkAside = func(dir *os.Root, from, to string) error {
					if backups++; backups > 1 {
						return wasLink(dir, from, to)
					}
					return during(dir, from, func() error { return wasLink(dir, from, to) })
				}
			}
			f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
				return errors.New("database unavailable")
			})

			if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, "record the download") {
				t.Fatalf("task = %+v, want the failed save reported", task)
			}
			if backups != 2 {
				t.Fatalf("%d backups, want the one taken during the other publication retried", backups)
			}
			if data, err := os.ReadFile(out); err != nil || string(data) != "Song" {
				t.Fatalf("the restored output holds %q (%v), want the original file", data, err)
			}
			if names := entryNames(t, filepath.Dir(out)); !slices.Equal(names, []string{"01 - Song.m4a"}) {
				t.Fatalf("the album folder holds %v, want no staged or backup files", names)
			}
		})
	}
}

func TestDownloadAlbumRefusesAnOutputATrackAlreadyHasADanglingLinkTo(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "without a link"
		if linked {
			name = "with a link"
		}
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album, other := f.album("Album"), f.album("Other")
			song := f.track(album, "Song", nil)
			f.track(other, "Encore", nil)
			song.Set("availability", AvailabilityStream)
			f.save(song)
			out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
			link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
			if err := os.Remove(out); err != nil {
				t.Fatal(err)
			}
			if linked {
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(out, link); err != nil {
					t.Skipf("no symlinks here: %v", err)
				}
			}
			stubDownloads(t)

			task := runDownload(t, f, album)
			if !linked {
				if task.Status != tasks.Completed || !exists(out) {
					t.Fatalf("task = %+v, exists = %v, want the new output published", task, exists(out))
				}
				return
			}
			if task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
				t.Fatalf("task = %+v, want the publication refused as ambiguous", task)
			}
			if exists(out) {
				t.Fatal("the output was installed although another track's link would start playing it")
			}
		})
	}
}

func requireHardLinks(t *testing.T, dir string) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const from, to = ".hardlink-probe", ".hardlink-probe-link"
	if err := os.WriteFile(filepath.Join(dir, from), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	defer root.Remove(from)
	if err := root.Link(from, to); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	_ = root.Remove(to)
}

func TestSetAsideTreatsASymlinkAtTheBackupAsAChangedPredecessor(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "a symlink"
		if linked {
			name = "a hard link"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "Song.m4a")
			if err := os.WriteFile(path, []byte("Song"), 0o644); err != nil {
				t.Fatal(err)
			}
			want, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if linked {
				requireHardLinks(t, dir)
			} else {
				was := linkAside
				t.Cleanup(func() { linkAside = was })
				linkAside = func(dir *os.Root, from, to string) error {
					if err := dir.Symlink(from, to); err != nil {
						t.Skipf("no symlinks here: %v", err)
					}
					return nil
				}
			}

			aside, err := setAside(root, path, want)
			if linked {
				if err != nil {
					t.Fatalf("setAside = %v, want a hard link to the expected file kept", err)
				}
			} else if !errors.Is(err, errPredecessorChanged) {
				t.Fatalf("setAside = %v, want the symlink refused as a changed predecessor", err)
			}
			if aside == "" {
				t.Fatal("setAside named no backup to clean up")
			}
		})
	}
}

func TestDownloadAlbumIgnoresADanglingLinkPlaybackDoesNotFollowOutOfItsRoot(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	song := f.track(album, "Song", nil)
	f.track(other, "Encore", nil)
	song.Set("source", "other")
	song.Set("availability", AvailabilityStream)
	f.save(song)
	otherRoot := t.TempDir()
	configs, _ := f.app.FindCollectionByNameOrId("provider_config")
	config := core.NewRecord(configs)
	config.Set("type", "other")
	config.Set("config", map[string]any{"downloadPath": otherRoot})
	f.save(config)
	if err := os.Remove(filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(otherRoot, "Channel", AlbumDirectoryName(album), "01 - Song.m4a")
	link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	stubDownloads(t)

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Skipped != 0 || !exists(out) {
		t.Fatalf("task = %+v, exists = %v, want the output published: the link leads out of its root, so playback never follows it", task, exists(out))
	}
}

func TestDownloadAlbumDoesNotHoldTheEditLockWhileWalkingThePlaybackRoots(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	song := f.track(album, "Song", nil)
	song.Set("availability", AvailabilityStream)
	f.save(song)
	out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	stubDownloads(t)
	var walks, lockedWalks atomic.Int32
	wasWalk := walkRoots
	t.Cleanup(func() { walkRoots = wasWalk })
	walkRoots = func(roots []string, visit func(root, path string, entry os.DirEntry)) {
		walks.Add(1)
		if editMu.TryLock() {
			editMu.Unlock()
		} else {
			lockedWalks.Add(1)
		}
		wasWalk(roots, visit)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	was := scanDanglingLinks
	t.Cleanup(func() { scanDanglingLinks = was })
	scanDanglingLinks = func(roots []string) *danglingScan {
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-release
		return was(roots)
	}
	released := false
	releaseOnce := func() {
		if !released {
			released = true
			close(release)
		}
	}
	done := make(chan tasks.Task, 1)
	finished := false
	// Registered last so it runs first: the worker must be gone before the hooks and the fixture are restored.
	t.Cleanup(func() {
		releaseOnce()
		if finished {
			return
		}
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the download worker did not exit")
		}
	})
	go func() { done <- runDownload(t, f, album) }()

	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the download never walked the playback roots")
	}
	if !editMu.TryLock() {
		t.Fatal("the download held editMu while the playback roots were being walked")
	}
	editMu.Unlock()
	releaseOnce()
	select {
	case task := <-done:
		finished = true
		if task.Status != tasks.Completed || task.Error != "" || !exists(out) {
			t.Fatalf("task = %+v, exists = %v, want the download completed once the walk returned", task, exists(out))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the download did not finish after the walk returned")
	}
	if walks.Load() == 0 {
		t.Fatal("no walk of the playback roots was observed")
	}
	if n := lockedWalks.Load(); n != 0 {
		t.Fatalf("%d walks of the playback roots ran while editMu was held, want none for a first publication", n)
	}
}

func TestDownloadAlbumSkipsTheLinkScanWhenEveryOutputAlreadyExists(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	scans := 0
	was := scanDanglingLinks
	t.Cleanup(func() { scanDanglingLinks = was })
	scanDanglingLinks = func(roots []string) *danglingScan {
		scans++
		return was(roots)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the file replaced", task)
	}
	if scans != 0 {
		t.Fatalf("%d link scans for a batch that only replaces existing files, want none", scans)
	}
}

func TestDownloadAlbumRescansWhenAnEditChangedTheLayoutAfterTheLinkScan(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "an unclaimed output still publishes"
		if linked {
			name = "a link made after the scan is caught"
		}
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album, other := f.album("Album"), f.album("Other")
			song := f.track(album, "Song", nil)
			f.track(other, "Encore", nil)
			song.Set("availability", AvailabilityStream)
			f.save(song)
			out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
			link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
			if err := os.Remove(out); err != nil {
				t.Fatal(err)
			}
			stubDownloads(t)
			scans := 0
			was := scanDanglingLinks
			t.Cleanup(func() { scanDanglingLinks = was })
			scanDanglingLinks = func(roots []string) *danglingScan {
				scan := was(roots)
				if scans++; scans == 1 {
					// What an edit that relinks does: it creates the link, then counts as a folder move.
					if linked {
						if err := os.Remove(link); err != nil {
							t.Error(err)
						}
						if err := os.Symlink(out, link); err != nil {
							t.Skipf("no symlinks here: %v", err)
						}
					}
					folderMoves.Add(1)
				}
				return scan
			}

			task := runDownload(t, f, album)
			if scans != 2 {
				t.Fatalf("%d link scans, want the stale one redone once", scans)
			}
			if !linked {
				if task.Status != tasks.Completed || !exists(out) {
					t.Fatalf("task = %+v, exists = %v, want the unclaimed output published", task, exists(out))
				}
				return
			}
			if task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
				t.Fatalf("task = %+v, want the publication refused as ambiguous", task)
			}
			if exists(out) {
				t.Fatal("the output was installed although a link made after the scan would start playing it")
			}
		})
	}
}

func TestDownloadAlbumGivesUpWhenTheLayoutKeepsChangingUnderTheLinkScan(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	song := f.track(album, "Song", nil)
	song.Set("availability", AvailabilityStream)
	f.save(song)
	out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	stubDownloads(t)
	scans := 0
	was := scanDanglingLinks
	t.Cleanup(func() { scanDanglingLinks = was })
	scanDanglingLinks = func(roots []string) *danglingScan {
		scans++
		scan := was(roots)
		folderMoves.Add(1)
		return scan
	}

	task := runDownload(t, f, album)
	if scans != maxPublishAttempts {
		t.Fatalf("%d link scans, want %d", scans, maxPublishAttempts)
	}
	if task.Status != tasks.Failed || !strings.Contains(task.Error, "changed again and again") || exists(out) {
		t.Fatalf("task = %+v, exists = %v, want the output refused rather than published unchecked", task, exists(out))
	}
}

func TestDownloadAlbumRechecksRetainedPlayersAfterPreparingACopy(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	f.track(album, "Song", nil)
	f.track(other, "Encore", nil)
	stubDownloads(t)
	wasFilesystem, wasCopy := stagedFilesystem, copyStaged
	t.Cleanup(func() { stagedFilesystem, copyStaged = wasFilesystem, wasCopy })
	stagedFilesystem = func(*stagedPart, string) (bool, error) { return false, nil }
	out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	copyStaged = func(from *stagedPart, to string) (*stagedPart, error) {
		prepared, err := wasCopy(from, to)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(out, link); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		return prepared, nil
	}

	if task := runDownload(t, f, album); task.Status != tasks.Failed || task.Error == "" {
		t.Fatalf("task = %+v, want the newly retained file refused", task)
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "Song" {
		t.Fatalf("the retained output holds %q (%v), want its original audio", data, err)
	}
	if names := entryNames(t, filepath.Dir(out)); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the output folder holds %v, want the prepared part discarded", names)
	}
}

func TestDownloadAlbumCleansAPreparedCopyWhenTheFinalRenameFails(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	wasFilesystem, wasRename := stagedFilesystem, stagedRename
	t.Cleanup(func() { stagedFilesystem, stagedRename = wasFilesystem, wasRename })
	stagedFilesystem = func(*stagedPart, string) (bool, error) { return false, nil }
	stagedRename = func(string, string) error { return os.ErrPermission }

	if task := runDownload(t, f, album); task.Status != tasks.Failed || task.Error == "" {
		t.Fatalf("task = %+v, want the failed publication reported", task)
	}
	dir := filepath.Join(f.root, "Channel", "Album")
	if data, err := os.ReadFile(filepath.Join(dir, "01 - Song.m4a")); err != nil || string(data) != "Song" {
		t.Fatalf("the output holds %q (%v), want its original audio", data, err)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the output folder holds %v, want no prepared or backup files", names)
	}
	if names := entryNames(t, f.root); !slices.Equal(names, []string{"Channel"}) {
		t.Fatalf("the download root holds %v, want no staged file", names)
	}
}

func TestDownloadAlbumLeavesAnOccupiedOutputUnchanged(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", map[string]any{"trackNumber": 2})
	stubDownloads(t)
	dir := filepath.Join(f.root, "Channel", "Album")
	occupied := filepath.Join(dir, "02 - Song.m4a")
	writeFile(t, occupied)

	task := runDownload(t, f, album)
	if task.Status != tasks.Failed || !strings.Contains(task.Error, errAmbiguousDownloadedFile.Error()) {
		t.Fatalf("task = %+v, want the occupied output refused", task)
	}
	if data, err := os.ReadFile(occupied); err != nil || string(data) != "x" {
		t.Fatalf("the occupied output holds %q (%v), want its original bytes", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "01 - Song.m4a")); err != nil || string(data) != "Song" {
		t.Fatalf("the earlier download holds %q (%v), want it left alone", data, err)
	}
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a", "02 - Song.m4a"}) {
		t.Fatalf("the output folder holds %v, want no staged or backup files", names)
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

func TestDownloadAlbumFallsBackBesideTheOutputAndCleansItAfterAFolderMove(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	f.track(album, "Song", nil)
	stubDownloads(t)
	wasCreate := createStaged
	t.Cleanup(func() { createStaged = wasCreate })
	createStaged = func(dir, pattern string) (*os.File, error) {
		if dir == f.root {
			return nil, &os.PathError{Op: "create", Path: dir, Err: os.ErrPermission}
		}
		return os.CreateTemp(dir, pattern)
	}

	encodes := 0
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		encodes++
		dir := filepath.Join(f.root, "Channel", "Album")
		if encodes == 1 {
			if filepath.Dir(out) != dir {
				t.Errorf("segment staged in %s, want the fallback beside its output", filepath.Dir(out))
			}
			name := "Renamed"
			if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
				t.Error(err)
			}
			return &os.PathError{Op: "open", Path: out, Err: os.ErrNotExist}
		}
		dir = filepath.Join(f.root, "Channel", "Renamed")
		if filepath.Dir(out) != dir {
			t.Errorf("retry staged in %s, want the moved output folder %s", filepath.Dir(out), dir)
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" || encodes != 2 {
		t.Fatalf("task = %+v after %d encodes, want one retry in the moved folder", task, encodes)
	}
	dir := filepath.Join(f.root, "Channel", "Renamed")
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the moved folder holds %v, want no destination-local part left behind", names)
	}
}

func TestDownloadAlbumCleansFallbackPartsAfterAnEntryLevelMerge(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	into := f.artistNamed("Main")
	survivor := f.albumBy("Album", into)
	track := f.track(album, "Song", nil)
	f.downloadedBy(survivor, into, 1, "Other")
	stubDownloads(t)
	wasCreate := createStaged
	t.Cleanup(func() { createStaged = wasCreate })
	createStaged = func(dir, pattern string) (*os.File, error) {
		if dir == f.root {
			return nil, os.ErrPermission
		}
		return os.CreateTemp(dir, pattern)
	}
	encodes := 0
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		encodes++
		if err := os.WriteFile(out, []byte("segment"), 0o644); err != nil {
			return err
		}
		if encodes == 1 {
			return MergeArtists(f.app, f.artist.Id, into.Id)
		}
		return nil
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" || encodes != 2 {
		t.Fatalf("task = %+v after %d encodes, want publication retried after the merge", task, encodes)
	}
	path := localFile(f.app, f.reload(track), localRoots(f.app))
	if data, err := os.ReadFile(path); err != nil || string(data) != "segment" {
		t.Fatalf("the published file holds %q (%v), want the retried segment", data, err)
	}
	if err := filepath.WalkDir(f.root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(entry.Name(), stagedPrefix) {
			t.Errorf("the merge left a staged file at %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadAlbumCleansAMovedFallbackPartWhenItsTrackIsDeleted(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", nil)
	stubDownloads(t)
	wasCreate := createStaged
	t.Cleanup(func() { createStaged = wasCreate })
	createStaged = func(dir, pattern string) (*os.File, error) {
		if dir == f.root {
			return nil, os.ErrPermission
		}
		return os.CreateTemp(dir, pattern)
	}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		name := "Renamed"
		if err := EditAlbums(f.app, []string{album.Id}, AlbumEdit{Name: &name}); err != nil {
			t.Fatal(err)
		}
		if err := f.app.Delete(f.reload(track)); err != nil {
			t.Fatal(err)
		}
		return &os.PathError{Op: "open", Path: out, Err: os.ErrNotExist}
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the deleted track skipped", task)
	}
	dir := filepath.Join(f.root, "Channel", "Renamed")
	if names := entryNames(t, dir); !slices.Equal(names, []string{"01 - Song.m4a"}) {
		t.Fatalf("the moved folder holds %v, want no destination-local part left behind", names)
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

func songsOfAlbum(f *regroupFixture, album *core.Record, titles []string, oneVideo bool) {
	var first *core.Record
	for _, title := range titles {
		track := f.track(album, title, map[string]any{"trackNumber": 1})
		if first == nil {
			first = track
		}
		if oneVideo {
			track.Set("origin", first.GetString("origin"))
			f.save(track)
		}
	}
}

func TestDownloadAlbumSearchesTheLibraryOnceForTheFilesItReplaces(t *testing.T) {
	for name, oneVideo := range map[string]bool{"one video": true, "a video each": false} {
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album := f.album("Album")
			titles := make([]string, 60)
			for i := range titles {
				titles[i] = string(rune('A'+i%26)) + string(rune('a'+i/26))
			}
			songsOfAlbum(f, album, titles, oneVideo)
			stubDownloads(t)
			var fetched []string
			fetch := downloadAudio
			downloadAudio = func(ctx context.Context, origin string) (string, error) {
				path, err := fetch(ctx, origin)
				fetched = append(fetched, path)
				return path, err
			}
			searches, was := 0, checkRetained
			t.Cleanup(func() { checkRetained = was })
			checkRetained = func(app core.App, roots, moved []string, scan *danglingScan, keeps func(*core.Record, string) bool) error {
				searches++
				if len(moved) != len(titles) {
					t.Errorf("a search covered %d files, want all %d replaced files at once", len(moved), len(titles))
				}
				return was(app, roots, moved, scan, keeps)
			}

			if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
				t.Fatalf("task = %+v, want every file replaced", task)
			}
			if searches != 1 {
				t.Fatalf("%d searches of the library for %d replaced files, want one", searches, len(titles))
			}
			for _, title := range titles {
				if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - "+title+".m4a")); err != nil || string(data) != "segment" {
					t.Fatalf("%s holds %q (%v), want the new segment", title, data, err)
				}
			}
			for _, path := range fetched {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("the downloaded audio %s was left behind (%v)", path, err)
				}
			}
		})
	}
}

func TestDownloadAlbumRefusesOnlyTheFileALinkMadeWhileItEncodedReaches(t *testing.T) {
	for name, oneVideo := range map[string]bool{"one video": true, "a video each": false} {
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album, other := f.album("Album"), f.album("Other")
			titles := []string{"A", "B", "C"}
			songsOfAlbum(f, album, titles, oneVideo)
			f.track(other, "Encore", nil)
			stubDownloads(t)
			linked := filepath.Join(f.root, "Channel", "Album", "01 - B.m4a")
			link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
			encodes := 0
			saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
				if encodes++; encodes == len(titles) {
					if err := os.Remove(link); err != nil {
						t.Error(err)
					}
					if err := os.Symlink(linked, link); err != nil {
						t.Skipf("no symlinks here: %v", err)
					}
				}
				return os.WriteFile(out, []byte("segment"), 0o644)
			}

			task := runDownload(t, f, album)
			if task.Status != tasks.Completed || task.Skipped != 1 {
				t.Fatalf("task = %+v, want only the linked file refused", task)
			}
			for title, want := range map[string]string{"A": "segment", "B": "B", "C": "segment"} {
				if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - "+title+".m4a")); err != nil || string(data) != want {
					t.Fatalf("%s holds %q (%v), want %q", title, data, err, want)
				}
			}
		})
	}
}

func TestDownloadAlbumPutsTheEarlierFileBackWhenTheDownloadCannotBeRecorded(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", map[string]any{"trackNumber": 2})
	stubDownloads(t)
	dir := filepath.Join(f.root, "Channel", "Album")
	failing := true
	f.app.OnRecordUpdate("tracks").BindFunc(func(e *core.RecordEvent) error {
		if failing {
			return errors.New("database unavailable")
		}
		return e.Next()
	})

	if task := runDownload(t, f, album); task.Status != tasks.Failed || !strings.Contains(task.Error, "record the download") {
		t.Fatalf("task = %+v, want the failed save reported", task)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "01 - Song.m4a")); err != nil || string(data) != "Song" || !slices.Equal(entryNames(t, dir), []string{"01 - Song.m4a"}) {
		t.Fatalf("the folder holds %v (%q, %v), want the earlier file back and the new one gone", entryNames(t, dir), data, err)
	}

	failing = false
	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the retry to replace the earlier file and record it", task)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "02 - Song.m4a")); err != nil || string(data) != "segment" || !slices.Equal(entryNames(t, dir), []string{"02 - Song.m4a"}) {
		t.Fatalf("the folder holds %v (%q, %v), want the new file alone", entryNames(t, dir), data, err)
	}
	if f.reload(track).GetString("availability") != AvailabilityFile {
		t.Fatal("the retry did not record the download")
	}
}

func TestDownloadAlbumRemovesTheCutItCannotRecordWhenNoFileWasThereBefore(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", nil)
	out := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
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
		t.Fatalf("task = %+v, want the failed save reported", task)
	}
	if names := entryNames(t, filepath.Dir(out)); len(names) != 0 {
		t.Fatalf("the album folder holds %v, want no cut the record does not name", names)
	}

	failing = false
	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want the retry to install and record the cut", task)
	}
	if data, err := os.ReadFile(out); err != nil || string(data) != "segment" || f.reload(track).GetString("availability") != AvailabilityFile {
		t.Fatalf("the file holds %q (%v), want the retried cut recorded", data, err)
	}
}

func TestDownloadAlbumPublishesValidTracksWhenAnotherFolderCannotBeMade(t *testing.T) {
	f := newRegroupFixture(t)
	stubDownloads(t)
	album := f.album("Album")
	first := f.track(album, "One", nil)
	second := f.track(album, "Two", nil)
	second.Set("source", "other")
	f.save(second)
	otherRoot := t.TempDir()
	configs, _ := f.app.FindCollectionByNameOrId("provider_config")
	config := core.NewRecord(configs)
	config.Set("type", "other")
	config.Set("config", map[string]any{"downloadPath": otherRoot})
	f.save(config)
	blocked := filepath.Join(otherRoot, "Channel", AlbumDirectoryName(album))
	mkdirs(t, filepath.Dir(blocked))
	if err := os.WriteFile(blocked, []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}

	task := runDownload(t, f, album)
	if task.Status != tasks.Completed || task.Skipped != 1 || !strings.Contains(task.Error, "create the folder") {
		t.Fatalf("task = %+v, want only the track whose folder failed reported", task)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - One.m4a")); err != nil || string(data) != "segment" {
		t.Fatalf("the valid track holds %q (%v), want it published", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - Two.m4a")); err != nil || string(data) != "Two" {
		t.Fatalf("the blocked track holds %q (%v), want its old file left alone", data, err)
	}
	if f.reload(first).GetString("availability") != AvailabilityFile {
		t.Fatal("the valid track was not recorded")
	}
}

func TestDownloadTracksResultSurvivesClearingTaskHistory(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	track := f.track(album, "Song", map[string]any{"startTime": 0, "endTime": 100})
	path := filepath.Join(f.root, "Channel", "Album", "01 - Song.m4a")
	want, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	saveSegment = func(context.Context, string, float64, float64, string, ...ffmpeg.Tag) error {
		return errors.New("cannot cut")
	}

	svc := tasks.New()
	task := svc.Create("download", "Album")
	outcome := downloadTracks(t.Context(), f.app, svc, nil, task.ID, album.Id, recutFiles{track.Id: want})
	svc.ClearCompleted()
	if outcome.failed != 1 || !slices.Equal(outcome.failedIDs, []string{track.Id}) || outcome.err == nil || !strings.Contains(outcome.err.Error(), "cannot cut") {
		t.Fatalf("outcome = %+v, want the failed recut reported without task history", outcome)
	}
	if len(svc.List()) != 0 {
		t.Fatal("the completed task history was not cleared")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "Song" {
		t.Fatalf("the old audio holds %q (%v), want it left alone", data, err)
	}
}

type albumLookupFailure struct {
	track   string
	current string
	failed  bool
}

type flakyLookupApp struct {
	core.App
	failure *albumLookupFailure
}

// The first album lookup made while handling the named track fails, whichever order the tracks are handled in.
func (a flakyLookupApp) FindRecordById(collection any, id string, options ...func(*dbx.SelectQuery) error) (*core.Record, error) {
	switch collection {
	case "tracks":
		a.failure.current = id
	case "albums":
		if a.failure.current == a.failure.track && !a.failure.failed {
			a.failure.failed = true
			return nil, errors.New("album lookup failed")
		}
	}
	return a.App.FindRecordById(collection, id, options...)
}

func TestDownloadTracksCountsARecutDroppedByALookupFailure(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	first := f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
	second := f.track(album, "Two", map[string]any{"startTime": 0, "endTime": 100})
	second.Set("origin", first.GetString("origin"))
	f.save(second)
	one, err := os.Stat(filepath.Join(f.root, "Channel", "Album", "01 - One.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	two, err := os.Stat(filepath.Join(f.root, "Channel", "Album", "01 - Two.m4a"))
	if err != nil {
		t.Fatal(err)
	}
	app := flakyLookupApp{App: f.app, failure: &albumLookupFailure{track: first.Id}}
	svc := tasks.New()
	task := svc.Create("download", "Album")

	outcome := downloadTracks(t.Context(), app, svc, nil, task.ID, album.Id, recutFiles{first.Id: one, second.Id: two})
	if outcome.failed != 1 || !slices.Equal(outcome.failedIDs, []string{first.Id}) || outcome.err == nil || !strings.Contains(outcome.err.Error(), "album lookup failed") {
		t.Fatalf("outcome = %+v, want exactly one failed recut", outcome)
	}
	got, _ := svc.Get(task.ID)
	if got.Skipped != 1 {
		t.Fatalf("task = %+v, want the lookup failure counted once", got)
	}
}

func TestDownloadTracksFailureIDsSeparateMovedPendingRecuts(t *testing.T) {
	for _, moveSecond := range []bool{false, true} {
		name := "all current recuts failed"
		if moveSecond {
			name = "a moved recut stays pending"
		}
		t.Run(name, func(t *testing.T) {
			f := newRegroupFixture(t)
			album, other := f.album("Album"), f.album("Other")
			first := f.track(album, "One", map[string]any{"startTime": 0, "endTime": 100})
			second := f.track(album, "Two", map[string]any{"startTime": 0, "endTime": 100})
			second.Set("origin", first.GetString("origin"))
			f.save(second)
			one, err := os.Stat(filepath.Join(f.root, "Channel", "Album", "01 - One.m4a"))
			if err != nil {
				t.Fatal(err)
			}
			two, err := os.Stat(filepath.Join(f.root, "Channel", "Album", "01 - Two.m4a"))
			if err != nil {
				t.Fatal(err)
			}
			wasDownload := downloadAudio
			t.Cleanup(func() { downloadAudio = wasDownload })
			downloadAudio = func(context.Context, string) (string, error) {
				if moveSecond {
					moved := f.reload(second)
					moved.Set("album", other.Id)
					f.save(moved)
				}
				return "", errors.New("source unavailable")
			}
			svc := tasks.New()
			task := svc.Create("download", "Album")
			pending := recutFiles{first.Id: one, second.Id: two}

			outcome := downloadTracks(t.Context(), f.app, svc, nil, task.ID, album.Id, pending)
			wantFailed := 2
			if moveSecond {
				wantFailed = 1
			}
			if outcome.failed != wantFailed || len(outcome.failedIDs) != wantFailed || outcome.err == nil {
				t.Fatalf("outcome = %+v, want %d direct failures", outcome, wantFailed)
			}
			if !slices.Contains(outcome.failedIDs, first.Id) || (!moveSecond && !slices.Contains(outcome.failedIDs, second.Id)) {
				t.Fatalf("failed IDs = %v, want every failed track still in the album", outcome.failedIDs)
			}
			if moveSecond {
				if len(pending) != 1 || pending[second.Id] == nil {
					t.Fatalf("pending recuts = %v, want only the moved track", pending)
				}
			} else if len(pending) != 0 {
				t.Fatalf("pending recuts = %v, want all failures already reported", pending)
			}
			if got, _ := svc.Get(task.ID); got.Status != tasks.Failed {
				t.Fatalf("task = %+v, want the source failure reported", got)
			}
		})
	}
}

func TestDownloadAlbumSeesALinkMadeAfterAnEarlierBatchWasInstalled(t *testing.T) {
	f := newRegroupFixture(t)
	album, other := f.album("Album"), f.album("Other")
	titles := []string{"A", "B", "C"}
	songsOfAlbum(f, album, titles, false)
	f.track(other, "Encore", nil)
	stubDownloads(t)
	wasBudget := tempBytes
	tempBytes = 1
	t.Cleanup(func() { tempBytes = wasBudget })
	link := filepath.Join(f.root, "Channel", "Other", "01 - Encore.m4a")
	var encoded []string
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, tags ...ffmpeg.Tag) error {
		title := ""
		for _, tag := range tags {
			if tag.Name == "title" {
				title = tag.Value
			}
		}
		if title == "" {
			t.Fatal("an encode had no title tag")
		}
		encoded = append(encoded, title)
		if len(encoded) == 2 {
			first := filepath.Join(f.root, "Channel", "Album", "01 - "+encoded[0]+".m4a")
			if data, err := os.ReadFile(first); err != nil || string(data) != "segment" {
				t.Errorf("the first encoded track %s holds %q (%v), want it installed before creating the link", encoded[0], data, err)
			}
			if err := os.Remove(link); err != nil {
				t.Error(err)
			}
			linked := filepath.Join(f.root, "Channel", "Album", "01 - "+title+".m4a")
			if err := os.Symlink(linked, link); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
		}
		return os.WriteFile(out, []byte("segment"), 0o644)
	}

	task := runDownload(t, f, album)
	if task.Status != tasks.Completed || task.Skipped != 1 {
		t.Fatalf("task = %+v, want only the track linked after the first flush refused", task)
	}
	if len(encoded) != 3 {
		t.Fatalf("%d tracks encoded (%v), want all three", len(encoded), encoded)
	}
	want := map[string]string{"A": "segment", "B": "segment", "C": "segment"}
	want[encoded[1]] = encoded[1]
	for title, contents := range want {
		if data, err := os.ReadFile(filepath.Join(f.root, "Channel", "Album", "01 - "+title+".m4a")); err != nil || string(data) != contents {
			t.Fatalf("%s holds %q (%v), want %q", title, data, err, contents)
		}
	}
}

func TestDownloadAlbumFlushesAtTheStagedPartLimit(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	titles := []string{"A", "B", "C", "D", "E"}
	songsOfAlbum(f, album, titles, true)
	stubDownloads(t)
	wasBudget, wasParts := tempBytes, tempParts
	tempBytes, tempParts = 1<<30, 2
	t.Cleanup(func() { tempBytes, tempParts = wasBudget, wasParts })
	encodes := 0
	var encoded []string
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, tags ...ffmpeg.Tag) error {
		encodes++
		for _, tag := range tags {
			if tag.Name == "title" {
				encoded = append(encoded, tag.Value)
			}
		}
		var previous []string
		for _, name := range entryNames(t, f.root) {
			if name != filepath.Base(out) && strings.HasPrefix(name, stagedPrefix) {
				previous = append(previous, name)
			}
		}
		if len(previous) > 1 {
			t.Errorf("%d earlier staged parts remain during encode %d, want at most one", len(previous), encodes)
		}
		if encodes == 3 {
			for _, title := range encoded[:2] {
				path := filepath.Join(f.root, "Channel", "Album", "01 - "+title+".m4a")
				if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
					t.Errorf("%s holds %q (%v), want its flushed empty cut", title, data, err)
				}
			}
		}
		return os.WriteFile(out, nil, 0o644)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want all empty cuts published", task)
	}
	if encodes != len(titles) {
		t.Fatalf("%d encodes, want %d", encodes, len(titles))
	}
	for _, title := range titles {
		path := filepath.Join(f.root, "Channel", "Album", "01 - "+title+".m4a")
		if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
			t.Fatalf("%s holds %q (%v), want its empty cut", title, data, err)
		}
	}
	if names := entryNames(t, f.root); !slices.Equal(names, []string{"Channel"}) {
		t.Fatalf("the download root holds %v, want no staged files", names)
	}
}

func TestDownloadAlbumReleasesEachSourceAtTheSoftBudgetFlush(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	songsOfAlbum(f, album, []string{"A", "B", "C"}, false)
	stubDownloads(t)
	wasBudget := tempBytes
	tempBytes = 1
	t.Cleanup(func() { tempBytes = wasBudget })
	var fetched []string
	downloadAudio = func(context.Context, string) (string, error) {
		tmp := filepath.Join(t.TempDir(), "audio.m4a")
		fetched = append(fetched, tmp)
		return tmp, os.WriteFile(tmp, []byte("1234"), 0o644)
	}
	saveSegment = func(_ context.Context, _ string, _, _ float64, out string, _ ...ffmpeg.Tag) error {
		if len(fetched) > 1 {
			if _, err := os.Stat(fetched[len(fetched)-2]); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("source %s is still present during the next encode (%v)", fetched[len(fetched)-2], err)
			}
		}
		for _, name := range entryNames(t, filepath.Dir(out)) {
			if name != filepath.Base(out) && strings.HasPrefix(name, stagedPrefix) {
				t.Errorf("staged cut %s survived into the next encode", name)
			}
		}
		return os.WriteFile(out, []byte("1234"), 0o644)
	}

	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want all tracks published", task)
	}
	for _, path := range fetched {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("source %s was left behind (%v)", path, err)
		}
	}
}

func TestDownloadAlbumBoundsTheSpaceHeldByPredecessorBackups(t *testing.T) {
	f := newRegroupFixture(t)
	album := f.album("Album")
	for i, title := range []string{"One", "Two"} {
		f.downloadedBy(album, f.artist, i+1, title)
	}
	stubDownloads(t)
	wasLink, wasCopy, wasBytes := linkAside, copyAside, tempBytes
	t.Cleanup(func() { linkAside, copyAside, tempBytes = wasLink, wasCopy, wasBytes })
	tempBytes = 10
	linkAside = func(*os.Root, string, string) error { return syscall.EPERM }
	copies := 0
	copyAside = func(dir *os.Root, from, to string, mode os.FileMode, want os.FileInfo) error {
		for _, name := range entryNames(t, dir.Name()) {
			if strings.HasPrefix(name, stagedPrefix) {
				t.Error("a predecessor backup was still held while another was copied")
			}
		}
		copies++
		return wasCopy(dir, from, to, mode, want)
	}
	albumDir := filepath.Join(f.root, "Channel", "Album")
	for _, name := range entryNames(t, albumDir) {
		if err := os.WriteFile(filepath.Join(albumDir, name), []byte(strings.Repeat("x", 20)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if task := runDownload(t, f, album); task.Status != tasks.Completed || task.Error != "" {
		t.Fatalf("task = %+v, want both cuts installed without accumulating backups", task)
	}
	if copies != 2 {
		t.Fatalf("copied %d predecessors, want both replaced", copies)
	}
}
