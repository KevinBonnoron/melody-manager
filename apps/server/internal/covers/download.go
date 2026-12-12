package covers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/pocketbase/pocketbase/tools/filesystem"

	"github.com/KevinBonnoron/melody-manager/api/internal/egress"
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

func publicOnly(network, address string, c syscall.RawConn) error {
	if AllowPrivateHosts {
		return nil
	}
	if err := egress.PublicOnly(network, address, c); err != nil {
		return fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	return nil
}

var dialGuard = publicOnly

// downloadClient allows for archive.org being slow to serve Cover Art Archive images.
var downloadClient = &http.Client{Timeout: time.Minute, Transport: guardedTransport()}

func guardedTransport() *http.Transport {
	return egress.Transport(func(network, address string, c syscall.RawConn) error { return dialGuard(network, address, c) })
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
