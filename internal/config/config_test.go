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
	if c.Items != 15 || c.Refresh != 15*time.Minute {
		t.Errorf("got items=%d refresh=%s", c.Items, c.Refresh)
	}
	if len(c.Feeds) != 21 {
		t.Errorf("got %d default feeds, want 21", len(c.Feeds))
	}
}

func TestPartialFileKeepsDefaults(t *testing.T) {
	c, err := Load(writeFile(t, "items = 10\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Items != 10 {
		t.Errorf("items = %d, want 10", c.Items)
	}
	if len(c.Feeds) != 21 || c.Refresh != 15*time.Minute {
		t.Errorf("defaults not kept: %d feeds, refresh %s", len(c.Feeds), c.Refresh)
	}
}

func TestUserFeedsReplaceDefaults(t *testing.T) {
	c, err := Load(writeFile(t, `
[[feed]]
name = "Example"
url  = "https://example.com/feed"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Feeds) != 1 || c.Feeds[0].Name != "Example" {
		t.Errorf("got %+v", c.Feeds)
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key": "itmes = 10\n",
		"bad items":   "items = 500\n",
		"bad refresh": "refresh = \"10s\"\n",
		"bad url":     "[[feed]]\nname = \"x\"\nurl = \"ftp://example.com\"\n",
		"no name":     "[[feed]]\nurl = \"https://example.com\"\n",
		"bad toml":    "items = \n",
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
	path := writeFile(t, "itmes = 1\n")
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("error %v does not mention %s", err, path)
	}
}
