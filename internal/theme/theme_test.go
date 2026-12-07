package theme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/guidovicino/simstim/themes"
)

func TestBuiltinThemes(t *testing.T) {
	set := Load(themes.FS, "")
	if n := len(set.List("dark")) + len(set.List("light")); n != 54 {
		t.Errorf("%d built-in themes loaded, want 54 (see the log for skipped ones)", n)
	}
	for _, name := range []string{"tokyo-night", "catppuccin-latte"} {
		if _, ok := set.Get(name); !ok {
			t.Errorf("default theme %s missing", name)
		}
	}
	rp, _ := set.Get("rose-pine")
	if rp.Title != "Rosé Pine" || rp.Mode != "dark" || rp.Background != "#191724" {
		t.Errorf("rose-pine: %+v", rp)
	}
}

func TestParse(t *testing.T) {
	th, err := Parse("my-theme", []byte(`
mode = "light"
bg = "#ffffff"
fg = "#111"
accent = "#0055aa"
color1 = "#aa0000"
color2 = "#00aa00"
green = "#008800"
`))
	if err != nil {
		t.Fatal(err)
	}
	css := string(th.CSS)
	for _, want := range []string{
		":root{color-scheme:light;",
		"--bg:#ffffff;", "--fg:#111;", "--accent:#0055aa;",
		"--red:#aa0000;",   // from color1
		"--green:#008800;", // the explicit name wins over color2
		"--muted:color-mix(in srgb, var(--fg) 60%, var(--bg));",
		"--bright-red:var(--red);",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("CSS lacks %q:\n%s", want, css)
		}
	}
	if th.Title != "My Theme" || !strings.HasPrefix(th.Href, "themes/my-theme-") || !strings.HasSuffix(th.Href, ".css") {
		t.Errorf("title %q, href %q", th.Title, th.Href)
	}
}

func TestParseErrors(t *testing.T) {
	base := "mode = \"dark\"\nbackground = \"#000000\"\nforeground = \"#ffffff\"\naccent = \"#ff0000\"\n"
	cases := map[string]string{
		"missing accent": "mode = \"dark\"\nbackground = \"#000\"\nforeground = \"#fff\"\n",
		"bad mode":       strings.Replace(base, `"dark"`, `"dim"`, 1),
		"bad colour":     base + "muted = \"grey\"\n",
		"bad toml":       "mode = \n",
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse("x", []byte(data)); err == nil {
				t.Error("expected an error")
			}
		})
	}
	if _, err := Parse("Bad Name", []byte(base)); err == nil {
		t.Error("a name with spaces should be rejected")
	}
	// Keys meant for other programs are ignored, not fatal.
	extra := base + "cursor = \"#ffffff\"\norange = \"#ff8800\"\ncolor16 = \"#ffffff\"\nhyprland_active_border = \"rgba(F8F8F2ee) 45deg\"\nopacity = 0.9\nselection_background = \"#333333\"\n"
	th, err := Parse("extra", []byte(extra))
	if err != nil {
		t.Fatalf("extra keys: %v", err)
	}
	both, err := Parse("both", []byte(base+"bg = \"#111111\"\n"))
	if err != nil || !strings.Contains(string(both.CSS), "--bg:#000000;") {
		t.Errorf("with bg and background set, background should win: %v", err)
	}
	if !strings.Contains(string(th.CSS), "--selection:#333333;") {
		t.Error("selection_background should set the selection colour")
	}
	if _, err := Parse("Bad-", []byte(base)); err == nil {
		t.Error("a name ending in a dash should be rejected")
	}
}

func TestUserDirectory(t *testing.T) {
	dir := t.TempDir()
	write := func(path, data string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ok := "mode = \"dark\"\nbackground = \"#000000\"\nforeground = \"#ffffff\"\naccent = \"#ff0000\"\n"
	write("plain.toml", ok)
	write("folder/colors.toml", strings.Replace(ok, "dark", "light", 1))
	write("broken.toml", "mode = \"dark\"\n")
	write("nord.toml", ok+"name = \"My Nord\"\n")
	write("notes.txt", "ignored")

	builtin := fstest.MapFS{"nord.toml": {Data: []byte(ok)}}
	set := Load(builtin, dir)
	if _, ok := set.Get("plain"); !ok {
		t.Error("plain.toml not loaded")
	}
	if f, ok := set.Get("folder"); !ok || f.Mode != "light" {
		t.Error("folder/colors.toml not loaded")
	}
	if _, ok := set.Get("broken"); ok {
		t.Error("a broken theme should be skipped")
	}
	if n, _ := set.Get("nord"); n.Title != "My Nord" {
		t.Error("a user theme should replace the built-in one of the same name")
	}
	if p, _ := set.Get("plain"); p != nil {
		if got, ok := set.ByHref(p.Href); !ok || got != p {
			t.Error("ByHref does not find the theme")
		}
	}
	if Load(builtin, filepath.Join(dir, "missing")) == nil {
		t.Error("a missing user directory must not stop loading")
	}
}
