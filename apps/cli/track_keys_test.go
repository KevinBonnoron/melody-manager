package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTrackKeyTapAndHold(t *testing.T) {
	for _, tc := range []struct {
		key, skip string
		position  float64
	}{{"n", "next", 34}, {"p", "previous", 26}} {
		t.Run(tc.key, func(t *testing.T) {
			var path string
			var body struct{ Position float64 }
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.URL.Path
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				_ = json.NewEncoder(w).Encode(sharedState{Track: "a", Position: body.Position})
			}))
			defer server.Close()
			m := &playerModel{
				client: newClient(&Session{Server: server.URL}), shared: sharedState{Track: "a"},
				queue: []libraryTrack{{track: track{ID: "a", Duration: 120}}},
				width: 90, height: 24, playing: true, paused: true, ready: true, position: 30,
			}
			m.Update(tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
			press := tea.KeyPressMsg{Text: tc.key, Code: rune(tc.key[0])}
			finish := func() {
				t.Helper()
				msg := tea.KeyReleaseMsg{Code: press.Code}
				_, cmd := m.Update(msg)
				if cmd == nil {
					t.Fatal("missing playback order")
				}
				cmd()
				if _, duplicate := m.Update(msg); duplicate != nil {
					t.Fatal("duplicate release sent a second order")
				}
			}
			m.Update(press)
			finish()
			if path != "/api/player/"+tc.skip {
				t.Fatalf("tap sent %q", path)
			}
			m.Update(press)
			stale := trackKeyTick{generation: m.trackGeneration}
			for range 2 {
				m.Update(trackKeyTick{generation: m.trackGeneration})
			}
			if _, cmd := m.Update(stale); cmd != nil {
				t.Fatal("late timer triggered an order")
			}
			if view := ansi.Strip(m.View().Content); !strings.Contains(view, formatPlaybackTime(tc.position)+" / 2:00") || m.position != 30 {
				t.Fatalf("unexpected seek preview: %s", view)
			}
			finish()
			if path != "/api/player/seek" || body.Position != tc.position || !m.paused {
				t.Fatalf("hold sent %s at %v, paused %t", path, body.Position, m.paused)
			}
		})
	}
}

func TestTrackKeyBoundariesAndCancellation(t *testing.T) {
	m := &playerModel{shared: sharedState{Track: "a"}, keyReleases: true, queue: []libraryTrack{{track: track{ID: "a", Duration: 60}}}}
	for _, tc := range []struct {
		key         string
		start, want float64
	}{{"n", 59, 60}, {"p", 1, 0}} {
		m.position = tc.start
		m.Update(tea.KeyPressMsg{Text: tc.key})
		m.Update(trackKeyTick{generation: m.trackGeneration})
		if m.trackKey.target != tc.want {
			t.Fatalf("held %s at %v: preview %v", tc.key, tc.start, m.trackKey.target)
		}
		m.Update(tea.BlurMsg{})
		if _, cmd := m.Update(tea.KeyReleaseMsg{Text: tc.key}); cmd != nil {
			t.Fatal("focus loss should cancel the pending action")
		}
	}
	m.Update(tea.KeyPressMsg{Text: "n"})
	m.applySharedState(sharedState{Track: "b"})
	if _, cmd := m.Update(tea.KeyReleaseMsg{Code: 'n'}); cmd != nil {
		t.Fatal("released key acted on a different track")
	}
}

func TestTrackKeyPlainInputQuickTaps(t *testing.T) {
	for _, tc := range []struct{ key, action string }{{"n", "next"}, {"p", "previous"}} {
		t.Run(tc.key, func(t *testing.T) {
			var orders []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				orders = append(orders, r.URL.Path)
				_ = json.NewEncoder(w).Encode(sharedState{Track: "a"})
			}))
			defer server.Close()
			m := &playerModel{client: newClient(&Session{Server: server.URL}), shared: sharedState{Track: "a"}, position: 30}
			tap := func() {
				t.Helper()
				_, cmd := m.Update(tea.KeyPressMsg{Text: tc.key, Code: rune(tc.key[0])})
				if cmd == nil {
					t.Fatal("missing track order")
				}
				cmd()
			}
			tap()
			time.Sleep(150 * time.Millisecond)
			tap()
			want := "/api/player/" + tc.action
			if len(orders) != 2 || orders[0] != want || orders[1] != want {
				t.Fatalf("two quick taps sent %v, want %s twice", orders, want)
			}
		})
	}
}
