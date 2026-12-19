# @file Dockerfile
# @description yard-proxy's image: Caddy with the twelve DNS-provider modules the home domain needs, so one wildcard certificate can be obtained over DNS-01. Everything else is stock Caddy.
# Used by: .github/workflows/release.yml (published as ghcr.io/<owner>/yard-proxy, tag in proxy/VERSION), backend/internal/network/proxy.go (CaddyImage).
#
# Build locally: docker build -t yard-proxy:dev proxy/
#
# Why a custom build: the stock image has no DNS provider module, and DNS-01 is the only way to a wildcard certificate.
# Caddy and every module are pinned; bump them together, deliberately, with a release at least two weeks old, and raise
# the number in proxy/VERSION so a new image is published under a new tag (a published tag is never overwritten).
# The Go stage runs on the build machine and cross-compiles (CGO off), so the arm64 image needs no emulation.

FROM --platform=$BUILDPLATFORM caddy:2.11.7-builder AS builder
ARG TARGETOS=linux
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
RUN xcaddy build v2.11.7 \
    --with github.com/caddy-dns/infomaniak@v1.0.2 \
    --with github.com/caddy-dns/cloudflare@v0.2.4 \
    --with github.com/caddy-dns/desec@v1.1.0 \
    --with github.com/caddy-dns/hetzner@v1.0.0 \
    --with github.com/caddy-dns/ovh@v1.1.0 \
    --with github.com/caddy-dns/transip@v0.0.0-20260205122818-9b8f83754ff7 \
    --with github.com/caddy-dns/gandi@v1.2.1 \
    --with github.com/caddy-dns/porkbun@v0.3.1 \
    --with github.com/caddy-dns/netcup@v1.0.0 \
    --with github.com/caddy-dns/ionos@v1.3.0 \
    --with github.com/caddy-dns/duckdns@v0.5.0 \
    --with github.com/caddy-dns/route53@v1.6.3 \
    --output /caddy

FROM caddy:2.11.7
COPY --from=builder /caddy /usr/bin/caddy
