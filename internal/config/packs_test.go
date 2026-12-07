package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// readPack returns the feed URLs of a pack file in packs/, in the format the
// import button reads: one URL per line, blank lines and # comments skipped.
func readPack(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		urls = append(urls, line)
	}
	return urls
}

func TestPacks(t *testing.T) {
	paths, err := filepath.Glob("../../packs/*.txt")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no packs found: %v", err)
	}
	for _, path := range paths {
		urls := readPack(t, path)
		if len(urls) == 0 {
			t.Errorf("%s: no feeds", path)
		}
		seen := map[string]bool{}
		for _, u := range urls {
			if !IsFeedURL(u) {
				t.Errorf("%s: not a feed URL: %q", path, u)
			}
			if seen[u] {
				t.Errorf("%s: duplicate %q", path, u)
			}
			seen[u] = true
		}
	}
}

func TestSpikePackMatchesDefaults(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if got := readPack(t, "../../packs/spike.txt"); !slices.Equal(got, c.Defaults.Feeds) {
		t.Errorf("packs/spike.txt differs from the default feeds in default.toml")
	}
}
