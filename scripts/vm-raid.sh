#!/bin/bash
# @file vm-raid.sh
# @description Erasing a used NAS disk, as root inside the disposable test box after vm.sh up (and a vm.sh storage run, which
# leaves Yard listing loop disks): a loop disk gets a Synology-like layout (a RAID1 array with one member carrying an LVM group, a
# second array beside it), the host assembles it, and Yard erases the disk through its API. Checks: Yard's view offers the release; the
# erase succeeds; no array, group or md signature is left, so `mdadm --assemble --scan` finds nothing; the disk is formatted and
# mounted; the audit log holds the vgchange and mdadm lines; and a group that also lives on a second disk is refused with nothing
# changed.
#
# Usage: vm-raid.sh <path to install.sh>   (needs curl, jq; the admin vm-smoke.sh left in admin.env and a token in storage.env). Run it
# through scripts/vm.sh raid. It refuses to run on a machine that is not a vm.sh test box (no /var/lib/yard-vm/admin.env).
# Everything it makes is removed at the end, also when a check fails; the lsblk, mdstat and vgs it saw before and after the erase stay in /var/lib/yard-vm/raid-evidence.
#
# More scenarios, where Yard asks LVM itself (pvs): a. a group with a member on a second disk and no volume (or a volume only on the
# other disk) is refused, nothing changed; a group with no volume that rests only on the erased disk is released and erased; b. a real
# two-member md RAID1 across two loop disks is refused naming the other disk; c. the same array assembled degraded with one member left
# lives only on this disk and is released and erased. The lsblk and pvs of scenario a stay in the evidence folder (they are the golden
# files pvs-captured-novolume.json and lsblk-release-captured-pv-novolume.json).
#
# Meant for the QEMU/KVM guest of scripts/vm-qemu.sh, after vm.sh up, the smoke test and vm.sh storage.
set -euo pipefail

STATE=/var/lib/yard-vm/admin.env
STORAGE_STATE=/var/lib/yard-vm/storage.env
IMG=/var/lib/yard-vm/raiddisks
VG=yardvmvg
SPAN=yardspanvg
PVG=yardpvvg
failed=0
pass() { printf 'ok    %s\n' "$*"; }
miss() {
  printf 'FAIL  %s\n' "$*" >&2
  failed=1
}
fail() {
  printf 'FAIL  %s\n' "$*" >&2
  exit 1
}
note() { printf '      %s\n' "$*"; }
check() {
  local d=$1
  shift
  if "$@" >/dev/null 2>&1; then pass "$d"; else miss "$d"; fi
}

[ -f "$STATE" ] || fail "$STATE is missing: this is not a vm.sh test box (run vm.sh up and vm.sh storage first)"
[ -f "$STORAGE_STATE" ] || fail "$STORAGE_STATE is missing: run vm.sh storage first, it leaves Yard listing loop disks and a token"
token=$(sed -n 's/^TOKEN=//p' "$STORAGE_STATE")
ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 60 "$@"; }
get() { api -H "Authorization: $token" "$base$1"; }
send() { api -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}; }
code_of() { api -o /dev/null -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}; }
[ "$(code_of GET /api/yard/disks)" = 200 ] || fail "the token in $STORAGE_STATE does not work: run vm.sh storage first"
wait_job() { # wait_job <id>: the final job on stdout; returns 1 unless it succeeded
  local id=$1 job status
  for _ in $(seq 180); do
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
wait_for() { local n=$1; shift; for _ in $(seq "$n"); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done; return 1; }

# forget_leftovers: Yard keeps a record (and an fstab line) per disk it set up; a detached one of an earlier run would make the names taken.
forget_leftovers() {
  local s
  for _ in 1 2 3; do
    send POST /api/yard/disks/refresh >/dev/null
    for s in $(get /api/yard/disks | jq -r '.disks[]? | select((.name | startswith("vmraid")) and .attached == false) | .serial'); do send DELETE "/api/yard/disks/$s" >/dev/null; done
    sleep 1
  done
}

loopA= loopB= loopC= loopD= loopE= loopB2= loopC2=
cleanup() {
  set +e
  vgchange -an "$VG" "$SPAN" "$PVG" >/dev/null 2>&1
  vgremove -ff "$VG" "$SPAN" "$PVG" >/dev/null 2>&1
  for md in /dev/md/yardvm* /dev/md120 /dev/md121 /dev/md122 /dev/md123; do [ -e "$md" ] && mdadm --stop "$md" >/dev/null 2>&1; done
  umount /mnt/vmraid /mnt/vmraid2 /mnt/vmraid3 >/dev/null 2>&1
  for l in $loopA $loopB $loopC $loopD $loopE $loopB2 $loopC2; do
    for p in "${l}"p*; do [ -e "$p" ] && { mdadm --zero-superblock "$p"; pvremove -ff -y "$p"; wipefs -a "$p"; } >/dev/null 2>&1; done
    wipefs -a "$l" >/dev/null 2>&1
    losetup -d "$l" >/dev/null 2>&1
  done
  rm -rf "$IMG"
  # Yard keeps a record of the disk it set up (and its line in its own fstab block); forgetting it, once it is detached, removes both.
  udevadm settle >/dev/null 2>&1
  forget_leftovers
}
trap cleanup EXIT
forget_leftovers

command -v mdadm >/dev/null && command -v vgcreate >/dev/null || {
  DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends mdadm lvm2 parted >/dev/null 2>&1 || fail "apt-get install mdadm lvm2 parted"
}
systemctl start systemd-udevd >/dev/null 2>&1 || true

# --- The layout of a used Synology disk, on a loop disk -----------------------------------------------------------------------
mkdir -p "$IMG"
truncate -s 3G "$IMG/nas.img"
truncate -s 1G "$IMG/other.img"
loopA=$(losetup -f -P --show "$IMG/nas.img")
loopB=$(losetup -f -P --show "$IMG/other.img")
parted --script "$loopA" mklabel gpt mkpart p1 1MiB 2GiB mkpart p2 2GiB 100%
parted --script "$loopB" mklabel gpt mkpart p1 1MiB 100%
udevadm settle || true
wait_for 20 test -b "${loopA}p2" || fail "the partitions of $loopA did not appear"
# One-member RAID1 arrays, as a Synology writes them ([1/1]), the big one carrying an LVM group.
mdadm --create /dev/md120 --run --force --level=1 --raid-devices=1 --metadata=1.2 "${loopA}p1" >/dev/null 2>&1 || fail "mdadm --create md120"
mdadm --create /dev/md121 --run --force --level=1 --raid-devices=1 --metadata=1.2 "${loopA}p2" >/dev/null 2>&1 || fail "mdadm --create md121"
pvcreate -ff -y /dev/md120 >/dev/null && vgcreate "$VG" /dev/md120 >/dev/null && lvcreate -y -L 200M -n lv_data "$VG" >/dev/null || fail "LVM on md120"
mkfs.ext4 -q "/dev/$VG/lv_data"
mkswap /dev/md121 >/dev/null
check "the layout is assembled: two arrays and an active group" sh -c "grep -q '^md120 ' /proc/mdstat && grep -q '^md121 ' /proc/mdstat && lvs --noheadings $VG | grep -q lv_data"

# --- Yard sees it and offers the erase ----------------------------------------------------------------------------------------
serial="loop-$(basename "$loopA")"
send POST /api/yard/disks/refresh >/dev/null
view=
for _ in $(seq 30); do
  view=$(get "/api/yard/disks/$serial" 2>/dev/null || true)
  jq -e '.release.arrays | length == 2' <<<"$view" >/dev/null 2>&1 && break
  send POST /api/yard/disks/refresh >/dev/null
  sleep 1
done
jq -e '.release.arrays | length == 2' <<<"$view" >/dev/null && pass "Yard lists the two arrays of $serial" || fail "no release in the view of $serial: $view"
jq -e --arg vg "$VG" '.release.groups == [$vg] and .release.blocker == ""' <<<"$view" >/dev/null && pass "Yard lists the group $VG and no blocker" || miss "release: $(jq -c .release <<<"$view")"

# --- A group on two disks is refused, nothing changes ---------------------------------------------------------------------------
truncate -s 1G "$IMG/third.img"
loopC=$(losetup -f -P --show "$IMG/third.img")
parted --script "$loopC" mklabel gpt mkpart p1 1MiB 100%
udevadm settle || true
wait_for 20 test -b "${loopC}p1" || fail "the partition of $loopC did not appear"
pvcreate -ff -y "${loopB}p1" "${loopC}p1" >/dev/null && vgcreate "$SPAN" "${loopB}p1" "${loopC}p1" >/dev/null &&
  lvcreate -y -l 100%FREE -n lv_span "$SPAN" >/dev/null || fail "vgcreate $SPAN on two disks"
send POST /api/yard/disks/refresh >/dev/null
spanserial="loop-$(basename "$loopB")"
rc=$(code_of POST "/api/yard/disks/$spanserial/erase-confirmation" '{"typed":"erase"}')
msg=$(send POST "/api/yard/disks/$spanserial/erase-confirmation" '{"typed":"erase"}' | jq -r .message)
[ "$rc" = 409 ] && pass "erasing a disk whose group also lives on another disk is refused (409)" || miss "span refusal answered $rc: $msg"
grep -q "also uses the disk $(basename "$loopC")" <<<"$msg" && pass "the refusal names the other disk: $msg" || miss "the refusal does not name $(basename "$loopC"): $msg"
check "the spanning group is still active" sh -c "vgs --noheadings -o vg_attr $SPAN | grep -q 'wz--n'"
vgremove -ff "$SPAN" >/dev/null 2>&1 || true

# --- Erase through the API --------------------------------------------------------------------------------------------------------
# Evidence for the report and for golden files: what lsblk (with Yard's own arguments) shows just before the erase, and after it.
EVID=/var/lib/yard-vm/raid-evidence
mkdir -p "$EVID"
lsblk --json --bytes --tree --output NAME,PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,ROTA,FSTYPE,UUID,LABEL,MOUNTPOINTS >"$EVID/lsblk-before.json"
cat /proc/mdstat >"$EVID/mdstat-before.txt"
vgs >"$EVID/vgs-before.txt" 2>&1
tok=$(send POST "/api/yard/disks/$serial/erase-confirmation" '{"typed":"erase"}' | jq -r .token)
[ -n "$tok" ] && [ "$tok" != null ] || fail "no erase token for $serial"
job=$(send POST "/api/yard/disks/$serial/setup" "$(jq -nc --arg t "$tok" '{mode:"format",name:"vmraid",fs:"ext4",role:"data",confirm:$t}')" | jq -r .jobId)
[ -n "$job" ] && [ "$job" != null ] || fail "the setup did not start"
if out=$(wait_job "$job"); then pass "the erase and setup job succeeded"; else miss "the job did not succeed: $(jq -c '{status,error}' <<<"$out")"; fi
log=$(get "/api/yard/jobs/$job/log" 2>/dev/null || true)
grep -F '$ ' <<<"$log" | while IFS= read -r l; do note "$l"; done
for line in "vgchange -an $VG" "mdadm --stop /dev/md120" "mdadm --stop /dev/md121"; do
  grep -qF "$line" <<<"$log" && pass "the job log shows: $line" || miss "the job log lacks: $line"
done

# --- Nothing is left to assemble ----------------------------------------------------------------------------------------------------
check "no array is running" sh -c '! grep -Eq "^md12[01] " /proc/mdstat'
check "the group is gone from LVM's view" sh -c "! vgs --noheadings -o vg_name 2>/dev/null | grep -qw $VG"
udevadm trigger --action=change "$loopA" >/dev/null 2>&1 || true
udevadm settle || true
sleep 2
check "nothing re-assembles after a change event" sh -c '! grep -Eq "^md12[01] " /proc/mdstat'
check "mdadm --assemble --scan finds nothing on the disk" sh -c "! mdadm --assemble --scan 2>&1 | grep -q '${loopA}'"
check "no md signature is left on the partitions" sh -c "! mdadm --examine ${loopA}p1 ${loopA}p2 2>/dev/null | grep -q 'Magic'"
check "the disk is formatted and mounted at /mnt/vmraid" findmnt -n /mnt/vmraid
echo ok >/mnt/vmraid/probe.txt && pass "the new filesystem takes a file" || miss "cannot write to /mnt/vmraid"
view=$(get "/api/yard/disks/$serial")
jq -e '.mounted == true and .name == "vmraid" and .release == null' <<<"$view" >/dev/null && pass "Yard shows the disk as set up, with nothing left to release" || miss "view after: $(jq -c '{mounted,name,release}' <<<"$view")"

lsblk --json --bytes --tree --output NAME,PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,ROTA,FSTYPE,UUID,LABEL,MOUNTPOINTS >"$EVID/lsblk-after.json"
{ cat /proc/mdstat; vgs 2>&1; } >"$EVID/state-after.txt"

# --- Audit ----------------------------------------------------------------------------------------------------------------------------
aud=$(get "/api/yard/audit?limit=200&action=host.run")
for line in "vgchange -an $VG" "mdadm --stop /dev/md120" "mdadm --stop /dev/md121"; do
  jq -e --arg l "$line" '[.items[] | select(.target == $l)] | length > 0' <<<"$aud" >/dev/null && pass "audited: $line" || miss "not in the audit log: $line"
done

# --- Asked of LVM itself: a group that only has a member here is not seen by lsblk -------------------------------------------
# Scenario a: the erased disk is a physical volume of a group whose volumes (or none at all) are on another disk. lsblk shows the disk
# only as an LVM2_member, so Yard asks `pvs`; the erase is refused, naming the other disk, and nothing changes.
new_disk() { # new_disk <var> <file> <size>: a loop disk with one partition, set in the variable named by $1
  local f="$IMG/$2.img" l
  truncate -s "$3" "$f"
  l=$(losetup -f -P --show "$f")
  parted --script "$l" mklabel gpt mkpart p1 1MiB 100%
  udevadm settle || true
  wait_for 20 test -b "${l}p1" || fail "the partition of $l did not appear"
  printf -v "$1" %s "$l"
}
new_disk loopB2 pvb 1G
new_disk loopC2 pvc 1G
pvcreate -ff -y "${loopB2}p1" "${loopC2}p1" >/dev/null && vgcreate "$PVG" "${loopB2}p1" "${loopC2}p1" >/dev/null || fail "vgcreate $PVG"
send POST /api/yard/disks/refresh >/dev/null
pvserial="loop-$(basename "$loopB2")"
pv_state() { vgs --noheadings -o vg_name,pv_count,lv_count "$PVG" | tr -s ' ' | sed 's/^ //'; }
refusal() { # refusal <serial> <other loop>: the answer of erase-confirmation must be 409 and name the other disk
  local rc msg
  rc=$(code_of POST "/api/yard/disks/$1/erase-confirmation" '{"typed":"erase"}')
  msg=$(send POST "/api/yard/disks/$1/erase-confirmation" '{"typed":"erase"}' | jq -r .message)
  [ "$rc" = 409 ] && grep -q "also uses the disk $(basename "$2")" <<<"$msg" && echo "$msg" || { echo "answered $rc: $msg"; return 1; }
}
lsblk --json --bytes --tree --output NAME,PATH,TYPE,SIZE,MODEL,SERIAL,TRAN,ROTA,FSTYPE,UUID,LABEL,MOUNTPOINTS >"$EVID/lsblk-pv-novolume.json"
pvs --reportformat json -o pv_name,vg_name >"$EVID/pvs-pv-novolume.json"
before=$(pv_state)
if m=$(refusal "$pvserial" "$loopC2"); then pass "a group with no volume and a member on $(basename "$loopC2"): erasing $(basename "$loopB2") is refused: $m"; else miss "a: no volume anywhere: $m"; fi
[ "$(pv_state)" = "$before" ] && pass "a: nothing changed (group still $before)" || miss "a: the group changed: $before -> $(pv_state)"
jq -e '.release.blocker | test("also uses the disk")' <<<"$(get "/api/yard/disks/$pvserial")" >/dev/null && pass "a: the disk's view carries the same blocker" || miss "a: view release: $(get "/api/yard/disks/$pvserial" | jq -c .release)"
# Same group, one volume that sits only on the other disk.
lvcreate -y -L 100M -n lv_other "$PVG" "${loopC2}p1" >/dev/null || fail "lvcreate lv_other on ${loopC2}p1"
send POST /api/yard/disks/refresh >/dev/null
before=$(pv_state)
if m=$(refusal "$pvserial" "$loopC2"); then pass "a: the group's only volume is on $(basename "$loopC2"): erasing $(basename "$loopB2") is refused"; else miss "a: volume on the other disk: $m"; fi
[ "$(pv_state)" = "$before" ] && pass "a: nothing changed (group still $before)" || miss "a: the group changed: $before -> $(pv_state)"
{ vgchange -an "$PVG"; vgremove -ff "$PVG"; pvremove -ff -y "${loopB2}p1" "${loopC2}p1"; } >/dev/null 2>&1 || true
# A group that lives only on the erased disk and has no volume is released and erased (the wipe clears its signature).
pvcreate -ff -y "${loopB2}p1" >/dev/null && vgcreate "$PVG" "${loopB2}p1" >/dev/null || fail "vgcreate $PVG on one disk"
send POST /api/yard/disks/refresh >/dev/null
view=$(get "/api/yard/disks/$pvserial")
jq -e --arg g "$PVG" '.release.groups == [$g] and .release.blocker == ""' <<<"$view" >/dev/null && pass "a: a group with no volume that only rests on the disk is listed for release, no blocker" || miss "a: view: $(jq -c .release <<<"$view")"
tok=$(send POST "/api/yard/disks/$pvserial/erase-confirmation" '{"typed":"erase"}' | jq -r .token)
res=$(send POST "/api/yard/disks/$pvserial/setup" "$(jq -nc --arg t "$tok" '{mode:"format",name:"vmraid2",fs:"ext4",role:"data",confirm:$t}')")
job=$(jq -r .jobId <<<"$res")
[ -n "$job" ] && [ "$job" != null ] || note "setup answered: $res"
if out=$(wait_job "$job"); then pass "a: the volume-less group's disk is erased"; else miss "a: erase failed: $(jq -c '{status,error}' <<<"$out")"; fi
grep -F '$ ' <<<"$(get "/api/yard/jobs/$job/log")" | while IFS= read -r l; do note "$l"; done
check "a: the group is gone from LVM's view" sh -c "! vgs --noheadings -o vg_name 2>/dev/null | grep -qw $PVG"
umount /mnt/vmraid2 >/dev/null 2>&1 || true
send POST /api/yard/disks/refresh >/dev/null

# Scenario b: a real two-member md RAID1 across two disks. Erasing one member's disk would degrade the other: refused, nothing changed.
new_disk loopD pvd 1G
new_disk loopE pve 1G
mdadm --create /dev/md122 --run --level=1 --raid-devices=2 --metadata=1.2 --assume-clean "${loopD}p1" "${loopE}p1" >/dev/null 2>&1 || fail "mdadm --create md122 on two disks"
send POST /api/yard/disks/refresh >/dev/null
dserial="loop-$(basename "$loopD")"
sleep 1
send POST /api/yard/disks/refresh >/dev/null
if m=$(refusal "$dserial" "$loopE"); then pass "b: erasing $(basename "$loopD"), one of two members of md122, is refused: $m"; else miss "b: $m"; fi
check "b: md122 still runs with both members ([UU])" sh -c "grep -A1 '^md122 ' /proc/mdstat | grep -q '\\[UU\\]'"
jq -e '.release.blocker | test("also uses the disk")' <<<"$(get "/api/yard/disks/$dserial")" >/dev/null && pass "b: the disk's view carries the blocker" || miss "b: view release: $(get "/api/yard/disks/$dserial" | jq -c .release)"
mdadm --stop /dev/md122 >/dev/null 2>&1 || true

# Scenario c: the same array, but the other member is gone (stopped, its disk detached) and the array is assembled degraded with the one
# member left: it now lives only on this disk, so the erase releases it (mdadm --stop) and goes ahead.
losetup -d "$loopE" >/dev/null 2>&1 || miss "c: could not detach $loopE"
mdadm --assemble --run /dev/md122 "${loopD}p1" >/dev/null 2>&1 || miss "c: mdadm --assemble --run md122 with one member"
check "c: md122 runs degraded with one member ([U_])" sh -c "grep -A1 '^md122 ' /proc/mdstat | grep -q '\\[U_\\]'"
send POST /api/yard/disks/refresh >/dev/null
sleep 1
send POST /api/yard/disks/refresh >/dev/null
view=$(get "/api/yard/disks/$dserial")
jq -e '.release.arrays == ["md122"] and .release.blocker == ""' <<<"$view" >/dev/null && pass "c: Yard lists the degraded array for release, no blocker" || miss "c: view release: $(jq -c .release <<<"$view")"
tok=$(send POST "/api/yard/disks/$dserial/erase-confirmation" '{"typed":"erase"}' | jq -r '.token // empty')
if [ -n "$tok" ]; then
  res=$(send POST "/api/yard/disks/$dserial/setup" "$(jq -nc --arg t "$tok" '{mode:"format",name:"vmraid3",fs:"ext4",role:"data",confirm:$t}')")
job=$(jq -r .jobId <<<"$res")
[ -n "$job" ] && [ "$job" != null ] || note "setup answered: $res"
  if out=$(wait_job "$job"); then pass "c: the disk of the degraded array is erased"; else miss "c: erase failed: $(jq -c '{status,error}' <<<"$out")"; fi
  grep -F '$ ' <<<"$(get "/api/yard/jobs/$job/log")" | while IFS= read -r l; do note "$l"; done
  check "c: no array is running" sh -c '! grep -q "^md122 " /proc/mdstat'
  check "c: no md signature is left on the partition" sh -c "! mdadm --examine ${loopD}p1 2>/dev/null | grep -q Magic"
else
  miss "c: no erase token: $(send POST "/api/yard/disks/$dserial/erase-confirmation" '{"typed":"erase"}')"
fi
umount /mnt/vmraid3 >/dev/null 2>&1 || true

[ "$failed" = 0 ] || exit 1
echo "RAID release: all checks passed"
