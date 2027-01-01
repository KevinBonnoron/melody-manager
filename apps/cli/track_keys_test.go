package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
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
			repeat := press
			repeat.IsRepeat = true
			m.Update(repeat)
			if _, cmd := m.Update(stale); cmd != nil {
				t.Fatal("late tap timer triggered an order during a hold")
			}
			m.Update(repeat)
			m.Update(trackKeyTick{generation: m.trackGeneration})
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

func TestTrackKeyTapWithoutReportedRelease(t *testing.T) {
	t.Setenv("MELODY_KEY_REPEAT_TIMEOUT", "")
	for _, code := range []rune{'n', 'p'} {
		t.Run(string(code), func(t *testing.T) {
			var path string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.URL.Path
				_ = json.NewEncoder(w).Encode(sharedState{Track: "a"})
			}))
			defer server.Close()
			m := &playerModel{client: newClient(&Session{Server: server.URL}), shared: sharedState{Track: "a"}}
			m.Update(tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes | ansi.KittyReportAllKeysAsEscapeCodes})
			var skip tea.Cmd
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				_, timer := m.Update(tea.KeyPressMsg{Code: code})
				_, skip = m.Update(timer())
				if elapsed := time.Since(start); elapsed > 700*time.Millisecond {
					t.Fatalf("single press without a release took %s", elapsed)
				}
			})
			if skip == nil {
				t.Fatal("single press did not skip")
			}
			skip()
			want := map[rune]string{'n': "/api/player/next", 'p': "/api/player/previous"}
			if path != want[code] {
				t.Fatalf("single press sent %q", path)
			}
		})
	}
}

func TestTrackKeyDelayedFirstRepeat(t *testing.T) {
	for _, tc := range []struct {
		name, timeout string
		delay         time.Duration
	}{
		{"slow keyboard", "", 1200 * time.Millisecond},
		{"custom timeout", "3s", 2500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MELODY_KEY_REPEAT_TIMEOUT", tc.timeout)
			synctest.Test(t, func(t *testing.T) {
				m := &playerModel{
					shared: sharedState{Track: "a"}, position: 30,
					queue: []libraryTrack{{track: track{ID: "a", Duration: 120}}},
				}
				m.Update(tea.KeyPressMsg{Code: 'p'})
				m.Update(tea.KeyReleaseMsg{Code: 'p'})
				_, timer := m.Update(tea.KeyPressMsg{Code: 'n'})
				expired := make(chan tea.Msg, 1)
				go func() { expired <- timer() }()
				time.Sleep(tc.delay)
				synctest.Wait()
				select {
				case <-expired:
					t.Fatalf("tap expired before first repeat at %s", tc.delay)
				default:
				}
				m.Update(tea.KeyPressMsg{Code: 'n', IsRepeat: true})
				if _, cmd := m.Update(<-expired); cmd != nil || m.trackKey.target != 32 || m.position != 30 {
					t.Fatal("late first repeat did not preserve the seek preview")
				}
			})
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
		m.Update(tea.KeyPressMsg{Text: tc.key, IsRepeat: true})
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

func TestTrackKeyMissingReleaseNeverStartsSeek(t *testing.T) {
	for _, tc := range []struct{ key, action string }{{"n", "next"}, {"p", "previous"}} {
		t.Run(tc.key, func(t *testing.T) {
			var orders []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				orders = append(orders, r.URL.Path)
				_ = json.NewEncoder(w).Encode(sharedState{Track: "a"})
			}))
			defer server.Close()
			m := &playerModel{client: newClient(&Session{Server: server.URL}), shared: sharedState{Track: "a"}, keyReleases: true, position: 30}
			press := tea.KeyPressMsg{Code: rune(tc.key[0]), Text: tc.key}
			m.Update(press)
			_, fallback := m.Update(trackKeyTick{generation: m.trackGeneration})
			if fallback == nil || m.trackKey.scanning {
				t.Fatal("a single press without a release must skip, not scan")
			}
			fallback()
			if _, late := m.Update(tea.KeyReleaseMsg{Code: press.Code}); late != nil {
				t.Fatal("late release issued a duplicate order")
			}
			m.Update(press)
			_, tap := m.Update(tea.KeyReleaseMsg{Code: press.Code, Mod: tea.ModShift})
			if tap == nil {
				t.Fatal("modifier change hid the release")
			}
			tap()
			want := "/api/player/" + tc.action
			if len(orders) != 2 || orders[0] != want || orders[1] != want || m.position != 30 {
				t.Fatalf("unexpected tap orders: %v at %v", orders, m.position)
			}
			m.Update(press)
			press.IsRepeat = true
			m.Update(press)
			m.trackKey.lastRepeat = time.Now().Add(-repeatTimeout)
			_, settle := m.Update(trackKeyTick{generation: m.trackGeneration})
			if settle == nil || m.trackKey.scanning {
				t.Fatal("scan continued after repeats stopped")
			}
			settle()
			if len(orders) != 3 || orders[2] != "/api/player/seek" {
				t.Fatalf("hold sent %v", orders)
			}
		})
	}
}

func TestTrackKeyPlainHold(t *testing.T) {
	for _, tc := range []struct {
		key  string
		want float64
	}{{"n", 36}, {"p", 24}} {
		t.Run(tc.key, func(t *testing.T) {
			var orders []string
			var body struct{ Position float64 }
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				orders = append(orders, r.URL.Path)
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				_ = json.NewEncoder(w).Encode(sharedState{Track: "a"})
			}))
			defer server.Close()
			m := &playerModel{
				client: newClient(&Session{Server: server.URL}), shared: sharedState{Track: "a"}, position: 30,
				queue: []libraryTrack{{track: track{ID: "a", Duration: 120}}},
			}
			t.Setenv("MELODY_KEY_REPEAT_TIMEOUT", "")
			var seek tea.Cmd
			synctest.Test(t, func(t *testing.T) {
				press := tea.KeyPressMsg{Text: tc.key, Code: rune(tc.key[0])}
				_, tap := m.Update(press)
				time.Sleep(600 * time.Millisecond)
				_, pair := m.Update(press)
				time.Sleep(40 * time.Millisecond)
				_, tick := m.Update(press)
				for range 2 {
					if tick == nil {
						t.Fatal("auto-repeat did not start a seek")
					}
					time.Sleep(50 * time.Millisecond)
					m.Update(press)
					_, tick = m.Update(tick())
				}
				for _, stale := range []tea.Cmd{tap, pair} {
					if _, cmd := m.Update(stale()); cmd != nil {
						t.Fatal("pending tap interrupted the hold")
					}
				}
				if m.trackKey.target != tc.want || m.position != 30 {
					t.Fatalf("unexpected preview %v at %v", m.trackKey.target, m.position)
				}
				_, seek = m.Update(tick())
			})
			if seek == nil {
				t.Fatal("missing seek after auto-repeat stopped")
			}
			seek()
			if len(orders) != 1 || orders[0] != "/api/player/seek" || body.Position != tc.want {
				t.Fatalf("hold sent %v at %v", orders, body.Position)
			}
		})
	}
}

type trackOrderProgram struct {
	tea.Model
	cmd tea.Cmd
}

func (m trackOrderProgram) Init() tea.Cmd { return tea.Sequence(m.cmd, tea.Quit) }

func (m trackOrderProgram) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }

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
			press := tea.KeyPressMsg{Text: tc.key, Code: rune(tc.key[0])}
			var skip tea.Cmd
			synctest.Test(t, func(t *testing.T) {
				m.Update(press)
				time.Sleep(150 * time.Millisecond)
				_, timer := m.Update(press)
				_, skip = m.Update(timer())
			})
			program := trackOrderProgram{Model: m, cmd: skip}
			if _, err := tea.NewProgram(program, tea.WithInput(nil), tea.WithoutRenderer(), tea.WithoutSignalHandler()).Run(); err != nil {
				t.Fatal(err)
			}
			want := "/api/player/" + tc.action
			if len(orders) != 2 || orders[0] != want || orders[1] != want {
				t.Fatalf("two quick taps sent %v, want %s twice", orders, want)
			}
		})
	}
}
