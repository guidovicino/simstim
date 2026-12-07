# simstim

A simple, self-hosted news aggregator. One page, one section per source,
headlines linking straight to the original articles.

Inspired by [spike.news](https://spike.news).

> Work in progress: themes, preferences and the container image are coming.

## Run

```sh
go build -o simstim ./cmd/simstim
./simstim                      # listens on :8080 with the built-in sources
./simstim -config config.toml  # use your own settings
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

[defaults]
feeds = [          # the sources a new visitor sees, in order
  "https://news.ycombinator.com/rss",
  "https://lobste.rs/rss",
]
```

Section titles and links come from the feeds themselves.

Each visitor can change their own list of sources from the settings button:
add a feed by URL, remove, reorder, reset to the defaults, and export or
import the list as a text file. The list lives in a cookie in the visitor's
browser; there are no accounts.

Feed search is off by default. When on, it queries Feedly's public feed
search, the same one spike.news uses. That endpoint is undocumented and used
without a token, so Feedly may change or block it at any time, and its terms
of use apply to your instance.

## Credits

- [SortableJS](https://github.com/SortableJS/Sortable) (MIT), vendored in
  `internal/web/static/vendor/`, for drag-and-drop reordering.

## License

[MIT](LICENSE)
