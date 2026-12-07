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
	next.Err = ""
	return next, nil
}

func TestRegistryFeeds(t *testing.T) {
	src := &fakeSource{failing: map[string]bool{}}
	r := NewRegistry(src, []string{"https://a.example", "https://b.example"}, 10)
	r.Refresh(context.Background())

	got := r.Feeds([]string{"https://b.example", "https://unknown.example", "https://a.example"})
	if len(got) != 2 || got[0].URL != "https://b.example" || got[1].URL != "https://a.example" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Title != "Title of https://b.example" || len(got[0].Items) != 1 {
		t.Errorf("feed not fetched: %+v", got[0])
	}

	src.failing["https://a.example"] = true
	r.Refresh(context.Background())
	a := r.Feeds([]string{"https://a.example"})[0]
	if a.Err != "boom" || len(a.Items) != 1 {
		t.Errorf("failure should keep items and report the error: %+v", a)
	}
}

func TestRegistryCapAndExpiry(t *testing.T) {
	src := &fakeSource{}
	r := NewRegistry(src, []string{"https://default.example"}, 2)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }

	if err := r.Add("https://visitor.example"); err != nil {
		t.Fatal(err)
	}
	if err := r.Add("https://visitor.example"); err != nil {
		t.Errorf("re-adding a known feed: %v", err)
	}
	if err := r.Add("https://another.example"); !errors.Is(err, ErrFull) {
		t.Errorf("err = %v, want ErrFull", err)
	}

	now = now.Add(expireAfter - time.Hour)
	r.Refresh(context.Background())
	if len(r.Feeds([]string{"https://visitor.example"})) != 1 {
		t.Fatal("visitor feed expired too early")
	}

	// Feeds marked it as wanted just now; let 30 days pass without a visit.
	now = now.Add(expireAfter + time.Hour)
	src.fetched = nil
	r.Refresh(context.Background())
	if len(r.Feeds([]string{"https://visitor.example"})) != 0 {
		t.Error("visitor feed should have expired")
	}
	if len(r.Feeds([]string{"https://default.example"})) != 1 {
		t.Error("default feeds never expire")
	}
	if len(src.fetched) != 1 || src.fetched[0] != "https://default.example" {
		t.Errorf("fetched %v after expiry", src.fetched)
	}
	if err := r.Add("https://another.example"); err != nil {
		t.Errorf("expiry should free a slot: %v", err)
	}
}
