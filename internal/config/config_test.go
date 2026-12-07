package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDefaults(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if c.Refresh != time.Minute || c.MaxFeeds != 1000 || c.AllowPrivateNetworks || c.FeedSearch {
		t.Errorf("got %+v", c)
	}
	if n := len(c.Defaults.Feeds); n != 20 {
		t.Errorf("got %d default feeds, want 20", n)
	}
	d := c.Defaults
	if d.ThemeDark != "tokyo-night" || d.ThemeLight != "catppuccin-latte" || d.Mode != "auto" || d.Font != "system" || d.Size != "normal" {
		t.Errorf("appearance defaults: %+v", d)
	}
	if c.Defaults.Feeds[0] != "https://feeds.bbci.co.uk/news/rss.xml?edition=uk" {
		t.Errorf("first default feed = %q", c.Defaults.Feeds[0])
	}
}

func TestPartialFileKeepsDefaults(t *testing.T) {
	c, err := Load(writeFile(t, "refresh = \"5m\"\nallow_private_networks = true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Refresh != 5*time.Minute || !c.AllowPrivateNetworks {
		t.Errorf("overrides not applied: %+v", c)
	}
	if len(c.Defaults.Feeds) != 20 || c.MaxFeeds != 1000 {
		t.Errorf("defaults not kept: %d feeds, max %d", len(c.Defaults.Feeds), c.MaxFeeds)
	}
}

func TestUserFeedsReplaceDefaults(t *testing.T) {
	c, err := Load(writeFile(t, "[defaults]\nfeeds = [\"https://example.com/feed\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Defaults.Feeds) != 1 || c.Defaults.Feeds[0] != "https://example.com/feed" {
		t.Errorf("got %v", c.Defaults.Feeds)
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key":     "refrsh = \"1m\"\n",
		"unknown section": "[defaults]\nfeed = []\n",
		"short refresh":   "refresh = \"10s\"\n",
		"max below list":  "max_feeds = 5\n",
		"bad url":         "[defaults]\nfeeds = [\"ftp://example.com\"]\n",
		"relative url":    "[defaults]\nfeeds = [\"/feed\"]\n",
		"duplicate url":   "[defaults]\nfeeds = [\"https://a.example/\", \"https://a.example/\"]\n",
		"bad toml":        "refresh = \n",
		"bad mode":        "[defaults]\nmode = \"dim\"\n",
		"bad font":        "[defaults]\nfont = \"comic-sans\"\n",
		"bad size":        "[defaults]\nsize = \"huge\"\n",
		"empty theme":     "[defaults]\ntheme_dark = \"\"\n",
		"bad public url":  "public_url = \"news.example.com\"\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writeFile(t, content)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestErrorNamesTheFile(t *testing.T) {
	path := writeFile(t, "refrsh = 1\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("error %v does not mention %s", err, path)
	}
}
