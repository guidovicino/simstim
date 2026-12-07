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

[defaults]
feeds = [          # the sources a new visitor sees, in order
  "https://news.ycombinator.com/rss",
  "https://lobste.rs/rss",
]
```

Section titles and links come from the feeds themselves.

## License

[MIT](LICENSE)
