package main

import (
	"context"
	"encoding/base64"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestNormalizationGainMatchesTheServer(t *testing.T) {
	for _, tc := range []struct {
		loudness, peak, target, want float64
	}{
		{-8, 0.5, -14, -6},
		{-20, -9, -14, 6},
		{-20, -4, -14, 3},
		{-18, 0.3, -14, 0},
		{-45, -35, -14, maxBoost},
		{20, 20, -14, maxCut},
		{0, 0, -14, 0},
	} {
		if got := normalizationGain(tc.loudness, tc.peak, tc.target); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("normalizationGain(%v, %v, %v) = %v, want %v", tc.loudness, tc.peak, tc.target, got, tc.want)
		}
	}
}

func TestGainArguments(t *testing.T) {
	if args := gainArguments(true, 0); args != nil {
		t.Errorf("no change still filters: %v", args)
	}
	if args := gainArguments(true, -6); !slices.Equal(args, []string{"--af=lavfi=[volume=-6.00dB]"}) {
		t.Errorf("mpv got %v", args)
	}
	if args := gainArguments(false, 2.5); !slices.Equal(args, []string{"-af", "volume=2.50dB"}) {
		t.Errorf("ffplay got %v", args)
	}
}

func TestPlaybackGainFollowsTheAccount(t *testing.T) {
	normalize := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/users/records/user1":
			if normalize {
				w.Write([]byte(`{"normalizeLoudness":true,"loudnessTarget":-18}`))
			} else {
				w.Write([]byte(`{"normalizeLoudness":false}`))
			}
		case "/api/collections/tracks/records/track1":
			w.Write([]byte(`{"loudness":-10,"loudnessPeak":-0.5}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"id":"user1"}`))
	c := newClient(&Session{Server: server.URL, Token: "header." + claims + ".signature"})
	if c.userID != "user1" {
		t.Fatalf("the test token names %q", c.userID)
	}
	if gain := c.playbackGain(context.Background(), "track1"); gain != 0 {
		t.Fatalf("gain %v while the account has it off", gain)
	}
	normalize = true
	if gain := c.playbackGain(context.Background(), "track1"); gain != -8 {
		t.Fatalf("gain %v, want -8", gain)
	}
	if gain := c.playbackGain(context.Background(), "missing"); gain != 0 {
		t.Fatalf("gain %v for a track the server does not know", gain)
	}
}
