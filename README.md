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
optional; a `[[feed]]` list in your file replaces the default sources.

```toml
items   = 15     # headlines per source before "Show more"
refresh = "15m"  # how often feeds are fetched again

[[feed]]
name = "Hacker News"
url  = "https://news.ycombinator.com/rss"
```

## License

[MIT](LICENSE)
