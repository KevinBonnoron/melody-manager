package main

import (
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestBlockImagePreservesQuadrantDetail(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	lines := blockImage(img, 1, 1)
	if len(lines) != 1 || !strings.Contains(lines[0], "▘") || ansi.StringWidth(lines[0]) != 1 {
		t.Fatalf("quadrant was not rendered in one cell: %q", lines)
	}
}

func TestCoverRendererModes(t *testing.T) {
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MELODY_IMAGES", "kitty")
	if got := detectRenderer(); got != rendererKitty {
		t.Fatalf("kitty override got %v", got)
	}
	cover := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#ff0000"/></svg>`)
	lines, err := renderCover(cover, 2, detectRenderer())
	if err != nil || len(lines) != 2 {
		t.Fatalf("renderCover: lines=%q err=%v", lines, err)
	}
	for _, line := range lines {
		if strings.Contains(line, "\x1b_G") || ansi.StringWidth(line) != 4 {
			t.Fatalf("line is not clip-safe text of width 4: %q", line)
		}
	}
	t.Setenv("MELODY_IMAGES", "blocks")
	if detectRenderer() != rendererBlocks {
		t.Fatal("blocks override did not select text rendering")
	}
	t.Setenv("MELODY_IMAGES", "")
	if detectRenderer() != rendererAuto {
		t.Fatal("default must use automatic image detection")
	}
	t.Setenv("MELODY_IMAGES", "none")
	if detectRenderer() != rendererNone {
		t.Fatal("none override did not disable images")
	}
}

func TestMonochromeCoverHonorsEnvironment(t *testing.T) {
	cover := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#ffffff"/></svg>`)
	t.Setenv("TERM", "xterm")
	t.Setenv("MELODY_IMAGES", "kitty")
	t.Setenv("NO_COLOR", "1")
	if detectRenderer() != rendererMono {
		t.Fatal("NO_COLOR must select monochrome rendering")
	}
	lines, err := renderCover(cover, 2, detectRenderer())
	if err != nil || len(lines) != 2 || lines[0] != "@@@@" || lines[1] != "@@@@" {
		t.Fatalf("unexpected monochrome cover: lines=%q err=%v", lines, err)
	}
	t.Setenv("NO_COLOR", "")
	if detectRenderer() != rendererMono {
		t.Fatal("empty NO_COLOR must select monochrome rendering")
	}
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERM", "dumb")
	if detectRenderer() != rendererMono {
		t.Fatal("dumb terminal must select monochrome rendering")
	}
	t.Setenv("MELODY_IMAGES", "none")
	if detectRenderer() != rendererNone {
		t.Fatal("none must take precedence over monochrome rendering")
	}
}

func TestArtworkIgnoresStalePreview(t *testing.T) {
	c := &client{}
	m := &playerModel{}
	first := m.art.preview.sync("first", 5, rendererAuto, c, true)
	if first == nil {
		t.Fatal("preview was not scheduled")
	}
	stale := artworkMsg{preview: true, generation: m.art.preview.generation, id: "first", client: c, start: true}
	m.art.preview.sync("second", 5, rendererAuto, c, true)
	if m.updateArtwork(stale) != nil {
		t.Fatal("stale debounce started a request")
	}
	stale.start = false
	stale.image = image.NewRGBA(image.Rect(0, 0, 1, 1))
	m.updateArtwork(stale)
	if m.art.preview.image != nil || len(m.art.preview.lines) != 0 {
		t.Fatal("stale response changed the preview")
	}
}

func TestArtworkFetchAndPlacement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/albums/current/cover" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"><rect width="1" height="1" fill="#ff0000"/></svg>`))
	}))
	defer server.Close()
	c := &client{server: server.URL, http: server.Client()}
	m := &playerModel{}
	cmd := m.art.playback.sync("current", 3, rendererAuto, c, false)
	m.updateArtwork(cmd().(artworkMsg))
	if len(m.art.playback.lines) != 3 || ansi.StringWidth(m.art.playback.lines[0]) != 6 {
		t.Fatalf("unexpected space reserved for the image: %q", m.art.playback.lines)
	}
	v := tea.NewView("")
	m.art.place(&v, -1, -1, 4, 2)
	if len(v.Images) != 1 || v.Images[0].X != 4 || v.Images[0].Y != 2 || v.Images[0].Width != 6 || v.Images[0].Height != 3 {
		t.Fatalf("unexpected image placement: %+v", v.Images)
	}
	m.art.playback.sync("current", 2, rendererBlocks, c, false)
	v.Images = nil
	m.art.place(&v, -1, -1, 4, 2)
	if len(v.Images) != 0 || len(m.art.playback.lines) != 2 {
		t.Fatal("blocks mode must use resized text only")
	}
	m.art.playback.sync("", 0, rendererAuto, c, false)
	m.art.place(&v, -1, -1, 4, 2)
	if len(v.Images) != 0 || len(m.art.playback.lines) != 0 {
		t.Fatal("hidden artwork remained visible")
	}
}

func TestArtworkMissingAndNilClient(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	c := &client{server: server.URL, http: server.Client()}
	m := &playerModel{}
	cmd := m.art.playback.sync("missing", 3, rendererAuto, c, false)
	m.updateArtwork(cmd().(artworkMsg))
	if m.art.playback.image != nil || len(m.art.playback.lines) != 0 {
		t.Fatal("missing cover must leave the slot empty")
	}
	if cmd := m.art.playback.sync("missing", 3, rendererAuto, nil, false); cmd != nil {
		t.Fatal("nil client scheduled a request")
	}
}
