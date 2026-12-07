package feeds

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const sample = `<?xml version="1.0"?>
<rss version="2.0"><channel>
  <title>Example
    News</title><link>https://example.com/</link>
  <item><title>First
    story</title><link>https://example.com/1</link><comments>https://example.com/1#c</comments></item>
  <item><title></title><description>&lt;p&gt;No title, &lt;b&gt;only&lt;/b&gt; text&lt;/p&gt;</description><link>/2</link></item>
  <item><title>Unsafe</title><link>javascript:alert(1)</link></item>
  <item><title>No link</title></item>
  <item><title>Third</title><link>https://example.com/3</link><comments>javascript:x</comments></item>
</channel></rss>`

// feedServer serves body with an ETag, answers 304 to a matching
// If-None-Match, and fails with 500 while broken is set.
func feedServer(t *testing.T, body string, broken *atomic.Bool, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if broken.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRSSFetch(t *testing.T) {
	var broken atomic.Bool
	var hits atomic.Int32
	srv := feedServer(t, sample, &broken, &hits)
	src := RSS{Client: srv.Client()}
	ctx := context.Background()

	got, err := src.Fetch(ctx, Feed{URL: srv.URL + "/feed"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Example News" || got.Site != "https://example.com/" {
		t.Errorf("title %q, site %q", got.Title, got.Site)
	}
	want := []Item{
		{Title: "First story", Link: "https://example.com/1", Comments: "https://example.com/1#c"},
		{Title: "No title, only text", Link: srv.URL + "/2"},
		{Title: "Third", Link: "https://example.com/3"},
	}
	if len(got.Items) != len(want) {
		t.Fatalf("items = %+v", got.Items)
	}
	for i := range want {
		if got.Items[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got.Items[i], want[i])
		}
	}

	again, err := src.Fetch(ctx, got)
	if err != nil || len(again.Items) != 3 || again.Title != got.Title {
		t.Errorf("after 304: %+v, %v", again, err)
	}
	if hits.Load() != 2 {
		t.Errorf("server hit %d times, want 2", hits.Load())
	}

	broken.Store(true)
	if _, err := src.Fetch(ctx, got); err == nil || err.Error() != "HTTP 500" {
		t.Errorf("err = %v, want HTTP 500", err)
	}
}

func TestRSSFallbacksAndLimits(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel>`)
	for i := range MaxItems + 20 {
		fmt.Fprintf(&b, `<item><title>Story %d</title><link>https://example.com/%d</link></item>`, i, i)
	}
	b.WriteString(`</channel></rss>`)
	var broken atomic.Bool
	var hits atomic.Int32
	srv := feedServer(t, b.String(), &broken, &hits)

	got, err := RSS{Client: srv.Client()}.Fetch(context.Background(), Feed{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != MaxItems {
		t.Errorf("%d items, want %d", len(got.Items), MaxItems)
	}
	if got.Title != "127.0.0.1" || got.Site != srv.URL+"/" {
		t.Errorf("fallbacks: title %q, site %q", got.Title, got.Site)
	}
}

func TestRSSRejectsNonFeed(t *testing.T) {
	var broken atomic.Bool
	var hits atomic.Int32
	srv := feedServer(t, "<html><body>hello</body></html>", &broken, &hits)
	if _, err := (RSS{Client: srv.Client()}).Fetch(context.Background(), Feed{URL: srv.URL}); err == nil {
		t.Error("expected an error for an HTML page")
	}
}

func TestSnippet(t *testing.T) {
	long := strings.Repeat("word ", 100)
	if r := []rune(snippet(long)); len(r) != snippetLength || r[len(r)-1] != '…' {
		t.Errorf("snippet length %d: %q", len(r), string(r))
	}
}
