// Package web serves simstim's pages.
//
// Pages are rendered on the server from the feed registry and the visitor's
// cookies. Every internal link is relative, so simstim works unchanged behind
// any reverse proxy, including under a sub-path such as /news/.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/guidovicino/simstim/internal/feeds"
	"github.com/guidovicino/simstim/internal/theme"
)

// visibleItems is how many headlines a section shows before "Show More".
const visibleItems = 15

// Cookies hold URI-encoded JSON arrays of feed URLs; static/app.js writes
// them. feedsCookie is the visitor's own list of sources, in order;
// expandedCookie lists the sections the visitor expanded.
const (
	feedsCookie    = "feeds"
	expandedCookie = "expanded"
)

// maxVisitorFeeds caps the visitor's list, as spike.news caps an import.
const maxVisitorFeeds = 100

//go:embed templates static
var assets embed.FS

var page = template.Must(template.ParseFS(assets, "templates/index.html"))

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
}

// New returns the HTTP handler.
func New(o Options) http.Handler {
	reg, search, defaults := o.Registry, o.Search, o.Feeds
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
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
		}{
			Sections: sections(list, cookieList(r, expandedCookie)),
			Listed:   len(list) > 0,
			Rows:     rows(list),
			Defaults: rows(reg.Feeds(r.Context(), defaults)),
			Search:   search != nil,
			Visible:  visibleItems,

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
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(w, data); err != nil {
			slog.Error("render page", "err", err)
		}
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

	// Edit mode validates a feed before adding it to the visitor's list.
	mux.HandleFunc("POST /api/feeds", func(w http.ResponseWriter, r *http.Request) {
		u := r.URL.Query().Get("url")
		if !config.IsFeedURL(u) {
			writeError(w, http.StatusBadRequest, "not an http(s) address")
			return
		}
		f, err := reg.Add(r.Context(), u)
		switch {
		case errors.Is(err, feeds.ErrFull):
			writeError(w, http.StatusServiceUnavailable, "this simstim tracks too many feeds already")
		case err != nil:
			writeError(w, http.StatusUnprocessableEntity, err.Error())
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
	return mux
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
	HasMore  bool   // there is something behind "Show More"
}

// sections keeps the feeds that have items, as spike.news does: a feed that
// has never been fetched successfully has nothing to show.
func sections(list []feeds.Feed, expanded []string) []section {
	open := make(map[string]bool, len(expanded))
	for _, u := range expanded {
		open[u] = true
	}
	out := make([]section, 0, len(list))
	for _, f := range list {
		if len(f.Items) == 0 {
			continue
		}
		out = append(out, section{
			Feed:     f,
			Icon:     icon(f),
			Expanded: open[f.URL],
			HasMore:  len(f.Items) > visibleItems,
		})
	}
	return out
}

// icon returns the favicon of the feed's website, through DuckDuckGo's icon
// service. static/app.js swaps in the simstim logo when it fails to load.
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
	return "https://icons.duckduckgo.com/ip3/" + url.PathEscape(host) + ".ico"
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
