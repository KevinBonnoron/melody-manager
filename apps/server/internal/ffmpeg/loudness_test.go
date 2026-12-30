package ffmpeg

import (
	"math"
	"slices"
	"testing"
)

const summary = `[Parsed_ebur128_0 @ 0x5581] t: 239.9 TARGET:-23 LUFS M: -28.7 S: -28.6 I: -28.6 LUFS
[Parsed_ebur128_0 @ 0x5581] Summary:

  Integrated loudness:
    I:         -9.43 LUFS
    Threshold: -19.6 LUFS

  Loudness range:
    LRA:         6.6 LU
    Threshold: -29.8 LUFS
    LRA low:   -13.2 LUFS
    LRA high:   -6.6 LUFS

  True peak:
    Peak:        0.57 dBFS
`

func TestParseLoudnessReadsTheSummary(t *testing.T) {
	got, err := parseLoudness(summary)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Loudness{Integrated: -9.43, TruePeak: 0.57}) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseLoudnessKeepsSilenceAtTheFloor(t *testing.T) {
	got, err := parseLoudness("Summary:\r\n\r\n  Integrated loudness:\r\n    I:         -70.0 LUFS\r\n  True peak:\r\n    Peak:       -inf dBFS\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if got != (Loudness{Integrated: -70, TruePeak: -70}) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseLoudnessWithoutASummaryIsAnError(t *testing.T) {
	for _, log := range []string{"", "[Parsed_ebur128_0] t: 0.1 M: -120.7 S: -120.7 I: -70.0 LUFS", "Summary:\n  I: nan LUFS\n  Peak: 1.0 dBFS"} {
		if _, err := parseLoudness(log); err == nil {
			t.Errorf("parseLoudness(%q) succeeded", log)
		}
	}
}

func TestGainArgs(t *testing.T) {
	if args := gainArgs(0); args != nil {
		t.Errorf("no change still filters: %v", args)
	}
	if args := gainArgs(math.Inf(-1)); args != nil {
		t.Errorf("an infinite change filters: %v", args)
	}
	if args := gainArgs(-4.256); !slices.Equal(args, []string{"-af", "volume=-4.26dB"}) {
		t.Errorf("got %v", args)
	}
}

func TestTranscodeGainChangesTheMeasuredLoudness(t *testing.T) {
	dir := t.TempDir()
	source := dir + "/tone.flac"
	run(t, "-f", "lavfi", "-i", "sine=frequency=997:duration=4", "-af", "volume=0.25", "-c:a", "flac", source)

	before, err := MeasureLoudness(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	quieter := dir + "/quieter.flac"
	if err := SaveTranscodeGain(t.Context(), source, "flac", quieter, -6); err != nil {
		t.Fatal(err)
	}
	after, err := MeasureLoudness(t.Context(), quieter)
	if err != nil {
		t.Fatal(err)
	}

	if diff := after.Integrated - before.Integrated; math.Abs(diff+6) > 0.2 {
		t.Fatalf("loudness moved by %.2f dB, want -6 (before %+v, after %+v)", diff, before, after)
	}
	if diff := after.TruePeak - before.TruePeak; math.Abs(diff+6) > 0.2 {
		t.Fatalf("true peak moved by %.2f dB, want -6", diff)
	}
}
