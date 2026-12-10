#!/usr/bin/env bash
# Installs or updates codeblocks on Ubuntu. Run as root from an unpacked
# release (deploy.sh does this). Idempotent.
#
#   install.sh --domain codeblocks.example.com [--port 8090] [--release abc123]
#
# - Go: installs the version scanner/go.mod asks for into /usr/local/go if
#   missing, verifying its SHA-256 against go.dev.
# - Builds codeblocks-server natively (cgo; gcc is installed if missing).
# - Runs it as the unprivileged user "codeblocks" on 127.0.0.1:PORT (systemd).
# - Adds a Caddy site for DOMAIN in /etc/caddy/codeblocks.caddy, imported from
#   the Caddyfile; the config is validated before reloading, and rolled back
#   if it doesn't validate.
set -euo pipefail

DOMAIN=""; PORT=8090; RELEASE="unknown"
while [ $# -gt 0 ]; do
  case "$1" in
    --domain) DOMAIN="$2"; shift 2 ;;
    --port) PORT="$2"; shift 2 ;;
    --release) RELEASE="$2"; shift 2 ;;
    *) echo "unknown option $1" >&2; exit 2 ;;
  esac
done
[ "$(id -u)" = 0 ] || { echo "run as root" >&2; exit 1; }
[[ "$PORT" =~ ^[0-9]+$ ]] || { echo "bad port" >&2; exit 2; }
[ -z "$DOMAIN" ] || [[ "$DOMAIN" =~ ^[A-Za-z0-9.-]+$ ]] || { echo "bad domain" >&2; exit 2; }

SRC="$(cd "$(dirname "$0")/.." && pwd)"
APP=/opt/codeblocks
DATA=/var/lib/codeblocks
BUILD=/var/cache/codeblocks-build
log() { echo "  - $*"; }

# ---- Go toolchain ----
GO_VERSION="$(awk '/^go /{print $2}' "$SRC/scanner/go.mod" | tr -d '\r')"
GO=/usr/local/go/bin/go
if ! [ -x "$GO" ] || [ "$("$GO" env GOVERSION)" != "go$GO_VERSION" ]; then
  ARCH="$(dpkg --print-architecture)"
  FILE="go${GO_VERSION}.linux-${ARCH}.tar.gz"
  log "installing Go $GO_VERSION ($ARCH)"
  SHA="$(curl -fsSL 'https://go.dev/dl/?mode=json&include=all' | python3 -c "
import json, sys
for r in json.load(sys.stdin):
    for f in r['files']:
        if f['filename'] == '$FILE':
            print(f['sha256']); sys.exit()
")"
  [ -n "$SHA" ] || { echo "no checksum for $FILE on go.dev" >&2; exit 1; }
  curl -fsSL "https://go.dev/dl/$FILE" -o "/tmp/$FILE"
  echo "$SHA  /tmp/$FILE" | sha256sum -c --quiet
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "/tmp/$FILE"
  rm -f "/tmp/$FILE"
fi
command -v gcc >/dev/null || { log "installing gcc"; apt-get update -qq && apt-get install -y -qq gcc >/dev/null; }

# ---- user and folders ----
id codeblocks >/dev/null 2>&1 || useradd --system --home-dir "$DATA" --shell /usr/sbin/nologin codeblocks
install -d -m 755 "$APP" "$APP/bin"
install -d -m 750 -o codeblocks -g codeblocks "$DATA" "$DATA/cache"
install -d -m 755 "$BUILD"

# ---- build ----
log "building codeblocks-server (release $RELEASE; the first build compiles the parsers and takes a few minutes)"
(
  cd "$SRC/scanner"
  export GOPATH="$BUILD/gopath" GOCACHE="$BUILD/cache" GOTOOLCHAIN=local CGO_ENABLED=1 GOFLAGS=-mod=readonly
  "$GO" build -trimpath -ldflags "-s -w" -o "$APP/bin/codeblocks-server.new" ./cmd/codeblocks-server
)
mv "$APP/bin/codeblocks-server.new" "$APP/bin/codeblocks-server"

# ---- viewer ----
rm -rf "$APP/web.new"
cp -r "$SRC/dist" "$APP/web.new"
rm -rf "$APP/web.old"
[ -d "$APP/web" ] && mv "$APP/web" "$APP/web.old"
mv "$APP/web.new" "$APP/web"
rm -rf "$APP/web.old"
echo "$RELEASE" > "$APP/RELEASE"

# ---- settings (kept across deploys) ----
if [ ! -f /etc/codeblocks.env ]; then
  cat > /etc/codeblocks.env <<'ENV'
# Optional: a GitHub token raises the API rate limit for imports.
# Use a fine-grained token with NO repository access (public repositories
# only): anyone using this site can scan whatever this token can read.
#GITHUB_TOKEN=
#
# Sign in with GitHub (see README, "Sign in with GitHub"): a GitHub App's
# client ID and secret, and its URL name for the "choose repositories" link.
#GITHUB_CLIENT_ID=
#GITHUB_CLIENT_SECRET=
#GITHUB_APP_SLUG=
ENV
  chmod 600 /etc/codeblocks.env
fi
# The public address (for the sign-in callback); kept in step with --domain.
if [ -n "$DOMAIN" ]; then
  if grep -q '^PUBLIC_URL=' /etc/codeblocks.env; then
    sed -i "s|^PUBLIC_URL=.*|PUBLIC_URL=https://$DOMAIN|" /etc/codeblocks.env
  else
    echo "PUBLIC_URL=https://$DOMAIN" >> /etc/codeblocks.env
  fi
fi

# ---- service ----
sed "s/__PORT__/$PORT/g" "$SRC/deploy/codeblocks.service" > /etc/systemd/system/codeblocks.service
systemctl daemon-reload
systemctl enable --quiet codeblocks
systemctl restart codeblocks
for i in $(seq 1 30); do
  curl -fs "http://127.0.0.1:$PORT/api/health" >/dev/null && break
  sleep 1
done
curl -fs "http://127.0.0.1:$PORT/api/health" >/dev/null || { journalctl -u codeblocks -n 30 --no-pager; echo "service did not start" >&2; exit 1; }
log "service running on 127.0.0.1:$PORT"

# ---- Caddy ----
if [ -n "$DOMAIN" ] && command -v caddy >/dev/null && [ -f /etc/caddy/Caddyfile ]; then
  SITE=/etc/caddy/codeblocks.caddy
  NEW_SITE="$(printf '# codeblocks (managed by codeblocks deploy/install.sh)\n%s {\n\tencode gzip\n\treverse_proxy 127.0.0.1:%s\n}\n' "$DOMAIN" "$PORT")"
  OLD_SITE="$(cat "$SITE" 2>/dev/null || true)"
  CHANGED=0
  if [ "$NEW_SITE" != "$OLD_SITE" ]; then
    [ -f "$SITE" ] && cp "$SITE" "$SITE.bak"
    printf '%s\n' "$NEW_SITE" > "$SITE"
    chown root:caddy "$SITE" 2>/dev/null || true
    chmod 640 "$SITE"
    CHANGED=1
  fi
  BACKUP=""
  if ! grep -q "^import $SITE" /etc/caddy/Caddyfile; then
    BACKUP="/etc/caddy/Caddyfile.bak.$(date +%Y%m%d%H%M%S)"
    cp /etc/caddy/Caddyfile "$BACKUP"
    printf '\n# codeblocks (added by codeblocks deploy/install.sh)\nimport %s\n' "$SITE" >> /etc/caddy/Caddyfile
    CHANGED=1
  fi
  if [ "$CHANGED" = 1 ]; then
    if caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1; then
      systemctl reload caddy
      log "Caddy site added: https://$DOMAIN"
    else
      echo "Caddy rejected the new config; rolling back" >&2
      [ -n "$BACKUP" ] && cp "$BACKUP" /etc/caddy/Caddyfile
      if [ -f "$SITE.bak" ]; then mv "$SITE.bak" "$SITE"; else rm -f "$SITE"; fi
      caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
      exit 1
    fi
  else
    log "Caddy site unchanged: https://$DOMAIN"
  fi
else
  log "no Caddy found (or no --domain): the app is only on 127.0.0.1:$PORT"
fi
[ "$SRC" = /tmp/codeblocks-release ] && rm -rf "$SRC" # only the uploaded release, never a checkout
echo "==> codeblocks $RELEASE deployed${DOMAIN:+ at https://$DOMAIN}"
