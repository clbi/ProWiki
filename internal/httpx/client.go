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
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
				return ErrPrivateAddress
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = dialer.DialContext
	tr.Proxy = nil // the address check must see the real target
	return &http.Client{Timeout: timeout, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
