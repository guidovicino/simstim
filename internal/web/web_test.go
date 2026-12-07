package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/guidovicino/simstim/internal/feeds"
)

type fakeStore []feeds.Section

func (f fakeStore) Sections() []feeds.Section { return f }

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestIndex(t *testing.T) {
	var many []feeds.Item
	for i := 1; i <= 4; i++ {
		many = append(many, feeds.Item{Title: fmt.Sprintf("Story %d", i), Link: fmt.Sprintf("https://example.com/%d", i)})
	}
	store := fakeStore{
		{Name: "Full", Site: "https://example.com/", Items: many},
		{Name: "Broken", Err: "HTTP 429"},
		{Name: "Waiting"},
	}

	code, body := get(t, New(store, 3), "/")
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	for _, want := range []string{
		`<a href="https://example.com/">Full</a>`,
		`Story 3`,
		`<ol start="4">`,
		`Story 4`,
		`Unavailable (HTTP 429)`,
		`Loading…`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Index(body, "Show more") > strings.Index(body, "Story 4") {
		t.Error("Story 4 should sit behind Show more")
	}
}

func TestNoShowMoreWhenFew(t *testing.T) {
	store := fakeStore{{Name: "Short", Items: []feeds.Item{{Title: "Only", Link: "https://example.com/"}}}}
	_, body := get(t, New(store, 15), "/")
	if strings.Contains(body, "Show more") {
		t.Error("Show more rendered for a short section")
	}
}

func TestStaticAndNotFound(t *testing.T) {
	h := New(fakeStore{}, 15)
	if code, _ := get(t, h, "/static/style.css"); code != http.StatusOK {
		t.Errorf("style.css: status %d", code)
	}
	if code, _ := get(t, h, "/nope"); code != http.StatusNotFound {
		t.Errorf("/nope: status %d", code)
	}
}
