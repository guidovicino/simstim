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
	Latest  time.Time // newest item date, never in the future; zero when no item has one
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
	slots  chan struct{} // limits concurrent fetches, periodic and on demand

	mu      sync.Mutex
	entries map[string]*entry
}

// NewRegistry returns a registry holding the default feeds, which never
// expire, and room for at most max feeds in total.
func NewRegistry(source Source, defaults []string, max int) *Registry {
	r := &Registry{
		source:  source,
		max:     max,
		now:     time.Now,
		slots:   make(chan struct{}, parallelFetches),
		entries: make(map[string]*entry),
	}
	for _, u := range defaults {
		r.entries[u] = &entry{feed: Feed{URL: u}, pinned: true}
	}
	return r
}

// Feeds returns the feeds for urls, in the same order, and marks them as
// wanted. An unknown URL is registered and fetched in the background, so it
// comes back without items this time; once the registry is full, unknown
// URLs are skipped.
func (r *Registry) Feeds(ctx context.Context, urls []string) []Feed {
	r.mu.Lock()
	now := r.now()
	out := make([]Feed, 0, len(urls))
	var added []Feed
	skipped := 0
	for _, u := range urls {
		e, ok := r.entries[u]
		if !ok {
			if len(r.entries) >= r.max {
				skipped++
				continue
			}
			e = &entry{feed: Feed{URL: u}}
			r.entries[u] = e
			added = append(added, e.feed)
		}
		e.wanted = now
		out = append(out, e.feed)
	}
	r.mu.Unlock()

	if skipped > 0 {
		slog.Warn("feed registry full, feeds skipped", "max_feeds", r.max, "skipped", skipped)
	}
	if len(added) > 0 {
		// The fetch outlives the request that asked for it.
		go r.fetchAll(context.WithoutCancel(ctx), added)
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

	r.fetchAll(ctx, pending)
}

// fetchAll fetches feeds concurrently, within the registry's limit, and
// waits for all of them.
func (r *Registry) fetchAll(ctx context.Context, list []Feed) {
	var wg sync.WaitGroup
	for _, prev := range list {
		r.slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-r.slots }()
			next, err := r.source.Fetch(ctx, prev)
			r.store(next, err)
		})
	}
	wg.Wait()
}

// store saves the outcome of a fetch. A failure keeps the last good items
// and records the error. A visitor feed that fails before it ever worked is
// dropped instead, so a bad URL costs one fetch per visit rather than one
// per refresh for 30 days. Nothing is saved for a feed that left the
// registry meanwhile.
func (r *Registry) store(f Feed, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[f.URL]
	if !ok {
		return
	}
	if err == nil {
		e.feed = f
		return
	}
	slog.Warn("feed fetch failed", "url", f.URL, "err", err)
	if !e.pinned && e.feed.Updated.IsZero() {
		delete(r.entries, f.URL)
		return
	}
	e.feed.Err = err.Error()
}

// Add registers a feed and fetches it now, unless it is known and has
// worked before. It returns the fetched feed, or why it could not be read;
// a visitor feed that cannot be read is not kept.
func (r *Registry) Add(ctx context.Context, url string) (Feed, error) {
	r.mu.Lock()
	e, ok := r.entries[url]
	if !ok {
		if len(r.entries) >= r.max {
			r.mu.Unlock()
			return Feed{}, ErrFull
		}
		e = &entry{feed: Feed{URL: url}}
		r.entries[url] = e
	}
	e.wanted = r.now()
	prev := e.feed
	r.mu.Unlock()

	if !prev.Updated.IsZero() {
		return prev, nil
	}
	r.slots <- struct{}{}
	next, err := r.source.Fetch(ctx, prev)
	<-r.slots
	r.store(next, err)
	return next, err
}
