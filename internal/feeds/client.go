package feeds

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

// UserAgent identifies simstim to the sites it fetches.
const UserAgent = "simstim (+https://github.com/guidovicino/simstim)"

const (
	fetchTimeout = 20 * time.Second
	maxRedirects = 5
)

// ErrBlockedAddress is returned when a feed resolves to an address simstim
// refuses to connect to.
var ErrBlockedAddress = errors.New("blocked address")

// Reserved blocks the netip predicates do not cover. The first two are the
// ones that reach real machines: "this network" and carrier-grade NAT, which
// overlay networks such as Tailscale also use.
var reserved = prefixes(
	"0.0.0.0/8",       // this network (RFC 791)
	"100.64.0.0/10",   // shared address space (RFC 6598)
	"192.0.0.0/24",    // IETF protocol assignments (RFC 6890)
	"192.0.2.0/24",    // documentation (RFC 5737)
	"192.88.99.0/24",  // 6to4 relays, deprecated (RFC 7526)
	"198.18.0.0/15",   // benchmarking (RFC 2544)
	"198.51.100.0/24", // documentation (RFC 5737)
	"203.0.113.0/24",  // documentation (RFC 5737)
	"240.0.0.0/4",     // future use and broadcast (RFC 1112)
	"2001::/23",       // IETF protocol assignments, Teredo included (RFC 2928)
	"2001:db8::/32",   // documentation (RFC 3849)
	"2002::/16",       // 6to4, which embeds an IPv4 address (RFC 3056)
	"3fff::/20",       // documentation (RFC 9637)
)

var (
	// globalUnicast holds every public IPv6 address assigned so far.
	globalUnicast = netip.MustParsePrefix("2000::/3")
	// nat64 embeds an IPv4 address in its last four bytes (RFC 6052). An
	// IPv6-only host reaches IPv4 sites through it, so the embedded address
	// decides.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// NewClient returns the HTTP client used to fetch feeds. Unless allowPrivate
// is set, it refuses to connect to private, loopback, link-local, multicast
// and reserved addresses, and to IPv6 addresses on this machine's own
// networks, which look public. The check runs on the resolved address of every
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
	ip := ap.Addr().Unmap()
	if !isPublic(ip) {
		return fmt.Errorf("%w %s", ErrBlockedAddress, ip)
	}
	if ip.Is6() {
		// Read every time: the provider can change the prefix at any moment.
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return fmt.Errorf("%w %s: cannot read the local networks: %v", ErrBlockedAddress, ip, err)
		}
		if onLocalNetwork(ip, addrs) {
			return fmt.Errorf("%w %s: on a local network", ErrBlockedAddress, ip)
		}
	}
	return nil
}

// onLocalNetwork reports whether ip, an IPv6 address, is on the same network
// as one of addrs, the addresses of this machine. A network is at least a
// /64: DHCPv6 hands out single addresses, as /128, from one.
func onLocalNetwork(ip netip.Addr, addrs []net.Addr) bool {
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		local, ok := netip.AddrFromSlice(n.IP)
		if !ok || !local.Unmap().Is6() {
			continue
		}
		ones, _ := n.Mask.Size()
		if netip.PrefixFrom(local, min(ones, 64)).Contains(ip) {
			return true
		}
	}
	return false
}

// isPublic reports whether ip, already unmapped, is an ordinary address on
// the internet.
func isPublic(ip netip.Addr) bool {
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	if ip.Is6() && !globalUnicast.Contains(ip) {
		return false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false
	}
	return !slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })
}
