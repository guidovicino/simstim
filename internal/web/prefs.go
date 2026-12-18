package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/guidovicino/simstim/internal/theme"
)

// prefsCookie holds the visitor's appearance choices as URI-encoded JSON.
// static/app.js writes it.
const prefsCookie = "prefs"

// Prefs is how the visitor wants the page to look and behave.
type Prefs struct {
	ThemeDark   string `json:"theme_dark"`
	ThemeLight  string `json:"theme_light"`
	Mode        string `json:"mode"`
	Font        string `json:"font"`
	Size        string `json:"size"`
	Sinister    bool   `json:"sinister"`     // left-handed: controls on the left
	NoShortcuts bool   `json:"no_shortcuts"` // keyboard shortcuts switched off
	NoAge       bool   `json:"no_age"`       // when each source last published, hidden
	Collapsed   int    `json:"collapsed"`    // headlines shown before "Show More"
	Expanded    int    `json:"expanded"`     // headlines shown after; 0 for all
}

// readPrefs returns the visitor's preferences. Anything missing, unknown or
// malformed takes the default, field by field.
func readPrefs(r *http.Request, def Prefs, themes *theme.Set) Prefs {
	p := def
	p.Collapsed, p.Expanded = defaultCollapsed, defaultExpanded
	if c, err := r.Cookie(prefsCookie); err == nil {
		if raw, err := url.PathUnescape(c.Value); err == nil {
			if json.Unmarshal([]byte(raw), &p) != nil {
				p = def
				p.Collapsed, p.Expanded = defaultCollapsed, defaultExpanded
			}
		}
	}
	// ?theme=name shows that theme for this request only, whatever the
	// device prefers; the cookie is left alone.
	if t, ok := themes.Get(r.URL.Query().Get("theme")); ok {
		if t.Mode == "dark" {
			p.ThemeDark = t.Name
		} else {
			p.ThemeLight = t.Name
		}
		p.Mode = t.Mode
	}
	if t, ok := themes.Get(p.ThemeDark); !ok || t.Mode != "dark" {
		p.ThemeDark = def.ThemeDark
	}
	if t, ok := themes.Get(p.ThemeLight); !ok || t.Mode != "light" {
		p.ThemeLight = def.ThemeLight
	}
	if !slices.Contains(config.Modes, p.Mode) {
		p.Mode = def.Mode
	}
	if !slices.Contains(config.Fonts, p.Font) {
		p.Font = def.Font
	}
	if !slices.Contains(config.Sizes, p.Size) {
		p.Size = def.Size
	}
	if !slices.Contains(collapsedCounts, p.Collapsed) {
		p.Collapsed = defaultCollapsed
	}
	if !slices.Contains(expandedCounts, p.Expanded) {
		p.Expanded = defaultExpanded
	}
	return p
}

// media returns the media attributes for the dark and light theme
// stylesheets: in auto mode the device decides, otherwise one of them is
// switched off.
func media(mode string) (dark, light string) {
	switch mode {
	case "dark":
		return "all", "not all"
	case "light":
		return "not all", "all"
	default:
		return "(prefers-color-scheme: dark)", "(prefers-color-scheme: light)"
	}
}
