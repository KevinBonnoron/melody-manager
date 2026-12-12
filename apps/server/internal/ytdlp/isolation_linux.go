//go:build linux

package ytdlp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
)

// Isolation re-executes the server as a helper that lives in a fresh user and network
// namespace. The namespace has a loopback and nothing else; the helper listens on that loopback
// and hands each connection to the egress proxy over a unix socket, which is a file and so
// crosses namespaces, then runs yt-dlp pointed at that listener.
//
// The user namespace maps the server's own uid and gid to themselves, so what yt-dlp writes
// belongs to the same owner as before.
const (
	helperEnv    = "MELODY_YTDLP_NETNS_HELPER"
	helperFailed = 125
)

// The helper is this very binary, which every program importing the package can be: a test
// binary or the server answers here before it parses a flag or opens a database.
func init() {
	sock, ok := os.LookupEnv(helperEnv)
	if !ok {
		return
	}
	_ = os.Unsetenv(helperEnv)
	os.Exit(helper(sock))
}

// isolated serves control's proxy on a private unix socket and proves, with a helper that
// really is started, that the namespace and the bridge work, so a system that cannot do it is
// known before the first run rather than found out by it.
func isolated(parent context.Context, control egress.Control) (launcher, func() error, error) {
	dir, err := os.MkdirTemp("", "melody-ytdlp-")
	if err != nil {
		return nil, nil, err
	}

	sock := filepath.Join(dir, "proxy.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		_ = os.Remove(dir)
		return nil, nil, err
	}
	cleanup := func() error {
		// Closing a Unix listener unlinks the socket it created.
		return errors.Join(ln.Close(), os.Remove(dir))
	}
	serveProxy(ln, control)

	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	if out, err := helperCommand(ctx, sock, "probe").CombinedOutput(); err != nil {
		_ = cleanup()
		if said := strings.TrimSpace(string(out)); said != "" {
			return nil, nil, fmt.Errorf("%w: %s", err, said)
		}
		return nil, nil, err
	}

	return func(ctx context.Context, program string, args []string) (*exec.Cmd, error) {
		path, err := exec.LookPath(program)
		if err != nil {
			return nil, err
		}
		return helperCommand(ctx, sock, "run", append([]string{path}, args...)...), nil
	}, cleanup, nil
}

func helperCommand(ctx context.Context, sock, mode string, args ...string) *exec.Cmd {
	uid, gid := os.Getuid(), os.Getgid()
	cmd := exec.CommandContext(ctx, "/proc/self/exe", append([]string{mode}, args...)...)
	cmd.Env = append(proxiedEnv(), helperEnv+"="+sock)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:                 syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET,
		UidMappings:                []syscall.SysProcIDMap{{ContainerID: uid, HostID: uid, Size: 1}},
		GidMappings:                []syscall.SysProcIDMap{{ContainerID: gid, HostID: gid, Size: 1}},
		GidMappingsEnableSetgroups: false,
		// Bringing the loopback up takes it; the helper gives it up before yt-dlp starts.
		AmbientCaps: []uintptr{unix.CAP_NET_ADMIN},
		Pdeathsig:   syscall.SIGKILL,
	}
	return cmd
}

func helper(sock string) int {
	// The thread that starts yt-dlp is the one whose death Pdeathsig reports.
	runtime.LockOSThread()

	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "yt-dlp network namespace:", err)
		return helperFailed
	}

	if len(os.Args) < 2 {
		return fail(errors.New("no mode given"))
	}
	if err := loopbackUp(); err != nil {
		return fail(fmt.Errorf("bring the loopback up: %w", err))
	}
	if err := onlyLoopback(); err != nil {
		return fail(err)
	}
	// UID 0 otherwise regains capabilities from the bounding set on exec.
	if os.Geteuid() == 0 {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, unix.CAP_NET_ADMIN, 0, 0, 0); err != nil {
			return fail(fmt.Errorf("drop CAP_NET_ADMIN from bounding set: %w", err))
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fail(fmt.Errorf("prevent privilege gains: %w", err))
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capset(&header, &caps[0]); err != nil {
		return fail(fmt.Errorf("drop capabilities: %w", err))
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	go bridge(ln, sock)
	proxy := "http://" + ln.Addr().String()

	switch os.Args[1] {
	case "probe":
		if err := probeBridge(proxy); err != nil {
			return fail(err)
		}
		return 0
	case "run":
		if len(os.Args) < 3 {
			return fail(errors.New("no program given"))
		}
		return execute(proxy, os.Args[2], os.Args[3:])
	}
	return fail(fmt.Errorf("unknown mode %q", os.Args[1]))
}

type ifreq struct {
	name  [syscall.IFNAMSIZ]byte
	flags uint16
	_     [22]byte
}

func loopbackUp() error {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)

	var req ifreq
	copy(req.name[:], "lo")
	for _, op := range []uintptr{syscall.SIOCGIFFLAGS, syscall.SIOCSIFFLAGS} {
		if op == syscall.SIOCSIFFLAGS {
			req.flags |= syscall.IFF_UP
		}
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), op, uintptr(unsafe.Pointer(&req))); errno != 0 {
			return errno
		}
	}
	return nil
}

// onlyLoopback refuses to run yt-dlp anywhere that is not the empty namespace asked for.
func onlyLoopback() error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback == 0 {
			return fmt.Errorf("the namespace has an interface besides the loopback: %s", iface.Name)
		}
	}
	return nil
}

// bridge hands every connection made to ln to the proxy behind sock, as bytes: the proxy
// protocol is spoken between yt-dlp and the proxy, and passes through untouched.
func bridge(ln net.Listener, sock string) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			upstream, err := net.Dial("unix", sock)
			if err != nil {
				return
			}
			defer upstream.Close()

			done := make(chan struct{}, 2)
			pipe := func(dst, src net.Conn) {
				_, _ = io.Copy(dst, src)
				if half, ok := dst.(interface{ CloseWrite() error }); ok {
					_ = half.CloseWrite()
				}
				done <- struct{}{}
			}
			go pipe(upstream, conn)
			go pipe(conn, upstream)
			<-done
			<-done
		}()
	}
}

// probeBridge asks the proxy, through the namespace's own listener, for an address nothing
// serves: only the proxy answers 403 or 502 to that, so it proves the whole way round without
// needing the internet.
func probeBridge(proxy string) error {
	proxyURL, err := url.Parse(proxy)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	resp, err := client.Get("http://127.0.0.1:9/")
	if err != nil {
		return fmt.Errorf("reach the proxy through the bridge: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusBadGateway {
		return fmt.Errorf("something other than the proxy answered %s", resp.Status)
	}
	return nil
}

// execute runs program with the proxy as its only way out and gives back how it ended:
// output and input are the helper's own, so the caller sees what yt-dlp itself would have shown.
func execute(proxy, program string, args []string) int {
	cmd := exec.Command(program, append([]string{"--proxy", proxy}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}

	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "yt-dlp network namespace:", err)
		return helperFailed
	}
	go func() {
		for sig := range signals {
			_ = cmd.Process.Signal(sig)
		}
	}()

	err := cmd.Wait()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit):
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exit.ExitCode()
	}
	fmt.Fprintln(os.Stderr, "yt-dlp network namespace:", err)
	return helperFailed
}
