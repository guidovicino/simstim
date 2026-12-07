// Package feeds fetches feeds and keeps their latest items in memory.
//
// The registry holds the default feeds plus every feed a visitor has asked
// for, and refreshes all of them on a timer. A feed that fails keeps its last
// good items. Nothing is persisted: after a restart, visitor feeds come back
// on their next visit.
package feeds

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

const (
	// MaxItems is the most items kept per feed.
	MaxItems = 100
	// expireAfter is how long a visitor feed stays without being asked for.
	expireAfter = 30 * 24 * time.Hour
	// parallelFetches caps how many feeds are fetched at once.
	parallelFetches = 16
)

// ErrFull is returned when the registry already holds its maximum number of
// feeds.
var ErrFull = errors.New("too many feeds")

// Item is one headline.
type Item struct {
	Title    string
	Link     string
	Comments string // discussion page, when the feed provides one
}

// Feed is everything known about one source.
type Feed struct {
	URL     string // the address the feed is fetched from; its identity
	Title   string // from the feed
	Site    string // the publisher's home page, from the feed
	Items   []Item
	Updated time.Time // last successful fetch; zero until the first one
	Err     string    // last fetch error, empty when the last fetch worked

	etag, lastModified string
}

// Source fetches one feed. Given the previous state of a feed, it returns
// the new one. RSS is the implementation for RSS, Atom and JSON Feed; a
// different kind of source implements this interface.
type Source interface {
	Fetch(ctx context.Context, prev Feed) (Feed, error)
}

type entry struct {
	feed   Feed
	pinned bool      // a default feed: never expires
	wanted time.Time // last time a visitor asked for it
}

// Registry holds every known feed.
type Registry struct {
	source Source
	max    int
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*entry
}

// NewRegistry returns a registry holding the default feeds, which never
// expire, and room for at most max feeds in total.
func NewRegistry(source Source, defaults []string, max int) *Registry {
	r := &Registry{source: source, max: max, now: time.Now, entries: make(map[string]*entry)}
	for _, u := range defaults {
		r.entries[u] = &entry{feed: Feed{URL: u}, pinned: true}
	}
	return r
}

// Add registers a feed so the next refresh fetches it. Adding a known feed
// only marks it as wanted.
func (r *Registry) Add(url string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[url]; ok {
		e.wanted = r.now()
		return nil
	}
	if len(r.entries) >= r.max {
		return ErrFull
	}
	r.entries[url] = &entry{feed: Feed{URL: url}, wanted: r.now()}
	return nil
}

// Feeds returns the known feeds among urls, in the same order, and marks
// them as wanted. Unknown URLs are skipped.
func (r *Registry) Feeds(urls []string) []Feed {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	out := make([]Feed, 0, len(urls))
	for _, u := range urls {
		if e, ok := r.entries[u]; ok {
			e.wanted = now
			out = append(out, e.feed)
		}
	}
	return out
}

// Run refreshes every feed now and then at each interval, until ctx ends.
func (r *Registry) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		r.Refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Refresh drops expired feeds, then fetches the rest concurrently and waits
// for all of them.
func (r *Registry) Refresh(ctx context.Context) {
	r.mu.Lock()
	cutoff := r.now().Add(-expireAfter)
	pending := make([]Feed, 0, len(r.entries))
	for u, e := range r.entries {
		if !e.pinned && e.wanted.Before(cutoff) {
			delete(r.entries, u)
			continue
		}
		pending = append(pending, e.feed)
	}
	r.mu.Unlock()

	var wg sync.WaitGroup
	slots := make(chan struct{}, parallelFetches)
	for _, prev := range pending {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			r.store(r.fetch(ctx, prev))
		})
	}
	wg.Wait()
}

func (r *Registry) fetch(ctx context.Context, prev Feed) Feed {
	next, err := r.source.Fetch(ctx, prev)
	if err != nil {
		slog.Warn("feed fetch failed", "url", prev.URL, "err", err)
		next = prev
		next.Err = err.Error()
	}
	return next
}

// store saves a fetched feed, unless it left the registry meanwhile.
func (r *Registry) store(f Feed) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[f.URL]; ok {
		e.feed = f
	}
}
