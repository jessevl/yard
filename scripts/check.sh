#!/usr/bin/env bash
# @file check.sh
# @description Everything that must pass before a commit (AGENTS.md). `make check` runs this; on machines without make, run it directly.
# CI runs the halves as separate jobs so a change that touches one side skips the other: `check.sh backend` or `check.sh frontend`.
set -euo pipefail
cd "$(dirname "$0")/.."

part="${1:-all}"
case "$part" in all|backend|frontend) ;; *) echo "usage: check.sh [backend|frontend]" >&2; exit 2 ;; esac

if [ "$part" != frontend ]; then
  echo "== backend: gofmt"
  unformatted=$(cd backend && gofmt -l .)
  if [ -n "$unformatted" ]; then
    echo "gofmt needed:"; echo "$unformatted"; exit 1
  fi

  echo "== backend: go vet"
  (cd backend && go vet ./...)

  echo "== backend: staticcheck (unused code)"
  (cd backend && go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 -checks U1000 ./...)

  echo "== backend: go test"
  (cd backend && go test ./...)

  echo "== backend: static linux build"
  (cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/yard)
fi

if [ "$part" != backend ] && [ -f frontend/package.json ]; then
  echo "== frontend: typecheck, lint, knip, test, build"
  (cd frontend && npm run typecheck && npm run lint && npm run knip && npm run test:run && npm run build)
fi

echo "== all checks passed"
