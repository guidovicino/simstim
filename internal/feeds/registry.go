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

// startupRetries are the waits before each new try at the default feeds that
// failed when simstim started. Together they stay under the shortest refresh
// interval, a minute.
var startupRetries = []time.Duration{3 * time.Second, 6 * time.Second, 12 * time.Second, 24 * time.Second}

// ErrFull is returned when the registry holds its maximum number of feeds
// and none of them can be replaced.
var ErrFull = errors.New("too many feeds")

// ErrLimited is returned when too many unknown feeds were asked for lately.
var ErrLimited = errors.New("too many new feeds")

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
	// onDemand limits the fetches visitors cause, so nobody can fill the
	// registry in one go or use it to probe other hosts at speed. It is one
	// limit for everybody: behind a proxy the client's address cannot be
	// trusted. Feeds that have worked before are never limited.
	onDemand bucket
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

		onDemand: newBucket(onDemandBurst, onDemandEvery),
	}
	for _, u := range defaults {
		r.entries[u] = &entry{feed: Feed{URL: u}, pinned: true}
	}
	return r
}

// Feeds returns the feeds for urls, in the same order, and marks them as
// wanted. An unknown URL is registered and fetched in the background, so it
// comes back without items this time. One that cannot be admitted comes back
// without items too, so it stays on the visitor's list, but is not
// registered: the next visit tries again.
func (r *Registry) Feeds(ctx context.Context, urls []string) []Feed {
	r.mu.Lock()
	now := r.now()
	// Mark the known ones first, so a new feed never replaces another one
	// from the same list.
	for _, u := range urls {
		if e, ok := r.entries[u]; ok {
			e.wanted = now
		}
	}
	out := make([]Feed, 0, len(urls))
	var added []Feed
	var putOff int
	var why error
	for _, u := range urls {
		e, ok := r.entries[u]
		if !ok {
			var err error
			if e, err = r.admit(u, now); err != nil {
				putOff, why = putOff+1, err
				out = append(out, Feed{URL: u})
				continue
			}
			added = append(added, e.feed)
		}
		out = append(out, e.feed)
	}
	r.mu.Unlock()

	if putOff > 0 {
		slog.Warn("new feeds put off", "count", putOff, "max_feeds", r.max, "err", why)
	}
	if len(added) > 0 {
		// The fetch outlives the request that asked for it.
		go r.fetchAll(context.WithoutCancel(ctx), added)
	}
	return out
}

// admit registers an unknown feed, within the on-demand limit. In a full
// registry it replaces the visitor feed that has gone unasked for longest,
// so filling the registry cannot lock new feeds out. The caller holds r.mu.
func (r *Registry) admit(url string, now time.Time) (*entry, error) {
	var oldest string
	if len(r.entries) >= r.max {
		wanted := now // a feed asked for right now is not replaced
		for u, e := range r.entries {
			if !e.pinned && e.wanted.Before(wanted) {
				oldest, wanted = u, e.wanted
			}
		}
		if oldest == "" {
			return nil, ErrFull
		}
	}
	if !r.onDemand.take(now) {
		return nil, ErrLimited
	}
	if oldest != "" {
		slog.Info("feed registry full, feed replaced", "max_feeds", r.max, "url", oldest)
		delete(r.entries, oldest)
	}
	e := &entry{feed: Feed{URL: url}, wanted: now}
	r.entries[url] = e
	return e, nil
}

// Run refreshes every feed now and then at each interval, until ctx ends.
// Right after the first refresh it retries the default feeds that failed.
func (r *Registry) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	r.Refresh(ctx)
	r.retryDefaults(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Refresh(ctx)
		}
	}
}

// retryDefaults fetches the default feeds that have never worked again, a
// few times and ever less often. At boot simstim may start before the network
// is ready; without this the page would stay empty until the next refresh.
func (r *Registry) retryDefaults(ctx context.Context) {
	for _, wait := range startupRetries {
		var pending []Feed
		r.mu.Lock()
		for _, e := range r.entries {
			if e.pinned && e.feed.Updated.IsZero() {
				pending = append(pending, e.feed)
			}
		}
		r.mu.Unlock()
		if len(pending) == 0 {
			return
		}
		slog.Info("default feeds not read yet, trying again", "feeds", len(pending), "in", wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		r.fetchAll(ctx, pending)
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
		wg.Go(func() { r.fetch(ctx, prev) })
	}
	wg.Wait()
}

// fetch waits for a free slot, fetches one feed and stores the outcome. When
// ctx ends first, it gives up: that says nothing about the feed, so no error
// is recorded, and a visitor feed that never worked is dropped.
func (r *Registry) fetch(ctx context.Context, prev Feed) (Feed, error) {
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		r.abandon(prev.URL, ctx.Err())
		return prev, ctx.Err()
	}
	next, err := r.source.Fetch(ctx, prev)
	if err != nil && ctx.Err() != nil {
		r.abandon(prev.URL, ctx.Err())
		return prev, ctx.Err()
	}
	r.store(next, err)
	return next, err
}

// abandon forgets a feed whose fetch was given up, unless it is a default
// feed or has worked before.
func (r *Registry) abandon(url string, why error) {
	slog.Info("feed fetch given up", "url", url, "err", why)
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.entries[url]; ok && !e.pinned && e.feed.Updated.IsZero() {
		delete(r.entries, url)
	}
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
	// An error can quote the feed, whatever its size.
	msg := clip(err.Error(), maxText)
	slog.Warn("feed fetch failed", "url", f.URL, "err", msg)
	if !e.pinned && e.feed.Updated.IsZero() {
		delete(r.entries, f.URL)
		return
	}
	e.feed.Err = msg
}

// Add registers a feed and fetches it now, unless it is known and has
// worked before. It returns the fetched feed, or why it could not be read;
// a visitor feed that cannot be read is not kept. It gives up when ctx ends.
func (r *Registry) Add(ctx context.Context, url string) (Feed, error) {
	prev, err := r.prepare(url)
	if err != nil || !prev.Updated.IsZero() {
		return prev, err
	}
	return r.fetch(ctx, prev)
}

// prepare marks a feed as wanted, registering it if needed, and returns its
// state. One that has never worked is about to be fetched, so it counts
// towards the on-demand limit even when it is registered already.
func (r *Registry) prepare(url string) (Feed, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	e, ok := r.entries[url]
	if !ok {
		e, err := r.admit(url, now)
		if err != nil {
			return Feed{}, err
		}
		return e.feed, nil
	}
	if e.feed.Updated.IsZero() && !r.onDemand.take(now) {
		return Feed{}, ErrLimited
	}
	e.wanted = now
	return e.feed, nil
}
