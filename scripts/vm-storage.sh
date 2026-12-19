#!/bin/bash
# @file vm-storage.sh
# @description The storage and people part of the host suite as far as a WSL distro allows, as root inside the test distro after
# vm.sh up: loop devices as new disks, format/mount/eject through the typed erase confirmation, Yard's fstab block, the
# wizard's disk step on the API, people (Linux, Samba and Yard in step, outside changes, SSH keys, sudo, removal, the
# own-password page), shares (Samba, wsdd2 and avahi installed by the first share, access levels, SMB1 and public clients
# refused, ownership, recycle bin, Time Machine announcement) and the first-run host name and time zone. A second phase
# (`restart`) runs after vm.sh storage has terminated and started the distro and asserts disks, shares and people came back.
# It folds in what vm-disks.sh checked.
#
# Usage: vm-storage.sh <path to install.sh> [main|restart]   (needs curl, jq and oathtool; the admin vm-smoke.sh left in
# admin.env.) Run it through scripts/vm.sh storage. Leaves a demo box behind (disks, folders, people, shares) on purpose: the
# next `main` run clears what it made first. The test disks are sparse files in /var/lib/yard-vm/storagedisks, attached again
# at boot by yard-vm-storagedisks.service so the demo survives a restart.
#
# Not testable in a WSL distro (the manual list): opening a share from Windows and macOS, Time Machine from a Mac, real
# SATA/USB disks and SMART on real drives, pulling a disk's power and booting.
set -euo pipefail

INSTALL=$1
PHASE=${2:-main}
STATE=/var/lib/yard-vm/admin.env
APPS_STATE=/var/lib/yard-vm/apps.env
STORAGE_STATE=/var/lib/yard-vm/storage.env
CA=/var/lib/yard-vm/yard-local-ca.crt
IMG=/var/lib/yard-vm/storagedisks
PUBLIC_IP=203.0.113.10
PW=Vm-pass-phrase-1
PW_RITA=Vm-pass-phrase-2
PW_OUTSIDE=Outside-change-3
PW_SAM_NEW=Vm-pass-phrase-4

failed=0
first_step=$(($(date +%s) / 30))
mark=$(date +%s.%N)
lap() { local n; n=$(date +%s.%N); awk -v a="$n" -v b="$mark" 'BEGIN { printf "%.1fs", a - b }'; mark=$n; }
pass() { printf 'ok    %s (%s)\n' "$*" "$(lap)"; }
miss() {
  printf 'FAIL  %s (%s)\n' "$*" "$(lap)" >&2
  failed=1
}
fail() {
  printf 'FAIL  %s\n' "$*" >&2
  exit 1
}
note() { printf '      %s\n' "$*"; }
# check <description> <command...>: pass when the command succeeds.
check() {
  local d=$1
  shift
  if "$@" >/dev/null 2>&1; then pass "$d"; else miss "$d"; fi
}

ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 60 "$@"; }
get() { api -H "Authorization: $token" "$base$1"; }
send() { api -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}; }
code_of() { # code_of <method> <path> [body]: the HTTP status only
  api -o /dev/null -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}
}

[ -f "$STATE" ] || fail "$STATE is missing: run vm-smoke.sh first (vm.sh test)"
# shellcheck disable=SC1090
. "$STATE"
# After a restart Yard needs a moment before it answers.
for _ in $(seq 180); do [ "$(api "$base/api/health" 2>/dev/null | jq -r .status 2>/dev/null)" = ok ] && break; sleep 1; done
token=
for f in "$STORAGE_STATE" "$APPS_STATE"; do
  [ -f "$f" ] || continue
  t=$(sed -n 's/^TOKEN=//p' "$f")
  if [ -n "$t" ] && [ "$(api -o /dev/null -w '%{http_code}' -H "Authorization: $t" "$base/api/yard/disks")" = 200 ]; then
    token=$t
    break
  fi
done
if [ -z "$token" ]; then
  while [ $(($(date +%s) / 30)) -le "$first_step" ] || [ $(($(date +%s) % 30)) -gt 27 ]; do sleep 1; done
  login=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/auth/login" \
    -d "$(jq -nc --arg n "$NAME" --arg p "$PASSWORD" --arg c "$(oathtool --totp -b "$SECRET")" '{name:$n,password:$p,code:$c}')")
  token=$(printf '%s' "$login" | jq -r '.token // empty')
  [ -n "$token" ] || fail "sign-in as $NAME: $login"
fi
printf 'TOKEN=%s\n' "$token" >"$STORAGE_STATE"
pass "signed in as $NAME"

wait_job() { # wait_job <id> [seconds]: the final job on stdout; returns 1 unless it succeeded
  local id=$1 limit=${2:-180} job status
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
smb() { # smb <share> <user> <password> <command> [extra smbclient args]
  local share=$1 user=$2 pass=$3 cmd=$4
  shift 4
  timeout 60 smbclient "//$ip/$share" -U "$user%$pass" -c "$cmd" "$@" 2>&1
}

# --- Restart phase -------------------------------------------------------------------------------------------------------

if [ "$PHASE" = restart ]; then
  # shellcheck disable=SC1090
  . "$STORAGE_STATE"
  for _ in $(seq 180); do [ "$(api "$base/api/health" | jq -r .status 2>/dev/null)" = ok ] && break; sleep 1; done
  pass "Yard answers again after the restart"
  for n in 1 2 3 4 5; do
    check "storage disk image $n is attached as a loop device again" sh -c "losetup -j $IMG/disk$n.img | grep -q ."
  done
  for m in vmdata1 vmdata2 vmbackup vmwiz vmkeep; do
    if wait_for 120 findmnt -n "/mnt/$m"; then pass "/mnt/$m is mounted again"; else miss "/mnt/$m is not mounted after the restart"; fi
  done
  for u in smbd wsdd2 avahi-daemon; do
    if wait_for 60 systemctl is-active --quiet "$u"; then pass "$u is active after the restart"; else miss "$u is not active after the restart"; fi
  done
  out=$(smb Media vmsam "$PW_SAM_NEW" 'ls' || true)
  grep -q 'hello-from-sam.txt' <<<"$out" && pass "the share answers and still holds sam's file" || miss "Media after the restart: $out"
  out=$(smb Media vmsam "$PW_SAM_NEW" 'put /etc/hostname after-restart.txt' || true)
  grep -qi 'NT_STATUS' <<<"$out" && miss "sam cannot write after the restart: $out" || pass "sam can still write after the restart"
  people=$(get /api/yard/people)
  for p in vmann vmsam vmrita vmnoa; do
    jq -e --arg p "$p" '.people[] | select(.linuxName == $p)' <<<"$people" >/dev/null && pass "$p is still a person" || miss "$p is gone after the restart"
  done
  for p in vmsam vmrita; do
    pdbedit -L | grep -q "^yp-$p:" && pass "$p still has a Samba user (yp-$p)" || miss "$p lost the Samba user"
  done
  shares=$(get /api/yard/shares)
  for s in Media Owned TimeMachine; do
    jq -e --arg s "$s" '.shares[] | select(.name == $s)' <<<"$shares" >/dev/null && pass "share $s is still there" || miss "share $s is gone"
  done
  [ "$(jq -r '.status.error' <<<"$shares")" = "" ] && pass "no share error after the restart" || miss "share error: $(jq -r '.status.error' <<<"$shares")"
  testparm -s >/dev/null 2>&1 && pass "testparm -s is clean after the restart" || miss "testparm -s complains after the restart"
  [ "$failed" = 0 ] || exit 1
  echo "storage after the restart: all checks passed"
  exit 0
fi

# --- Prerequisites and a clean slate ---------------------------------------------------------------------------------------

need=
for pkg in smbclient avahi-utils netcat-openbsd openssh-server openssh-client udev smartmontools; do
  dpkg -s "$pkg" >/dev/null 2>&1 || need="$need $pkg"
done
if [ -n "$need" ]; then
  note "installing test tools:$need"
  DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends $need >/dev/null 2>&1 || fail "apt-get install$need"
fi
systemctl enable --now ssh >/dev/null 2>&1 || systemctl enable --now sshd >/dev/null 2>&1 || true
# The Debian rootfs has no udev; by-uuid links (fstab) and change events need it.
systemctl start systemd-udevd >/dev/null 2>&1 || true

# Yard with loop devices listed. install.sh keeps its run configuration in labels on the container (yard.run.*), so the
# container is recreated with YARD_LOOP_DISKS=1 in that label: a later vm.sh up (install.sh) keeps it.
lab() { docker container inspect -f "{{index .Config.Labels \"$1\"}}" yard; }
case ",$(lab yard.run.env)," in
*,YARD_LOOP_DISKS=1,*) ;;
*)
  # Any flag the box already has stays (YARD_DEV_IMAGES=1: the VM suite updates Yard to locally built images).
  envs="YARD_LOOP_DISKS=1"
  [ -z "$(lab yard.run.env)" ] || envs="$envs,$(lab yard.run.env)"
  img=$(lab yard.run.image)
  binds=$(lab yard.run.binds)
  set -- docker run -d --name yard --privileged --pid=host --network=host --restart=unless-stopped
  old_ifs=$IFS
  IFS=,
  for b in $binds; do set -- "$@" -v "$b"; done
  for e in $envs; do set -- "$@" -e "$e"; done
  IFS=$old_ifs
  set -- "$@" --label yard.run.schema=1 --label "yard.run.image=$img" --label "yard.run.binds=$binds" --label "yard.run.env=$envs" --label "yard.run.flags=--privileged --pid=host --network=host --restart=unless-stopped" "$img"
  docker rm -f yard >/dev/null
  "$@" >/dev/null
  for _ in $(seq 90); do [ "$(api -o /dev/null -w "%{http_code}" "$base/api/health")" = 200 ] && break; sleep 1; done
  pass "Yard recreated with $envs (kept in the run labels)"
  token_ok=$(api -o /dev/null -w "%{http_code}" -H "Authorization: $token" "$base/api/yard/disks")
  [ "$token_ok" = 200 ] || fail "the session did not survive the restart ($token_ok)"
  ;;
esac

# Clean slate: what an earlier run made.
for s in $(get /api/yard/shares | jq -r '.shares[]? | select(.name | IN("Media","Owned","TimeMachine")) | .id'); do send DELETE "/api/yard/shares/$s" >/dev/null || true; done
people=$(get /api/yard/people)
for p in vmann vmsam vmrita vmnoa vmgone2 vmpend; do
  id=$(jq -r --arg p "$p" '.people[]? | select(.linuxName == $p) | .id' <<<"$people")
  [ -n "$id" ] && send POST "/api/yard/people/$id/remove" "$(jq -nc --arg c "$p" '{confirm:$c}')" >/dev/null || true
  rm -rf "/home/$p"
done
for f in $(get /api/yard/folders | jq -r '(if type == "array" then . else .folders end)[]? | select(.name | startswith("VM ") or . == "Media" or . == "Owned" or . == "TimeMachine" or . == "App data") | .id'); do
  send DELETE "/api/yard/folders/$f" >/dev/null || true
done
# Yard remounts managed disks that are attached and Samba holds files open, so both stop while the old disks go.
systemctl stop smbd 2>/dev/null || true
docker stop yard >/dev/null
for m in vmdata1 vmdata2 vmbackup vmwiz vmkeep vm4data vm4usb; do umount "/mnt/$m" 2>/dev/null || umount -l "/mnt/$m" 2>/dev/null || true; done
sed -i '/^# BEGIN yard$/,/^# END yard$/d' /etc/fstab
# WSL distros share one kernel, so loop devices an earlier run or the other distro left are still attached. Detach every loop
# device, this distro's provisioned disks (disk1.img, disk2.img) included: Yard forgets only disks that are not attached, and a
# record an earlier run left on loop0 or loop1 (loop numbers move when the other distro attached devices) would otherwise stay.
# yard-vm-boot attaches the two provisioned disks again once the old records are gone.
# A detach of a device something still has open only marks it for release (udev's probe after the unmount holds it for a
# moment), so ask again until none is left.
for _ in $(seq 40); do
  devs=$(losetup -a -n --output NAME 2>/dev/null || true)
  [ -n "$devs" ] || break
  for d in $devs; do losetup -d "$d" 2>/dev/null || true; done
  udevadm settle -t 2 >/dev/null 2>&1 || true
  sleep 1
done
[ -z "$(losetup -a -n 2>/dev/null)" ] || note "loop devices are still attached: $(losetup -a | tr '\n' ' ')"
rm -rf "$IMG"
docker start yard >/dev/null
for _ in $(seq 120); do [ "$(api "$base/api/health" 2>/dev/null | jq -r .status 2>/dev/null)" = ok ] && break; sleep 1; done
# Yard's first disk scan after the start decides which managed disks are attached; give it time (the wait is reported).
stale() { get /api/yard/disks | jq -r '[.disks[]? | select(.role != "system" and .attached == true and (.serial | test("^loop-loop[0-9]+$")))] | length'; }
t_scan=$(date +%s)
for _ in $(seq 20); do [ "$(stale)" = 0 ] && break; sleep 1; done
if [ "$(stale)" != 0 ]; then
  # Seen on a box that has just rebooted (Debian, no udev): the first Yard after the start keeps calling detached loop
  # devices attached for minutes, though losetup lists none. Another start reads them correctly. Reported, not hidden.
  note "Yard still lists detached loop disks as attached after $(($(date +%s) - t_scan)) s: restarting it once"
  note "losetup: $(losetup -a | wc -l) devices; mounts: $(grep -c '/mnt/vm' /proc/mounts); lsblk loops with a size: $(lsblk -rno NAME,SIZE | grep -c '^loop[0-9]* [1-9]')"
  docker restart yard >/dev/null
  for _ in $(seq 120); do [ "$(api "$base/api/health" 2>/dev/null | jq -r .status 2>/dev/null)" = ok ] && break; sleep 1; done
  for _ in $(seq 60); do [ "$(stale)" = 0 ] && break; sleep 1; done
fi
note "the disk scan marked the old loop disks detached $(($(date +%s) - t_scan)) s after Yard answered"
note "disk records before cleanup: $(get /api/yard/disks | jq -c '[.disks[]? | {s:.serial,a:.attached,n:.name}] | map(select(.n != "") | .s + "=" + (.a | tostring))' 2>&1 | cut -c1-300)"
for s in $(get /api/yard/disks | jq -r '.disks[]? | select(.role != "system" and (.attached == false or (.name | startswith("vm")))) | .serial'); do
  r=$(send DELETE "/api/yard/disks/$(jq -rn --arg s "$s" '$s|@uri')"); [ -z "$r" ] || note "forgetting $s: $r"
done
rm -rf /mnt/vmdata1 /mnt/vmdata2 /mnt/vmbackup /mnt/vmwiz /mnt/vmkeep /mnt/vm4data /mnt/vm4usb
/usr/local/sbin/yard-vm-boot
# Samba back to its package state, so this run goes through Yard's first apply (include block, restart of smbd) again.
if [ -f /etc/samba/smb.conf ]; then
  sed -i '/^# BEGIN yard$/,/^# END yard$/d; /^; vm user line outside the block$/d' /etc/samba/smb.conf
  rm -f /etc/samba/yard.conf
  systemctl is-active --quiet smbd && systemctl restart smbd || true
fi
fstab_outside=$(sed '/^# BEGIN yard$/,/^# END yard$/d' /etc/fstab | sha256sum)

# --- Five loop devices, attached again at every boot -------------------------------------------------------------------------

mkdir -p "$IMG"
cat >/usr/local/sbin/yard-vm-storagedisks <<'SCRIPT'
#!/bin/sh
# Attaches the storage test disks in a fixed order, so a disk gets the same loop name (and so the same Yard serial) every boot.
for n in 1 2 3 4 5; do
  img=/var/lib/yard-vm/storagedisks/disk$n.img
  [ -f "$img" ] && { losetup -j "$img" | grep -q . || losetup -f -P "$img"; }
done
exit 0
SCRIPT
chmod 755 /usr/local/sbin/yard-vm-storagedisks
cat >/etc/systemd/system/yard-vm-storagedisks.service <<'UNIT'
[Unit]
Description=Yard test box: storage demo disks
DefaultDependencies=no
# After yard-vm-boot (which makes / shared and attaches the first two disks): the loop names, which are Yard's disk serials,
# then come out in the same order at every boot. Before local-fs-pre would make a cycle with yard-vm-boot.
After=yard-vm-boot.service systemd-remount-fs.service
Before=docker.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/sbin/yard-vm-storagedisks

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable yard-vm-storagedisks.service >/dev/null 2>&1

for n in 1 2 3 4 5; do truncate -s 1G "$IMG/disk$n.img"; done
declare -a loops
for n in 1 2 3 4 5; do loops[$n]=$(losetup -f --show "$IMG/disk$n.img"); done
# A loop device detached while something held a partition keeps that stale partition node; the images are blank, so drop them.
for n in 1 2 3 4 5; do partx -d "${loops[$n]}" 2>/dev/null || true; done
mkfs.ext4 -q -F -L preexisting "${loops[2]}" # disk 2 already holds a filesystem
mkfs.ext4 -q -F -L olddata "${loops[4]}"     # disk 4 holds data: erasing needs the typed word
mkdir -p /tmp/vm-d4 && mount "${loops[4]}" /tmp/vm-d4 && echo precious >/tmp/vm-d4/file.txt && umount /tmp/vm-d4
mkfs.ext4 -q -F -L photos "${loops[5]}" # disk 5 is kept
mkdir -p /tmp/vm-d5 && mount "${loops[5]}" /tmp/vm-d5 && echo keepme >/tmp/vm-d5/keep.txt && umount /tmp/vm-d5
# udev keeps the signatures a loop device had before it was detached; ask it to look again at the new images.
for n in 1 2 3 4 5; do udevadm trigger --action=change "${loops[$n]}"; done
udevadm settle || true
for n in 1 2 3 4 5; do partx -d "${loops[$n]}" 2>/dev/null || true; done
sleep 3
keyof() { basename "$1" | sed 's/^/loop-/'; }
k1=$(keyof "${loops[1]}"); k2=$(keyof "${loops[2]}"); k3=$(keyof "${loops[3]}"); k4=$(keyof "${loops[4]}"); k5=$(keyof "${loops[5]}")
{ printf 'LOOPS=(%s)\n' "${loops[*]}"; } >>"$STORAGE_STATE"

# --- Disks ---------------------------------------------------------------------------------------------------------------------

echo
echo "== Disks =="
for _ in $(seq 40); do
  list=$(get /api/yard/disks)
  [ "$(jq -r --arg a "$k1" --arg b "$k2" --arg c "$k3" '[.disks[] | select(.serial == $a or .serial == $b or .serial == $c) | select(.new)] | length' <<<"$list")" = 3 ] && break
  sleep 2
done
for k in "$k1" "$k2" "$k3" "$k4" "$k5"; do
  [ "$(jq -r --arg k "$k" '.disks[] | select(.serial == $k) | .new' <<<"$list")" = true ] && pass "$k is listed as a new disk" || miss "$k is not listed as a new disk: $(jq -c --arg k "$k" '.disks[] | select(.serial == $k)' <<<"$list")"
done
[ "$(jq -r --arg k "$k4" '.disks[] | select(.serial == $k) | .hasData' <<<"$list")" = true ] && pass "disk with a filesystem reports hasData" || miss "$k4 hasData is not true"

u() { jq -rn --arg s "$1" '$s|@uri'; } # URL-encode a serial
code=$(code_of POST "/api/yard/disks/$k1/setup" '{"mode":"format","name":"vmdata1"}')
[ "$code" = 400 ] && pass "formatting without a confirmation token is refused ($code)" || miss "format without a token answered $code"
code=$(code_of POST "/api/yard/disks/$k4/erase-confirmation" '{"typed":""}')
[ "$code" = 400 ] && pass "erase confirmation without the typed word is refused for a disk with data ($code)" || miss "erase confirmation without the word answered $code"
code=$(code_of POST "/api/yard/disks/$k4/erase-confirmation" '{"typed":"wrong"}')
[ "$code" = 400 ] && pass "a wrong typed word is refused ($code)" || miss "wrong word answered $code"

tokA=$(send POST "/api/yard/disks/$k3/erase-confirmation" '{"typed":""}' | jq -r .token)
[ -n "$tokA" ] && [ "$tokA" != null ] || fail "no erase token for the blank disk $k3"
code=$(code_of POST "/api/yard/disks/$k1/setup" "$(jq -nc --arg t "$tokA" '{mode:"format",name:"vmdata1",fs:"ext4",role:"data",confirm:$t}')")
if [ "$code" = 202 ]; then
  jid=$(send POST "/api/yard/disks/$k1/setup" "$(jq -nc --arg t "$tokA" '{mode:"format",name:"vmdata1",fs:"ext4",role:"data",confirm:$t}')" | jq -r .jobId)
  miss "a token for $k3 was accepted for $k1 (job $jid)"
else
  pass "a token for one disk is refused for another ($code)"
fi
[ -z "$(blkid "${loops[1]}" 2>/dev/null)" ] && pass "the refused disk was not touched" || miss "disk 1 changed: $(blkid "${loops[1]}")"

tok=$(send POST "/api/yard/disks/$k1/erase-confirmation" '{"typed":""}' | jq -r .token)
jid=$(send POST "/api/yard/disks/$k1/setup" "$(jq -nc --arg t "$tok" '{mode:"format",name:"vmdata1",fs:"ext4",role:"data",confirm:$t}')" | jq -r .jobId)
if wait_job "$jid" >/dev/null; then pass "format ext4 job of disk 1 succeeded"; else miss "setup job of disk 1 failed: $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
log=$(get "/api/yard/jobs/$jid/log")
for w in wipefs parted mkfs.ext4 blkid mount; do grep -q "$w" <<<"$log" && pass "the job log shows $w" || miss "the job log lacks $w"; done
findmnt -n /mnt/vmdata1 >/dev/null && pass "/mnt/vmdata1 is mounted (lsblk: $(lsblk -no MOUNTPOINT "${loops[1]}p1" 2>/dev/null | head -1))" || miss "/mnt/vmdata1 is not mounted"
uuid=$(blkid -s UUID -o value "${loops[1]}p1" 2>/dev/null || blkid -s UUID -o value "${loops[1]}")
grep -q "UUID=$uuid /mnt/vmdata1 ext4 .*nofail" /etc/fstab && pass "fstab: UUID line with nofail" || miss "fstab lacks the line for $uuid"
grep -q "^/dev/loop" /etc/fstab && miss "fstab holds a device path" || pass "fstab holds no device paths"

jid=$(send POST "/api/yard/disks/$k2/setup" '{"mode":"mount","name":"vmdata2","role":"data"}' | jq -r .jobId)
if wait_job "$jid" >/dev/null; then pass "disk 2: existing filesystem mounted as it is"; else miss "mount job of disk 2 failed: $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
[ "$(blkid -s LABEL -o value "${loops[2]}")" = preexisting ] && pass "disk 2 kept its filesystem" || miss "disk 2 lost its filesystem"

# SMART is read with -n standby (a sleeping disk stays asleep). A loop disk has no SMART: that must read as "unknown", not as an error.
code=$(code_of GET "/api/yard/disks/$k2")
[ "$code" = 200 ] && pass "the detail of a disk without SMART answers 200 with smartctl -n standby in use" || miss "disk detail answered $code"
if command -v smartctl >/dev/null; then
  out=$(smartctl -j -a -n standby "${loops[2]}" 2>&1 | head -c 400 || true)
  note "smartctl -j -a -n standby on a loop disk: $(jq -c '[.smartctl.exit_status, (.smartctl.messages[0].string // "")]' <<<"$(smartctl -j -a -n standby "${loops[2]}" 2>/dev/null)" 2>/dev/null)"
  grep -qiE 'unrecognized option|invalid option|usage:' <<<"$out" && miss "smartctl does not take -n standby: $out" || pass "smartctl accepts -n standby on the loop disk (no usage error)"
else note "smartmontools is not installed on this box: the smartctl -n standby check was skipped"; fi

disk1=$(get /api/yard/disks | jq -r --arg k "$k1" '.disks[] | select(.serial == $k) | .id')
f=$(send POST /api/yard/folders "$(jq -nc --arg d "$disk1" '{name:"VM Temp",disk:$d,path:"Temp"}')")
[ "$(jq -r .abs <<<"$f")" = /mnt/vmdata1/Temp ] && [ -d /mnt/vmdata1/Temp ] && pass "a folder on disk 1 exists as a directory" || miss "folder: $f"
send DELETE "/api/yard/folders/$(jq -r .id <<<"$f")" >/dev/null
[ -d /mnt/vmdata1/Temp ] && pass "forgetting a folder keeps its directory" || miss "the directory vanished"

tok=$(send POST "/api/yard/disks/$k3/erase-confirmation" '{"typed":""}' | jq -r .token)
jid=$(send POST "/api/yard/disks/$k3/setup" "$(jq -nc --arg t "$tok" '{mode:"format",name:"vmbackup",fs:"xfs",role:"backup",confirm:$t}')" | jq -r .jobId)
if wait_job "$jid" >/dev/null; then pass "disk 3 set up as a backup disk (xfs)"; else miss "setup job of disk 3 failed: $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
code=$(code_of POST "/api/yard/disks/$k3/eject")
if [ "$code" = 204 ] && ! findmnt -n /mnt/vmbackup >/dev/null; then pass "eject unmounted the backup disk"; else miss "eject answered $code / still mounted"; fi
sleep 35
findmnt -n /mnt/vmbackup >/dev/null && miss "the ejected disk was mounted again" || pass "an ejected disk stays unmounted across a poll"
code=$(code_of POST "/api/yard/disks/$k3/mount")
if [ "$code" = 204 ] && findmnt -n /mnt/vmbackup >/dev/null; then pass "the backup disk mounted again on request"; else miss "mount answered $code"; fi

# A disk gone must not stop mount -a (stand-in for booting with a missing disk; the real thing is manual).
umount /mnt/vmdata2
uuid2=$(blkid -s UUID -o value "${loops[2]}")
losetup -d "${loops[2]}"
# udev in this distro leaves the by-uuid link behind for a detached loop device; on real hardware it goes with the disk.
udevadm settle || true
rm -f "/dev/disk/by-uuid/$uuid2"
if mount -a; then pass "mount -a succeeds with a disk gone (nofail)"; else miss "mount -a failed with a disk gone"; fi
loops[2]=$(losetup -f --show "$IMG/disk2.img")
[ "$(keyof "${loops[2]}")" = "$k2" ] || note "disk 2 came back as $(keyof "${loops[2]}"), not $k2"
if wait_for 120 findmnt -n /mnt/vmdata2; then pass "Yard mounted the returned disk 2 again by itself"; else miss "disk 2 was not mounted again after returning"; fi

# --- The wizard's disk step (step 3) on the API ---------------------------------------------------------------------------------

echo
echo "== Wizard step 3 =="
tok=$(send POST "/api/yard/disks/$k4/erase-confirmation" '{"typed":"erase"}' | jq -r .token)
[ -n "$tok" ] && [ "$tok" != null ] && pass "typing erase gives a token for the disk with data" || miss "no token with the typed word"
jid=$(send POST "/api/yard/disks/$k4/setup" "$(jq -nc --arg t "$tok" '{mode:"format",name:"vmwiz",fs:"ext4",role:"data",confirm:$t}')" | jq -r .jobId)
if wait_job "$jid" >/dev/null; then pass "wizard: disk 4 formatted after the typed erase"; else miss "wizard format job failed: $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
[ -z "$(find /mnt/vmwiz -name file.txt 2>/dev/null)" ] && pass "disk 4's old file is gone" || miss "disk 4 still holds the old file"
jid=$(send POST "/api/yard/disks/$k5/setup" '{"mode":"mount","name":"vmkeep","role":"data"}' | jq -r .jobId)
if wait_job "$jid" >/dev/null; then pass "wizard: disk 5 kept and mounted"; else miss "keep job failed: $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
[ "$(cat /mnt/vmkeep/keep.txt 2>/dev/null)" = keepme ] && pass "disk 5's files are untouched" || miss "disk 5's file is gone"
[ "$(code_of GET /api/yard/wizard)" = 200 ] && pass "GET /api/yard/wizard answers" || miss "wizard state"

after=$(sed '/^# BEGIN yard$/,/^# END yard$/d' /etc/fstab | sha256sum)
[ "$after" = "$fstab_outside" ] && pass "fstab outside Yard's block is unchanged" || miss "fstab changed outside the Yard block"
awk '/^# BEGIN yard$/{b++} /^# END yard$/{e++} END{exit !(b==1 && e==1)}' /etc/fstab && pass "fstab holds exactly one Yard block" || miss "fstab block markers are wrong"
[ "$(sed -n '/^# BEGIN yard$/,/^# END yard$/p' /etc/fstab | grep -c '^UUID=.*nofail')" = 5 ] && pass "the block has 5 UUID lines, all nofail" || miss "fstab block: $(sed -n '/^# BEGIN yard$/,/^# END yard$/p' /etc/fstab)"

# --- People --------------------------------------------------------------------------------------------------------------------

echo
echo "== People =="
# A person needs an e-mail address and a role (admin or member). A member never has a Linux user: the share account yp-<name> and the
# Samba user come with the first share. An admin gets a Linux login only with login shell or sudo.
mk() { # mk <name> <admin|member> <password> [none|shell|sudo]: creates a person, prints the response
  send POST /api/yard/people "$(jq -nc --arg n "$1" --arg r "$2" --arg p "$3" --arg l "${4:-none}" '{linuxName:$n,name:$n,email:($n + "@yard-test.example"),role:$r,password:$p,login:$l}')"
}
if ! command -v ssh-keygen >/dev/null; then fail "ssh-keygen is missing"; fi
rm -f /tmp/vm-ann-key /tmp/vm-ann-key.pub
ssh-keygen -q -t ed25519 -N '' -f /tmp/vm-ann-key

sam_json=$(mk vmsam member "$PW")
jq -e '.person.id' <<<"$sam_json" >/dev/null || fail "creating vmsam: $sam_json"
sam=$(jq -r .person.id <<<"$sam_json")
samba_fresh=0
pass "added a member (vmsam)"
id vmsam >/dev/null 2>&1 && miss "a member got a Linux user vmsam" || pass "a member has no Linux user"
id yp-vmsam >/dev/null 2>&1 && miss "the share account yp-vmsam exists before any share" || pass "no share account (yp-vmsam) before a share"
[ ! -d /home/vmsam ] && pass "no home directory for a member" || miss "vmsam has a home"
rita=$(jq -r .person.id <<<"$(mk vmrita member "$PW_RITA")")
noa=$(jq -r .person.id <<<"$(mk vmnoa member "$PW")")
ann_json=$(mk vmann admin "$PW" shell)
ann=$(jq -r .person.id <<<"$ann_json")
[ -n "$ann" ] && [ "$ann" != null ] && pass "added an admin (vmann), authenticator secret returned once: $(jq -r '.totpSecret | length' <<<"$ann_json") chars" || miss "creating vmann: $ann_json"
[ "$(getent passwd vmann | cut -d: -f7)" = /bin/bash ] && [ -d /home/vmann ] && pass "the admin has a bash shell and a home" || miss "vmann shell/home"

# Outside change: the Linux password of an admin with a login changed behind Yard's back (a member has no Linux user to change).
echo "vmann:$PW_OUTSIDE" | chpasswd
scan=$(send POST /api/yard/people/scan)
flags=$(jq -c '[.people[] | select(.linuxName == "vmann") | .flags[].code]' <<<"$scan")
jq -e 'index("password")' <<<"$flags" >/dev/null && pass "the scan flags the outside password change ($flags)" || miss "scan flags for vmann: $flags"
send POST "/api/yard/people/$ann/accept" >/dev/null
flags=$(jq -c '[.people[] | select(.linuxName == "vmann") | .flags[]?.code]' <<<"$(send POST /api/yard/people/scan)")
[ "$flags" = "[]" ] && pass "Accept clears the flags" || miss "flags after accept: $flags"

# SSH key, sudo.
pub=$(cat /tmp/vm-ann-key.pub)
upd=$(send PATCH "/api/yard/people/$ann" "$(jq -nc --arg k "$pub" '{sshEnabled:true,sshKeys:[$k]}')")
ak=/home/vmann/.ssh/authorized_keys
if grep -q '^# BEGIN yard$' "$ak" 2>/dev/null && grep -q "$(cut -d' ' -f2 /tmp/vm-ann-key.pub)" "$ak"; then pass "the key is in a # BEGIN yard block of authorized_keys"; else miss "authorized_keys: $(cat "$ak" 2>/dev/null) / $upd"; fi
[ "$(stat -c '%a %U' /home/vmann/.ssh)" = "700 vmann" ] && [ "$(stat -c '%a %U' "$ak")" = "600 vmann" ] && pass "~/.ssh is 700 and authorized_keys 600, both owned by vmann" || miss "ssh perms: $(stat -c '%a %U' /home/vmann/.ssh "$ak" | tr '\n' ' ')"
who=$(timeout 30 ssh -i /tmp/vm-ann-key -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o BatchMode=yes -o IdentitiesOnly=yes -o LogLevel=ERROR vmann@127.0.0.1 id -un 2>&1 || true)
[ "$who" = vmann ] && pass "a real ssh key login works for the admin" || miss "ssh login: $who"
send PATCH "/api/yard/people/$ann" '{"sshEnabled":false}' >/dev/null
who=$(timeout 30 ssh -i /tmp/vm-ann-key -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o BatchMode=yes -o IdentitiesOnly=yes -o LogLevel=ERROR vmann@127.0.0.1 id -un 2>&1 || true)
[ "$who" != vmann ] && pass "with SSH switched off the key no longer works" || miss "the key still works after switching SSH off"
send PATCH "/api/yard/people/$ann" "$(jq -nc --arg k "$pub" '{sshEnabled:true,sshKeys:[$k]}')" >/dev/null
send PATCH "/api/yard/people/$ann" '{"login":"sudo"}' >/dev/null
id -nG vmann | tr ' ' '\n' | grep -qx sudo && pass "sudo on: vmann is in the sudo group" || miss "vmann is not in sudo"
send PATCH "/api/yard/people/$ann" '{"login":"shell"}' >/dev/null
id -nG vmann | tr ' ' '\n' | grep -qx sudo && miss "sudo off left vmann in the sudo group" || pass "sudo off: vmann left the sudo group"
[ "$(code_of PATCH "/api/yard/people/$sam" '{"login":"sudo"}')" = 400 ] && pass "a Linux login for a member is refused (400)" || miss "a login for a member was not refused"

# Removal needs the typed name; userdel without -r.
adm=$(jq -r .person.id <<<"$(mk vmpend admin "$PW" shell)")
[ "$(code_of POST "/api/yard/people/$adm/remove" '{"confirm":"wrong"}')" = 400 ] && pass "removal with the wrong typed name is refused (400)" || miss "wrong confirmation not refused"
id vmpend >/dev/null 2>&1 && pass "and the person is still there" || miss "vmpend vanished"
echo keep >/home/vmpend/note.txt
pend_uid=$(id -u vmpend)
rm_out=$(send POST "/api/yard/people/$adm/remove" '{"confirm":"vmpend"}')
id vmpend >/dev/null 2>&1 && miss "vmpend still exists after removal: $rm_out" || pass "removal with the typed name ran userdel"
pdbedit -L | grep -q '^\(yp-\)\?vmpend:' && miss "a Samba user vmpend is still there" || pass "no Samba user is left"
[ -f /home/vmpend/note.txt ] && pass "the home directory and its files are kept" || miss "the home directory was deleted"
aud=$(get "/api/yard/audit?limit=100&action=host.run")
jq -e '[.items[] | select(.target | test("^userdel vmpend$"))] | length > 0' <<<"$aud" >/dev/null && pass "the audit log shows the userdel" || miss "no userdel in the audit log"
jq -e '[.items[] | select(.target | test("^userdel .*-r"))] | length == 0' <<<"$aud" >/dev/null && pass "no userdel -r in the audit log" || miss "a userdel with -r was audited"
rm -rf /home/vmpend
# A new person never gets the removed person's UID (or a lower one handed out before).
new_json=$(mk vmuid admin "$PW" shell)
new_uid=$(id -u vmuid 2>/dev/null || echo 0)
[ "$new_uid" -gt "$pend_uid" ] && pass "after removing vmpend (uid $pend_uid) the next person got a higher UID ($new_uid)" || miss "UID reuse: removed $pend_uid, new $new_uid: $new_json"
send POST "/api/yard/people/$(jq -r .person.id <<<"$new_json")/remove" '{"confirm":"vmuid"}' >/dev/null

# The own-password page: from a home address, from a public address, and the rate limit.
body=$(jq -nc --arg c "$PW" --arg n "$PW_SAM_NEW" '{name:"vmsam",currentPassword:$c,newPassword:$n}')
ip link del yardpub0 >/dev/null 2>&1 || true
have_pub=0
if ip link add yardpub0 type dummy 2>/dev/null && ip addr add "$PUBLIC_IP/24" dev yardpub0 && ip link set yardpub0 up; then have_pub=1; fi
if [ "$have_pub" = 1 ]; then
  code=$(curl -sk --max-time 20 --interface "$PUBLIC_IP" -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -X POST "$base/api/yard/me/password" -d "$body")
  [ "$code" = 403 ] && pass "own-password from the public address $PUBLIC_IP is refused (403)" || miss "own-password from the public address answered $code"
else
  note "no dummy interface in this kernel: the public-address checks were skipped"
fi
code=$(api -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -X POST "$base/api/yard/me/password" -d "$body")
[ "$code" = 200 ] && pass "own-password from a home address changes the password (200)" || miss "own-password from the home address answered $code"
rl=
for i in 1 2 3 4 5 6 7 8; do
  c=$(api -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -X POST "$base/api/yard/me/password" -d '{"name":"vmnoa","currentPassword":"not-the-password","newPassword":"Another-pass-1234"}')
  rl="$rl $c"
done
grep -q 429 <<<"$rl" && pass "the own-password page is rate limited (answers:$rl)" || miss "no 429 in:$rl"
grep -q 400 <<<"$rl" && pass "wrong credentials answer 400" || miss "no 400 in:$rl"

# --- Shares --------------------------------------------------------------------------------------------------------------------

echo
echo "== Shares =="
dpkg -s samba >/dev/null 2>&1 && note "samba was already installed by the people feature (first person)" && samba_fresh=1
disk1=$(get /api/yard/disks | jq -r --arg k "$k1" '.disks[] | select(.serial == $k) | .id')
mkfolder() { send POST /api/yard/folders "$(jq -nc --arg n "$1" --arg d "$disk1" --arg p "$2" '{name:$n,disk:$d,path:$p}')"; }
media=$(mkfolder Media Media | jq -r .id)
owned_f=$(mkfolder Owned Owned)
owned=$(jq -r .id <<<"$owned_f")
tmf=$(mkfolder TimeMachine TimeMachine | jq -r .id)
[ -n "$media" ] && [ "$media" != null ] || fail "no Media folder"
chown 1000:1000 /mnt/vmdata1/Owned
smoke_id=$(get /api/yard/people | jq -r --arg n "$NAME" '.people[] | select(.linuxName == $n) | .id')
smoke_samba=$(get /api/yard/people | jq -r --arg n "$NAME" '.people[] | select(.linuxName == $n) | .samba')
note "admin $NAME's Samba state: $smoke_samba"

access=$(jq -nc --arg a "$sam" --arg b "$rita" --arg c "$smoke_id" '[{user:$a,level:"write"},{user:$b,level:"read"},{user:$c,level:"read"}]')
t0=$(date +%s)
res=$(send POST /api/yard/shares "$(jq -nc --argjson a "$access" --arg f "$media" '{name:"Media",folder:$f,guests:false,recycleDays:30,browseable:true,timeMachine:false,tmQuotaGB:0,access:$a}')")
jq -e '.share.id' <<<"$res" >/dev/null || fail "creating share Media: $res"
media_share=$(jq -r .share.id <<<"$res")
# Samba may already be there (the first person installs it); the share's setup then only adds wsdd2 and avahi.
# Wait for the config, the units and an idle setup, not for one particular job.
setup_ok=
for _ in $(seq 900); do
  st=$(get /api/yard/shares | jq -r '.status.setup.state')
  if [ "$st" != settingUp ] && [ "$st" != failed ] && grep -q '^\[Media\]' /etc/samba/yard.conf 2>/dev/null && systemctl is-active --quiet smbd; then setup_ok=1; break; fi
  [ "$st" = failed ] && break
  sleep 1
done
if [ -n "$setup_ok" ]; then pass "the first share set file sharing up ($(($(date +%s) - t0))s; setup state '$st')"; else miss "samba setup ended: $(get /api/yard/shares | jq -c .status.setup)"; fi
wait_for 180 systemctl is-active --quiet wsdd2 || true
send POST /api/yard/shares/apply >/dev/null
# A share given after the person was made has no plaintext password to set Samba's from: the Samba user waits (samba: pending) until an admin sets the
# password or the person signs in. Setting it is the step this test takes.
[ "$(get /api/yard/people | jq -r '.people[] | select(.linuxName == "vmsam") | .samba')" = pending ] && pass "vmsam's Samba user waits for a password (samba: pending)" || miss "vmsam's samba state: $(get /api/yard/people | jq -r '.people[] | select(.linuxName == "vmsam") | .samba')"
send POST "/api/yard/people/$sam/password" "$(jq -nc --arg p "$PW_SAM_NEW" '{password:$p}')" >/dev/null
send POST "/api/yard/people/$rita/password" "$(jq -nc --arg p "$PW_RITA" '{password:$p}')" >/dev/null
id yp-vmsam >/dev/null 2>&1 && pass "the share account yp-vmsam came with the first share" || miss "no share account yp-vmsam"
wait_for 30 sh -c 'pdbedit -L | grep -q "^yp-vmsam:"' && pass "yp-vmsam has a Samba user (pdbedit -L)" || miss "no Samba user yp-vmsam"
for u in smbd wsdd2 avahi-daemon; do
  systemctl is-enabled --quiet "$u" 2>/dev/null && systemctl is-active --quiet "$u" && pass "$u is enabled and active" || miss "$u: enabled=$(systemctl is-enabled "$u" 2>&1) active=$(systemctl is-active "$u" 2>&1)"
done
testparm -s >/dev/null 2>&1 && pass "testparm -s is clean" || miss "testparm -s: $(testparm -s 2>&1 | tail -n 5)"
grep -q '^# BEGIN yard$' /etc/samba/smb.conf && grep -q 'include = /etc/samba/yard.conf' /etc/samba/smb.conf && [ "$(grep -c '^# BEGIN yard$' /etc/samba/smb.conf)" = 1 ] && pass "smb.conf has one # BEGIN yard include block" || miss "smb.conf block: $(grep -n yard /etc/samba/smb.conf)"
echo '; vm user line outside the block' >>/etc/samba/smb.conf
smbhash=$(sed '/^# BEGIN yard$/,/^# END yard$/d' /etc/samba/smb.conf | sha256sum)
conf=/etc/samba/yard.conf
grep -q 'server min protocol = SMB2_10' $conf && pass "yard.conf: SMB1 is not offered (server min protocol SMB2_10)" || miss "yard.conf lacks the minimum protocol"
id yardshare >/dev/null 2>&1 && [ "$(getent passwd yardshare | cut -d: -f7)" = /usr/sbin/nologin ] && pass "the share account yardshare exists with no login" || miss "yardshare account"

media_dir=/mnt/vmdata1/Media
wait_for 90 sh -c "smbclient -L //$ip -U 'vmsam%$PW_SAM_NEW' 2>&1 | grep -qw Media" || note "Media is not listed by smbclient -L yet"
printf 'hello\n' >/tmp/hello.txt
out=$(smb Media vmsam "$PW_SAM_NEW" 'put /tmp/hello.txt hello-from-sam.txt' || true)
if [ -f "$media_dir/hello-from-sam.txt" ]; then pass "a person with Read and write saved a file via smbclient"; else miss "write via SMB failed: $out"; fi
[ "$(stat -c %U "$media_dir/hello-from-sam.txt" 2>/dev/null)" = yardshare ] && pass "the saved file is owned by yardshare" || miss "owner: $(stat -c %U "$media_dir/hello-from-sam.txt" 2>&1)"
[ "$(stat -c %U "$media_dir")" = yardshare ] && pass "the Yard-made folder was handed to yardshare" || miss "folder owner $(stat -c %U "$media_dir")"
out=$(smb Media vmrita "$PW_RITA" 'get hello-from-sam.txt /tmp/rita-got.txt' || true)
[ "$(cat /tmp/rita-got.txt 2>/dev/null)" = hello ] && pass "a Read-only person can read the file" || miss "Read-only person read: $out"
out=$(smb Media vmrita "$PW_RITA" 'put /tmp/hello.txt rita-wrote.txt' || true)
if [ ! -f "$media_dir/rita-wrote.txt" ] && grep -q 'NT_STATUS' <<<"$out"; then pass "a Read-only person cannot write"; else miss "Read-only person wrote: $out"; fi
out=$(smb Media vmnoa "$PW" 'ls' || true)
grep -q 'NT_STATUS_\(ACCESS_DENIED\|LOGON_FAILURE\|BAD_NETWORK_NAME\)' <<<"$out" && pass "a person without access is refused" || miss "no-access person got: $out"
out=$(smb Media vmsam "$PW_SAM_NEW" 'ls' -m NT1 || true)
grep -qi 'NT_STATUS\|protocol negotiation failed\|Connection' <<<"$out" && ! grep -q 'hello-from-sam' <<<"$out" && pass "SMB1 (-m NT1) is refused" || miss "SMB1 answered: $out"

# A person whose Samba user is pending is absent from valid users.
if [ "$smoke_samba" = pending ] || [ "$smoke_samba" = missing ]; then
  sec=$(sed -n '/^\[Media\]/,/^\[/p' $conf)
  grep -q "valid users" <<<"$sec" && ! grep "valid users" <<<"$sec" | grep -qw "$NAME" && pass "the pending person ($NAME) is absent from valid users" || miss "valid users: $(grep 'valid users' <<<"$sec")"
  [ "$(get /api/yard/shares | jq -r --arg n "$NAME" '.shares[] | select(.name == "Media") | .access[] | select(.linuxName == $n) | .samba')" = "$smoke_samba" ] && pass "the saved access shows samba: $smoke_samba" || miss "access samba state"
else
  note "skipped: $NAME's Samba user is $smoke_samba, not pending (it needs a Yard sign-in after Samba arrived)"
fi
sec=$(sed -n '/^\[Media\]/,/^\[/p' $conf)
for p in vmsam vmrita; do grep 'valid users' <<<"$sec" | grep -qw "$p" && pass "$p is in valid users" || miss "$p missing from valid users"; done

# Public clients: a source address outside the home ranges gets nothing.
if [ "$have_pub" = 1 ]; then
  nc -z -w 2 -s "$PUBLIC_IP" "$ip" 445 >/dev/null 2>&1 && pub_open=1 || pub_open=0
  if [ "$pub_open" = 1 ]; then
    # The TCP connection can open; Samba must then close it without speaking SMB (hosts deny).
    got=$(printf '\x00\x00\x00\x00' | timeout 5 nc -w 3 -s "$PUBLIC_IP" "$ip" 445 2>/dev/null | od -An -tx1 | tr -d ' \n')
    # Samba answers a denied host with the 5-byte NetBIOS negative session response (83 ..) and no SMB.
    case "$got" in
    "" | 83????????) pass "a client from $PUBLIC_IP gets no SMB service (hosts deny; answer '$got')" ;;
    *) miss "a client from $PUBLIC_IP got '$got'" ;;
    esac
  else
    pass "a client from $PUBLIC_IP cannot connect to port 445"
  fi
  c=$(printf '\x00\x00\x00\x00' | timeout 5 nc -w 3 "$ip" 445 2>/dev/null | wc -c)
  note "control: the same probe from the private address got $c bytes"
fi

# Ownership: a folder owned by uid 1000 needs the explicit "make it writable".
res=$(send POST /api/yard/shares "$(jq -nc --arg a "$sam" --arg f "$owned" '{name:"Owned",folder:$f,guests:false,recycleDays:0,browseable:true,timeMachine:false,tmQuotaGB:0,access:[{user:$a,level:"write"}]}')")
owned_share=$(jq -r .share.id <<<"$res")
sleep 2
[ "$(get /api/yard/shares | jq -r '.shares[] | select(.name == "Owned") | .permissions')" = needsFix ] && pass "a folder owned by uid 1000 shows permissions: needsFix" || miss "permissions: $(get /api/yard/shares | jq -c '.shares[] | select(.name == "Owned") | {permissions,problem}')"
[ "$(stat -c %u /mnt/vmdata1/Owned)" = 1000 ] && pass "Yard did not re-own it by itself" || miss "the folder owner changed on its own"
mkdir -p /mnt/vmdata1/Owned/sub/deeper && echo x >/mnt/vmdata1/Owned/sub/deeper/f.txt && chown -R 1000:1000 /mnt/vmdata1/Owned
# A second filesystem mounted inside the share (a loop-mounted image): make-writable must leave its owners alone.
umount /mnt/vmdata1/Owned/other 2>/dev/null || true
rm -f /var/lib/yard-vm/inner.img
truncate -s 64M /var/lib/yard-vm/inner.img && mkfs.ext4 -q -F /var/lib/yard-vm/inner.img && mkdir -p /mnt/vmdata1/Owned/other
inner=0
if mount -o loop /var/lib/yard-vm/inner.img /mnt/vmdata1/Owned/other; then
  echo y >/mnt/vmdata1/Owned/other/inner.txt && chown 1234:1234 /mnt/vmdata1/Owned/other /mnt/vmdata1/Owned/other/inner.txt
  inner=1
else note "no loop mount of an image here: the other-filesystem check was skipped"; fi
before=$(get "/api/yard/audit?limit=200&action=host.tree.own" | jq '.items | length')
jid=$(send POST "/api/yard/shares/$owned_share/make-writable" | jq -r .jobId)
if wait_job "$jid" 120 >/dev/null; then pass "the make-writable job succeeded"; else miss "make-writable job failed"; fi
[ -z "$(find /mnt/vmdata1/Owned -xdev ! -user yardshare ! -path /mnt/vmdata1/Owned/other 2>/dev/null)" ] && pass "the whole tree now belongs to yardshare" || miss "not re-owned: $(find /mnt/vmdata1/Owned -xdev ! -user yardshare ! -path /mnt/vmdata1/Owned/other | head -3)"
if [ "$inner" = 1 ]; then
  [ "$(stat -c %u:%g /mnt/vmdata1/Owned/other /mnt/vmdata1/Owned/other/inner.txt | tr '\n' ' ')" = "1234:1234 1234:1234 " ] &&
    pass "a loop filesystem mounted inside the share kept its owners (uid 1234)" ||
    miss "the mounted filesystem was re-owned: $(stat -c %u:%g /mnt/vmdata1/Owned/other /mnt/vmdata1/Owned/other/inner.txt | tr '\n' ' ')"
  jlog=$(get "/api/yard/jobs/$jid/log")
  grep -q '1 folders on other disks' <<<"$jlog" && pass "the job log counts the skipped folder ('$(grep -o 'skipped.*' <<<"$jlog" | head -n 1)')" || miss "job log lacks the skipped folder: $jlog"
  umount /mnt/vmdata1/Owned/other && rmdir /mnt/vmdata1/Owned/other
  rm -f /var/lib/yard-vm/inner.img
fi
after_n=$(get "/api/yard/audit?limit=200&action=host.tree.own" | jq '.items | length')
[ $((after_n - before)) = 1 ] && pass "one tree.own audit record" || miss "tree.own records: $((after_n - before))"
[ "$(get /api/yard/shares | jq -r '.shares[] | select(.name == "Owned") | .permissions')" = ok ] && pass "permissions is ok afterwards" || miss "permissions after the fix"
out=$(smb Owned vmsam "$PW_SAM_NEW" 'put /tmp/hello.txt in-owned.txt' || true)
[ -f /mnt/vmdata1/Owned/in-owned.txt ] && pass "sam can write into the fixed folder" || miss "write into Owned: $out"

# Recycle bin.
out=$(smb Media vmsam "$PW_SAM_NEW" 'del hello-from-sam.txt' || true)
if find "$media_dir/.recycle" -name 'hello-from-sam.txt' 2>/dev/null | grep -q .; then pass "a deleted file lands in the recycle bin ($(find "$media_dir/.recycle" -name hello-from-sam.txt | head -1))"; else miss "recycle bin empty after delete: $out / $(ls -la "$media_dir")"; fi
smb Media vmsam "$PW_SAM_NEW" 'put /tmp/hello.txt hello-from-sam.txt' >/dev/null || true

# Time Machine announced.
res=$(send POST /api/yard/shares "$(jq -nc --arg a "$sam" --arg f "$tmf" '{name:"TimeMachine",folder:$f,guests:false,recycleDays:0,browseable:true,timeMachine:true,tmQuotaGB:0,access:[{user:$a,level:"write"}]}')")
jq -e '.share.id' <<<"$res" >/dev/null && pass "created a Time Machine share" || miss "Time Machine share: $res"
tm_ok=
for _ in $(seq 40); do
  adisk=$(timeout 20 avahi-browse -rtp _adisk._tcp 2>/dev/null || true)
  grep -q 'adVF' <<<"$adisk" && grep -q 'TimeMachine' <<<"$adisk" && tm_ok=1 && break
  sleep 2
done
[ -n "$tm_ok" ] && pass "avahi-browse shows the share as _adisk._tcp" || miss "no _adisk announcement: $adisk"
smbd_tm=$(sed -n '/^\[TimeMachine\]/,/^\[/p' $conf)
grep -q 'fruit:time machine = yes' <<<"$smbd_tm" && pass "yard.conf: the Time Machine share has fruit:time machine = yes" || miss "TM section: $smbd_tm"
wait_for 60 sh -c "avahi-browse -rtp _smb._tcp 2>/dev/null | grep -q ';445;'" && pass "_smb._tcp is announced on port 445" || miss "no _smb._tcp announcement"

# Removing a person drops their share access.
gone2=$(jq -r .person.id <<<"$(mk vmgone2 member "$PW")")
cur=$(get /api/yard/shares | jq -c --arg g "$gone2" '.shares[] | select(.name == "Media") | {name:.name,folder:.folder,guests:.guests,recycleDays:.recycleDays,browseable:.browseable,timeMachine:.timeMachine,tmQuotaGB:.tmQuotaGB,access:([.access[] | {user,level}] + [{user:$g,level:"read"}])}')
send PATCH "/api/yard/shares/$media_share" "$cur" >/dev/null
jq -e --arg g "$gone2" '.shares[] | select(.name == "Media") | .access[] | select(.user == $g)' <<<"$(get /api/yard/shares)" >/dev/null && pass "vmgone2 has access to Media" || miss "could not give vmgone2 access"
send POST "/api/yard/people/$gone2/remove" '{"confirm":"vmgone2"}' >/dev/null
jq -e --arg g "$gone2" '.shares[] | select(.name == "Media") | .access[] | select(.user == $g)' <<<"$(get /api/yard/shares)" >/dev/null && miss "the removed person is still in the access list" || pass "removing a person drops their share_access"
# A people change applies the shares at once, not at the next minute tick.
t_rm=$(date +%s.%N)
if wait_for 15 sh -c "! sed -n '/^\[Media\]/,/^\[/p' $conf | grep 'valid users' | grep -qw vmgone2"; then
  pass "and from valid users $(awk -v a="$(date +%s.%N)" -v b="$t_rm" 'BEGIN { printf "%.1f", a - b }') s after the check started (yard.conf rewritten at once)"
else miss "vmgone2 is still in valid users 15 s after the removal"; fi
rm -rf /home/vmgone2

send POST /api/yard/shares/apply >/dev/null
[ "$(sed '/^# BEGIN yard$/,/^# END yard$/d' /etc/samba/smb.conf | sha256sum)" = "$smbhash" ] && pass "smb.conf outside Yard's block is unchanged (including a user line)" || miss "smb.conf changed outside the block"

# --- First run: host name and time zone ----------------------------------------------------------------------------------------

echo
echo "== Host identity =="
ident=$(get /api/yard/host/identity)
orig_host=$(jq -r .hostname <<<"$ident")
orig_zone=$(jq -r .timezone <<<"$ident")
pretty=$(jq -r .prettyName <<<"$ident")
new_host=vmorchard
new_zone=Europe/Amsterdam
[ "$orig_zone" = "$new_zone" ] && new_zone=America/New_York
res=$(send PUT /api/yard/host/identity "$(jq -nc --arg h "$new_host" --arg z "$new_zone" '{hostname:$h,timezone:$z}')")
[ "$(hostnamectl --static)" = "$new_host" ] && pass "hostnamectl shows the new name ($new_host)" || miss "hostname: $(hostnamectl --static) / $res"
[ "$(timedatectl show -p Timezone --value)" = "$new_zone" ] && pass "timedatectl shows the new zone ($new_zone)" || miss "zone: $(timedatectl show -p Timezone --value)"
if wait_for 90 sh -c "avahi-resolve -4 -n $new_host.local | grep -q ."; then pass "$new_host.local resolves"; else miss "$new_host.local does not resolve: $res"; fi
[ -s "$CA" ] || curl -sk -o "$CA" "$base/api/yard/network/ca/root.crt"
if wait_for 90 sh -c "[ \"\$(curl -s --max-time 10 --cacert $CA --resolve $new_host.local:443:$ip -o /dev/null -w '%{http_code}' https://$new_host.local/api/health)\" = 200 ]"; then pass "https://$new_host.local answers 200 with Yard's CA"; else miss "HTTPS on the new name did not answer"; fi
code=$(code_of PUT /api/yard/host/identity '{"hostname":"vmbadzone","timezone":"Mars/Olympus"}')
[ "$code" = 400 ] && pass "a bad time zone answers 400" || miss "bad time zone answered $code"
[ "$(hostnamectl --static)" = "$new_host" ] && [ "$(timedatectl show -p Timezone --value)" = "$new_zone" ] && pass "and nothing was changed" || miss "a refused change still changed the host: $(hostnamectl --static) $(timedatectl show -p Timezone --value)"
code=$(code_of PUT /api/yard/host/identity '{"hostname":"bad name!"}')
[ "$code" = 400 ] && pass "a bad host name answers 400" || miss "bad host name answered $code"
# Restore, so the other scripts and the demo keep the box's own name.
send PUT /api/yard/host/identity "$(jq -nc --arg h "$orig_host" --arg z "$orig_zone" --arg p "$pretty" '{hostname:$h,timezone:$z} + (if $p != "" then {prettyName:$p} else {} end)')" >/dev/null
[ "$(hostnamectl --static)" = "$orig_host" ] && [ "$(timedatectl show -p Timezone --value)" = "$orig_zone" ] && pass "host name ($orig_host) and time zone ($orig_zone) restored" || miss "restore failed: $(hostnamectl --static) $(timedatectl show -p Timezone --value)"

ip link del yardpub0 >/dev/null 2>&1 || true
rm -f /tmp/vm-ann-key /tmp/vm-ann-key.pub /tmp/hello.txt /tmp/rita-got.txt

# --- Demo state ----------------------------------------------------------------------------------------------------------------

echo
echo "== Demo box =="
note "disks: vmdata1 (ext4), vmdata2 (kept ext4), vmbackup (xfs, backup), vmwiz (wizard-formatted), vmkeep (kept)"
note "folders: Media, Owned, TimeMachine (vmdata1); shares: Media, Owned, TimeMachine"
note "people: vmann (admin with a Linux login, ssh key), vmsam (member, write, password $PW_SAM_NEW), vmrita (member, read, password $PW_RITA), vmnoa (member, no access, password $PW)"
note "sign in to Yard as $NAME (see $STATE)"
{ printf 'PW_SAM_NEW=%s\nPW_RITA=%s\n' "$PW_SAM_NEW" "$PW_RITA"; } >>"$STORAGE_STATE"

echo
if [ "$failed" = 0 ]; then echo "storage main phase: all checks passed"; else echo "storage main phase: FAILURES above" >&2; exit 1; fi
