// Package config loads simstim's settings and feed list from a TOML file.
//
// The defaults live in default.toml, embedded in the binary, so simstim runs
// with no configuration at all. A user file only needs the settings it changes.
package config

import (
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed default.toml
var defaultTOML string

// Config is the complete runtime configuration.
type Config struct {
	Items   int           `toml:"items"`
	Refresh time.Duration `toml:"refresh"`
	Feeds   []Feed        `toml:"feed"`
}

// Feed is one news source.
type Feed struct {
	Name string `toml:"name"`
	URL  string `toml:"url"`
}

// Default returns the built-in configuration.
func Default() Config {
	var c Config
	if _, err := toml.Decode(defaultTOML, &c); err != nil {
		panic("config: embedded default.toml is invalid: " + err.Error())
	}
	return c
}

// Load reads the file at path and fills every unset value from the defaults.
// An empty path returns the defaults.
func Load(path string) (Config, error) {
	def := Default()
	if path == "" {
		return def, def.validate()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var c Config
	md, err := toml.Decode(string(data), &c)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		return Config{}, fmt.Errorf("%s: unknown setting %q", path, unknown[0].String())
	}

	if c.Items == 0 {
		c.Items = def.Items
	}
	if c.Refresh == 0 {
		c.Refresh = def.Refresh
	}
	if len(c.Feeds) == 0 {
		c.Feeds = def.Feeds
	}
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func (c Config) validate() error {
	var errs []error
	if c.Items < 1 || c.Items > 100 {
		errs = append(errs, fmt.Errorf("items must be between 1 and 100, got %d", c.Items))
	}
	if c.Refresh < time.Minute {
		errs = append(errs, fmt.Errorf("refresh must be at least 1m, got %s", c.Refresh))
	}
	for i, f := range c.Feeds {
		if strings.TrimSpace(f.Name) == "" {
			errs = append(errs, fmt.Errorf("feed %d: name is empty", i+1))
		}
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("feed %d (%s): url must be an http(s) address, got %q", i+1, f.Name, f.URL))
		}
	}
	return errors.Join(errs...)
}
