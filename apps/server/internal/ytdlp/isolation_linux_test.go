//go:build linux

package ytdlp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
)

const fakeEnv = "MELODY_TEST_FAKE_YTDLP"

// TestMain lets the test binary stand in for yt-dlp: the helper runs whatever path it is given,
// and a program that is itself the one under test can say what it saw from inside the namespace.
func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeEnv); mode != "" {
		os.Exit(fakeYtdlp(mode))
	}
	os.Exit(m.Run())
}

type fakeReport struct {
	UID        int
	NetAdmin   bool
	Interfaces []string
	Direct     map[string]string
	Via        map[string]string
}

func fakeYtdlp(mode string) int {
	switch mode {
	case "check-loopback":
		if err := loopbackUp(); err != nil {
			if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
				return loopbackDenied
			}
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case "exit3":
		fmt.Fprintln(os.Stderr, "ERROR: [youtube] dQw4w9WgXcQ: refused")
		return 3
	case "sleep":
		time.Sleep(time.Minute)
		return 0
	}

	var proxy string
	for i, arg := range os.Args {
		if arg == "--proxy" && i+1 < len(os.Args) {
			proxy = os.Args[i+1]
		}
	}
	proxyURL, err := url.Parse(proxy)
	if err != nil || proxy == "" {
		fmt.Fprintln(os.Stderr, "no proxy passed")
		return 2
	}

	report := fakeReport{UID: os.Getuid(), Direct: map[string]string{}, Via: map[string]string{}}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capget(&header, &caps[0]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	report.NetAdmin = (caps[0].Effective|caps[0].Permitted|caps[0].Inheritable)&(1<<unix.CAP_NET_ADMIN) != 0
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		report.Interfaces = append(report.Interfaces, iface.Name)
	}
	for _, addr := range strings.Fields(os.Getenv("MELODY_TEST_DIRECT")) {
		conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err != nil {
			report.Direct[addr] = "error: " + err.Error()
			continue
		}
		conn.Close()
		report.Direct[addr] = "connected"
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	for _, target := range strings.Fields(os.Getenv("MELODY_TEST_VIA")) {
		resp, err := client.Get(target)
		if err != nil {
			report.Via[target] = "error: " + err.Error()
			continue
		}
		resp.Body.Close()
		report.Via[target] = fmt.Sprint(resp.StatusCode)
	}

	_ = json.NewEncoder(os.Stdout).Encode(report)
	return 0
}

const loopbackDenied = 77

// Some hosts allow CLONE_NEWNET but deny network administration inside it.
func checkNamespaceSupport(t *testing.T) {
	t.Helper()
	uid, gid := os.Getuid(), os.Getgid()
	cmd := exec.CommandContext(t.Context(), "/proc/self/exe")
	cmd.Env = append(os.Environ(), fakeEnv+"=check-loopback")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:                 syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
		UidMappings:                []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}},
		GidMappings:                []syscall.SysProcIDMap{{ContainerID: gid, HostID: gid, Size: 1}},
		GidMappingsEnableSetgroups: false,
		AmbientCaps:                []uintptr{unix.CAP_NET_ADMIN},
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == loopbackDenied {
			t.Skip("host denies bringing up loopback in a new network namespace")
		}
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) ||
			errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.ENOSPC) {
			t.Skipf("cannot create user and network namespaces: %v", err)
		}
		t.Fatalf("check namespace support: %v: %s", err, out)
	}
}

func isolatedLauncher(t *testing.T, control egress.Control) launcher {
	t.Helper()
	checkNamespaceSupport(t)
	dir, err := os.MkdirTemp("", "mm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
	l, cleanup, err := isolated(t.Context(), control)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Errorf("expected empty proxy temp directory after shutdown, got %v, %v", entries, err)
		}
	})
	return l
}

func allowAll(string, string, syscall.RawConn) error { return nil }

func runFake(t *testing.T, l launcher, mode string, env map[string]string) ([]byte, error) {
	t.Helper()
	t.Setenv(fakeEnv, mode)
	for k, v := range env {
		t.Setenv(k, v)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := l(t.Context(), self, []string{"--version"})
	if err != nil {
		t.Fatal(err)
	}
	return cmd.Output()
}

func hostAddresses(t *testing.T) []string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, addr := range addrs {
		if ipnet, ok := addr.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
			out = append(out, ipnet.IP.String())
		}
	}
	return out
}

func TestNamespaceReachesTheProxyAndNothingElse(t *testing.T) {
	var accepted atomic.Int32
	bypass, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bypass.Close() })
	go func() {
		for {
			conn, err := bypass.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			conn.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(bypass.Addr().String())
	direct := []string{"127.0.0.1:" + port}
	for _, host := range hostAddresses(t) {
		direct = append(direct, net.JoinHostPort(host, port))
	}

	var hits atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) })
	plain, secure := httptest.NewServer(handler), httptest.NewTLSServer(handler)
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)

	report := func(t *testing.T, l launcher, via ...string) fakeReport {
		t.Helper()
		out, err := runFake(t, l, "report", map[string]string{
			"MELODY_TEST_DIRECT": strings.Join(direct, " "),
			"MELODY_TEST_VIA":    strings.Join(via, " "),
		})
		if err != nil {
			t.Fatalf("run: %v (%s)", err, out)
		}
		var r fakeReport
		if err := json.Unmarshal(out, &r); err != nil {
			t.Fatalf("report %q: %v", out, err)
		}
		return r
	}

	t.Run("a connection that skips the proxy goes nowhere", func(t *testing.T) {
		r := report(t, isolatedLauncher(t, allowAll))
		if len(r.Interfaces) != 1 || r.Interfaces[0] != "lo" {
			t.Errorf("interfaces = %v, want the loopback alone", r.Interfaces)
		}
		if r.UID != os.Getuid() {
			t.Errorf("uid = %d, want the server's %d", r.UID, os.Getuid())
		}
		if r.NetAdmin {
			t.Error("yt-dlp retained CAP_NET_ADMIN")
		}
		for _, addr := range direct {
			if got := r.Direct[addr]; !strings.HasPrefix(got, "error:") {
				t.Errorf("direct %s = %q, want a failure", addr, got)
			}
		}
		if n := accepted.Load(); n != 0 {
			t.Errorf("the listener the proxy was bypassed for accepted %d connections", n)
		}
	})

	t.Run("an allowed target is reached through the bridge", func(t *testing.T) {
		r := report(t, isolatedLauncher(t, allowAll), plain.URL, secure.URL)
		for _, target := range []string{plain.URL, secure.URL} {
			if got := r.Via[target]; got != "200" {
				t.Errorf("via %s = %q, want 200", target, got)
			}
		}
		if n := hits.Load(); n != 2 {
			t.Errorf("the allowed servers saw %d requests, want 2", n)
		}
	})

	t.Run("a refused target is refused through the bridge", func(t *testing.T) {
		hits.Store(0)
		targets := []string{
			plain.URL,
			secure.URL,
			"http://169.254.169.254/latest/meta-data/",
			"https://169.254.169.254/latest/meta-data/",
		}
		r := report(t, isolatedLauncher(t, egress.PublicOnly), targets...)
		for _, target := range targets {
			got := r.Via[target]
			if got != "403" && !strings.Contains(got, "Forbidden") {
				t.Errorf("via %s = %q, want a 403", target, got)
			}
		}
		if n := hits.Load(); n != 0 {
			t.Errorf("a refused target was contacted %d times", n)
		}
	})
}

func TestNamespaceKeepsHowTheRunEnded(t *testing.T) {
	l := isolatedLauncher(t, allowAll)

	_, err := runFake(t, l, "exit3", nil)
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("err = %v, want an exit status", err)
	}
	if exit.ExitCode() != 3 {
		t.Errorf("exit code = %d, want 3", exit.ExitCode())
	}
	if !strings.Contains(string(exit.Stderr), "ERROR: [youtube] dQw4w9WgXcQ: refused") {
		t.Errorf("stderr = %q", exit.Stderr)
	}
	if got := lastError(exit.Stderr); got != "refused" {
		t.Errorf("lastError = %q, want refused", got)
	}
}

func TestNamespaceEndsWithTheContext(t *testing.T) {
	l := isolatedLauncher(t, allowAll)
	t.Setenv(fakeEnv, "sleep")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	cmd, err := l(ctx, self, nil)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	if _, err := cmd.Output(); err == nil {
		t.Fatal("a run past its deadline came back without an error")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the run outlived its context by %v", took)
	}
}

func TestNamespaceDoesNotFallBackWhenTheProgramIsMissing(t *testing.T) {
	l := isolatedLauncher(t, allowAll)
	if _, err := l(t.Context(), "melody-no-such-program", nil); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v, want the program not found", err)
	}
}

func TestProxyOnlyPutsTheProxyFirst(t *testing.T) {
	t.Setenv("no_proxy", "127.0.0.1,169.254.169.254")
	t.Setenv("NO_PROXY", "127.0.0.1,169.254.169.254")
	cmd, err := viaProxy(t.Context(), "yt-dlp", []string{"-g", "https://example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd.Args) != 5 || cmd.Args[1] != "--proxy" || !strings.HasPrefix(cmd.Args[2], "http://127.0.0.1:") {
		t.Errorf("args = %v", cmd.Args)
	}
	for _, kv := range cmd.Env {
		if name, _, _ := strings.Cut(kv, "="); strings.EqualFold(name, "no_proxy") {
			t.Errorf("yt-dlp would get %s, letting ffmpeg past the proxy", kv)
		}
	}
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.Cloneflags != 0 {
		t.Error("the fallback must not claim a namespace")
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeEnv, "report")
	targets := []string{"http://169.254.169.254/", "http://127.0.0.1:1/"}
	t.Setenv("MELODY_TEST_VIA", strings.Join(targets, " "))
	cmd, err = viaProxy(t.Context(), self, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var r fakeReport
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		if got := r.Via[target]; got != "403" {
			t.Errorf("via %s = %q, want 403", target, got)
		}
	}
}
