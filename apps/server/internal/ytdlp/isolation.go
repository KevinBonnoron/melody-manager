package ytdlp

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
)

// launcher builds the command that runs program with args, wired to the egress proxy.
//
// yt-dlp resolves names and follows redirects itself, so no check of a URL beforehand holds by
// the time it connects; the proxy decides on each connection. Where the system allows it,
// the process also has no direct route to the host network.
type launcher func(ctx context.Context, program string, args []string) (*exec.Cmd, error)

type launcherState struct {
	ctx     context.Context
	cancel  context.CancelFunc
	start   sync.Once
	ready   chan struct{}
	command launcher
	cleanup func() error
	release sync.Once
}

func newLauncherState() *launcherState {
	ctx, cancel := context.WithCancel(context.Background())
	return &launcherState{ctx: ctx, cancel: cancel, ready: make(chan struct{})}
}

var launch = newLauncherState()

func Prepare() { launch.prepare() }

func (s *launcherState) prepare() {
	s.start.Do(func() {
		if s.ctx.Err() != nil {
			return
		}
		go func() {
			s.command, s.cleanup = choose(s.ctx)
			close(s.ready)
			// Shutdown may have returned while the probe was finishing.
			if s.ctx.Err() != nil {
				s.closeProxy()
			}
		}()
	})
}

func (s *launcherState) wait(ctx context.Context) (launcher, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.prepare()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	case <-s.ready:
		return s.command, s.ctx.Err()
	}
}

func Shutdown() { launch.shutdown() }

func (s *launcherState) shutdown() {
	s.cancel()
	select {
	case <-s.ready:
		s.closeProxy()
	default:
	}
}

func (s *launcherState) closeProxy() {
	s.release.Do(func() {
		if s.cleanup != nil {
			if err := s.cleanup(); err != nil {
				slog.Warn("could not remove the yt-dlp proxy socket directory", "error", err)
			}
		}
	})
}

func choose(ctx context.Context) (launcher, func() error) {
	isolate, cleanup, err := isolated(ctx, egress.PublicOnly)
	if ctx.Err() != nil {
		return nil, cleanup
	}
	if err != nil {
		slog.Warn("yt-dlp runs behind the egress proxy only, without a network namespace", "reason", err)
		return viaProxy, nil
	}

	slog.Info("yt-dlp runs in a network namespace behind the egress proxy")
	return isolate, cleanup
}

var (
	proxyMu   sync.Mutex
	proxyAddr string
)

// proxyURL starts the proxy on first use. Only a proxy that started is kept: a listener that
// failed for want of descriptors is tried again by the next run rather than failing every run after.
func proxyURL() (string, error) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	if proxyAddr != "" {
		return proxyAddr, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("start the yt-dlp proxy: %w", err)
	}
	serveProxy(ln, egress.PublicOnly)
	proxyAddr = "http://" + ln.Addr().String()
	return proxyAddr, nil
}

func viaProxy(ctx context.Context, program string, args []string) (*exec.Cmd, error) {
	url, err := proxyURL()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, program, append([]string{"--proxy", url}, args...)...)
	cmd.Env = proxiedEnv()
	return cmd, nil
}

// proxiedEnv is the server's environment without no_proxy: yt-dlp hands its proxy to ffmpeg
// as http_proxy, and ffmpeg would connect directly to any host no_proxy names.
func proxiedEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return strings.EqualFold(name, "no_proxy")
	})
}

func serveProxy(ln net.Listener, control egress.Control) {
	srv := &http.Server{Handler: egress.Proxy(control), ReadHeaderTimeout: 30 * time.Second}
	go func() { _ = srv.Serve(ln) }()
}
