package feeds

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFeedlySearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("query"); q != "new york" {
			t.Errorf("query = %q", q)
		}
		fmt.Fprint(w, `{"results": [
			{"feedId": "feed/http://www.nytimes.com/services/xml/rss/nyt/HomePage.xml", "title": "NYT >\n Top Stories", "description": "News"},
			{"feedId": "feed/javascript:alert(1)", "title": "Bad"},
			{"feedId": "user/123/category/global.all", "title": "Not a feed"}
		]}`)
	}))
	defer srv.Close()

	got, err := Feedly{Client: srv.Client(), Endpoint: srv.URL}.Search(context.Background(), " new york ")
	if err != nil {
		t.Fatal(err)
	}
	want := SearchResult{URL: "http://www.nytimes.com/services/xml/rss/nyt/HomePage.xml", Title: "NYT > Top Stories", Description: "News"}
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %+v", got)
	}
}

func TestFeedlySearchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	if _, err := (Feedly{Client: srv.Client(), Endpoint: srv.URL}).Search(context.Background(), "x"); err == nil {
		t.Error("expected an error")
	}
}
