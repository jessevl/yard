#!/usr/bin/env bash
# @file vm.sh
# @description The disposable WSL2 test box: import a fresh distro, give it systemd, Docker and loop disks,
# build Yard's image from this checkout and install it with install/install.sh.
#
# Usage (Git Bash on Windows):
#   ./scripts/vm.sh up             create the distro if needed, then build and install Yard   (make vm-up)
#   ./scripts/vm.sh test           up, then the whole host suite: install, setup, sign-in, repair and the parts below   (make vm-test)
#   One part alone, on a box that `test` set up:
#   ./scripts/vm.sh live           vm-live.sh: live numbers, realtime latency, alerts by e-mail
#   ./scripts/vm.sh apps           vm-apps.sh: apps, names, HTTPS, rollback, public addresses, and a restart check
#   ./scripts/vm.sh storage        vm-storage.sh: disks, people, shares, host name, and a restart check
#   ./scripts/vm.sh raid           vm-raid.sh: a used NAS disk (RAID1 and LVM on a loop disk) erased through the API; run storage first
#   ./scripts/vm.sh recreate       vm-recreate.sh: Yard stopped or killed in the middle of an app's recreate
#   ./scripts/vm.sh backups        vm-backups.sh: local, USB, S3 and SFTP backups, restore, rollback with the database, and a restart check
#   ./scripts/vm.sh host           vm-host.sh: host updates, system, host shell, Docker and Yard updates, clean restarts
#   ./scripts/vm.sh ui             vm-ui.sh: the Docker pages' backend, app settings, audit filters and SPA routes
#   ./scripts/vm.sh backups-sftp   only the SFTP wording check of the backups part (nothing is stored)
#   ./scripts/vm.sh backups-newbox restore the settings backup an Ubuntu backups run exported onto this (Debian) box; wipes Yard's state here
#   ./scripts/vm.sh shell          a root shell in the distro
#   ./scripts/vm.sh down           unregister the distro, deleting everything in it   (make vm-down)
#
# VM=local runs the same suite on THIS Linux machine instead of a distro: only for a disposable server that may be
# destroyed and recreated at any time. No distro is created or imported. Commands run as root
# through `sudo -n` (run `sudo -v` first, or allow passwordless sudo for this test). `up` and `test` check that Docker,
# loop devices, systemd and the suite's tools are here, install nothing, then build the image with the local Docker and
# run install/install.sh, which REPLACES Yard on this machine. YARD_LOCAL_OK=1 must be set to go on, so it never runs by
# accident. YARD_VM_PREBUILT=1 skips the builds and uses the image already in Docker and the vmshell already in
# $VM_HOME/bin (vm-qemu.sh). The restarts of the apps, storage and backups parts are skipped (this machine is not
# rebooted), and the host part's -pre/-post restart sections are refused.
# Usage: YARD_LOCAL_OK=1 VM=local ./scripts/vm.sh test    (shell and down do not apply: down only says so)
#
# VM=debian picks Debian 12 (yard-test-debian) instead of Ubuntu 24.04 (yard-test). Downloads and the distros' disks
# live in YARD_VM_HOME (default ~/.yard-vm). WSL2 distros share one network namespace, so only one test distro runs
# at a time: this stops the other one first (not in VM=local).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
VM="${VM:-ubuntu}"
VM_HOME="${YARD_VM_HOME:-$HOME/.yard-vm}"
IMAGE="${YARD_VM_IMAGE:-yard:dev}"
PROVISION=3

# WSL_UTF8 makes wsl.exe print UTF-8. MSYS_NO_PATHCONV stops Git Bash from turning /paths in arguments into Windows
# paths, but only for wsl.exe and reg: curl and sha256sum need the conversion.
export WSL_UTF8=1

case "$VM" in
  ubuntu) DISTRO=yard-test OTHER=yard-test-debian ;;
  debian) DISTRO=yard-test-debian OTHER=yard-test ;;
  local) DISTRO="this machine" OTHER="" ;;
  *) echo "VM must be ubuntu, debian or local, not $VM" >&2; exit 2 ;;
esac

# xfer_dir is the folder on the Windows disk that both distros can reach (backups exports the settings backup there).
xfer_dir() {
  mkdir -p "$VM_HOME/xfer"
  if [[ "$VM" == local ]]; then echo "$VM_HOME/xfer"; return; fi
  in_vm wslpath -a "$(cygpath -w "$VM_HOME/xfer")" | tr -d '
'
}

wslx() { MSYS_NO_PATHCONV=1 wsl.exe "$@"; }
step() { printf '==> %s\n' "$*"; }
die() { printf 'vm.sh: %s\n' "$*" >&2; exit 1; }

# in_vm runs argv as root in the distro, without a shell in between (--exec), so arguments arrive as they are.
in_vm() { wslx -d "$DISTRO" -u root --exec "$@"; }

if [[ "$VM" == local ]]; then
  # Local mode: this checkout's own path is the path "in the machine", so the wslpath/cygpath steps the WSL code uses
  # to find the checkout turn into identities, and nothing below needs to know which mode it is in.
  in_vm() {
    if [[ "${1:-}" == wslpath ]]; then printf '%s\n' "$3"; return; fi
    sudo -n "$@"
  }
  cygpath() { printf '%s\n' "$2"; }
  wslx() { die "no WSL in local mode"; }
fi

# require_local_sudo stops at once when root is not available without a prompt.
require_local_sudo() {
  sudo -n true 2>/dev/null || die 'Run `sudo -v` first (or allow passwordless sudo for this test), then try again'
}

# restart_vm ends and boots the distro so the suite can check that everything came back. Local mode never reboots the machine.
restart_vm() {
  if [[ "$VM" == local ]]; then
    step "Not restarting this machine; the after-restart checks run against the box as it is"
    return
  fi
  step "Restarting $DISTRO"
  wslx --terminate "$DISTRO" >/dev/null
  in_vm sh -c 'systemctl is-system-running --wait >/dev/null 2>&1 || true; systemctl is-system-running || true'
}

distro_exists() {
  wslx -l -q 2>/dev/null | tr -d '\0\r' | grep -qx "$1"
}

# windows_arch is the machine's real architecture; Git Bash may run emulated, so PROCESSOR_ARCHITECTURE can lie.
windows_arch() {
  if [[ "$VM" == local ]]; then
    case "$(uname -m)" in
      aarch64|arm64) echo arm64 ;;
      x86_64) echo amd64 ;;
      *) die "unsupported architecture $(uname -m)" ;;
    esac
    return
  fi
  local key='HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
  case "$(MSYS_NO_PATHCONV=1 reg query "$key" /v PROCESSOR_ARCHITECTURE | tr -d '\r' | awk '/PROCESSOR_ARCHITECTURE/ {print $3}')" in
    ARM64) echo arm64 ;;
    AMD64) echo amd64 ;;
    *) die "unsupported Windows architecture" ;;
  esac
}

# rootfs_ubuntu downloads the official Ubuntu 24.04 WSL image and checks it against SHA256SUMS.
rootfs_ubuntu() {
  local arch=$1 dir="$VM_HOME/download/ubuntu-$1"
  local base=https://cloud-images.ubuntu.com/wsl/releases/24.04/current
  local file="ubuntu-noble-wsl-$arch-wsl.rootfs.tar.gz"
  mkdir -p "$dir"
  curl -fsSL -o "$dir/SHA256SUMS" "$base/SHA256SUMS"
  if ! (cd "$dir" && grep " \*\?$file\$" SHA256SUMS | sha256sum -c --status - 2>/dev/null); then
    step "Downloading $file" >&2
    curl -fL --progress-bar -o "$dir/$file" "$base/$file"
    (cd "$dir" && grep " \*\?$file\$" SHA256SUMS | sha256sum -c - >&2) || die "$file doesn't match SHA256SUMS"
  fi
  echo "$dir/$file"
}

# rootfs_debian takes the debian:12 image's root filesystem from Docker Hub: there is no current official Debian 12
# WSL image. The image has one layer, which is the whole filesystem; its digest is its SHA-256.
rootfs_debian() {
  local arch=$1 dir="$VM_HOME/download/debian-12-$1"
  local reg=https://registry-1.docker.io/v2/library/debian
  mkdir -p "$dir"
  local token index manifest digest
  token=$(curl -fsSL "https://auth.docker.io/token?service=registry.docker.io&scope=repository:library/debian:pull" |
    node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>console.log(JSON.parse(s).token))')
  index=$(curl -fsSL -H "Authorization: Bearer $token" \
    -H "Accept: application/vnd.oci.image.index.v1+json,application/vnd.docker.distribution.manifest.list.v2+json" \
    "$reg/manifests/12")
  manifest=$(printf '%s' "$index" | ARCH="$arch" node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{
    const m=JSON.parse(s).manifests.find(m=>m.platform.os==="linux"&&m.platform.architecture===process.env.ARCH&&!m.platform.variant?.startsWith("v7"));
    if(!m)process.exit(1);console.log(m.digest)})') || die "no linux/$arch debian:12 image"
  digest=$(curl -fsSL -H "Authorization: Bearer $token" \
    -H "Accept: application/vnd.oci.image.manifest.v1+json,application/vnd.docker.distribution.manifest.v2+json" \
    "$reg/manifests/$manifest" |
    node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const l=JSON.parse(s).layers;if(l.length!==1)process.exit(1);console.log(l[0].digest)})') ||
    die "debian:12 for $arch doesn't have exactly one layer"
  local file="$dir/debian-12-${digest#sha256:}.tar.gz"
  if [[ ! -f "$file" ]]; then
    step "Downloading debian:12 ($arch) $digest" >&2
    curl -fL --progress-bar -H "Authorization: Bearer $token" -o "$file.part" "$reg/blobs/$digest"
    [[ "sha256:$(sha256sum "$file.part" | cut -d' ' -f1)" == "$digest" ]] || die "debian:12 layer doesn't match its digest"
    mv "$file.part" "$file"
  fi
  echo "$file"
}

# tools_and_loopdisks installs the suite's tools and the loop disks (sparse files) with the unit that attaches them at
# boot. The WSL provision and VM=local (with YARD_LOCAL_OK=1) share it.
tools_and_loopdisks() {
  step "Installing the suite's tools and loop disks"
  in_vm sh -s <<'EOF'
set -eu
DEBIAN_FRONTEND=noninteractive apt-get install -y -q oathtool jq curl iproute2 openssl >/dev/null
mkdir -p /var/lib/yard-vm
for n in 1 2; do
  [ -f /var/lib/yard-vm/disk$n.img ] || truncate -s 4G /var/lib/yard-vm/disk$n.img
done
# A real systemd host mounts / shared; WSL mounts it private, and docker refuses -v /:/host:rslave on a private
# mount. The same unit attaches the test disks as loop devices (sparse files, free until written).
cat >/usr/local/sbin/yard-vm-boot <<'SCRIPT'
#!/bin/sh
mount --make-rshared /
for img in /var/lib/yard-vm/disk*.img; do
  losetup -j "$img" | grep -q . || losetup -f -P "$img"
done
SCRIPT
chmod 755 /usr/local/sbin/yard-vm-boot
rm -f /usr/local/sbin/yard-vm-loopdisks /etc/systemd/system/yard-vm-loopdisks.service /etc/systemd/system/multi-user.target.wants/yard-vm-loopdisks.service
cat >/etc/systemd/system/yard-vm-boot.service <<'UNIT'
[Unit]
Description=Yard test box: shared / and loop disks
DefaultDependencies=no
After=local-fs.target
Before=docker.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/sbin/yard-vm-boot

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --now yard-vm-boot.service >/dev/null 2>&1
findmnt -n -o PROPAGATION /
losetup -a
EOF
}

# provision runs until it succeeds once on a distro: systemd, Docker (through install.sh, so its Docker path is tested too), the
# tools the suite uses, and loop disks for format and mount tests.
provision() {
  local src=$1
  step "Enabling systemd"
  in_vm sh -s <<EOF
set -eu
if [ "$VM" = debian ]; then
  apt-get update -q
  # The docker image blocks service starts with policy-rc.d; a real Debian box has none.
  rm -f /usr/sbin/policy-rc.d
  DEBIAN_FRONTEND=noninteractive apt-get install -y -q systemd systemd-sysv dbus ca-certificates curl iproute2 procps
fi
cat >/etc/wsl.conf <<'CONF'
[boot]
systemd=true

[user]
default=root

[network]
hostname=$DISTRO
CONF
EOF
  wslx --terminate "$DISTRO" >/dev/null
  in_vm sh -c 'systemctl is-system-running --wait >/dev/null 2>&1 || true; systemctl is-system-running || true'

  step "Installing Docker with install.sh --docker-only"
  in_vm sh "$src/install/install.sh" --docker-only

  tools_and_loopdisks
}

# provision_local checks what the suite needs on this machine and installs nothing: a missing piece stops the run with
# the list of what to add. Loop devices matter because storage and backups format and mount sparse files.
provision_local() {
  local missing=() t
  if [[ "${YARD_LOCAL_OK:-}" == 1 ]]; then
    tools_and_loopdisks
  fi
  step "Checking this machine"
  in_vm docker info >/dev/null 2>&1 || missing+=("Docker, running, usable by root (docker info fails)")
  [[ -d /run/systemd/system ]] || missing+=("systemd as the init system")
  in_vm sh -c 'losetup -f >/dev/null 2>&1' || missing+=("loop devices (losetup -f fails)")
  for t in oathtool jq curl openssl ip; do
    command -v "$t" >/dev/null 2>&1 || missing+=("the tool $t")
  done
  if ((${#missing[@]})); then
    printf 'vm.sh: this machine lacks:\n' >&2
    printf '  - %s\n' "${missing[@]}" >&2
    die "add them, or run with YARD_LOCAL_OK=1 so vm.sh installs the tools and loop disks, then try again"
  fi
  [[ "$(findmnt -n -o PROPAGATION / 2>/dev/null)" == *shared* ]] || echo "note: / is not mounted shared; docker -v /:/host:rslave may be refused" >&2
  [[ -x /usr/local/sbin/yard-vm-boot ]] || echo "note: /usr/local/sbin/yard-vm-boot is missing; backups and host call it to re-attach loop disks" >&2
  echo "note: the backups run detaches ALL loop devices (losetup -D), which on a machine with snaps detaches their images too" >&2
}

# install_yard builds the image from this checkout inside the distro and runs install.sh with it.
install_yard() {
  local src=$1 version
  version=$(git -C "$ROOT_DIR" describe --tags --always --dirty 2>/dev/null || echo dev)
  [[ -f "$ROOT_DIR/frontend/frameer/package.json" ]] || die "frontend/frameer is empty: run git submodule update --init"
  if [[ "${YARD_VM_PREBUILT:-}" == 1 ]]; then
    # scripts/vm-qemu.sh loads an image built outside the guest (the guest has no registry login and no build cache).
    in_vm docker image inspect "$IMAGE" >/dev/null 2>&1 || die "YARD_VM_PREBUILT=1 but the image $IMAGE is not in Docker here"
    step "Using the prebuilt $IMAGE"
  else
    step "Building $IMAGE ($version) in $DISTRO"
    in_vm docker build -q -t "$IMAGE" --build-arg "VERSION=$version" "$src" >/dev/null
  fi
  step "Running install.sh"
  in_vm env YARD_PULL=0 YARD_DEV_IMAGES=1 YARD_IMAGE="$IMAGE" sh "$src/install/install.sh"
}

cmd_up() {
  if [[ "$VM" == local ]]; then
    require_local_sudo
    provision_local
    step "This replaces Yard on this machine."
    [[ "${YARD_LOCAL_OK:-}" == 1 ]] || die "set YARD_LOCAL_OK=1 to go on (this is meant only for a disposable dev server)"
    install_yard "$ROOT_DIR"
    return
  fi
  if distro_exists "$OTHER"; then
    wslx --terminate "$OTHER" >/dev/null 2>&1 || true
  fi
  if ! distro_exists "$DISTRO"; then
    local arch rootfs
    arch=$(windows_arch)
    if [[ "$VM" == debian ]]; then rootfs=$(rootfs_debian "$arch"); else rootfs=$(rootfs_ubuntu "$arch"); fi
    step "Importing $DISTRO"
    mkdir -p "$VM_HOME/$DISTRO"
    wslx --import "$DISTRO" "$(cygpath -w "$VM_HOME/$DISTRO")" "$(cygpath -w "$rootfs")" --version 2
  fi
  local src
  src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '\r')
  # The marker is written last, so a provision that failed halfway runs again; bump PROVISION when provision changes.
  if ! in_vm test -f "/var/lib/yard-vm/provisioned-$PROVISION"; then
    provision "$src"
    in_vm touch "/var/lib/yard-vm/provisioned-$PROVISION"
  fi
  install_yard "$src"
}

cmd_test() {
  cmd_up
  local src
  src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '\r')
  step "Host suite in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" sh "$src/scripts/vm-smoke.sh" "$src/install/install.sh"
  cmd_live "$src"
  cmd_apps "$src"
  cmd_storage "$src"
  cmd_raid "$src"
  cmd_recreate "$src"
  cmd_backups "$src"
  cmd_host "$src"
}

# cmd_live runs the live-data part (live numbers, realtime latency, the unhealthy alert by e-mail); it takes about 4 minutes.
cmd_live() {
  local src=${1:-}
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  step "Host suite, part live data in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" LIVE_TIMING_STRICT="${LIVE_TIMING_STRICT:-0}" bash "$src/scripts/vm-live.sh" "$src/install/install.sh"
}

# cmd_apps runs the apps part (apps from compose text, names, HTTPS, shell, rollback, public addresses), then restarts
# the distro and checks that everything came back. vmshell, the WebSocket client, is cross-built here (Go on PATH).
cmd_apps() {
  local src=${1:-} arch bin
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '\r')
  arch=$(windows_arch)
  mkdir -p "$VM_HOME/bin"
  if [[ "${YARD_VM_PREBUILT:-}" == 1 && -x "$VM_HOME/bin/vmshell" ]]; then
    step "Using the prebuilt vmshell"
  else
    step "Building vmshell for linux/$arch"
    (cd "$ROOT_DIR/backend" && GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -o "$VM_HOME/bin/vmshell" ./cmd/vmshell)
  fi
  bin=$(in_vm wslpath -a "$(cygpath -w "$VM_HOME/bin/vmshell")" | tr -d '\r')
  step "Host suite, part apps in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-apps.sh" "$src/install/install.sh" main "$bin"
  restart_vm
  step "apps after the restart in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-apps.sh" "$src/install/install.sh" restart "$bin"
}

# cmd_storage runs the storage part (disks on loop devices, people, shares, host name and time zone), then restarts the distro
# and checks that the mounts, shares and people came back. It leaves a demo box behind (see vm-storage.sh).
cmd_storage() {
  local src=${1:-}
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  step "Host suite, part storage in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-storage.sh" "$src/install/install.sh" main
  restart_vm
  step "storage after the restart in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-storage.sh" "$src/install/install.sh" restart
}

# cmd_raid runs the used-NAS-disk scenario on a box that vm.sh storage left with loop disks listed and a token.
cmd_raid() {
  local src=${1:-}
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  step "RAID release scenario in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-raid.sh" "$src/install/install.sh"
}

# cmd_recreate runs the recreate repair on the real engine: Yard stopped or killed while an app is being recreated (vm-recreate.sh).
cmd_recreate() {
  local src=${1:-}
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  step "Recreate repair in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-recreate.sh" "$src/install/install.sh"
}

cmd_backups() {
  local src=${1:-}
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  local xfer exp=0
  xfer=$(xfer_dir)
  [[ "$VM" == ubuntu ]] && exp=1
  step "Host suite, part backups in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" BACKUPS_EXPORT="$exp" BACKUPS_LONG="${BACKUPS_LONG:-0}" bash "$src/scripts/vm-backups.sh" "$src/install/install.sh" main "$xfer"
  restart_vm
  step "backups after the restart in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-backups.sh" "$src/install/install.sh" restart "$xfer"
}

# cmd_host runs the host care part. Most sections run in one go; the three clean restarts (power, hu, sched) each have a
# -pre part that asks Yard for the restart and a -post part for after the boot. WSL ends the distro on a logind reboot instead of
# rebooting it, so between the two this waits for the distro to stop and then starts it again: that start is the boot, and
# Yard's Resume runs at Yard's next start, as on a real machine. vmshell, the WebSocket client, is cross-built here.
# Usage: vm.sh host [section...]   (no sections: all of them, in their usual order)
host_run() { # host_run <sections...>: the exec ends with the distro for a -pre section
  in_vm env YARD_IMAGE="$IMAGE" VMSHELL="$HOST_VMSHELL" bash "$HOST_SRC/scripts/vm-host.sh" "$HOST_SRC/install/install.sh" "$@" -- "$HOST_XFER"
}
distro_running() { wslx -l --running -q 2>/dev/null | tr -d '\0\r' | grep -qx "$DISTRO"; }
host_wait_down() { # waits until the distro has ended (a reboot request ends a WSL instance), then boots it again
  local i
  for i in $(seq 90); do
    distro_running || break
    sleep 5
  done
  distro_running && die "$DISTRO did not stop after the restart was requested"
  step "$DISTRO ended on the reboot request; starting it again (this start is the boot)"
  in_vm sh -c 'systemctl is-system-running --wait >/dev/null 2>&1 || true; systemctl is-system-running || true'
}
cmd_host() {
  local src=${1:-} arch s rc=0
  shift || true
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  arch=$(windows_arch)
  mkdir -p "$VM_HOME/bin"
  if [[ "${YARD_VM_PREBUILT:-}" == 1 && -x "$VM_HOME/bin/vmshell" ]]; then
    step "Using the prebuilt vmshell"
  else
    step "Building vmshell for linux/$arch"
    (cd "$ROOT_DIR/backend" && GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -o "$VM_HOME/bin/vmshell" ./cmd/vmshell)
  fi
  HOST_VMSHELL=$(in_vm wslpath -a "$(cygpath -w "$VM_HOME/bin/vmshell")" | tr -d '
')
  HOST_SRC=$src
  HOST_XFER=$(xfer_dir)
  local sections=("$@")
  if [[ "$VM" == local ]]; then
    for s in "${sections[@]}"; do
      case $s in *-pre|*-post) die "section $s asks for a reboot; local mode never reboots this machine" ;; esac
    done
  fi
  [[ ${#sections[@]} -gt 0 ]] || sections=(updates system shell proxy dockerupdate selfupdate selfupdate2 private journal health filesplit bootlist-pre bootlist-post power-pre power-post hu-pre hu-post sched-pre sched-post finish)
  # The restart sections would reboot the machine, so local mode runs the rest.
  if [[ "$VM" == local ]]; then
    local kept=()
    for s in "${sections[@]}"; do
      case $s in *-pre|*-post) ;; *) kept+=("$s") ;; esac
    done
    sections=("${kept[@]}")
  fi
  step "Host suite, part host in $DISTRO: ${sections[*]}"
  for s in "${sections[@]}"; do
    case $s in
    *-pre)
      host_run "$s" || true
      host_wait_down
      echo "--- what $s printed before the distro ended:"
      in_vm cat /var/lib/yard-vm/host-last.log || true
      echo "---"
      ;;
    finish)
      # The normal image is built and installed again (install.sh repairs the container); Yard's last self-update outcome stays on record.
      install_yard "$src"
      host_run "$s" || rc=1
      ;;
    *)
      host_run "$s" || rc=1
      ;;
    esac
  done
  return $rc
}

# cmd_ui runs scripts/vm-ui.sh: the Docker pages backend, the Apps additions, the audit filters and the SPA routes on the box that is up.
# Usage: vm.sh ui [section...]   (docker apps audit spa edits; none means all)
cmd_ui() {
  local src
  src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  [[ $# -gt 0 ]] || set -- docker apps audit spa edits
  step "Docker pages and app screens in $DISTRO: $*"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-ui.sh" "$src/install/install.sh" "$@" -- "$(xfer_dir)"
}

# cmd_backups_sftp runs only the SFTP wording check of the backups part (vm-backups.sh sftp): it stores nothing, so the demo state stays as it is.
cmd_backups_sftp() {
  local src
  src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '')
  step "Backups SFTP wording in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-backups.sh" "$src/install/install.sh" sftp "$(xfer_dir)"
}

# cmd_backups_newbox restores what an Ubuntu backups run exported (the settings backup, MinIO's data, the recovery key) onto this box,
# whose Yard state it wipes first: Debian only, never the Ubuntu demo box.
cmd_backups_newbox() {
  local src=${1:-}
  [[ -n "$src" ]] || src=$(in_vm wslpath -a "$(cygpath -w "$ROOT_DIR")" | tr -d '
')
  [[ "$VM" == debian ]] || die "backups-newbox wipes Yard's state: run it with VM=debian"
  step "backups new box in $DISTRO"
  in_vm env YARD_IMAGE="$IMAGE" bash "$src/scripts/vm-backups.sh" "$src/install/install.sh" newbox "$(xfer_dir)"
}

if [[ "$VM" == local ]]; then
  case "${1:-}" in
    down) echo "Nothing to remove in local mode: this machine is not a distro."; exit 0 ;;
    shell) die "no distro in local mode: you already have a shell here" ;;
    "") ;;
    *) require_local_sudo ;;
  esac
fi

case "${1:-}" in
  ui) shift; cmd_ui "$@" ;;
  host) shift; cmd_host "" "$@" ;;
  backups) cmd_backups ;;
  backups-newbox) cmd_backups_newbox ;;
  backups-sftp) cmd_backups_sftp ;;
  apps) cmd_apps ;;
  storage) cmd_storage ;;
  raid) cmd_raid ;;
  recreate) cmd_recreate ;;
  up) cmd_up ;;
  test) cmd_test ;;
  live) cmd_live ;;
  shell) MSYS_NO_PATHCONV=1 exec wsl.exe -d "$DISTRO" -u root --cd /root ;;
  down)
    if distro_exists "$DISTRO"; then
      wslx --unregister "$DISTRO"
    else
      echo "$DISTRO doesn't exist"
    fi
    ;;
  *) sed -n '6,22p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
