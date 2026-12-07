package feeds

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/guidovicino/simstim/internal/config"
)

const rss = `<?xml version="1.0"?>
<rss version="2.0"><channel>
  <title>Example</title><link>https://example.com/</link>
  <item><title>First
    story</title><link>https://example.com/1</link></item>
  <item><title></title><link>https://example.com/untitled</link></item>
  <item><title>Second story</title><link>https://example.com/2</link></item>
</channel></rss>`

// server serves rss with an ETag, and fails with 500 while broken is set.
func server(t *testing.T, broken *atomic.Bool, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if broken.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Write([]byte(rss))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRefresh(t *testing.T) {
	var broken atomic.Bool
	var hits atomic.Int32
	srv := server(t, &broken, &hits)
	store := NewStore([]config.Feed{{Name: "Example", URL: srv.URL}}, srv.Client())
	ctx := context.Background()

	store.Refresh(ctx)
	got := store.Sections()[0]
	if got.Err != "" {
		t.Fatalf("unexpected error: %s", got.Err)
	}
	if got.Site != "https://example.com/" {
		t.Errorf("site = %q", got.Site)
	}
	want := []Item{
		{Title: "First story", Link: "https://example.com/1"},
		{Title: "Second story", Link: "https://example.com/2"},
	}
	if len(got.Items) != len(want) {
		t.Fatalf("items = %+v", got.Items)
	}
	for i := range want {
		if got.Items[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got.Items[i], want[i])
		}
	}

	t.Run("not modified keeps items", func(t *testing.T) {
		store.Refresh(ctx)
		if s := store.Sections()[0]; len(s.Items) != 2 || s.Err != "" {
			t.Errorf("after 304: %+v", s)
		}
	})

	t.Run("failure keeps items and reports error", func(t *testing.T) {
		broken.Store(true)
		store.Refresh(ctx)
		s := store.Sections()[0]
		if len(s.Items) != 2 {
			t.Errorf("items lost after failure: %+v", s.Items)
		}
		if s.Err != "HTTP 500" {
			t.Errorf("err = %q", s.Err)
		}
	})

	if hits.Load() != 3 {
		t.Errorf("server hit %d times, want 3", hits.Load())
	}
}
