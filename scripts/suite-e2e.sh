#!/usr/bin/env bash
# @file suite-e2e.sh
# @description End-to-end test of suite accounts (docs/api/suite-accounts.md): a real Yard on the fake host and a real
# Drift binary, driven by a real Chromium (scripts/suite-e2e.mjs). Yard's claim and pushes go to Drift on E2E_DRIFT_PORT
# (YARD_SUITE_PORTS, honoured on the fake host only), never to the catalog port 8090, where a real Drift may be running.
#
# Usage: scripts/suite-e2e.sh
# Env:   DRIFT_REPO   a Drift checkout with the suite contract (default ../drift, beside this one); its frontend/dist must be built
#        PLAYWRIGHT_FROM  a directory whose node_modules has playwright (default ../harbour/frontend)
#        E2E_YARD_PORT (7283), E2E_DRIFT_PORT (8091), E2E_WORK (~/.cache/e2e-suite, removed at the end unless E2E_KEEP=1)
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export E2E_WORK="${E2E_WORK:-$HOME/.cache/e2e-suite}"
YPORT="${E2E_YARD_PORT:-7283}"
export E2E_DRIFT_PORT="${E2E_DRIFT_PORT:-8091}"
DRIFT_REPO="${DRIFT_REPO:-$ROOT/../drift}"
export PLAYWRIGHT_FROM="${PLAYWRIGHT_FROM:-$ROOT/../harbour/frontend}"
export GOTMPDIR="${GOTMPDIR:-$HOME/.cache/go-tmp}"
case "$YPORT" in 7080|7443) echo "port $YPORT is the port of a real Yard" >&2; exit 1 ;; esac
[[ "$E2E_DRIFT_PORT" != 8090 ]] || { echo "8090 is the port of a real Drift; use another" >&2; exit 1; }

mkdir -p "$GOTMPDIR"
rm -rf "$E2E_WORK"; mkdir -p "$E2E_WORK"
yard_pid=""
cleanup() {
  [[ -z "$yard_pid" ]] || kill "$yard_pid" 2>/dev/null || true
  [[ "${E2E_KEEP:-}" == 1 ]] || rm -rf "$E2E_WORK"
}
trap cleanup EXIT

(cd "$DRIFT_REPO/backend" && go build -o "$E2E_WORK/drift" ./cmd/drift)
[[ -f "$DRIFT_REPO/frontend/dist/index.html" ]] || { echo "build Drift's frontend first: $DRIFT_REPO/frontend" >&2; exit 1; }
cp -r "$DRIFT_REPO/frontend/dist" "$E2E_WORK/dist"
export E2E_DRIFT_BIN="$E2E_WORK/drift" E2E_DRIFT_DIST="$E2E_WORK/dist" E2E_YARD="http://127.0.0.1:$YPORT"

YARD_SUITE_PORTS="drift=$E2E_DRIFT_PORT" "$ROOT/scripts/serve-example.sh" "$YPORT" "$E2E_WORK/yard" >"$E2E_WORK/yard.log" 2>&1 &
yard_pid=$!
for _ in $(seq 1 240); do
  grep -q "Server started" "$E2E_WORK/yard.log" 2>/dev/null && break
  kill -0 "$yard_pid" 2>/dev/null || { tail -n 20 "$E2E_WORK/yard.log" >&2; exit 1; }
  sleep 1
done
E2E_SETUP_CODE="$(grep -o 'setupCode=[A-Z0-9-]*' "$E2E_WORK/yard.log" | head -1 | cut -d= -f2)"
export E2E_SETUP_CODE
[[ -n "$E2E_SETUP_CODE" ]] || { echo "no setup code in the Yard log" >&2; exit 1; }

node "$ROOT/scripts/suite-e2e.mjs"
