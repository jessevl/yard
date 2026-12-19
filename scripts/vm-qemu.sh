#!/usr/bin/env bash
# @file vm-qemu.sh
# @description A Linux-native disposable test box for the host suite (what the WSL2 distro is on Windows; needs Docker and /dev/kvm):
# an official Ubuntu 24.04 cloud image boots as a QEMU/KVM guest inside a `yardvm-` container, and vm.sh's VM=local mode runs in it, so the
# suite (install and every part) meets a real kernel, systemd, udev and loop devices without touching this machine's disks.
#
# Usage (nothing here needs sudo; the user needs the docker group, /dev/kvm is passed to the container):
#   ./scripts/vm-qemu.sh up           download and verify the cloud image, boot the guest, install what the suite needs, copy this checkout
#                                     in and load Yard's image (built here under $YARD_VM_IMAGE, default yard:vmtest, never yard:dev)
#   ./scripts/vm-qemu.sh run <args>   sync the checkout, then YARD_LOCAL_OK=1 VM=local ./scripts/vm.sh <args> in the guest; the exit code
#                                     comes back (e.g. run test, run raid; run up installs Yard in the guest from the loaded image)
#   ./scripts/vm-qemu.sh shell        a shell in the guest
#   ./scripts/vm-qemu.sh down         stop the guest and delete its disk (the downloaded cloud image stays)
#
# The guest has user networking only (nothing it announces reaches the LAN) and its SSH is published on 127.0.0.1 only, on a free port
# above 17000. It gets a throwaway SSH key made here; no credentials of this machine go in. Big files live in $YARD_VM_HOME/qemu
# (default ~/.yard-vm/qemu). Knobs: YARD_VM_CPUS (4), YARD_VM_MEM (5G), YARD_VM_DISK (30G, sparse), YARD_VM_IMAGE.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
Q="${YARD_VM_HOME:-$HOME/.yard-vm}/qemu"
IMAGE="${YARD_VM_IMAGE:-yard:vmtest}"
CPUS="${YARD_VM_CPUS:-4}"
MEM="${YARD_VM_MEM:-5G}"
DISK="${YARD_VM_DISK:-30G}"
CTR=yardvm-qemu
# Its own Docker network: QEMU hands the guest the source address of a published port's connection, and the default bridge's 172.17.0.1
# is the guest's own docker0 range, which black-holes the replies of every SSH session once Docker is installed in the guest.
NET=yardvm-net
QIMG=yardvm-qemu:1
CLOUD=https://cloud-images.ubuntu.com/releases/noble/release
FILE=ubuntu-24.04-server-cloudimg-amd64.img
GUEST_SRC=/home/yard/yard

step() { printf '==> %s\n' "$*"; }
die() { printf 'vm-qemu.sh: %s\n' "$*" >&2; exit 1; }

[[ "$IMAGE" != yard:dev ]] || die "yard:dev is the real dev Yard's tag: pick another YARD_VM_IMAGE"
[[ "$(uname -m)" == x86_64 ]] || die "this runner boots an amd64 guest with KVM; it needs an x86_64 Linux machine"

ssh_opts() { echo -i "$Q/key" -p "$(cat "$Q/port")" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -o ServerAliveInterval=30; }
# shellcheck disable=SC2046
in_guest() { ssh $(ssh_opts) yard@127.0.0.1 "$@"; }
# qemu_tools runs a tool of the QEMU image as this user, with $Q at /q.
qemu_tools() { docker run --rm --user "$(id -u):$(id -g)" -v "$Q:/q" "$QIMG" "$@"; }

build_qemu_image() {
  docker image inspect "$QIMG" >/dev/null 2>&1 && return
  step "Building $QIMG (QEMU and xorriso on alpine:3.20)"
  docker build -q -t "$QIMG" - <<'DOCKERFILE' >/dev/null
FROM alpine:3.20
RUN apk add --no-cache qemu-system-x86_64 qemu-img xorriso
DOCKERFILE
}

# fetch_cloud_image downloads the cloud image and checks it against the published SHA256SUMS (a download is kept once it matches).
fetch_cloud_image() {
  curl -fsSL -o "$Q/SHA256SUMS" "$CLOUD/SHA256SUMS"
  if ! (cd "$Q" && [[ -f $FILE ]] && grep " \*\?$FILE\$" SHA256SUMS | sha256sum -c --status - 2>/dev/null); then
    step "Downloading $FILE"
    curl -fL --progress-bar -o "$Q/$FILE.part" "$CLOUD/$FILE"
    mv "$Q/$FILE.part" "$Q/$FILE"
    (cd "$Q" && grep " \*\?$FILE\$" SHA256SUMS | sha256sum -c -) || { rm -f "$Q/$FILE"; die "$FILE doesn't match SHA256SUMS"; }
  fi
}

free_port() {
  local p
  for p in $(seq 17022 17100); do
    ss -ltn | awk '{print $4}' | grep -q ":$p\$" || { echo "$p"; return; }
  done
  die "no free port between 17022 and 17100"
}

cmd_up() {
  [[ -e /dev/kvm ]] || die "no /dev/kvm"
  docker ps -q -f "name=^$CTR\$" | grep -q . && die "$CTR is already running (use run, shell or down)"
  mkdir -p "$Q"
  build_qemu_image
  fetch_cloud_image
  [[ -f "$Q/key" ]] || ssh-keygen -q -t ed25519 -N '' -C yardvm-throwaway -f "$Q/key"
  step "Making the guest disk ($DISK, an overlay on the cloud image) and the cloud-init seed"
  rm -f "$Q/disk.qcow2"
  qemu_tools qemu-img create -q -f qcow2 -b "/q/$FILE" -F qcow2 /q/disk.qcow2 "$DISK"
  mkdir -p "$Q/seed"
  printf 'instance-id: yardvm-%s\nlocal-hostname: yardvm\n' "$(date +%s)" >"$Q/seed/meta-data"
  cat >"$Q/seed/user-data" <<USERDATA
#cloud-config
users:
  - name: yard
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    ssh_authorized_keys:
      - $(cat "$Q/key.pub")
ssh_pwauth: false
USERDATA
  qemu_tools xorriso -as mkisofs -quiet -o /q/seed.iso -V cidata -J -r /q/seed
  local port kvmgid
  port=$(free_port)
  echo "$port" >"$Q/port"
  kvmgid=$(getent group kvm | cut -d: -f3)
  step "Booting the guest ($CPUS vCPUs, $MEM, SSH on 127.0.0.1:$port)"
  docker network inspect "$NET" >/dev/null 2>&1 || docker network create --subnet 10.231.0.0/24 "$NET" >/dev/null
  docker run -d --network "$NET" --name "$CTR" --user "$(id -u):$(id -g)" --group-add "$kvmgid" --device /dev/kvm -v "$Q:/q" \
    -p "127.0.0.1:$port:2222" "$QIMG" qemu-system-x86_64 -accel kvm -cpu host -smp "$CPUS" -m "$MEM" -nographic \
    -drive file=/q/disk.qcow2,if=virtio -drive file=/q/seed.iso,if=virtio,media=cdrom,readonly=on \
    -netdev user,id=n0,hostfwd=tcp::2222-:22 -device virtio-net-pci,netdev=n0 >/dev/null
  for _ in $(seq 120); do
    in_guest -o ConnectTimeout=3 true 2>/dev/null && break
    docker ps -q -f "name=^$CTR\$" | grep -q . || { docker logs "$CTR" 2>&1 | tail -5; die "the guest stopped"; }
    sleep 3
  done
  in_guest true || die "no SSH on 127.0.0.1:$port after 6 minutes"
  step "Installing what the suite needs in the guest"
  in_guest 'sudo cloud-init status --wait >/dev/null' || true
  # ssh joins its arguments into one string for the guest's shell, so a compound command goes in as one quoted string.
  in_guest 'sudo apt-get update -q >/dev/null'
  local group
  for group in "jq curl openssl iproute2 rsync oathtool e2fsprogs xfsprogs parted" "mdadm lvm2" "docker.io docker-compose-v2 docker-buildx"; do
    echo "   apt: $group"
    in_guest "sudo NEEDRESTART_MODE=a DEBIAN_FRONTEND=noninteractive apt-get install -y -q $group >/dev/null 2>&1"
  done
  sync_checkout
  step "Loading $IMAGE into the guest"
  if [[ "${YARD_VM_REBUILD:-0}" == 1 ]] || ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
    local version
    version=$(git -C "$ROOT_DIR" describe --tags --always --dirty 2>/dev/null || echo dev)
    docker build -q -t "$IMAGE" --build-arg "VERSION=$version" "$ROOT_DIR" >/dev/null
  fi
  docker save "$IMAGE" | in_guest sudo docker load >/dev/null
  load_proxy_image
  step "The guest is ready: ./scripts/vm-qemu.sh run test (or run up, then one part: run live)"
}

# load_proxy_image puts the reverse proxy's image (ghcr.io/jessevl/yard-proxy; the guest has no registry login and gets none)
# into the guest from this machine's Docker, when it is here. The tag is the one this checkout's Yard asks for. When it is not here, say so:
# the suite's proxy sections then skip with that reason (vm-apps.sh, vm-host.sh).
load_proxy_image() {
  local tag
  tag=$(sed -n 's/^const CaddyImage = "\(.*\)"$/\1/p' "$ROOT_DIR/backend/internal/network/proxy.go")
  [[ -n "$tag" ]] || { echo "note: no proxy image tag in backend/internal/network/proxy.go; not loading one" >&2; return 0; }
  if in_guest sudo docker image inspect "$tag" >/dev/null 2>&1; then return 0; fi
  if docker image inspect "$tag" >/dev/null 2>&1; then
    step "Loading the proxy image $tag into the guest"
    docker save "$tag" | in_guest sudo docker load >/dev/null
  else
    echo "note: $tag is not in this machine's Docker, so it is not in the guest: the suite's proxy sections will skip" >&2
  fi
}

# sync_checkout copies this checkout (without .git and node_modules) to the guest; the submodule's files are in it.
sync_checkout() {
  tar -C "$ROOT_DIR" --exclude=.git --exclude=node_modules --exclude=frontend/dist --exclude='*.test' -cf - . |
    in_guest "rm -rf $GUEST_SRC && mkdir -p $GUEST_SRC && tar -C $GUEST_SRC -xf -"
}

cmd_run() {
  [[ -f "$Q/port" ]] || die "no guest: run up first"
  sync_checkout
  load_proxy_image
  local args
  args=$(printf '%q ' "$@")
  # apps's WebSocket client is cross-built here (the guest has no Go) and copied to where vm.sh looks for it.
  if [[ "${1:-}" == apps || "${1:-}" == test ]] && command -v go >/dev/null; then
    (cd "$ROOT_DIR/backend" && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o "$Q/vmshell" ./cmd/vmshell)
    in_guest 'mkdir -p ~/.yard-vm/bin' && cat "$Q/vmshell" | in_guest 'cat >~/.yard-vm/bin/vmshell && chmod 755 ~/.yard-vm/bin/vmshell'
  fi
  # vm.sh builds nothing in the guest: YARD_VM_PREBUILT=1 uses the image that up loaded.
  in_guest "cd $GUEST_SRC && YARD_LOCAL_OK=1 VM=local YARD_VM_IMAGE=$IMAGE YARD_VM_PREBUILT=1 ./scripts/vm.sh $args"
}

cmd_shell() { [[ -f "$Q/port" ]] || die "no guest: run up first"; in_guest; }

cmd_down() {
  docker rm -f "$CTR" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  rm -f "$Q/disk.qcow2" "$Q/seed.iso" "$Q/port"
  rm -rf "$Q/seed"
  step "The guest and its disk are gone; $Q keeps the cloud image and the throwaway key"
}

case "${1:-}" in
  up) cmd_up ;;
  run) shift; cmd_run "$@" ;;
  shell) cmd_shell ;;
  down) cmd_down ;;
  *) echo "usage: vm-qemu.sh up | run <vm.sh arguments> | shell | down" >&2; exit 2 ;;
esac
