# Deploying simstim

simstim is one static binary, or one small container image, that speaks plain
HTTP on one port. It keeps everything in memory, so there is nothing to back
up: the configuration file and your own themes are the only state.

## Container

```sh
docker run -d --name simstim -p 8080:8080 --restart unless-stopped \
  ghcr.io/guidovicino/simstim
```

It starts with the built-in defaults. The image runs as a non-root user and
needs no capabilities and no writable filesystem.

Image tags: `latest` and `1.2.3` / `1.2` for releases, `main` for the
latest development build. Update with `docker pull` and recreate the
container.

### With your settings and themes

[`compose.yml`](../compose.yml) mounts a `config.toml` and a `themes/`
directory:

```sh
cp internal/config/default.toml config.toml   # keep only what you change
mkdir -p themes                               # optional, see THEMES.md
docker compose up -d
```

Settings worth a look for a self-hosted instance:

- `public_url`: where people reach simstim, for link previews in chats and
  social apps.
- `allow_private_networks = true` if you want feeds from your own LAN;
  otherwise simstim refuses private addresses, so visitors cannot use it to
  probe your network.
- `feed_search = true` turns on search by name in edit mode. It relies on an
  undocumented Feedly endpoint; see the README.

To make one of the [`packs/`](../packs/) the default sources, turn it into
the `feeds` list of a `config.toml` (here `italian`):

```sh
{ echo '[defaults]'; echo 'feeds = ['
  curl -fsSL https://raw.githubusercontent.com/guidovicino/simstim/main/packs/italian.txt \
    | grep -v '^#' | grep . | sed 's/.*/  "&",/'
  echo ']'; } > config.toml
```

Visitors who already changed their list keep it, since it lives in their
browser; "Reset to defaults" in the settings brings them the new one.

### Health

`GET /healthz` answers `ok`. The image's own health check runs
`/simstim -listen :8080 -healthcheck`; if you change the listening port,
change the health check too.

## systemd service, such as a Proxmox LXC container

On Debian or Ubuntu with systemd, [`contrib/install.sh`](../contrib/install.sh)
installs the latest release as a service. Run it as root, in a Proxmox LXC
container too:

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/guidovicino/simstim/main/contrib/install.sh)"
```

It downloads the release for this machine's architecture, checks it against
`checksums.txt`, and installs:

- `/opt/simstim/simstim`, run by the `simstim` system user;
- [`simstim.service`](../contrib/systemd/simstim.service), on port 8080,
  with systemd's sandboxing;
- `/etc/simstim/config.toml`, a commented stub, only if there is none, and
  an empty `/etc/simstim/themes/`.

Run the same command again to update: it does nothing when the latest
release is already installed, and never touches your `config.toml`.
`SIMSTIM_VERSION=v1.2.3` installs a given release instead.

After changing the settings, `systemctl restart simstim`. To change the port
or the flags, use `systemctl edit simstim`, since an update replaces the
service file. Logs: `journalctl -u simstim`.

## Binary

Every release has static binaries for Linux amd64 and arm64. From source:

```sh
go build -o simstim ./cmd/simstim
./simstim -listen 127.0.0.1:8080 -config config.toml -themes ./themes
```

## Behind a reverse proxy

TLS and any authentication belong to the proxy. simstim needs no forwarded
headers: every link it emits is relative, so it works on its own host name
or under a sub-path. Under a sub-path the page address must end with a slash
(`/news/`, not `/news`); both examples below redirect to it.

simstim can stay public without a login. It sends its own security headers,
a Content-Security-Policy included, so the proxy need not add them. New feeds
are limited for all visitors together, since the client's address cannot be
trusted behind a proxy: 100 at once, then one a minute. Feeds simstim already
knows are never limited. Why a feed failed is only in the log.

simstim refuses to fetch from private addresses and from the IPv6 networks it
is directly on. It cannot tell other networks of yours with public addresses,
such as another VLAN, the LAN around a container bridge or your router's public
address: if that matters, block them for simstim in the firewall.

Only simstim's own page may add feeds. On plain HTTP, browsers let simstim check
that only by comparing `Origin` with `Host`, so the proxy must pass the original
`Host` on. Caddy does; the nginx examples set it.

Visitors' choices live in cookies set by the page itself; on HTTPS they are
marked `Secure`.

### Caddy

Own host name:

```caddyfile
news.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Sub-path:

```caddyfile
example.com {
	redir /news /news/
	handle_path /news/* {
		reverse_proxy 127.0.0.1:8080
	}
}
```

### nginx

Own host name:

```nginx
server {
    listen 443 ssl;
    server_name news.example.com;
    # ssl_certificate ...; ssl_certificate_key ...;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $http_host;
    }
}
```

Sub-path (the trailing slash in `proxy_pass` strips `/news`):

```nginx
location = /news {
    return 301 /news/;
}
location /news/ {
    proxy_pass http://127.0.0.1:8080/;
    proxy_set_header Host $http_host;
}
```
