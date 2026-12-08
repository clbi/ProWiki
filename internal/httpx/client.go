package httpx

import (
	"errors"
	"net"
	"net/http"
	"syscall"
	"time"
)

// ErrPrivateAddress is returned for a URL that resolves to a private address.
var ErrPrivateAddress = errors.New("the URL resolves to a private or loopback address")

// NewOutboundClient returns a client for URLs that users or other systems
// choose. Unless allowPrivate is set it refuses private, loopback and
// link-local addresses, so such URLs cannot probe the internal network. It
// does not follow redirects, which could lead to such an address.
func NewOutboundClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !allowPrivate {
		dialer.Control = RefuseNonPublic
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = dialer.DialContext
	tr.Proxy = nil // the address check must see the real target
	return &http.Client{Timeout: timeout, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// sharedRanges are address ranges that are not public although net.IP does
// not call them private: carrier-grade NAT (RFC 6598), which can hold
// internal services on some networks, and NAT64 (RFC 6052), which reaches
// IPv4 addresses, private ones included, from IPv6.
var sharedRanges = []*net.IPNet{mustCIDR("100.64.0.0/10"), mustCIDR("64:ff9b::/96"), mustCIDR("64:ff9b:1::/48")}

func mustCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// NonPublic reports whether ip is not a public unicast address: loopback,
// private, link-local, carrier-grade NAT, NAT64, unspecified or multicast.
func NonPublic(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	for _, n := range sharedRanges {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// RefuseNonPublic is a net.Dialer Control function that refuses to connect
// to an address NonPublic reports, after DNS resolution, so a host name
// cannot point outbound connections at the internal network.
func RefuseNonPublic(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if NonPublic(net.ParseIP(host)) {
		return ErrPrivateAddress
	}
	return nil
}
