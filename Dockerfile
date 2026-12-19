# @file Dockerfile
# @description Yard's image: one static binary with the UI embedded, plus the tools it drives (docker CLI and compose,
# restic, nsenter). Multi-arch (amd64, arm64).
#
# Build: make docker-build   (or: docker build -t yard:dev .)
# Run:   install/install.sh  (the flags in deploy/docker-compose.yml; Yard needs the host, so a plain `docker run`
#        without them starts but can manage nothing)

# ============================================================
# Stage 1: frontend (built once on the build machine; the output is the same for every arch)
# ============================================================
FROM --platform=$BUILDPLATFORM node:24.22.1-alpine3.24 AS frontend
WORKDIR /build/frontend

COPY frontend/package.json frontend/package-lock.json frontend/.npmrc ./
# Retry on transient npm registry errors.
RUN for i in 1 2 3; do \
      npm ci && exit 0; \
      echo "npm ci failed (attempt $i/3)"; \
      [ "$i" = 3 ] && exit 1; \
      sleep 5; \
    done

# frontend/ includes the Frameer submodule (frontend/frameer); check it out before building.
COPY frontend/ ./
ENV NODE_OPTIONS="--max-old-space-size=4096"
RUN test -f frameer/package.json || { echo "frontend/frameer is empty: run git submodule update --init" >&2; exit 1; }
RUN npm run build

# ============================================================
# Stage 2: backend (cross-compiled on the build machine; CGO stays off)
# ============================================================
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS backend
ARG VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /build

# The Go kit from the Frameer submodule, where backend/go.mod's replace (../frontend/frameer/go) finds it.
COPY frontend/frameer/go /frontend/frameer/go
COPY backend/go.mod backend/go.sum ./
# Retry on transient proxy.golang.org errors.
RUN for i in 1 2 3; do \
      go mod download && exit 0; \
      echo "go mod download failed (attempt $i/3)"; \
      [ "$i" = 3 ] && exit 1; \
      sleep 5; \
    done

COPY backend/ ./
# The UI is embedded in the binary.
RUN rm -rf internal/web/dist
COPY --from=frontend /build/frontend/dist ./internal/web/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X main.Version=${VERSION}" \
    -o /out/yard ./cmd/yard

# ============================================================
# Stage 3: tools Yard runs, downloaded and checked against pinned SHA-256 sums
# ============================================================
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS tools
ARG TARGETARCH
# docker static CLI: https://download.docker.com/linux/static/stable/
ARG DOCKER_VERSION=29.9.2
ARG DOCKER_SHA256_AMD64=9ac225999fd5e863f7694c728ef23d480616b1e5639328fa309befd4243d69eb
ARG DOCKER_SHA256_ARM64=873b3e0207857c3b2f28392fb922f3ea6efe37620c16d4d4aaf2fef409c90b73
# compose plugin: https://github.com/docker/compose/releases
ARG COMPOSE_VERSION=v5.6.1
ARG COMPOSE_SHA256_AMD64=47737f4236e6d3ccea7291995203f8f018058783b4c3a9469119811a0b5db8c0
ARG COMPOSE_SHA256_ARM64=42cfa75f51ad0ccf290bad37899e0038a8c10a0069e85233ecc1d53e3ff1347d
# restic: https://github.com/restic/restic/releases
ARG RESTIC_VERSION=0.19.1
ARG RESTIC_SHA256_AMD64=f415415624dcc452f2a02b8c33641791a8c6d6d3b65bbb3543fcf9a25151585c
ARG RESTIC_SHA256_ARM64=a5f64aaab53d51e311fa3829124c5b703f2d14cf187d8640b6be3b2b49376465
WORKDIR /dl
RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) cpu=x86_64; docker_sum=$DOCKER_SHA256_AMD64; compose_sum=$COMPOSE_SHA256_AMD64; restic_sum=$RESTIC_SHA256_AMD64 ;; \
      arm64) cpu=aarch64; docker_sum=$DOCKER_SHA256_ARM64; compose_sum=$COMPOSE_SHA256_ARM64; restic_sum=$RESTIC_SHA256_ARM64 ;; \
      *) echo "unsupported arch: $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    wget -q -O docker.tgz "https://download.docker.com/linux/static/stable/${cpu}/docker-${DOCKER_VERSION}.tgz"; \
    wget -q -O docker-compose "https://github.com/docker/compose/releases/download/${COMPOSE_VERSION}/docker-compose-linux-${cpu}"; \
    wget -q -O restic.bz2 "https://github.com/restic/restic/releases/download/v${RESTIC_VERSION}/restic_${RESTIC_VERSION}_linux_${TARGETARCH}.bz2"; \
    printf '%s  %s\n' "$docker_sum" docker.tgz "$compose_sum" docker-compose "$restic_sum" restic.bz2 | sha256sum -c -; \
    mkdir -p /out/bin /out/cli-plugins; \
    tar -xzf docker.tgz -C /tmp docker/docker; mv /tmp/docker/docker /out/bin/docker; \
    bunzip2 -c restic.bz2 > /out/bin/restic; \
    mv docker-compose /out/cli-plugins/docker-compose; \
    chmod 0755 /out/bin/docker /out/bin/restic /out/cli-plugins/docker-compose

# ============================================================
# Stage 4: runtime
# ============================================================
FROM debian:trixie-20261020-slim
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED=unknown

LABEL org.opencontainers.image.title="Yard" \
      org.opencontainers.image.description="Manage one Ubuntu or Debian home server from the browser." \
      org.opencontainers.image.source="https://github.com/jessevl/yard" \
      org.opencontainers.image.url="https://github.com/jessevl/yard" \
      org.opencontainers.image.licenses="AGPL-3.0-only" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${CREATED}"

# util-linux brings nsenter, the one way into the host's namespaces (internal/hostexec). openssh-client is what restic uses for SFTP destinations.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata util-linux openssh-client \
 && rm -rf /var/lib/apt/lists/*

COPY --from=tools /out/bin/ /usr/local/bin/
COPY --from=tools /out/cli-plugins/ /usr/local/lib/docker/cli-plugins/
COPY --from=backend /out/yard /usr/local/bin/yard

# /srv/yard is mounted at the same path as on the host; pb_data, secret.key and tls/ live there.
ENV YARD_DATA=/srv/yard
WORKDIR /srv/yard

# Yard runs with --network=host: 127.0.0.1:7080 for yard-proxy, :7443 for first run and recovery.
EXPOSE 7080 7443

# The binary probes itself (the image has no curl); it follows YARD_HTTP_ADDR.
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --start-interval=2s --retries=3 \
    CMD ["yard", "healthcheck"]

ENTRYPOINT ["yard"]
CMD ["serve"]
