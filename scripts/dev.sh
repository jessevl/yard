#!/usr/bin/env bash
# @file dev.sh
# @description Starts the backend against the fake host and the frontend dev server; Ctrl-C stops both.
#
# Frontend: http://localhost:3000  (Vite; proxies /api to the backend)
# Backend:  http://localhost:7080  (PocketBase, YARD_HOST=fake: the example box)
#
# :7443 is off (YARD_HTTPS_ADDR=), so development never creates a certificate. Usage: ./scripts/dev.sh (or make dev)
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
FRONTEND_DIR="$ROOT_DIR/frontend"

if [[ ! -f "$FRONTEND_DIR/frameer/package.json" ]]; then
  echo "Checking out the Frameer submodule..."
  (cd "$ROOT_DIR" && git submodule update --init)
fi
if [[ ! -d "$FRONTEND_DIR/node_modules" ]]; then
  echo "Installing frontend dependencies..."
  (cd "$FRONTEND_DIR" && npm ci)
fi

# The trap is cleared first so `kill 0` (which signals this script too) can't re-enter it.
cleanup() {
  trap - EXIT INT TERM
  echo ""
  echo "Shutting down..."
  kill 0 2>/dev/null || true
}
trap cleanup EXIT INT TERM

echo "Yard development"
echo "  Frontend: http://localhost:3000"
echo "  Backend:  http://localhost:7080 (fake host)"
echo "  Admin:    http://localhost:7080/_/ (dev only)"
echo ""

(cd "$ROOT_DIR/backend" && YARD_HOST=fake YARD_DEV=true YARD_HTTPS_ADDR= YARD_HTTP_ADDR=127.0.0.1:7080 go run ./cmd/yard serve) &
(cd "$FRONTEND_DIR" && npm run dev) &

# Plain `wait`: macOS ships bash 3.2, which has no `wait -n`.
wait
