// Package config loads simstim's settings from a TOML file.
//
// The defaults live in default.toml, embedded in the binary, so simstim runs
// with no configuration at all. A user file only needs the settings it
// changes: it is decoded on top of the defaults.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed default.toml
var defaultTOML string

// Config is the complete runtime configuration.
type Config struct {
	Refresh              time.Duration `toml:"refresh"`
	MaxFeeds             int           `toml:"max_feeds"`
	AllowPrivateNetworks bool          `toml:"allow_private_networks"`
	FeedSearch           bool          `toml:"feed_search"`
	PublicURL            string        `toml:"public_url"`
	Defaults             Defaults      `toml:"defaults"`
}

// Defaults is what a visitor sees before changing anything.
type Defaults struct {
	Feeds      []string `toml:"feeds"`
	ThemeDark  string   `toml:"theme_dark"`
	ThemeLight string   `toml:"theme_light"`
	Mode       string   `toml:"mode"`
	Font       string   `toml:"font"`
	Size       string   `toml:"size"`
}

// The choices a visitor has for each preference. Themes are not listed:
// they are whatever the theme directories hold.
var (
	Modes = []string{"auto", "dark", "light"}
	Fonts = []string{"system", "inter", "ia-writer-quattro", "ibm-plex-serif", "jetbrains-mono"}
	Sizes = []string{"small", "normal", "large"}
)

// Load returns the defaults overridden by the file at path. An empty path
// returns the defaults.
func Load(path string) (Config, error) {
	var c Config
	if _, err := toml.Decode(defaultTOML, &c); err != nil {
		panic("config: embedded default.toml is invalid: " + err.Error())
	}
	if path == "" {
		return c, c.validate()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	md, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		return Config{}, fmt.Errorf("%s: unknown setting %q", path, unknown[0].String())
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func (c Config) validate() error {
	var errs []error
	if c.PublicURL != "" && !IsFeedURL(c.PublicURL) {
		errs = append(errs, fmt.Errorf("public_url must be an http(s) address, got %q", c.PublicURL))
	}
	if c.Refresh < time.Minute {
		errs = append(errs, fmt.Errorf("refresh must be at least 1m, got %s", c.Refresh))
	}
	if c.MaxFeeds < len(c.Defaults.Feeds) || c.MaxFeeds < 1 {
		errs = append(errs, fmt.Errorf("max_feeds must be at least 1 and cover the %d default feeds, got %d", len(c.Defaults.Feeds), c.MaxFeeds))
	}
	for _, c := range []struct {
		key, value string
		choices    []string
	}{
		{"defaults.mode", c.Defaults.Mode, Modes},
		{"defaults.font", c.Defaults.Font, Fonts},
		{"defaults.size", c.Defaults.Size, Sizes},
	} {
		if !slices.Contains(c.choices, c.value) {
			errs = append(errs, fmt.Errorf("%s must be one of %s, got %q", c.key, strings.Join(c.choices, ", "), c.value))
		}
	}
	if c.Defaults.ThemeDark == "" || c.Defaults.ThemeLight == "" {
		errs = append(errs, errors.New("defaults.theme_dark and defaults.theme_light must name a theme"))
	}
	seen := make(map[string]bool)
	for i, f := range c.Defaults.Feeds {
		if !IsFeedURL(f) {
			errs = append(errs, fmt.Errorf("defaults.feeds[%d]: must be an http(s) address, got %q", i, f))
		}
		if seen[f] {
			errs = append(errs, fmt.Errorf("defaults.feeds[%d]: %q is listed twice", i, f))
		}
		seen[f] = true
	}
	return errors.Join(errs...)
}

// IsFeedURL reports whether s is an absolute http or https URL.
func IsFeedURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
