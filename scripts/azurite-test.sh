#!/usr/bin/env bash
# @file azurite-test.sh
# @description Runs the Azure destination test (backend/internal/backups/azure_real_test.go) against a real restic and the Azurite emulator in Docker. Not part of `make check`.
#
# restic builds https://<account>.blob.<suffix>, so Azurite gets a certificate made here for *.blob.test.localhost and the
# suffix carries Azurite's port ("test.localhost:17540"; *.localhost resolves to this machine). The container is named
# azuretest-az, listens on 127.0.0.1:17540 only and is removed at the end.
# Usage: YARD_REAL_RESTIC=/path/to/restic-0.19.1 ./scripts/azurite-test.sh
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
IMAGE="mcr.microsoft.com/azure-storage/azurite:3.35.0"
NAME="azuretest-az"
PORT=17540
: "${YARD_REAL_RESTIC:?set YARD_REAL_RESTIC to a restic 0.19.1 binary (the version in the Dockerfile)}"

WORK="$(mktemp -d)"
cleanup() { docker rm -f "$NAME" >/dev/null 2>&1 || true; rm -rf "$WORK"; }
trap cleanup EXIT

openssl req -x509 -newkey rsa:2048 -nodes -keyout "$WORK/k.pem" -out "$WORK/c.pem" -days 2 -subj "/CN=azuretest" \
  -addext "subjectAltName=DNS:*.blob.test.localhost,DNS:localhost" >/dev/null 2>&1
chmod 644 "$WORK/k.pem"
KEY="$(head -c 32 /dev/urandom | base64 -w0)"

docker rm -f "$NAME" >/dev/null 2>&1 || true
docker run -d --name "$NAME" -p "127.0.0.1:$PORT:10000" -v "$WORK:/tls:ro" -e "AZURITE_ACCOUNTS=yardtest:$KEY" "$IMAGE" \
  azurite-blob --blobHost 0.0.0.0 --cert /tls/c.pem --key /tls/k.pem --loose --skipApiVersionCheck >/dev/null
for _ in $(seq 1 30); do
  docker logs "$NAME" 2>&1 | grep -q "successfully listens" && break
  sleep 1
done

cd "$ROOT_DIR/backend"
YARD_AZURITE_SUFFIX="test.localhost:$PORT" YARD_AZURITE_CA="$WORK/c.pem" YARD_AZURITE_ACCOUNT=yardtest YARD_AZURITE_KEY="$KEY" \
  go test -p 2 -tags realrestic -run 'TestRealAzurite' -count=1 -v ./internal/backups
