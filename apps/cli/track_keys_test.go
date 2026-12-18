package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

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
