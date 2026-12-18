package feeds

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// UserAgent identifies simstim to the sites it fetches.
const UserAgent = "simstim (+https://github.com/guidovicino/simstim)"

const (
	fetchTimeout = 20 * time.Second
	maxRedirects = 5
)

// ErrBlockedAddress is returned when a feed resolves to an address simstim
// refuses to connect to.
var ErrBlockedAddress = errors.New("blocked address")

// sharedAddressSpace is 100.64.0.0/10 (RFC 6598), used by carrier-grade NAT
// and overlay networks such as Tailscale; it is private in practice.
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// NewClient returns the HTTP client used to fetch feeds. Unless allowPrivate
// is set, it refuses to connect to private, loopback, link-local, multicast
// and unspecified addresses. The check runs on the resolved address of every
// connection, so it also covers redirects and DNS answers that change.
// Proxy environment variables are ignored: simstim always connects directly.
// It speaks HTTP/1.1 only: some sites, Hacker News among them, refuse Go's
// HTTP/2 client with a 419 while serving the same request over HTTP/1.1, and
// a feed fetched once a minute gains nothing from HTTP/2.
func NewClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowPrivate {
		dialer.Control = refusePrivate
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dialer.DialContext
	// Clone copies a TLS config that already offers h2 in ALPN; drop it so
	// the server is not told HTTP/2 is welcome.
	transport.TLSClientConfig = nil
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	return &http.Client{
		Transport: transport,
		Timeout:   fetchTimeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("more than %d redirects", maxRedirects)
			}
			return nil
		},
	}
}

func refusePrivate(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if ip := ap.Addr().Unmap(); !isPublic(ip) {
		return fmt.Errorf("%w %s", ErrBlockedAddress, ip)
	}
	return nil
}

func isPublic(ip netip.Addr) bool {
	return !(ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || sharedAddressSpace.Contains(ip))
}
