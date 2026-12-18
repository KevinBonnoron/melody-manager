package routes

import "testing"

func TestSpeakerFormat(t *testing.T) {
	for _, tc := range []struct {
		native       string
		normalize    bool
		format, mime string
	}{
		{"", false, "mp3", "audio/mpeg"},
		{"flac", false, "", "audio/flac"},
		{"flac", true, "mp3", "audio/mpeg"},
		{"", true, "mp3", "audio/mpeg"},
	} {
		format, mime := speakerFormat(tc.native, tc.normalize)
		if format != tc.format || mime != tc.mime {
			t.Errorf("speakerFormat(%q, %v) = %q, %q; want %q, %q", tc.native, tc.normalize, format, mime, tc.format, tc.mime)
		}
	}
}
