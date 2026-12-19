#!/usr/bin/env bash
# @file serve-example.sh
# @description Builds Yard as it ships (frontend embedded in the binary) and serves it against the fake host (the
# example box, orchard) on one port: for trying the production build and for browser tests (scripts/suite-e2e.sh).
#
# Usage: scripts/serve-example.sh PORT [DATA_DIR]
#   PORT      the HTTP port (not 7080 or 7443, which a real Yard on this machine uses)
#   DATA_DIR  Yard's state; default /tmp/yard-example-PORT. Delete it to start again from first run.
# The setup code is printed in the log on first start. Ctrl-C stops the server.
set -euo pipefail

PORT="${1:?usage: serve-example.sh PORT [DATA_DIR]}"
DATA="${2:-/tmp/yard-example-$PORT}"
if [[ "$PORT" == 7080 || "$PORT" == 7443 ]]; then
  echo "Port $PORT is the port of a real Yard; pick another." >&2
  exit 1
fi

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BIN="$DATA/yard-bin"
mkdir -p "$DATA"

(cd "$ROOT_DIR/frontend" && npm run build --silent >/dev/null)
WEB="$ROOT_DIR/backend/internal/web/dist"
rm -rf "$WEB" && cp -r "$ROOT_DIR/frontend/dist" "$WEB" && touch "$WEB/.gitkeep"
(cd "$ROOT_DIR/backend" && CGO_ENABLED=0 go build -o "$BIN" ./cmd/yard)
# Put the placeholder back so the working tree stays clean.
(cd "$ROOT_DIR" && find backend/internal/web/dist -mindepth 1 ! -name .gitkeep -delete)

echo "Yard (fake host) on http://127.0.0.1:$PORT, data in $DATA"
exec env YARD_HOST=fake YARD_DATA="$DATA" YARD_SECRET_KEY_FILE="$DATA/secret.key" \
  YARD_HTTP_ADDR="127.0.0.1:$PORT" YARD_HTTPS_ADDR= "$BIN" serve
