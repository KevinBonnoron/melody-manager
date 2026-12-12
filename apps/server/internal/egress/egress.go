// Package egress keeps the server's outbound connections to public addresses, so a link from
// outside cannot turn it into a way into the network it sits on.
package egress

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// ErrNotPublic marks a connection refused because of where it was going.
var ErrNotPublic = errors.New("not a public address")

// Control decides on one connection, given the address it is about to be made to.
type Control func(network, address string, c syscall.RawConn) error

var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	// These carry an IPv4 address inside, which a translator or relay may deliver privately.
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"),
}

// Public says whether ip is reachable by anyone on the internet rather than only from where the server sits.
func Public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(notPublic, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// PublicOnly is a Control run on the address of every connection, after the name is resolved, so
// neither a redirect nor a second DNS answer reaches a private host.
func PublicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if !Public(ip) {
		return fmt.Errorf("%w: %s", ErrNotPublic, ip.Unmap())
	}
	return nil
}

// Dialer dials whatever control lets through.
func Dialer(control Control) *net.Dialer {
	return &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: control}
}

// Transport makes requests over connections control lets through.
func Transport(control Control) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = Dialer(control).DialContext
	// Through a proxy control would only see the proxy's address, so the destination is dialed directly.
	transport.Proxy = nil
	return transport
}
