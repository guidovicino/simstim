package feeds

import (
	"context"
	"errors"
	"sync"
	"testing"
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
	if len(got) != 1 || got[0].URL != "https://visitor.example" {
		t.Fatalf("a full registry should skip unknown feeds: %+v", got)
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
