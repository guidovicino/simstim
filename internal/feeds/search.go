package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// feedlySearchURL is Feedly's public feed search, the one spike.news uses.
// It is undocumented and used without a token; see feed_search in the
// configuration.
const feedlySearchURL = "https://cloud.feedly.com/v3/search/feeds"

// maxQuery caps the length of a search term, in bytes.
const maxQuery = 200

// SearchResult is one feed found by a search.
type SearchResult struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// Feedly searches feeds by name through Feedly.
type Feedly struct {
	Client   *http.Client
	Endpoint string // feedlySearchURL when empty; tests point it elsewhere
}

// Search returns the feeds Feedly finds for query. Results without an
// http(s) feed URL are left out.
func (s Feedly) Search(ctx context.Context, query string) ([]SearchResult, error) {
	endpoint := s.Endpoint
	if endpoint == "" {
		endpoint = feedlySearchURL
	}
	query = strings.TrimSpace(query)
	if len(query) > maxQuery {
		query = query[:maxQuery]
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+url.Values{"query": {query}}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed search: HTTP %d", resp.StatusCode)
	}

	var body struct {
		Results []struct {
			FeedID      string `json:"feedId"`
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxFeedSize)).Decode(&body); err != nil {
		return nil, fmt.Errorf("feed search: %w", err)
	}
	out := make([]SearchResult, 0, len(body.Results))
	for _, r := range body.Results {
		u := strings.TrimPrefix(r.FeedID, "feed/")
		if p, err := url.Parse(u); err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
			continue
		}
		out = append(out, SearchResult{URL: u, Title: oneLine(r.Title), Description: oneLine(r.Description)})
	}
	return out, nil
}
