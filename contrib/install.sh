#!/usr/bin/env bash
# Install or update simstim as a systemd service on Debian or Ubuntu, such
# as a Proxmox LXC container. Run it as root; run it again to update.
#
#   SIMSTIM_VERSION=v1.2.3  install that release instead of the latest one
#   SIMSTIM_RELEASES=URL    download from a mirror of the releases page
#
# The binary goes to /opt/simstim, settings and themes to /etc/simstim.
# An existing /etc/simstim/config.toml is never touched.
set -euo pipefail

releases=${SIMSTIM_RELEASES:-https://github.com/guidovicino/simstim/releases}
prefix=/opt/simstim
etc=/etc/simstim

die() {
	echo "simstim: $*" >&2
	exit 1
}

[ "$(id -u)" -eq 0 ] || die "run this as root"
command -v systemctl >/dev/null || die "systemd is required"

case $(uname -m) in
x86_64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "no release for this architecture: $(uname -m)" ;;
esac

if ! command -v curl >/dev/null; then
	apt-get update -qq
	apt-get install -y -qq curl ca-certificates >/dev/null
fi

version=${SIMSTIM_VERSION:-}
if [ -z "$version" ]; then
	# The latest release redirects to its tag, .../releases/tag/v1.2.3.
	version=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$releases/latest")
	version=${version##*/}
fi
[[ $version == v* ]] || die "cannot tell the release version (got \"$version\")"

if [ "$(cat "$prefix/VERSION" 2>/dev/null)" = "$version" ]; then
	echo "simstim $version is already installed"
	exit 0
fi

name="simstim_${version#v}_linux_$arch"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading simstim $version for $arch"
curl -fsSL -o "$tmp/$name.tar.gz" "$releases/download/$version/$name.tar.gz"
curl -fsSL -o "$tmp/checksums.txt" "$releases/download/$version/checksums.txt"
(cd "$tmp" && grep " $name.tar.gz\$" checksums.txt | sha256sum -c --quiet -) ||
	die "the download does not match checksums.txt"
tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
[ -f "$tmp/$name/simstim.service" ] || die "release $version has no service file; use v0.1.3 or later"

id simstim >/dev/null 2>&1 ||
	useradd --system --user-group --no-create-home --home-dir /nonexistent \
		--shell /usr/sbin/nologin simstim
install -d "$prefix" "$etc/themes"
install -m 755 "$tmp/$name/simstim" "$prefix/simstim"
install -m 644 "$tmp/$name/simstim.service" /etc/systemd/system/simstim.service
echo "$version" >"$prefix/VERSION"
if [ ! -e "$etc/config.toml" ]; then
	cat >"$etc/config.toml" <<EOF
# simstim settings. Every setting is optional: add only what you change.
# All of them, with their defaults:
# https://github.com/guidovicino/simstim/blob/$version/internal/config/default.toml
EOF
fi

systemctl daemon-reload
systemctl enable -q simstim
systemctl restart simstim
sleep 2
systemctl is-active -q simstim || die "the service did not start; see journalctl -u simstim"
echo "simstim $version is running on port 8080"
echo "Settings: $etc/config.toml, then: systemctl restart simstim"
