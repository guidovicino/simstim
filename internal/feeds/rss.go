package feeds

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"
	"github.com/mmcdole/gofeed/rss"
)

const (
	// maxFeedSize caps how much of a response is read, in bytes.
	maxFeedSize = 10 << 20
	// snippetLength caps a headline made from an item's text when the item
	// has no title, in characters.
	snippetLength = 160

	// What is kept of a feed is capped too, so that a hostile one cannot use
	// up the memory. Ordinary feeds stay well below.
	maxText      = 300  // a title or an error, in characters
	maxLink      = 2048 // an address, in bytes; longer ones are left out
	maxValidator = 1024 // an ETag or Last-Modified, in bytes; same
)

// RSS fetches RSS, Atom and JSON Feed documents over HTTP.
type RSS struct {
	Client *http.Client
}

// Fetch downloads and parses the feed at prev.URL. It sends the validators
// from the previous fetch, so an unchanged feed costs the server a 304 and
// no body.
func (s RSS) Fetch(ctx context.Context, prev Feed) (Feed, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, prev.URL, nil)
	if err != nil {
		return prev, err
	}
	req.Header.Set("User-Agent", UserAgent)
	if prev.etag != "" {
		req.Header.Set("If-None-Match", prev.etag)
	}
	if prev.lastModified != "" {
		req.Header.Set("If-Modified-Since", prev.lastModified)
	}

	resp, err := s.Client.Do(req)
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err // drop the repeated method and URL
		}
		return prev, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNotModified:
		next := prev
		next.Updated = time.Now()
		next.Err = ""
		return next, nil
	case http.StatusOK:
	default:
		return prev, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	p := gofeed.NewParser()
	p.KeepOriginalFeed = true
	parsed, err := p.Parse(io.LimitReader(resp.Body, maxFeedSize))
	if err != nil {
		return prev, err
	}

	base := resp.Request.URL // the address after redirects
	now := time.Now()
	list, latest := items(parsed, base, now)
	next := Feed{
		URL:          prev.URL,
		Title:        clip(oneLine(parsed.Title), maxText),
		Site:         resolve(base, parsed.Link),
		Items:        list,
		Latest:       latest,
		Updated:      now,
		etag:         validator(resp.Header.Get("ETag")),
		lastModified: validator(resp.Header.Get("Last-Modified")),
	}
	if next.Site == "" {
		next.Site = (&url.URL{Scheme: base.Scheme, Host: base.Host, Path: "/"}).String()
	}
	if next.Title == "" {
		next.Title = strings.TrimPrefix(base.Hostname(), "www.")
	}
	return next, nil
}

// items returns the headlines worth showing and the newest date among them.
// A date in the future counts as now, so a feed with a wrong clock does not
// look fresh forever.
func items(f *gofeed.Feed, base *url.URL, now time.Time) ([]Item, time.Time) {
	// The universal item has no comments link; the RSS original, translated
	// one to one and in order, does.
	var comments []*rss.Item
	if orig, ok := f.OriginalFeed().(*rss.Feed); ok && len(orig.Items) == len(f.Items) {
		comments = orig.Items
	}

	out := make([]Item, 0, min(len(f.Items), MaxItems))
	var latest time.Time
	for i, it := range f.Items {
		if len(out) == MaxItems {
			break
		}
		item := Item{Title: clip(oneLine(it.Title), maxText), Link: resolve(base, it.Link)}
		if item.Title == "" {
			item.Title = snippet(it.Description)
		}
		if item.Title == "" {
			item.Title = snippet(it.Content)
		}
		if item.Title == "" || item.Link == "" {
			continue
		}
		if comments != nil {
			item.Comments = resolve(base, comments[i].Comments)
		}
		out = append(out, item)
		if d := date(it); d.After(latest) {
			latest = d
		}
	}
	if latest.After(now) {
		latest = now
	}
	return out, latest
}

// date returns when an item was published, or else last updated; zero when
// the feed gives neither.
func date(it *gofeed.Item) time.Time {
	switch {
	case it.PublishedParsed != nil:
		return *it.PublishedParsed
	case it.UpdatedParsed != nil:
		return *it.UpdatedParsed
	}
	return time.Time{}
}

// validator returns a caching header worth sending back, or "" when it is
// too long to keep.
func validator(s string) string {
	if len(s) > maxValidator {
		return ""
	}
	return s
}

// resolve returns ref as an absolute http(s) URL, or "" when it is empty, too
// long or uses any other scheme.
func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	if s := u.String(); len(s) <= maxLink {
		return s
	}
	return ""
}

var tag = regexp.MustCompile(`<[^>]*>`)

// snippet turns an HTML fragment into a short line of plain text.
func snippet(s string) string {
	return clip(oneLine(html.UnescapeString(tag.ReplaceAllString(s, " "))), snippetLength)
}

// clip shortens s to at most limit characters, ending in "…" when it cuts.
// The result is always a copy: a part of s would keep all of it in memory.
func clip(s string, limit int) string {
	n, cut := 0, 0
	for i := range s {
		switch n {
		case limit - 1:
			cut = i
		case limit:
			return strings.TrimSpace(s[:cut]) + "…"
		}
		n++
	}
	return strings.Clone(s)
}

// oneLine collapses every run of whitespace into a single space.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
