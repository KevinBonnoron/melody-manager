package egress

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestPublicOnlyAnswersPerAddress(t *testing.T) {
	for address, public := range map[string]bool{
		"93.184.216.34:443":            true,
		"[2606:2800:220:1::1]:80":      true,
		"127.0.0.1:80":                 false,
		"[::1]:80":                     false,
		"10.0.0.5:80":                  false,
		"172.16.3.4:80":                false,
		"192.168.1.1:80":               false,
		"169.254.169.254:80":           false,
		"192.0.0.192:80":               false,
		"100.100.100.200:80":           false,
		"[fd00:ec2::254]:80":           false,
		"[fe80::1]:80":                 false,
		"[fd00::1]:80":                 false,
		"100.64.0.1:80":                false,
		"0.0.0.0:80":                   false,
		"[::]:80":                      false,
		"[::ffff:127.0.0.1]:80":        false,
		"[64:ff9b::a9fe:a9fe]:80":      false,
		"[2002:c0a8:101::1]:80":        false,
		"224.0.0.1:80":                 false,
		"255.255.255.255:80":           false,
		"[fe80::1%eth0]:80":            false,
		"[::ffff:93.184.216.34]:443":   true,
		"[2a00:1450:4007:80e::200e]:1": true,
	} {
		err := PublicOnly("tcp", address, nil)
		if (err == nil) != public {
			t.Errorf("%s: err = %v, want public = %v", address, err, public)
		}
		if err != nil && !errors.Is(err, ErrNotPublic) {
			t.Errorf("%s: err = %v, want ErrNotPublic", address, err)
		}
	}
}

// only lets the given servers through and decides on everything else as PublicOnly does.
func only(servers ...*httptest.Server) Control {
	allowed := map[string]bool{}
	for _, s := range servers {
		allowed[s.Listener.Addr().String()] = true
	}
	return func(network, address string, c syscall.RawConn) error {
		if allowed[address] {
			return nil
		}
		return PublicOnly(network, address, c)
	}
}

func through(t *testing.T, control Control, base *http.Transport) *http.Client {
	t.Helper()
	proxy := httptest.NewServer(Proxy(control))
	t.Cleanup(proxy.Close)
	u, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := base.Clone()
	transport.Proxy = http.ProxyURL(u)
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func counting(hits *atomic.Int32, body string) *httptest.Server {
	return httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(body))
	}))
}

func TestProxyRefusesWhatControlRefuses(t *testing.T) {
	var hits atomic.Int32
	plain := counting(&hits, "inside")
	plain.Start()
	defer plain.Close()
	tls := counting(&hits, "inside")
	tls.StartTLS()
	defer tls.Close()

	for _, c := range []struct {
		name   string
		server *httptest.Server
	}{{"plain request", plain}, {"CONNECT tunnel", tls}} {
		res, err := through(t, PublicOnly, tls.Client().Transport.(*http.Transport)).Get(c.server.URL)
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("%s: status %d, want 403", c.name, res.StatusCode)
			}
		}
	}
	if hits.Load() != 0 {
		t.Fatal("a loopback server was asked")
	}
}

func TestProxyCarriesWhatControlAllows(t *testing.T) {
	var hits atomic.Int32
	plain := counting(&hits, "plain")
	plain.Start()
	defer plain.Close()
	tls := counting(&hits, "tunnelled")
	tls.StartTLS()
	defer tls.Close()

	client := through(t, only(plain, tls), tls.Client().Transport.(*http.Transport))
	for _, s := range []*httptest.Server{plain, tls} {
		res, err := client.Get(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK || len(body) == 0 {
			t.Errorf("%s: status %d, body %q", s.URL, res.StatusCode, body)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2", hits.Load())
	}
}

func TestProxyDecidesAgainOnEveryRedirect(t *testing.T) {
	var hits atomic.Int32
	target := counting(&hits, "inside")
	target.Start()
	defer target.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer front.Close()

	res, err := through(t, only(front), http.DefaultTransport.(*http.Transport)).Get(front.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("status %d, want the redirect target refused with 403", res.StatusCode)
	}
	if hits.Load() != 0 {
		t.Fatal("the redirect target was asked")
	}
}

func TestProxyDoesNotTellWhereItRefused(t *testing.T) {
	res, err := through(t, PublicOnly, http.DefaultTransport.(*http.Transport)).Get("http://localhost:1/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if strings.Contains(string(body), "127.0.0.1") || strings.Contains(string(body), "::1") {
		t.Errorf("the refusal names the address: %q", body)
	}
}
