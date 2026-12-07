# Themes

A theme is a small TOML file of colours. simstim ships a curated set in
`themes/`; you can add your own with the `-themes` flag:

```sh
./simstim -themes /path/to/my-themes
```

That directory may hold `<name>.toml` files, or `<name>/colors.toml`
directories. The name (file or directory name) is the theme's identifier:
lowercase letters, digits and dashes, such as `my-dusk`. A theme of yours
with the same name as a built-in one replaces it. Each visitor picks one
dark and one light theme in edit mode; `[defaults]` in `config.toml` sets
what new visitors get. To try a theme without changing your saved choice,
add `?theme=<name>` to the address, such as `?theme=my-dusk`.

A theme that fails to load is reported in the log and left out; the server
keeps running.

## Format

```toml
# My Dusk, by Jane Doe. Licence: MIT.
# https://example.com/my-dusk

name = "My Dusk"   # display name; optional, made from the file name otherwise
mode = "dark"      # "dark" or "light": which list the theme appears in

background = "#1b1d23"
foreground = "#d0d3d8"
accent     = "#7fb4ff"   # links on hover, focus, highlights

muted = "#7a808c"        # optional: secondary text, visited links
red   = "#e06c75"        # optional: error toasts
green = "#98c379"        # optional: success toasts
```

Colours are hex: `#rgb`, `#rrggbb` or `#rrggbbaa`. Keys simstim does not
use, such as settings for other programs, are ignored and listed in the log,
so a theme written for your desktop works as it is.

### Required

| Key | Short form |
|---|---|
| `mode` | |
| `background` | `bg` |
| `foreground` | `fg` |
| `accent` | |

### Optional

Anything left out is derived from the required colours.

| Key | Short form | Used for | Derived as |
|---|---|---|---|
| `lighter_background` | `lighter_bg` | hover, raised surfaces | foreground 8% over background |
| `dark_background` | `dark_bg` | | background 15% towards black |
| `darker_background` | `darker_bg` | | background 30% towards black |
| `muted` | | secondary text, visited links | foreground 60% over background |
| `selection` | | selected text | accent 30% over background |
| `dark_foreground` | `dark_fg` | | foreground 80% over background |
| `light_foreground` | `light_fg` | | foreground |
| `bright_foreground` | `bright_fg` | headings | foreground |
| `black` `red` `green` `yellow` `blue` `magenta` `cyan` `white` | | red and green for toasts | fixed tones, or the accent |
| `bright_black` ... `bright_white` | | | the normal colour |

`selection_background` is another name for `selection`. If a theme sets
both a key and another name for it, the full key wins.

### 16-colour terminal palette

A theme may also give the palette of a terminal theme as `color0` to
`color15`: `color1` red, `color2` green, `color3` yellow, `color4` blue,
`color5` magenta, `color6` cyan, `color0` black and `color7` white, and
`color8` to `color15` their bright versions. A colour set by name wins over
its `colorN`.

## Adding a theme to simstim

A theme enters `themes/` only with a free licence verified at its source,
an author/licence/home-page header at the top of the file, and a line in
`themes/CREDITS.md`.
