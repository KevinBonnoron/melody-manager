package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAProbeThatNeverAnswersIsGivenUpOn(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	was := probeTimeout
	t.Cleanup(func() { probeTimeout = was })
	probeTimeout = 200 * time.Millisecond

	start := time.Now()
	if _, err := ProbeDuration(context.Background(), "stalled.flac"); err == nil {
		t.Fatal("a probe that never answered reported a duration")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("the probe held its caller for %v", elapsed)
	}
}
