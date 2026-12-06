#!/bin/sh
# shellcheck disable=SC2086 # $no_service is intentionally word-split (empty or one flag)
# SkillHub installer for Linux.
#
#   Registry host:  curl -fsSL https://github.com/Danielw412/skill-hub/releases/latest/download/install.sh | sh -s -- --server
#   Client:         curl -fsSL https://github.com/Danielw412/skill-hub/releases/latest/download/install.sh | sh -s -- skh1_...
#   Upgrade:        run either command again, or `skillhub update`
#
# Without arguments on an unconfigured machine, it asks for an invite on the terminal.
# Environment: SKILLHUB_VERSION (tag, default latest), SKILLHUB_INSTALL_DIR (default ~/.local/bin),
#              SKILLHUB_REPO (owner/name), SKILLHUB_NO_SERVICE=1 (do not install background services),
#              SKILLHUB_BINARY (install this local file instead of downloading; used by CI).
set -eu

repo=${SKILLHUB_REPO:-Danielw412/skill-hub}
tag=${SKILLHUB_VERSION:-latest}
dir=${SKILLHUB_INSTALL_DIR:-$HOME/.local/bin}

say() { printf '%s\n' "$*" >&2; }
die() { say "skillhub install: $*"; exit 1; }

[ "$(uname -s)" = Linux ] || die "this installer supports Linux; on Windows use install.ps1"
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) die "unsupported architecture $(uname -m)" ;;
esac
asset=skillhub-linux-$arch
if [ "$tag" = latest ]; then
  base=https://github.com/$repo/releases/latest/download
else
  base=https://github.com/$repo/releases/download/$tag
fi

fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --proto '=https' --retry 3 -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -q -O "$2" "$1"
  else
    die "curl or wget is required"
  fi
}
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
if [ -n "${SKILLHUB_BINARY:-}" ]; then
  say "Using local binary $SKILLHUB_BINARY"
  cp "$SKILLHUB_BINARY" "$tmp/$asset"
else
  say "Downloading $asset ($tag)..."
  fetch "$base/$asset" "$tmp/$asset"
  fetch "$base/SHA256SUMS" "$tmp/SHA256SUMS"
  want=$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1 }' "$tmp/SHA256SUMS")
  [ -n "$want" ] || die "no checksum for $asset in the release"
  [ "$(sha256 "$tmp/$asset")" = "$want" ] || die "checksum mismatch for $asset; nothing was installed"
fi

mkdir -p "$dir"
install -m 0755 "$tmp/$asset" "$dir/.skillhub.new"
mv -f "$dir/.skillhub.new" "$dir/skillhub"
bin=$dir/skillhub
say "Installed $("$bin" version) to $bin"

no_service=
[ "${SKILLHUB_NO_SERVICE:-}" = 1 ] && no_service=--no-service

invite=
case "${1:-}" in
  --server)
    shift
    exec "$bin" setup $no_service "$@"
    ;;
  skh1_*) invite=$1 ;;
  "")
    if "$bin" status >/dev/null 2>&1; then
      # Already configured: this run was an upgrade.
      if command -v systemctl >/dev/null 2>&1; then
        systemctl --user try-restart skillhub-serve.service skillhub-daemon.service 2>/dev/null || true
      fi
      say "SkillHub is configured; services restarted on the new version."
      exit 0
    fi
    if (exec </dev/tty) 2>/dev/null; then
      printf 'Paste your SkillHub invite (Enter to skip): ' >/dev/tty
      stty -echo </dev/tty 2>/dev/null || true
      IFS= read -r invite </dev/tty || invite=
      stty echo </dev/tty 2>/dev/null || true
      printf '\n' >/dev/tty
    fi
    ;;
  *) die "unknown argument $1 (expected --server or an invite)" ;;
esac

if [ -n "$invite" ]; then
  printf '%s\n' "$invite" | "$bin" join $no_service
else
  say "Next: run 'skillhub setup' on the registry host, or 'skillhub join' with an invite."
fi

case ":$PATH:" in
  *":$dir:"*) ;;
  *) say "Note: $dir is not on your PATH. Add it, e.g.: echo 'export PATH=\"$dir:\$PATH\"' >> ~/.profile" ;;
esac
