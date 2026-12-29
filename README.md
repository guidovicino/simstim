# simstim

A simple, self-hosted news aggregator. One page, one section per source,
headlines linking straight to the original articles.

Inspired by [spike.news](https://spike.news), made by
[blackspike](https://blackspike.com).

## Run

With Docker or Podman, no configuration needed:

```sh
docker run -p 8080:8080 ghcr.io/guidovicino/simstim
```

[`compose.yml`](compose.yml) is an example with your own settings and
themes. simstim speaks plain HTTP: put it behind your reverse proxy for TLS.
It works under a sub-path too, since every link it emits is relative.
[`docs/DEPLOY.md`](docs/DEPLOY.md) has the details, with Caddy and nginx
examples.

Without containers, every
[release](https://github.com/guidovicino/simstim/releases) has static Linux
binaries for amd64 and arm64, with a `checksums.txt` to verify them.
On Debian or Ubuntu, a Proxmox LXC container included,
[`contrib/install.sh`](contrib/install.sh) installs and updates simstim as a
systemd service; see [`docs/DEPLOY.md`](docs/DEPLOY.md).

From source:

```sh
go build -o simstim ./cmd/simstim
./simstim                      # listens on :8080 with the built-in sources
./simstim -config config.toml  # use your own settings
./simstim -themes ./my-themes  # add your own colour themes
```

## Configure

Copy [`internal/config/default.toml`](internal/config/default.toml) to
`config.toml` and keep only what you want to change. Every setting is
optional; unknown settings are an error.

```toml
refresh   = "1m"   # how often every known feed is fetched again (minimum 1m)
max_feeds = 1000   # the most feeds simstim keeps track of
allow_private_networks = false   # true to allow feeds on your own LAN
feed_search = false   # true to let visitors search feeds by name (see below)
public_url = ""      # e.g. "https://news.example.com/", only for link previews

[defaults]
feeds = [          # the sources a new visitor sees, in order
  "https://news.ycombinator.com/rss",
  "https://lobste.rs/rss",
]
theme_dark  = "tokyo-night"
theme_light = "catppuccin-latte"
mode = "auto"      # follow the device, or "dark" / "light"
font = "system"    # "inter", "ia-writer-quattro", "ibm-plex-serif", "jetbrains-mono"
size = "normal"    # "small", "large"
```

Section titles and links come from the feeds themselves.

## Use

Each visitor can change their own list of sources from the settings button:
add a feed by URL, remove, reorder, reset to the defaults, and export or
import the list as a text file. The list lives in a cookie in the visitor's
browser; there are no accounts. A browser without a list of its own, or reset to
the defaults, follows the defaults when they change.

The [`packs/`](packs/) directory holds ready-made lists to import: `spike`
(the built-in defaults, after spike.news), `italian` (the main Italian
news sources) and `guido` (a personal mix). An import replaces the current
list rather than adding to it.

Visitors also choose their own look there: a dark and a light colour theme,
whether to follow the device's light or dark setting, the font, the text size,
how many headlines each source shows before and after Show More (fewer means
less scrolling on a phone), a left-handed layout and whether each source shows
how long ago it last published. simstim ships 55 themes (see
[`themes/CREDITS.md`](themes/CREDITS.md)); [`docs/THEMES.md`](docs/THEMES.md)
explains how to write your own. Adding `?theme=name` to the address, for
example `?theme=nord`, shows that theme in its own mode for that page only,
without changing the saved choice.

Press **r** or the refresh button to reload the headlines without leaving the
page. On narrow screens, where the sources stand in one column, the arrow by a
source's title folds it down to that title, to scroll past it; simstim
remembers the choice. Once the page has scrolled a screen, a button in the
bottom corner takes it back to the top. On phones simstim can be installed as an app from the browser's menu.

Single-key shortcuts move through the page: **j**/**k** for the next and
previous headline, **gg**/**G** for the first and last, **h**/**l** for the
previous and next source, **o** or **Enter** to open, **c** for the comments,
**m** for Show More, **?** for the full list. They can be switched off in the
settings. With a browser extension that also takes single keys, such as
[Vimium](https://vimium.github.io/), let those keys through on simstim: in
Vimium, add the simstim address under "Excluded URLs and keys" with
`jkhlocmr?gG` as the keys, and the rest of Vimium keeps working, except its
own commands starting with g.

Feed search is off by default. When on, it queries Feedly's public feed
search, the same one spike.news uses. That endpoint is undocumented and used
without a token, so Feedly may change or block it at any time, and its terms
of use apply to your instance.

## Credits

- [spike.news](https://spike.news) by [blackspike](https://blackspike.com),
  the news reader simstim follows in function and layout. simstim shares no
  code with it.
- [SortableJS](https://github.com/SortableJS/Sortable) (MIT), vendored in
  `internal/web/static/vendor/`, for drag-and-drop reordering.
- Colour themes by their authors, listed in
  [`themes/CREDITS.md`](themes/CREDITS.md).
- Fonts under the SIL Open Font License: Inter, iA Writer Quattro,
  IBM Plex Serif and JetBrains Mono; see
  [`internal/web/fonts/README.md`](internal/web/fonts/README.md).

## License

[MIT](LICENSE)
