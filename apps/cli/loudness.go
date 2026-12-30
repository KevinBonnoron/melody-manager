package main

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
)

const (
	defaultLoudnessTarget = -14.0
	minLoudnessTarget     = -30.0
	maxLoudnessTarget     = -5.0
	peakCeiling           = -1.0
	maxBoost              = 12.0
	maxCut                = -30.0
)

func loudnessTarget(value float64) float64 {
	if value == 0 || math.IsNaN(value) {
		return defaultLoudnessTarget
	}
	return math.Min(math.Max(value, minLoudnessTarget), maxLoudnessTarget)
}

// normalizationGain mirrors the server: a track is brought to target, and a
// boost stops before its true peak passes the ceiling. Zero loudness is a
// track that has not been measured yet.
func normalizationGain(loudness, peak, target float64) float64 {
	if loudness == 0 {
		return 0
	}
	gain := target - loudness
	if gain > 0 {
		gain = math.Min(gain, math.Min(maxBoost, math.Max(0, peakCeiling-peak)))
	}
	return math.Max(gain, maxCut)
}

// playbackGain reads whether the account wants playback evened out and how
// loud the server measured the track. Anything it cannot read plays the track
// as it is.
func (c *client) playbackGain(ctx context.Context, trackID string) float64 {
	if c.userID == "" {
		return 0
	}
	var account struct {
		NormalizeLoudness bool    `json:"normalizeLoudness"`
		LoudnessTarget    float64 `json:"loudnessTarget"`
	}
	path := "/api/collections/users/records/" + url.PathEscape(c.userID) + "?fields=normalizeLoudness,loudnessTarget"
	if err := c.sendContext(ctx, http.MethodGet, path, nil, &account); err != nil || !account.NormalizeLoudness {
		return 0
	}

	var level struct {
		Loudness     float64 `json:"loudness"`
		LoudnessPeak float64 `json:"loudnessPeak"`
	}
	path = "/api/collections/tracks/records/" + url.PathEscape(trackID) + "?fields=loudness,loudnessPeak"
	if err := c.sendContext(ctx, http.MethodGet, path, nil, &level); err != nil {
		return 0
	}
	return normalizationGain(level.Loudness, level.LoudnessPeak, loudnessTarget(account.LoudnessTarget))
}

// gainArguments hands the player the level change as an audio filter.
func gainArguments(isMPV bool, gain float64) []string {
	if gain == 0 {
		return nil
	}
	volume := "volume=" + strconv.FormatFloat(gain, 'f', 2, 64) + "dB"
	if isMPV {
		return []string{"--af=lavfi=[" + volume + "]"}
	}
	return []string{"-af", volume}
}
