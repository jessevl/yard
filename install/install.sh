#!/bin/sh
# @file install.sh
# @description Installs Yard on an Ubuntu or Debian box, or repairs it: Docker Engine if missing, then the `yard`
# container.
#
# Usage (as root):
#   curl -fsSL https://raw.githubusercontent.com/jessevl/yard/main/install/install.sh | sh
#   sh install.sh --docker-only     Docker Engine only (scripts/vm.sh uses it before building the image)
#
# Environment:
#   YARD_IMAGE    image to run (default: the image the container already runs, else ghcr.io/jessevl/yard:latest)
#   YARD_VERSION  image tag on ghcr.io/jessevl/yard when YARD_IMAGE is not set
#   YARD_PULL=0   don't pull; the image must already be on the box (a locally built one)
#   YARD_DEV_IMAGES=1  let Yard's self-update take images from any repository (the VM suite; stored in yard.run.env)
#   YARD_SUITE_REGISTRY=localhost:5000/jessevl  with YARD_DEV_IMAGES=1: install the suite apps from this
#                 registry on the box instead of ghcr.io/jessevl, to test unreleased apps (a testing aid; stored in yard.run.env)
#
# If the image is private (a fork of your own), the pull is refused and install.sh asks for a GitHub token with read:packages (typed on
# the terminal, not echoed, never in argv or history). It signs in with a temporary Docker config that is deleted again, and
# hands the token to Yard in /srv/yard/selfupdate/token.in (mode 0600), which Yard seals and deletes when it starts. Yard
# uses it for its own updates and also stores it as its ghcr.io sign-in, so the images of its proxy and apps pull too; it
# can be replaced or removed under Docker > Images.
#
# Running it again repairs: the `yard` container is recreated from the run configuration stored in its labels, and
# /srv/yard (data, apps, keys) is left alone. Self-update reads the same labels:
#   yard.run.schema   1
#   yard.run.image    the image reference
#   yard.run.binds    comma-separated -v values
#   yard.run.env      comma-separated KEY=VALUE pairs passed with -e (empty by default)
#   yard.run.flags    the fixed flags, for reference: --privileged --pid=host --network=host --restart=unless-stopped
set -eu

CONTAINER=yard
PREVIOUS=yard-previous
DATA=/srv/yard
DEFAULT_BINDS="/:/host:rslave,$DATA:$DATA:rslave,/var/run/docker.sock:/var/run/docker.sock,/run/dbus/system_bus_socket:/run/dbus/system_bus_socket"
FLAGS="--privileged --pid=host --network=host --restart=unless-stopped"
HEALTH_TIMEOUT=180

say() { printf '%s\n' "$*"; }
step() { printf '==> %s\n' "$*"; }
die() {
  printf 'yard install: %s\n' "$*" >&2
  exit 1
}

check_root() {
  [ "$(id -u)" = 0 ] || die "run this as root (for example: curl -fsSL ... | sudo sh)"
}

check_os() {
  [ -r /etc/os-release ] || die "can't read /etc/os-release; Yard supports Ubuntu 24.04/26.04 and Debian 12/13"
  # Read in a subshell: os-release sets NAME, VERSION and more, which must not leak into this script.
  # shellcheck disable=SC1091
  OS_ID=$(. /etc/os-release && echo "${ID:-}")
  OS_VERSION=$(. /etc/os-release && echo "${VERSION_ID:-}")
  OS_CODENAME=$(. /etc/os-release && echo "${VERSION_CODENAME:-}")
  case "$OS_ID:$OS_VERSION" in
    ubuntu:24.04 | ubuntu:26.04 | debian:12 | debian:13) ;;
    *) die "unsupported system $OS_ID $OS_VERSION; Yard supports Ubuntu 24.04/26.04 and Debian 12/13" ;;
  esac
  [ -n "$OS_CODENAME" ] || die "/etc/os-release has no VERSION_CODENAME"
}

check_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) ;;
    aarch64 | arm64) ;;
    *) die "unsupported architecture $(uname -m); Yard runs on amd64 and arm64" ;;
  esac
}

apt_get() {
  DEBIAN_FRONTEND=noninteractive apt-get -y -q -o Dpkg::Use-Pty=0 "$@"
}

# docker_repo adds Docker's apt repository, as https://docs.docker.com/engine/install/ describes.
docker_repo() {
  if [ -f /etc/apt/sources.list.d/docker.sources ] || [ -f /etc/apt/sources.list.d/docker.list ]; then
    return 0
  fi
  step "Adding Docker's apt repository"
  apt_get update
  apt_get install ca-certificates curl
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL "https://download.docker.com/linux/$OS_ID/gpg" -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  {
    echo "Types: deb"
    echo "URIs: https://download.docker.com/linux/$OS_ID"
    echo "Suites: $OS_CODENAME"
    echo "Components: stable"
    echo "Architectures: $(dpkg --print-architecture)"
    echo "Signed-By: /etc/apt/keyrings/docker.asc"
  } >/etc/apt/sources.list.d/docker.sources
}

installed() {
  dpkg-query -W -f='${Status}' "$1" 2>/dev/null | grep -q 'install ok installed'
}

install_docker() {
  if command -v docker >/dev/null 2>&1; then
    say "Docker is installed: $(docker --version 2>/dev/null || echo 'unknown version')"
    if ! docker compose version >/dev/null 2>&1; then
      docker_repo
      apt_get update
      apt_get install docker-compose-plugin ||
        die "Docker is installed without its compose plugin, and docker-compose-plugin couldn't be installed"
    fi
  else
    docker_repo
    step "Installing Docker Engine"
    apt_get update
    apt_get install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  fi

  # Yard updates Docker itself, when the person chooses, so apt must not.
  held=""
  for pkg in docker-ce docker-ce-cli containerd.io; do
    if installed "$pkg"; then held="$held $pkg"; fi
  done
  if [ -n "$held" ]; then
    # shellcheck disable=SC2086 # one word per package
    apt-mark hold $held >/dev/null
    say "Held$held (Yard updates Docker itself)"
  fi

  if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl enable --now docker.service >/dev/null 2>&1 || true
  fi
  i=0
  until docker info >/dev/null 2>&1; do
    i=$((i + 1))
    [ "$i" -le 30 ] || die "the Docker daemon isn't answering (docker info)"
    sleep 1
  done
}

container_exists() {
  docker container inspect "$1" >/dev/null 2>&1
}

label() {
  docker container inspect -f "{{index .Config.Labels \"$2\"}}" "$1" 2>/dev/null || true
}

# read_config sets IMAGE, BINDS and ENVS from the existing container's labels, or from the defaults.
read_config() {
  IMAGE="" BINDS="" ENVS="" src=""
  if container_exists "$CONTAINER"; then
    src=$CONTAINER
  elif container_exists "$PREVIOUS"; then
    src=$PREVIOUS
  fi
  if [ -n "$src" ] && [ "$(label "$src" yard.run.schema)" = 1 ]; then
    IMAGE=$(label "$src" yard.run.image)
    BINDS=$(label "$src" yard.run.binds)
    ENVS=$(label "$src" yard.run.env)
    say "Repairing from the run configuration stored on the $src container"
  elif [ -n "$src" ]; then
    IMAGE=$(docker container inspect -f '{{.Config.Image}}' "$src")
    say "Repairing: the $src container has no stored configuration, so the defaults are used"
  fi
  [ -n "$BINDS" ] || BINDS=$DEFAULT_BINDS
  # A data folder bound without propagation is corrected here, because a disk bound under it later (the Apps disk on
  # /srv/yard/apps) would stay invisible to Yard. Self-update makes the same change (carryOverRslave in internal/selfupdate).
  BINDS=$(printf '%s' ",$BINDS," | sed "s#,$DATA:$DATA,#,$DATA:$DATA:rslave,#; s#^,##; s#,\$##")
  if [ "${YARD_DEV_IMAGES:-}" = 1 ]; then
    case ",$ENVS," in
      *,YARD_DEV_IMAGES=1,*) ;;
      *) ENVS="${ENVS:+$ENVS,}YARD_DEV_IMAGES=1" ;;
    esac
  fi
  if [ -n "${YARD_SUITE_REGISTRY:-}" ]; then
    case $YARD_SUITE_REGISTRY in
      *[!A-Za-z0-9._:/\[\]-]*) die "YARD_SUITE_REGISTRY=$YARD_SUITE_REGISTRY is not a registry reference like localhost:5000/jessevl" ;;
    esac
    # replace an entry kept from the last run, so the new value wins
    kept=""
    for e in $(printf '%s' "$ENVS" | tr ',' ' '); do
      case $e in YARD_SUITE_REGISTRY=*) ;; *) kept="${kept:+$kept,}$e" ;; esac
    done
    ENVS="${kept:+$kept,}YARD_SUITE_REGISTRY=$YARD_SUITE_REGISTRY"
  fi
  if [ -n "${YARD_IMAGE:-}" ]; then
    IMAGE=$YARD_IMAGE
  elif [ -n "${YARD_VERSION:-}" ] || [ -z "$IMAGE" ]; then
    IMAGE="ghcr.io/jessevl/yard:${YARD_VERSION:-latest}"
  fi
}

get_image() {
  if [ "${YARD_PULL:-1}" = 0 ]; then
    docker image inspect "$IMAGE" >/dev/null 2>&1 || die "image $IMAGE is not on this box, and YARD_PULL=0"
    say "Using the local image $IMAGE"
  else
    step "Pulling $IMAGE"
    if ! pull_out=$(docker pull -q "$IMAGE" 2>&1); then
      case "$IMAGE:$pull_out" in
        ghcr.io/*:*[Uu]nauthorized* | ghcr.io/*:*[Dd]enied* | ghcr.io/*:*"authentication required"*)
          pull_private
          ;;
        *) die "couldn't pull $IMAGE: $pull_out" ;;
      esac
    fi
  fi
}

TOKEN_TMP=""
cleanup_token_tmp() {
  [ -z "$TOKEN_TMP" ] || rm -rf "$TOKEN_TMP"
  TOKEN_TMP=""
}

restore_tty() {
  [ -z "${tty_state:-}" ] || stty "$tty_state" </dev/tty 2>/dev/null || true
}

# read_token reads one line from the terminal without echo into TOKEN. It reads /dev/tty because with
# `curl ... | sh` standard input is the script itself.
read_token() {
  (: </dev/tty) 2>/dev/null ||
    die "$IMAGE is private and needs a GitHub token with read:packages, but there is no terminal to ask on. Download the script and run it interactively (sh install.sh), or load the image and run it with YARD_PULL=0"
  tty_state=$(stty -g </dev/tty 2>/dev/null || true)
  trap 'restore_tty; cleanup_token_tmp; exit 130' INT TERM HUP
  printf 'GitHub token with read:packages (input is hidden): ' >/dev/tty
  stty -echo </dev/tty 2>/dev/null || true
  TOKEN=""
  IFS= read -r TOKEN </dev/tty || true
  restore_tty
  trap - INT TERM HUP
  printf '\n' >/dev/tty
  [ -n "$TOKEN" ] || die "no token entered"
}

# pull_private pulls with a token. The token is written straight into a temporary Docker config that is removed again
# (printf is a shell builtin and base64 reads stdin, so the token is never in argv, ps or history). Not `docker login`:
# with no auth in its config the CLI picks a credential helper on PATH (secretservice, pass) and would store the token
# there, outside the temporary directory; a config that already holds an auth entry is used as is. The token is kept for
# Yard in one file, written only after the pull worked: Yard seals it as the token its own update check and self-update
# pull use, stores it as its ghcr.io registry sign-in (for the proxy and app images; a sign-in already there is kept),
# and deletes the file.
pull_private() {
  say "$IMAGE is private. Create a token at https://github.com/settings/tokens with the read:packages scope."
  read_token
  TOKEN_TMP=$(mktemp -d)
  trap cleanup_token_tmp EXIT
  auth=$(printf 'yard:%s' "$TOKEN" | base64 | tr -d '\n')
  (
    umask 077
    printf '{"auths":{"ghcr.io":{"auth":"%s"}}}\n' "$auth" >"$TOKEN_TMP/config.json"
  )
  auth=""
  if ! pull_out=$(DOCKER_CONFIG=$TOKEN_TMP docker pull -q "$IMAGE" 2>&1); then
    TOKEN=""
    die "couldn't pull $IMAGE with that token (does it have read:packages, and may its owner see the package?): $pull_out"
  fi
  cleanup_token_tmp
  trap - EXIT
  install -d -m 0700 "$DATA/selfupdate"
  (
    umask 077
    printf '%s\n' "$TOKEN" >"$DATA/selfupdate/token.in"
  )
  TOKEN=""
  say "Pulled $IMAGE. Yard keeps the token, sealed, for its own updates and as its ghcr.io sign-in for the images of its proxy and apps (replace or remove it under Docker > Images)."
}

check_host() {
  # A missing socket would make Docker create an empty directory in its place.
  [ -S /run/dbus/system_bus_socket ] || die "the D-Bus system bus isn't running (/run/dbus/system_bus_socket is missing)"
  [ -S /var/run/docker.sock ] || die "/var/run/docker.sock is missing"
  # -v /:/host:rslave needs / to be a shared mount, which systemd sets up on every normal boot.
  if command -v findmnt >/dev/null 2>&1 && [ "$(findmnt -n -o PROPAGATION /)" = private ]; then
    die "/ is a private mount, so new mounts wouldn't reach Yard; make it shared (mount --make-rshared /) and run this again"
  fi
}

run_container() {
  set -- docker run -d --name "$CONTAINER"
  # shellcheck disable=SC2086 # the fixed flags are one word each
  set -- "$@" $FLAGS
  old_ifs=$IFS
  IFS=,
  for b in $BINDS; do set -- "$@" -v "$b"; done
  for e in $ENVS; do [ -z "$e" ] || set -- "$@" -e "$e"; done
  IFS=$old_ifs
  set -- "$@" \
    --label yard.run.schema=1 \
    --label "yard.run.image=$IMAGE" \
    --label "yard.run.binds=$BINDS" \
    --label "yard.run.env=$ENVS" \
    --label "yard.run.flags=$FLAGS" \
    "$IMAGE"
  "$@" >/dev/null
}

wait_healthy() {
  i=0
  while [ "$i" -lt "$HEALTH_TIMEOUT" ]; do
    state=$(docker container inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' "$CONTAINER" 2>/dev/null || echo missing)
    case "$state" in
      "running healthy") return 0 ;;
      running*) ;;
      *) return 1 ;;
    esac
    i=$((i + 2))
    sleep 2
  done
  return 1
}

lan_ip() {
  addr=""
  if command -v ip >/dev/null 2>&1; then
    addr=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
  fi
  if [ -z "$addr" ] && command -v hostname >/dev/null 2>&1; then
    addr=$(hostname -I 2>/dev/null | awk '{print $1}')
  fi
  printf '%s' "${addr:-<this-box-ip>}"
}

start_yard() {
  step "Preparing $DATA"
  install -d -m 0755 "$DATA"

  read_config
  get_image
  check_host

  # The old container is kept until the new one is healthy, so a bad image doesn't leave the box without Yard.
  if container_exists "$PREVIOUS" && container_exists "$CONTAINER"; then
    docker rm -f "$PREVIOUS" >/dev/null
  fi
  if container_exists "$CONTAINER"; then
    step "Stopping the current yard container"
    docker stop -t 20 "$CONTAINER" >/dev/null || true
    docker rename "$CONTAINER" "$PREVIOUS"
  fi

  step "Starting yard ($IMAGE)"
  if ! run_container || ! wait_healthy; then
    say "Yard didn't become healthy. Its last log lines:" >&2
    docker logs --tail 30 "$CONTAINER" >&2 2>&1 || true
    if container_exists "$PREVIOUS"; then
      say "The previous container is kept as $PREVIOUS. To go back to it:" >&2
      say "  docker rm -f $CONTAINER && docker rename $PREVIOUS $CONTAINER && docker start $CONTAINER" >&2
    fi
    exit 1
  fi
  if container_exists "$PREVIOUS"; then
    docker rm -f "$PREVIOUS" >/dev/null
  fi

  logs=$(docker logs "$CONTAINER" 2>&1 || true)
  fingerprint=$(printf '%s\n' "$logs" | sed -n 's/.*certSHA256=\([0-9A-F:]*\).*/\1/p' | tail -n 1)
  code=$(printf '%s\n' "$logs" | sed -n 's/.*setupCode=\([A-Z0-9-]*\).*/\1/p' | tail -n 1)

  say ""
  say "Yard is running."
  say ""
  say "  Open:         https://$(lan_ip):7443"
  if [ -n "$fingerprint" ]; then
    say "  Certificate:  SHA-256 $fingerprint"
    say "                Your browser warns about it once: check that it shows this fingerprint."
  fi
  if [ -n "$code" ]; then
    say "  Setup code:   $code"
    say ""
    say "Enter the setup code in the browser to create the first admin. It is also in: docker logs $CONTAINER"
  else
    say ""
    say "Yard is already set up: sign in with your admin account."
  fi
}

usage() {
  sed -n '6,18p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//'
}

main() {
  docker_only=0
  for arg in "$@"; do
    case "$arg" in
      --docker-only) docker_only=1 ;;
      -h | --help)
        usage
        exit 0
        ;;
      *) die "unknown argument $arg (see --help)" ;;
    esac
  done
  check_root
  check_os
  check_arch
  install_docker
  if [ "$docker_only" = 1 ]; then
    return 0
  fi
  start_yard
}

main "$@"
