package covers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/pocketbase/pocketbase/tools/filesystem"
)

const MaxImageBytes = 10 << 20

var imageExtensions = map[string]string{
	"image/jpeg":    ".jpg",
	"image/png":     ".png",
	"image/gif":     ".gif",
	"image/webp":    ".webp",
	"image/svg+xml": ".svg",
}

// ErrUnusable marks a download that answered but will never give an image; other failures may succeed on a retry.
var ErrUnusable = errors.New("unusable artwork")

// AllowPrivateHosts lets Download reach loopback and private addresses, which tests serving artwork from a local server need.
var AllowPrivateHosts bool

var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("198.18.0.0/15"),
}

// publicOnly is checked on the address of every connection, so a redirect or a second DNS answer cannot reach a private host.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	ip = ip.Unmap()
	if AllowPrivateHosts || (ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(notPublic, func(p netip.Prefix) bool { return p.Contains(ip) })) {
		return nil
	}
	return fmt.Errorf("%w: %s is not a public address", ErrUnusable, ip)
}

var dialGuard = publicOnly

// downloadClient allows for archive.org being slow to serve Cover Art Archive images.
var downloadClient = &http.Client{Timeout: time.Minute, Transport: guardedTransport()}

func guardedTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   func(network, address string, c syscall.RawConn) error { return dialGuard(network, address, c) },
	}
	transport.DialContext = dialer.DialContext
	// Through a proxy the guard would only see the proxy's address, so the destination is dialed directly.
	transport.Proxy = nil
	return transport
}

func Download(ctx context.Context, rawURL string) (*filesystem.File, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: %q is not an http(s) URL", ErrUnusable, rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/*")
	res, err := downloadClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download artwork: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		err := fmt.Errorf("download artwork: %s answered %s", u.Host, res.Status)
		if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusRequestTimeout && res.StatusCode != http.StatusTooManyRequests {
			err = fmt.Errorf("%w: %w", ErrUnusable, err)
		}
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(res.Body, MaxImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("download artwork: %w", err)
	}
	if len(data) > MaxImageBytes {
		return nil, fmt.Errorf("%w: the image is larger than %d MB", ErrUnusable, MaxImageBytes>>20)
	}

	kind := http.DetectContentType(data)
	if !strings.HasPrefix(kind, "image/") {
		if strings.HasPrefix(res.Header.Get("Content-Type"), "image/svg+xml") && bytes.Contains(data, []byte("<svg")) {
			kind = "image/svg+xml"
		} else {
			return nil, fmt.Errorf("%w: %s did not return an image (%s)", ErrUnusable, u.Host, kind)
		}
	}
	ext, ok := imageExtensions[kind]
	if !ok {
		return nil, fmt.Errorf("%w: unsupported image type %s", ErrUnusable, kind)
	}
	return filesystem.NewFileFromBytes(data, "cover"+ext)
}
