package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/guidovicino/simstim/internal/feeds"
)

// fakeRegistry returns the feeds it holds among the requested URLs and, like
// the real registry, an empty feed for any other URL.
type fakeRegistry []feeds.Feed

func (f fakeRegistry) Feeds(_ context.Context, urls []string) []feeds.Feed {
	var out []feeds.Feed
	for _, u := range urls {
		feed := feeds.Feed{URL: u}
		for _, known := range f {
			if known.URL == u {
				feed = known
			}
		}
		out = append(out, feed)
	}
	return out
}

// listCookie encodes a list the way static/app.js does.
func listCookie(name string, list ...string) *http.Cookie {
	var quoted []string
	for _, u := range list {
		quoted = append(quoted, `"`+u+`"`)
	}
	return &http.Cookie{Name: name, Value: url.PathEscape("[" + strings.Join(quoted, ",") + "]")}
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
		`<a href="https://www.example.com/" rel="noopener">Long</a>`,
		`<li class="extra">`,
		`Story 20`,
		`role="switch" aria-checked="false" aria-label="Read more">Show More</button>`,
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
	_, body := get(t, New(registry, defaults), "/", listCookie("expanded", "https://example.com/feed"))
	for _, want := range []string{
		`<section class="feed expanded" data-feed="https://example.com/feed">`,
		`aria-checked="true" aria-label="Read less">Show Less</button>`,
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

// order returns the feed URLs of the page's sections, in order.
func order(body string) []string {
	var out []string
	for _, part := range strings.Split(body, `data-feed="`)[1:] {
		out = append(out, part[:strings.Index(part, `"`)])
	}
	return out
}

func TestVisitorFeeds(t *testing.T) {
	h := New(registry, defaults)
	cases := []struct {
		name   string
		cookie *http.Cookie
		want   string
	}{
		{"no cookie", nil, "https://example.com/feed https://short.example/rss"},
		{"own order", listCookie("feeds", "https://short.example/rss", "https://example.com/feed"),
			"https://short.example/rss https://example.com/feed"},
		{"filtered", listCookie("feeds", "javascript:alert(1)", "https://short.example/rss", "/relative", "https://short.example/rss"),
			"https://short.example/rss"},
		{"empty list means defaults", listCookie("feeds"), "https://example.com/feed https://short.example/rss"},
		{"malformed means defaults", &http.Cookie{Name: "feeds", Value: "nope"}, "https://example.com/feed https://short.example/rss"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var cookies []*http.Cookie
			if c.cookie != nil {
				cookies = append(cookies, c.cookie)
			}
			_, body := get(t, h, "/", cookies...)
			if got := strings.Join(order(body), " "); got != c.want {
				t.Errorf("sections %q, want %q", got, c.want)
			}
		})
	}
}

func TestEmptyStates(t *testing.T) {
	_, body := get(t, New(registry, defaults), "/", listCookie("feeds", "https://unknown.example/rss"))
	if !strings.Contains(body, "Fetching your feeds - check back in a minute") {
		t.Error("a list with no items yet should show the fetching message")
	}
	_, body = get(t, New(registry, nil), "/")
	if !strings.Contains(body, "No feeds yet - add some from the settings menu") {
		t.Error("no feeds at all should show the no-feeds message")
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
