package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/guidovicino/simstim/internal/feeds"
	"github.com/guidovicino/simstim/internal/theme"
	"github.com/guidovicino/simstim/themes"
)

var testThemes = theme.Load(themes.FS, "")

var defaultPrefs = Prefs{ThemeDark: "tokyo-night", ThemeLight: "catppuccin-latte", Mode: "auto", Font: "system", Size: "normal"}

func newHandler(reg Registry, search Searcher, defaults []string) http.Handler {
	return New(Options{Registry: reg, Search: search, Feeds: defaults, Themes: testThemes, Prefs: defaultPrefs})
}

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

// Add knows the feeds it holds; any other URL is not a feed, except
// "https://full.example/", which finds the registry full, and
// "https://limited.example/", which is over the limit.
func (f fakeRegistry) Add(_ context.Context, url string) (feeds.Feed, error) {
	if url == "https://full.example/" {
		return feeds.Feed{}, feeds.ErrFull
	}
	if url == "https://limited.example/" {
		return feeds.Feed{}, feeds.ErrLimited
	}
	if url == "https://internal.example/" {
		return feeds.Feed{}, fmt.Errorf("%w 10.1.2.3", feeds.ErrBlockedAddress)
	}
	for _, known := range f {
		if known.URL == url {
			return known, nil
		}
	}
	return feeds.Feed{}, errors.New("failed to detect feed type")
}

type fakeSearch struct{ err error }

func (f fakeSearch) Search(_ context.Context, q string) ([]feeds.SearchResult, error) {
	return []feeds.SearchResult{{URL: "https://example.com/" + q, Title: "Found " + q}}, f.err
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
	code, body := get(t, newHandler(registry, nil, defaults), "/")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{
		`<section class="feed" data-feed="https://example.com/feed">`,
		`src="https://icons.duckduckgo.com/ip3/www.example.com.ico"`,
		`<a href="https://www.example.com/" rel="noopener">Long</a>`,
		`<li class="item extra">`,
		`Story 20`,
		`role="switch" aria-checked="false" aria-label="Read more">Show More</button>`,
		`<a class="comments" href="https://short.example/1/comments"`,
		`<p class="status">Last update failed</p>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "HTTP 429") {
		t.Error("why a fetch failed belongs in the log, not on the page")
	}
	if strings.Contains(body, `data-feed="https://waiting.example/rss"`) {
		t.Error("a feed with no items should not get a section")
	}
	if n := strings.Count(body, `class="item extra"`); n != 5 {
		t.Errorf("%d extra items, want 5", n)
	}
	if n := strings.Count(body, `class="more"`); n != 1 {
		t.Errorf("%d Show More buttons, want 1 (short feeds have none)", n)
	}
	if strings.Index(body, "Story 15") > strings.Index(body, `class="item extra"`) {
		t.Error("Story 15 should be visible")
	}
}

func TestExpandedCookie(t *testing.T) {
	_, body := get(t, newHandler(registry, nil, defaults), "/", listCookie("expanded", "https://example.com/feed"))
	for _, want := range []string{
		`<section class="feed expanded" data-feed="https://example.com/feed">`,
		`aria-checked="true" aria-label="Read less">Show Less</button>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	_, body = get(t, newHandler(registry, nil, defaults), "/", &http.Cookie{Name: "expanded", Value: "not-json"})
	if strings.Contains(body, "feed expanded") || !strings.Contains(body, "Show More") {
		t.Error("a malformed cookie should leave every section collapsed")
	}
}

func TestHeadlineCounts(t *testing.T) {
	long := fakeRegistry{{URL: "https://example.com/feed", Title: "Long", Items: items(60)}}
	h := newHandler(long, nil, []string{"https://example.com/feed"})
	prefs := func(v string) *http.Cookie { return &http.Cookie{Name: "prefs", Value: url.PathEscape(v)} }

	_, body := get(t, h, "/")
	if n := strings.Count(body, `class="item"`); n != 15 {
		t.Errorf("%d visible items by default, want 15", n)
	}
	if !strings.Contains(body, "Story 60") {
		t.Error("by default Show More should reveal every item")
	}

	_, body = get(t, h, "/", prefs(`{"collapsed":5,"expanded":20}`))
	if n := strings.Count(body, `class="item"`); n != 5 {
		t.Errorf("%d visible items, want 5", n)
	}
	if n := strings.Count(body, `class="item extra"`); n != 15 {
		t.Errorf("%d extra items, want 15", n)
	}
	for _, want := range []string{`<option value="5" selected>5</option>`, `<option value="20" selected>20</option>`, `<option value="0">All</option>`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	_, body = get(t, h, "/", prefs(`{"collapsed":7,"expanded":1000,"font":"inter"}`))
	if n := strings.Count(body, `class="item"`); n != 15 || !strings.Contains(body, "Story 60") {
		t.Error("counts outside the choices should fall back to the defaults")
	}
	if !strings.Contains(body, `data-font="inter"`) {
		t.Error("an unknown count should not reset the other preferences")
	}
}

func TestFoldedCookie(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	_, body := get(t, h, "/")
	if !strings.Contains(body, `id="to-top" aria-label="Back to top" title="Back to top" hidden>`) {
		t.Error("the page should carry a hidden back-to-top button")
	}
	if strings.Contains(body, "folded") || !strings.Contains(body, `<button type="button" class="fold" aria-expanded="true" aria-label="Fold Long"`) {
		t.Error("every section should start unfolded, with a fold button")
	}
	_, body = get(t, h, "/", listCookie("folded", "https://short.example/rss"))
	for _, want := range []string{
		`<section class="feed folded" data-feed="https://short.example/rss">`,
		`<section class="feed" data-feed="https://example.com/feed">`,
		`class="fold" aria-expanded="false" aria-label="Fold Short"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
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
	h := newHandler(registry, nil, defaults)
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
	_, body := get(t, newHandler(registry, nil, defaults), "/", listCookie("feeds", "https://unknown.example/rss"))
	if !strings.Contains(body, "Fetching your feeds - check back in a minute") {
		t.Error("a list with no items yet should show the fetching message")
	}
	_, body = get(t, newHandler(registry, nil, nil), "/")
	if !strings.Contains(body, "No feeds yet - add some from the settings menu") {
		t.Error("no feeds at all should show the no-feeds message")
	}
}

func TestLinksAreRelative(t *testing.T) {
	_, body := get(t, newHandler(registry, nil, defaults), "/")
	for _, bad := range []string{`href="/`, `src="/`} {
		if strings.Contains(body, bad) {
			t.Errorf("page has an absolute internal link: %s", bad)
		}
	}
}

func TestStaticAndNotFound(t *testing.T) {
	h := newHandler(fakeRegistry{}, nil, nil)
	for _, path := range []string{"/static/style.css", "/static/app.js", "/static/logo.svg", "/static/vendor/Sortable.min.js"} {
		if code, _ := get(t, h, path); code != http.StatusOK {
			t.Errorf("%s: status %d", path, code)
		}
	}
	if code, _ := get(t, h, "/nope"); code != http.StatusNotFound {
		t.Errorf("/nope: status %d", code)
	}
}

func request(t *testing.T, h http.Handler, method, path string) (int, map[string]any, []any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	var obj map[string]any
	var list []any
	if rec.Code == http.StatusOK && strings.HasPrefix(rec.Body.String(), "[") {
		json.Unmarshal(rec.Body.Bytes(), &list)
	} else {
		json.Unmarshal(rec.Body.Bytes(), &obj)
	}
	return rec.Code, obj, list
}

func TestAddFeedAPI(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	code, body, _ := request(t, h, http.MethodPost, "/api/feeds?url="+url.QueryEscape("https://example.com/feed"))
	if code != http.StatusOK || body["title"] != "Long" || body["url"] != "https://example.com/feed" ||
		body["icon"] != "https://icons.duckduckgo.com/ip3/www.example.com.ico" {
		t.Errorf("ok: %d %v", code, body)
	}
	cases := map[string]int{
		"https://not-a-feed.example/": http.StatusUnprocessableEntity,
		"https://full.example/":       http.StatusServiceUnavailable,
		"https://limited.example/":    http.StatusTooManyRequests,
		"ftp://example.com/":          http.StatusBadRequest,
		"":                            http.StatusBadRequest,
	}
	for u, want := range cases {
		code, body, _ := request(t, h, http.MethodPost, "/api/feeds?url="+url.QueryEscape(u))
		if code != want || body["error"] == "" {
			t.Errorf("%q: %d %v, want %d with an error", u, code, body, want)
		}
	}
	// Every failed fetch looks the same from outside.
	_, blocked, _ := request(t, h, http.MethodPost, "/api/feeds?url="+url.QueryEscape("https://internal.example/"))
	_, unreadable, _ := request(t, h, http.MethodPost, "/api/feeds?url="+url.QueryEscape("https://not-a-feed.example/"))
	if blocked["error"] != "could not read a feed at that address" || blocked["error"] != unreadable["error"] {
		t.Errorf("errors tell failures apart: %v, %v", blocked, unreadable)
	}
	if code, _, _ := request(t, h, http.MethodGet, "/api/feeds?url=x"); code != http.StatusMethodNotAllowed {
		t.Errorf("GET api/feeds: %d", code)
	}
}

func TestAddFeedRefusesOtherSites(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	cases := []struct {
		header, value string
		want          int
	}{
		{"Sec-Fetch-Site", "same-origin", http.StatusOK},
		{"Sec-Fetch-Site", "cross-site", http.StatusForbidden},
		{"Sec-Fetch-Site", "same-site", http.StatusForbidden},
		// Browsers leave Sec-Fetch-Site out on plain HTTP.
		{"Origin", "http://example.com", http.StatusOK},
		{"Origin", "https://evil.example", http.StatusForbidden},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "/api/feeds?url="+url.QueryEscape("https://example.com/feed"), nil)
		r.Header.Set(c.header, c.value)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s: %s: %d, want %d", c.header, c.value, w.Code, c.want)
		}
	}
}

func TestSearchAPI(t *testing.T) {
	if code, _, _ := request(t, newHandler(registry, nil, defaults), http.MethodGet, "/api/search?q=nyt"); code != http.StatusNotFound {
		t.Errorf("search off: %d, want 404", code)
	}
	h := newHandler(registry, fakeSearch{}, defaults)
	code, _, list := request(t, h, http.MethodGet, "/api/search?q=nyt")
	if code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["title"] != "Found nyt" {
		t.Errorf("search: %d %v", code, list)
	}
	if code, _, _ := request(t, h, http.MethodGet, "/api/search?q="); code != http.StatusBadRequest {
		t.Errorf("empty search: %d", code)
	}
	if code, _, _ := request(t, newHandler(registry, fakeSearch{err: errors.New("down")}, defaults), http.MethodGet, "/api/search?q=x"); code != http.StatusBadGateway {
		t.Errorf("failing search: %d", code)
	}
}

func TestEditPanel(t *testing.T) {
	_, body := get(t, newHandler(registry, nil, defaults), "/", listCookie("feeds", "https://short.example/rss", "https://new.example/rss"))
	edit := body[strings.Index(body, `id="edit-list"`):strings.Index(body, `id="row-template"`)]
	for _, want := range []string{
		`<li class="edit-row" data-url="https://short.example/rss">`,
		`<span class="edit-title">Short</span>`,
		`<span class="edit-title">https://new.example/rss</span>`,
	} {
		if !strings.Contains(edit, want) {
			t.Errorf("edit list lacks %q", want)
		}
	}
	defaultsTpl := body[strings.Index(body, `id="default-rows"`):]
	if !strings.Contains(defaultsTpl, `data-url="https://example.com/feed"`) || !strings.Contains(defaultsTpl, `data-url="https://waiting.example/rss"`) {
		t.Error("default rows template incomplete")
	}
	if strings.Contains(body, `id="search-form"`) {
		t.Error("search form shown while search is off")
	}
	_, body = get(t, newHandler(registry, fakeSearch{}, defaults), "/")
	if !strings.Contains(body, `id="search-form"`) {
		t.Error("search form missing while search is on")
	}
}

func TestPrefs(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	dark, _ := testThemes.Get("tokyo-night")
	_, body := get(t, h, "/")
	for _, want := range []string{
		`<html lang="en" data-font="system" data-size="normal">`,
		`<link rel="stylesheet" id="theme-dark" href="` + dark.Href + `" media="(prefers-color-scheme: dark)">`,
		`<meta name="theme-color" id="theme-color-dark" content="#1a1b26" media="(prefers-color-scheme: dark)">`,
		`<option value="tokyo-night" data-href="` + dark.Href + `" data-bg="#1a1b26" selected>Tokyo Night</option>`,
		`data-pref="shortcuts" role="switch" aria-checked="true"`,
		`data-pref="age" role="switch" aria-checked="true"`,
		`@font-face{font-family:"Inter";font-weight:400;`,
		`:root[data-font=jetbrains-mono]{--font:"JetBrains Mono", ui-monospace, monospace}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("default page lacks %q", want)
		}
	}

	nord, _ := testThemes.Get("nord")
	_, body = get(t, h, "/", &http.Cookie{Name: "prefs", Value: url.PathEscape(
		`{"theme_dark":"nord","theme_light":"tokyo-night","mode":"dark","font":"inter","size":"large","sinister":true,"no_shortcuts":true,"no_age":true}`)})
	for _, want := range []string{
		`<html lang="en" data-font="inter" data-size="large" data-sinister data-no-age>`,
		`href="` + nord.Href + `" media="all"`,
		`id="theme-light" href="` + mustTheme(t, "catppuccin-latte").Href + `" media="not all"`, // a dark theme is no light theme
		`aria-checked="true" aria-label="Right handed mode"`,
		`data-pref="shortcuts" role="switch" aria-checked="false"`,
		`data-pref="age" role="switch" aria-checked="false"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page with prefs lacks %q", want)
		}
	}

	_, body = get(t, h, "/", &http.Cookie{Name: "prefs", Value: url.PathEscape(`{"font":"comic-sans","size":"huge","mode":"dim"}`)})
	if !strings.Contains(body, `data-font="system" data-size="normal">`) || !strings.Contains(body, `media="(prefers-color-scheme: dark)"`) {
		t.Error("unknown preference values should fall back to the defaults")
	}

	// ?theme= forces one theme and its mode over the cookie, for that request.
	latte := mustTheme(t, "catppuccin-latte")
	_, body = get(t, h, "/?theme=catppuccin-latte", &http.Cookie{Name: "prefs", Value: url.PathEscape(`{"mode":"dark","font":"inter"}`)})
	for _, want := range []string{
		`id="theme-light" href="` + latte.Href + `" media="all"`,
		`id="theme-dark" href="` + dark.Href + `" media="not all"`,
		`data-font="inter"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page with ?theme= lacks %q", want)
		}
	}
	_, body = get(t, h, "/?theme=nord")
	if !strings.Contains(body, `href="`+nord.Href+`" media="all"`) {
		t.Error("?theme= with a dark theme should force it in dark mode")
	}
	_, body = get(t, h, "/?theme=no-such-theme")
	if !strings.Contains(body, `media="(prefers-color-scheme: dark)"`) {
		t.Error("an unknown ?theme= should be ignored")
	}
}

func mustTheme(t *testing.T, name string) *theme.Theme {
	t.Helper()
	th, ok := testThemes.Get(name)
	if !ok {
		t.Fatalf("no theme %s", name)
	}
	return th
}

func TestHashedAssets(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	check := func(path, contentType string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+path, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != contentType ||
			rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("%s: %d %q %q", path, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
	}
	check(mustTheme(t, "nord").Href, "text/css; charset=utf-8")
	if len(fontAssets) != 8 {
		t.Errorf("%d font files, want 8", len(fontAssets))
	}
	for href := range fontAssets {
		check(href, "font/woff2")
	}
	for _, path := range []string{"/themes/nord.css", "/fonts/Inter-Regular.woff2"} {
		if code, _ := get(t, h, path); code != http.StatusNotFound {
			t.Errorf("%s without its hash: %d, want 404", path, code)
		}
	}
}

func TestFontsMatchConfig(t *testing.T) {
	var ids []string
	for _, f := range fonts {
		ids = append(ids, f.ID)
	}
	if strings.Join(ids, ",") != strings.Join(config.Fonts, ",") {
		t.Errorf("web fonts %v differ from config.Fonts %v", ids, config.Fonts)
	}
}

func TestManifestAndIcons(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	code, body := get(t, h, "/manifest.json")
	var m map[string]any
	if code != http.StatusOK || json.Unmarshal([]byte(body), &m) != nil {
		t.Fatalf("manifest: %d %s", code, body)
	}
	if m["start_url"] != "./" || m["scope"] != "./" || m["display"] != "standalone" || m["theme_color"] != "#1a1b26" {
		t.Errorf("manifest: %v", m)
	}
	for _, ic := range m["icons"].([]any) {
		src := ic.(map[string]any)["src"].(string)
		if code, _ := get(t, h, "/"+src); code != http.StatusOK {
			t.Errorf("icon %s: %d", src, code)
		}
	}
	for _, path := range []string{"/favicon.ico", "/static/logo.svg", "/static/mask-icon.svg", "/static/icons/apple-touch-icon.png", "/static/icons/og-1200x630.png"} {
		if code, _ := get(t, h, path); code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestHeadMetadata(t *testing.T) {
	_, body := get(t, newHandler(registry, nil, defaults), "/")
	for _, want := range []string{
		`viewport-fit=cover`,
		`<meta property="og:title" content="simstim - simple news aggregator">`,
		`<link rel="manifest" href="manifest.json">`,
		`<link rel="apple-touch-icon" href="static/icons/apple-touch-icon.png">`,
		`id="refresh" aria-label="Refresh feeds"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "og:url") || strings.Contains(body, "og:image") {
		t.Error("og:url and og:image need public_url")
	}

	h := New(Options{Registry: registry, Feeds: defaults, Themes: testThemes, Prefs: defaultPrefs, PublicURL: "https://news.example.com/sub", Version: "v1.2.3"})
	_, body = get(t, h, "/")
	for _, want := range []string{
		`<meta property="og:url" content="https://news.example.com/sub/">`,
		`<meta property="og:image" content="https://news.example.com/sub/static/icons/og-1200x630.png">`,
		`<a href="https://github.com/guidovicino/simstim" title="Source on GitHub">v1.2.3</a></span> · `,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page with public_url lacks %q", want)
		}
	}
}

// panicRegistry breaks while the page is built.
type panicRegistry struct{ fakeRegistry }

func (panicRegistry) Feeds(context.Context, []string) []feeds.Feed { panic("registry exploded") }

func TestErrorPage(t *testing.T) {
	code, body := get(t, newHandler(panicRegistry{}, nil, defaults), "/")
	if code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", code)
	}
	for _, want := range []string{"Oops, it looks like the page broke :(", "registry exploded", `<a class="button" href="">Refresh page</a>`} {
		if !strings.Contains(body, want) {
			t.Errorf("error page lacks %q", want)
		}
	}
}

func TestHealthz(t *testing.T) {
	code, body := get(t, newHandler(registry, nil, defaults), "/healthz")
	if code != http.StatusOK || body != "ok\n" {
		t.Errorf("healthz: %d %q", code, body)
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		ago  time.Duration
		want string
	}{
		{0, "now"},
		{-time.Hour, "now"},
		{59 * time.Second, "now"},
		{time.Minute, "1m"},
		{59 * time.Minute, "59m"},
		{time.Hour, "1h"},
		{23*time.Hour + 59*time.Minute, "23h"},
		{24 * time.Hour, "1d"},
		{29 * 24 * time.Hour, "29d"},
		{30 * 24 * time.Hour, "1mo"},
		{364 * 24 * time.Hour, "12mo"},
		{365 * 24 * time.Hour, "1y"},
		{3 * 365 * 24 * time.Hour, "3y"},
	}
	for _, c := range cases {
		if got := age(now.Add(-c.ago), now); got != c.want {
			t.Errorf("age(-%v) = %q, want %q", c.ago, got, c.want)
		}
	}
	if got := age(time.Time{}, now); got != "" {
		t.Errorf("age(zero) = %q, want empty", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newHandler(registry, nil, defaults)
	for _, path := range []string{"/", "/static/app.js", mustTheme(t, "nord").Href, "/healthz", "/nope"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+strings.TrimPrefix(path, "/"), nil))
		for name, want := range map[string]string{
			"Content-Security-Policy": contentPolicy,
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "same-origin",
		} {
			if got := rec.Header().Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", path, name, got, want)
			}
		}
	}

	// The page must stay within the policy: the only inline block is the
	// stylesheet whose hash it holds, and nothing uses style or on* attributes.
	_, body := get(t, h, "/")
	_, rest, _ := strings.Cut(body, "<style>")
	inline, _, _ := strings.Cut(rest, "</style>")
	if !strings.Contains(contentPolicy, "'"+cspHash(inline)+"'") {
		t.Error("the policy does not allow the page's inline stylesheet")
	}
	if n := strings.Count(body, "<style"); n != 1 {
		t.Errorf("%d inline stylesheets, want 1", n)
	}
	if bad := regexp.MustCompile(`<script>|\sstyle="|\son[a-z]+="`).FindString(body); bad != "" {
		t.Errorf("the policy blocks %q", bad)
	}
}
