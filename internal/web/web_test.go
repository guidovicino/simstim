package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/guidovicino/simstim/internal/feeds"
)

// fakeRegistry returns the feeds it holds that are among the requested URLs.
type fakeRegistry []feeds.Feed

func (f fakeRegistry) Feeds(urls []string) []feeds.Feed {
	var out []feeds.Feed
	for _, u := range urls {
		for _, feed := range f {
			if feed.URL == u {
				out = append(out, feed)
			}
		}
	}
	return out
}

func get(t *testing.T, h http.Handler, path string, cookies ...*http.Cookie) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func items(n int) []feeds.Item {
	var out []feeds.Item
	for i := 1; i <= n; i++ {
		out = append(out, feeds.Item{Title: fmt.Sprintf("Story %d", i), Link: fmt.Sprintf("https://example.com/%d", i)})
	}
	return out
}

var registry = fakeRegistry{
	{URL: "https://example.com/feed", Title: "Long", Site: "https://www.example.com/", Items: items(20)},
	{URL: "https://short.example/rss", Title: "Short", Site: "https://short.example/", Err: "HTTP 429",
		Items: []feeds.Item{{Title: "Talk", Link: "https://short.example/1", Comments: "https://short.example/1/comments"}}},
	{URL: "https://waiting.example/rss"},
}

var defaults = []string{"https://example.com/feed", "https://short.example/rss", "https://waiting.example/rss"}

func TestIndex(t *testing.T) {
	code, body := get(t, New(registry, defaults), "/")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{
		`<section class="feed" data-feed="https://example.com/feed">`,
		`src="https://icons.duckduckgo.com/ip3/www.example.com.ico"`,
		`<a href="https://www.example.com/" target="_blank" rel="noopener">Long</a>`,
		`<li class="extra">`,
		`Story 20`,
		`aria-expanded="false">Show More</button>`,
		`<a class="comments" href="https://short.example/1/comments"`,
		`Last update failed: HTTP 429`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "waiting.example") {
		t.Error("a feed with no items should not get a section")
	}
	if n := strings.Count(body, `class="extra"`); n != 5 {
		t.Errorf("%d extra items, want 5", n)
	}
	if n := strings.Count(body, `class="more"`); n != 1 {
		t.Errorf("%d Show More buttons, want 1 (short feeds have none)", n)
	}
	if strings.Index(body, "Story 15") > strings.Index(body, `class="extra"`) {
		t.Error("Story 15 should be visible")
	}
}

func TestExpandedCookie(t *testing.T) {
	value := url.PathEscape(`["https://example.com/feed"]`)
	_, body := get(t, New(registry, defaults), "/", &http.Cookie{Name: "expanded", Value: value})
	for _, want := range []string{
		`<section class="feed expanded" data-feed="https://example.com/feed">`,
		`aria-expanded="true">Show Less</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	_, body = get(t, New(registry, defaults), "/", &http.Cookie{Name: "expanded", Value: "not-json"})
	if strings.Contains(body, "feed expanded") || !strings.Contains(body, "Show More") {
		t.Error("a malformed cookie should leave every section collapsed")
	}
}

func TestFetchingState(t *testing.T) {
	_, body := get(t, New(fakeRegistry{{URL: "https://waiting.example/rss"}}, []string{"https://waiting.example/rss"}), "/")
	if !strings.Contains(body, "Fetching your feeds - check back in a minute") {
		t.Error("empty page lacks the fetching message")
	}
}

func TestLinksAreRelative(t *testing.T) {
	_, body := get(t, New(registry, defaults), "/")
	for _, bad := range []string{`href="/`, `src="/`} {
		if strings.Contains(body, bad) {
			t.Errorf("page has an absolute internal link: %s", bad)
		}
	}
}

func TestStaticAndNotFound(t *testing.T) {
	h := New(fakeRegistry{}, nil)
	for _, path := range []string{"/static/style.css", "/static/app.js", "/static/logo.svg"} {
		if code, _ := get(t, h, path); code != http.StatusOK {
			t.Errorf("%s: status %d", path, code)
		}
	}
	if code, _ := get(t, h, "/nope"); code != http.StatusNotFound {
		t.Errorf("/nope: status %d", code)
	}
}
