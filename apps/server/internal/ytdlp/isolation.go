package ytdlp

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"sync"
	"time"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
)

// launcher builds the command that runs program with args, wired to the egress proxy.
//
// yt-dlp resolves names and follows redirects itself, so no check of a URL beforehand holds by
// the time it connects; the proxy decides on each connection. Where the system allows it, the
// process also has no other way out than the proxy, so a connection that skips --proxy (a
// subprocess, a library that ignores it) finds nothing to connect to rather than the network.
type launcher func(ctx context.Context, program string, args []string) (*exec.Cmd, error)

// launch is chosen once, on first use, and held: a run never decides for itself whether to be isolated.
var launch = sync.OnceValue(choose)

// Prepare settles how yt-dlp runs and logs it, so the choice is known at startup rather than on the first import.
func Prepare() { launch() }

func choose() launcher {
	isolate, err := isolated(egress.PublicOnly)
	if err != nil {
		slog.Warn("yt-dlp runs behind the egress proxy only, without a network namespace", "reason", err)
		return viaProxy
	}

	slog.Info("yt-dlp runs in a network namespace whose only way out is the egress proxy")
	return isolate
}

var proxyURL = sync.OnceValues(func() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("start the yt-dlp proxy: %w", err)
	}
	serveProxy(ln, egress.PublicOnly)
	return "http://" + ln.Addr().String(), nil
})

func viaProxy(ctx context.Context, program string, args []string) (*exec.Cmd, error) {
	url, err := proxyURL()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, program, append([]string{"--proxy", url}, args...)...), nil
}

func serveProxy(ln net.Listener, control egress.Control) {
	srv := &http.Server{Handler: egress.Proxy(control), ReadHeaderTimeout: 30 * time.Second}
	go func() { _ = srv.Serve(ln) }()
}
