#!/usr/bin/env bash
# Deploys codeblocks to an Ubuntu server over SSH.
#
#   deploy/deploy.sh user@host            (from PowerShell: bash deploy/deploy.sh user@host)
#
# Settings can also live in deploy/.env (not committed), see deploy/.env.example.
# The viewer is built here; the server is built on the target (natively, so it
# works on ARM and x86). The target needs sudo; install.sh sets up Go if
# missing, a systemd service on localhost, and a Caddy site with HTTPS.
set -euo pipefail
cd "$(dirname "$0")/.."

[ -f deploy/.env ] && . deploy/.env
HOST="${1:-${DEPLOY_HOST:-}}"
KEY="${DEPLOY_KEY:-}"
DOMAIN="${DEPLOY_DOMAIN:-}"
PORT="${DEPLOY_PORT:-8090}"
if [ -z "$HOST" ]; then
  echo "usage: deploy/deploy.sh user@host   (or set DEPLOY_HOST in deploy/.env)" >&2
  exit 2
fi
# Default site name: codeblocks.<ip-with-dashes>.sslip.io (wildcard DNS, HTTPS by Caddy).
if [ -z "$DOMAIN" ]; then
  ip="${HOST#*@}"
  if [[ "$ip" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    DOMAIN="codeblocks.${ip//./-}.sslip.io"
  else
    echo "set DEPLOY_DOMAIN (the host is not an IP address)" >&2
    exit 2
  fi
fi

SSH=(ssh -o BatchMode=yes -o ConnectTimeout=20)
[ -n "$KEY" ] && SSH+=(-i "$KEY")

RELEASE="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
[ -n "$(git status --porcelain 2>/dev/null)" ] && RELEASE="$RELEASE-dirty"

echo "==> Building the viewer"
[ -d node_modules ] || npm ci --no-audit --no-fund
npm run build

echo "==> Uploading release $RELEASE to $HOST"
FILES=(dist deploy/install.sh deploy/codeblocks.service)
while IFS= read -r f; do FILES+=("$f"); done < <(git ls-files scanner | grep -v '^scanner/testdata/')
tar -czf - "${FILES[@]}" | "${SSH[@]}" "$HOST" \
  'rm -rf /tmp/codeblocks-release && mkdir -p /tmp/codeblocks-release && tar -xzf - -C /tmp/codeblocks-release'

echo "==> Installing on $HOST"
"${SSH[@]}" "$HOST" "sudo bash /tmp/codeblocks-release/deploy/install.sh --domain '$DOMAIN' --port '$PORT' --release '$RELEASE'"
