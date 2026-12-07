// Package web serves simstim's pages.
//
// Every internal link is relative, so simstim works unchanged behind any
// reverse proxy, including under a sub-path such as /news/.
package web

import (
	"embed"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/guidovicino/simstim/internal/feeds"
)

//go:embed templates static
var assets embed.FS

var page = template.Must(template.ParseFS(assets, "templates/index.html"))

// Sections is what the handler needs from the feed store.
type Sections interface {
	Sections() []feeds.Section
}

// New returns the HTTP handler. items is how many headlines each source
// shows before "Show more".
func New(store Sections, items int) http.Handler {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		data := struct{ Sections []view }{views(store.Sections(), items)}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(w, data); err != nil {
			slog.Error("render page", "err", err)
		}
	})
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	return mux
}

// view is one section split into the visible headlines and the ones behind
// "Show more".
type view struct {
	feeds.Section
	Visible   []feeds.Item
	More      []feeds.Item
	MoreStart int // number of the first hidden headline
}

func views(sections []feeds.Section, items int) []view {
	out := make([]view, len(sections))
	for i, s := range sections {
		v := view{Section: s, Visible: s.Items, MoreStart: items + 1}
		if len(s.Items) > items {
			v.Visible, v.More = s.Items[:items], s.Items[items:]
		}
		out[i] = v
	}
	return out
}
