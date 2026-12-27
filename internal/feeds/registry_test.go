package feeds

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeSource returns one item per feed, or an error for the URLs in failing.
type fakeSource struct {
	mu      sync.Mutex
	failing map[string]bool
	fetched []string
}

func (f *fakeSource) Fetch(_ context.Context, prev Feed) (Feed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetched = append(f.fetched, prev.URL)
	if f.failing[prev.URL] {
		return prev, errors.New("boom")
	}
	next := prev
	next.Title = "Title of " + prev.URL
	next.Items = []Item{{Title: "Story", Link: prev.URL + "/1"}}
	next.Updated = time.Now()
	next.Err = ""
	return next, nil
}

// waitFor polls cond for up to a second; on-demand fetches run in the
// background.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for range 100 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met within a second")
}

func TestRegistryFeeds(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{failing: map[string]bool{}}
	r := NewRegistry(src, []string{"https://a.example", "https://b.example"}, 10)
	r.Refresh(ctx)

	got := r.Feeds(ctx, []string{"https://b.example", "https://a.example"})
	if len(got) != 2 || got[0].URL != "https://b.example" || got[1].URL != "https://a.example" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Title != "Title of https://b.example" || len(got[0].Items) != 1 {
		t.Errorf("feed not fetched: %+v", got[0])
	}

	src.failing["https://a.example"] = true
	r.Refresh(ctx)
	a := r.Feeds(ctx, []string{"https://a.example"})[0]
	if a.Err != "boom" || len(a.Items) != 1 {
		t.Errorf("failure should keep items and report the error: %+v", a)
	}
}

func TestRegistryRegistersUnknownFeeds(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{failing: map[string]bool{"https://bad.example": true}}
	r := NewRegistry(src, []string{"https://default.example"}, 10)

	got := r.Feeds(ctx, []string{"https://new.example", "https://bad.example", "https://default.example"})
	if len(got) != 3 || got[0].URL != "https://new.example" || len(got[0].Items) != 0 {
		t.Fatalf("new feeds should come back registered and empty: %+v", got)
	}

	waitFor(t, func() bool { return len(r.Feeds(ctx, []string{"https://new.example"})[0].Items) == 1 })
	waitFor(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		_, ok := r.entries["https://bad.example"]
		return !ok
	})

	// A default feed that has never worked stays.
	src.mu.Lock()
	src.failing["https://default.example"] = true
	src.mu.Unlock()
	r.Refresh(ctx)
	if d := r.Feeds(ctx, []string{"https://default.example"}); len(d) != 1 || d[0].Err != "boom" {
		t.Errorf("default feed after failure: %+v", d)
	}
}

func TestRegistryCapAndExpiry(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{}
	r := NewRegistry(src, []string{"https://default.example"}, 2)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }

	got := r.Feeds(ctx, []string{"https://visitor.example", "https://another.example"})
	if len(got) != 2 || got[1].URL != "https://another.example" {
		t.Fatalf("a feed without room should stay on the visitor's list: %+v", got)
	}
	if registered(r, "https://another.example") {
		t.Fatal("a feed should not replace another one from the same list")
	}
	waitFor(t, func() bool { return len(r.Feeds(ctx, []string{"https://visitor.example"})[0].Items) == 1 })

	now = now.Add(expireAfter - time.Hour)
	r.Refresh(ctx)
	if len(r.Feeds(ctx, []string{"https://visitor.example"})[0].Items) != 1 {
		t.Fatal("visitor feed expired too early")
	}

	// Feeds marked it as wanted just now; let 30 days pass without a visit.
	now = now.Add(expireAfter + time.Hour)
	src.mu.Lock()
	src.fetched = nil
	src.mu.Unlock()
	r.Refresh(ctx)
	src.mu.Lock()
	fetched := src.fetched
	src.mu.Unlock()
	if len(fetched) != 1 || fetched[0] != "https://default.example" {
		t.Errorf("fetched %v after expiry, want only the default", fetched)
	}
	if got := r.Feeds(ctx, []string{"https://another.example"}); len(got) != 1 {
		t.Errorf("expiry should free a slot: %+v", got)
	}
}

func TestRegistryAdd(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{failing: map[string]bool{"https://bad.example": true}}
	r := NewRegistry(src, []string{"https://default.example"}, 3)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }

	f, err := r.Add(ctx, "https://new.example")
	if err != nil || f.Title != "Title of https://new.example" {
		t.Fatalf("Add = %+v, %v", f, err)
	}
	src.fetched = nil
	if _, err := r.Add(ctx, "https://new.example"); err != nil || len(src.fetched) != 0 {
		t.Errorf("a known, working feed should not be fetched again: %v, fetched %v", err, src.fetched)
	}

	if _, err := r.Add(ctx, "https://bad.example"); err == nil {
		t.Error("a failing feed should be an error")
	}
	if got := r.Feeds(ctx, []string{"https://bad.example"}); len(got) != 1 || len(got[0].Items) != 0 {
		t.Errorf("bad feed: %+v", got)
	}
	waitFor(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		_, ok := r.entries["https://bad.example"]
		return !ok
	})

	r.Feeds(ctx, []string{"https://third.example"})
	waitFor(t, func() bool { return len(r.Feeds(ctx, []string{"https://third.example"})[0].Items) == 1 })
	if _, err := r.Add(ctx, "https://fourth.example"); !errors.Is(err, ErrFull) {
		t.Errorf("err = %v, want ErrFull", err)
	}
}

func TestRegistryReplacesOldestWhenFull(t *testing.T) {
	ctx := context.Background()
	r := NewRegistry(&fakeSource{}, []string{"https://default.example"}, 3)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	add := func(u string) {
		t.Helper()
		now = now.Add(time.Hour)
		if _, err := r.Add(ctx, u); err != nil {
			t.Fatalf("Add(%s): %v", u, err)
		}
	}
	add("https://a.example")
	add("https://b.example")
	add("https://a.example") // asked for again: b is now the oldest
	add("https://c.example")
	if registered(r, "https://b.example") || !registered(r, "https://a.example") || !registered(r, "https://default.example") {
		t.Error("a new feed should replace the visitor feed unasked for longest")
	}

	// A page visit replaces too, but never a feed of its own list, whatever
	// the order: a, the oldest, is on it, so c goes.
	now = now.Add(time.Hour)
	r.Feeds(ctx, []string{"https://d.example", "https://a.example"})
	if registered(r, "https://c.example") || !registered(r, "https://a.example") || !registered(r, "https://d.example") {
		t.Error("a new feed should not replace one from the same list")
	}

	// Over the limit nothing is replaced.
	now = now.Add(time.Second)
	r.mu.Lock()
	r.onDemand.tokens = 0
	r.mu.Unlock()
	if _, err := r.Add(ctx, "https://e.example"); !errors.Is(err, ErrLimited) {
		t.Errorf("err = %v, want ErrLimited", err)
	}
	if !registered(r, "https://a.example") || !registered(r, "https://d.example") {
		t.Error("a refused feed should not cost another its place")
	}
}

// setFailing makes the source fail for exactly these URLs from now on.
func (f *fakeSource) setFailing(urls ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failing = make(map[string]bool)
	for _, u := range urls {
		f.failing[u] = true
	}
}

// count returns how many times url was fetched.
func (f *fakeSource) count(url string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, u := range f.fetched {
		if u == url {
			n++
		}
	}
	return n
}

// These tests run on synctest's fake clock, so the waits take no time.

func TestRunRetriesDefaultsAtStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const a, b = "https://a.example", "https://b.example"
		src := &fakeSource{}
		src.setFailing(a, b) // the network is not ready
		r := NewRegistry(src, []string{a, b}, 10)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.Run(ctx, time.Hour)

		time.Sleep(4 * time.Second) // past the retry at 3s
		if src.count(a) != 2 {
			t.Errorf("%d fetches after the first retry, want 2", src.count(a))
		}
		src.setFailing(b)           // the network is up, b is really broken
		time.Sleep(6 * time.Second) // past the retry at 9s
		if got := r.Feeds(ctx, []string{a}); len(got[0].Items) != 1 || got[0].Err != "" {
			t.Errorf("not recovered after the network came up: %+v", got[0])
		}

		time.Sleep(49 * time.Minute)
		if src.count(a) != 3 {
			t.Errorf("a working feed was fetched %d times, want 3", src.count(a))
		}
		if want := 1 + len(startupRetries); src.count(b) != want {
			t.Errorf("a broken feed was fetched %d times, want %d", src.count(b), want)
		}
		time.Sleep(11 * time.Minute) // the hourly refresh goes on as usual
		if src.count(a) != 4 {
			t.Errorf("%d fetches after the next refresh, want 4", src.count(a))
		}
	})
}

func TestRunStopsWhileRetrying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := &fakeSource{}
		src.setFailing("https://a.example")
		r := NewRegistry(src, []string{"https://a.example"}, 10)
		ctx, cancel := context.WithCancel(context.Background())
		done := false
		go func() { r.Run(ctx, time.Hour); done = true }()
		time.Sleep(time.Second)
		cancel()
		synctest.Wait()
		if !done {
			t.Error("Run did not stop during the wait for a retry")
		}
	})
}

func TestStartupRetriesFitInARefresh(t *testing.T) {
	var total time.Duration
	for _, wait := range startupRetries {
		total += wait
	}
	if total >= time.Minute {
		t.Errorf("retries take %s, longer than the shortest refresh interval", total)
	}
}
