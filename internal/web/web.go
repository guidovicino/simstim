// Package web serves simstim's pages.
//
// Pages are rendered on the server from the feed registry and the visitor's
// cookies. Every internal link is relative, so simstim works unchanged behind
// any reverse proxy, including under a sub-path such as /news/.
package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/guidovicino/simstim/internal/feeds"
	"github.com/guidovicino/simstim/internal/theme"
)

// The visitor chooses how many headlines a section shows before "Show More"
// and how many it shows after; 0 after means every item kept. Only these
// values are accepted, so a short page on a phone is one choice away.
var (
	collapsedCounts = []int{5, 10, 15}
	expandedCounts  = []int{20, 50, 0}
)

const (
	defaultCollapsed = 15
	defaultExpanded  = 0
)

// Cookies hold URI-encoded JSON arrays of feed URLs; static/app.js writes
// them. feedsCookie is the visitor's own list of sources, in order;
// expandedCookie lists the sections the visitor expanded, foldedCookie
// those folded down to their title.
const (
	feedsCookie    = "feeds"
	expandedCookie = "expanded"
	foldedCookie   = "folded"
)

// AddTimeout bounds api/feeds: the wait for a free slot plus the fetch. The
// server's write timeout must be longer, or the answer is lost.
const AddTimeout = 30 * time.Second

// maxVisitorFeeds caps the visitor's list, as spike.news caps an import.
const maxVisitorFeeds = 100

//go:embed templates static
var assets embed.FS

var (
	page      = template.Must(template.ParseFS(assets, "templates/index.html"))
	errorPage = template.Must(template.ParseFS(assets, "templates/error.html"))
)

// description says what simstim is, for search engines, link previews and
// the installed app.
const description = "A simple, self-hosted news aggregator."

// Registry is what the handlers need from the feed registry.
type Registry interface {
	Feeds(ctx context.Context, urls []string) []feeds.Feed
	Add(ctx context.Context, url string) (feeds.Feed, error)
}

// Searcher finds feeds by name.
type Searcher interface {
	Search(ctx context.Context, query string) ([]feeds.SearchResult, error)
}

// Options is what the handler is built from.
type Options struct {
	Registry Registry
	Search   Searcher // nil when feed search is off
	Feeds    []string // the default feeds, for visitors without their own
	Themes   *theme.Set
	Prefs    Prefs // the default appearance
	// PublicURL is where people reach this simstim, for link previews; empty
	// leaves out the previews' absolute URLs.
	PublicURL string
	// Version is shown in the footer.
	Version string
}

// New returns the HTTP handler.
func New(o Options) http.Handler {
	reg, search, defaults := o.Registry, o.Search, o.Feeds
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	publicURL := o.PublicURL
	if publicURL != "" && !strings.HasSuffix(publicURL, "/") {
		publicURL += "/"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		list := pageFeeds(r, reg, defaults)
		prefs := readPrefs(r, o.Prefs, o.Themes)
		dark, _ := o.Themes.Get(prefs.ThemeDark)
		light, _ := o.Themes.Get(prefs.ThemeLight)
		darkMedia, lightMedia := media(prefs.Mode)
		data := struct {
			Sections []section
			Listed   bool  // the visitor has feeds, even if none has items yet
			Rows     []row // the visitor's feeds, for edit mode
			Defaults []row // the default feeds, for "Reset to default feeds"
			Blank    row   // the pattern for rows the page adds itself
			Search   bool
			Visible  int

			Prefs                 Prefs
			Dark, Light           *theme.Theme
			DarkMedia, LightMedia string
			DarkThemes            []*theme.Theme
			LightThemes           []*theme.Theme
			Fonts                 []font
			FontCSS               template.CSS
			Sizes                 []string
			CollapsedCounts       []int
			ExpandedCounts        []int

			Description string
			PublicURL   string
			Version     string
		}{
			Sections: sections(list, cookieList(r, expandedCookie), cookieList(r, foldedCookie), prefs, time.Now()),
			Listed:   len(list) > 0,
			Rows:     rows(list),
			Defaults: rows(reg.Feeds(r.Context(), defaults)),
			Search:   search != nil,
			Visible:  prefs.Collapsed,

			Prefs:       prefs,
			Dark:        dark,
			Light:       light,
			DarkMedia:   darkMedia,
			LightMedia:  lightMedia,
			DarkThemes:  o.Themes.List("dark"),
			LightThemes: o.Themes.List("light"),
			Fonts:       fonts,
			FontCSS:     fontCSS,
			Sizes:       config.Sizes,

			CollapsedCounts: collapsedCounts,
			ExpandedCounts:  expandedCounts,

			Description: description,
			PublicURL:   publicURL,
			Version:     o.Version,
		}
		var buf bytes.Buffer
		if err := page.Execute(&buf, data); err != nil {
			showError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(buf.Bytes())
	})

	// The manifest sits next to the page, so its relative start_url and
	// scope point at the page wherever simstim is mounted.
	manifest := webManifest(o)
	mux.HandleFunc("GET /manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Write(manifest)
	})
	// Liveness for container health checks and load balancers.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, static, "favicon.ico")
	})

	mux.HandleFunc("GET /themes/{file}", func(w http.ResponseWriter, r *http.Request) {
		t, ok := o.Themes.ByHref("themes/" + r.PathValue("file"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		serveAsset(w, asset{body: t.CSS, contentType: "text/css; charset=utf-8"})
	})
	mux.HandleFunc("GET /fonts/{file}", func(w http.ResponseWriter, r *http.Request) {
		a, ok := fontAssets["fonts/"+r.PathValue("file")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		serveAsset(w, a)
	})

	// Edit mode validates a feed before adding it to the visitor's list. Why
	// a fetch failed goes to the log only, where the registry writes it: it
	// would tell the client about the DNS and the hosts simstim can see.
	mux.HandleFunc("POST /api/feeds", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("url")
		if !config.IsFeedURL(u) {
			writeError(w, http.StatusBadRequest, "not an http(s) address")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), AddTimeout)
		defer cancel()
		f, err := reg.Add(ctx, u)
		switch {
		case errors.Is(err, feeds.ErrFull):
			writeError(w, http.StatusServiceUnavailable, "this simstim tracks too many feeds already")
		case errors.Is(err, feeds.ErrLimited):
			w.Header().Set("Retry-After", "60")
			writeError(w, http.StatusTooManyRequests, "too many new feeds right now, try again in a few minutes")
		case err != nil:
			writeError(w, http.StatusUnprocessableEntity, "could not read a feed at that address")
		default:
			writeJSON(w, http.StatusOK, toRow(f))
		}
	})

	if search != nil {
		mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query().Get("q")
			if q == "" {
				writeError(w, http.StatusBadRequest, "empty search")
				return
			}
			results, err := search.Search(r.Context(), q)
			if err != nil {
				slog.Warn("feed search failed", "err", err)
				writeError(w, http.StatusBadGateway, "feed search failed")
				return
			}
			writeJSON(w, http.StatusOK, results)
		})
	}

	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	// Other websites must not make a visitor's browser add feeds here.
	sameOrigin := http.NewCrossOriginProtection()
	return secureHeaders(recoverPanics(sameOrigin.Handler(mux)))
}

// contentPolicy allows what the page uses and nothing else: its own files,
// the one inline stylesheet (by hash) and the sources' favicons.
var contentPolicy = strings.Join([]string{
	"default-src 'none'",
	"script-src 'self'",
	"style-src 'self' '" + cspHash(string(fontCSS)) + "'",
	"font-src 'self'",
	"img-src 'self' " + iconService,
	"connect-src 'self'",
	"manifest-src 'self'",
	"form-action 'self'",
	"base-uri 'none'",
	"frame-ancestors 'none'",
}, "; ")

// cspHash returns the CSP source that allows an inline block holding s.
func cspHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

// secureHeaders sets the security headers on every response.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// showError answers with the error page, as spike.news shows its own when
// the page breaks.
func showError(w http.ResponseWriter, err error) {
	slog.Error("page failed", "err", err)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	if err := errorPage.Execute(w, err.Error()); err != nil {
		slog.Error("render error page", "err", err)
	}
}

// recoverPanics turns a panic in a handler into the error page instead of
// a dropped connection.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				showError(w, fmt.Errorf("%v", v))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// webManifest describes simstim as an installable app. Its colours are the
// default dark theme's. Paths are relative to the manifest.
func webManifest(o Options) []byte {
	colour := "#1a1b26"
	if t, ok := o.Themes.Get(o.Prefs.ThemeDark); ok {
		colour = t.Background
	}
	type icon struct {
		Src     string `json:"src"`
		Sizes   string `json:"sizes"`
		Type    string `json:"type"`
		Purpose string `json:"purpose,omitempty"`
	}
	m := struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		Description     string `json:"description"`
		Lang            string `json:"lang"`
		Dir             string `json:"dir"`
		StartURL        string `json:"start_url"`
		Scope           string `json:"scope"`
		Display         string `json:"display"`
		Orientation     string `json:"orientation"`
		ThemeColor      string `json:"theme_color"`
		BackgroundColor string `json:"background_color"`
		Icons           []icon `json:"icons"`
	}{
		ID: "./", Name: "simstim", ShortName: "simstim", Description: description,
		Lang: "en", Dir: "ltr", StartURL: "./", Scope: "./",
		Display: "standalone", Orientation: "portrait",
		ThemeColor: colour, BackgroundColor: colour,
		Icons: []icon{
			{Src: "static/icons/icon-192.png", Sizes: "192x192", Type: "image/png"},
			{Src: "static/icons/icon-512.png", Sizes: "512x512", Type: "image/png"},
			{Src: "static/icons/maskable-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
		},
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		panic(err)
	}
	return out
}

// pageFeeds returns the feeds the page shows: the visitor's own list when
// the feeds cookie holds one, the defaults otherwise. As on spike.news, an
// empty list, or one that yields nothing, falls back to the defaults.
func pageFeeds(r *http.Request, reg Registry, defaults []string) []feeds.Feed {
	if own := visitorFeeds(r); len(own) > 0 {
		if list := reg.Feeds(r.Context(), own); len(list) > 0 {
			return list
		}
	}
	return reg.Feeds(r.Context(), defaults)
}

// visitorFeeds reads the feeds cookie, keeping each http(s) URL once, up to
// maxVisitorFeeds.
func visitorFeeds(r *http.Request) []string {
	var out []string
	seen := make(map[string]bool)
	for _, u := range cookieList(r, feedsCookie) {
		if len(out) == maxVisitorFeeds {
			break
		}
		if !seen[u] && config.IsFeedURL(u) {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

// row is one feed in the edit list. The JSON form is what api/feeds
// returns, so the page can add a row for it.
type row struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
}

func toRow(f feeds.Feed) row {
	title := f.Title
	if title == "" {
		title = f.URL // not fetched yet
	}
	return row{URL: f.URL, Title: title, Icon: icon(f)}
}

func rows(list []feeds.Feed) []row {
	out := make([]row, len(list))
	for i, f := range list {
		out[i] = toRow(f)
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write response", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// section is one feed as the page shows it.
type section struct {
	feeds.Feed
	Icon     string // favicon address
	Expanded bool   // the visitor chose "Show More"
	Folded   bool   // the visitor folded the section down to its title
	HasMore  bool   // there is something behind "Show More"
	Age      string // how long ago the source last published, as "3h"; empty when unknown
}

// sections keeps the feeds that have items, as spike.news does: a feed that
// has never been fetched successfully has nothing to show.
// Past the visitor's expanded count the items are left out of the page.
func sections(list []feeds.Feed, expanded, folded []string, p Prefs, now time.Time) []section {
	open := make(map[string]bool, len(expanded))
	for _, u := range expanded {
		open[u] = true
	}
	shut := make(map[string]bool, len(folded))
	for _, u := range folded {
		shut[u] = true
	}
	out := make([]section, 0, len(list))
	for _, f := range list {
		if len(f.Items) == 0 {
			continue
		}
		if p.Expanded > 0 && len(f.Items) > p.Expanded {
			f.Items = f.Items[:p.Expanded]
		}
		out = append(out, section{
			Feed:     f,
			Icon:     icon(f),
			Expanded: open[f.URL],
			Folded:   shut[f.URL],
			HasMore:  len(f.Items) > p.Collapsed,
			Age:      age(f.Latest, now),
		})
	}
	return out
}

// age tells how long before now t was, in the largest whole unit: "now"
// under a minute, then "12m", "3h", "5d", "4mo", "2y". It is empty for a
// zero t.
func age(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := max(now.Sub(t), 0)
	const day = 24 * time.Hour
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", d/time.Minute)
	case d < day:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d < 30*day:
		return fmt.Sprintf("%dd", d/day)
	case d < 365*day:
		return fmt.Sprintf("%dmo", d/(30*day))
	}
	return fmt.Sprintf("%dy", d/(365*day))
}

// iconService is DuckDuckGo's icon service.
const iconService = "https://icons.duckduckgo.com"

// icon returns the favicon of the feed's website, through iconService. static/app.js swaps in the simstim logo when it fails to load.
func icon(f feeds.Feed) string {
	host := ""
	if u, err := url.Parse(f.Site); err == nil {
		host = u.Hostname()
	}
	if host == "" {
		if u, err := url.Parse(f.URL); err == nil {
			host = u.Hostname()
		}
	}
	return iconService + "/ip3/" + url.PathEscape(host) + ".ico"
}

// cookieList decodes a cookie holding a URI-encoded JSON array of strings.
// A missing or malformed cookie yields nil.
func cookieList(r *http.Request, name string) []string {
	c, err := r.Cookie(name)
	if err != nil {
		return nil
	}
	raw, err := url.PathUnescape(c.Value)
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal([]byte(raw), &list) != nil {
		return nil
	}
	return list
}
