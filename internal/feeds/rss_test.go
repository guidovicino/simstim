package feeds

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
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

func TestRSSLatest(t *testing.T) {
	cases := []struct {
		name, items string
		want        time.Time
	}{
		{"none", `<item><title>A</title><link>https://example.com/a</link></item>`, time.Time{}},
		{"newest wins",
			`<item><title>A</title><link>https://example.com/a</link><pubDate>Mon, 02 Jan 2006 15:04:05 GMT</pubDate></item>
			 <item><title>B</title><link>https://example.com/b</link><pubDate>Tue, 03 Jan 2006 15:04:05 GMT</pubDate></item>`,
			time.Date(2006, 1, 3, 15, 4, 5, 0, time.UTC)},
		{"skipped items do not count",
			`<item><title>A</title><link>https://example.com/a</link><pubDate>Mon, 02 Jan 2006 15:04:05 GMT</pubDate></item>
			 <item><title>No link</title><pubDate>Tue, 03 Jan 2006 15:04:05 GMT</pubDate></item>`,
			time.Date(2006, 1, 2, 15, 4, 5, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var broken atomic.Bool
			var hits atomic.Int32
			srv := feedServer(t, `<?xml version="1.0"?><rss version="2.0"><channel>`+c.items+`</channel></rss>`, &broken, &hits)
			got, err := RSS{Client: srv.Client()}.Fetch(context.Background(), Feed{URL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			if !got.Latest.Equal(c.want) {
				t.Errorf("Latest = %v, want %v", got.Latest, c.want)
			}
			again, _ := RSS{Client: srv.Client()}.Fetch(context.Background(), got)
			if !again.Latest.Equal(c.want) {
				t.Errorf("after 304 Latest = %v, want %v", again.Latest, c.want)
			}
		})
	}
}

func TestRSSLatestAtomUpdatedAndFuture(t *testing.T) {
	const updatedOnly = `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>X</title>
	  <entry><title>A</title><link href="https://example.com/a"/><updated>2006-01-02T15:04:05Z</updated></entry>
	</feed>`
	var b0 atomic.Bool
	var h0 atomic.Int32
	srv0 := feedServer(t, updatedOnly, &b0, &h0)
	got0, err := RSS{Client: srv0.Client()}.Fetch(context.Background(), Feed{URL: srv0.URL})
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2006, 1, 2, 15, 4, 5, 0, time.UTC); !got0.Latest.Equal(want) {
		t.Errorf("updated-only Latest = %v, want %v", got0.Latest, want)
	}

	const atom = `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>X</title>
	  <entry><title>A</title><link href="https://example.com/a"/><updated>2006-01-02T15:04:05Z</updated></entry>
	  <entry><title>B</title><link href="https://example.com/b"/><published>2999-01-01T00:00:00Z</published></entry>
	</feed>`
	var broken atomic.Bool
	var hits atomic.Int32
	srv := feedServer(t, atom, &broken, &hits)
	before := time.Now()
	got, err := RSS{Client: srv.Client()}.Fetch(context.Background(), Feed{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if got.Latest.Before(before) || got.Latest.After(time.Now()) {
		t.Errorf("future date not capped to now: %v", got.Latest)
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"abcde", "abcde"},
		{"abcdef", "abcd…"},
		{"èèèèè", "èèèèè"},
		{"èèèèèè", "èèèè…"},
		{"abc def", "abc…"},
	} {
		if got := clip(c.in, 5); got != c.want {
			t.Errorf("clip(%q, 5) = %q, want %q", c.in, got, c.want)
		}
	}
}

// oversized is a feed that is as wasteful as it can be: a huge title, a
// short one padded with blanks, and huge links.
func oversized() string {
	long, blank := strings.Repeat("x", 3<<20), strings.Repeat(" ", 3<<20)
	return `<rss version="2.0"><channel><title>` + long + `</title><link>https://example.com/` + long[:maxLink] + `</link>` +
		`<item><title>` + long[:maxText+1] + `</title><link>https://example.com/1</link><comments>https://example.com/` + long[:maxLink] + `</comments></item>` +
		`<item><title>short` + blank + `</title><link>https://example.com/2</link></item>` +
		`<item><title>No usable link</title><link>https://example.com/` + long[:maxLink] + `</link></item>` +
		`</channel></rss>`
}

func TestFetchCapsWhatItKeeps(t *testing.T) {
	body := oversized()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"`+strings.Repeat("e", maxValidator)+`"`)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	src := RSS{Client: NewClient(true)}

	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	var kept []Feed
	for range 5 {
		f, err := src.Fetch(context.Background(), Feed{URL: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		kept = append(kept, f)
	}
	if after := heap(); after > before+5<<20 {
		t.Errorf("5 feeds keep %d MB in memory", (after-before)>>20)
	}

	f := kept[0]
	if n := utf8.RuneCountInString(f.Title); n != maxText {
		t.Errorf("feed title has %d characters, want %d", n, maxText)
	}
	if f.Site != srv.URL+"/" || f.etag != "" {
		t.Errorf("oversized site or ETag kept: %d and %d bytes", len(f.Site), len(f.etag))
	}
	if len(f.Items) != 2 {
		t.Fatalf("%d items, want 2: one has no usable link", len(f.Items))
	}
	if n := utf8.RuneCountInString(f.Items[0].Title); n != maxText || f.Items[0].Comments != "" {
		t.Errorf("first item: %d characters, comments of %d bytes", n, len(f.Items[0].Comments))
	}
	if f.Items[1].Title != "short" {
		t.Errorf("second title has %d bytes", len(f.Items[1].Title))
	}
	runtime.KeepAlive(kept)
}

func TestRegistryCapsErrors(t *testing.T) {
	r := NewRegistry(&fakeSource{}, []string{"https://a.example"}, 1)
	r.store(Feed{URL: "https://a.example"}, errors.New(strings.Repeat("x", 1<<20)))
	if got := r.Feeds(context.Background(), []string{"https://a.example"}); utf8.RuneCountInString(got[0].Err) != maxText {
		t.Errorf("error of %d bytes kept", len(got[0].Err))
	}
}
