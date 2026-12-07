# AGENTS.md

Operating context for coding agents working on simstim.

simstim is a simple, self-hosted news aggregator inspired by spike.news: one
page, one section per source, headlines linking to the original articles. It
adds colour themes, automatic light/dark and a font choice. It is deliberately
small; keep it that way.

## Commands

The Go toolchain version is pinned in `mise.toml` (`mise install` provides it).
The container image builds from the `Dockerfile`; `.github/workflows/image.yml`
tests every push and publishes the image to GHCR.

```sh
go build -o simstim ./cmd/simstim   # build
go test ./...                       # test
go vet ./...                        # static checks
gofmt -l .                          # must print nothing
./simstim -listen 127.0.0.1:8787    # run with the built-in defaults
./simstim -config config.toml       # run with a config file
./simstim -themes ./my-themes       # add a directory of colour themes
```

Run `gofmt`, `go vet` and `go test` before considering any change done.

## Layout

```
cmd/simstim/        entry point: flags, wiring, graceful shutdown
internal/config/    config.toml loading and validation; default.toml is embedded
internal/feeds/     fetching, parsing, the feed registry and feed search
internal/theme/     colour theme loading, validation and CSS
internal/web/       HTTP handlers, HTML templates, static assets and fonts
themes/             the built-in colour themes (embedded) and their credits
packs/              ready-made feed lists for the import button
docs/               user documentation (DEPLOY.md, THEMES.md)
contrib/            install.sh and the systemd unit, shipped in each release
```

## Rules

- Dependencies: the only direct ones are `mmcdole/gofeed` and
  `BurntSushi/toml`. Do not add another without a strong reason; prefer the
  standard library.
- Pages are rendered on the server. Client-side JavaScript is plain, with no
  framework and no build step; prefer native HTML and CSS where they suffice.
  The one client library is SortableJS, vendored with its licence in
  `internal/web/static/vendor/`.
- No database. State lives in memory and is rebuilt on start.
- Every internal URL is relative, so simstim works behind any reverse proxy
  and under a sub-path. Never emit absolute internal links.
- simstim speaks plain HTTP on one port. TLS and authentication belong to the
  reverse proxy in front of it.
- A failing feed must never break the page or the process: keep its last good
  items and report the error in the section.
- Fetch politely: send the `UserAgent` constant and conditional request
  headers; never lower the minimum refresh interval below one minute.
- Themes: a theme enters `themes/` only with a verified free licence and an
  entry in `themes/CREDITS.md`. Do not reference where a theme was copied
  from beyond its original author and licence.
- Everything in the repository is written in English.

## Keep in sync

- Go version changes: update `mise.toml`, `go.mod` and the `Dockerfile`.

- Default feeds change: update `packs/spike.txt` (a test checks it).
- Config keys change: update `internal/config/default.toml` (it doubles as the
  documented example) and the README.
- Theme format changes: update `docs/THEMES.md`.
- Keyboard shortcuts change: update `SHORTCUTS` in `internal/web/static/app.js`,
  the help dialog and the Vimium note in `index.html`, and the README.
