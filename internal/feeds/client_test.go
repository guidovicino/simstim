package feeds

import (
	"context"
	"errors"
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
	}
	for s, want := range cases {
		if got := isPublic(netip.MustParseAddr(s).Unmap()); got != want {
			t.Errorf("isPublic(%s) = %v, want %v", s, got, want)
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
