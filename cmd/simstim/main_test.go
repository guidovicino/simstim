package main

import (
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/guidovicino/simstim/internal/web"
)

func TestServerLimits(t *testing.T) {
	srv := newServer("", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	if srv.WriteTimeout <= web.AddTimeout {
		t.Errorf("WriteTimeout %s would cut off api/feeds, which may take %s", srv.WriteTimeout, web.AddTimeout)
	}
	if srv.ReadTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Error("ReadTimeout and IdleTimeout must be set")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()
	for size, want := range map[int]int{
		16 << 10:  http.StatusOK, // the page's four cookies, full
		128 << 10: http.StatusRequestHeaderFieldsTooLarge,
	} {
		req, _ := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/", nil)
		req.Header.Set("Cookie", "feeds="+strings.Repeat("x", size))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%d bytes of cookies: %v", size, err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%d bytes of cookies: %d, want %d", size, resp.StatusCode, want)
		}
	}
}
