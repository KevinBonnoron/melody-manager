package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// Loudness is how loud a piece of audio sounds as a whole, in LUFS (EBU R128
// integrated loudness), and how high its true peak reaches, in dBTP.
type Loudness struct {
	Integrated float64
	TruePeak   float64
}

// Silence measures at the bottom of the R128 gate rather than at minus infinity.
const silenceFloor = -70.0

var errNoLoudness = errors.New("ffmpeg: no loudness summary")

// MeasureLoudness decodes the whole of input through the ebur128 filter.
func MeasureLoudness(ctx context.Context, input string) (Loudness, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostats", "-i", input, "-vn", "-af", "ebur128=peak=true", "-f", "null", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return Loudness{}, fmt.Errorf("ffmpeg: %w: %s", err, lastLine(stderr.String()))
	}
	return parseLoudness(stderr.String())
}

// parseLoudness reads the summary ebur128 prints once the input has ended.
func parseLoudness(log string) (Loudness, error) {
	at := strings.LastIndex(log, "Summary:")
	if at < 0 {
		return Loudness{}, errNoLoudness
	}
	summary := log[at:]
	integrated, ok := summaryValue(summary, "I:")
	if !ok {
		return Loudness{}, errNoLoudness
	}
	peak, ok := summaryValue(summary, "Peak:")
	if !ok {
		return Loudness{}, errNoLoudness
	}
	return Loudness{Integrated: level(integrated), TruePeak: level(peak)}, nil
}

func summaryValue(summary, label string) (float64, bool) {
	for _, line := range strings.Split(summary, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != label {
			continue
		}
		value, err := strconv.ParseFloat(fields[1], 64)
		if err != nil || math.IsNaN(value) {
			return 0, false
		}
		return value, true
	}
	return 0, false
}

func level(value float64) float64 {
	if value < silenceFloor {
		return silenceFloor
	}
	return math.Round(value*100) / 100
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

// gainArgs turns a level change in dB into the filter that applies it.
func gainArgs(gain float64) []string {
	if gain == 0 || math.IsNaN(gain) || math.IsInf(gain, 0) {
		return nil
	}
	return []string{"-af", "volume=" + strconv.FormatFloat(gain, 'f', 2, 64) + "dB"}
}
