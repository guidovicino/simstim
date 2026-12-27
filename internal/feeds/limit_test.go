package feeds

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestBucket(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	b := newBucket(2, time.Minute)
	for i, want := range []bool{true, true, false} {
		if got := b.take(now); got != want {
			t.Errorf("take %d = %v, want %v", i+1, got, want)
		}
	}
	if b.take(now.Add(59 * time.Second)) {
		t.Error("a token came back too early")
	}
	if now = now.Add(time.Minute); !b.take(now) || b.take(now) {
		t.Error("a minute should bring back exactly one token")
	}
	if now = now.Add(time.Hour); !b.take(now) || !b.take(now) || b.take(now) {
		t.Error("a long rest should refill to the capacity and no further")
	}
}

func TestRegistryLimitsNewFeeds(t *testing.T) {
	ctx := context.Background()
	src := &fakeSource{}
	r := NewRegistry(src, []string{"https://default.example"}, 1000)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	r.Refresh(ctx)
	if _, err := r.Add(ctx, "https://known.example"); err != nil {
		t.Fatal(err)
	}

	// Use up the rest through page visits: both ways in share the limit.
	var urls []string
	for i := range onDemandBurst {
		urls = append(urls, fmt.Sprintf("https://%d.example", i))
	}
	got := r.Feeds(ctx, urls)
	if len(got) != onDemandBurst || got[onDemandBurst-1].URL != urls[onDemandBurst-1] {
		t.Fatalf("feeds past the limit should still be listed, got %d", len(got))
	}
	r.mu.Lock()
	n := len(r.entries)
	r.mu.Unlock()
	if want := 2 + onDemandBurst - 1; n != want {
		t.Errorf("%d feeds registered, want %d", n, want)
	}
	if _, err := r.Add(ctx, "https://late.example"); !errors.Is(err, ErrLimited) {
		t.Errorf("err = %v, want ErrLimited", err)
	}

	// Feeds that work are served as ever.
	if _, err := r.Add(ctx, "https://known.example"); err != nil {
		t.Errorf("a known feed was limited: %v", err)
	}
	if got := r.Feeds(ctx, []string{"https://default.example", "https://known.example"}); len(got) != 2 || len(got[0].Items) != 1 || len(got[1].Items) != 1 {
		t.Errorf("known feeds were limited: %+v", got)
	}

	now = now.Add(onDemandEvery)
	if _, err := r.Add(ctx, "https://late.example"); err != nil {
		t.Errorf("after a while: %v", err)
	}
}

// blockingSource fetches nothing until ctx ends.
type blockingSource struct{ started chan struct{} }

func (s blockingSource) Fetch(ctx context.Context, prev Feed) (Feed, error) {
	s.started <- struct{}{}
	<-ctx.Done()
	return prev, ctx.Err()
}

func registered(r *Registry, url string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.entries[url]
	return ok
}

// within fails the test when f takes longer than two seconds.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not stop when its context ended", what)
	}
}

func TestRegistryStopsWaitingForASlot(t *testing.T) {
	src := &fakeSource{}
	r := NewRegistry(src, []string{"https://default.example"}, 10)
	for range parallelFetches {
		r.slots <- struct{}{} // every slot is taken
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	within(t, "Add", func() {
		if _, err := r.Add(ctx, "https://new.example"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
	})
	if registered(r, "https://new.example") {
		t.Error("a feed nobody waited for should not stay")
	}
	within(t, "Refresh", func() { r.Refresh(ctx) })
	if len(src.fetched) != 0 {
		t.Errorf("fetched %v without a slot", src.fetched)
	}
	if d := r.Feeds(context.Background(), []string{"https://default.example"}); len(d) != 1 || d[0].Err != "" {
		t.Errorf("giving up is not the feed's error: %+v", d)
	}
	if len(r.slots) != parallelFetches {
		t.Errorf("%d slots taken, want %d", len(r.slots), parallelFetches)
	}
}

func TestRegistryAddStopsMidFetch(t *testing.T) {
	src := blockingSource{started: make(chan struct{}, 1)}
	r := NewRegistry(src, []string{"https://default.example"}, 10)
	for _, u := range []string{"https://new.example", "https://default.example"} {
		ctx, cancel := context.WithCancel(context.Background())
		go func() { <-src.started; cancel() }()
		within(t, "Add", func() {
			if _, err := r.Add(ctx, u); !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v", err)
			}
		})
	}
	if registered(r, "https://new.example") {
		t.Error("a feed whose visitor left should not stay")
	}
	if d := r.Feeds(context.Background(), []string{"https://default.example"}); len(d) != 1 || d[0].Err != "" {
		t.Errorf("a visitor leaving is not the feed's error: %+v", d)
	}
	if len(r.slots) != 0 {
		t.Error("slot not released")
	}
}
