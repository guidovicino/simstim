// Package theme loads colour themes and turns them into CSS.
//
// A theme is a small TOML file; docs/THEMES.md describes the format. The
// built-in themes are embedded in the binary; a directory of the user's own
// adds to them. A theme that fails to load is logged and skipped, and never
// stops the server.
package theme

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Theme is one loaded theme.
type Theme struct {
	Name       string // identifier, from the file name: "tokyo-night"
	Title      string // display name: "Tokyo Night"
	Mode       string // "dark" or "light"
	Background string // the background colour, for the browser's theme-color
	CSS        []byte // a :root rule setting the colour variables
	Href       string // relative URL of the CSS, unique to its content
}

// colour is one colour a theme can set: its key in the file and the CSS
// variable it becomes. fallback is the CSS value used when the theme does
// not set it.
type colour struct {
	key, variable, fallback string
}

// colours lists every colour key in the order the CSS declares them.
// Required keys have no fallback.
var colours = []colour{
	{"background", "--bg", ""},
	{"foreground", "--fg", ""},
	{"accent", "--accent", ""},
	{"dark_background", "--bg-dark", "color-mix(in srgb, var(--bg) 85%, #000)"},
	{"darker_background", "--bg-darker", "color-mix(in srgb, var(--bg) 70%, #000)"},
	{"lighter_background", "--bg-lighter", "color-mix(in srgb, var(--fg) 8%, var(--bg))"},
	{"muted", "--muted", "color-mix(in srgb, var(--fg) 60%, var(--bg))"},
	{"selection", "--selection", "color-mix(in srgb, var(--accent) 30%, var(--bg))"},
	{"dark_foreground", "--fg-dark", "color-mix(in srgb, var(--fg) 80%, var(--bg))"},
	{"light_foreground", "--fg-light", "var(--fg)"},
	{"bright_foreground", "--fg-bright", "var(--fg)"},
	{"black", "--black", "var(--bg-darker)"},
	{"red", "--red", "#d14d41"},
	{"green", "--green", "#879a39"},
	{"yellow", "--yellow", "#d0a215"},
	{"blue", "--blue", "var(--accent)"},
	{"magenta", "--magenta", "var(--accent)"},
	{"cyan", "--cyan", "var(--accent)"},
	{"white", "--white", "var(--fg)"},
	{"bright_black", "--bright-black", "var(--black)"},
	{"bright_red", "--bright-red", "var(--red)"},
	{"bright_green", "--bright-green", "var(--green)"},
	{"bright_yellow", "--bright-yellow", "var(--yellow)"},
	{"bright_blue", "--bright-blue", "var(--blue)"},
	{"bright_magenta", "--bright-magenta", "var(--magenta)"},
	{"bright_cyan", "--bright-cyan", "var(--cyan)"},
	{"bright_white", "--bright-white", "var(--white)"},
}

// aliases are other names for colour keys. When a theme sets both, the full
// name wins.
var aliases = map[string]string{
	"bg":         "background",
	"fg":         "foreground",
	"dark_bg":    "dark_background",
	"darker_bg":  "darker_background",
	"lighter_bg": "lighter_background",
	"dark_fg":    "dark_foreground",
	"light_fg":   "light_foreground",
	"bright_fg":  "bright_foreground",

	"selection_background": "selection",
}

// ansi maps the 16-colour terminal palette, color0 to color15, to colour
// keys. A colour named explicitly wins over its colorN.
var ansi = []string{
	"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
	"bright_black", "bright_red", "bright_green", "bright_yellow",
	"bright_blue", "bright_magenta", "bright_cyan", "bright_white",
}

var (
	validName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	validHex  = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
)

// Parse reads one theme. name is its identifier, from the file name.
func Parse(name string, data []byte) (*Theme, error) {
	if !validName.MatchString(name) {
		return nil, fmt.Errorf("name %q must be lowercase letters, digits and dashes", name)
	}
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return nil, err
	}

	t := &Theme{Name: name, Title: title(name)}
	set := make(map[string]string) // colour key -> value
	fromANSI := make(map[string]string)
	var errs []error
	var ignored []string // keys simstim has no use for, such as other apps' settings
	for key, v := range raw {
		s, ok := v.(string)
		if !ok {
			ignored = append(ignored, key)
			continue
		}
		switch {
		case key == "name":
			t.Title = s
		case key == "mode":
			t.Mode = s
		case strings.HasPrefix(key, "color"):
			n, err := strconv.Atoi(key[len("color"):])
			if err != nil || n < 0 || n >= len(ansi) {
				ignored = append(ignored, key)
				continue
			}
			fromANSI[ansi[n]] = s
		default:
			canonical := key
			if full, ok := aliases[key]; ok {
				canonical = full
				if _, both := raw[full]; both {
					continue // the full name wins
				}
			}
			if !isColourKey(canonical) {
				ignored = append(ignored, key)
				continue
			}
			set[canonical] = s
		}
	}
	for k, v := range fromANSI {
		if _, named := set[k]; !named {
			set[k] = v
		}
	}

	if t.Mode != "dark" && t.Mode != "light" {
		errs = append(errs, fmt.Errorf(`mode must be "dark" or "light", got %q`, t.Mode))
	}
	var css strings.Builder
	css.WriteString(":root{color-scheme:" + t.Mode + ";")
	for _, c := range colours {
		v, ok := set[c.key]
		switch {
		case !ok && c.fallback == "":
			errs = append(errs, fmt.Errorf("%s is required", c.key))
		case !ok:
			v = c.fallback
		case !validHex.MatchString(v):
			errs = append(errs, fmt.Errorf("%s must be a hex colour such as #1a2b3c, got %q", c.key, v))
		}
		css.WriteString(c.variable + ":" + v + ";")
	}
	css.WriteString("}\n")
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if len(ignored) > 0 {
		sort.Strings(ignored)
		slog.Warn("theme keys ignored", "theme", name, "keys", strings.Join(ignored, " "))
	}

	t.Background = set["background"]
	t.CSS = []byte(css.String())
	sum := sha256.Sum256(t.CSS)
	t.Href = "themes/" + name + "-" + hex.EncodeToString(sum[:5]) + ".css"
	return t, nil
}

func isColourKey(key string) bool {
	for _, c := range colours {
		if c.key == key {
			return true
		}
	}
	return false
}

// title turns "rose-pine-dawn" into "Rose Pine Dawn".
func title(name string) string {
	words := strings.Split(name, "-")
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// Set is every loaded theme.
type Set struct {
	byName map[string]*Theme
	byHref map[string]*Theme
	sorted []*Theme // by title
}

// Load reads the built-in themes, one <name>.toml per theme, then the user's
// directory, which may hold <name>.toml files or <name>/colors.toml
// directories. A user theme replaces a built-in theme of the same name. An
// empty userDir is skipped. Themes that fail to load are logged and left out.
func Load(builtin fs.FS, userDir string) *Set {
	s := &Set{byName: make(map[string]*Theme), byHref: make(map[string]*Theme)}
	if entries, err := fs.ReadDir(builtin, "."); err == nil {
		for _, e := range entries {
			if name, ok := strings.CutSuffix(e.Name(), ".toml"); ok && !e.IsDir() {
				s.add(builtin, e.Name(), name, "built-in")
			}
		}
	}
	if userDir != "" {
		dir := os.DirFS(userDir)
		entries, err := fs.ReadDir(dir, ".")
		if err != nil {
			slog.Error("theme directory unreadable", "dir", userDir, "err", err)
		}
		for _, e := range entries {
			switch name, isFile := strings.CutSuffix(e.Name(), ".toml"); {
			case isFile && !e.IsDir():
				s.add(dir, e.Name(), name, userDir)
			case e.IsDir():
				if _, err := fs.Stat(dir, e.Name()+"/colors.toml"); err == nil {
					s.add(dir, e.Name()+"/colors.toml", e.Name(), userDir)
				}
			}
		}
	}
	for _, t := range s.byName {
		s.byHref[t.Href] = t
		s.sorted = append(s.sorted, t)
	}
	sort.Slice(s.sorted, func(i, j int) bool { return s.sorted[i].Title < s.sorted[j].Title })
	return s
}

func (s *Set) add(fsys fs.FS, path, name, origin string) {
	data, err := fs.ReadFile(fsys, path)
	if err == nil {
		var t *Theme
		if t, err = Parse(name, data); err == nil {
			if _, dup := s.byName[name]; dup {
				slog.Info("theme replaces a built-in one", "theme", name, "file", filepath.Join(origin, path))
			}
			s.byName[name] = t
			return
		}
	}
	slog.Error("theme skipped", "file", filepath.Join(origin, path), "err", err)
}

// Get returns the theme called name.
func (s *Set) Get(name string) (*Theme, bool) {
	t, ok := s.byName[name]
	return t, ok
}

// ByHref returns the theme whose CSS lives at href.
func (s *Set) ByHref(href string) (*Theme, bool) {
	t, ok := s.byHref[href]
	return t, ok
}

// List returns the themes for mode, "dark" or "light", by title.
func (s *Set) List(mode string) []*Theme {
	var out []*Theme
	for _, t := range s.sorted {
		if t.Mode == mode {
			out = append(out, t)
		}
	}
	return out
}
