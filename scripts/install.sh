#!/bin/sh
# Installs pullwick on macOS or Linux from GitHub Releases. No Go needed.
#   curl -fsSL https://github.com/Chitresh-code/pullwick/releases/latest/download/install.sh | bash
# Options (environment): PULLWICK_VERSION=1.2.0 (default: latest), PULLWICK_INSTALL_DIR (default: ~/.local/bin)
set -eu

repo=https://github.com/Chitresh-code/pullwick
err() { echo "pullwick install: $*" >&2; exit 1; }

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) err "unsupported OS $(uname -s); download a binary from $repo/releases" ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) err "unsupported CPU $(uname -m)" ;;
esac

v=${PULLWICK_VERSION:-}
if [ -z "$v" ]; then
  # /releases/latest redirects to /releases/tag/vX.Y.Z
  v=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$repo/releases/latest") || err "cannot reach GitHub"
  v=${v##*/v}
fi
case "$v" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) err "could not determine the version to install (got '$v')" ;;
esac

name=pullwick_${v}_${os}_${arch}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading pullwick $v for $os/$arch"
curl -fsSL -o "$tmp/$name.tar.gz" "$repo/releases/download/v$v/$name.tar.gz" || err "download failed"
curl -fsSL -o "$tmp/checksums.txt" "$repo/releases/download/v$v/checksums.txt" || err "checksum download failed"

want=$(awk -v f="$name.tar.gz" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null; then got=$(sha256sum "$tmp/$name.tar.gz"); else got=$(shasum -a 256 "$tmp/$name.tar.gz"); fi
[ -n "$want" ] && [ "${got%% *}" = "$want" ] || err "checksum mismatch for $name.tar.gz"

tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
dir=${PULLWICK_INSTALL_DIR:-$HOME/.local/bin}
mkdir -p "$dir"
install -m 0755 "$tmp/$name/pullwick" "$dir/pullwick"
echo "Installed $("$dir/pullwick" version) to $dir/pullwick"
case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add $dir to your PATH, e.g.: echo 'export PATH=\"$dir:\$PATH\"' >> ~/.profile" ;;
esac
