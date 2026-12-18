// Package ffmpeg wraps the ffmpeg/ffprobe binaries (provided by the nix dev shell) for
// transcoding, probing and waveform-peak extraction.
package ffmpeg

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Format describes a transcode target (mirrors shared/configs/transcode.config).
type Format struct {
	MimeType       string
	Args           []string
	CarriesPicture bool
}

var formats = map[string]Format{
	"mp3":  {MimeType: "audio/mpeg", Args: []string{"-f", "mp3", "-ab", "320k", "-ar", "44100", "-ac", "2"}, CarriesPicture: true},
	"wav":  {MimeType: "audio/wav", Args: []string{"-f", "wav", "-ar", "44100", "-ac", "2"}},
	"flac": {MimeType: "audio/flac", Args: []string{"-f", "flac", "-compression_level", "5"}, CarriesPicture: true},
	"aac":  {MimeType: "audio/aac", Args: []string{"-f", "adts", "-c:a", "aac", "-b:a", "256k"}},
}

func pictureArgs(format string, f Format) []string {
	if !f.CarriesPicture {
		return []string{"-vn"}
	}

	args := []string{"-map", "0:a", "-map", "0:v?", "-c:v", "copy"}
	if format == "mp3" {
		args = append(args, "-id3v2_version", "3")
	}
	return args
}

var extensions = map[string]string{"mp3": ".mp3", "wav": ".wav", "flac": ".flac", "aac": ".aac"}

// Extension returns the file extension a transcoded format is written with.
func Extension(format string) string {
	if ext, ok := extensions[format]; ok {
		return ext
	}
	return ".mp3"
}

// SaveTranscode writes the whole of input to outPath in the given format.
func SaveTranscode(ctx context.Context, input, format, outPath string) error {
	return SaveTranscodeGain(ctx, input, format, outPath, 0)
}

// SaveTranscodeGain is SaveTranscode with the level changed by gain dB on the way.
func SaveTranscodeGain(ctx context.Context, input, format, outPath string, gain float64) error {
	f, ok := formats[format]
	if !ok {
		format, f = "mp3", formats["mp3"]
	}

	args := append([]string{"-y", "-i", input}, pictureArgs(format, f)...)
	args = append(args, f.Args...)
	args = append(args, gainArgs(gain)...)
	args = append(args, outPath)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// FormatFor returns the transcode format config, ok=false if unknown.
func FormatFor(name string) (Format, bool) {
	f, ok := formats[name]
	return f, ok
}

// probeTimeout bounds a probe, so a file on a stalled share cannot hold its caller for good.
var probeTimeout = 30 * time.Second

// A stalled probe keeps its slots until its process is gone.
var (
	probeSlots     = make(chan struct{}, 16)
	probeGroupSize = 4
	probeGroups    = struct {
		sync.Mutex
		slots map[string]chan struct{}
	}{slots: map[string]chan struct{}{}}
)

// ErrProbesBusy reports that the probes allowed for a group, or in all, are still running, so none was started.
var ErrProbesBusy = errors.New("too many probes are still running")

type probeGroupKey struct{}

// WithProbeGroup makes the probes of ctx share the capacity of one group, so a stalled mount cannot use up what others need.
func WithProbeGroup(ctx context.Context, group string) context.Context {
	return context.WithValue(ctx, probeGroupKey{}, group)
}

func groupSlots(ctx context.Context) chan struct{} {
	group, _ := ctx.Value(probeGroupKey{}).(string)
	probeGroups.Lock()
	defer probeGroups.Unlock()
	slots := probeGroups.slots[group]
	if slots == nil {
		slots = make(chan struct{}, probeGroupSize)
		probeGroups.slots[group] = slots
	}

	return slots
}

// probeOutput is replaceable so a test can stand in for a process that outlives its kill.
var probeOutput = func(ctx context.Context, input string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", input)
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// ProbeDuration returns the media duration in seconds via ffprobe.
func ProbeDuration(ctx context.Context, input string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	group, slots := groupSlots(ctx), probeSlots
	select {
	case group <- struct{}{}:
	default:
		return 0, ErrProbesBusy
	}
	select {
	case slots <- struct{}{}:
	default:
		<-group
		return 0, ErrProbesBusy
	}

	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := probeOutput(ctx, input)
		<-slots
		<-group
		done <- result{out, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			return 0, r.err
		}
		return strconv.ParseFloat(trimSpace(string(r.out)), 64)
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// Peaks decodes mono s16le PCM and reduces it to num normalised peaks [0,1].
func Peaks(ctx context.Context, input string, num int) ([]float64, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", input, "-ac", "1", "-f", "s16le", "-ar", "8000", "pipe:1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	total := len(out) / 2
	if total == 0 || num <= 0 {
		return []float64{}, nil
	}
	block := total / num
	if block < 1 {
		block = 1
	}

	peaks := make([]float64, 0, num)
	for i := 0; i < num; i++ {
		var max float64
		start := i * block
		endIdx := start + block
		if endIdx > total {
			endIdx = total
		}
		for j := start; j < endIdx; j++ {
			s := int16(binary.LittleEndian.Uint16(out[j*2:]))
			v := math.Abs(float64(s)) / 32768
			if v > max {
				max = v
			}
		}
		peaks = append(peaks, max)
	}
	return peaks, nil
}

// SaveSegment writes input (a local file or URL) to outPath as MP3.
func SaveSegment(ctx context.Context, input string, start, end float64, outPath string) error {
	args := []string{"-y"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', -1, 64))
	}
	args = append(args, "-i", input)
	if end > start {
		args = append(args, "-t", strconv.FormatFloat(end-start, 'f', -1, 64))
	}
	args = append(args, "-vn", "-c:a", "libmp3lame", "-q:a", "2", outPath)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Tag is one metadata field written into the output container.
type Tag struct {
	Name  string
	Value string
}

// SaveSegmentCopy writes [start, end] of input to outPath without re-encoding.
func SaveSegmentCopy(ctx context.Context, input string, start, end float64, outPath string, tags ...Tag) error {
	args := []string{"-y"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', -1, 64))
	}
	args = append(args, "-i", input)
	if end > start {
		args = append(args, "-t", strconv.FormatFloat(end-start, 'f', -1, 64))
	}
	for _, tag := range tags {
		if tag.Value == "" {
			continue
		}
		args = append(args, "-metadata", tag.Name+"="+tag.Value)
	}
	args = append(args, "-vn", "-c:a", "copy", outPath)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}

// Audio describes what a file actually holds, as opposed to what its extension claims.
type Audio struct {
	SampleRate int
	BitDepth   int
}

// ProbeAudio reads the first audio stream's rate and depth.
func ProbeAudio(ctx context.Context, input string) (Audio, error) {
	out, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=sample_rate,bits_per_raw_sample",
		"-of", "default=noprint_wrappers=1:nokey=1", input).Output()
	if err != nil {
		return Audio{}, err
	}

	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return Audio{}, errors.New("ffprobe: no audio stream")
	}

	audio := Audio{}
	audio.SampleRate, err = strconv.Atoi(fields[0])
	if err != nil {
		return Audio{}, err
	}
	if len(fields) > 1 {
		audio.BitDepth, _ = strconv.Atoi(fields[1])
	}

	return audio, nil
}
