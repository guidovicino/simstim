package feeds

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestIsPublic(t *testing.T) {
	cases := map[string]bool{
		"93.184.215.14":       true,
		"2606:2800:21f::1":    true,
		"10.1.2.3":            false,
		"172.16.0.1":          false,
		"192.168.1.1":         false,
		"127.0.0.1":           false,
		"169.254.169.254":     false,
		"100.100.1.1":         false,
		"0.0.0.0":             false,
		"224.0.0.1":           false,
		"::1":                 false,
		"::":                  false,
		"fe80::1":             false,
		"fd00::1":             false,
		"ff02::1":             false,
		"::ffff:192.168.1.1":  false,
		"::ffff:93.184.215.1": true,
		"0.1.2.3":             false,
		"192.0.0.8":           false,
		"192.0.1.1":           true,
		"192.0.2.1":           false,
		"192.88.99.1":         false,
		"198.17.255.255":      true,
		"198.18.0.1":          false,
		"198.19.255.255":      false,
		"198.20.0.1":          true,
		"198.51.100.1":        false,
		"203.0.113.1":         false,
		"240.0.0.1":           false,
		"255.255.255.255":     false,
		"64:ff9b::a01:203":    false, // NAT64 of 10.1.2.3
		"64:ff9b::7f00:1":     false, // NAT64 of 127.0.0.1
		"64:ff9b::5db8:d70e":  true,  // NAT64 of 93.184.215.14
		"64:ff9b:1::1":        false,
		"100::1":              false,
		"2001::1":             false,
		"2001:db8::1":         false,
		"2001:4860::8888":     true,
		"2002:a01:203::1":     false,
		"3fff::1":             false,
		"fec0::1":             false,
		"::a01:203":           false,
	}
	for s, want := range cases {
		if got := isPublic(netip.MustParseAddr(s).Unmap()); got != want {
			t.Errorf("isPublic(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestOnLocalNetwork(t *testing.T) {
	var addrs []net.Addr
	for _, s := range []string{"192.168.1.24/24", "fe80::1/64", "2a01:e11:1:2::24/64", "2a01:e11:1:3::5/128", "2a01:e22::1/56"} {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, &net.IPNet{IP: ip, Mask: n.Mask})
	}
	cases := map[string]bool{
		"2a01:e11:1:2::24":     true, // this machine
		"2a01:e11:1:2::99":     true, // a neighbour
		"2a01:e11:1:3::99":     true, // a neighbour, with a DHCPv6 address here
		"2a01:e22:0:ff::1":     true, // inside the /56
		"2a01:e11:1:4::1":      false,
		"2a01:e22:0:100::1":    false,
		"2606:4700:4700::1111": false,
	}
	for s, want := range cases {
		if got := onLocalNetwork(netip.MustParseAddr(s), addrs); got != want {
			t.Errorf("onLocalNetwork(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestClientRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	_, err := RSS{Client: NewClient(false)}.Fetch(context.Background(), Feed{URL: srv.URL})
	if !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("err = %v, want %v", err, ErrBlockedAddress)
	}

	resp, err := NewClient(true).Get(srv.URL)
	if err != nil {
		t.Fatalf("allowPrivate: %v", err)
	}
	resp.Body.Close()
}

func TestClientLimitsRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Path+"x", http.StatusFound)
	}))
	defer srv.Close()

	_, err := NewClient(true).Get(srv.URL + "/")
	if err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Errorf("err = %v", err)
	}
}

// TestClientUsesHTTP1 checks that the client stays on HTTP/1.1 even when
// the server offers HTTP/2, as Hacker News refuses Go's HTTP/2 client.
func TestClientUsesHTTP1(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(r.Proto))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	// Trust the test certificate without replacing the client's own TLS
	// settings, which are what decides the protocol offered.
	c := NewClient(true)
	tr := c.Transport.(*http.Transport)
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.RootCAs = x509.NewCertPool()
	tr.TLSClientConfig.RootCAs.AddCert(srv.Certificate())
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "HTTP/1.1" {
		t.Errorf("server saw %q, want HTTP/1.1", body)
	}
}
