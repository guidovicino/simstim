// Package feeds fetches the configured sources and keeps the latest items in
// memory. A source that fails keeps showing its last good items.
package feeds

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/mmcdole/gofeed"
)

// UserAgent identifies simstim to the sites it fetches.
const UserAgent = "simstim (+https://github.com/guidovicino/simstim)"

// maxFeedSize caps how much of a response is read, in bytes.
const maxFeedSize = 10 << 20

// Item is one headline.
type Item struct {
	Title string
	Link  string
}

// Section is everything known about one source.
type Section struct {
	Name    string
	Site    string // the publisher's home page, from the feed
	Items   []Item
	Updated time.Time // last successful fetch
	Err     string    // last fetch error, empty when the last fetch worked
}

// state is what a source remembers between fetches.
type state struct {
	section      Section
	etag         string
	lastModified string
}

// Store holds the sections for every configured feed.
type Store struct {
	client *http.Client
	feeds  []config.Feed

	mu     sync.RWMutex
	states []state
}

// NewStore creates a store with one empty section per feed.
func NewStore(feeds []config.Feed, client *http.Client) *Store {
	states := make([]state, len(feeds))
	for i, f := range feeds {
		states[i].section.Name = f.Name
	}
	return &Store{client: client, feeds: feeds, states: states}
}

// Sections returns a snapshot of every section, in configuration order.
func (s *Store) Sections() []Section {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Section, len(s.states))
	for i, st := range s.states {
		out[i] = st.section
	}
	return out
}

// Run refreshes every feed now and then at each interval, until ctx ends.
func (s *Store) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		s.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Refresh fetches every feed concurrently and waits for all of them.
func (s *Store) Refresh(ctx context.Context) {
	var wg sync.WaitGroup
	for i := range s.feeds {
		wg.Go(func() { s.refreshOne(ctx, i) })
	}
	wg.Wait()
}

func (s *Store) refreshOne(ctx context.Context, i int) {
	s.mu.RLock()
	prev := s.states[i]
	s.mu.RUnlock()

	next, err := s.fetch(ctx, s.feeds[i], prev)
	if err != nil {
		slog.Warn("feed fetch failed", "feed", s.feeds[i].Name, "err", err)
		next = prev
		next.section.Err = err.Error()
	}

	s.mu.Lock()
	s.states[i] = next
	s.mu.Unlock()
}

// fetch downloads and parses one feed. It sends the validators from the
// previous fetch, so an unchanged feed costs the server a 304 and no body.
func (s *Store) fetch(ctx context.Context, f config.Feed, prev state) (state, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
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

	resp, err := s.client.Do(req)
	if err != nil {
		return prev, err
	}
	defer resp.Body.Close()

	next := prev
	next.section.Err = ""
	next.section.Updated = time.Now()

	switch resp.StatusCode {
	case http.StatusNotModified:
		return next, nil
	case http.StatusOK:
	default:
		return prev, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	parsed, err := gofeed.NewParser().Parse(io.LimitReader(resp.Body, maxFeedSize))
	if err != nil {
		return prev, err
	}

	next.etag = resp.Header.Get("ETag")
	next.lastModified = resp.Header.Get("Last-Modified")
	next.section.Site = parsed.Link
	next.section.Items = items(parsed)
	return next, nil
}

func items(f *gofeed.Feed) []Item {
	out := make([]Item, 0, len(f.Items))
	for _, it := range f.Items {
		title := strings.Join(strings.Fields(it.Title), " ")
		if title == "" || it.Link == "" {
			continue
		}
		out = append(out, Item{Title: title, Link: it.Link})
	}
	return out
}
