// Package web serves simstim's pages.
//
// Pages are rendered on the server from the feed registry and the visitor's
// cookies. Every internal link is relative, so simstim works unchanged behind
// any reverse proxy, including under a sub-path such as /news/.
package web

import (
	"embed"
	"encoding/json"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/guidovicino/simstim/internal/feeds"
)

// visibleItems is how many headlines a section shows before "Show More".
const visibleItems = 15

// expandedCookie lists the feeds whose sections the visitor expanded, as a
// URI-encoded JSON array of feed URLs. static/app.js writes it.
const expandedCookie = "expanded"

//go:embed templates static
var assets embed.FS

var page = template.Must(template.ParseFS(assets, "templates/index.html"))

// Registry is what the handlers need from the feed registry.
type Registry interface {
	Feeds(urls []string) []feeds.Feed
}

// New returns the HTTP handler. defaults is the list of feeds shown to every
// visitor.
func New(reg Registry, defaults []string) http.Handler {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		data := struct {
			Sections []section
			Visible  int
		}{sections(reg.Feeds(defaults), cookieList(r, expandedCookie)), visibleItems}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(w, data); err != nil {
			slog.Error("render page", "err", err)
		}
	})
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	return mux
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
