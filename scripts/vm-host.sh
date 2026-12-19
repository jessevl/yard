#!/bin/bash
# @file vm-host.sh
# @description The host care part of the host suite as far as a WSL distro allows, as root inside the test distro
# after vm.sh up: the host updates listing against the distro's real apt output, security-only unattended upgrades, a
# scheduled install that restarts nothing, the restart a kernel package asks for, Yard's own proxy file, system settings
# (NTP, language), the journal, services, hardware, network and ports, the host shell, Docker's update through the
# transient unit, Yard's update of itself (a to b, back to a, a bad image rolling back, a missing one failing early), and
# the clean restarts: Power, Host updates and the scheduled one.
#
# Usage: vm-host.sh <path to install.sh> <section>... [-- <transfer folder>]   (needs curl, jq, oathtool, python3; the admin
# vm-smoke.sh left in admin.env.) Run it through scripts/vm.sh host, which also ends and starts the distro between the
# sections that restart the host (WSL ends a distro on a logind reboot instead of rebooting it; the next start is the
# boot, and Yard's Resume runs at that start). Sections: updates, system, shell, proxy, dockerupdate, selfupdate, selfupdate2 (official images only,
# an untagged running image), moves (run on its own: it makes two 5 GB loop disks), appsdisk (run on its own: it removes every app, then binds a loop disk onto /srv/yard/apps), media (run on its own: it
# pulls the media images and makes two 5 GB loop disks; the hardlink check looks one series up on the internet), private (install.sh and a private image), journal (search range), health, bootlist-pre / bootlist-post,
# power-pre / power-post, hu-pre / hu-post, sched-pre / sched-post.
#
# Not testable in a WSL distro (the manual list): a real kernel update followed by a reboot into it (the running kernel
# is Windows's), a /dev/dri GPU, fan and temperature sensors, a real network change, a machine whose power button works,
# NetworkManager on a laptop with Wi-Fi.
set -euo pipefail

INSTALL=$1
shift
SECTIONS=()
XFER=/var/lib/yard-vm/xfer
while [ $# -gt 0 ]; do
  if [ "$1" = -- ]; then XFER=$2; break; fi
  SECTIONS+=("$1")
  shift
done
SRC=$(cd "$(dirname "$INSTALL")/.." && pwd)
STATE=/var/lib/yard-vm/admin.env
HOST_STATE=/var/lib/yard-vm/host.env
IMAGE=${YARD_IMAGE:-yard:dev} # the image vm.sh built or loaded for this box (vm-qemu.sh: yard:vmtest-...), never assumed to be yard:dev
mkdir -p "$XFER"
# One section at a time: a script left running in the distro by a run that was stopped must finish before this one starts.
exec 9>/var/lib/yard-vm/host.lock
flock 9
# A -pre section is killed by the reboot it asks for, and its output with it: keep a copy in the distro for vm.sh to print afterwards.
exec > >(tee /var/lib/yard-vm/host-last.log) 2>&1
trap 'kill $(jobs -p) 2>/dev/null || true; sleep 1' EXIT # background watchers (docker events, curl) die with the section: one that outlived a failed section held the flock above and blocked every later section; the sleep lets tee write the last lines

failed=0
RUN_START=$(date +%s)
first_step=$(($(date +%s) / 30))
mark=$(date +%s.%N)
lap() { local n; n=$(date +%s.%N); awk -v a="$n" -v b="$mark" 'BEGIN { printf "%.1fs", a - b }'; mark=$n; }
pass() { printf 'ok    %s (%s)\n' "$*" "$(lap)"; npass=$((${npass:-0} + 1)); }
miss() {
  printf 'FAIL  %s (%s)\n' "$*" "$(lap)" >&2
  failed=1
  nfail=$((${nfail:-0} + 1))
}
fail() {
  printf 'FAIL  %s\n' "$*" >&2
  exit 1
}
note() { printf '      %s\n' "$*"; }
check() { # check <description> <command...>: pass when the command succeeds
  local d=$1
  shift
  if "$@" >/dev/null 2>&1; then pass "$d"; else miss "$d"; fi
}

ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 120 "$@" || true; }
get() { api -H "Authorization: $token" "$base$1"; }
send() { api -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}; }
code_of() { # code_of <method> <path> [body]: the HTTP status only
  api -o /dev/null -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}
}
q() { jq -rn --arg s "$1" '$s|@uri'; }
yard_up() { for _ in $(seq "${1:-180}"); do [ "$(api "$base/api/health" 2>/dev/null | jq -r .status 2>/dev/null)" = ok ] && return 0; sleep 1; done; return 1; }

sign_in() { # sign_in <name> <password> <secret>: sets token
  while [ $(($(date +%s) / 30)) -le "$first_step" ] || [ $(($(date +%s) % 30)) -gt 27 ]; do sleep 1; done
  first_step=$(($(date +%s) / 30))
  local login
  login=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/auth/login" \
    -d "$(jq -nc --arg n "$1" --arg p "$2" --arg c "$(oathtool --totp -b "$3")" '{name:$n,password:$p,code:$c}')")
  token=$(printf '%s' "$login" | jq -r '.token // empty')
  [ -n "$token" ] || { printf 'FAIL  sign-in as %s: %s\n' "$1" "$login" >&2; return 1; }
}

wait_job() { # wait_job <id> [seconds]: the final job on stdout; returns 1 unless it succeeded
  local id=$1 limit=${2:-300} job status
  [ -n "$id" ] && [ "$id" != null ] || { echo "no job id"; return 1; }
  for _ in $(seq "$limit"); do
    job=$(get "/api/yard/jobs/$id")
    status=$(jq -r .status <<<"$job")
    case $status in
    succeeded) echo "$job"; return 0 ;;
    failed | cancelled) echo "$job"; return 1 ;;
    esac
    sleep 1
  done
  echo "$job"
  return 1
}
wait_for() { # wait_for <seconds> <command...>
  local n=$1
  shift
  for _ in $(seq "$n"); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done
  return 1
}
job_log() { get "/api/yard/jobs/$1/log"; }
jobs_of() { get "/api/yard/jobs?limit=200&resource=$1"; } # newest first
last_job() { jobs_of "$1" | jq -c --arg k "$2" '[.[] | select(.kind == $k)][0] // empty'; } # last_job <resource> <kind>
audit_count() { get "/api/yard/audit?limit=200&action=$1" | jq '.items | length'; }
# boot_marker changes when init starts again. A WSL distro that ends and starts has the same kernel, hence the same boot id, so PID 1's start time is the honest marker.
boot_marker() { awk '{print $22}' /proc/1/stat; }
hostname_now() { cat /etc/hostname; }
updates() { get /api/yard/host/updates; }
# check_now runs a check job and waits for it
check_now() { local r; r=$(send POST /api/yard/host/updates/check); wait_job "$(jq -r .jobId <<<"$r")" 300 >/dev/null; }
all_healthy() { # every container that has a health check is healthy and every other one runs (Yard's own included); `flaky`, the demo box's deliberately flapping container, only has to run
  local c st name
  for c in $(docker ps -aq); do
    st=$(docker inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' "$c")
    name=$(docker inspect -f '{{.Name}}' "$c")
    # A container that was already stopped when this run began (the demo box after a shutdown) is not something the run broke.
    case "$st" in "exited "*) [ "$(date -d "$(docker inspect -f '{{.State.FinishedAt}}' "$c")" +%s)" -lt "$RUN_START" ] && continue ;; esac
    # Likewise a container that was only created, before this run: what an interrupted `docker compose up` leaves (vm-storage.sh removes Yard's container, and its compose child with it, while Yard may still be recreating an app from an earlier script).
    case "$st" in "created "*) [ "$(date -d "$(docker inspect -f '{{.Created}}' "$c")" +%s)" -lt "$RUN_START" ] && continue ;; esac
    case "$st" in
    "running healthy" | "running ") ;;
    running*) [ "$name" = /flaky ] || return 1 ;;
    *) return 1 ;;
    esac
  done
}

# --- Sign in ---------------------------------------------------------------------------------------------------------------

[ -f "$STATE" ] || fail "$STATE is missing: run vm-smoke.sh first (vm.sh test)"
# shellcheck disable=SC1090
. "$STATE"
yard_up || fail "Yard does not answer on $base"
token=
for f in "$HOST_STATE" /var/lib/yard-vm/backups.env /var/lib/yard-vm/storage.env /var/lib/yard-vm/apps.env; do
  [ -f "$f" ] || continue
  t=$(sed -n 's/^TOKEN=//p' "$f" | tail -n 1)
  if [ -n "$t" ] && [ "$(api -o /dev/null -w '%{http_code}' -H "Authorization: $t" "$base/api/yard/host/power")" = 200 ]; then
    token=$t
    break
  fi
done
if [ -z "$token" ] && ! sign_in "$NAME" "$PASSWORD" "$SECRET"; then
  # A box that the newbox phase of vm-backups.sh restored has the exporting box's admin: its credentials are in the transfer folder.
  [ -f "$XFER/admin.env" ] || fail "cannot sign in as $NAME and $XFER/admin.env does not exist"
  # shellcheck disable=SC1090
  . "$XFER/admin.env"
  sign_in "$NAME" "$PASSWORD" "$SECRET" || fail "cannot sign in with the credentials in $XFER/admin.env either"
fi
touch "$HOST_STATE"
sed -i '/^TOKEN=/d' "$HOST_STATE"
printf 'TOKEN=%s\n' "$token" >>"$HOST_STATE"
# shellcheck disable=SC1090
. "$HOST_STATE"
pass "signed in as $NAME"
DISTRO_ID=$(. /etc/os-release && echo "$ID")
LINUX_ADMIN=$(get /api/yard/me | jq -r '.linuxName // empty')

run_section() {
  case $1 in
  updates) sec_updates ;;
  system) sec_system ;;
  shell) sec_shell ;;
  proxy) sec_proxy ;;
  dockerupdate) sec_dockerupdate ;;
  selfupdate) sec_selfupdate ;;
  selfupdate2) sec_selfupdate2 ;;
  private) sec_private ;;
  journal) sec_journal ;;
  health) sec_health ;;
  filesplit) sec_filesplit ;;
  moves) sec_moves ;;
  appsdisk) sec_appsdisk ;;
  media) sec_media ;;
  bootlist-pre) sec_bootlist_pre ;;
  bootlist-post) sec_bootlist_post ;;
  finish) sec_finish ;;
  power-pre) sec_power_pre ;;
  power-post) sec_power_post ;;
  hu-pre) sec_hu_pre ;;
  hu-post) sec_hu_post ;;
  sched-pre) sec_sched_pre ;;
  sched-post) sec_sched_post ;;
  *) fail "unknown section $1" ;;
  esac
}


# --- updates: the listing against real apt output, restart needed, security-only unattended upgrades, a scheduled install --

# kernel_plan picks the running kernel the section reads and the release of the stand-in package that is newer than it. A
# WSL distro runs Windows's kernel, so 6.8.0-48 is faked on the file Yard reads. A real host runs one of its own images:
# the running release is read as it is (a faked older one would sit below the newest image that is really installed, and
# the box would truly need a restart) and the stand-in is that release with the next build number.
kernel_plan() {
  local real
  real=$(uname -r)
  if [[ $real =~ ^([0-9]+\.[0-9]+\.[0-9]+)-([0-9]+)-(.+)$ ]] && ! grep -qi microsoft /proc/version && dpkg -s "linux-image-$real" >/dev/null 2>&1; then
    KFAKE=0 KRUN=$real
    KNEW="${BASH_REMATCH[1]}-$((BASH_REMATCH[2] + 1))-${BASH_REMATCH[3]}" KNEWVER="${BASH_REMATCH[1]}-$((BASH_REMATCH[2] + 1)).$((BASH_REMATCH[2] + 1))"
  else
    KFAKE=1 KRUN=6.8.0-48-generic KNEW=6.8.0-49-generic KNEWVER=6.8.0-49.49
  fi
}

fake_kernel_off() {
  kernel_plan
  if mountpoint -q /proc/sys/kernel/osrelease 2>/dev/null; then umount /proc/sys/kernel/osrelease || true; fi
  # only the stand-in: never a kernel image the host really has
  if [ "$(dpkg-query -W -f '${Maintainer}' "linux-image-$KNEW" 2>/dev/null)" = "Yard VM <vm@example.invalid>" ]; then dpkg -r "linux-image-$KNEW" >/dev/null 2>&1 || true; fi
  rm -f /run/reboot-required /run/reboot-required.pkgs /run/yardvm-osrelease
}

# seed_security_update installs an older version of a small package whose newer version the distribution's security pocket offers,
# so the box has a real security update to list and to install (the images are current, so otherwise there is none). It sets
# SEEDED to "<package> <was installed before: yes|no>".
seed_security_update() {
  local p madison new old had
  SEEDED=
  for p in unzip zip bzip2 less tree file lsof; do
    madison=$(apt-cache madison "$p" 2>/dev/null) || continue
    new=$(awk '/security/ {print $3; exit}' <<<"$madison")
    [ -n "$new" ] || continue
    old=
    for v in $(awk '{print $3}' <<<"$madison" | sort -u); do
      if dpkg --compare-versions "$v" lt "$new"; then old=$v; fi
    done
    [ -n "$old" ] || continue
    had=no
    dpkg -s "$p" >/dev/null 2>&1 && had=yes
    if DEBIAN_FRONTEND=noninteractive apt-get install -y -q --allow-downgrades "$p=$old" >/tmp/host-seed.log 2>&1; then
      SEEDED="$p $had"
      note "seeded a security update: $p is $old, the security pocket has $new"
      return 0
    fi
  done
  note "no package with an older version and a security pocket was found; the run has no security update to test"
}

sec_updates() {
  echo "== updates"
  fake_kernel_off
  seed_security_update
  # The listing: Yard's list is the box's own `apt-get -s dist-upgrade`, package for package.
  check_now
  local sim="$XFER/host-$DISTRO_ID-dist-upgrade-simulate.txt" u
  apt-get -s dist-upgrade >"$sim" 2>&1 || true
  u=$(updates)
  local want have
  want=$(grep -c '^Inst ' "$sim" || true)
  have=$(jq '.packages | length' <<<"$u")
  [ "$want" = "$have" ] && pass "the listing has all $have packages apt would install (output kept in $sim)" || miss "apt would install $want packages, Yard lists $have"
  diff <(grep '^Inst ' "$sim" | awk '{print $2}' | sort -u) <(jq -r '.packages[].name' <<<"$u" | sort -u) >/dev/null &&
    pass "the same package names" || miss "package names differ from the Inst lines"
  local arch
  arch=$(dpkg --print-architecture)
  jq -e --arg a "$arch" '[.packages[] | select(.arch != $a and .arch != "all")] | length == 0' <<<"$u" >/dev/null && pass "architectures are $arch or all" || miss "an unexpected architecture"
  jq -e '[.packages[] | select(.new == "" or (.origins | length) == 0)] | length == 0' <<<"$u" >/dev/null && pass "every package has a new version and an origin" || miss "a package has no version or origin"
  jq -e '[.packages[] | select(.security) | select([.origins[] | test("security")] | any | not)] | length == 0' <<<"$u" >/dev/null && pass "security only where an origin is a security pocket" || miss "a package is marked security without a security origin"
  jq -e '[.packages[] | select(.security == false) | select([.origins[] | test("-security")] | any)] | length == 0' <<<"$u" >/dev/null && pass "no security origin on a package marked regular" || miss "a security origin on a regular package"
  note "counts: $(jq -c .counts <<<"$u"); removals: $(jq -c '.removals' <<<"$u")"
  note "kept back by apt: $(sed -n '/have been kept back/,/^[0-9]/p' "$sim" | sed '1d;$d' | tr -s ' \n' ' ')"
  note "origins seen: $(jq -r '[.packages[].origins[]] | unique | join(", ")' <<<"$u")"
  local sp=${SEEDED%% *}
  if [ -n "$sp" ]; then
    jq -e --arg p "$sp" '.packages[] | select(.name == $p) | .security == true and ([.origins[] | test("-security")] | any)' <<<"$u" >/dev/null &&
      pass "the seeded $sp is a security update: $(jq -c --arg p "$sp" '.packages[] | select(.name == $p) | {old,new,origins}' <<<"$u")" || miss "seeded $sp is not listed as a security update: $(jq -c --arg p "$sp" '.packages[] | select(.name == $p)' <<<"$u")"
    [ "$(jq -r '.packages[0].name' <<<"$u")" = "$sp" ] || [ "$(jq -r '.packages[0].security' <<<"$u")" = true ] && pass "security updates come first in the list" || miss "the list does not start with a security update"
    [ "$(jq '.counts.security' <<<"$u")" -ge 1 ] && pass "the counts show $(jq '.counts.security' <<<"$u") security update(s)" || miss "no security count"
  fi
  if grep -qE '^Inst .*\) \[.+\]' "$sim"; then note "real output has Inst lines with a dependency block: $(grep -cE '^Inst .*\) \[.+\]' "$sim") of them, all listed above"; fi
  if grep -qE '^Inst [^ ]+ \(' "$sim"; then
    jq -e '[.packages[] | select(.old == "")] | length > 0' <<<"$u" >/dev/null && pass "a package that is new has an empty old version" || miss "new packages are listed with an old version"
  else
    note "no new (not yet installed) package in this run"
  fi
  local held
  held=$(apt-mark showhold | tr '\n' ' ')
  for p in docker-ce docker-ce-cli containerd.io docker-compose-plugin docker-buildx-plugin; do
    dpkg -s "$p" >/dev/null 2>&1 || continue
    grep -qw "$p" <<<"$held" && pass "$p is held" || miss "$p is not held"
  done
  jq -e '[.packages[].name] | map(select(test("^(docker-ce|docker-ce-cli|containerd.io)$"))) | length == 0' <<<"$u" >/dev/null && pass "Docker's packages are not in the list" || miss "a Docker package is in the list"

  # Restart needed: the marker apt's tools leave, then a newer kernel package of the running kernel's flavour.
  jq -e '.restart.required == false' <<<"$u" >/dev/null && pass "no restart needed to begin with" || miss "restart needed before any change: $(jq -c .restart <<<"$u")"
  printf 'libc6\nopenssl\n' >/run/reboot-required.pkgs
  : >/run/reboot-required
  check_now
  u=$(updates)
  jq -e '.restart.required == true and (.restart.reasons | index("libc6") != null)' <<<"$u" >/dev/null && pass "/run/reboot-required makes a restart needed, with its packages as reasons" || miss "marker ignored: $(jq -c .restart <<<"$u")"
  rm -f /run/reboot-required /run/reboot-required.pkgs
  # WSL's kernel is Windows's, so the running release is faked on the file Yard reads and a stand-in package carries the newer one.
  kernel_plan
  if [ "$KFAKE" = 1 ]; then
    printf '%s\n' "$KRUN" >/run/yardvm-osrelease
    mount --bind /run/yardvm-osrelease /proc/sys/kernel/osrelease
  else
    note "kernel: this host's own kernel $KRUN is read as it is; the stand-in image is $KNEW"
  fi
  check_now
  jq -e '.restart.required == false and .restart.kernel.running == "'"$KRUN"'"' <<<"$(updates)" >/dev/null && pass "the faked running kernel is read, nothing newer is installed" || miss "kernel state: $(updates | jq -c .restart)"
  local d
  d=$(mktemp -d)
  mkdir -p "$d/pkg/DEBIAN"
  printf 'Package: linux-image-%s\nVersion: %s\nArchitecture: all\nMaintainer: Yard VM <vm@example.invalid>\nDescription: stand-in for a newer kernel image (the VM suite)\n' "$KNEW" "$KNEWVER" >"$d/pkg/DEBIAN/control"
  dpkg-deb --build "$d/pkg" "$d/k.deb" >/dev/null 2>&1
  dpkg -i "$d/k.deb" >/dev/null 2>&1
  rm -rf "$d"
  check_now
  u=$(updates)
  jq -e '.restart.required == true and .restart.kernel.newest == "'"$KNEW"'" and (.restart.reasons | index("linux-image-'"$KNEW"'") != null)' <<<"$u" >/dev/null &&
    pass "restart needed flips after a newer kernel package is installed" || miss "kernel flip: $(jq -c .restart <<<"$u")"
  fake_kernel_off
  check_now
  jq -e '.restart.required == false' <<<"$(updates)" >/dev/null && pass "and flips back when it is gone" || miss "restart stays needed: $(updates | jq -c .restart)"

  # Automatic security updates.
  local f=/etc/apt/apt.conf.d/52yard
  [ -f "$f" ] && head -n 1 "$f" | grep -q 'Managed by Yard' && pass "52yard is Yard's own file" || miss "52yard missing or not Yard's"
  jq -e '.unattended.enabled and .unattended.installed and .unattended.confCurrent' <<<"$(updates)" >/dev/null && pass "Yard reports the setting current" || miss "unattended state: $(updates | jq -c .unattended)"
  [ "$(apt-config dump Unattended-Upgrade::Automatic-Reboot | sed -n 's/.*"\(.*\)";/\1/p')" = false ] && pass "Automatic-Reboot is false in the merged configuration" || miss "Automatic-Reboot is not false"
  local dry origins
  dry=$(unattended-upgrade --dry-run -d 2>&1 || true)
  origins=$(sed -n 's/^Allowed origins are: //p' <<<"$dry" | head -n 1)
  note "allowed origins: $origins"
  if [ -n "$origins" ] && ! sed 's/, /\n/g' <<<"$origins" | grep -vqi 'security'; then pass "unattended-upgrade --dry-run -d allows security origins only"; else miss "allowed origins are not all security: $origins"; fi
  if grep -q 'Packages that will be upgraded:' <<<"$dry"; then
    local would
    would=$(sed -n 's/^Packages that will be upgraded: //p' <<<"$dry")
    note "would upgrade: $would"
    for p in $would; do
      jq -e --arg p "$p" '.packages[] | select(.name == $p) | .security' <<<"$u" >/dev/null || miss "unattended-upgrade would install $p, which is not a security update"
    done
    pass "everything unattended-upgrade would install is a security update in Yard's list"
  else
    pass "unattended-upgrade has nothing outside the security pockets to install ($(grep -o 'No packages found[^.]*' <<<"$dry" | head -n 1))"
  fi
  if [ -n "$sp" ]; then
    grep -qE "Packages that will be upgraded:.*\b$sp\b" <<<"$dry" && pass "unattended-upgrade --dry-run lists the seeded security update ($sp) and nothing else but security updates" || miss "unattended-upgrade does not list the seeded $sp: $(grep -E 'Packages that will|No packages' <<<"$dry" | head -n 2)"
  fi
  if grep -qiE 'Automatic-Reboot.*true|rebooting' <<<"$dry"; then miss "the dry run mentions a reboot"; else pass "no automatic reboot in the dry run"; fi
  # Off writes the settings that win; on writes them back.
  send PUT /api/yard/host/updates/settings '{"unattended":false}' >/dev/null
  wait_for 60 grep -q 'Unattended-Upgrade "0"' "$f" && pass "off writes APT::Periodic::Unattended-Upgrade \"0\"" || miss "off did not change 52yard"
  [ "$(apt-config dump APT::Periodic::Unattended-Upgrade | sed -n 's/.*"\(.*\)";/\1/p')" = 0 ] && pass "apt-config agrees: 0" || miss "apt-config still says on"
  send PUT /api/yard/host/updates/settings '{"unattended":true}' >/dev/null
  wait_for 60 grep -q 'Unattended-Upgrade "1"' "$f" && pass "on writes it back" || miss "on did not restore 52yard"
  # A person's edit is repaired within the minute.
  echo '// hand edit' >>"$f"
  wait_for 90 sh -c "! grep -q 'hand edit' $f" && pass "a hand edit of 52yard is overwritten within the minute" || miss "52yard edit was not repaired"
  if [ -f /etc/apt/apt.conf.d/50unattended-upgrades ] && ! grep -q Yard /etc/apt/apt.conf.d/50unattended-upgrades; then pass "the person's 50unattended-upgrades is untouched"; else miss "50unattended-upgrades changed"; fi

  # The scheduled one-off install: no restart, Docker held, log streamed.
  local boot_id before_docker at r jid n known
  boot_id=$(boot_marker)
  before_docker=$(dpkg-query -W -f '${Version}' docker-ce)
  known=$(jobs_of host:updates | jq -r '[.[] | select(.kind == "host.updates.install") | .id] | join(" ")')
  at=$(date -d '+80 seconds' --iso-8601=seconds)
  r=$(send POST /api/yard/host/updates/schedule "{\"at\":\"$at\"}")
  jq -e '.schedule.at != null' <<<"$r" >/dev/null && pass "a one-off install is scheduled for $at" || miss "schedule answered $r"
  [ "$(code_of POST /api/yard/host/updates/schedule '{"at":"2020-01-01T00:00:00Z"}')" = 400 ] && pass "a time in the past is refused" || miss "past schedule accepted"
  r=$(send POST /api/yard/host/updates/schedule "{\"at\":\"$at\"}")
  note "waiting for the scheduled install"
  jid=
  for _ in $(seq 150); do
    for j in $(jobs_of host:updates | jq -r '[.[] | select(.kind == "host.updates.install") | .id] | .[]'); do
      grep -qw "$j" <<<"$known" || jid=$j
    done
    [ -n "$jid" ] && break
    sleep 2
  done
  [ -n "$jid" ] || fail "the scheduled install never started"
  note "install job $jid"
  if r=$(wait_job "$jid" 1500); then pass "the scheduled install job succeeded (actor $(jq -r .actor <<<"$r"))"; else job_log "$jid" | tail -n 20 >&2; miss "the install job ended $(jq -r .status <<<"$r"): $(jq -r .error <<<"$r")"; fi
  local log
  log=$(job_log "$jid")
  if grep -q 'Setting up' <<<"$log"; then
    pass "apt's output is in the job log ($(wc -l <<<"$log") lines)"
  elif grep -q ' 0 upgraded, 0 newly installed' <<<"$log"; then
    # a host that is already up to date has nothing to set up; apt's own summary is still in the log
    pass "apt's output is in the job log, and this host had nothing to upgrade ($(wc -l <<<"$log") lines)"
  else
    miss "no 'Setting up' in the job log"
  fi
  n=$(grep -E 'Setting up|Unpacking' <<<"$log" | cut -c1-20 | sort -u | wc -l)
  # Streaming shows only when apt takes a while: with a handful of packages everything lands in a second or two.
  if [ "$(grep -c 'Setting up' <<<"$log")" -ge 15 ]; then
    [ "$n" -ge 3 ] && pass "the log streamed while apt ran ($n distinct seconds)" || miss "the log arrived in one piece ($n distinct seconds)"
  else
    note "only $(grep -c 'Setting up' <<<"$log") packages were installed, too few to see streaming ($n distinct seconds); the 123-package install of the first Ubuntu run streamed over 26 seconds"
  fi
  [ "$(boot_marker)" = "$boot_id" ] && pass "the box did not restart" || miss "the box restarted"
  [ "$(dpkg-query -W -f '${Version}' docker-ce)" = "$before_docker" ] && pass "docker-ce is still $before_docker" || miss "docker-ce changed"
  for p in docker-ce containerd.io; do grep -qw "$p" <<<"$(apt-mark showhold)" && pass "$p is still held" || miss "$p lost its hold"; done
  if grep -qi 'rebooting\|systemctl reboot' <<<"$log"; then miss "the log mentions a reboot"; else pass "no reboot in the log"; fi
  u=$(updates)
  jq -e '.counts.total <= 3' <<<"$u" >/dev/null && pass "the list was refreshed: $(jq -c .counts <<<"$u") left" || miss "list not refreshed: $(jq -c .counts <<<"$u")"
  jq -e '.settings.schedule.at == null' <<<"$u" >/dev/null && pass "the one-off is cleared once it ran" || miss "the one-off schedule stays: $(jq -c .settings.schedule <<<"$u")"
  [ "$(audit_count host.updates.schedule)" -ge 1 ] && pass "audit has host.updates.schedule" || miss "no host.updates.schedule audit"
  get "/api/yard/audit?limit=200&action=host.run" | jq -e "[.items[] | select(.target | test(\"^apt-get .*dist-upgrade$\"))] | length > 0" >/dev/null && pass "audit has host.run for the apt-get dist-upgrade" || miss "no host.run audit for dist-upgrade"
  all_healthy && pass "every container is still healthy" || miss "a container is not healthy after the install"
  if [ -n "$sp" ]; then
    [ "$(dpkg-query -W -f '${Version}' "$sp")" = "$(apt-cache policy "$sp" | sed -n 's/^  Candidate: //p')" ] && pass "the scheduled install upgraded the seeded $sp to the security version" || miss "$sp is still $(dpkg-query -W -f '${Version}' "$sp")"
    [ "${SEEDED#* }" = no ] && DEBIAN_FRONTEND=noninteractive apt-get remove -y -q "$sp" >/dev/null 2>&1 || true
  fi
}

# --- system: NTP, language, journal, services, hardware, network and ports ----------------------------------------------------

net_cleanup() {
  rm -f /etc/netplan/90-yardvm.yaml /etc/network/interfaces.d/yardvm /etc/systemd/network/90-yardvm.network /etc/NetworkManager/system-connections/yardvm.nmconnection
  for i in vmdummy0 vmdummy1 vmdummy2; do ip link del "$i" 2>/dev/null || true; done
}

sec_system() {
  echo "== system"
  local u r orig_locale unit
  # Network time.
  u=$(get /api/yard/host/system)
  if ! jq -e '.ntp.available' <<<"$u" >/dev/null; then
    # A Debian image without systemd-timesyncd: switching on is refused, and after installing it the settings work.
    [ "$(code_of PUT /api/yard/host/system '{"ntp":true}')" = 409 ] && pass "no time service installed: switching network time on is a 409" || miss "ntp:true without a time service answered $(code_of PUT /api/yard/host/system '{"ntp":true}')"
    DEBIAN_FRONTEND=noninteractive apt-get install -y -q systemd-timesyncd >/dev/null 2>&1
    sleep 3
    u=$(get /api/yard/host/system)
  fi
  jq -e '.ntp.available' <<<"$u" >/dev/null && pass "a time service is installed (ntp enabled $(jq -r .ntp.enabled <<<"$u"), synchronized $(jq -r .ntp.synchronized <<<"$u"))" || miss "no time service: $(jq -c .ntp <<<"$u")"
  r=$(send PUT /api/yard/host/system '{"ntp":false}')
  [ "$(timedatectl show -p NTP --value)" = no ] && jq -e '.ntp.enabled == false' <<<"$r" >/dev/null && pass "NTP off: timedatectl says NTP=no" || miss "NTP off did not take: $(timedatectl show -p NTP --value) $(jq -c .ntp <<<"$r")"
  r=$(send PUT /api/yard/host/system '{"ntp":true}')
  if [ "$(timedatectl show -p NTP --value)" = yes ] && jq -e '.ntp.enabled == true' <<<"$r" >/dev/null; then
    pass "NTP on: timedatectl says NTP=yes"
  elif [ "$(systemctl show -p ConditionResult --value systemd-timesyncd 2>/dev/null)" = no ] && [ "$(systemd-detect-virt -c)" != none ]; then
    note "NTP on cannot be tested here: systemd-timesyncd's ConditionVirtualization=!container fails because systemd-detect-virt -c says $(systemd-detect-virt -c); Yard sent SetNTP(true) and timedated answered, the state stays off"
  else
    miss "NTP on did not take"
  fi
  [ "$(audit_count host.ntp)" -ge 2 ] && pass "audit has host.ntp (on and off)" || miss "host.ntp audit missing"

  # Language: one that was generated is accepted, one that was not is refused.
  orig_locale=$(jq -r .locale <<<"$u")
  if ! command -v locale-gen >/dev/null; then DEBIAN_FRONTEND=noninteractive apt-get install -y -q locales >/dev/null 2>&1; fi
  grep -q '^en_US.UTF-8' /etc/locale.gen 2>/dev/null || sed -i 's/^# *\(en_US.UTF-8 UTF-8\)/\1/' /etc/locale.gen
  grep -q '^en_US.UTF-8' /etc/locale.gen || echo 'en_US.UTF-8 UTF-8' >>/etc/locale.gen
  locale-gen >/dev/null 2>&1
  u=$(get /api/yard/host/system)
  jq -e '.locales | index("en_US.UTF-8") != null' <<<"$u" >/dev/null && pass "the generated language is offered ($(jq -c .locales <<<"$u"))" || miss "en_US.UTF-8 not offered: $(jq -c .locales <<<"$u")"
  jq -e '.locales | index("nl_NL.UTF-8") == null' <<<"$u" >/dev/null && pass "an ungenerated language is not offered" || miss "nl_NL.UTF-8 offered without being generated"
  [ "$(code_of PUT /api/yard/host/system '{"locale":"nl_NL.UTF-8"}')" = 400 ] && pass "an ungenerated language is refused with 400" || miss "ungenerated locale not refused"
  [ "$(localectl status | sed -n 's/.*LANG=//p')" = "$orig_locale" ] && pass "and the language is unchanged ($orig_locale)" || miss "LANG changed by a refused request: localectl says '$(localectl status | sed -n 's/.*LANG=//p')', Yard said '$orig_locale'"
  # Yard sends nothing (and audits nothing) for the language the host already has, so the one to set must differ from it:
  # a fresh distro has C.UTF-8, a real host often has en_US.UTF-8 already.
  local newloc
  newloc=$(jq -r --arg o "$orig_locale" '[.locales[] | select(. != $o)][0] // empty' <<<"$u")
  if [ -n "$newloc" ]; then
    r=$(send PUT /api/yard/host/system "{\"locale\":\"$newloc\"}")
    [ "$(localectl status | sed -n 's/.*LANG=//p')" = "$newloc" ] && jq -e --arg l "$newloc" '.locale == $l' <<<"$r" >/dev/null && pass "the language is set: localectl LANG=$newloc" || miss "locale not set: $(localectl status | head -2 | tr '\n' ' ')"
    send PUT /api/yard/host/system "{\"locale\":\"$orig_locale\"}" >/dev/null
    [ "$(localectl status | sed -n 's/.*LANG=//p')" = "$orig_locale" ] && pass "and back to $orig_locale" || miss "could not restore the language"
  else
    note "the language cannot be changed here: $orig_locale is the only generated one"
  fi
  if [ -n "$newloc" ]; then
    [ "$(audit_count host.locale)" -ge 2 ] && pass "audit has host.locale" || miss "host.locale audit missing"
  fi

  # The journal.
  local tag=yardvm needle="needle$(date +%s)$RANDOM" i p1 p2
  for i in $(seq 1 30); do logger -t "$tag" "$needle line $i"; done
  sleep 2
  p1=$(get "/api/yard/host/logs?limit=10&q=$needle")
  jq -e '.entries | length == 10' <<<"$p1" >/dev/null && pass "journal: a search finds the lines, 10 on the first page" || miss "journal search: $(jq -c '.entries | length' <<<"$p1") $(head -c 200 <<<"$p1")"
  jq -e '.entries[0].message | endswith("line 30")' <<<"$p1" >/dev/null && pass "journal: newest first" || miss "journal order: $(jq -r '.entries[0].message' <<<"$p1")"
  p2=$(get "/api/yard/host/logs?limit=10&q=$needle&cursor=$(q "$(jq -r .next <<<"$p1")")")
  jq -e '.entries[0].message | endswith("line 20")' <<<"$p2" >/dev/null && pass "journal: --after-cursor continues with older entries (line 20 follows line 21)" || miss "page 2 starts with $(jq -r '.entries[0].message' <<<"$p2")"
  [ -z "$(comm -12 <(jq -r '.entries[].cursor' <<<"$p1" | sort) <(jq -r '.entries[].cursor' <<<"$p2" | sort))" ] && pass "journal: the pages do not overlap" || miss "pages overlap"
  p2=$(get "/api/yard/host/logs?limit=50&q=$needle")
  jq -e '.entries | length == 30' <<<"$p2" >/dev/null && [ -z "$(jq -r .next <<<"$p2")" ] && pass "journal: a short page has no next cursor" || miss "30 lines expected, got $(jq '.entries | length' <<<"$p2"), next '$(jq -r .next <<<"$p2")'"
  jq -e '.entries | length == 0' <<<"$(get "/api/yard/host/logs?q=no-such-text-$needle-x")" >/dev/null && pass "journal: a search without matches is an empty list" || miss "empty search is not empty"
  p2=$(get "/api/yard/host/logs?limit=50&q=$(q "${needle} line (1|2)[05]\$")&regex=true")
  [ "$(jq '.entries | length' <<<"$p2")" = 4 ] && pass "journal: regex=true passes the search as a pattern (4 lines)" || miss "regex search found $(jq '.entries | length' <<<"$p2")"
  p2=$(get "/api/yard/host/logs?limit=50&q=$(q "${needle} line 1(")")
  [ "$(jq '.entries | length' <<<"$p2")" = 0 ] && [ "$(code_of GET "/api/yard/host/logs?q=$(q "${needle} line 1(")")" = 200 ] && pass "journal: without regex the search is literal (a bracket is not a pattern)" || miss "a literal search with a bracket failed"
  p2=$(get "/api/yard/host/logs?limit=30&unit=docker.service")
  jq -e '([.entries[] | select(.unit == "docker.service")] | length > 0) and ([.entries[] | select(.unit != "docker.service" and .unit != "init.scope")] | length == 0)' <<<"$p2" >/dev/null && pass "journal: -u docker.service returns Docker's lines and systemd's own about the unit ($(jq '.entries | length' <<<"$p2"))" || miss "unit filter: $(jq -c '[.entries[].unit] | unique' <<<"$p2")"
  local bootid
  bootid=$(tr -d - </proc/sys/kernel/random/boot_id)
  p2=$(get "/api/yard/host/logs?limit=30&boot=true")
  jq -e --arg b "$bootid" '(.entries | length > 0) and ([.entries[] | select(.boot != $b)] | length == 0)' <<<"$p2" >/dev/null && pass "journal: boot=true is this boot only" || miss "boot filter: $(jq -c '[.entries[].boot] | unique' <<<"$p2") vs $bootid"
  p2=$(get "/api/yard/host/logs?limit=50&q=$needle&since=$(($(date +%s) + 60))")
  jq -e '.entries | length == 0' <<<"$p2" >/dev/null && pass "journal: since in the future finds nothing" || miss "since filter ignored"
  [ "$(code_of GET "/api/yard/host/logs?limit=5000")" = 400 ] && pass "journal: a limit over 1000 is a 400" || miss "limit=5000 accepted"
  [ "$(code_of GET "/api/yard/host/logs?unit=$(q '--vacuum-size=1M')")" != 200 ] && pass "journal: an option smuggled in as a unit name is refused" || miss "unit '--vacuum-size=1M' accepted"
  local sse=/tmp/host-sse.out needle2="live$(date +%s)$RANDOM"
  : >"$sse"
  curl -sk -N --max-time 14 -H "Authorization: $token" "$base/api/yard/host/logs/stream?q=$needle2" >"$sse" 2>&1 &
  local cpid=$!
  sleep 4
  logger -t "$tag" "$needle2 arrives"
  wait "$cpid" || true
  grep -q '^event: log' "$sse" && grep -q "$needle2 arrives" "$sse" && pass "journal: the SSE stream delivers a line written after it opened" || miss "stream: $(head -c 300 "$sse")"
  ! grep -q "$needle line" "$sse" && pass "journal: and starts from now (no old lines)" || miss "stream replayed old lines"

  # Services.
  local listed want
  listed=$(get /api/yard/host/services | jq -r '.[].unit' | sort | tr '\n' ' ')
  want=
  for unit in docker smbd nmbd wsdd2 tailscaled ssh avahi-daemon; do
    systemctl cat "$unit.service" >/dev/null 2>&1 && want="$want$unit.service "
  done
  [ "$(tr ' ' '\n' <<<"$want" | sort | tr '\n' ' ' | sed 's/^ //')" = "$(sed 's/^ //' <<<"$listed")" ] || [ "$(tr ' ' '\n' <<<"$want" | grep . | sort | tr '\n' ' ')" = "$listed" ] &&
    pass "services: exactly the installed ones are listed ($listed)" || miss "services listed '$listed', installed '$want'"
  if ! systemctl cat wsdd2.service >/dev/null 2>&1; then
    [ "$(code_of POST /api/yard/host/services/wsdd2.service/restart '{}')" = 404 ] && pass "services: the missing wsdd2 is hidden and answers 404" || miss "wsdd2 not hidden"
  fi
  [ "$(code_of POST /api/yard/host/services/cron.service/restart '{}')" = 404 ] && pass "services: a unit that is not on the list is 404" || miss "cron.service restartable"
  local restarted=0
  for unit in $(get /api/yard/host/services | jq -r '.[] | select(.restartWarning == null) | .unit'); do
    local before after
    restarted=$((restarted + 1))
    before=$(systemctl show -p ActiveEnterTimestampMonotonic --value "$unit")
    r=$(send POST "/api/yard/host/services/$unit/restart" '{}')
    sleep 2
    after=$(systemctl show -p ActiveEnterTimestampMonotonic --value "$unit")
    if [ "$(systemctl show -p ConditionResult --value "$unit")" = no ] && [ "$(systemctl is-active "$unit")" != active ]; then
      # e.g. Debian's nmbd has ExecCondition=is-configured, which skips it when smb.conf says "disable netbios = yes"
      note "services: $unit was asked to start and the host skipped it (its start condition is unmet here); not a failure of Yard"
    elif [ "$before" != "$after" ] && [ "$(systemctl is-active "$unit")" = active ]; then pass "services: $unit restarted and is active again"; else miss "services: $unit: before $before after $after, answer $(head -c 200 <<<"$r")"; fi
  done
  # One record per restart Yard did above; how many units that is depends on what the earlier sections installed (samba, avahi), so it is counted, not assumed.
  [ "$restarted" -gt 0 ] && [ "$(audit_count unit.restart)" -ge "$restarted" ] && pass "audit has unit.restart ($restarted restarts, $(audit_count unit.restart) records)" || miss "unit.restart audit: $restarted restarts, $(audit_count unit.restart) records"
  all_healthy && pass "services: every container is still healthy" || { sleep 20; all_healthy && pass "services: every container is healthy (after a pause)" || miss "a container is unhealthy after the restarts"; }

  # Hardware.
  local h
  h=$(get /api/yard/host/hardware)
  [ "$(jq .cpu.threads <<<"$h")" = "$(nproc --all)" ] && pass "hardware: $(jq -r .cpu.model <<<"$h"), $(jq .cpu.cores <<<"$h") cores, $(jq .cpu.threads <<<"$h") threads (nproc agrees)" || miss "cpu threads $(jq .cpu.threads <<<"$h") vs nproc $(nproc --all)"
  [ "$(( $(jq .memory.total <<<"$h") / 1048576 ))" = "$(awk '/MemTotal/ {print int($2 / 1024)}' /proc/meminfo)" ] && pass "hardware: memory $(jq .memory.total <<<"$h") bytes matches /proc/meminfo" || miss "memory total differs from /proc/meminfo"
  local d
  for d in $(jq -r '.disks[].path' <<<"$h"); do [ -b "$d" ] || { miss "hardware: disk $d is not a block device"; continue; }; done
  pass "hardware: $(jq '.disks | length' <<<"$h") disks, all block devices"
  if [ -d /dev/dri ]; then
    jq -e '[.gpus[] | select(.nodes | length > 0)] | length > 0' <<<"$h" >/dev/null && pass "hardware: a GPU lists its /dev/dri nodes" || miss "/dev/dri exists but no GPU lists nodes"
  else
    jq -e '[.gpus[] | select(.nodes | length > 0)] | length == 0' <<<"$h" >/dev/null && pass "hardware: no /dev/dri, so no GPU lists nodes ($(jq '.gpus | length' <<<"$h") display devices: $(jq -r '[.gpus[].driver] | join(",")' <<<"$h"))" || miss "GPU nodes listed without /dev/dri"
  fi
  local hw_temps=0 t
  for t in /sys/class/hwmon/hwmon*/temp*_input; do [ -e "$t" ] && hw_temps=$((hw_temps + 1)); done
  if [ "$hw_temps" -gt 0 ]; then
    [ "$(jq '.sensors.temps | length' <<<"$h")" -gt 0 ] && pass "hardware: $(jq '.sensors.temps | length' <<<"$h") temperature sensors" || miss "hwmon has $hw_temps temp inputs, Yard lists none"
  else
    [ "$(jq '.sensors.temps | length' <<<"$h")" = 0 ] && pass "hardware: hwmon has no temperature inputs here and Yard lists none" || miss "sensors listed without hwmon inputs"
  fi

  # Network and ports. Files for every config source are planted for dummy interfaces; Yard only reads them.
  net_cleanup
  ip link add vmdummy0 type dummy && ip link add vmdummy1 type dummy && ip link add vmdummy2 type dummy
  ip addr add 10.99.0.2/24 dev vmdummy0
  for i in vmdummy0 vmdummy1 vmdummy2; do ip link set "$i" up; done
  mkdir -p /etc/netplan /etc/network/interfaces.d /etc/systemd/network /etc/NetworkManager/system-connections
  printf 'network:\n  version: 2\n  renderer: networkd\n  ethernets:\n    vmdummy0:\n      addresses: [10.99.0.2/24]\n      routes:\n        - to: default\n          via: 10.99.0.1\n      nameservers:\n        addresses: [10.99.0.1]\n' >/etc/netplan/90-yardvm.yaml
  chmod 600 /etc/netplan/90-yardvm.yaml
  printf '[Match]\nName=vmdummy1\n\n[Network]\nDHCP=yes\n' >/etc/systemd/network/90-yardvm.network
  printf '[connection]\nid=yardvm\ntype=ethernet\ninterface-name=vmdummy2\n\n[ipv4]\nmethod=auto\n\n[ipv6]\nmethod=auto\n' >/etc/NetworkManager/system-connections/yardvm.nmconnection
  chmod 600 /etc/NetworkManager/system-connections/yardvm.nmconnection
  local n
  n=$(get /api/yard/host/network)
  jq -e '.readOnly == true' <<<"$n" >/dev/null && pass "network: read only" || miss "network is not read only"
  diff <(ip -o link show | awk -F': ' '{print $2}' | sed 's/@.*//' | grep -v '^veth' | sort) <(jq -r '.interfaces[].name' <<<"$n" | sort) >/dev/null && pass "network: the same interfaces as ip link (veth left out)" || miss "interfaces differ: $(jq -r '[.interfaces[].name] | join(" ")' <<<"$n")"
  jq -e --arg ip "$ip" '[.interfaces[] | select(.default) | select(.addresses | map(startswith($ip + "/")) | any)] | length == 1' <<<"$n" >/dev/null && pass "network: the default interface carries $ip" || miss "default interface/address wrong"
  [ "$(jq -r '.defaultRoutes[0].gateway' <<<"$n")" = "$(ip -4 route show default | awk '{print $3; exit}')" ] && pass "network: default route via $(jq -r '.defaultRoutes[0].gateway' <<<"$n")" || miss "default route differs from ip route"
  jq -e '.interfaces[] | select(.name == "vmdummy0") | .config | .source == "netplan" and .method == "static" and (.addresses | index("10.99.0.2/24") != null) and .gateway == "10.99.0.1"' <<<"$n" >/dev/null && pass "network: a netplan interface is static with its address and gateway" || miss "netplan config: $(jq -c '.interfaces[] | select(.name == "vmdummy0") | .config' <<<"$n")"
  jq -e '.interfaces[] | select(.name == "vmdummy1") | .config | .source == "networkd" and .method == "dhcp"' <<<"$n" >/dev/null && pass "network: a networkd interface is DHCP" || miss "networkd config: $(jq -c '.interfaces[] | select(.name == "vmdummy1") | .config' <<<"$n")"
  jq -e '.interfaces[] | select(.name == "vmdummy2") | .config | .source == "networkmanager" and .method == "dhcp"' <<<"$n" >/dev/null && pass "network: a NetworkManager interface is DHCP" || miss "NetworkManager config: $(jq -c '.interfaces[] | select(.name == "vmdummy2") | .config' <<<"$n")"
  if [ -f /etc/network/interfaces ] || [ -d /etc/network/interfaces.d ]; then
    printf 'auto vmdummy0\niface vmdummy0 inet static\n    address 10.99.0.3/24\n    gateway 10.99.0.1\n' >/etc/network/interfaces.d/yardvm
    grep -q 'interfaces.d' /etc/network/interfaces 2>/dev/null || note "/etc/network/interfaces does not source interfaces.d: $(head -c 100 /etc/network/interfaces 2>/dev/null)"
    n=$(get /api/yard/host/network)
    jq -e '.interfaces[] | select(.name == "vmdummy0") | .config | .source == "netplan"' <<<"$n" >/dev/null && pass "network: an interface in netplan and ifupdown takes netplan first" || miss "precedence: $(jq -c '.interfaces[] | select(.name == "vmdummy0") | .config' <<<"$n")"
    rm -f /etc/netplan/90-yardvm.yaml
    n=$(get /api/yard/host/network)
    jq -e '.interfaces[] | select(.name == "vmdummy0") | .config | .source == "ifupdown" and .method == "static"' <<<"$n" >/dev/null && pass "network: an ifupdown interface is static" || miss "ifupdown config: $(jq -c '.interfaces[] | select(.name == "vmdummy0") | .config' <<<"$n")"
  fi
  note "network managers here: netplan $(command -v netplan >/dev/null && echo installed || echo absent), networkd $(systemctl is-active systemd-networkd), NetworkManager $(systemctl is-active NetworkManager 2>&1 | head -n 1), ifupdown $([ -x /sbin/ifup ] && echo installed || echo absent)"
  note "dns: $(jq -c '.dns' <<<"$n") from $(jq -r .dnsSource <<<"$n"); resolv.conf: $(ls -l /etc/resolv.conf | awk '{print $9, $10, $11}')"
  jq -e '(.dns | length) > 0' <<<"$n" >/dev/null && pass "network: DNS servers are found (also through the absolute resolv.conf link)" || miss "no DNS servers found"
  net_cleanup
  [ "$(code_of POST /api/yard/host/network '{}')" != 200 ] && pass "network: there is no endpoint that changes anything" || miss "POST /host/network answered 200"

  docker rm -f vm-host-port >/dev/null 2>&1 || true
  docker run -d --name vm-host-port --label com.docker.compose.project=hostport -p 18555:80 "${BUSYBOX:-busybox:1.37.0}" httpd -f -p 80 >/dev/null
  sleep 2
  local pt
  pt=$(get /api/yard/host/ports)
  jq -e '[.[] | select(.port == 18555 and .container == "vm-host-port" and .process == "docker-proxy")] | length >= 1' <<<"$pt" >/dev/null && pass "ports: a published port is mapped to its container (docker-proxy -> vm-host-port)" || miss "published port: $(jq -c '[.[] | select(.port == 18555)]' <<<"$pt")"
  jq -e '[.[] | select(.container == "vm-host-port")] | length >= 1 and all(.app == "hostport")' <<<"$pt" >/dev/null && pass "ports: a container of a compose project carries its app (hostport)" || miss "app not mapped on the hostport container's port: $(jq -c '[.[] | select(.port == 18555)]' <<<"$pt")"
  if systemctl is-active --quiet smbd; then
    jq -e '[.[] | select(.port == 445 and .process == "smbd")] | length >= 1' <<<"$pt" >/dev/null && pass "ports: 445 is smbd" || miss "445 not mapped to smbd: $(jq -c '[.[] | select(.port == 445)]' <<<"$pt")"
  else
    echo "SKIP  ports: smbd is not running here (Samba comes with the first share, vm-storage.sh), so there is no port 445 to map."
  fi
  jq -e '[.[] | select(.port == 22)] | length >= 1' <<<"$pt" >/dev/null && pass "ports: 22 listed ($(jq -r '[.[] | select(.port == 22) | .process] | unique | join(",")' <<<"$pt"))" || miss "22 missing"
  jq -e '[.[] | select(.port == 2019 and .public == false)] | length >= 1' <<<"$pt" >/dev/null && pass "ports: a loopback-only socket is not public" || miss "2019 not marked non-public"
  local ssn api_ports missing_ports=
  for p in $(ss -H -ltn | awk '{print $4}' | sed 's/.*://' | sort -un); do
    jq -e --argjson p "$p" '[.[] | select(.port == $p)] | length >= 1' <<<"$pt" >/dev/null || missing_ports="$missing_ports $p"
  done
  [ -z "$missing_ports" ] && pass "ports: every TCP listener in ss is listed" || miss "listening in ss but not listed:$missing_ports"
  docker rm -f vm-host-port >/dev/null 2>&1

  # Docker's restart: confirm needed, and Yard reconnects with the apps back.
  local before_set
  [ "$(code_of POST /api/yard/host/services/docker.service/restart '{}')" = 409 ] && pass "services: restarting Docker without confirm is a 409" || miss "docker restart without confirm not refused"
  [ "$(code_of POST /api/yard/host/services/docker.service/restart '{"confirm":false}')" = 409 ] && pass "services: confirm:false is a 409 too" || miss "confirm:false accepted"
  before_set=$(docker ps --format '{{.Names}}' | sort | tr '\n' ' ')
  send POST /api/yard/host/services/docker.service/restart '{"confirm":true}' >/dev/null
  yard_up 300 && pass "services: Yard answers again after Docker restarted" || miss "Yard did not come back after the Docker restart"
  # every container that ran before runs again (one more may come up: a restart-always container that was stopped on this host)
  wait_for 300 sh -c "for c in $before_set; do docker ps --format '{{.Names}}' | grep -qx \"\$c\" || exit 1; done" && pass "services: the same containers run again after the Docker restart" || miss "containers after the restart: $(docker ps --format '{{.Names}}' | sort | tr '\n' ' ') wanted $before_set"
  wait_for 300 all_healthy && pass "services: and all are healthy" || miss "not all healthy after the Docker restart"
  [ "$(get /api/yard/apps | jq '(.apps // .) | length')" -gt 5 ] && pass "services: Yard lists its apps again (its Docker connection came back)" || miss "Yard lists no apps: $(get /api/yard/apps | head -c 150)"
}

# --- shell: the host shell as the admin, through the WebSocket ---------------------------------------------------------------

# vmshell is the WebSocket client vm.sh builds (backend/cmd/vmshell); VMSHELL points at it.
sec_shell() {
  echo "== shell"
  [ -x "${VMSHELL:-}" ] || fail "VMSHELL (the vmshell client) is not set: run this through vm.sh host"
  local pw="Vm-shell-pass-5" r secret name=vmshell5 id out main_token=$token codes
  # The Debian image has no sudo; a real server that gives an admin sudo has it.
  command -v sudo >/dev/null || DEBIAN_FRONTEND=noninteractive apt-get install -y -q sudo >/dev/null 2>&1
  # An admin whose Linux user is not on the server is refused with a 409 (the Yard admin of vm-smoke has only a name).
  if ! getent passwd "$LINUX_ADMIN" >/dev/null; then
    [ "$(code_of POST /api/yard/host/shell)" = 409 ] && pass "an admin without a Linux user ($LINUX_ADMIN) is refused with 409" || miss "ticket for $LINUX_ADMIN answered $(code_of POST /api/yard/host/shell)"
    "$VMSHELL" "$base" "$token" host 'id -un' >/dev/null 2>&1 && miss "a shell opened for an admin without a Linux user" || pass "and no shell opens for that admin"
  else
    note "$LINUX_ADMIN has a Linux user here: the refusal of an admin without one is covered by the unit tests"
  fi

  # A real admin: a Linux user with sudo, signed in with a password and a code.
  id=$(get /api/yard/people | jq -r --arg n "$name" '(.people // .)[] | select(.linuxName == $n) | .id')
  if [ -n "$id" ]; then
    loginctl terminate-user "$name" 2>/dev/null || true
    wait_for 60 sh -c "! pgrep -u $name >/dev/null"
    send POST "/api/yard/people/$id/remove" "{\"confirm\":\"$name\"}" >/dev/null
    rm -rf "/home/$name"
  fi
  r=$(send POST /api/yard/people "$(jq -nc --arg n "$name" --arg p "$pw" '{linuxName:$n,name:"VM Shell",email:($n + "@yard-test.example"),role:"admin",password:$p,login:"sudo"}')")
  secret=$(jq -r '.totpSecret // empty' <<<"$r")
  [ -n "$secret" ] && pass "an admin with a Linux user and sudo ($name) is created" || fail "creating $name: $r"
  sign_in "$name" "$pw" "$secret" || fail "signing in as $name"
  [ "$(get /api/yard/me | jq -r .linuxName)" = "$name" ] && pass "signed in as $name" || miss "me is not $name"
  [ "$(code_of POST /api/yard/host/shell)" = 200 ] && pass "the host shell ticket is issued (200)" || miss "ticket answered $(code_of POST /api/yard/host/shell)"
  local opens_before closes_before
  opens_before=$(audit_count host.shell_open)
  closes_before=$(audit_count host.shell_close)
  out=$("$VMSHELL" "$base" "$token" host 'echo user=$(id -un); echo groups=$(id -Gn); echo host=$(hostname); echo init=$(cat /proc/1/comm); echo home=$HOME; echo term=$TERM; echo shell=$SHELL; echo parent=$(ps -o comm= -p $PPID); echo mounts=$(grep -c " /host " /proc/self/mountinfo); echo sudo=$(echo '"'$pw'"' | sudo -S -p "" id -u 2>&1 | tr -d "[:space:]")' 2>/tmp/host-shell.err) || { cat /tmp/host-shell.err >&2; miss "the host shell command failed: $out"; }
  note "$(tr '\n' ' ' <<<"$out")"
  [ "$(sed -n 's/^user=//p' <<<"$out" | tr -d '\r')" = "$name" ] && pass "the shell is the admin's own user, not root" || miss "user: $(sed -n 's/^user=//p' <<<"$out")"
  [ "$(sed -n 's/^groups=//p' <<<"$out" | tr -d '\r')" = "$(id -Gn "$name")" ] && grep -qw sudo <<<"$(sed -n 's/^groups=//p' <<<"$out")" && pass "with the admin's own groups, sudo among them ($(id -Gn "$name"))" || miss "groups: $(sed -n 's/^groups=//p' <<<"$out") vs $(id -Gn "$name")"
  [ "$(sed -n 's/^host=//p' <<<"$out" | tr -d '\r')" = "$(hostname)" ] && [ "$(sed -n 's/^init=//p' <<<"$out" | tr -d '\r')" = systemd ] && pass "in the host's namespaces (host name $(hostname), PID 1 is systemd)" || miss "namespaces: $(grep -E '^(host|init)=' <<<"$out" | tr '\n' ' ')"
  [ "$(sed -n 's/^home=//p' <<<"$out" | tr -d '\r')" = "/home/$name" ] && pass "home is /home/$name" || miss "home: $(sed -n 's/^home=//p' <<<"$out")"
  [ "$(sed -n 's/^term=//p' <<<"$out" | tr -d '\r')" = xterm-256color ] && pass "TERM is xterm-256color" || miss "TERM: $(sed -n 's/^term=//p' <<<"$out")"
  [ "$(sed -n 's/^sudo=//p' <<<"$out" | tr -d '\r')" = 0 ] && pass "sudo works for the admin with their password (id -u is 0)" || miss "sudo: $(sed -n 's/^sudo=//p' <<<"$out")"
  [ "$(sed -n 's/^mounts=//p' <<<"$out" | tr -d '\r')" = 0 ] && pass "the shell does not see Yard's /host mount (not in the container)" || miss "the shell is inside Yard's container"
  [ "$(audit_count host.shell_open)" -gt "$opens_before" ] && [ "$(audit_count host.shell_close)" -gt "$closes_before" ] && pass "audit has host.shell_open and host.shell_close" || miss "shell audit: open $opens_before->$(audit_count host.shell_open) close $closes_before->$(audit_count host.shell_close)"
  local closed
  closed=$(get "/api/yard/audit?limit=5&action=host.shell_close" | jq -c '.items[0]')
  jq -e --arg n "$name" '.target == "host:" + $n and .detail.reason == "exit"' <<<"$closed" >/dev/null && pass "the close record names host:$name and the reason (exit)" || miss "close record: $closed"
  get "/api/yard/audit?limit=200&action=host.run" | jq -e --arg n "$name" '[.items[] | select(.target == "login -f " + $n)] | length > 0' >/dev/null && pass "hostexec's own record of the run is login -f $name" || miss "no host.run record for login -f $name"
  if get "/api/yard/audit?limit=200" | grep -q 'B$((6\*7))B\|stty -echo'; then miss "keystrokes appear in the audit log"; else pass "no keystrokes in the audit log"; fi

  # While a shell is open the process list shows exactly `login -f <user>`: no -c, nothing else.
  ("$VMSHELL" "$base" "$token" host 'sleep 6' >/dev/null 2>&1 || true) &
  local bg=$! cmdline=
  for _ in $(seq 20); do
    cmdline=$(pgrep -xa nsenter | grep -- "login -f $name" | head -n 1 || true)
    [ -n "$cmdline" ] && break
    sleep 0.5
  done
  note "while open: $cmdline"
  [ "$cmdline" != "" ] && grep -qE "^[0-9]+ /usr/bin/nsenter --target 1 --mount --uts --ipc --net --pid -- /usr/bin/login -f $name$" <<<"$cmdline" && pass "the process is exactly nsenter into PID 1 running /usr/bin/login -f $name" || miss "unexpected command line: $cmdline"
  # (only this admin's logins count: a real host has others, e.g. "login -- jelle" from a console)
  if pgrep -xa login | grep -E -- " -c( |\$)| -f $name ." | grep -q .; then miss "a login with -c or extra options runs"; else pass "no login with -c or extra options runs"; fi
  # A ticket is for one shell and one use; a container ticket does not open the host shell.
  local tk
  tk=$(send POST /api/yard/host/shell)
  [ "$(jq -r .container <<<"$tk")" = host ] && [ "$(jq -r .socket <<<"$tk")" = /api/yard/host/shell/socket ] && pass "the ticket names the host shell's socket" || miss "ticket: $tk"
  wait "$bg" || true
  # No token is refused.
  [ "$(api -o /dev/null -w '%{http_code}' -X POST "$base/api/yard/host/shell")" = 401 ] && pass "without a token: 401" || miss "unauthenticated ticket not 401"
  # Clean up: the admin goes, the home folder stays on disk (Yard never deletes it), so remove it here.
  token=$main_token
  id=$(get /api/yard/people | jq -r --arg n "$name" '(.people // .)[] | select(.linuxName == $n) | .id')
  # logind keeps the user's systemd --user for a few seconds after the last session closes; userdel refuses while it runs.
  loginctl terminate-user "$name" 2>/dev/null || true
  wait_for 60 sh -c "! pgrep -u $name >/dev/null"
  r=$(send POST "/api/yard/people/$id/remove" "{\"confirm\":\"$name\"}")
  rm -rf "/home/$name"
  getent passwd "$name" >/dev/null && miss "$name is still a Linux user (remove answered: $r, id '$id')" || pass "the test admin is removed again"
}

# --- proxy: Yard recreates yard-proxy when its compose file differs from this build's ------------------------------------------

proxy_routes_ok() { # every route answers over HTTPS with Yard's CA (curl --resolve to the box's own address)
  local h code want=${1:-} bad=
  for h in $(curl -s localhost:2019/config/ | jq -r '[.. | objects | .host? // empty] | flatten | unique | .[]'); do
    code=$(curl -s --max-time 20 -k --resolve "$h:443:$ip" -o /dev/null -w '%{http_code}' "https://$h/" || true)
    case $code in 000 | 5??) bad="$bad $h=$code" ;; esac
  done
  [ -z "$bad" ] || { echo "$bad"; return 1; }
  [ -n "$want" ] || return 0
}

sec_proxy() {
  echo "== proxy"
  local f=/srv/yard/proxy/compose.yml want orig_image creates events=/tmp/host-proxy-events.txt h
  if ! docker image inspect "$(sed -n 's/^ *image: *//p' "$f" 2>/dev/null)" >/dev/null 2>&1; then
    echo "SKIP  proxy: the proxy image (ghcr.io/jessevl/yard-proxy) is not in this box's Docker; scripts/vm-qemu.sh loads it from a machine that has it. No check of this section ran."
    return 0
  fi
  orig_image=$(docker inspect -f '{{.Config.Image}}' yard-proxy)
  want=$(sed -n 's/^ *image: *//p' "$f")
  [ "$want" = "$orig_image" ] && pass "yard-proxy runs $orig_image, the image of this build's compose file" || miss "compose says $want, the container runs $orig_image"
  [ -z "$(proxy_routes_ok)" ] && pass "all routes answer over HTTPS before the change" || miss "routes before: $(proxy_routes_ok)"
  docker image inspect caddy:2.10.2 >/dev/null 2>&1 || docker pull -q caddy:2.10.2 >/dev/null
  cp "$f" /tmp/host-proxy-compose.orig
  : >"$events"
  docker events --filter type=container --filter label=com.docker.compose.project=yard-proxy --filter event=create --format '{{.Time}} {{.Action}}' >"$events" 2>&1 9>&- &
  local epid=$!
  sleep 1
  # An older box: its compose file and its running container are the previous Caddy, as an earlier Yard left them.
  sed -i 's#^\( *\)image: .*#\1image: caddy:2.10.2#' "$f"
  docker compose -p yard-proxy -f "$f" up -d >/tmp/host-proxy-old.log 2>&1 || { tail -n 5 /tmp/host-proxy-old.log >&2; fail "could not start the old proxy"; }
  [ "$(docker inspect -f '{{.Config.Image}}' yard-proxy)" = caddy:2.10.2 ] && pass "the box is made to look old: yard-proxy runs caddy:2.10.2 with the matching compose file" || fail "yard-proxy is $(docker inspect -f '{{.Config.Image}}' yard-proxy)"
  local t=$(date +%s)
  note "waiting for Yard to notice (its loop runs every 30 s)"
  if wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.Config.Image}}' yard-proxy 2>/dev/null)\" = '$orig_image' ] && [ \"\$(docker inspect -f '{{.State.Running}}' yard-proxy 2>/dev/null)\" = true ]"; then
    pass "yard-proxy runs $orig_image again, $(($(date +%s) - t)) s after the file went stale"
  else
    miss "yard-proxy is $(docker inspect -f '{{.Config.Image}} running={{.State.Running}}' yard-proxy 2>&1)"
  fi
  cmp -s "$f" /tmp/host-proxy-compose.orig && pass "Yard wrote its compose file back" || miss "the compose file was not repaired"
  sleep 45
  kill "$epid" 2>/dev/null || true
  creates=$(grep -c create "$events" || true)
  [ "$creates" = 2 ] && pass "exactly one recreate by Yard (2 create events: mine for the old box, one of Yard's, none after)" || miss "yard-proxy was created $creates times (2 expected): $(tr '\n' ';' <"$events")"
  local routes_bad
  routes_bad=$(proxy_routes_ok) && pass "all routes serve again over HTTPS ($(curl -s localhost:2019/config/ | jq -r '[.. | objects | .host? // empty] | flatten | unique | length') hosts)" || miss "routes after: $routes_bad"
  [ "$(docker inspect -f '{{.State.Running}}' yard-proxy)" = true ] && [ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' yard-proxy)" = unless-stopped ] && pass "restart policy kept (unless-stopped)" || miss "yard-proxy restart policy"
  docker rmi caddy:2.10.2 >/dev/null 2>&1 || true
}

# --- reboots: Power, Host updates and the scheduled restart; each has a -pre part that asks for the restart (WSL then ends the
# distro, because a logind reboot terminates a WSL instance instead of rebooting it) and a -post part that runs after vm.sh
# started the distro again, which is the boot: Yard's Resume starts the saved apps at Yard's next start. -----------------------

BEFORE=/var/lib/yard-vm/host-before.txt

state_set() { touch "$HOST_STATE"; sed -i "/^$1=/d" "$HOST_STATE"; printf '%s=%s\n' "$1" "$2" >>"$HOST_STATE"; }
state_get() { sed -n "s/^$1=//p" "$HOST_STATE" | tail -n 1; }

# snapshot_apps records every container but Yard's own: name|project|service|depends_on
snapshot_apps() {
  : >"$BEFORE"
  local c
  for c in $(docker ps -q); do
    docker inspect -f '{{.Name}}|{{index .Config.Labels "com.docker.compose.project"}}|{{index .Config.Labels "com.docker.compose.service"}}|{{index .Config.Labels "com.docker.compose.depends_on"}}' "$c" | sed 's#^/##' >>"$BEFORE"
  done
  sed -i '/^yard|/d;/^yard-proxy|/d' "$BEFORE"
}

# wait_forever blocks until the host ends the distro (the exec is killed with it); a script that gets here after 6 minutes failed.
wait_for_reboot() {
  note "waiting for the host to go down ($1)"
  for _ in $(seq 72); do sleep 5; done
  fail "the host did not go down within 6 minutes of $1"
}

pre_checks() { # pre_checks <what>: a healthy box with nothing running that a restart would cut off
  yard_up 60 || fail "Yard does not answer"
  wait_for 300 all_healthy && pass "$1: every container is healthy before the restart" || fail "a container is unhealthy before the restart"
  local busy
  busy=$(get /api/yard/host/power | jq -c .busy)
  [ "$busy" = '[]' ] && pass "$1: nothing is running that a restart would cut off" || fail "busy before the restart: $busy"
  [ -z "$(get /api/yard/host/power | jq -r '.pending // empty')" ] && pass "$1: no apps are waiting to be started" || fail "pending apps before the restart"
  snapshot_apps
  note "$(wc -l <"$BEFORE") containers recorded"
  state_set T0 "$(date +%s)"
  state_set BOOT_ID "$(boot_marker)"
  state_set BEFORE_COUNT "$(wc -l <"$BEFORE")"
}

# stopped_count: how many containers the job log says it stopped (not the "Stopping apps before" line)
stopped_count() { grep ' Stopping ' <<<"$1" | grep -vcE 'Stopping apps|Stopping the apps'; }

# post_checks <what> <job id>: the boot happened and everything is back
post_checks() {
  local what=$1 t0 boot n deadline jid log name proj dep dsvc ok order
  t0=$(state_get T0)
  yard_up 300 || fail "Yard does not answer after the restart"
  pass "$what: Yard answers after the boot"
  [ "$(boot_marker)" != "$(state_get BOOT_ID)" ] && pass "$what: it was a real boot (a new boot id)" || miss "$what: same boot id"
  # Resume: the list is cleared when every saved container was started and waited for.
  note "waiting for Resume to finish (it waits up to 5 minutes for each container)"
  wait_for 1200 sh -c "[ -z \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/host/power | jq -r '.pending // empty')\" ]" && pass "$what: Resume finished, nothing is waiting to be started" || miss "$what: apps are still pending"
  n=0
  while IFS='|' read -r name _; do
    [ -n "$name" ] || continue
    if wait_for 600 sh -c "case \"\$(docker inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' $name 2>/dev/null)\" in 'running healthy' | 'running ') exit 0 ;; esac; exit 1"; then n=$((n + 1)); else miss "$what: $name is not running and healthy: $(docker inspect -f '{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{end}}' "$name" 2>&1)"; fi
  done <"$BEFORE"
  [ "$n" = "$(wc -l <"$BEFORE")" ] && pass "$what: all $n app containers are running, healthy where they have a check" || miss "$what: only $n of $(wc -l <"$BEFORE") are back"
  [ "$(docker inspect -f '{{.State.Running}}' yard-proxy)" = true ] && pass "$what: yard-proxy is running" || miss "$what: yard-proxy is down"
  # The job log: apps stopped in reverse dependency order, once each.
  jid=$2
  if [ -z "$jid" ]; then
    note "$what: this restart has no job (the scheduler calls Power directly), so there is no job log to read the stop order from"
  else
  log=$(job_log "$jid")
  note "job $jid: $(jq -r '.status + " " + .created + " -> " + .finished' <<<"$(get "/api/yard/jobs/$jid")")"
  [ "$(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")" = succeeded ] && pass "$what: the restart job succeeded" || miss "$what: job status $(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")"
  [ "$(stopped_count "$log")" = "$(($(wc -l <"$BEFORE") + ${STOP_EXTRA:-0}))" ] && pass "$what: the log stopped each of the $(wc -l <"$BEFORE") containers once" || miss "$what: $(stopped_count "$log") Stopping lines for $(wc -l <"$BEFORE") containers"
  grep -q 'asking the host to restart' <<<"$log" && pass "$what: the log says it asked the host to restart" || miss "$what: no 'asking the host' line"
  order=$(sed -n 's/^[^ ]* Stopping //p' <<<"$log")
  ok=1
  while IFS='|' read -r name proj dsvc dep; do
    [ -n "$dep" ] || continue
    for d in $(tr ',' '\n' <<<"$dep" | cut -d: -f1); do
      # the container of service $d in the same project
      local dc
      dc=$(awk -F'|' -v p="$proj" -v s="$d" '$2 == p && $3 == s {print $1}' "$BEFORE" | head -n 1)
      [ -n "$dc" ] || continue
      local a b
      a=$(grep -nx "$name" <<<"$order" | cut -d: -f1 || true)
      b=$(grep -nx "$dc" <<<"$order" | cut -d: -f1 || true)
      if [ -n "$a" ] && [ -n "$b" ] && [ "$a" -gt "$b" ]; then ok=0; miss "$what: $name was stopped after $dc, which it depends on"; fi
    done
  done <"$BEFORE"
  [ "$ok" = 1 ] && pass "$what: every container stopped before the ones it depends on ($(grep -c '|.*|.*|.' "$BEFORE") with dependencies)" || true
  fi
  # Started once: the activity feed has one container.start per saved container since the request.
  local starts dup=
  starts=$(get "/api/yard/activity?limit=200" | jq -r --argjson t0 "$t0" '.items[] | select(.kind == "container.start") | select((.created | sub(" "; "T") | sub("[.][0-9]+Z$"; "Z") | fromdateiso8601) > $t0) | .title' | sort | uniq -c)
  while IFS='|' read -r name _; do
    [ -n "$name" ] || continue
    local short=${name%-[0-9]*} c
    c=$(awk -v t="$short started" '{ n = $1; $1 = ""; sub(/^ /, ""); if ($0 == t) print n }' <<<"$starts" | head -n 1)
    [ "${c:-0}" -gt 1 ] && dup="$dup $name($c)"
  done <"$BEFORE"
  [ -z "$dup" ] && pass "$what: no container was started twice (activity feed)" || miss "$what: started more than once:$dup"
  get "/api/yard/activity?limit=100" | jq -e '[.items[] | select(.kind == "host.apps_started")][0] | .title' >/dev/null && pass "$what: the activity feed has 'apps started again' ($(get "/api/yard/activity?limit=100" | jq -r '[.items[] | select(.kind == "host.apps_started")][0].title'))" || miss "$what: no host.apps_started entry"
  [ "$(audit_count host.power)" -ge 1 ] && [ "$(audit_count host.reboot)" -ge 1 ] && pass "$what: audit has host.power and host.reboot" || miss "$what: audit missing host.power or host.reboot"
}

# --- power: Power, with the server's name typed -----------------------------------------------------------------------------

sec_power_pre() {
  echo "== power-pre"
  pre_checks power
  local name
  name=$(hostname_now)
  [ "$(code_of POST /api/yard/host/power/restart '{"confirm":"wrong-name"}')" = 400 ] && pass "power: a wrong name is a 400 and nothing is stopped" || miss "wrong name not refused"
  [ "$(docker ps -q | wc -l)" -ge "$(state_get BEFORE_COUNT)" ] && pass "power: every container still runs after the refusal" || miss "a wrong name stopped containers"
  [ "$(code_of POST /api/yard/host/power/restart '{}')" = 400 ] && pass "power: no name is a 400" || miss "empty confirm accepted"
  local r
  r=$(send POST /api/yard/host/power/restart "{\"confirm\":\"$(tr a-z A-Z <<<"$name")\"}")
  jq -e '.kind == "host.restart"' <<<"$r" >/dev/null && pass "power: the name in capitals is accepted: job $(jq -r .jobId <<<"$r")" || fail "power restart: $r"
  state_set POWER_JOB "$(jq -r .jobId <<<"$r")"
  sleep 5
  # The saved list carries the boot marker (kernel boot id / PID 1 start time) of the boot it was saved in.
  local want_marker pend
  want_marker="$(cat /proc/sys/kernel/random/boot_id)/$(boot_marker)"
  pend=$(get /api/yard/host/power | jq -c '.pending // empty')
  if [ -n "$pend" ] && [ "$(jq -r .boot <<<"$pend")" = "$want_marker" ]; then
    pass "power: the saved list carries this boot's marker ($want_marker) and $(jq '.containers | length' <<<"$pend") containers"
  else
    miss "power: no saved list with the boot marker $want_marker: $(head -c 300 <<<"$pend")"
  fi
  # Power's own jobs share one lane, so a second restart is queued behind the first (202) rather than refused; it never runs, the
  # host is gone by then and the next Yard marks it "restarted before this ran".
  case "$(code_of POST /api/yard/host/power/restart "{\"confirm\":\"$name\"}")" in
  409) pass "power: a second restart while one runs is refused (409)" ;;
  202) note "power: a second restart while one runs is queued behind it (202), not refused" ;;
  *) miss "power: a second restart answered something else" ;;
  esac
  wait_for_reboot "Power"
}

sec_power_post() {
  echo "== power-post"
  post_checks power "$(state_get POWER_JOB)"
  local jid
  jid=$(state_get POWER_JOB)
  [ "$(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")" = succeeded ] && pass "power: the job of the request ($jid) is recorded as succeeded" || miss "power: job $jid is $(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")"
  [ -z "$(get /api/yard/alerts | jq -r '.[] | select(.key == "host-restart:apps") | .key')" ] && pass "power: no host-restart:apps alert (everything came back)" || miss "power: the host-restart:apps alert is open"
}

# --- Host updates: the word `restart`, with a deliberately broken app ----------------------------------------------------------

BROKEN_COMPOSE='services:
  web:
    image: busybox:1.37.0
    command: ["sleep", "86400"]
    healthcheck:
      test: ["CMD", "false"]
      interval: 5s
      timeout: 2s
      retries: 1
'
FIXED_COMPOSE='services:
  web:
    image: busybox:1.37.0
    command: ["sleep", "86400"]
    healthcheck:
      test: ["CMD", "true"]
      interval: 5s
      timeout: 2s
      retries: 1
'

deploy_app() { # deploy_app <slug> <compose text>
  local slug=$1 compose analysis created id job
  compose=$(jq -Rs . <<<"$2")
  analysis=$(send POST /api/yard/apps/analyze "{\"compose\":$compose,\"env\":[],\"slug\":\"$slug\"}")
  [ "$(jq -r .analysis.valid <<<"$analysis")" = true ] || fail "analysis of $slug: $(jq -c '.analysis.errors' <<<"$analysis")"
  created=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":[],\"folders\":[]}")
  id=$(jq -r '.job.id // empty' <<<"$created")
  [ -n "$id" ] || fail "creating $slug: $created"
  # Yard waits for the app to be healthy; the broken one never is, so its deploy ends failed with the container left running.
  job=$(wait_job "$id" 300) || { grep -q unhealthy <<<"$(jq -r .error <<<"$job")$(job_log "$id")" || fail "deploy of $slug ended $(jq -r .status <<<"$job"): $(jq -r .error <<<"$job")"; }
}

remove_app() { # remove_app <slug>
  local id
  id=$(send DELETE "/api/yard/apps/$1" "{\"deleteData\":true,\"confirm\":\"$1\"}" | jq -r '.job.id // empty')
  [ -n "$id" ] && wait_job "$id" 120 >/dev/null || true
}

sec_hu_pre() {
  echo "== hu-pre"
  remove_app hostbroken
  pre_checks host-updates
  deploy_app hostbroken "$BROKEN_COMPOSE"
  # The check never passes: the container runs but is not healthy, so a restart cannot bring it back healthy.
  wait_for 60 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' hostbroken-web-1)\" = unhealthy ]" && pass "host-updates: the broken app (hostbroken) runs and is unhealthy" || fail "hostbroken is not unhealthy: $(docker inspect -f '{{.State.Health.Status}}' hostbroken-web-1)"
  snapshot_apps
  state_set BEFORE_COUNT "$(wc -l <"$BEFORE")"
  [ "$(code_of POST /api/yard/host/updates/restart '{"confirm":"nope"}')" = 400 ] && pass "host-updates: a wrong word is a 400" || miss "wrong word accepted"
  [ "$(code_of POST /api/yard/host/updates/restart '{}')" = 400 ] && pass "host-updates: no word is a 400" || miss "empty word accepted"
  [ "$(docker ps -q | wc -l)" -ge "$(state_get BEFORE_COUNT)" ] && pass "host-updates: the refusals stopped nothing" || miss "a refused restart stopped containers"
  local r
  r=$(send POST /api/yard/host/updates/restart '{"confirm":"RESTART","warnShares":false}')
  jq -e '.kind == "host.restart"' <<<"$r" >/dev/null && pass "host-updates: 'RESTART' is accepted: job $(jq -r .jobId <<<"$r")" || fail "restart: $r"
  state_set HU_JOB "$(jq -r .jobId <<<"$r")"
  wait_for_reboot "Host updates"
}

sec_hu_post() {
  echo "== hu-post"
  # The broken app delays the apps after it by 5 minutes (Resume waits for each), so post_checks cannot demand a healthy
  # hostbroken: it is taken out of the list first and judged separately below.
  STOP_EXTRA=1 # the log also stopped hostbroken-web-1, which is taken out of the list below
  grep -v '^hostbroken-web-1|' "$BEFORE" >"$BEFORE.rest" || true
  mv "$BEFORE.rest" "$BEFORE"
  post_checks host-updates "$(state_get HU_JOB)"
  local jid alert
  jid=$(state_get HU_JOB)
  [ "$(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")" = succeeded ] && pass "host-updates: the job of the request ($jid) is recorded as succeeded" || miss "host-updates: job $jid is $(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")"
  alert=$(get "/api/yard/alerts?state=open" | jq -c '[.[] | select(.key == "host-restart:apps")][0] // empty')
  if [ -z "$alert" ]; then wait_for 60 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/alerts?state=open' | jq -e '[.[] | select(.key == \"host-restart:apps\")] | length > 0'" && alert=$(get "/api/yard/alerts?state=open" | jq -c '[.[] | select(.key == "host-restart:apps")][0] // empty'); fi
  [ -n "$alert" ] && pass "host-updates: the alert host-restart:apps is open ($(jq -r '.level + ": " + .title' <<<"$alert"))" || miss "host-updates: no host-restart:apps alert"
  jq -e '.level == "failed" and .link == "/apps" and (.detail | contains("hostbroken-web-1"))' <<<"${alert:-null}" >/dev/null && pass "host-updates: it is level failed, links to /apps and names hostbroken-web-1" || miss "alert content: $alert"
  get "/api/yard/activity?limit=100" | jq -e '[.items[] | select(.kind == "host.apps_started")][0] | .level == "watch"' >/dev/null && pass "host-updates: the 'apps started' entry is watch level and says how many did not come back" || miss "host.apps_started is not watch level"
  # Fix the app: the alert resolves by itself.
  local compose red id
  compose=$(jq -Rs . <<<"$FIXED_COMPOSE")
  red=$(send PUT /api/yard/apps/hostbroken/compose "{\"compose\":$compose,\"env\":[],\"folders\":[]}")
  id=$(jq -r '.job.id // .jobId // empty' <<<"$red")
  [ -n "$id" ] && wait_job "$id" 300 >/dev/null
  wait_for 120 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' hostbroken-web-1)\" = healthy ]" && pass "host-updates: the app is fixed and healthy" || miss "hostbroken is not healthy after the fix: $red"
  wait_for 180 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/alerts?state=open' | jq -e '[.[] | select(.key == \"host-restart:apps\")] | length == 0'" && pass "host-updates: the alert resolves once the app is healthy" || miss "host-restart:apps stays open after the fix"
  remove_app hostbroken
  docker inspect hostbroken-web-1 >/dev/null 2>&1 && miss "hostbroken is still there" || pass "host-updates: the broken app is removed again"
}

# --- sched: a scheduled restart waits while a backup runs and then runs once ---------------------------------------------------

BUSY_SRC=/var/lib/vm-backups/hostbig
BUSY_REPO=/var/lib/vm-backups/hostrepo

sched_cleanup() { # the backup that keeps the box busy, and its data
  local j d
  for j in $(get /api/yard/backups/jobs | jq -r '.jobs[] | select(.name | startswith("Busy test")) | .id'); do send DELETE "/api/yard/backups/jobs/$j" >/dev/null; done
  for d in $(get /api/yard/backups/destinations | jq -r '.destinations[] | select(.name == "Busy test") | .id'); do send DELETE "/api/yard/backups/destinations/$d" >/dev/null; done
  rm -rf "$BUSY_SRC" "$BUSY_REPO"
}

sec_sched_pre() {
  echo "== sched-pre"
  sched_cleanup
  pre_checks scheduled
  mkdir -p "$BUSY_SRC" "$BUSY_REPO"
  dd if=/dev/urandom of="$BUSY_SRC/blob" bs=1M count=4096 status=none
  local r dest job jobid jobid2 when sched_time t_sched
  r=$(send POST /api/yard/backups/destinations "$(jq -nc --arg p "$BUSY_REPO" '{name:"Busy test",kind:"local",config:{path:$p}}')")
  dest=$(get /api/yard/backups/destinations | jq -r '.destinations[] | select(.name == "Busy test") | .id')
  [ -n "$dest" ] || fail "backup destination: $r"
  r=$(send POST /api/yard/backups/jobs "$(jq -nc --arg s "$BUSY_SRC" --arg d "$dest" '{name:"Busy test",enabled:true,sources:{apps:[],folders:[$s],settings:false},destinations:[$d],schedule:{kind:"daily",time:"05:30"},retention:{daily:1,weekly:0,monthly:0},dumpMode:"auto"}')")
  jobid=$(get /api/yard/backups/jobs | jq -r '.jobs[] | select(.name == "Busy test") | .id')
  [ -n "$jobid" ] || fail "backup job: $r"
  # A second job over the same data: one starts while the other still runs, so the box is never idle between two runs.
  send POST /api/yard/backups/jobs "$(jq -nc --arg s "$BUSY_SRC" --arg d "$dest" '{name:"Busy test 2",enabled:true,sources:{apps:[],folders:[$s],settings:false},destinations:[$d],schedule:{kind:"daily",time:"05:40"},retention:{daily:1,weekly:0,monthly:0},dumpMode:"auto"}')" >/dev/null
  jobid2=$(get /api/yard/backups/jobs | jq -r '.jobs[] | select(.name == "Busy test 2") | .id')
  [ -n "$jobid2" ] || fail "second backup job"
  # One calendar day never restarts twice (lastRun). When a run of this suite already used today up, the host is moved to a time zone
  # where it is tomorrow already, and put back afterwards.
  if [ "$(get /api/yard/host/power | jq -r '.schedule.lastRun')" = "$(date +%F)" ]; then
    state_set TZ_RESTORE "$(get /api/yard/host/system | jq -r .timezone)"
    send PUT /api/yard/host/system '{"timezone":"Pacific/Auckland"}' >/dev/null
    wait_for 20 sh -c '[ "$(date +%Z)" = NZDT ] || [ "$(date +%Z)" = NZST ]' || fail "the host's clock did not move to Pacific/Auckland: $(date)"
    note "lastRun is today ($(date +%F)): the host is in Pacific/Auckland for this test, where it is $(date +%F)"
  fi
  # The schedule: a few minutes ahead, in the host's time zone.
  sched_time=$(date -d '+3 minutes' +%H:%M)
  t_sched=$(date -d "today $sched_time" +%s)
  r=$(send PUT /api/yard/host/power/schedule "{\"enabled\":true,\"time\":\"$sched_time\",\"days\":[]}")
  jq -e '.schedule.enabled == true and .schedule.time == "'"$sched_time"'"' <<<"$r" >/dev/null && pass "scheduled: the restart is set for $sched_time" || fail "schedule: $r"
  [ "$(code_of PUT /api/yard/host/power/schedule '{"enabled":true,"time":"25:99","days":[]}')" = 400 ] && pass "scheduled: a bad time is a 400" || miss "bad time accepted"
  [ "$(code_of PUT /api/yard/host/power/schedule '{"enabled":true,"time":"04:00","days":[9]}')" = 400 ] && pass "scheduled: a bad weekday is a 400" || miss "bad weekday accepted"
  send PUT /api/yard/host/power/schedule "{\"enabled\":true,\"time\":\"$sched_time\",\"days\":[]}" >/dev/null
  state_set T0 "$(date +%s)"
  # Keep a backup running through the scheduled minute and the minutes after it.
  local runs=0 rj1= rj2= busy_seen=0 restarted= n0 st1 st2
  n0=$(audit_count host.power)
  note "keeping a backup running until $(date -d "@$((t_sched + 150))" +%H:%M:%S) (the scheduler checks every minute)"
  while [ "$(date +%s)" -lt $((t_sched + 150)) ]; do
    st1=none st2=none
    [ -n "$rj1" ] && st1=$(jq -r .status <<<"$(get "/api/yard/jobs/$rj1")")
    [ -n "$rj2" ] && st2=$(jq -r .status <<<"$(get "/api/yard/jobs/$rj2")")
    # touch makes restic read the 2 GB again, so a run takes a while instead of finishing in seconds
    if [ "$st1" != running ] && [ "$st1" != queued ] && { [ "$st2" = running ] || [ "$st2" = queued ] || [ -z "$rj1$rj2" ]; }; then
      touch "$BUSY_SRC/blob"
      rj1=$(jq -r '.jobId // empty' <<<"$(send POST "/api/yard/backups/jobs/$jobid/run" '{}')")
      [ -n "$rj1" ] && runs=$((runs + 1))
      [ -z "$rj2" ] && sleep 6 # stagger the two jobs so they do not end together
    elif [ "$st2" != running ] && [ "$st2" != queued ] && { [ "$st1" = running ] || [ "$st1" = queued ]; }; then
      touch "$BUSY_SRC/blob"
      rj2=$(jq -r '.jobId // empty' <<<"$(send POST "/api/yard/backups/jobs/$jobid2/run" '{}')")
      [ -n "$rj2" ] && runs=$((runs + 1))
    fi
    [ "$(jq -r '.busy | length' <<<"$(get /api/yard/host/power)")" -gt 0 ] && busy_seen=$((busy_seen + 1))
    if [ "$(audit_count host.power)" != "$n0" ] || [ "$(get /api/yard/host/power | jq -r '.schedule.lastRun')" = "$(date +%F)" ]; then restarted=1; break; fi
    sleep 1
  done
  [ -z "$restarted" ] && pass "scheduled: no restart while the backup ran ($runs runs, busy seen $busy_seen times), $(( $(date +%s) - t_sched )) s after the scheduled minute" || miss "scheduled: it restarted while a backup ran"
  [ "$(boot_marker)" = "$(state_get BOOT_ID)" ] && pass "scheduled: the box is still up" || miss "scheduled: the box rebooted"
  [ "$(get /api/yard/host/power | jq -r '.schedule.lastRun')" != "$(date +%F)" ] && pass "scheduled: lastRun is not today (the day is not used up)" || miss "scheduled: lastRun was set while busy"
  # Let the last backup finish, then the next tick restarts: wait for it.
  note "letting the last backup finish"
  wait_for 600 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/host/power | jq '.busy | length')\" = 0 ]" && pass "scheduled: the backup finished" || miss "scheduled: still busy after 10 minutes"
  local rid=
  for _ in $(seq 90); do
    if [ "$(audit_count host.power)" != "$n0" ]; then rid=1; break; fi
    sleep 2
  done
  [ -n "$rid" ] && pass "scheduled: the restart started after the backup finished (audit host.power: $(get '/api/yard/audit?limit=1&action=host.power' | jq -c '.items[0] | {actor,target,reason:.detail.reason,stopped:.detail.stopped}'))" || fail "the scheduled restart never started"
  wait_for_reboot "the scheduled restart"
}

sec_sched_post() {
  echo "== sched-post"
  post_checks scheduled ""
  local today n
  today=$(date +%F)
  # WSL puts the Windows time zone back when the distro starts, so after the boot "today" may be a day behind the zone the test used.
  local lr
  lr=$(get /api/yard/host/power | jq -r '.schedule.lastRun')
  [ "$lr" = "$today" ] || { [ -n "$(state_get TZ_RESTORE)" ] && [ "$lr" = "$(date -d '+1 day' +%F)" ]; } && pass "scheduled: lastRun is today ($lr)" || miss "scheduled: lastRun $(get /api/yard/host/power | jq -r '.schedule.lastRun')"
  get '/api/yard/audit?limit=3&action=host.power' | jq -e '.items[0].actor == "system" and .items[0].detail.reason == "scheduled restart"' >/dev/null && pass "scheduled: audit says the system restarted it on schedule" || miss "scheduled: audit host.power: $(get '/api/yard/audit?limit=1&action=host.power' | jq -c '.items[0]')"
  get "/api/yard/activity?limit=100" | jq -e '[.items[] | select(.kind == "host.restart_scheduled")] | length > 0' >/dev/null && pass "scheduled: the feed says the restart was scheduled" || miss "no host.restart_scheduled entry"
  n=$(audit_count host.power)
  note "waiting 3 minutes to see that it does not run a second time"
  sleep 180
  [ "$(audit_count host.power)" = "$n" ] && pass "scheduled: it ran once and not again in the minutes after" || miss "a second scheduled restart appeared"
  [ "$(boot_marker)" != "$(state_get BOOT_ID)" ] && [ "$(awk '{print int($1)}' /proc/uptime)" -gt 150 ] && pass "scheduled: the box has been up since the one boot" || miss "scheduled: another reboot happened"
  send PUT /api/yard/host/power/schedule '{"enabled":false,"time":"04:00","days":[]}' >/dev/null
  get /api/yard/host/power | jq -e '.schedule.enabled == false' >/dev/null && pass "scheduled: the schedule is switched off again" || miss "schedule not off"
  sched_cleanup
  if [ -n "$(state_get TZ_RESTORE)" ]; then
    send PUT /api/yard/host/system "{\"timezone\":\"$(state_get TZ_RESTORE)\"}" >/dev/null
    [ "$(timedatectl show -p Timezone --value)" = "$(state_get TZ_RESTORE)" ] && pass "scheduled: the time zone is back to $(state_get TZ_RESTORE)" || miss "scheduled: time zone not restored"
    state_set TZ_RESTORE ""
  fi
  [ -z "$(get /api/yard/backups/jobs | jq -r '.jobs[] | select(.name == "Busy test") | .id')" ] && pass "scheduled: the busy backup job and its data are removed" || miss "Busy test job remains"
}

# --- dockerupdate: the Docker engine update through the host's transient unit ------------------------------------

DOCKER_PKGS="docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin"

running_set() { docker ps --format '{{.Names}}' | sort | tr '\n' ' '; }

# ancestry <pid>: the names of the process and its parents up to PID 1, one line
ancestry() {
  local p=$1 out=
  while [ -n "$p" ] && [ "$p" -gt 0 ] 2>/dev/null; do
    out="$out$(cat /proc/$p/comm 2>/dev/null)<"
    [ "$p" = 1 ] && break
    p=$(awk '{print $4}' /proc/$p/stat 2>/dev/null)
  done
  echo "$out"
}

sec_dockerupdate() {
  echo "== dockerupdate"
  local installed newest older p set_before
  if ! dpkg-query -W -f '${Version}' docker-ce >/dev/null 2>&1; then
    echo "SKIP  dockerupdate: this box runs Ubuntu's docker.io, not Docker's docker-ce package, so there is no engine from Docker's apt repository to downgrade and update. No check of this section ran."
    return 0
  fi
  installed=$(dpkg-query -W -f '${Version}' docker-ce)
  newest=$(apt-cache madison docker-ce | awk 'NR == 1 {print $3}')
  if [ "$installed" = "$newest" ]; then older=$(apt-cache madison docker-ce | awk 'NR == 2 {print $3}'); else older=$installed; fi
  note "installed $installed, newest $newest, older one to start from: $older"
  wait_for 300 all_healthy || fail "containers are not healthy before the Docker downgrade"
  set_before=$(running_set)
  if [ "$installed" != "$older" ]; then
    # Put the box on an older engine first, the way an out-of-date server is.
    apt-mark unhold $DOCKER_PKGS >/dev/null
    DEBIAN_FRONTEND=noninteractive apt-get install -y -q --allow-downgrades -o Dpkg::Options::=--force-confold "docker-ce=$older" "docker-ce-cli=$(apt-cache madison docker-ce-cli | awk -v v="${older}" '$3 == v {print $3; exit}')" >/tmp/host-docker-downgrade.log 2>&1 || { tail -n 20 /tmp/host-docker-downgrade.log >&2; fail "could not install the older Docker"; }
    apt-mark hold $DOCKER_PKGS >/dev/null
    yard_up 300 || fail "Yard does not come back after the downgrade"
    for c in $(echo "$set_before"); do docker inspect -f '{{.State.Running}}' "$c" 2>/dev/null | grep -q true || docker start "$c" >/dev/null 2>&1 || true; done
    wait_for 300 all_healthy || note "some containers are not healthy after the downgrade: $(docker ps -a --filter health=unhealthy --format '{{.Names}}' | tr '\n' ' ')"
  fi
  [ "$(dpkg-query -W -f '${Version}' docker-ce)" = "$older" ] && pass "docker: the box runs the older engine ($older)" || fail "docker-ce is $(dpkg-query -W -f '${Version}' docker-ce)"
  check_now
  local d
  d=$(get /api/yard/host/updates/docker)
  jq -e '.installed and .available and (.pending | map(.name) | index("docker-ce") != null)' <<<"$d" >/dev/null && pass "docker: Yard sees the update ($(jq -r '[.pending[] | .name + " " + .new] | join(", ")' <<<"$d"))" || fail "docker pending: $d"
  set_before=$(running_set)
  local t0 jobs_before poll=/tmp/host-docker-poll.txt anc=/tmp/host-docker-anc.txt
  t0=$(date '+%Y-%m-%d %H:%M:%S')
  : >"$poll"
  : >"$anc"
  (
    set +e
    while :; do
      u=$(systemctl is-active yard-docker-upgrade 2>/dev/null || true)
      dk=$(systemctl is-active docker 2>/dev/null || true)
      y=$(curl -sk --max-time 1 "$base/api/health" 2>/dev/null | jq -r '.status // "down"' 2>/dev/null || echo down)
      [ -n "$y" ] || y=down
      printf '%s unit=%s docker=%s yard=%s\n' "$(date +%T.%N | cut -c1-12)" "$u" "$dk" "$y" >>"$poll"
      if [ "$u" = active ] && [ ! -s "$anc" ]; then
        pid=$(systemctl show -p MainPID --value yard-docker-upgrade 2>/dev/null)
        if [ -n "$pid" ] && [ "$pid" != 0 ] && [ "$(cat /proc/$pid/comm 2>/dev/null)" = apt-get ]; then
          printf 'pid=%s comm=%s cgroup=%s ancestry=%s cmdline=%s\n' "$pid" "$(cat /proc/$pid/comm)" "$(cat /proc/$pid/cgroup | head -n 1)" "$(ancestry "$pid")" "$(tr '\0' ' ' </proc/$pid/cmdline)" >"$anc"
        fi
      fi
      sleep 0.5
    done
  ) &
  local ppid=$!
  # An earlier run of the unit is still going when the step comes: Yard has to wait for it and start no second apt.
  systemd-run --unit=yard-docker-upgrade --collect --quiet sleep 150
  local r
  r=$(send POST /api/yard/host/updates/docker/update)
  jq -e '.kind == "host.docker.update"' <<<"$r" >/dev/null && pass "docker: the update job started ($(jq -r .jobId <<<"$r"))" || { kill "$ppid"; fail "docker update: $r"; }
  note "waiting for the update to finish (Yard is stopped by the engine restart on the way)"
  local last= i
  for i in $(seq 900); do
    sleep 2
    last=$(get /api/yard/host/updates/docker | jq -c '.last // empty')
    [ -n "$last" ] && [ "$(jq -r .status <<<"$last")" != running ] && break
  done
  kill "$ppid" 2>/dev/null || true
  wait "$ppid" 2>/dev/null || true
  note "last run: $(jq -c '{status,step,fromVersion,toVersion,attempts,error}' <<<"$last")"
  [ "$(jq -r .status <<<"$last")" = succeeded ] && [ "$(jq -r .step <<<"$last")" = verified ] && pass "docker: the run ended succeeded at step verified" || miss "docker: run is $(jq -c '{status,step,error}' <<<"$last")"
  [ "$(jq -r .toVersion <<<"$last")" = "$newest" ] && [ "$(dpkg-query -W -f '${Version}' docker-ce)" = "$newest" ] && pass "docker: docker-ce is now $newest" || miss "docker: docker-ce is $(dpkg-query -W -f '${Version}' docker-ce), wanted $newest"
  [ "$(jq -r .attempts <<<"$last")" -ge 2 ] && pass "docker: Yard was restarted by the engine and continued the run (attempts $(jq -r .attempts <<<"$last"))" || miss "docker: attempts $(jq -r .attempts <<<"$last"): Yard never saw the engine stop it?"
  # The unit ran apt, not Yard's nsenter, and Yard was down while it ran.
  note "apt under the unit: $(cat "$anc")"
  grep -q 'yard-docker-upgrade.service' "$anc" && grep -q 'ancestry=.*apt' "$anc" || grep -q 'comm=apt' "$anc" && pass "docker: apt runs in the cgroup of yard-docker-upgrade.service" || miss "docker: apt was not in the unit: $(cat "$anc")"
  if grep -qE 'ancestry=.*(nsenter|containerd-shim|yard)<' "$anc"; then miss "docker: apt had Yard or nsenter among its parents: $(cat "$anc")"; elif [ -s "$anc" ]; then pass "docker: its parents are systemd's only (no nsenter, no container shim)"; fi
  awk '/unit=active/ && /yard=down/ {n++} END {exit !(n > 0)}' "$poll" && pass "docker: Yard was down ($(grep -c 'unit=active.*yard=down' "$poll") samples) while the unit was still running apt" || miss "docker: never saw Yard down while the unit ran ($(grep -c 'unit=active' "$poll") samples with the unit active)"
  local logs all
  all=
  for j in $(get '/api/yard/jobs?limit=100' | jq -r '.[] | select(.kind == "host.docker.update") | .id'); do all="$all$(job_log "$j")"$'\n'; done
  grep -q 'still running on the host.*waiting for it to finish' <<<"$all" && pass "docker: Yard waited for a unit that was still running ('still running… waiting') instead of starting a second apt" || miss "docker: no 'waiting for it to finish' line although the unit was running"
  grep -q 'Continuing the Docker update after Yard restarted' <<<"$all" && pass "docker: the log says it continued after Yard restarted" || miss "docker: no 'Continuing' line"
  grep -qE 'Unpacking docker-ce|Setting up docker-ce|Preparing to unpack' <<<"$all" && pass "docker: the unit's apt output reached the job log" || miss "docker: no apt output (Unpacking/Setting up) in the job logs"
  local started failed
  started=$(journalctl -u yard-docker-upgrade --since "$t0" --no-pager -o cat 2>/dev/null | grep -c '^Started ' || true)
  failed=$(journalctl -u yard-docker-upgrade --since "$t0" --no-pager -o cat 2>/dev/null | grep -c 'Failed|failed with' || true)
  note "unit starts since $t0: $started (the sleep that was in the way, then -f install and the upgrade, again after a resume)"
  [ "$started" -ge 3 ] && [ "$started" -le 5 ] && [ "$failed" = 0 ] && pass "docker: the unit ran $started times, none of them failed or overlapped another" || miss "docker: unit starts $started, failures $failed"
  [ -z "$(systemctl list-units --all --no-legend 'yard-docker-upgrade*' | head -n 1)" ] && pass "docker: nothing of the unit is left (--collect)" || miss "docker: the unit is still listed: $(systemctl list-units --all --no-legend 'yard-docker-upgrade*')"
  [ "$(pgrep -c apt-get || true)" = 0 ] && pass "docker: no apt-get is left running" || miss "docker: apt-get still running"
  for p in $DOCKER_PKGS; do dpkg -s "$p" >/dev/null 2>&1 && { grep -qw "$p" <<<"$(apt-mark showhold)" && pass "docker: $p is held again" || miss "docker: $p is not held"; }; done
  wait_for 300 all_healthy && pass "docker: all containers are healthy" || miss "docker: some container is not healthy"
  [ "$(running_set)" = "$set_before" ] && pass "docker: the same containers run as before the update" || miss "docker: containers changed: before [$set_before] after [$(running_set)]"
  jq -e '(.results | length > 0) and ([.results[] | select(.ok | not)] | length == 0)' <<<"$last" >/dev/null && pass "docker: every app is verified healthy ($(jq '.results | length' <<<"$last") apps)" || miss "docker: results $(jq -c .results <<<"$last")"
  [ -z "$(get /api/yard/alerts | jq -r '.[] | select(.key | startswith("docker-update:")) | .key')" ] && pass "docker: no docker-update alert is open" || miss "docker: an alert is open"
  d=$(get /api/yard/host/updates/docker)
  jq -e '.available == false and .pending == []' <<<"$d" >/dev/null && pass "docker: nothing is pending any more" || miss "docker: still pending: $(jq -c '.pending' <<<"$d")"
}

# --- selfupdate: Yard updates itself from one release to the next and back, rolls a bad one back, and refuses a missing one ----

# definition <container>: what must stay identical across a self-update, as one JSON line
definition() {
  docker inspect "$1" | jq -cS '.[0] | {privileged: .HostConfig.Privileged, pid: .HostConfig.PidMode, network: .HostConfig.NetworkMode,
    binds: (.HostConfig.Binds | sort), restart: .HostConfig.RestartPolicy,
    labels: (.Config.Labels | with_entries(select(.key | startswith("yard."))) | del(."yard.run.image")),
    env: (.Config.Env | map(select(startswith("PATH=") | not)) | sort)}'
}

yard_version() { get /api/yard/host/yard | jq -r '.version // empty'; }
wait_version() { # wait_version <version> <seconds>
  local v=$1 n=$2 i
  for i in $(seq "$n"); do [ "$(yard_version)" = "$v" ] && return 0; sleep 1; done
  return 1
}
no_helpers() { # no yard-previous, yard-next or yard-updater is left
  [ -z "$(docker ps -a --format '{{.Names}}' | grep -xE 'yard-previous|yard-next|yard-updater' || true)" ]
}

# build_bad builds yard:bad on top of the current yard:b: the update helper still works (the new image runs as `self-update`) but it never serves.
build_bad() {
  mkdir -p /tmp/host-bad
  cat >/tmp/host-bad/bad.sh <<'BAD'
#!/bin/sh
if [ "$1" = self-update ]; then exec yard "$@"; fi
exec sleep infinity
BAD
  printf 'FROM yard:b\nCOPY bad.sh /bad.sh\nRUN chmod +x /bad.sh\nENTRYPOINT ["/bad.sh"]\nCMD ["serve"]\n' >/tmp/host-bad/Dockerfile
  docker build -q -t yard:bad /tmp/host-bad >/dev/null || fail "building yard:bad"
}

DEFAULT_BINDS="/:/host:rslave,/srv/yard:/srv/yard:rslave,/var/run/docker.sock:/var/run/docker.sock,/run/dbus/system_bus_socket:/run/dbus/system_bus_socket"
# recreate_yard <image> <env label> [binds]: the yard container as install.sh makes it (same flags and labels), with this run
# configuration. The suite needs it to run Yard without YARD_DEV_IMAGES, or with a Docker socket that does not answer, which
# install.sh (it keeps the labels it finds) cannot be asked for.
recreate_yard() {
  local img=$1 envs=$2 binds=${3:-$DEFAULT_BINDS} b e old_ifs flags="--privileged --pid=host --network=host --restart=unless-stopped"
  set -- docker run -d --name yard $flags
  old_ifs=$IFS
  IFS=,
  for b in $binds; do set -- "$@" -v "$b"; done
  for e in $envs; do [ -z "$e" ] || set -- "$@" -e "$e"; done
  IFS=$old_ifs
  set -- "$@" --label yard.run.schema=1 --label "yard.run.image=$img" --label "yard.run.binds=$binds" --label "yard.run.env=$envs" --label "yard.run.flags=$flags" "$img"
  docker rm -f yard >/dev/null 2>&1 || true
  "$@" >/dev/null
}

sec_selfupdate() {
  echo "== selfupdate"
  local version src t build_start jid r def_a def_b id_before upd_cmd="" watch=/tmp/host-updater.txt
  src=$SRC
  build_start=$(date +%s)
  for v in a b; do
    docker build -q -t "yard:$v" --build-arg "VERSION=$v" "$src" >/dev/null || fail "building yard:$v"
  done
  build_bad
  pass "built yard:a, yard:b and yard:bad (never listens) in $(($(date +%s) - build_start)) s"
  local orig_image
  orig_image=$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)
  state_set ORIG_IMAGE "$orig_image"
  YARD_IMAGE=yard:a YARD_PULL=0 YARD_DEV_IMAGES=1 sh "$INSTALL" >/tmp/host-install-a.log 2>&1 || { tail -n 10 /tmp/host-install-a.log >&2; fail "install.sh with yard:a failed"; }
  yard_up 120 || fail "Yard (yard:a) does not answer"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)" = yard:a ] && [ "$(yard_version)" = a ] && pass "self-update: install.sh put yard:a in place, health shows version a" || fail "version is '$(yard_version)'"
  get /api/yard/host/yard | jq -e '.canUpdate == true and .currentIsRelease == false' >/dev/null && pass "self-update: canUpdate is true (Yard found its own container)" || miss "canUpdate: $(get /api/yard/host/yard | jq -c '{canUpdate,cannotUpdateReason}')"
  id_before=$(docker inspect -f '{{.Id}}' yard)
  def_a=$(definition yard)
  note "definition of yard (a): $def_a"

  # a -> b. The updater container is watched while it exists: its --from must be the container Yard runs in.
  : >"$watch"
  ( set +e; while :; do c=$(docker inspect -f '{{json .Config.Cmd}}' yard-updater 2>/dev/null); [ -n "$c" ] && [ ! -s "$watch" ] && echo "$c" >"$watch"; sleep 0.2; done ) &
  local wpid=$!
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:b","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] && pass "self-update: the update to yard:b started (job $jid)" || { kill "$wpid"; fail "update to b: $r"; }
  [ "$(code_of POST /api/yard/host/yard/update '{"image":"yard:b","pull":false}')" = 409 ] && pass "self-update: a second update while one runs is a 409" || miss "second update not refused"
  t=$(date +%s)
  wait_version b 300 && pass "self-update: Yard answers with version b ($(($(date +%s) - t)) s after the request)" || { kill "$wpid"; fail "version b never showed: $(yard_version)"; }
  kill "$wpid" 2>/dev/null || true
  wait "$wpid" 2>/dev/null || true
  wait_for 120 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/jobs/$jid | jq -r .status)\" = succeeded ]" && pass "self-update: the job is succeeded after Yard returned" || miss "self-update: job $jid is $(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")"
  note "updater command: $(cat "$watch")"
  [ "$(jq -r '. as $c | index("--from") as $i | $c[$i + 1]' "$watch" 2>/dev/null)" = "$id_before" ] && pass "self-update: the updater was given Yard's own container id (from mountinfo)" || miss "updater --from is not Yard's container id $id_before: $(cat "$watch")"
  no_helpers && pass "self-update: no yard-previous, yard-next or yard-updater is left" || miss "self-update: leftovers: $(docker ps -a --format '{{.Names}}' | grep -E 'yard-' | tr '\n' ' ')"
  def_b=$(definition yard)
  [ "$def_a" = "$def_b" ] && pass "self-update: privileged, pid, network, binds, restart policy and yard labels are identical" || miss "definition changed: before $def_a after $def_b"
  case ",$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)," in *,YARD_DEV_IMAGES=1,*) true ;; *) false ;; esac && docker inspect -f '{{json .Config.Env}}' yard | grep -q 'YARD_DEV_IMAGES=1' && pass "self-update: YARD_DEV_IMAGES=1 is in yard.run.env and the environment, and survived the update" || miss "YARD_DEV_IMAGES lost: label '$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)'"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)" = yard:b ] && [ "$(docker inspect -f '{{.Config.Image}}' yard)" = yard:b ] && pass "self-update: yard.run.image is yard:b (install.sh repairs keep it)" || miss "yard.run.image: $(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)"
  [ "$(docker inspect -f '{{.State.Health.Status}}' yard)" = healthy ] && pass "self-update: the new container is healthy" || miss "yard is $(docker inspect -f '{{.State.Health.Status}}' yard)"
  r=$(get /api/yard/host/yard)
  jq -e '.lastOutcome.status == "succeeded" and .lastOutcome.toVersion == "b" and .lastOutcome.fromVersion == "a" and (.lastOutcome.steps | length) > 3' <<<"$r" >/dev/null && pass "self-update: lastOutcome is succeeded, a to b, with $(jq '.lastOutcome.steps | length' <<<"$r") steps" || miss "lastOutcome: $(jq -c .lastOutcome <<<"$r")"
  sleep 3
  [ "$(audit_count yard.update.start)" -ge 1 ] && [ "$(audit_count yard.update.succeeded)" -ge 1 ] && pass "self-update: audit has yard.update.start and yard.update.succeeded" || miss "audit start $(audit_count yard.update.start) succeeded $(audit_count yard.update.succeeded)"
  get "/api/yard/audit?limit=5&action=yard.update.succeeded" | jq -e '.items[0].detail.steps | length > 0' >/dev/null && pass "self-update: the audit record carries the steps" || miss "audit steps missing"
  [ "$(get "/api/yard/jobs/$jid/log" | grep -c .)" -ge 2 ] && pass "self-update: the job log has the helper's steps ($(get "/api/yard/jobs/$jid/log" | grep -c .) lines)" || miss "self-update: empty job log"
  wait_for 120 all_healthy && pass "self-update: all containers are still healthy" || miss "self-update: a container is unhealthy"

  # b -> a
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:a","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] || fail "update back to a: $r"
  t=$(date +%s)
  wait_version a 300 && pass "self-update: and back to version a ($(($(date +%s) - t)) s)" || fail "version a never showed: $(yard_version)"
  wait_for 120 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/jobs/$jid | jq -r .status)\" = succeeded ]" && pass "self-update: the back-to-a job is succeeded" || miss "back-to-a job is $(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")"
  no_helpers && pass "self-update: nothing left after going back" || miss "leftovers after going back"
  [ "$(definition yard)" = "$def_a" ] && pass "self-update: the definition is the original again" || miss "definition differs after going back"
  sleep 3
  [ "$(audit_count yard.update.succeeded)" -ge 2 ] && pass "self-update: two yard.update.succeeded records now" || miss "audit succeeded $(audit_count yard.update.succeeded)"

  # A bad image: the new container never listens; after about two minutes the old one comes back.
  id_before=$(docker inspect -f '{{.Id}}' yard)
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:bad","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] || fail "update to bad: $r"
  t=$(date +%s)
  note "yard:bad never listens: waiting for the rollback (about 2 minutes)"
  sleep 20
  [ "$(docker inspect -f '{{.Config.Image}}' yard 2>/dev/null)" = yard:bad ] && pass "self-update: the bad container runs as yard while the helper waits" || note "bad container state: $(docker inspect -f '{{.Config.Image}} {{.State.Status}}' yard 2>&1)"
  docker inspect -f '{{.State.Status}}' yard-previous >/dev/null 2>&1 && pass "self-update: the old container is kept as yard-previous meanwhile" || miss "self-update: no yard-previous while waiting"
  wait_version a 400 && pass "self-update: the old Yard is back with version a ($(($(date +%s) - t)) s after the request)" || fail "Yard never came back: version '$(yard_version)'"
  t=$(($(date +%s) - t))
  [ "$t" -ge 100 ] && [ "$t" -le 220 ] && pass "self-update: the rollback took $t s (the health wait is 2 minutes)" || miss "self-update: rollback after $t s, expected about 120"
  [ "$(docker inspect -f '{{.Config.Image}}' yard)" = yard:a ] && [ "$(docker inspect -f '{{.State.Running}}' yard)" = true ] && pass "self-update: the container named yard runs image a again" || miss "yard runs $(docker inspect -f '{{.Config.Image}} {{.State.Status}}' yard)"
  [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ] && pass "self-update: it is the original container (same id), renamed back" || miss "container id changed: $id_before -> $(docker inspect -f '{{.Id}}' yard)"
  wait_for 90 no_helpers  # the helper checks health once more after it brought the old container back, then writes its outcome
  no_helpers && pass "self-update: yard-previous, yard-next and yard-updater are gone after the rollback" || miss "leftovers after rollback: $(docker ps -a --format '{{.Names}}' | grep -E 'yard-' | tr '\n' ' ')"
  wait_for 120 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/jobs/$jid | jq -r .status)\" != running ]" || true
  r=$(get /api/yard/host/yard)
  jq -e '.lastOutcome.status == "rolled_back" and .lastOutcome.toVersion != null' <<<"$r" >/dev/null && pass "self-update: lastOutcome is rolled_back: \"$(jq -r '.lastOutcome.message' <<<"$r")\"" || miss "lastOutcome after the bad image: $(jq -c .lastOutcome <<<"$r")"
  sleep 3
  [ "$(audit_count yard.update.rolled_back)" -ge 1 ] && pass "self-update: audit has yard.update.rolled_back" || miss "no yard.update.rolled_back audit"
  [ "$(definition yard)" = "$def_a" ] && pass "self-update: the definition is untouched by the rollback" || miss "definition differs after the rollback"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)" = yard:a ] && pass "self-update: yard.run.image still says yard:a" || miss "yard.run.image changed by the rollback"

  # A missing image fails before anything is touched.
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:nope","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  if [ -n "$jid" ]; then
    local jr
    jr=$(wait_job "$jid" 120) && miss "self-update: an update to a missing image succeeded" || pass "self-update: an update to a missing image fails ($(jq -r .error <<<"$jr"))"
  else
    pass "self-update: a missing image is refused at once ($(jq -c '{status,message}' <<<"$r"))"
  fi
  [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ] && [ "$(docker inspect -f '{{.State.Running}}' yard)" = true ] && pass "self-update: the old container is untouched (same id, running)" || miss "the old container changed after a missing image"
  no_helpers && pass "self-update: nothing was created for the missing image" || miss "leftovers after the missing image"
  [ "$(yard_version)" = a ] && pass "self-update: still version a" || miss "version is $(yard_version)"
  get /api/yard/host/yard | jq -e '.updatingJob == null or .updatingJob == ""' >/dev/null && pass "self-update: no update is shown as running" || miss "updatingJob stays set: $(get /api/yard/host/yard | jq -c .updatingJob)"
  # The pull path: a reference that cannot be pulled fails with the engine's message and changes nothing.
  r=$(send POST /api/yard/host/yard/update '{"image":"localhost:1/yard/nope:1"}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  if [ -n "$jid" ]; then
    wait_job "$jid" 120 >/dev/null && miss "a pull of nothing succeeded" || pass "self-update: a pull that fails ends the job failed"
  else
    pass "self-update: refused: $(jq -c '{status,message}' <<<"$r")"
  fi
  [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ] && pass "self-update: and the old container is untouched again" || miss "container changed after a failed pull"
  get /api/yard/host/yard | jq -e '.lastOutcome.status == "rolled_back"' >/dev/null && pass "self-update: the failed early updates left the last real outcome (rolled_back) on screen" || miss "lastOutcome after early failures: $(get /api/yard/host/yard | jq -c .lastOutcome)"
  docker rmi yard:bad >/dev/null 2>&1 || true
}

# --- selfupdate2: official images only and a running image that lost its tag -----------------------------------------

rollback_tags() { docker image ls --format '{{.Repository}}:{{.Tag}}' | grep '^yard:rollback-' || true; }

# untagged_gone is the case the rollback tag cannot cover. With the containerd image store a rebuild or pull that moves the tag
# deletes the old image record, content included, while the container goes on running: the image can neither be inspected nor
# tagged nor committed. Self-update must then refuse before it touches anything , and say why.
untagged_gone() {
  local id_before r jid out
  id_before=$(docker inspect -f '{{.Id}}' yard)
  docker build -q -t yard:a --build-arg VERSION=a3 "$SRC" >/dev/null || fail "rebuilding yard:a"
  if docker image inspect "$(docker inspect -f '{{.Image}}' yard)" >/dev/null 2>&1; then
    note "untagged-gone: the running image can still be read on this image store, so there is nothing to show"
    return 0
  fi
  pass "untagged-gone: the running image's record is gone from the engine (inspect by ID: 404), as on the containerd store"
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:b","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] || fail "update: $r"
  wait_job "$jid" 60 >/dev/null && miss "untagged-gone: the update went ahead" || pass "untagged-gone: the update ends failed"
  out=$(get /api/yard/host/yard | jq -r '.lastOutcome.message')
  grep -q 'Update not started, the old container is untouched' <<<"$out" && pass "untagged-gone: and says so: \"$(cut -c1-120 <<<"$out")...\"" || miss "outcome: $out"
  [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ] && no_helpers && pass "untagged-gone: Yard's container is untouched and no helper is left" || miss "the box was touched"
  note "KNOWN LIMIT (reported): on this image store the rollback tag cannot be made once the record is gone; see the report"
}

sec_selfupdate2() {
  echo "== selfupdate2"
  local env_dev env_plain r jid t id_before img_before watch=/tmp/host-rbtag.txt wpid tag1 img
  env_dev=$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)
  case ",$env_dev," in *,YARD_DEV_IMAGES=1,*) ;; *) env_dev="${env_dev:+$env_dev,}YARD_DEV_IMAGES=1" ;; esac
  env_plain=$(tr ',' '\n' <<<"$env_dev" | { grep -v '^YARD_DEV_IMAGES=1$' || true; } | paste -sd, -)
  for v in a b; do docker build -q -t "yard:$v" --build-arg "VERSION=$v" "$SRC" >/dev/null || fail "building yard:$v"; done
  build_bad
  if docker info -f '{{.DriverStatus}}' | grep -q containerd; then note "this box uses the containerd image store ($(docker info -f '{{.DriverStatus}}'))"; else note "this box does NOT use the containerd image store: $(docker info -f '{{.DriverStatus}}')"; fi

  # 1. A box without YARD_DEV_IMAGES accepts only ghcr.io/jessevl/yard.
  recreate_yard yard:a "$env_plain"
  yard_up 120 || fail "Yard without YARD_DEV_IMAGES does not answer"
  if docker inspect -f '{{json .Config.Env}}' yard | grep -q YARD_DEV_IMAGES; then miss "images: the flag is still in the environment"; else pass "images: Yard runs without YARD_DEV_IMAGES (env label '$env_plain')"; fi
  id_before=$(docker inspect -f '{{.Id}}' yard)
  for img in docker.io/library/yard:b yard:b ghcr.io/jessevl/yard-evil:1 evil.example.com/jessevl/yard:1 ghcr.io/jessevl/yard.evil:1 localhost:5000/drift:1.8.2; do
    r=$(send POST /api/yard/host/yard/update "{\"image\":\"$img\",\"pull\":false}")
    if jq -e '.status == 400 and (.message | test("ghcr.io/jessevl/yard"))' <<<"$r" >/dev/null; then
      pass "images: $img is refused with 400 (\"$(jq -r .message <<<"$r")\")"
    else
      miss "images: $img was not refused with 400: $r"
    fi
  done
  [ "$(code_of POST /api/yard/host/yard/update '{"version":"0.0.1","image":"ghcr.io/jessevl/yard-evil:0.0.1"}')" = 400 ] && pass "images: an image beside a version is checked too" || miss "image beside version accepted"
  if [ -z "$(docker ps -a --format '{{.Names}}' | grep -xE 'yard-updater|yard-next|yard-previous' || true)" ] && [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ]; then pass "images: the refusals changed nothing (same container, no helper)"; else miss "a refused update touched the box"; fi
  for img in ghcr.io/jessevl/yard:9.9.9 "ghcr.io/jessevl/yard@sha256:$(printf '0%.0s' $(seq 64))"; do
    r=$(send POST /api/yard/host/yard/update "{\"image\":\"$img\",\"pull\":false}")
    jid=$(jq -r '.jobId // empty' <<<"$r")
    if [ -n "$jid" ]; then
      wait_job "$jid" 60 >/dev/null && miss "images: $img (not on the box) succeeded" || pass "images: $img passes the check (a job starts) and then fails: it is not on the box"
    elif [ "$(jq -r '.status // 0' <<<"$r")" != 400 ]; then
      pass "images: $img passes the check and is stopped later, not as a foreign image ($(jq -c '{status,message}' <<<"$r"))"
    else
      miss "images: $img was refused as a foreign image: $r"
    fi
  done
  [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ] && [ "$(yard_version)" = a ] && pass "images: the official-name requests left Yard alone (still version a)" || miss "version '$(yard_version)'"
  no_helpers && pass "images: and no helper is left" || miss "helpers left"

  # 2. With the flag (the VM box), the same names work; and the running image has lost its tag.
  recreate_yard yard:a "$env_dev"
  yard_up 120 || fail "Yard with YARD_DEV_IMAGES does not answer"
  docker inspect -f '{{json .Config.Env}}' yard | grep -q 'YARD_DEV_IMAGES=1' && pass "images: Yard runs with YARD_DEV_IMAGES=1 again" || miss "the flag is not in the environment"
  id_before=$(docker inspect -f '{{.Id}}' yard)
  img_before=$(docker inspect -f '{{.Image}}' yard)
  docker tag yard:a yard:keep-a # a second name keeps the old image record alive, as a classic image store would
  docker build -q -t yard:a --build-arg VERSION=a2 "$SRC" >/dev/null || fail "rebuilding yard:a"
  [ "$(docker image inspect -f '{{.Id}}' yard:a)" != "$(docker image inspect -f "{{.Id}}" yard:keep-a)" ] && pass "untagged: yard:a is a different image now, so the running one has lost its tag" || fail "yard:a is the same image"
  if docker image inspect -f '{{json .RepoTags}}' yard:keep-a | grep -q '"yard:a"'; then miss "untagged: the old image still carries yard:a"; else pass "untagged: the old image (tags $(docker image inspect -f '{{json .RepoTags}}' yard:keep-a)) has no yard:a"; fi
  [ -z "$(rollback_tags)" ] && pass "untagged: no rollback tag before the update" || miss "an old rollback tag exists: $(rollback_tags)"
  : >"$watch"
  ( set +e; while :; do t=$(rollback_tags); [ -n "$t" ] && [ ! -s "$watch" ] && echo "$t" >"$watch"; sleep 0.1; done ) &
  wpid=$!
  r=$(send POST /api/yard/host/yard/update '{"image":"docker.io/library/yard:b","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] && pass "images: with the flag docker.io/library/yard:b is accepted (job $jid)" || { kill "$wpid"; fail "update with the flag: $r"; }
  wait_version b 300 && pass "untagged: Yard answers with version b" || { kill "$wpid"; fail "version b never showed: $(yard_version)"; }
  kill "$wpid" 2>/dev/null || true
  wait "$wpid" 2>/dev/null || true
  tag1=$(head -n 1 "$watch")
  [[ $tag1 =~ ^yard:rollback-[0-9]{14}$ ]] && pass "untagged: $tag1 existed during the update (UTC time, yyyymmddhhmmss)" || miss "no rollback tag seen during the update: '$tag1'"
  wait_for 90 no_helpers || true
  wait_for 60 sh -c "[ -z \"\$(docker image ls --format '{{.Repository}}:{{.Tag}}' | grep '^yard:rollback-')\" ]" && pass "untagged: and the tag is gone after the good update" || miss "rollback tag left: $(rollback_tags)"
  wait_for 60 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/jobs/$jid | jq -r .status)\" = succeeded ]" && pass "untagged: the job is succeeded" || miss "job is $(jq -r .status <<<"$(get "/api/yard/jobs/$jid")")"
  job_log "$jid" | grep -q 'Removed the temporary tag' && pass "untagged: the helper's log says it removed the tag" || miss "no 'Removed the temporary tag' in the log: $(job_log "$jid" | tail -n 5)"
  job_log "$jid" | grep -q 'kept as yard:rollback-' && pass "untagged: Yard's log says it kept the image as yard:rollback-..." || miss "no 'kept as yard:rollback' line"
  get /api/yard/host/yard | jq -e '.lastOutcome.status == "succeeded" and .lastOutcome.toVersion == "b"' >/dev/null && pass "untagged: lastOutcome is succeeded, to version b (no 'Update not started')" || miss "outcome: $(get /api/yard/host/yard | jq -c .lastOutcome)"
  if [ "$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)" = "$env_dev" ] && docker inspect -f '{{json .Config.Env}}' yard | grep -q 'YARD_DEV_IMAGES=1'; then pass "images: yard.run.env still says $env_dev after the update, and the flag is in the environment"; else miss "run env after the update: '$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)'"; fi
  note "yard.run.image after the update: $(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)"
  wait_for 120 all_healthy || true

  # 3. A bad image after the running image lost its tag again: the rollback goes back to the old image through the temporary tag.
  docker tag yard:b yard:keep-b # a second name keeps the old image record alive, as a classic image store would
  docker build -q -t yard:b --build-arg VERSION=b2 "$SRC" >/dev/null || fail "rebuilding yard:b"
  build_bad
  img_before=$(docker inspect -f '{{.Image}}' yard)
  id_before=$(docker inspect -f '{{.Id}}' yard)
  [ "$(docker image inspect -f '{{.Id}}' yard:b)" != "$(docker image inspect -f "{{.Id}}" yard:keep-b)" ] && pass "untagged: yard:b was rebuilt, the running image (version b) is untagged again" || fail "yard:b is the running image"
  : >"$watch"
  ( set +e; while :; do t=$(rollback_tags); [ -n "$t" ] && [ ! -s "$watch" ] && echo "$t" >"$watch"; sleep 0.1; done ) &
  wpid=$!
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:bad","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] || { kill "$wpid"; fail "update to bad: $r"; }
  t=$(date +%s)
  note "yard:bad never listens: waiting for the rollback (about 2 minutes)"
  sleep 20
  [ "$(docker inspect -f '{{.Config.Image}}' yard 2>/dev/null)" = yard:bad ] && pass "untagged: the bad container runs as yard while the helper waits" || note "bad container state: $(docker inspect -f '{{.Config.Image}} {{.State.Status}}' yard 2>&1)"
  wait_for 400 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/host/yard | jq -r '.lastOutcome.status')\" = rolled_back ]" && pass "untagged: rolled back to the old Yard, version $(yard_version) ($(($(date +%s) - t)) s)" || { kill "$wpid"; fail "no rollback: $(get /api/yard/host/yard | jq -c .lastOutcome)"; }
  kill "$wpid" 2>/dev/null || true
  wait "$wpid" 2>/dev/null || true
  wait_for 90 no_helpers || true
  tag1=$(head -n 1 "$watch")
  [[ $tag1 =~ ^yard:rollback-[0-9]{14}$ ]] && pass "untagged: $tag1 existed during the bad update" || miss "no rollback tag during the bad update: '$tag1'"
  if [ "$(docker inspect -f '{{.Id}}' yard)" = "$id_before" ] && [ "$(docker inspect -f '{{.Image}}' yard)" = "$img_before" ]; then pass "untagged: the original container (same id) runs the original image (same image id) again"; else miss "container/image after the rollback: $(docker inspect -f '{{.Id}} {{.Image}}' yard)"; fi
  get /api/yard/host/yard | jq -e '.lastOutcome.status == "rolled_back"' >/dev/null && pass "untagged: lastOutcome is rolled_back" || miss "outcome: $(get /api/yard/host/yard | jq -c .lastOutcome)"
  if [ "$(rollback_tags)" = "$tag1" ] && [ "$(docker image inspect -f '{{.Id}}' "$tag1")" = "$(docker image inspect -f "{{.Id}}" yard:keep-b)" ]; then pass "untagged: after the rollback $tag1 stays on the old image, as documented (the old Yard runs on it)"; else miss "after the rollback the tags are '$(rollback_tags)'"; fi
  wait_for 120 all_healthy && pass "untagged: every container is healthy after the rollback" || miss "a container is unhealthy"

  # 4. The next good update reuses the leftover tag and removes it.
  r=$(send POST /api/yard/host/yard/update '{"image":"yard:a","pull":false}')
  jid=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$jid" ] || fail "update to a: $r"
  wait_version a2 300 && pass "untagged: the next update (to the rebuilt yard:a, version a2) works" || fail "version a2 never showed: '$(yard_version)'"
  wait_for 90 no_helpers || true
  job_log "$jid" | grep -q "Removed the temporary tag $tag1" && pass "untagged: it reused $tag1 (an earlier attempt's tag) and removed it" || miss "the leftover tag was not reused: $(job_log "$jid" | grep -i tag)"
  wait_for 60 sh -c "[ -z \"\$(docker image ls --format '{{.Repository}}:{{.Tag}}' | grep '^yard:rollback-')\" ]" && pass "untagged: no rollback tag is left on the box" || miss "rollback tag left: $(rollback_tags)"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)" = "$env_dev" ] && pass "images: yard.run.env is unchanged through three updates" || miss "run env: $(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)"
  docker rmi yard:bad yard:keep-a yard:keep-b >/dev/null 2>&1 || true
  untagged_gone
}

# --- private: install.sh and a private image package ----------------------------------------------------------------
# A: the real thing as far as it goes without a real token: ghcr.io refuses the anonymous pull of Yard's package (it is private),
# install.sh asks for a token on a pty, and the pull with a made-up token is refused again; nothing may stay behind. A credential
# helper that logs its calls stands in for the keychain a desktop box would have.
# B: the token is accepted: a `docker` first on PATH refuses the first (anonymous) pull of the image and accepts the one made with a
# temporary Docker config that holds the token (it checks that, and the process list is sampled meanwhile); the image is a local tag.

sample_ps() { while :; do ps -eww -o args=; sleep 0.1; done >>"$1"; }
tmp_dirs() { ls -d /tmp/tmp.* 2>/dev/null | sort || true; }
secret_files() { # secret_files <secret>: every file under the places a token could end up that holds it
  # Regular files up to 64 MB (the loop-disk images and the binary journal are not where a token lands, and reading them takes the box down).
  { find /root /tmp /etc /srv/yard /var/lib/yard-vm /var/log /home -xdev -type f -size -64M -not -path '/var/log/journal/*' -not -path '/var/lib/yard-vm/*disks*' -not -path '/var/lib/yard-vm/xfer/*' -not -path '/var/lib/yard-vm/minio-data/*' -print0 2>/dev/null | xargs -0 -r grep -Fl --binary-files=text -- "$1" 2>/dev/null || true; } | { grep -v '^/tmp/host-priv-typed$' || true; }
}

sec_private() {
  echo "== private"
  local tok_a tok_b rc out spy=/var/lib/yard-vm/spy orig_img had_cfg=0 stub=/tmp/host-stub psl dirs_before spid
  orig_img=$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)
  [ -f /root/.docker/config.json ] && had_cfg=1
  tok_a="ghp_$(openssl rand -hex 20)"
  tok_b="ghp_$(openssl rand -hex 20)"
  docker rmi ghcr.io/jessevl/yard:0.1.1 >/dev/null 2>&1 || true
  rm -f /srv/yard/selfupdate/token.in

  # A credential helper that records what it is asked, wired into root's Docker config like a desktop box's keychain.
  rm -rf "${spy:?}"
  mkdir -p "$spy" /root/.docker
  cat >/usr/local/bin/docker-credential-vmspy <<SPY
#!/bin/sh
echo "\$1 \$(date +%s)" >>$spy/calls
cat >$spy/stdin-\$1
echo "credentials not found in native keychain"
exit 1
SPY
  chmod 755 /usr/local/bin/docker-credential-vmspy
  if [ "$had_cfg" = 1 ]; then cp /root/.docker/config.json "$spy/../vm-docker-config.orig"; fi
  printf '{"credsStore":"vmspy"}\n' >/root/.docker/config.json

  # A: real ghcr.io
  psl=/tmp/host-ps-a.log
  : >"$psl"
  dirs_before=$(tmp_dirs)
  sample_ps "$psl" &
  spid=$!
  out=/tmp/host-priv-a.out
  rc=0
  (sleep 15; printf '%s\n' "$tok_a") | YARD_IMAGE=ghcr.io/jessevl/yard:0.1.1 script -qec "sh $INSTALL" /tmp/host-priv-typed >"$out" 2>&1 || rc=$?
  kill "$spid" 2>/dev/null || true
  wait "$spid" 2>/dev/null || true
  [ "$rc" != 0 ] && pass "private A: install.sh stops when ghcr.io refuses the token (exit $rc)" || miss "install.sh with a made-up token exited 0"
  grep -q 'is private' "$out" && grep -q 'GitHub token with read:packages (input is hidden)' "$out" && pass "private A: the refused pull led to the token prompt on the terminal" || miss "no prompt: $(head -c 600 "$out")"
  grep -q "couldn't pull ghcr.io/jessevl/yard:0.1.1 with that token" "$out" && pass "private A: and the pull with the token was refused, with the hint about read:packages" || miss "no refusal message: $(tail -n 5 "$out")"
  ! grep -qF -- "$tok_a" "$out" /tmp/host-priv-typed && pass "private A: the token was not echoed (not in the terminal output)" || miss "private A: the token was echoed"
  ! grep -qF -- "$tok_a" "$psl" && pass "private A: the token was never in the process list ($(wc -l <"$psl") lines sampled, $(grep -c 'docker pull' "$psl") of them a docker pull)" || miss "private A: the token showed in ps"
  grep -q 'docker pull' "$psl" || miss "private A: the sampler never saw a docker pull"
  [ "$(tmp_dirs)" = "$dirs_before" ] && pass "private A: the temporary Docker config directory is gone" || miss "private A: temp dirs left: $(comm -13 <(echo "$dirs_before") <(tmp_dirs))"
  [ -z "$(secret_files "$tok_a")" ] && pass "private A: the token is in no file under /root /tmp /etc /srv/yard /var/lib/yard-vm /var/log" || miss "private A: the token is in $(secret_files "$tok_a")"
  [ ! -e /srv/yard/selfupdate/token.in ] && pass "private A: no token.in (it is only written after a good pull)" || miss "private A: token.in exists"
  ! grep -q '^store' "$spy/calls" 2>/dev/null && pass "private A: the credential helper was never asked to store anything (calls: $(tr '\n' ';' <"$spy/calls" 2>/dev/null | head -c 120))" || miss "private A: the credential helper stored something"
  [ -n "$(yard_version)" ] && pass "private A: Yard was not touched and still answers" || miss "Yard does not answer after A"
  rm -f "$spy/calls" "$spy"/stdin-*

  # B: the token works (a stub for the registry's side)
  rm -rf "${stub:?}"
  mkdir -p "$stub"
  printf '%s' "$(printf 'yard:%s' "$tok_b" | sha256sum | cut -d' ' -f1)" >"$stub/want"
  cat >"$stub/docker" <<STUB
#!/bin/sh
# Stands in for ghcr.io: the first pull (no auth config) is refused like a private package; a pull with a DOCKER_CONFIG that
# holds the right token for ghcr.io succeeds (the image is a local tag). It records facts, never the token.
if [ "\$1" = pull ]; then
  for a in "\$@"; do last=\$a; done
  if [ -z "\${DOCKER_CONFIG:-}" ] || [ ! -f "\$DOCKER_CONFIG/config.json" ]; then
    echo "pull anonymous \$last" >>$stub/calls
    echo "Error response from daemon: error from registry: unauthorized" >&2
    echo unauthorized >&2
    exit 1
  fi
  cfg=\$DOCKER_CONFIG/config.json
  got=\$(sed -n 's/.*"ghcr.io":{"auth":"\([^"]*\)".*/\1/p' "\$cfg" | base64 -d 2>/dev/null | sha256sum | cut -d' ' -f1)
  mode=\$(stat -c %a "\$cfg")
  dmode=\$(stat -c %a "\$DOCKER_CONFIG")
  tokin=absent; [ -e /srv/yard/selfupdate/token.in ] && tokin=present
  helper=\$(grep -c credsStore "\$cfg" || true)
  if [ "\$got" = "\$(cat $stub/want)" ]; then ok=token-ok; else ok=token-WRONG; fi
  echo "pull authed \$last \$ok config=\$mode dir=\$dmode token.in=\$tokin credsStore-lines=\$helper dir-is-under=\$(dirname "\$DOCKER_CONFIG")" >>$stub/calls
  sleep 6
  exec $(command -v docker) image inspect -f '{{.Id}}' "\$last"
fi
exec $(command -v docker) "\$@"
STUB
  chmod 755 "$stub/docker"
  docker tag "$IMAGE" ghcr.io/jessevl/yard:vmprivate # any local image will do; the running one may have lost its record
  psl=/tmp/host-ps-b.log
  : >"$psl"
  dirs_before=$(tmp_dirs)
  sample_ps "$psl" &
  spid=$!
  out=/tmp/host-priv-b.out
  rc=0
  (sleep 6; printf '%s\n' "$tok_b") | PATH="$stub:$PATH" YARD_IMAGE=ghcr.io/jessevl/yard:vmprivate script -qec "sh $INSTALL" /tmp/host-priv-typed >"$out" 2>&1 || rc=$?
  kill "$spid" 2>/dev/null || true
  wait "$spid" 2>/dev/null || true
  if [ "$rc" = 0 ]; then pass "private B: install.sh finished (exit 0)"; else miss "private B: install.sh exited $rc"; tail -n 8 "$out" >&2; fi
  grep -q 'Yard keeps the token, sealed' "$out" && pass "private B: it says Yard keeps the token, sealed" || miss "no 'Yard keeps the token' line"
  ! grep -qF -- "$tok_b" "$out" /tmp/host-priv-typed && pass "private B: no echo of the token" || miss "private B: the token was echoed"
  head -n 1 "$stub/calls" | grep -q '^pull anonymous' && pass "private B: the first pull was anonymous and refused" || miss "private B: calls: $(cat "$stub/calls")"
  grep -q 'pull authed .* token-ok config=600 dir=700 token.in=absent credsStore-lines=0 dir-is-under=/tmp$' "$stub/calls" && pass "private B: the second pull used a 0600 config in a 0700 temp dir under /tmp, with the right token for ghcr.io, no credsStore, and token.in not written yet" || miss "private B: the authed pull saw: $(grep authed "$stub/calls")"
  ! grep -qF -- "$tok_b" "$psl" && pass "private B: the token was never in the process list ($(grep -c 'docker pull' "$psl") samples of the pull)" || miss "private B: the token showed in ps"
  [ "$(tmp_dirs)" = "$dirs_before" ] && pass "private B: the temporary Docker config directory is gone" || miss "private B: temp dirs left: $(comm -13 <(echo "$dirs_before") <(tmp_dirs))"
  yard_up 120 || fail "Yard does not answer after the private install"
  wait_for 60 sh -c '[ ! -e /srv/yard/selfupdate/token.in ]' && pass "private B: token.in is deleted once Yard has started" || miss "private B: token.in is still there"
  get /api/yard/host/yard | jq -e '.tokenSet == true' >/dev/null && pass "private B: Yard reports tokenSet true" || miss "tokenSet: $(get /api/yard/host/yard | jq -c '{tokenSet}')"
  ! get /api/yard/host/yard | grep -qF -- "$tok_b" && pass "private B: and never shows the token in that answer" || miss "the token is in the API answer"
  get "/api/yard/audit?limit=20&action=yard.update.token.set" | jq -e '[.items[] | select(.actor == "install")] | length >= 1' >/dev/null && pass "private B: audit has yard.update.token.set by install" || miss "audit: $(get "/api/yard/audit?limit=5&action=yard.update.token.set" | jq -c '[.items[] | {actor,action}]')"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)" = ghcr.io/jessevl/yard:vmprivate ] && pass "private B: Yard runs the pulled image (yard.run.image is ghcr.io/jessevl/yard:vmprivate)" || miss "run image: $(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)"
  [ -z "$(secret_files "$tok_b")" ] && pass "private B: the token is in no readable file under /root /tmp /etc /srv/yard /var/lib/yard-vm /var/log (sealed, it is not plain text)" || miss "private B: the token is in $(secret_files "$tok_b")"
  if ! grep -q '^store' "$spy/calls" 2>/dev/null && [ ! -e "$spy/stdin-store" ]; then pass "private B: the credential helper never saw a store"; else miss "private B: credential helper: $(cat "$spy/calls")"; fi
  note "selfupdate state files: $(ls -l /srv/yard/selfupdate | tr '\n' ';')"

  # Back to how it was.
  send DELETE /api/yard/host/yard/token >/dev/null
  get /api/yard/host/yard | jq -e '.tokenSet == false' >/dev/null && pass "private: the token is removed again through the API" || miss "token not removed"
  if [ "$had_cfg" = 1 ]; then cp /var/lib/yard-vm/vm-docker-config.orig /root/.docker/config.json; else rm -f /root/.docker/config.json; fi
  rm -rf "${stub:?}" "${spy:?}" /usr/local/bin/docker-credential-vmspy /tmp/host-ps-a.log /tmp/host-ps-b.log /tmp/host-priv-a.out /tmp/host-priv-b.out /tmp/host-priv-typed
  docker rmi ghcr.io/jessevl/yard:vmprivate >/dev/null 2>&1 || true
  YARD_IMAGE=$orig_img YARD_PULL=0 sh "$INSTALL" >/tmp/host-install-back.log 2>&1 || { tail -n 8 /tmp/host-install-back.log >&2; fail "install.sh could not put $orig_img back"; }
  yard_up 120 || fail "Yard does not answer after going back to $orig_img"
  pass "private: Yard is back on $orig_img"
}

# --- journal: a search covers the last 24 hours unless asked for more ----------------------------------------------

sec_journal() {
  echo "== journal"
  local f needle="range$(date +%s)$RANDOM" psl=/tmp/host-ps-journal.log spid r t0 d1 d2 oldmsg oldts
  for f in "24 hours ago" "7 days ago" "30 days ago" "1 hours ago" "9999 days ago" "2026-10-30 12:00:00" "2026-10-30 12:00:00 UTC" "2026-10-30T12:00:00Z" "2026-10-30T12:00:00+01:00" "2026-10-30T12:00:00.123456Z" "2026-10-30 12:00:00.5"; do
    if journalctl --since "$f" -n 1 --no-pager -q >/dev/null 2>&1; then pass "journalctl ($(journalctl --version | head -n 1)) takes --since \"$f\""
    elif [[ $f == *T* ]]; then note "journalctl ($(journalctl --version | head -n 1)) rejects the ISO form --since \"$f\": fine, Yard sends \"YYYY-MM-DD HH:MM:SS UTC\""
    else miss "journalctl rejects --since \"$f\""; fi
  done
  logger -t yardvm "$needle in the window"
  sleep 1
  # The argv Yard really runs. A wrapper logs it at the real path (a plain listing ends in a few milliseconds, faster than ps can sample); it is put back at the end of this section.
  local jc=/usr/bin/journalctl
  [ ! -e $jc.yardreal ] || mv -f $jc.yardreal $jc
  mv $jc $jc.yardreal
  printf '#!/bin/sh
printf "%%s %%s\n" /usr/bin/journalctl "$*" >>%s
exec /usr/bin/journalctl.yardreal "$@"
' "$psl" >$jc
  chmod 755 $jc
  trap 'mv -f /usr/bin/journalctl.yardreal /usr/bin/journalctl 2>/dev/null || true' RETURN
  seen_argv() { # seen_argv <query>: the journalctl command lines the request produced
    pkill -f '^/usr/bin/journalctl.yardreal -o json' || true
    : >"$psl"
    api --max-time 6 -H "Authorization: $token" "$base/api/yard/host/logs?$1" >/dev/null
    sleep 0.3
    sort -u "$psl"
  }
  r=$(seen_argv "q=$needle")
  grep -q -- '--since 24 hours ago' <<<"$r" && grep -q -- "-g $needle" <<<"$r" && pass "journal: a search without a range runs journalctl with --since \"24 hours ago\": $(head -n 1 <<<"$r" | cut -c1-150)" || miss "journal: default search argv: $r"
  r=$(seen_argv "q=$needle&range=24h")
  grep -q -- '--since 24 hours ago' <<<"$r" && pass "journal: range=24h is the same" || miss "range=24h argv: $r"
  r=$(seen_argv "q=$needle&range=7d")
  grep -q -- '--since 7 days ago' <<<"$r" && pass "journal: range=7d widens it to --since \"7 days ago\"" || miss "range=7d argv: $r"
  r=$(seen_argv "q=$needle&range=30d")
  grep -q -- '--since 30 days ago' <<<"$r" && pass "journal: range=30d widens it to --since \"30 days ago\"" || miss "range=30d argv: $r"
  r=$(seen_argv "q=$needle&range=all")
  [ -n "$r" ] && ! grep -q -- '--since' <<<"$r" && pass "journal: range=all has no --since" || miss "range=all argv: '$r'"
  r=$(seen_argv "limit=5")
  [ -n "$r" ] && ! grep -q -- '--since' <<<"$r" && pass "journal: a listing without a search has no --since (range is for searches)" || miss "plain listing argv: '$r'"
  r=$(seen_argv "q=$needle&since=$(date -d '-2 hours' -u +%Y-%m-%dT%H:%M:%SZ)")
  grep -q -- '--since 20[0-9][0-9]-[0-9][0-9]-[0-9][0-9] [0-9:]* UTC' <<<"$r" && ! grep -q -- 'hours ago' <<<"$r" && pass "journal: an explicit since wins over the range" || miss "explicit since argv: $r"
  for r in 1y 24H 7d%3Bls all%20 -1d; do
    [ "$(code_of GET "/api/yard/host/logs?q=$needle&range=$r")" = 400 ] && pass "journal: range=$r is a 400" || miss "range=$r answered $(code_of GET "/api/yard/host/logs?q=$needle&range=$r")"
  done
  jq -e '.message | test("[Rr]ange")' <<<"$(get "/api/yard/host/logs?q=$needle&range=1y")" >/dev/null && pass "journal: and the message names the choices ($(get "/api/yard/host/logs?q=$needle&range=1y" | jq -r .message))" || miss "range message: $(get "/api/yard/host/logs?q=$needle&range=1y")"
  jq -e '.entries | length == 1' <<<"$(get "/api/yard/host/logs?q=$needle")" >/dev/null && pass "journal: a line from just now is found by the default search" || miss "the fresh line is not found"
  # An old line: found with range=all, not with the default window.
  oldmsg=$(journalctl -o json --no-pager -q 2>/dev/null | head -n 1 | jq -r 'select((.MESSAGE | type) == "string") | .MESSAGE' | cut -c1-100 || true)
  oldts=$(journalctl -o json --no-pager -q 2>/dev/null | head -n 1 | jq -r '.__REALTIME_TIMESTAMP // empty' || true)
  note "journal size: $(journalctl --disk-usage | sed 's/.*take up //;s/ in the.*//'); oldest entry from $(date -d "@$((${oldts:-0} / 1000000))" '+%F %T' 2>/dev/null || echo '?'): \"$oldmsg\""
  if [ -n "$oldmsg" ] && [ -n "$oldts" ] && [ "$((oldts / 1000000))" -lt "$(($(date +%s) - 3 * 86400))" ]; then
    r=$(get "/api/yard/host/logs?limit=200&q=$(q "$oldmsg")")
    jq -e --argjson cut "$(($(date +%s) - 86400 - 120))" '[.entries[] | select((.time | sub("[.][0-9]+"; "") | fromdateiso8601) < $cut)] | length == 0' <<<"$r" >/dev/null && pass "journal: the default search returns nothing older than 24 hours ($(jq '.entries | length' <<<"$r") entries)" || miss "default search has old entries: $(jq -c '[.entries[].time]' <<<"$r")"
    r=$(get "/api/yard/host/logs?limit=200&range=all&q=$(q "$oldmsg")")
    jq -e --argjson cut "$(($(date +%s) - 3 * 86400))" '[.entries[] | select((.time | sub("[.][0-9]+"; "") | fromdateiso8601) < $cut)] | length >= 1' <<<"$r" >/dev/null && pass "journal: range=all finds the line that is over 3 days old" || miss "range=all did not find the oldest line"
  else
    note "the journal has nothing older than 3 days: the age check is skipped"
  fi
  # Timing on the big journal: a search that matches nothing reads everything it covers. This box's journal is younger than 24 hours,
  # so the 24 hour window covers all of it and cannot be faster here; an explicit since of 10 minutes shows that --since bounds the scan.
  t0=$(date +%s.%N)
  get "/api/yard/host/logs?q=nothing-$needle-x&since=$(date -d '-10 minutes' -u +%Y-%m-%dT%H:%M:%SZ)" >/dev/null
  d1=$(awk -v a="$(date +%s.%N)" -v b="$t0" 'BEGIN { printf "%.1f", a - b }')
  t0=$(date +%s.%N)
  get "/api/yard/host/logs?q=nothing-$needle-x&range=all" >/dev/null
  d2=$(awk -v a="$(date +%s.%N)" -v b="$t0" 'BEGIN { printf "%.1f", a - b }')
  note "a search with no match: $d1 s with since=10 minutes ago, $d2 s over the whole journal ($(journalctl --disk-usage | sed 's/.*take up //;s/ in the.*//'))"
  awk -v a="$d1" -v b="$d2" 'BEGIN { exit !(a * 2 <= b) }' && pass "journal: a bounded --since makes the search much faster ($d1 s vs $d2 s)" || miss "journal: bounded $d1 s is not faster than all $d2 s"
  rm -f "$psl"
}

# --- health: what /api/health says before and after sign-in (wizard footer) -------------------------------------------------------

sec_health() {
  echo "== health"
  local anon authed dv osn
  anon=$(api "$base/api/health")
  jq -e 'keys == ["status","version"] and .status == "ok"' <<<"$anon" >/dev/null && pass "health: without a session only status and version: $(jq -c . <<<"$anon")" || miss "anonymous health: $anon"
  anon=$(api -H 'Authorization: not-a-token' "$base/api/health")
  jq -e 'keys == ["status","version"]' <<<"$anon" >/dev/null && pass "health: a bad token gets the same short answer" || miss "bad-token health: $anon"
  authed=$(get /api/health)
  dv=$(docker version -f '{{.Server.Version}}')
  osn=$(. /etc/os-release && echo "$PRETTY_NAME")
  jq -e --arg d "$dv" '.docker == $d' <<<"$authed" >/dev/null && pass "health: signed in, docker is $dv (what 'docker version' says)" || miss "docker: $(jq -r .docker <<<"$authed") vs $dv"
  jq -e --arg o "$osn" '.os == $o' <<<"$authed" >/dev/null && pass "health: and os is \"$osn\" (os-release PRETTY_NAME)" || miss "os: '$(jq -r .os <<<"$authed")' vs '$osn'"
  jq -e 'keys == ["docker","os","status","version"]' <<<"$authed" >/dev/null && pass "health: and nothing else: $(jq -c 'keys' <<<"$authed")" || miss "authed keys: $(jq -c keys <<<"$authed")"
}

# --- filesplit: files on another disk, and a missing disk stops the app --------------------------------
# The app's compose carries yard.files and the long-syntax bind Yard writes for it (bind.create_host_path: false) onto the
# loop disk /mnt/vmdata1. With the disk unmounted Docker must refuse to start the container and nothing may appear under the
# empty mount point; Yard answers 409 for a recreate and an edit, shows the app as "waiting" with an open Watch alert, and
# with the disk back starts the app by itself (no manual start), resolves the alert and audits app.start "disk returned". (The placement at a suite
# install needs the apps' images, so it is covered by the Go tests; this section tests what only a real host can show.)

sec_filesplit() {
  echo "== filesplit"
  local slug=vmfiles mnt=/mnt/vmdata1 disk dev dir compose text r id job folder state n dname alert alert_id
  disk=$(get /api/yard/disks | jq -r --arg m "$mnt" '[.disks[]? | select(.mount == $m and .mounted == true)][0].id // empty')
  [ -n "$disk" ] && mountpoint -q "$mnt" && pass "filesplit: $mnt is a mounted loop disk Yard knows" || fail "$mnt is not a mounted disk (vm.sh storage sets it up)"
  dev=$(findmnt -no SOURCE "$mnt")
  remove_app "$slug"
  # a folder record left by an earlier run that stopped half way would answer 409 below
  for id in $(get /api/yard/folders | jq -r '.[] | select(.name == "VM files") | .id'); do send DELETE "/api/yard/folders/$id" "" >/dev/null || true; done
  dir=$mnt/apps/$slug/storage
  folder=$(send POST /api/yard/folders "{\"name\":\"VM files\",\"disk\":\"$disk\",\"path\":\"apps/$slug/storage\"}" | jq -r '.id // empty')
  [ -n "$folder" ] && [ -d "$dir" ] && pass "filesplit: the folder record \"VM files\" made $dir through Yard" || fail "folder: $(ls -ld "$dir" 2>&1)"
  text="services:
  web:
    image: busybox:1.37.0
    command: [\"sh\", \"-c\", \"echo hello-files > /files/hello.txt && exec httpd -f -p 18093 -h /files\"]
    ports:
      - \"18093:18093\"
    restart: unless-stopped
    volumes:
      - ./data:/data
      - type: bind
        source: $dir
        target: /files
        bind:
          create_host_path: false
    labels:
      yard.files: /files
"
  compose=$(printf '%s' "$text" | jq -Rs .)
  r=$(send POST /api/yard/apps/analyze "{\"compose\":$compose,\"env\":[],\"slug\":\"$slug\"}")
  jq -e '.analysis.valid == true and (.analysis.services[0].files == ["/files"])' <<<"$r" >/dev/null && pass "filesplit: the analysis reads yard.files: /files" || miss "analysis: $(jq -c '.analysis | {valid, errors, services}' <<<"$r")"
  r=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":[],\"folders\":[\"/srv/yard/apps/$slug/data\"]}")
  id=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$id" ] || fail "creating $slug: $r"
  if job=$(wait_job "$id" 300); then pass "filesplit: the deploy job succeeded"; else job_log "$id" | tail -n 20 >&2; fail "deploy of $slug: $(jq -r .error <<<"$job")"; fi
  wait_for 60 test -f "$dir/hello.txt" && pass "filesplit: the app writes its files to $dir on the disk" || miss "no hello.txt in $dir"
  [ "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/files"}}{{.Source}}{{end}}{{end}}' "$slug-web-1")" = "$dir" ] && pass "filesplit: /files is mounted from $dir" || miss "mounts: $(docker inspect -f '{{range .Mounts}}{{.Source}} {{end}}' "$slug-web-1")"
  [ -d "/srv/yard/apps/$slug/data" ] && pass "filesplit: ./data stays under the app directory" || miss "no /srv/yard/apps/$slug/data"

  # The disk goes away: the container is stopped first (a busy mount cannot be unmounted), then the disk is unplugged. A plain
  # umount is not a missing disk: Yard mounts a known data disk that is attached but not mounted (unless it was ejected,
  # which an app on the disk refuses), and on a systemd host systemd mounts an fstab disk again too. So, as with a USB
  # disk pulled out, the unit is stopped and the loop device is detached; it is attached again below.
  local loopdev img
  loopdev=$(findmnt -no SOURCE "$mnt" | sed 's/p[0-9]*$//')
  img=$(losetup -nO BACK-FILE "$loopdev")
  [ -n "$img" ] || fail "no backing file for $loopdev"
  docker stop "$slug-web-1" >/dev/null
  umount "$mnt" 2>/dev/null || umount -l "$mnt"
  systemctl stop "$(systemd-escape --path --suffix=mount "$mnt")" 2>/dev/null || true
  losetup -d "$loopdev"
  mountpoint -q "$mnt" && fail "could not unmount $mnt"
  [ -z "$(ls -A "$mnt")" ] && pass "filesplit: $mnt is an empty folder on the system disk again" || miss "$mnt is not empty after the unmount: $(ls -A "$mnt")"
  docker restart "$slug-web-1" >/dev/null 2>&1 && miss "docker restart started the container onto a missing disk" || pass "filesplit: docker restart refuses (create_host_path false)"
  state=$(docker inspect -f '{{.State.Running}}' "$slug-web-1")
  [ "$state" = false ] && pass "filesplit: the container does not run" || miss "the container runs with $mnt unmounted"
  [ -z "$(ls -A "$mnt")" ] && pass "filesplit: nothing was created under the empty mount point" || miss "something appeared under $mnt: $(ls -A "$mnt")"

  # Yard sees the unmounted disk and refuses to recreate or edit.
  wait_for 60 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' '$base/api/yard/disks' | jq -r --arg m '$mnt' '[.disks[]? | select(.mount == \$m)][0].mounted')\" = false ]" || note "Yard still shows $mnt as mounted after 60 s"
  r=$(api -o /tmp/fs-409.json -w '%{http_code}' -H "Authorization: $token" -X POST "$base/api/yard/apps/$slug/recreate")
  [ "$r" = 409 ] && jq -e '.message | test("is not ready. Connect it, then try again.")' /tmp/fs-409.json >/dev/null && pass "filesplit: recreate answers 409: $(jq -r .message /tmp/fs-409.json)" || miss "recreate = $r $(cat /tmp/fs-409.json)"
  r=$(api -o /tmp/fs-409.json -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X PUT "$base/api/yard/apps/$slug/compose" -d "{\"compose\":$compose,\"env\":[],\"folders\":[]}")
  [ "$r" = 409 ] && pass "filesplit: editing the compose file answers 409" || miss "edit = $r $(cat /tmp/fs-409.json)"
  [ -z "$(ls -A "$mnt")" ] && pass "filesplit: still nothing under $mnt" || miss "something appeared under $mnt: $(ls -A "$mnt")"

  # The app is "waiting", not "failed", and an alert says so while the disk is missing (poll: disks 30 s, alerts 15 s).
  dname=$(get /api/yard/disks | jq -r --arg m "$mnt" '[.disks[]? | select(.mount == $m)][0].name // empty')
  wait_for 90 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' '$base/api/yard/apps/$slug' | jq -r '.state')\" = waiting ]" && pass "filesplit: the app's state is waiting, not failed" || miss "app state while the disk is missing: $(get "/api/yard/apps/$slug" | jq -c '{state, waitingFor}')"
  get "/api/yard/apps/$slug" | jq -e --arg d "$dname" '.waitingFor == [$d]' >/dev/null && pass "filesplit: waitingFor names the disk ($dname)" || miss "waitingFor: $(get "/api/yard/apps/$slug" | jq -c .waitingFor)"
  wait_for 60 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/alerts?state=open' | jq -e '[.[] | select(.key == \"waiting:$slug\")] | length == 1' >/dev/null" && pass "filesplit: an alert is open while the disk is missing" || miss "no open alert waiting:$slug"
  alert=$(get "/api/yard/alerts?state=open" | jq -c --arg k "waiting:$slug" '[.[] | select(.key == $k)][0] // empty')
  jq -e --arg d "$dname" '.level == "watch" and .link == "/apps/vmfiles" and (.title | test("is waiting for disk " + $d))' <<<"$alert" >/dev/null && pass "filesplit: it is a Watch alert linking to the app: $(jq -r .title <<<"$alert")" || miss "alert: $alert"
  alert_id=$(jq -r '.id // empty' <<<"$alert")

  # The disk comes back and the app starts BY ITSELF: no docker start, no Yard button. Yard hears the mount at its next
  # disk look (a uevent, or the 30 s poll) and starts the container whose start the missing disk had refused.
  # The same loop device name comes back (Yard knows the disk by it); Yard may mount the disk before this does.
  losetup -P "$loopdev" "$img" || fail "could not attach $img as $loopdev again"
  wait_for 20 test -b "$dev"
  mountpoint -q "$mnt" || mount "$mnt" 2>/dev/null || mountpoint -q "$mnt" || fail "could not mount $dev again"
  [ -f "$dir/hello.txt" ] && pass "filesplit: the files are back with the disk" || miss "no hello.txt after the remount"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Running}}' $slug-web-1)\" = true ]" && pass "filesplit: the app started by itself after the remount (no manual start)" || miss "the app did not start by itself within 90 s of the remount"
  wait_for 60 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/apps/$slug' | jq -e '.state == \"running\" and (.waitingFor // []) == []' >/dev/null" && pass "filesplit: the app's state is running again" || miss "app after the remount: $(get "/api/yard/apps/$slug" | jq -c '{state, waitingFor}')"
  wait_for 60 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/alerts?state=resolved&limit=200' | jq -e --arg id '$alert_id' '[.[] | select(.id == \$id and .resolved != \"\")] | length == 1' >/dev/null" && pass "filesplit: the alert resolved by itself" || miss "alert $alert_id did not resolve"
  get "/api/yard/audit?limit=200&action=app.start" | jq -e --arg t "app:$slug" '[.items[] | select(.target == $t) | select(tostring | test("disk returned"))] | length >= 1' >/dev/null && pass "filesplit: the start is in the audit log with the reason \"disk returned\"" || miss "no app.start audit entry with the reason disk returned for $slug"
  wait_for 60 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' '$base/api/yard/disks' | jq -r --arg m '$mnt' '[.disks[]? | select(.mount == \$m)][0].mounted')\" = true ]" || note "Yard still shows $mnt as unmounted"
  r=$(api -o /dev/null -w '%{http_code}' -H "Authorization: $token" -X POST "$base/api/yard/apps/$slug/recreate")
  [ "$r" = 202 ] && pass "filesplit: recreate is accepted again" || miss "recreate after the remount = $r"
  n=$(audit_count folder.create)
  [ "${n:-0}" -ge 1 ] && pass "filesplit: the folder creation is in the audit log" || note "no folder.create audit record found"

  # Clean up.
  remove_app "$slug"
  send DELETE "/api/yard/folders/$folder" "" >/dev/null || true
  rm -rf "${mnt:?}/apps/$slug"
  [ -z "$(docker ps -a --format '{{.Names}}' | grep -E "^$slug-" || true)" ] && pass "filesplit: the test app and its folder are removed again" || miss "leftover containers: $(docker ps -a --format '{{.Names}}' | grep -E "^$slug-")"
}

# --- moves: mass data moves between disks ------------------------------------------------------------------------
# Two 9 GB sparse loop disks, set up through Yard (mvsrc with about 3 GB of files, mvdst empty). Checks: a copy in with Yard
# restarted in the middle (the unit goes on and Yard finds it again, no second copy is started), the source disk cannot be
# ejected while it runs (409 naming the move), the result is byte for byte the source; a byte flipped in the copy while it is
# checked (the checksum verify must fail, file by file; a touch and Resume repair it); an app's files moved to the other disk
# whose app is unhealthy after the switch (the old compose goes back and the app runs on its old files again); a folder move
# and the removal of its old copy without and with the typed name and the token; the files of an app installed before the
# files split (a test app called lighthouse, one ./data) split off to the second disk. (Yard updated in the middle, and the unit
# killed, are covered by the unit tests and the `selfupdate` and `power` sections.)

mv_wait() { # mv_wait <id> <state regex> [seconds]: the move's state once it matches
  local id=$1 re=$2 n=${3:-600} st
  for _ in $(seq "$n"); do
    st=$(get "/api/yard/moves/$id" | jq -r '.state // empty')
    if [[ $st =~ $re ]]; then echo "$st"; return 0; fi
    sleep 1
  done
  echo "$st"
  return 1
}
mv_disk() { # mv_disk <image> <name> [use as JSON, default both]: a loop disk formatted and mounted through Yard; prints the disk's serial
  local img=$1 name=$2 use=${3:-'["apps","files"]'} dev key tok jid
  # 9 GB: the destination takes the 3.2 GB copy twice (the second one is the checksum test), and the plan refuses a copy that does not fit.
  truncate -s 9G "$img"
  dev=$(losetup -f --show "$img")
  partx -d "$dev" 2>/dev/null || true
  udevadm trigger --action=change "$dev" 2>/dev/null || true
  udevadm settle || true
  key=loop-$(basename "$dev")
  wait_for 60 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/disks' | jq -e --arg k '$key' '[.disks[] | select(.serial == \$k and .new)] | length == 1'" || { echo "$key is not listed" >&2; return 1; }
  tok=$(send POST "/api/yard/disks/$key/erase-confirmation" '{"typed":""}' | jq -r .token)
  jid=$(send POST "/api/yard/disks/$key/setup" "$(jq -nc --arg t "$tok" --arg n "$name" --argjson u "$use" '{mode:"format",name:$n,fs:"ext4",role:"data",use:$u,confirm:$t}')" | jq -r .jobId)
  wait_job "$jid" 120 >/dev/null || { job_log "$jid" | tail -n 8 >&2; return 1; }
  echo "$key"
}
mv_preclean() { # mv_preclean <image dir> <mount>...: a run that failed half way leaves its loop disks, mounts and records; start from nothing
  local img=$1 d m
  shift
  for m in "$@"; do
    for d in $(get /api/yard/folders | jq -r --arg m "$m" '.[] | select(.abs | startswith($m + "/")) | .id'); do send DELETE "/api/yard/folders/$d" "" >/dev/null || true; done
  done
  for m in "$@"; do umount "$m" 2>/dev/null || true; done
  for d in "$img"/*.img; do [ -e "$d" ] || continue; for m in $(losetup -j "$d" -O NAME -n 2>/dev/null); do losetup -d "$m" 2>/dev/null || true; done; done
  rm -rf "$img"
  send POST /api/yard/disks/refresh "" >/dev/null || true # the detached loops must be seen as gone before they can be forgotten
  # Yard keeps a record of each disk by its loop name, and a freed loop number comes back: forget those too.
  for m in "$@"; do
    for d in $(get /api/yard/disks | jq -r --arg m "$m" '.disks[] | select(.mount == $m) | .serial'); do send DELETE "/api/yard/disks/$d" "" >/dev/null || true; done
  done
}
# The Apps use on a loop disk binds /srv/yard/apps onto it while no app is installed. These sections move state between
# disks with the use set the way they need it; they must not depend on what else the box has installed, so each one installs a
# placeholder app of its own first (the bind is then never made: the use is a label) and removes it at the end.
mv_hold_apps() {
  remove_app mvhold
  deploy_app mvhold 'services:
  web:
    image: busybox:1.37.0
    command: ["sleep", "infinity"]
    restart: unless-stopped
'
  [ "$(get /api/yard/apps | jq '[.apps[] | select(.slug == "mvhold")] | length')" = 1 ] || fail "the placeholder app mvhold is not installed"
  ! mountpoint -q /srv/yard/apps || fail "/srv/yard/apps is a mount point before the section made any disk"
}
mv_release_apps() { remove_app mvhold; }
mv_sum() { (cd "$1" && find . -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -d' ' -f1); }
mv_plan() { send POST /api/yard/moves/plan "$1"; }

sec_moves() {
  echo "== moves"
  local img=/var/lib/yard-vm/moves SRC DST src_id dst_id src_mnt=/mnt/mvsrc dst_mnt=/mnt/mvdst plan id st before pids r tok n folder fid slug=mvapp text compose app_dir
  mv_preclean "$img" "$src_mnt" "$dst_mnt"
  mv_hold_apps
  mkdir -p "$img"
  SRC=$(mv_disk "$img/src.img" mvsrc) && DST=$(mv_disk "$img/dst.img" mvdst) || fail "moves: could not set up the two loop disks"
  mountpoint -q "$src_mnt" && mountpoint -q "$dst_mnt" && pass "moves: $src_mnt and $dst_mnt are mounted loop disks Yard set up" || fail "moves: the loop disks are not mounted"

  # About 3 GB in the source: three big random files, many small ones, a hardlink and a file whose name sorts last.
  mkdir -p "$src_mnt/Library/small"
  for i in 1 2 3; do head -c 1G /dev/urandom >"$src_mnt/Library/big$i.bin"; done
  for i in $(seq 1 500); do head -c 4096 /dev/urandom >"$src_mnt/Library/small/f$i.dat"; done
  ln "$src_mnt/Library/small/f1.dat" "$src_mnt/Library/small/hardlink.dat"
  head -c 65536 /dev/urandom >"$src_mnt/Library/zzzz-last.bin"
  before=$(mv_sum "$src_mnt/Library")
  folder=$(send POST /api/yard/folders "$(jq -nc --arg d "$(get /api/yard/disks | jq -r --arg k "$DST" '.disks[] | select(.serial == $k) | .id')" '{name:"MV inbox",disk:$d,path:"Inbox"}')" | jq -r '.id // empty')
  [ -n "$folder" ] && pass "moves: the folder \"MV inbox\" is on the destination disk" || fail "moves: no folder on $DST"

  # --- Plan and a copy in, with Yard restarted in the middle ---
  plan=$(mv_plan "$(jq -nc --arg f "$folder" '{kind:"copy-in",sources:["/mnt/mvsrc/Library"],destFolder:$f,options:{verifyChecksum:true,lowPriority:true}}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  jq -e '.plan.ok == true and .plan.files >= 503 and .plan.bytes > 3000000000 and (.plan.disks | length) == 2 and .plan.estimateSeconds > 0' <<<"$plan" >/dev/null && pass "moves: the plan counts $(jq -r .plan.files <<<"$plan") files, $(jq -r .plan.bytes <<<"$plan") bytes, about $(jq -r .plan.estimateSeconds <<<"$plan") s" || fail "moves: plan: $(jq -c '{message, plan}' <<<"$plan")"
  [ -z "$(ls -A "$dst_mnt/Inbox")" ] && pass "moves: a plan writes nothing" || miss "moves: $dst_mnt/Inbox is not empty after a plan"
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && pass "moves: start is accepted" || fail "moves: start"
  # The copy itself can take three seconds when the files are in the page cache (Yard stores progress every 5 s, so a
  # fast copy may never show bytes while it is "running"); the checksum check that follows reads both disks and takes
  # much longer. So the move is "in flight" while it is running or verifying; the unit and the eject refusal are
  # checked then, and the copied bytes are checked in the report once it is done.
  wait_for 120 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/moves/$id' | jq -e '.state == \"running\" or .state == \"verifying\"'" && pass "moves: it is in flight (running or verifying)" || miss "moves: not in flight: $(get "/api/yard/moves/$id" | jq -c '{state, phase, progress, error}')"
  systemctl is-active --quiet "yard-move-$id" && pass "moves: rsync runs in the host unit yard-move-$id" || miss "moves: the unit is not active"
  r=$(code_of POST "/api/yard/disks/$SRC/eject")
  [ "$r" = 409 ] && pass "moves: the source disk cannot be ejected while the move runs (409)" || miss "moves: eject answered $r"
  r=$(send POST "/api/yard/disks/$SRC/eject" | jq -r .message)
  [[ $r == *"A move is using this disk"* ]] && pass "moves: the 409 names the move: $r" || miss "moves: eject message: $r"
  docker restart yard >/dev/null
  yard_up 180 || fail "moves: Yard does not answer after its restart"
  sign_in "$NAME" "$PASSWORD" "$SECRET" 2>/dev/null || token=$(sed -n 's/^TOKEN=//p' "$HOST_STATE" | tail -n 1)
  st=$(get "/api/yard/moves/$id" | jq -r .state)
  [[ $st == running || $st == verifying || $st == done ]] && pass "moves: after Yard restarted the move is $st (found again by its unit)" || miss "moves: state after the restart: $st $(get "/api/yard/moves/$id" | jq -c '{phase, error}')"
  mv_wait "$id" '^(done|failed|paused)$' 900 >/dev/null
  st=$(get "/api/yard/moves/$id" | jq -r .state)
  [ "$st" = done ] && pass "moves: the copy in is done" || fail "moves: ended $st: $(get "/api/yard/moves/$id" | jq -c '{phase, error, report}')"
  n=$(journalctl -u "yard-move-$id" --no-pager 2>/dev/null | grep -c 'Started yard-move' || true)
  [ "${n:-0}" -le 2 ] && pass "moves: the unit was started $n times (copy and check), not again after Yard restarted" || miss "moves: the unit was started $n times"
  [ "$(mv_sum "$dst_mnt/Inbox/Library")" = "$before" ] && pass "moves: the copy is byte for byte the source" || miss "moves: the checksums differ"
  [ "$(mv_sum "$src_mnt/Library")" = "$before" ] && pass "moves: the source is untouched" || miss "moves: the source changed"
  [ "$(stat -c %i "$dst_mnt/Inbox/Library/small/f1.dat")" = "$(stat -c %i "$dst_mnt/Inbox/Library/small/hardlink.dat")" ] && pass "moves: the hardlink is a hardlink in the copy" || miss "moves: the hardlink was copied as two files"
  get "/api/yard/moves/$id" | jq -e '.report.copiedBytes > 3000000000 and .report.copiedFiles >= 503' >/dev/null && pass "moves: the report counts the copied bytes and files" || miss "moves: report counts: $(get "/api/yard/moves/$id" | jq -c .report)"
  get "/api/yard/moves/$id" | jq -e '.report.verified == true and .report.verifyMode == "checksum" and .report.differenceCount == 0' >/dev/null && pass "moves: the report says verified by checksum" || miss "moves: report: $(get "/api/yard/moves/$id" | jq -c .report)"
  for a in move.plan move.start; do [ "$(audit_count "$a")" -ge 1 ] && pass "moves: $a is audited" || miss "moves: no $a audit record"; done

  # --- A byte flipped in the copy while it is checked: the checksum verify must catch it ---
  plan=$(mv_plan "$(jq -nc --arg f "$folder" '{kind:"copy-in",sources:["/mnt/mvsrc/Library"],destFolder:$f,subpath:"Second",options:{verifyChecksum:true,lowPriority:false}}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && pass "moves: a second copy in starts" || fail "moves: second start"
  for _ in $(seq 1200); do
    [ "$(get "/api/yard/moves/$id" | jq -r .phase)" = verify ] && break
    sleep 0.2
  done
  # zzzz-last.bin sorts last in rsync's list, so it is read last: flip one byte and keep its size and time.
  f="$dst_mnt/Inbox/Second/Library/zzzz-last.bin"
  printf '\x5a' | dd of="$f" bs=1 seek=100 count=1 conv=notrunc 2>/dev/null
  touch -r "$src_mnt/Library/zzzz-last.bin" "$f"
  st=$(mv_wait "$id" '^(done|failed)$' 900)
  [ "$st" = failed ] && pass "moves: the verify failed after a byte was flipped" || miss "moves: the move ended $st although a byte was flipped"
  get "/api/yard/moves/$id" | jq -e '.report.differenceCount == 1 and (.report.differences[0].path | endswith("zzzz-last.bin")) and .report.verified == false' >/dev/null && pass "moves: the report lists the file: $(get "/api/yard/moves/$id" | jq -r '.report.differences[0].path')" || miss "moves: report: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  r=$(code_of POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"Library"}')
  [ "$r" = 409 ] && pass "moves: the old copy of an unverified move cannot be removed (409)" || miss "moves: remove-source confirmation answered $r"
  touch "$f" # a new time: the copy again sees it differs
  [ "$(code_of POST "/api/yard/moves/$id/resume")" = 202 ] && pass "moves: Resume copies the file again" || miss "moves: resume was refused"
  st=$(mv_wait "$id" '^(done|failed)$' 900)
  [ "$st" = done ] && [ "$(mv_sum "$dst_mnt/Inbox/Second/Library")" = "$before" ] && pass "moves: after Resume the copy is byte for byte the source" || miss "moves: after resume: $st $(get "/api/yard/moves/$id" | jq -c '{error, report}')"

  # --- An app's files, unhealthy after the switch: it must roll back ---
  slug=mvapp
  app_dir=$src_mnt/apps/$slug/files
  remove_app "$slug"
  src_id=$(get /api/yard/disks | jq -r --arg k "$SRC" '.disks[] | select(.serial == $k) | .id')
  send POST /api/yard/folders "$(jq -nc --arg d "$src_id" --arg p "apps/$slug/files" '{name:"MV app files",disk:$d,path:$p}')" >/dev/null
  echo app-data >"$app_dir/data.txt"
  # The container records the device of /files on its first start; the health check passes only while /files is still that
  # device, so it fails once the files are on the other disk. ($$ is compose's escape for a literal dollar.)
  text=$(cat <<'YML'
services:
  web:
    image: busybox:1.37.0
    command:
      - sh
      - -c
      - |
        [ -f /data/devid ] || awk '$$5=="/files"{print $$3}' /proc/self/mountinfo > /data/devid
        exec httpd -f -p 18094 -h /files
    ports:
      - "18094:18094"
    restart: unless-stopped
    healthcheck:
      test:
        - CMD-SHELL
        - |
          test "$$(awk '$$5=="/files"{print $$3}' /proc/self/mountinfo)" = "$$(cat /data/devid)"
      interval: 2s
      timeout: 2s
      retries: 2
      start_period: 3s
    volumes:
      - ./data:/data
      - type: bind
        source: __DIR__
        target: /files
        bind:
          create_host_path: false
YML
  )
  text=${text//__DIR__/$app_dir}
  compose=$(printf '%s' "$text" | jq -Rs .)
  r=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":[],\"folders\":[\"/srv/yard/apps/$slug/data\"]}")
  id=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$id" ] && wait_job "$id" 300 >/dev/null && pass "moves: the test app is deployed with its files on $src_mnt" || fail "moves: deploy of $slug: $r"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-web-1)\" = healthy ]" && pass "moves: the app is healthy before the move" || fail "moves: the app is not healthy before the move"
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg s "$app_dir" --arg d "$DST" '{kind:"app-files",app:$a,sources:[$s],destDisk:$d}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  jq -e '.plan.ok == true and (.plan.appStops | length) == 1' <<<"$plan" >/dev/null && pass "moves: the plan names the app it will stop" || fail "moves: app plan: $(jq -c '{message, plan}' <<<"$plan")"
  before=$(cat "$(ls -d /srv/yard/apps/$slug)/compose.yml" | sha256sum)
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && pass "moves: the app move starts" || fail "moves: app move start"
  st=$(mv_wait "$id" '^(done|failed|paused)$' 600)
  [ "$st" = failed ] && pass "moves: the move failed because the app was not healthy on the new disk" || miss "moves: the app move ended $st: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  get "/api/yard/moves/$id" | jq -e '.report.rolledBack == true and (.error | test("old files"))' >/dev/null && pass "moves: the report says it rolled back: $(get "/api/yard/moves/$id" | jq -r '.error | .[0:140]')" || miss "moves: no rollback in the report: $(get "/api/yard/moves/$id" | jq -c .report)"
  [ "$(sha256sum <"/srv/yard/apps/$slug/compose.yml")" = "$before" ] && pass "moves: the compose file is exactly as it was" || miss "moves: the compose file changed"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-web-1)\" = healthy ]" && pass "moves: the app runs healthy on its old files again" || miss "moves: the app is not healthy after the rollback"
  [ "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/files"}}{{.Source}}{{end}}{{end}}' "$slug-web-1")" = "$app_dir" ] && pass "moves: /files is mounted from the old place" || miss "moves: mount: $(docker inspect -f '{{range .Mounts}}{{.Source}} {{end}}' "$slug-web-1")"
  [ "$(cat "$app_dir/data.txt")" = app-data ] && [ -f "$dst_mnt/apps/$slug/files/data.txt" ] && pass "moves: the old files are intact and the copy is kept" || miss "moves: files after the rollback"
  [ "$(code_of POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"files"}')" = 409 ] && pass "moves: a rolled back move has no old copy to remove (409)" || miss "moves: remove-source after a rollback"
  remove_app "$slug"

  # --- A folder move, and removing its old copy: refused without the name and the token, done with them ---
  mkdir -p "$src_mnt/Movable/sub"
  head -c 1048576 /dev/urandom >"$src_mnt/Movable/a.bin"
  head -c 4096 /dev/urandom >"$src_mnt/Movable/sub/b.bin"
  before=$(mv_sum "$src_mnt/Movable")
  fid=$(send POST /api/yard/folders "$(jq -nc --arg d "$src_id" '{name:"MV movable",disk:$d,path:"Movable"}')" | jq -r '.id // empty')
  plan=$(mv_plan "$(jq -nc --arg f "$fid" --arg d "$DST" '{kind:"folder",folder:$f,destDisk:$d,destPath:"Movable"}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] || fail "moves: folder move start: $plan"
  st=$(mv_wait "$id" '^(done|failed|paused)$' 300)
  [ "$st" = done ] && pass "moves: the folder move is done" || fail "moves: folder move ended $st: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  get /api/yard/folders | jq -e --arg f "$fid" '.[] | select(.id == $f) | .abs == "/mnt/mvdst/Movable"' >/dev/null && pass "moves: the folder record points at the new disk" || miss "moves: folder: $(get /api/yard/folders | jq -c --arg f "$fid" '.[] | select(.id == $f)')"
  [ "$(mv_sum "$dst_mnt/Movable")" = "$before" ] && [ -d "$src_mnt/Movable" ] && pass "moves: the copy matches and the old copy is still there" || miss "moves: folder copy"
  r=$(code_of POST "/api/yard/moves/$id/remove-source" '{}')
  [ "$r" = 400 ] && [ -d "$src_mnt/Movable" ] && pass "moves: remove-source without a token is refused ($r)" || miss "moves: remove-source without a token answered $r"
  r=$(code_of POST "/api/yard/moves/$id/remove-source" '{"confirm":"not-a-token"}')
  [ "$r" = 400 ] && [ -d "$src_mnt/Movable" ] && pass "moves: remove-source with a made-up token is refused ($r)" || miss "moves: remove-source with a bad token answered $r"
  r=$(code_of POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"movable"}')
  [ "$r" = 400 ] && pass "moves: a wrongly typed folder name gets no token ($r)" || miss "moves: a wrong name answered $r"
  tok=$(send POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"Movable"}' | jq -r .token)
  [ "$(code_of POST "/api/yard/moves/$id/remove-source" "{\"confirm\":\"$tok\"}")" = 202 ] && pass "moves: remove-source with the typed name and the token is accepted" || miss "moves: remove-source with a token"
  wait_for 120 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/moves/$id' | jq -e '.report.sourceRemoved == true'" && pass "moves: the old copy is removed" || miss "moves: not removed: $(get "/api/yard/moves/$id" | jq -c .report)"
  [ ! -e "$src_mnt/Movable" ] && [ -d "$dst_mnt/Movable" ] && [ -d "$src_mnt/Library" ] && pass "moves: only the move's own folder went; the new copy and the rest stay" || miss "moves: after removal: $(ls "$src_mnt")"
  [ "$(code_of POST "/api/yard/moves/$id/remove-source" "{\"confirm\":\"$tok\"}")" != 202 ] && pass "moves: the token works once" || miss "moves: the token worked twice"
  [ "$(audit_count move.remove-source)" -ge 1 ] && [ "$(audit_count move.switch)" -ge 1 ] && pass "moves: move.switch and move.remove-source are audited" || miss "moves: audit"

  # --- An app's state to another Apps disk: plan, copy while running, stop, last pass, verify, switch, keep the old copy ---
  slug=mvstate
  remove_app "$slug"
  text=$(cat <<'YML'
services:
  web:
    image: busybox:1.37.0
    command: ["sh", "-c", "echo ok > /data/health.txt; exec httpd -f -p 18095 -h /data"]
    ports:
      - "18095:18095"
    restart: unless-stopped
    healthcheck:
      test: ["CMD-SHELL", "wget -q -O /dev/null http://127.0.0.1:18095/health.txt"]
      interval: 2s
      timeout: 2s
      retries: 2
      start_period: 3s
    volumes:
      - ./data:/data
YML
  )
  compose=$(printf '%s' "$text" | jq -Rs .)
  r=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":[],\"folders\":[\"/srv/yard/apps/$slug/data\"]}")
  id=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$id" ] && wait_job "$id" 300 >/dev/null && pass "moves: the state test app is deployed with its state in ./data on the system disk" || fail "moves: deploy of $slug: $r"
  echo app-state >"/srv/yard/apps/$slug/data/state.txt"
  head -c 1048576 /dev/urandom >"/srv/yard/apps/$slug/data/blob.bin"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-web-1)\" = healthy ]" && pass "moves: the state test app is healthy before the move" || fail "moves: the state test app is not healthy"
  r=$(code_of POST /api/yard/moves/plan "$(jq -nc --arg a "$slug" '{kind:"app-state",app:$a,destDisk:"NO-SUCH-DISK"}')")
  [ "$r" = 400 ] && pass "moves: a state move to an unknown disk is refused (400)" || miss "moves: unknown disk answered $r"
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg d "$DST" '{kind:"app-state",app:$a,destDisk:$d}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  jq -e --arg s "/srv/yard/apps/$slug/data" --arg d "$dst_mnt/apps/$slug" '.kind == "app-state" and .plan.ok == true and .sources == [$s] and .destination == $d and (.plan.appStops | length) == 1' <<<"$plan" >/dev/null && pass "moves: the state plan takes ./data, goes to $dst_mnt/apps/$slug and names the app it will stop" || fail "moves: state plan: $(jq -c '{message, sources, destination, plan}' <<<"$plan")"
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && pass "moves: the state move starts" || fail "moves: state move start"
  st=$(mv_wait "$id" '^(done|failed|paused)$' 600)
  [ "$st" = done ] && pass "moves: the state move is done" || fail "moves: the state move ended $st: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  get "/api/yard/moves/$id" | jq -e '.report.verified == true and .report.appStopped == false and .report.rolledBack != true' >/dev/null && pass "moves: it was verified and the app is not left stopped" || miss "moves: state report: $(get "/api/yard/moves/$id" | jq -c .report)"
  [ "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' "$slug-web-1")" = "$dst_mnt/apps/$slug/data" ] && pass "moves: /data is now mounted from $dst_mnt/apps/$slug/data" || miss "moves: mount: $(docker inspect -f '{{range .Mounts}}{{.Source}} {{end}}' "$slug-web-1")"
  grep -q 'create_host_path: false' "/srv/yard/apps/$slug/compose.yml" && grep -q "source: $dst_mnt/apps/$slug/data" "/srv/yard/apps/$slug/compose.yml" && pass "moves: the compose file binds the new place and Docker may not create it" || miss "moves: compose: $(cat "/srv/yard/apps/$slug/compose.yml")"
  [ "$(cat "$dst_mnt/apps/$slug/data/state.txt")" = app-state ] && cmp -s "$dst_mnt/apps/$slug/data/blob.bin" "/srv/yard/apps/$slug/data/blob.bin" && pass "moves: the state is the same in the old and the new place" || miss "moves: state differs"
  [ "$(code_of POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"state"}')" = 400 ] && pass "moves: a wrongly typed name gets no token for the old state (400)" || miss "moves: wrong name"
  tok=$(send POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"data"}' | jq -r .token)
  [ -f "/srv/yard/apps/$slug/data/state.txt" ] && [ -f "/srv/yard/apps/$slug/compose.yml" ] && pass "moves: the old state is kept until the person removes it" || miss "moves: the old state was removed early"
  [ "$(code_of POST "/api/yard/moves/$id/remove-source" "{\"confirm\":\"$tok\"}")" = 202 ] && pass "moves: removing the old state with the typed name and the token is accepted" || miss "moves: remove old state"
  wait_for 120 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/moves/$id' | jq -e '.report.sourceRemoved == true'" && pass "moves: the old state is removed" || miss "moves: not removed: $(get "/api/yard/moves/$id" | jq -c .report)"
  [ ! -e "/srv/yard/apps/$slug/data" ] && [ -f "/srv/yard/apps/$slug/compose.yml" ] && [ "$(docker inspect -f '{{.State.Health.Status}}' "$slug-web-1")" = healthy ] && pass "moves: only ./data went; the app's compose file stays and the app is healthy" || miss "moves: after removing the old state"
  SYSD=$(get /api/yard/disks | jq -r '[.disks[] | select(.role == "system")][0].serial')
  # Move the state to the system disk and back again onto the copy Yard kept ("Reuse the kept old copy").
  # Move B (state back to the system disk) leaves its old copy on $dst_mnt; move C (to $dst_mnt again) lands on exactly that copy.
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg d "$SYSD" '{kind:"app-state",app:$a,destDisk:$d}')")
  idb=$(jq -r '.id // empty' <<<"$plan")
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$idb\"}")" = 202 ] && [ "$(mv_wait "$idb" '^(done|failed|paused)$' 600)" = done ] && pass "moves: the state moves back to the system disk" || fail "moves: move back: $(get "/api/yard/moves/$idb" | jq -c '{error, report}')"
  echo changed-on-system >"/srv/yard/apps/$slug/data/state.txt"
  rm -f "/srv/yard/apps/$slug/data/blob.bin"
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg d "$DST" '{kind:"app-state",app:$a,destDisk:$d}')")
  idc=$(jq -r '.id // empty' <<<"$plan")
  jq -e --arg p "$dst_mnt/apps/$slug/data" --arg m "$idb" '.plan.ok == true and (.plan.reuses | length) == 1 and .plan.reuses[0].path == $p and .plan.reuses[0].moveId == $m and (.plan.reuses[0].message | test("holds the copy Yard kept from the move on"))' <<<"$plan" >/dev/null && pass "moves: the plan allows the kept old copy and says so" || fail "moves: reuse plan: $(jq -c '{plan}' <<<"$plan")"
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$idc\"}")" = 202 ] && [ "$(mv_wait "$idc" '^(done|failed|paused)$' 600)" = done ] && pass "moves: the state moves onto the kept copy" || fail "moves: reuse move: $(get "/api/yard/moves/$idc" | jq -c '{error, report}')"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-web-1)\" = healthy ]" && pass "moves: the app is healthy on the reused copy" || miss "moves: not healthy after the reuse"
  [ "$(cat "$dst_mnt/apps/$slug/data/state.txt")" = changed-on-system ] && [ ! -e "$dst_mnt/apps/$slug/data/blob.bin" ] && diff -r "/srv/yard/apps/$slug/data" "$dst_mnt/apps/$slug/data" >/dev/null && pass "moves: the reused copy matches the source, and a file gone from the source is gone from it" || miss "moves: contents differ"
  [ "$(code_of POST "/api/yard/moves/$idb/remove-source/confirmation" '{"name":"data"}')" = 409 ] && get "/api/yard/moves/$idb" | jq -e '.report.sourceReused == true and .report.reusedBy == "'"$idc"'"' >/dev/null && pass "moves: the earlier move's copy is in use again and cannot be removed (409)" || miss "moves: reused copy removal: $(get "/api/yard/moves/$idb" | jq -c .report)"
  remove_app "$slug"

  # --- Files split off ./data. Not verified on a VM. ---
  # Yard knows a suite app's files path from its catalogue entry, so the test app must be called lighthouse (its files path is
  # /data/books, in the bind ./data:/data) and its service lighthouse; the image is busybox. A VM that has the real Lighthouse
  # installed loses it here, like every other section removes what it needs.
  slug=lighthouse
  app_dir=/srv/yard/apps/$slug
  remove_app "$slug"
  text=$(cat <<'YML'
services:
  lighthouse:
    image: busybox:1.37.0
    command: ["sh", "-c", "mkdir -p /data/books; exec httpd -f -p 18096 -h /data"]
    ports:
      - "18096:18096"
    restart: unless-stopped
    healthcheck:
      test: ["CMD-SHELL", "wget -q -O /dev/null http://127.0.0.1:18096/books/a.txt"]
      interval: 2s
      timeout: 2s
      retries: 2
      start_period: 3s
    volumes:
      - ./data:/data
YML
  )
  mkdir -p "$app_dir/data/books"
  echo state >"$app_dir/data/state.txt"
  echo book-one >"$app_dir/data/books/a.txt"
  compose=$(printf '%s' "$text" | jq -Rs .)
  r=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":[],\"folders\":[\"$app_dir/data\"]}")
  id=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$id" ] && wait_job "$id" 300 >/dev/null && pass "moves: the pre-split test app (lighthouse, one ./data, no label) is deployed" || fail "moves: deploy of $slug: $r"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-lighthouse-1)\" = healthy ]" && pass "moves: it is healthy before the split" || fail "moves: the split test app is not healthy"
  get /api/yard/prebuilt | jq -e '.entries[] | select(.id == "lighthouse") | .placement.filesInState == true' >/dev/null && pass "moves: the catalogue says its files are in ./data (filesInState)" || miss "moves: placement: $(get /api/yard/prebuilt | jq -c '.entries[] | select(.id == "lighthouse") | .placement')"
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg d "$DST" '{kind:"app-files",app:$a,destDisk:$d}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  jq -e --arg s "$app_dir/data/books" --arg d "$dst_mnt/apps/$slug" '.plan.ok == true and .sources == [$s] and .destination == $d and .plan.confirmName == "books" and (.plan.appStops | length) == 1' <<<"$plan" >/dev/null && pass "moves: the split plan takes ./data/books, goes to $dst_mnt/apps/$slug and names the app it will stop" || fail "moves: split plan: $(jq -c '{message, sources, destination, plan}' <<<"$plan")"
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && pass "moves: the split starts" || fail "moves: split start"
  st=$(mv_wait "$id" '^(done|failed|paused)$' 600)
  [ "$st" = done ] && pass "moves: the split is done" || fail "moves: the split ended $st: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  get "/api/yard/moves/$id" | jq -e '.report.verified == true and .report.appStopped == false and .report.rolledBack != true' >/dev/null && pass "moves: it was verified and the app is not left stopped" || miss "moves: split report: $(get "/api/yard/moves/$id" | jq -c .report)"
  grep -q "source: $dst_mnt/apps/$slug/books" "$app_dir/compose.yml" && grep -q 'target: /data/books' "$app_dir/compose.yml" && grep -q 'create_host_path: false' "$app_dir/compose.yml" && grep -q 'yard.files: /data/books' "$app_dir/compose.yml" && grep -q -- '- ./data:/data' "$app_dir/compose.yml" && pass "moves: the compose file has the fresh install's mount and label, and keeps ./data" || miss "moves: compose: $(cat "$app_dir/compose.yml")"
  [ "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data/books"}}{{.Source}}{{end}}{{end}}' "$slug-lighthouse-1")" = "$dst_mnt/apps/$slug/books" ] && [ "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' "$slug-lighthouse-1")" = "$app_dir/data" ] && pass "moves: /data/books is mounted from $dst_mnt/apps/$slug/books over ./data, which stays" || miss "moves: mounts: $(docker inspect -f '{{range .Mounts}}{{.Destination}}={{.Source}} {{end}}' "$slug-lighthouse-1")"
  [ "$(docker exec "$slug-lighthouse-1" cat /data/books/a.txt)" = book-one ] && [ "$(cat "$dst_mnt/apps/$slug/books/a.txt")" = book-one ] && pass "moves: the app reads its files from the new disk" || miss "moves: contents"
  docker exec "$slug-lighthouse-1" sh -c 'echo book-two > /data/books/b.txt'
  [ -f "$dst_mnt/apps/$slug/books/b.txt" ] && [ ! -e "$app_dir/data/books/b.txt" ] && pass "moves: a new file lands on the new disk, not in ./data" || miss "moves: a new file went to $(ls "$app_dir/data/books" "$dst_mnt/apps/$slug/books")"
  get /api/yard/folders | jq -e --arg p "$dst_mnt/apps/$slug/books" '.[] | select(.name == "Lighthouse files" and .abs == $p)' >/dev/null && pass "moves: the folder \"Lighthouse files\" is recorded on the destination disk" || miss "moves: folders: $(get /api/yard/folders | jq -c '[.[] | {name, abs}]')"
  get /api/yard/prebuilt | jq -e '.entries[] | select(.id == "lighthouse") | .placement.filesInState == false and .placement.files.serial != null' >/dev/null && pass "moves: the offer is gone and the catalogue says where the files are" || miss "moves: placement after: $(get /api/yard/prebuilt | jq -c '.entries[] | select(.id == "lighthouse") | .placement')"
  [ -f "$app_dir/data/books/a.txt" ] && pass "moves: the old copy in ./data/books is kept until the person removes it" || miss "moves: the old copy is gone early"
  [ "$(code_of POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"data"}')" = 400 ] && pass "moves: ./data is not the word to type (400)" || miss "moves: wrong name"
  tok=$(send POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"books"}' | jq -r .token)
  [ "$(code_of POST "/api/yard/moves/$id/remove-source" "{\"confirm\":\"$tok\"}")" = 202 ] && pass "moves: removing the old copy with the typed name and the token is accepted" || miss "moves: remove the old files"
  wait_for 120 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/moves/$id' | jq -e '.report.sourceRemoved == true'" && pass "moves: the old copy is removed" || miss "moves: not removed: $(get "/api/yard/moves/$id" | jq -c .report)"
  [ -d "$app_dir/data/books" ] && [ -z "$(ls -A "$app_dir/data/books")" ] && [ -f "$app_dir/data/state.txt" ] && [ -f "$app_dir/compose.yml" ] && pass "moves: only the contents of ./data/books went; the folder, ./data and the compose file stay" || miss "moves: after removing: $(ls -A "$app_dir/data" "$app_dir/data/books")"
  [ "$(docker inspect -f '{{.State.Health.Status}}' "$slug-lighthouse-1")" = healthy ] && [ "$(cat "$dst_mnt/apps/$slug/books/b.txt")" = book-two ] && pass "moves: the app is healthy and its files are untouched on the new disk" || miss "moves: after removing the old copy"
  # The files go back to the system disk, which holds ./data: the reverse of the split.
  # The old copy in ./data/books was emptied above (the folder stays), so it is an empty destination.
  SYSD=$(get /api/yard/disks | jq -r '[.disks[] | select(.role == "system")][0].serial')
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg d "$SYSD" '{kind:"app-files",app:$a,destDisk:$d}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  jq -e --arg s "$dst_mnt/apps/$slug/books" --arg d "$app_dir/data/books" '.plan.ok == true and .sources == [$s] and .pairs[0].dst == $d and .plan.confirmName == "books"' <<<"$plan" >/dev/null && pass "moves: the plan takes the files back into ./data/books on the system disk" || fail "moves: unsplit plan: $(jq -c '{message, sources, pairs, plan}' <<<"$plan")"
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && [ "$(mv_wait "$id" '^(done|failed|paused)$' 600)" = done ] && pass "moves: the files move back to the system disk" || fail "moves: unsplit: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-lighthouse-1)\" = healthy ]" && pass "moves: the app is healthy after the files moved back" || miss "moves: not healthy after the unsplit"
  ! grep -q "source: $dst_mnt" "$app_dir/compose.yml" && grep -q 'yard.files: /data/books' "$app_dir/compose.yml" && grep -q -- '- ./data:/data' "$app_dir/compose.yml" && pass "moves: the compose file has no second bind, keeps ./data and the yard.files label" || miss "moves: compose: $(cat "$app_dir/compose.yml")"
  [ "$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/data/books"}}{{.Source}}{{end}}{{end}}' "$slug-lighthouse-1")" = "" ] && [ "$(cat "$app_dir/data/books/b.txt")" = book-two ] && [ "$(docker exec "$slug-lighthouse-1" cat /data/books/b.txt)" = book-two ] && pass "moves: the files are in ./data/books and the app reads them there" || miss "moves: contents after the unsplit"
  tok=$(send POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"books"}' | jq -r .token)
  [ "$(code_of POST "/api/yard/moves/$id/remove-source" "{\"confirm\":\"$tok\"}")" = 202 ] && wait_for 120 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/moves/$id' | jq -e '.report.sourceRemoved == true'" && [ ! -e "$dst_mnt/apps/$slug/books" ] && [ -f "$app_dir/data/books/b.txt" ] && [ -f "$app_dir/compose.yml" ] && pass "moves: removing the old copy took the folder on the Files disk and nothing of the app folder" || miss "moves: removing after the unsplit"
  remove_app "$slug"

  # --- Split an app that has no files folder yet (a Lighthouse with no books). Not verified on a VM. ---
  # The stand-in creates /data/health.txt only, never /data/books, so ./data/books does not exist when the split is planned.
  slug=lighthouse
  app_dir=/srv/yard/apps/$slug
  remove_app "$slug"
  text=$(cat <<'YML'
services:
  lighthouse:
    image: busybox:1.37.0
    command: ["sh", "-c", "echo ok > /data/health.txt; exec httpd -f -p 18096 -h /data"]
    ports:
      - "18096:18096"
    restart: unless-stopped
    healthcheck:
      test: ["CMD-SHELL", "wget -q -O /dev/null http://127.0.0.1:18096/health.txt"]
      interval: 2s
      timeout: 2s
      retries: 2
      start_period: 3s
    volumes:
      - ./data:/data
YML
  )
  mkdir -p "$app_dir/data"
  compose=$(printf '%s' "$text" | jq -Rs .)
  r=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":[],\"folders\":[\"$app_dir/data\"]}")
  id=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$id" ] && wait_job "$id" 300 >/dev/null && pass "moves: the empty test app (lighthouse, no ./data/books) is deployed" || fail "moves: deploy of $slug: $r"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-lighthouse-1)\" = healthy ]" && pass "moves: it is healthy before the split" || fail "moves: the empty test app is not healthy"
  [ ! -e "$app_dir/data/books" ] && pass "moves: ./data/books does not exist yet" || miss "moves: ./data/books exists"
  plan=$(mv_plan "$(jq -nc --arg a "$slug" --arg d "$DST" '{kind:"app-files",app:$a,destDisk:$d}')")
  id=$(jq -r '.id // empty' <<<"$plan")
  jq -e --arg s "$app_dir/data/books" '.plan.ok == true and .sources == [$s] and .plan.files == 0 and .plan.bytes == 0 and .plan.items[0].missing == true and (.plan.notes[0] | test("Lighthouse has no books yet\\. Yard makes the folder on .* and points Lighthouse at it; nothing is copied\\."))' <<<"$plan" >/dev/null && pass "moves: the plan says Lighthouse has no books yet and copies nothing" || fail "moves: empty plan: $(jq -c '{message, sources, plan}' <<<"$plan")"
  [ "$(code_of POST /api/yard/moves "{\"plan\":\"$id\"}")" = 202 ] && [ "$(mv_wait "$id" '^(done|failed|paused)$' 600)" = done ] && pass "moves: the split of the empty app is done" || fail "moves: empty split: $(get "/api/yard/moves/$id" | jq -c '{error, report}')"
  [ -d "$dst_mnt/apps/$slug/books" ] && [ -z "$(ls -A "$dst_mnt/apps/$slug/books")" ] && pass "moves: the folder was made on the destination disk, empty" || miss "moves: destination: $(ls -la "$dst_mnt/apps/$slug")"
  grep -q "source: $dst_mnt/apps/$slug/books" "$app_dir/compose.yml" && grep -q 'yard.files: /data/books' "$app_dir/compose.yml" && pass "moves: the compose file has the fresh install's mount and label" || miss "moves: compose: $(cat "$app_dir/compose.yml")"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' $slug-lighthouse-1)\" = healthy ]" && pass "moves: the app is healthy on the new folder" || miss "moves: not healthy after the empty split"
  docker exec "$slug-lighthouse-1" sh -c 'echo first > /data/books/first.txt'
  # Docker makes an empty ./data/books as the mount point, so test for the file, not the folder.
  [ -f "$dst_mnt/apps/$slug/books/first.txt" ] && [ ! -e "$app_dir/data/books/first.txt" ] && pass "moves: the app's first file lands on the new disk" || miss "moves: first file: $(ls "$dst_mnt/apps/$slug/books")"
  get "/api/yard/moves/$id" | jq -e '.report.noOldCopy == true' >/dev/null && [ "$(code_of POST "/api/yard/moves/$id/remove-source/confirmation" '{"name":"books"}')" = 409 ] && pass "moves: nothing was left behind, so no old copy is offered (409)" || miss "moves: old copy of the empty split: $(get "/api/yard/moves/$id" | jq -c .report)"
  remove_app "$slug"

  # Clean up.
  for fid2 in $(get /api/yard/folders | jq -r '.[] | select(.name | startswith("MV ")) | .id'); do send DELETE "/api/yard/folders/$fid2" "" >/dev/null || true; done
  mv_release_apps
  for k in "$SRC" "$DST"; do code_of POST "/api/yard/disks/$k/eject" >/dev/null; done
  # Detach the loops and forget their records: the next section's loop disks get the same loop numbers, and a record left
  # under that name makes the new disk look known instead of new.
  mv_preclean "$img" "$src_mnt" "$dst_mnt"
  pass "moves: the test disks are ejected and removed"
}

# --- appsdisk: the box-wide Apps disk ("State on another disk"). Not verified on a VM. --------------------------------------
# Run on its own, from a fresh state: the bind exists only while no app is installed, so the section removes every app first (the
# demo app included; vm.sh can deploy it again) and makes two 9 GB sparse loop disks. A disk given the apps use gets /srv/yard/apps
# bound from <mount>/yard-apps in Yard's fstab block and mounted now; an app deployed afterwards lands on it; /srv/yard/apps not
# being a mount point stops a recreate with a 409; and once an app is installed a second Apps disk is accepted without a bind.
sec_appsdisk() {
  echo "== appsdisk"
  local img=/var/lib/yard-vm/appsdisk mnt=/mnt/apfast slug=vmappsdisk slugs s FAST SECOND r
  mv_preclean "$img" "$mnt" /mnt/apsecond
  umount /srv/yard/apps 2>/dev/null || true
  slugs=$(get /api/yard/apps | jq -r '.apps[] | select(.managed) | .slug')
  for s in $slugs; do remove_app "$s"; note "removed app $s: the bind is made only while no app is installed"; done
  [ "$(get /api/yard/apps | jq '[.apps[] | select(.managed)] | length')" = 0 ] && pass "appsdisk: no app is installed" || fail "appsdisk: apps are still installed"
  mkdir -p "$img"
  FAST=$(mv_disk "$img/fast.img" apfast '["files"]') || fail "appsdisk: could not set up the loop disk"
  mountpoint -q "$mnt" && pass "appsdisk: $mnt is a mounted loop disk Yard set up for files" || fail "appsdisk: $mnt is not mounted"
  mountpoint -q /srv/yard/apps && fail "appsdisk: /srv/yard/apps is already a mount point" || pass "appsdisk: /srv/yard/apps is the system disk's folder at first"

  # Giving the disk the apps while none is installed binds it.
  r=$(send PUT "/api/yard/disks/$FAST/use" '{"use":["apps","files"]}')
  jq -e '.appsBind == "bound" and .appsBound == true' <<<"$r" >/dev/null && pass "appsdisk: the answer says the bind was made" || fail "appsdisk: answer: $r"
  mountpoint -q /srv/yard/apps && pass "appsdisk: /srv/yard/apps is a mount point now" || miss "/srv/yard/apps is not mounted"
  [ -d "$mnt/yard-apps" ] && pass "appsdisk: $mnt/yard-apps was made on the disk" || miss "no $mnt/yard-apps"
  grep -qxF "$mnt/yard-apps /srv/yard/apps none bind,nofail,x-systemd.requires-mounts-for=$mnt 0 0" /etc/fstab && pass "appsdisk: the bind line is in Yard's fstab block" || miss "fstab: $(grep -n yard /etc/fstab)"
  awk '/^# BEGIN yard/{b=1} b&&/yard-apps/{f=1} /^# END yard/{b=0} END{exit !f}' /etc/fstab && pass "appsdisk: and inside the block, not outside it" || miss "the bind line is outside the yard block"
  get "/api/yard/audit?limit=100&action=disk.apps-bind" | jq -e '[.items[]] | length >= 1' >/dev/null && pass "appsdisk: the change is in the audit log" || miss "no disk.apps-bind audit entry"
  [ -d /srv/yard/pb_data ] && pass "appsdisk: Yard's own database stays in /srv/yard" || miss "/srv/yard/pb_data is gone"

  # An app deployed now lands on the disk.
  deploy_app "$slug" "services:
  web:
    image: busybox:1.37.0
    command: [\"sh\", \"-c\", \"echo hello > /data/hello.txt && exec sleep infinity\"]
    volumes:
      - ./data:/data
    restart: unless-stopped
"
  wait_for 60 test -f "$mnt/yard-apps/$slug/data/hello.txt" && pass "appsdisk: the app's ./data is on the disk ($mnt/yard-apps/$slug/data)" || miss "no hello.txt on the disk: $(ls -R "$mnt/yard-apps" 2>&1 | head)"

  # /srv/yard/apps is not a mount point while the bind is configured: Yard must not deploy.
  docker stop "$slug-web-1" >/dev/null
  umount /srv/yard/apps
  r=$(curl -sk -o /tmp/ad-409.json -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X POST "$base/api/yard/apps/$slug/recreate" -d '{}')
  [ "$r" = 409 ] && pass "appsdisk: recreate answers 409 while /srv/yard/apps is not mounted" || miss "recreate = $r"
  jq -e '.message | test("Disk apfast is ready, but Yard cannot see its apps folder. Restart Yard.")' /tmp/ad-409.json >/dev/null && pass "appsdisk: the answer names the disk: $(jq -r .message /tmp/ad-409.json)" || miss "message: $(cat /tmp/ad-409.json)"
  mount /srv/yard/apps
  mountpoint -q /srv/yard/apps && pass "appsdisk: mounted again from its fstab line" || miss "mount /srv/yard/apps failed"
  r=$(code_of POST "/api/yard/apps/$slug/recreate" '{}')
  [ "$r" = 202 ] && pass "appsdisk: recreate is accepted again" || miss "recreate after the mount = $r"
  wait_for 90 sh -c "[ \"\$(docker inspect -f '{{.State.Running}}' $slug-web-1)\" = true ]" || miss "the app did not run again"

  # With an app installed a second Apps disk is accepted, and nothing is rebound.
  SECOND=$(mv_disk "$img/second.img" apsecond '["files"]') || fail "appsdisk: could not set up the second loop disk"
  r=$(send PUT "/api/yard/disks/$SECOND/use" '{"use":["apps","files"]}')
  jq -e '.appsBind == "pending" and (.note | test("Move app data")) and .appsBound == false' <<<"$r" >/dev/null && pass "appsdisk: with apps installed the answer says new apps go there once moved (Move app data)" || miss "answer: $r"
  # A bind's source reads "/dev/loop18p1[/yard-apps]": compare the device only.
  [ "$(findmnt -no SOURCE /srv/yard/apps | head -n1 | sed 's/\[.*//')" = "$(findmnt -no SOURCE "$mnt" | head -n1)" ] && pass "appsdisk: /srv/yard/apps was not rebound" || miss "/srv/yard/apps changed: $(findmnt -no SOURCE,TARGET /srv/yard/apps)"
  r=$(code_of PUT "/api/yard/disks/$FAST/use" '{"use":["files"]}')
  [ "$r" = 409 ] && pass "appsdisk: taking apps from the disk the apps live on answers 409" || miss "take = $r"
  send PUT "/api/yard/disks/$SECOND/use" '{"use":["files"]}' >/dev/null || true

  # Clean up: remove the app, take the bind away, eject.
  remove_app "$slug"
  r=$(send PUT "/api/yard/disks/$FAST/use" '{"use":["files"]}')
  jq -e '.appsBind == "unbound"' <<<"$r" >/dev/null && pass "appsdisk: with no app left, taking apps away removes the bind" || miss "unbind answer: $r"
  if mountpoint -q /srv/yard/apps || grep -q yard-apps /etc/fstab; then miss "bind left: $(findmnt /srv/yard/apps) $(grep yard-apps /etc/fstab)"; else pass "appsdisk: /srv/yard/apps is unmounted and the fstab line is gone"; fi
  for k in "$FAST" "$SECOND"; do code_of POST "/api/yard/disks/$k/eject" >/dev/null; done
  mv_preclean "$img" "$mnt" /mnt/apsecond
  pass "appsdisk: the test disks are ejected and removed"
}

# --- bootlist: a saved app list from an earlier boot is resumed or cleared, never left to block Power ------------------
# The -pre part saves a list the way a shutdown whose boot never finished would have (the marker is this boot's; the database
# is edited with Yard stopped) and starts Yard with a Docker socket that does not answer (a plain file bound over the socket
# path: connecting to it is refused). Then the box reboots. In the -post part Yard starts in the new boot, finds the list and the
# marker that differs, and gives up on Docker after its wait; it must clear the list and write host.apps_not_started.
# (Resuming a list from an earlier boot when Docker does answer is the power-pre / power-post pair.)

DEAD_SOCK=/var/lib/yard-vm/dead-docker.sock
power_state() { # power_state: the "power" settings of Yard's database as JSON (read-only)
  python3 -I - <<'PY'
import sqlite3
c = sqlite3.connect("file:/srv/yard/pb_data/data.db?mode=ro", uri=True)
r = c.execute("select power from settings limit 1").fetchone()
print(r[0] if r and r[0] else "null")
PY
}

# ---------------------------------------------------------------------------------------------------------------------
# media: SABnzbd on two loop disks, checked through its own API.
# ---------------------------------------------------------------------------------------------------------------------
MEDIA_APPS=(sabnzbd)
declare -A MEDIA_PORT=([sabnzbd]=8085)
media_key() { send POST "/api/yard/media/$1/key/reveal" | jq -r '.apiKey // empty'; }
media_job() { # media_job <job id> <what> [seconds]: passes when the job succeeded
  local job
  if job=$(wait_job "$1" "${3:-900}"); then pass "media: $2"; else job_log "$1" | tail -n 12 >&2; miss "media: $2: $(jq -r .error <<<"$job")"; return 1; fi
}
media_u() { echo "http://127.0.0.1:${MEDIA_PORT[$1]}"; }
media_login_ok() { # media_login_ok <id> <user> <password>: 0 when SABnzbd signs the person in
  local loc
  loc=$(curl -s -o /dev/null -w '%{redirect_url}' --max-time 30 --data-urlencode "username=$2" --data-urlencode "password=$3" "$(media_u "$1")/login/")
  [ -n "$loc" ] && [[ $loc != *login* ]]
}
media_cats() { # SABnzbd's category names, one per line
  curl -s --max-time 60 "$(media_u sabnzbd)/api?mode=get_config&section=categories&output=json&apikey=$(media_key sabnzbd)" | jq -r '.config.categories[].name' | sort
}

sec_media() {
  echo "== media"
  local img=/var/lib/yard-vm/media FILES APPSD files_mnt=/mnt/mdfiles tree id r job jobs_ids key u1=mediayard pw1='Yard-Media-Pass1' pw2='Yard-Media-Pass2'
  for id in "${MEDIA_APPS[@]}"; do remove_app "$id"; done # before the disks go: the apps of an earlier run bind them
  mv_preclean "$img" "$files_mnt" /mnt/mdapps
  mv_hold_apps
  mkdir -p "$img"
  FILES=$(mv_disk "$img/files.img" mdfiles) && APPSD=$(mv_disk "$img/apps.img" mdapps) || fail "media: could not set up the two loop disks"
  mountpoint -q "$files_mnt" && mountpoint -q /mnt/mdapps && pass "media: $files_mnt and /mnt/mdapps are mounted loop disks Yard set up" || fail "media: the loop disks are not mounted"
  [ "$(code_of PUT "/api/yard/disks/$FILES/use" '{"use":["files"]}')" = 200 ] && [ "$(code_of PUT "/api/yard/disks/$APPSD/use" '{"use":["apps"]}')" = 200 ] && pass "media: one disk is for files, the other for apps" || miss "media: could not set the use of the disks"
  for id in "${MEDIA_APPS[@]}"; do remove_app "$id"; done
  for id in "${MEDIA_APPS[@]}"; do remove_app "$id"; done
  tree=$files_mnt/media-stack

  # --- The refusals change nothing ---
  r=$(send POST /api/yard/media/setup "$(jq -nc --arg u "$u1" --arg p "$pw1" '{apps:["sonarr"],user:$u,password:$p}')")
  [[ $(jq -r .message <<<"$r") == *"not one of the media apps"* ]] && pass "media: an app Yard does not offer is refused in words" || miss "media: refusal: $r"
  [ ! -e "$tree" ] && pass "media: a refused setup made no folder" || miss "media: $tree exists after a refusal"

  # --- Set up SABnzbd ---
  r=$(send POST /api/yard/media/setup "$(jq -nc --arg u "$u1" --arg p "$pw1" --arg d "$FILES" '{apps:["sabnzbd"],user:$u,password:$p,filesDisk:$d}')")
  jobs_ids=$(jq -r '.jobs[].jobId' <<<"$r")
  [ "$(jq '.jobs | length' <<<"$r")" = 1 ] && pass "media: setup answers with one job" || fail "media: setup: $r"
  for job in $jobs_ids; do media_job "$job" "app job $job succeeded" 1200 || true; done
  [ "$(docker inspect -f '{{.State.Running}}' sabnzbd-sabnzbd-1 2>/dev/null)" = true ] && pass "media: sabnzbd runs" || miss "media: sabnzbd does not run"
  docker network inspect yard-media >/dev/null 2>&1 && pass "media: the network yard-media exists" || miss "media: no yard-media network"
  [ "$(docker inspect -f '{{index .NetworkSettings.Networks "yard-media" "Aliases"}}' sabnzbd-sabnzbd-1 | grep -c sabnzbd)" -ge 1 ] && pass "media: SABnzbd is on yard-media as sabnzbd" || miss "media: no alias"
  [ "$(stat -c %U "$tree" "$tree/usenet/complete/reel-series" "$tree/media/movies" | grep -vc '^yardshare$' || true)" = 0 ] && pass "media: the media tree is owned by yardshare" || miss "media: owners: $(stat -c '%n %U' "$tree"/*)"
  get /api/yard/prebuilt | jq -e '[.entries[] | select(.section == "media")] | length == 1 and all(.state == "running")' >/dev/null && pass "media: the list shows SABnzbd running" || miss "media: list: $(get /api/yard/prebuilt | jq -c '[.entries[] | select(.section == "media") | {id, state}]')"
  [ "$(media_cats | tr '\n' ' ')" = "reel-films reel-series " ] && pass "media: SABnzbd has Reel's two categories" || miss "media: categories: $(media_cats | tr '\n' ' ')"
  [ "$(audit_count media.setup)" -ge 1 ] && pass "media: the setup is audited" || miss "media: no media.setup audit record"
  get "/api/yard/audit?limit=200" | grep -q "$pw1" && miss "media: the password is in the audit log" || pass "media: the password is not in the audit log"
  for job in $jobs_ids; do job_log "$job" | grep -q "$pw1" && miss "media: the password is in a job log" && break; done
  grep -rl "$pw1" /srv/yard/apps/*/compose.yml /srv/yard/apps/*/.env 2>/dev/null | head -n 1 | grep -q . && miss "media: the password is in an app's compose file or .env" || pass "media: the password is in no compose file or .env"

  # --- The password: reset it, sign in with the new one ---
  media_login_ok sabnzbd "$u1" "$pw1" && pass "media: sabnzbd accepts the first password" || miss "media: sabnzbd does not accept the first password"
  r=$(send POST /api/yard/media/sabnzbd/password "$(jq -nc --arg p "$pw2" '{password:$p}')")
  job=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$job" ] && media_job "$job" "sabnzbd: the password job succeeded" 300 || miss "media: sabnzbd reset: $r"
  wait_for 60 media_login_ok sabnzbd "$u1" "$pw2" && pass "media: sabnzbd signs in with the new password" || miss "media: sabnzbd does not accept the new password"
  media_login_ok sabnzbd "$u1" "$pw1" && miss "media: sabnzbd still accepts the old password" || pass "media: sabnzbd refuses the old password"
  get "/api/yard/audit?limit=200" | grep -q "$pw2" && miss "media: the new password is in the audit log" || pass "media: the new password is not in the audit log"

  # --- A key reveal is audited ---
  key=$(media_key sabnzbd)
  [ ${#key} -ge 32 ] && [ "$(audit_count media.key.reveal)" -ge 1 ] && pass "media: the key is shown on request and audited" || miss "media: key reveal"

  # --- A second setup changes nothing ---
  local ids_before ids_after cfg_before cfg_after
  ids_before=$(docker inspect -f '{{.Id}}' sabnzbd-sabnzbd-1)
  cfg_before=$(sha256sum /srv/yard/apps/sabnzbd/compose.yml /srv/yard/apps/sabnzbd/.env | sha256sum)
  r=$(send POST /api/yard/media/setup "$(jq -nc --arg u "$u1" --arg p "$pw2" '{apps:["sabnzbd"],user:$u,password:$p}')")
  [ "$(jq '.jobs | length' <<<"$r")" = 1 ] && pass "media: the second setup is accepted" || fail "media: second setup: $r"
  for job in $(jq -r '.jobs[].jobId' <<<"$r"); do media_job "$job" "second setup job $job succeeded" 300 || true; done
  ids_after=$(docker inspect -f '{{.Id}}' sabnzbd-sabnzbd-1)
  cfg_after=$(sha256sum /srv/yard/apps/sabnzbd/compose.yml /srv/yard/apps/sabnzbd/.env | sha256sum)
  [ "$ids_before" = "$ids_after" ] && pass "media: the container was not recreated" || miss "media: the container was recreated"
  [ "$cfg_before" = "$cfg_after" ] && pass "media: no compose file or .env changed" || miss "media: a compose file or .env changed"
  media_login_ok sabnzbd "$u1" "$pw2" && pass "media: the second setup left the password as it was" || miss "media: the password changed"

  # --- Removing the app leaves the tree ---
  remove_app sabnzbd
  [ -d "$tree/usenet" ] && pass "media: the media tree is still there" || miss "media: the tree is gone"
  mv_release_apps
}

sec_bootlist_pre() {
  echo "== bootlist-pre"
  local boot_id marker ids env_now list c
  yard_up 60 || fail "Yard does not answer"
  wait_for 300 all_healthy && pass "bootlist: every container is healthy before" || fail "a container is unhealthy before"
  [ -z "$(get /api/yard/host/power | jq -r '.pending // empty')" ] && pass "bootlist: no saved list to begin with" || fail "a saved list exists already"
  boot_id=$(cat /proc/sys/kernel/random/boot_id)
  marker="$boot_id/$(boot_marker)"
  state_set BOOT_ID "$(boot_marker)"
  state_set OLD_MARKER "$marker"
  env_now=$(docker inspect -f '{{index .Config.Labels "yard.run.env"}}' yard)
  state_set YARD_ENV "$env_now"
  state_set YARD_IMG "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)"
  ids=$(docker ps -q | head -n 3 | tr '\n' ' ')
  # Yard stopped, so nothing else holds the database while the list is written.
  docker stop -t 30 yard >/dev/null
  list=$(for c in $ids; do printf '%s %s\n' "$c" "$(docker inspect -f '{{.Name}}' "$c" | sed 's#^/##')"; done)
  MARKER=$marker LIST=$list python3 -I - <<'PY'
import json, os, sqlite3, datetime
c = sqlite3.connect("/srv/yard/pb_data/data.db")
row = c.execute("select id, power from settings limit 1").fetchone()
st = json.loads(row[1]) if row[1] else {}
st.setdefault("schedule", {"enabled": False, "time": "04:00", "days": [], "lastRun": ""})
cs = []
for line in os.environ["LIST"].splitlines():
    i, n = line.split(" ", 1)
    cs.append({"id": i, "name": n})
st["pending"] = {"at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000Z"), "reason": "vm test: a shutdown whose boot never finished",
                 "action": "shutdown", "containers": cs, "boot": os.environ["MARKER"]}
c.execute("update settings set power = ? where id = ?", (json.dumps(st), row[0]))
c.commit()
PY
  power_state | jq -e --arg m "$marker" '.pending.action == "shutdown" and .pending.boot == $m and (.pending.containers | length) >= 1' >/dev/null && pass "bootlist: a saved shutdown list with this boot's marker ($marker) is in the database ($(power_state | jq -c '[.pending.containers[].name]'))" || fail "could not save a list: $(power_state)"
  : >"$DEAD_SOCK"
  recreate_yard "$(state_get YARD_IMG)" "$env_now" "/:/host:rslave,/srv/yard:/srv/yard:rslave,$DEAD_SOCK:/var/run/docker.sock,/run/dbus/system_bus_socket:/run/dbus/system_bus_socket"
  if yard_up 90; then pass "bootlist: Yard runs with a Docker socket that does not answer (a file is bound over it)"; else docker logs --tail 20 yard >&2; fail "Yard does not start with a dead Docker socket"; fi
  power_state | jq -e '.pending != null' >/dev/null && pass "bootlist: the list is waiting for Docker (not cleared at once)" || miss "the list was cleared at once"
  state_set BOOTLIST_T0 "$(date +%s)"
  note "rebooting: the next start of the distro is the boot"
  systemctl reboot || true
  wait_for_reboot "the reboot"
}

sec_bootlist_post() {
  echo "== bootlist-post"
  local up i gone=0 first
  yard_up 300 || fail "Yard does not answer after the boot"
  pass "bootlist: Yard answers after the boot, still without a working Docker socket"
  [ "$(boot_marker)" != "$(state_get BOOT_ID)" ] && pass "bootlist: it was a new boot (PID 1 started again)" || miss "same PID 1 start time"
  if [ "$(cat /proc/sys/kernel/random/boot_id)" = "$(state_get OLD_MARKER | cut -d/ -f1)" ]; then note "the kernel boot id is the same as before the restart (WSL keeps it), so only PID 1's start time says new boot"; else note "the kernel boot id changed as well"; fi
  power_state | jq -e '.pending != null and .pending.boot != null' >/dev/null && pass "bootlist: the saved list is still there when Yard has just started" || miss "no list after the boot: $(power_state)"
  up=$(date +%s)
  note "Resume waits up to 3 minutes for Docker"
  for i in $(seq 260); do
    if power_state | jq -e '.pending == null' >/dev/null; then gone=1; break; fi
    sleep 1
  done
  [ "$gone" = 1 ] && pass "bootlist: the list is cleared when Docker never answered ($(($(date +%s) - up)) s after Yard answered)" || miss "the list is still saved after 260 s: $(power_state | jq -c .pending)"
  # Docker is back for everyone else; give Yard its socket again, as install.sh would.
  recreate_yard "$(state_get YARD_IMG)" "$(state_get YARD_ENV)"
  rm -f "$DEAD_SOCK"
  yard_up 120 || fail "Yard does not answer with its real Docker socket"
  first=$(get "/api/yard/activity?limit=100" | jq -c '[.items[] | select(.kind == "host.apps_not_started")][0]')
  jq -e '.level == "watch" and (.title | test("were not started again after the shutdown")) and (.detail | test("Docker did not answer"))' <<<"$first" >/dev/null && pass "bootlist: the activity feed has host.apps_not_started (watch): $(jq -r '.title' <<<"$first")" || miss "no host.apps_not_started entry: $first"
  [ -z "$(get /api/yard/host/power | jq -r '.pending // empty')" ] && pass "bootlist: Power shows no saved list" || miss "Power still shows a list"
  [ "$(code_of POST /api/yard/host/power/restart '{"confirm":"wrong-name"}')" = 400 ] && pass "bootlist: Power is not blocked: a restart request is checked (400 for a wrong name), not refused as already on its way (409)" || miss "power restart answered $(code_of POST /api/yard/host/power/restart '{"confirm":"wrong-name"}')"
  [ "$(code_of POST /api/yard/host/power/shutdown '{"confirm":"wrong-name"}')" = 400 ] && pass "bootlist: and so is a shutdown request" || miss "shutdown request answered $(code_of POST /api/yard/host/power/shutdown '{"confirm":"wrong-name"}')"
  wait_for 300 all_healthy && pass "bootlist: every container is healthy again (the list never touched them)" || miss "a container is unhealthy"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.binds"}}' yard)" = "$DEFAULT_BINDS" ] && pass "bootlist: Yard is back with its normal binds" || miss "binds: $(docker inspect -f '{{index .Config.Labels "yard.run.binds"}}' yard)"
}

# --- finish: the end of the whole run. vm.sh has built and installed the normal image again; Yard's last self-update outcome is still on record ---

sec_finish() {
  echo "== finish"
  local r
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)" = "$IMAGE" ] && pass "finish: yard.run.image is $IMAGE again" || miss "finish: image label is $(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)"
  r=$(get /api/yard/host/yard)
  jq -e '.lastOutcome.status != null and .canUpdate == true' <<<"$r" >/dev/null && pass "finish: the last self-update outcome is on record ($(jq -r '.lastOutcome.status + ": " + .lastOutcome.message' <<<"$r")) and Yard can still update itself" || miss "finish: $(jq -c '{canUpdate,lastOutcome}' <<<"$r")"
  docker rmi yard:a yard:b yard:bad >/dev/null 2>&1 || true
  all_healthy && pass "finish: every container is healthy" || miss "finish: a container is not healthy"
}

# --- Run -------------------------------------------------------------------------------------------------------------------

for s in "${SECTIONS[@]}"; do run_section "$s"; done
printf '\n%s: %s checks passed, %s failed\n' "${SECTIONS[*]}" "${npass:-0}" "${nfail:-0}"
exit "$failed"
