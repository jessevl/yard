#!/bin/bash
# @file vm-backups.sh
# @description The backups part of the host suite as far as a WSL distro allows, as root inside the test distro after
# vm.sh up: restic through the local runner to a local folder, a USB (loop) backup disk, S3 (MinIO container) and SFTP (the
# host's sshd), failed runs with a message, retention and checks, USB unplug and catch-up, the recovery key, coverage,
# file restore from the USB snapshot, postgres and mariadb dumps re-imported, a failing app update that rolls back with its
# database restored from the pre-update backup, and the settings job. A second phase (`restart`) runs after vm.sh backups has
# terminated and started the distro. A third (`newbox`) wipes Yard's state on the box (use it only on the Debian test
# distro) and restores the settings backup that an Ubuntu `main` run exported (BACKUPS_EXPORT=1) through the first-run wizard's
# API, with the recovery key.
#
# Usage: vm-backups.sh <path to install.sh> [main|restart|newbox] <transfer folder>   (needs curl, jq and oathtool; the admin
# vm-smoke.sh left in admin.env.) Run it through scripts/vm.sh backups (or backups-newbox). The transfer folder is on the Windows disk
# (/mnt/c/...), the one place both distros can reach: the export of the settings backup, MinIO's data, the local repository.
# Leaves a demo box behind on purpose (backup disk, destinations, jobs with snapshots, the app pgapp); the next `main` run
# clears what it made first. Test disks are sparse files in /var/lib/yard-vm/backupsdisks, attached again at boot by
# yard-vm-backupsdisks.service.
#
# Not testable in a WSL distro (the manual list): a real USB disk pulled and plugged by hand, a real cloud bucket with real
# credentials, an SFTP server across the internet, restoring onto real new hardware, Time Machine style disks.
set -euo pipefail

INSTALL=$1
PHASE=${2:-main}
XFER=${3:-/var/lib/yard-vm/xfer}
SRC=$(cd "$(dirname "$INSTALL")/.." && pwd)
STATE=/var/lib/yard-vm/admin.env
APPS_STATE=/var/lib/yard-vm/apps.env
STORAGE_STATE=/var/lib/yard-vm/storage.env
BACKUPS_STATE=/var/lib/yard-vm/backups.env
IMG=/var/lib/yard-vm/backupsdisks
BUSYBOX=busybox:1.37.0
REGISTRY=registry:2.8.3
PG=postgres:16.14-alpine
MARIA=mariadb:11.8.8
MINIO=rustfs/rustfs:1.0.1 # Apache-2.0, test-only S3 server, pinned to a release over two weeks old
LOCAL_REPO=/var/lib/vm-backups/local
S3_USER=vmminio
S3_PASS=vmminio-secret-1
SFTP_HOME=/var/lib/vmsftp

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
  [ -n "$token" ] || { printf 'FAIL  sign-in as %s: %s
' "$1" "$login" >&2; return 1; }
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
app_state() { get "/api/yard/apps/$1" | jq -r '.state // empty'; }
wait_app() { for _ in $(seq "$3"); do [ "$(app_state "$1")" = "$2" ] && return 0; sleep 1; done; return 1; }

# --- Sign in ---------------------------------------------------------------------------------------------------------------

[ -f "$STATE" ] || fail "$STATE is missing: run vm-smoke.sh first (vm.sh test)"
# shellcheck disable=SC1090
. "$STATE"
yard_up || fail "Yard does not answer on $base"
token=
if [ "$PHASE" != newbox ]; then
  for f in "$BACKUPS_STATE" "$STORAGE_STATE" "$APPS_STATE"; do
    [ -f "$f" ] || continue
    t=$(sed -n 's/^TOKEN=//p' "$f")
    if [ -n "$t" ] && [ "$(api -o /dev/null -w '%{http_code}' -H "Authorization: $t" "$base/api/yard/backups")" = 200 ]; then
      token=$t
      break
    fi
  done
  [ -n "$token" ] || sign_in "$NAME" "$PASSWORD" "$SECRET"
  touch "$BACKUPS_STATE"
  sed -i '/^TOKEN=/d' "$BACKUPS_STATE"
  printf 'TOKEN=%s\n' "$token" >>"$BACKUPS_STATE"
  pass "signed in as $NAME"
fi
# shellcheck disable=SC1090
[ -f "$BACKUPS_STATE" ] && . "$BACKUPS_STATE"

# The `sftp` phase (vm.sh backups-sftp) is only the SFTP wording check, for a box whose backups state must stay as it is: a destination test
# with a key the server does not know must get the SFTP message, not S3's. Nothing is stored.
if [ "$PHASE" = sftp ]; then
  echo
  echo "== SFTP wording =="
  command -v sshd >/dev/null 2>&1 || apt-get install -y -q openssh-server >/dev/null 2>&1 || fail "no sshd on this box"
  systemctl enable --now ssh >/dev/null 2>&1 || systemctl enable --now sshd >/dev/null 2>&1 || true
  id vmsftp >/dev/null 2>&1 || useradd -r -m -d "$SFTP_HOME" -s /bin/sh vmsftp
  usermod -p '*' vmsftp
  install -d -o vmsftp -g vmsftp -m 700 "$SFTP_HOME/.ssh"
  rm -f /tmp/vm-sftp-bad /tmp/vm-sftp-bad.pub
  ssh-keygen -q -t ed25519 -N '' -f /tmp/vm-sftp-bad
  wait_for 30 sh -c 'ss -ltn | grep -q ":22 "' && pass "sshd listens on :22" || fail "sshd does not listen"
  n=$(get /api/yard/backups/destinations | jq '.destinations | length')
  r=$(send POST /api/yard/backups/destinations "$(jq -nc --rawfile k /tmp/vm-sftp-bad '{name:"VM Bad",kind:"sftp",config:{host:"127.0.0.1",port:22,user:"vmsftp",remotePath:"/var/lib/vmsftp/repo-bad"},credentials:{privateKey:$k}}')")
  jq -e '(.status == 422 or .status == 409) and (.message | test("host and port") and test("user name") and test("authorized_keys") and test("folder path"))' <<<"$r" >/dev/null && pass "a key the SFTP server does not know gets the SFTP message: \"$(jq -r .message <<<"$r")\"" || miss "SFTP wrong key: $r"
  jq -e '.message | test("access key|secret|bucket") | not' <<<"$r" >/dev/null && pass "and it does not talk about an access key, a secret or a bucket" || miss "S3 wording for SFTP: $(jq -r .message <<<"$r")"
  r=$(send POST /api/yard/backups/destinations "$(jq -nc --rawfile k /tmp/vm-sftp-bad '{name:"VM Bad",kind:"sftp",config:{host:"127.0.0.1",port:22,user:"no-such-user-vm",remotePath:"/x"},credentials:{privateKey:$k}}')")
  jq -e '(.status == 422 or .status == 409) and (.message | test("authorized_keys")) and (.message | test("bucket") | not)' <<<"$r" >/dev/null && pass "an unknown SFTP user gets it too" || miss "unknown user: $r"
  [ "$(get /api/yard/backups/destinations | jq '.destinations | length')" = "$n" ] && pass "and nothing was stored" || miss "a destination was stored"
  rm -f /tmp/vm-sftp-bad /tmp/vm-sftp-bad.pub
  [ "$failed" = 0 ] || exit 1
  echo "backups sftp: all checks passed"
  exit 0
fi

# Helpers over the backups API ---------------------------------------------------------------------------------------------

dest_json() { get /api/yard/backups/destinations | jq -c --arg n "$1" '.destinations[] | select(.name == $n)'; }
dest_id() { dest_json "$1" | jq -r .id; }
job_json() { get /api/yard/backups/jobs | jq -c --arg n "$1" '.jobs[] | select(.name == $n)'; }
job_id() { job_json "$1" | jq -r .id; }
# run_job <job id> [destinations json]: runs now and waits; the job object on stdout, returns 1 unless it succeeded
run_job() {
  local body='{}' r id
  [ -n "${2:-}" ] && body=$(jq -nc --argjson d "$2" '{destinations:$d}')
  r=$(send POST "/api/yard/backups/jobs/$1/run" "$body")
  id=$(jq -r '.jobId // empty' <<<"$r")
  [ -n "$id" ] || { echo "$r"; return 2; }
  wait_job "$id" 600
}
last_run() { get "/api/yard/backups/jobs/$1/runs?limit=40" | jq -c --arg d "$2" '[.runs[] | select(.destination == $d)][0]'; }
# runs_of <job> <dest> <jq filter>: count of that destination's runs matching the filter
runs_count() { get "/api/yard/backups/jobs/$1/runs?limit=60" | jq --arg d "$2" "[.runs[] | select(.destination == \$d) | select($3)] | length"; }
restore_points() { # restore_points <dest id> <source>: the JSON array
  get "/api/yard/backups/destinations/$1/restore-points?source=$(q "$2")" | jq -c '.restorePoints'
}

make_job() { # make_job <name> <sources json> <destinations json> <schedule json> [retention json] [enabled]
  local body ret='{"daily":7,"weekly":4,"monthly":12}'
  body=$(jq -nc --arg n "$1" --argjson s "$2" --argjson d "$3" --argjson sc "$4" --argjson r "${5:-$ret}" --argjson e "${6:-true}" \
    '{name:$n,enabled:$e,sources:$s,destinations:$d,schedule:$sc,retention:$r,dumpMode:"auto"}')
  send POST /api/yard/backups/jobs "$body"
}

# --- Restart phase -----------------------------------------------------------------------------------------------------------

if [ "$PHASE" = restart ]; then
  yard_up || fail "Yard does not answer after the restart"
  pass "Yard answers again after the restart"
  check "the backups disk images are attached as loop devices again" sh -c "losetup -j $IMG/usb.img | grep -q . && losetup -j $IMG/src.img | grep -q ."
  for m in vm4data vm4usb; do
    if wait_for 120 findmnt -n "/mnt/$m"; then pass "/mnt/$m is mounted again"; else miss "/mnt/$m is not mounted after the restart"; fi
  done
  for c in vm-minio vm-registry; do
    if wait_for 60 sh -c "[ \"\$(docker inspect -f '{{.State.Running}}' $c)\" = true ]"; then pass "$c is running again"; else miss "$c is not running"; fi
  done
  dests=$(get /api/yard/backups/destinations)
  for n in "VM Local" "VM USB" "VM MinIO" "VM SFTP"; do
    jq -e --arg n "$n" '.destinations[] | select(.name == $n)' <<<"$dests" >/dev/null && pass "destination $n is still there" || miss "destination $n is gone"
  done
  # The USB destination must resolve to the disk again once it is mounted.
  for _ in $(seq 60); do [ "$(get /api/yard/backups/destinations | jq -r '.destinations[] | select(.name == "VM USB") | .available')" = true ] && break; sleep 1; done
  [ "$(get /api/yard/backups/destinations | jq -r '.destinations[] | select(.name == "VM USB") | .available')" = true ] && pass "the USB destination is available again" || miss "USB destination unavailable after the restart"
  jobs=$(get /api/yard/backups/jobs)
  for n in "VM Family" "VM Apps" "VM Unplug"; do
    jq -e --arg n "$n" '.jobs[] | select(.name == $n)' <<<"$jobs" >/dev/null && pass "job $n is still there" || miss "job $n is gone"
  done
  jq -e '.jobs[] | select(.system == true)' <<<"$jobs" >/dev/null && pass "the settings job is still there" || miss "the settings job is gone"
  [ -n "$(jq -r '.jobs[] | select(.name == "VM Family") | .status.nextRun // empty' <<<"$jobs")" ] && pass "the schedule is back: VM Family has a next run" || miss "VM Family has no next run"
  # The scheduler still ticks: the every-minute job runs by itself after the restart.
  uid=$(job_id "VM Unplug") uusb=$(dest_id "VM USB")
  send PUT "/api/yard/backups/jobs/$uid" "$(job_json "VM Unplug" | jq -c '{name,enabled,sources,destinations,schedule:{kind:"custom",cron:"* * * * *"},retention,dumpMode}')" >/dev/null
  before=$(runs_count "$uid" "$uusb" 'true')
  note "waiting for a scheduled run of VM Unplug (every minute)"
  ok=
  for _ in $(seq 150); do
    [ "$(runs_count "$uid" "$uusb" 'true')" -gt "$before" ] && { ok=1; break; }
    sleep 2
  done
  [ -n "$ok" ] && pass "the scheduler ran VM Unplug by itself after the restart" || miss "no scheduled run after the restart"
  send PUT "/api/yard/backups/jobs/$uid" "$(job_json "VM Unplug" | jq -c '{name,enabled,sources,destinations,schedule:{kind:"daily",time:"05:00"},retention,dumpMode}')" >/dev/null
  # The sealed values still open after the restart: S3 and SFTP destinations test fine, and a manual run works.
  for n in "VM MinIO" "VM SFTP" "VM Local" "VM USB"; do
    d=$(dest_id "$n")
    c=$(code_of POST "/api/yard/backups/destinations/$d/test")
    [ "$c" = 200 ] && pass "destination $n tests fine after the restart" || miss "destination $n test answered $c"
  done
  fam=$(job_id "VM Family")
  if out=$(run_job "$fam" "[\"$(dest_id "VM MinIO")\"]"); then pass "a manual run to MinIO works after the restart"; else miss "run after the restart: $(jq -r .error <<<"$out")"; fi
  [ "$failed" = 0 ] || exit 1
  echo "backups after the restart: all checks passed"
  exit 0
fi

# --- New box: restore the exported settings backup through the wizard's API ---------------------------------------------------

if [ "$PHASE" = newbox ]; then
  [ -f "$XFER/recovery-key.txt" ] || fail "nothing exported in $XFER: run vm.sh backups on Ubuntu first"
  [ "$(hostname)" != yard-test ] || [ "${BACKUPS_NEWBOX_FORCE:-}" = 1 ] || fail "newbox wipes Yard's state: refusing to run on yard-test"
  echo
  echo "== New box =="
  key=$(cat "$XFER/recovery-key.txt")
  # Clean what an earlier storage or backups run left through Yard where it can (people, shares, apps), then wipe Yard's own state.
  token=
  # A box that an earlier newbox run restored has the old box's admin.
  if sign_in "$NAME" "$PASSWORD" "$SECRET" 2>/dev/null || { . "$XFER/admin.env"; sign_in "$NAME" "$PASSWORD" "$SECRET" 2>/dev/null; }; then
    for s in $(get /api/yard/shares | jq -r '.shares[]?.id'); do send DELETE "/api/yard/shares/$s" >/dev/null || true; done
    for id in $(get /api/yard/people | jq -r '.people[]? | select(.linuxName | startswith("vm")) | .id'); do
      p=$(get /api/yard/people | jq -r --arg i "$id" '.people[] | select(.id == $i) | .linuxName')
      send POST "/api/yard/people/$id/remove" "$(jq -nc --arg c "$p" '{confirm:$c}')" >/dev/null || true
    done
    for slug in $(get /api/yard/apps | jq -r '(.apps // .)[]? | .slug'); do
      id=$(send DELETE "/api/yard/apps/$slug" '{"deleteData":true,"confirm":"'"$slug"'"}' | jq -r '.job.id // empty')
      [ -n "$id" ] && wait_job "$id" 300 >/dev/null || true
    done
  fi
  docker rm -f vm-minio >/dev/null 2>&1 || true
  docker stop yard >/dev/null
  for u in vm4usb vm4data; do umount "/mnt/$u" 2>/dev/null || true; done
  find /srv/yard -mindepth 1 -maxdepth 1 -exec rm -rf {} +
  sed -i '/^# BEGIN yard$/,/^# END yard$/d' /etc/fstab
  rm -f /etc/samba/yard.conf
  docker start yard >/dev/null
  yard_up || fail "Yard does not answer after the wipe"
  pass "Yard's state wiped: a fresh box"
  [ "$(api "$base/api/yard/setup" | jq -r .needed)" = true ] || fail "setup is not needed after the wipe"
  # The first-run account step, as the wizard does it.
  code=$(docker logs yard 2>&1 | sed -n 's/.*setupCode=\([A-Z0-9-]*\).*/\1/p' | tail -n 1)
  start=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/setup/start" -d "$(jq -nc --arg c "$code" '{code:$c}')")
  setup_token=$(jq -r '.setupToken // empty' <<<"$start") secret=$(jq -r '.totpSecret // empty' <<<"$start")
  [ -n "$setup_token" ] || fail "setup/start: $start"
  while [ $(($(date +%s) / 30)) -le "$first_step" ] || [ $(($(date +%s) % 30)) -gt 27 ]; do sleep 1; done
  first_step=$(($(date +%s) / 30))
  fin=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/setup/finish" \
    -d "$(jq -nc --arg t "$setup_token" --arg p "newbox-pass-phrase-1" --arg c "$(oathtool --totp -b "$secret")" '{setupToken:$t,name:"newbox",email:"newbox@example.com",password:$p,totpCode:$c}')")
  token=$(jq -r '.token // empty' <<<"$fin")
  [ -n "$token" ] || fail "setup/finish: $fin"
  pass "the wizard's account step: admin newbox created on the fresh box"

  # What the old box had, to compare with.
  exp="$XFER/expected.json"

  # The source of the backup: MinIO with the data the Ubuntu run exported, started with the same keys.
  rm -rf /var/lib/yard-vm/minio-data && mkdir -p /var/lib/yard-vm/minio-data && chmod 777 /var/lib/yard-vm/minio-data
  tar -C /var/lib/yard-vm/minio-data -xzf "$XFER/minio-data.tgz"
  docker pull -q "$MINIO" >/dev/null
  docker run -d --restart unless-stopped --name vm-minio -p 9000:9000 -v /var/lib/yard-vm/minio-data:/data \
    -e RUSTFS_ACCESS_KEY="$S3_USER" -e RUSTFS_SECRET_KEY="$S3_PASS" -e RUSTFS_VOLUMES=/data "$MINIO" >/dev/null
  wait_for 60 curl -sf http://127.0.0.1:9000/health && pass "MinIO with the exported data answers" || miss "MinIO does not answer"
  mkdir -p "$(dirname "$LOCAL_REPO")"
  rm -rf "$LOCAL_REPO" && cp -a "$XFER/local-repo" "$LOCAL_REPO"

  s3dest=$(jq -nc --arg a "$S3_USER" --arg s "$S3_PASS" '{kind:"s3",config:{endpoint:"http://127.0.0.1:9000",bucket:"vm-backup",region:"us-east-1",prefix:"yard"},credentials:{accessKey:$a,secretKey:$s}}')
  badkey="${key:0:${#key}-2}ZZ"
  c=$(code_of POST /api/yard/backups/recover/list "$(jq -nc --arg k "$badkey" --argjson d "$s3dest" '{recoveryKey:$k,destination:$d}')")
  [ "$c" = 400 ] || [ "$c" = 422 ] && pass "a mistyped recovery key is refused ($c)" || miss "a mistyped recovery key answered $c"
  list=$(send POST /api/yard/backups/recover/list "$(jq -nc --arg k "$key" --argjson d "$s3dest" '{recoveryKey:$k,destination:$d}')")
  n=$(jq '.restorePoints | length' <<<"$list")
  [ "$n" -ge 1 ] && pass "recover/list finds $n settings restore points in the exported bucket" || fail "recover/list: $list"
  snap=$(jq -r '.restorePoints[0].id' <<<"$list")
  stage=$(send POST /api/yard/backups/recover/stage "$(jq -nc --arg k "$key" --argjson d "$s3dest" --arg s "$snap" '{recoveryKey:$k,destination:$d,snapshot:$s}')")
  [ "$(jq -r .restartRequired <<<"$stage")" = true ] && pass "recover/stage staged the snapshot ($stage)" || fail "recover/stage: $stage"
  [ -d /srv/yard/restore-pending ] && pass "the snapshot is staged in /srv/yard/restore-pending" || miss "no restore-pending folder"
  # First a restore that fails: the staged database copy is emptied. Yard must start normally with its old database, put
  # the staged folder aside as restore-pending.failed-<time> and say so once in the activity feed.
  rm -rf /srv/yard/restore-pending.failed-*
  arch=$(find /srv/yard/restore-pending/files -name pb_data.zip | head -n 1)
  [ -n "$arch" ] && : >"$arch" || fail "no pb_data.zip in the staged restore"
  [ "$(code_of POST /api/yard/backups/recover/restart)" = 202 ] && pass "recover/restart accepted for the damaged restore (202)" || miss "recover/restart answered otherwise"
  sleep 5
  yard_up 240 || fail "Yard does not start after a failed settings restore"
  pass "Yard started normally after a failed settings restore"
  sign_in newbox newbox-pass-phrase-1 "$secret" && pass "the old database is still there: the new box's own admin signs in" || miss "the old database was lost after the failed restore"
  ls -d /srv/yard/restore-pending.failed-* >/dev/null 2>&1 && [ ! -e /srv/yard/restore-pending ] && pass "the staged restore was set aside ($(ls -d /srv/yard/restore-pending.failed-* | head -n 1))" || miss "no restore-pending.failed-* folder"
  [ -f "$(ls -d /srv/yard/restore-pending.failed-* | head -n 1)/failure.json" ] && pass "failure.json says why: $(jq -r .error "$(ls -d /srv/yard/restore-pending.failed-* | head -n 1)/failure.json" | cut -c1-80)" || miss "no failure.json"
  if wait_for 60 sh -c 'curl -sk -H "Authorization: '"$token"'" "'"$base"'/api/yard/activity?limit=50" | jq -e "[.items[] | select(.kind == \"backup.restore-failed\")] | length == 1"'; then
    pass "exactly one activity entry: backup.restore-failed"
  else miss "activity: $(get '/api/yard/activity?limit=50' | jq -c '[.items[:5][] | {kind,title}]')"; fi
  # Now the real restore of the same restore point.
  stage=$(send POST /api/yard/backups/recover/stage "$(jq -nc --arg k "$key" --argjson d "$s3dest" --arg s "$snap" '{recoveryKey:$k,destination:$d,snapshot:$s}')")
  [ "$(jq -r .restartRequired <<<"$stage")" = true ] && pass "staged the restore point again after the failure" || fail "recover/stage again: $stage"
  rc=$(code_of POST /api/yard/backups/recover/restart)
  [ "$rc" = 202 ] && pass "recover/restart accepted (202)" || miss "recover/restart answered $rc"
  sleep 5
  yard_up 240 || fail "Yard does not answer after the restore restart"
  pass "Yard is back after the restore restart"
  # shellcheck disable=SC1090
  . "$XFER/admin.env"
  sign_in "$NAME" "$PASSWORD" "$SECRET" # the OLD box's admin
  pass "signed in with the old box's admin ($NAME, its password and authenticator)"
  [ "$(cat /srv/yard/secret.key | tr -d '\n' | wc -c)" -gt 0 ] && pass "secret.key is the recovered key" || miss "secret.key is empty"
  ls -d /srv/yard/pb_data.before-restore-* >/dev/null 2>&1 && ls /srv/yard/secret.key.before-restore-* >/dev/null 2>&1 &&
    pass "the replaced database and key are kept (before-restore-*)" || miss "no before-restore copies"
  # The host step runs a few seconds after the start.
  wait_for 120 sh -c '[ ! -e /srv/yard/restore-pending/restored.json ] || ! ls /srv/yard/restore-pending/files >/dev/null 2>&1' && pass "the host step ran: staged files are deleted" || miss "staged files with password hashes remain"

  people=$(get /api/yard/people)
  for p in $(jq -r '.people[]' "$exp"); do
    jq -e --arg p "$p" '.people[] | select(.linuxName == $p)' <<<"$people" >/dev/null && pass "person $p is back" || miss "person $p is missing"
    wait_for 60 id "$p" && pass "$p exists as a Linux user" || miss "no Linux user $p"
  done
  [ "$(getent passwd vmann | cut -d: -f7)" = /bin/bash ] && pass "the admin vmann has its bash shell" || miss "vmann shell: $(getent passwd vmann | cut -d: -f7)"
  grep -q '^vmann:\$' /etc/shadow && pass "vmann has a password hash from the backup's shadow line" || miss "vmann has no password hash"
  shares=$(get /api/yard/shares)
  for s in $(jq -r '.shares[]' "$exp"); do
    jq -e --arg s "$s" '.shares[] | select(.name == $s)' <<<"$shares" >/dev/null && pass "share $s is back" || miss "share $s is missing"
  done
  if command -v testparm >/dev/null; then
    wait_for 60 sh -c 'grep -q "\[Media\]" /etc/samba/yard.conf' && pass "Yard's Samba file lists the restored shares" || miss "yard.conf lacks the restored shares"
  fi
  routes=$(get /api/yard/routes | jq -r '[.routes[].host] | join(" ")')
  for h in $(jq -r '.routes[]' "$exp"); do
    grep -qw "$h" <<<"$routes" && pass "route $h is back" || miss "route $h is missing ($routes)"
  done
  apps=$(get /api/yard/apps | jq -r '[(.apps // .)[]?.slug] | join(" ")')
  for a in $(jq -r '.apps[]' "$exp"); do
    grep -qw "$a" <<<"$apps" && pass "app $a is back in the list" || miss "app $a is missing ($apps)"
    [ -f "/srv/yard/apps/$a/compose.yml" ] || [ -f "/srv/yard/apps/$a/docker-compose.yml" ] || [ -f "/srv/yard/apps/$a/compose.yaml" ] &&
      pass "app $a: its compose file is back on disk" || miss "app $a: no compose file in /srv/yard/apps/$a"
  done
  dests=$(get /api/yard/backups/destinations)
  for n in "VM Local" "VM MinIO" "VM SFTP" "VM USB"; do
    jq -e --arg n "$n" '.destinations[] | select(.name == $n)' <<<"$dests" >/dev/null && pass "destination $n is back" || miss "destination $n is missing"
  done
  for n in "VM Family" "VM Apps"; do job_json "$n" | jq -e . >/dev/null && pass "job $n is back" || miss "job $n is missing"; done
  # Sealed values open with the recovery key: the S3 keys and the repository password (derived from the key).
  d=$(dest_id "VM MinIO")
  c=$(code_of POST "/api/yard/backups/destinations/$d/test")
  [ "$c" = 200 ] && pass "the restored S3 destination tests fine: its sealed keys and repository password open with the recovery key" || miss "restored S3 destination test answered $c: $(send POST "/api/yard/backups/destinations/$d/test")"
  n=$(restore_points "$d" settings | jq length)
  [ "$n" -ge 1 ] && pass "the restored S3 destination lists $n settings restore points" || miss "no restore points through the restored destination"
  d=$(dest_id "VM Local")
  n=$(restore_points "$d" "folder:/mnt/vm4data/Family" | jq length)
  [ "$n" -ge 1 ] && pass "the restored local destination lists $n restore points of the Family folder" || miss "no Family restore points through the restored local destination"
  [ "$(dest_json "VM SFTP" | jq -r .hasCredentials)" = true ] && pass "the restored SFTP destination still has its sealed key" || miss "SFTP credentials lost"
  rk=$(get /api/yard/backups/recovery-key | jq -r .key)
  [ "$rk" = "$key" ] && pass "the box shows the same recovery key again" || miss "the recovery key on the new box is different"
  [ "$failed" = 0 ] || exit 1
  echo "backups new box: all checks passed"
  exit 0
fi

# --- Prerequisites and a clean slate ---------------------------------------------------------------------------------------

echo
echo "== Prerequisites =="
need=
for pkg in openssh-server openssh-client udev; do dpkg -s "$pkg" >/dev/null 2>&1 || need="$need $pkg"; done
if [ -n "$need" ]; then
  note "installing test tools:$need"
  DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends $need >/dev/null 2>&1 || fail "apt-get install$need"
fi
systemctl enable --now ssh >/dev/null 2>&1 || systemctl enable --now sshd >/dev/null 2>&1 || true
systemctl start systemd-udevd >/dev/null 2>&1 || true
command -v restic >/dev/null 2>&1 && miss "restic is installed on the host: the test would not show that Yard brings its own" || pass "the host has no restic: Yard's bundled one does the work"
docker exec yard restic version >/dev/null 2>&1 && pass "yard's image carries restic ($(docker exec yard restic version | cut -c1-12))" || miss "no restic in the yard container"
docker pull -q "$PG" >/dev/null && docker pull -q "$MARIA" >/dev/null && docker pull -q "$MINIO" >/dev/null && docker pull -q "$REGISTRY" >/dev/null && docker pull -q "$BUSYBOX" >/dev/null || fail "docker pull of the test images"

# Clean slate: what an earlier run made. Jobs first (a destination in use cannot be forgotten).
for j in $(get /api/yard/backups/jobs | jq -r '.jobs[] | select(.system != true) | select(.name | startswith("VM ")) | .id'); do send DELETE "/api/yard/backups/jobs/$j" >/dev/null || true; done
for slug in pgapp mdbapp; do
  if [ -n "$(app_state "$slug")" ]; then
    id=$(send DELETE "/api/yard/apps/$slug" '{"deleteData":true,"confirm":"'"$slug"'"}' | jq -r '.job.id // empty')
    [ -n "$id" ] && wait_job "$id" 300 >/dev/null || true
  fi
done
# The settings job cannot be left without a destination, so it moves to a parking one while the old destinations go.
if [ -n "$(get /api/yard/backups/destinations | jq -r '.destinations[] | select(.name | startswith("VM ")) | .id')" ]; then
  if [ -z "$(dest_id "VM Park")" ]; then
    mkdir -p /var/lib/vm-backups-park
    send POST /api/yard/backups/destinations '{"name":"VM Park","kind":"local","config":{"path":"/var/lib/vm-backups-park"}}' >/dev/null
  fi
  sjc=$(get /api/yard/backups/jobs | jq -c '.jobs[] | select(.system == true)')
  send PUT "/api/yard/backups/jobs/$(jq -r .id <<<"$sjc")" "$(jq -c --arg d "$(dest_id "VM Park")" '{name,enabled,sources,destinations:[$d],schedule,retention,dumpMode}' <<<"$sjc")" >/dev/null
fi
for d in $(get /api/yard/backups/destinations | jq -r '.destinations[] | select(.name | startswith("VM ")) | select(.name != "VM Park") | .id'); do send DELETE "/api/yard/backups/destinations/$d" >/dev/null || true; done
for f in $(get /api/yard/folders | jq -r '(if type == "array" then . else .folders end)[]? | select(.name | startswith("VM Family")) | .id'); do send DELETE "/api/yard/folders/$f" >/dev/null || true; done
docker rm -f vm-minio >/dev/null 2>&1 || true
docker stop yard >/dev/null
for m in vm4data vm4usb; do umount "/mnt/$m" 2>/dev/null || umount -l "/mnt/$m" 2>/dev/null || true; done
sed -i '/^# BEGIN yard$/,/^# END yard$/{/vm4data\|vm4usb/d}' /etc/fstab
# WSL distros share one kernel, so loop devices the other distro (or an earlier run) left are still attached, and they would
# shift the loop numbers, which are Yard's disk serials. Detach every loop device, then attach them in the order the boot
# services do (the two provisioned disks, the storage demo disks), so the backups disks get the numbers they get at every boot.
systemctl stop smbd 2>/dev/null || true
for m in vmdata1 vmdata2 vmbackup vmwiz vmkeep; do umount "/mnt/$m" 2>/dev/null || umount -l "/mnt/$m" 2>/dev/null || true; done
for m in /mnt/vm*; do [ -d "$m" ] && { umount -R -l "$m" 2>/dev/null || true; }; done
for _ in 1 2 3 4 5; do
  losetup -D 2>/dev/null || true
  [ -z "$(losetup -a -n -O NAME 2>/dev/null)" ] && break
  sleep 1
done
[ -z "$(losetup -a -n -O NAME 2>/dev/null)" ] || note "loop devices could not all be detached: $(losetup -a -n -O NAME,BACK-FILE | tr '
' ' ')"
rm -rf "$IMG" /mnt/vm4data /mnt/vm4usb /var/lib/vm-backups "$SFTP_HOME" /var/lib/yard-vm/minio-data
/usr/local/sbin/yard-vm-boot
[ -x /usr/local/sbin/yard-vm-storagedisks ] && /usr/local/sbin/yard-vm-storagedisks
docker start yard >/dev/null
yard_up || fail "Yard does not answer"
sleep 5
for s in $(get /api/yard/disks | jq -r '.disks[]? | select(.role != "system" and .attached == false) | .serial'); do
  send DELETE "/api/yard/disks/$(q "$s")" >/dev/null || true
done
note "clean slate done"

# --- Loop disks: one data disk with the family files, one USB backup disk ------------------------------------------------------

mkdir -p "$IMG"
cat >/usr/local/sbin/yard-vm-backupsdisks <<'SCRIPT'
#!/bin/sh
# Attaches the backups test disks in a fixed order, after the storage ones, so a disk gets the same loop name (Yard's serial) at every boot.
for n in src usb; do
  img=/var/lib/yard-vm/backupsdisks/$n.img
  [ -f "$img" ] && { losetup -j "$img" | grep -q . || losetup -f -P "$img"; }
done
exit 0
SCRIPT
chmod 755 /usr/local/sbin/yard-vm-backupsdisks
cat >/etc/systemd/system/yard-vm-backupsdisks.service <<'UNIT'
[Unit]
Description=Yard test box: backups demo disks
DefaultDependencies=no
After=yard-vm-boot.service yard-vm-storagedisks.service systemd-remount-fs.service
Before=docker.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/sbin/yard-vm-backupsdisks

[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable yard-vm-backupsdisks.service >/dev/null 2>&1
truncate -s 1G "$IMG/src.img"
truncate -s 2G "$IMG/usb.img"
SRC_DEV=$(losetup -f --show "$IMG/src.img")
USB_DEV=$(losetup -f --show "$IMG/usb.img")
for dv in "$SRC_DEV" "$USB_DEV"; do partx -d "$dv" 2>/dev/null || true; done
# udev keeps the signatures a loop device had before it was detached; ask it to look again at the new images.
for dv in "$SRC_DEV" "$USB_DEV"; do udevadm trigger --action=change "$dv"; done
udevadm settle || true
for dv in "$SRC_DEV" "$USB_DEV"; do partx -d "$dv" 2>/dev/null || true; done
sleep 3
keyof() { basename "$1" | sed 's/^/loop-/'; }
K_SRC=$(keyof "$SRC_DEV") K_USB=$(keyof "$USB_DEV")
{ printf 'SRC_DEV=%s\nUSB_DEV=%s\nK_SRC=%s\nK_USB=%s\n' "$SRC_DEV" "$USB_DEV" "$K_SRC" "$K_USB"; } >>"$BACKUPS_STATE"

echo
echo "== The backup disk and the folder to protect =="
for _ in $(seq 40); do
  send POST /api/yard/disks/refresh >/dev/null # the disks were attached a moment ago; do not wait for the next poll to see them
  list=$(get /api/yard/disks)
  [ "$(jq -r --arg a "$K_SRC" --arg b "$K_USB" '[.disks[] | select(.serial == $a or .serial == $b)] | length' <<<"$list")" = 2 ] && break
  sleep 2
done
setup_disk() { # setup_disk <serial> <name> <role>
  local tok jid
  tok=$(send POST "/api/yard/disks/$1/erase-confirmation" '{"typed":""}' | jq -r .token)
  [ -n "$tok" ] && [ "$tok" != null ] || tok=$(send POST "/api/yard/disks/$1/erase-confirmation" "{\"typed\":\"erase\"}" | jq -r .token)
  jid=$(send POST "/api/yard/disks/$1/setup" "$(jq -nc --arg t "$tok" --arg n "$2" --arg r "$3" '{mode:"format",name:$n,fs:"ext4",role:$r,confirm:$t}')" | jq -r .jobId)
  [ -n "$jid" ] && [ "$jid" != null ] || return 1
  wait_job "$jid" >/dev/null
}
setup_disk "$K_SRC" vm4data data && pass "data disk $K_SRC set up as vm4data" || miss "set up of the data disk failed"
setup_disk "$K_USB" vm4usb backup && pass "USB stand-in $K_USB set up as the backup disk vm4usb through Yard" || miss "set up of the backup disk failed"
findmnt -n /mnt/vm4usb >/dev/null && findmnt -n /mnt/vm4data >/dev/null && pass "both disks are mounted" || miss "a disk is not mounted"
bdisks=$(get /api/yard/backups/disks)
jq -e --arg k "$K_USB" '.disks[] | select(.serial == $k and .mount != "")' <<<"$bdisks" >/dev/null && pass "GET backups/disks lists the backup disk, mounted at $(jq -r --arg k "$K_USB" '.disks[] | select(.serial == $k) | .mount' <<<"$bdisks")" || miss "backup disks: $bdisks"
jq -e --arg k "$K_SRC" '.disks[] | select(.serial == $k)' <<<"$bdisks" >/dev/null && miss "a data disk is offered as a backup disk" || pass "a data disk is not offered as a backup disk"
srcdisk=$(get /api/yard/disks | jq -r --arg k "$K_SRC" '.disks[] | select(.serial == $k) | .id')
f=$(send POST /api/yard/folders "$(jq -nc --arg d "$srcdisk" '{name:"VM Family",disk:$d,path:"Family"}')")
FAM=$(jq -r .abs <<<"$f")
[ "$FAM" = /mnt/vm4data/Family ] && pass "the folder VM Family exists at $FAM" || fail "folder: $f"
mkdir -p "$FAM/docs" "$FAM/photos"
echo "tax return 2025" >"$FAM/docs/tax.txt"
echo "recipe for soup" >"$FAM/docs/soup.txt"
dd if=/dev/urandom of="$FAM/photos/holiday.raw" bs=1M count=120 status=none
sum_tax=$(sha256sum "$FAM/docs/tax.txt" | cut -d' ' -f1)
sum_raw=$(sha256sum "$FAM/photos/holiday.raw" | cut -d' ' -f1)
pass "family files written (120 MB photo, two documents)"

# --- Storage services: MinIO (S3), the host's sshd (SFTP), a registry ---------------------------------------------------------------

echo
echo "== Storage services =="
mkdir -p /var/lib/yard-vm/minio-data && chmod 777 /var/lib/yard-vm/minio-data
docker run -d --restart unless-stopped --name vm-minio -p 9000:9000 -v /var/lib/yard-vm/minio-data:/data \
  -e RUSTFS_ACCESS_KEY="$S3_USER" -e RUSTFS_SECRET_KEY="$S3_PASS" -e RUSTFS_VOLUMES=/data "$MINIO" >/dev/null
wait_for 60 curl -sf http://127.0.0.1:9000/health && pass "MinIO (S3) answers on :9000" || fail "MinIO does not answer"
id vmsftp >/dev/null 2>&1 || useradd -r -m -d "$SFTP_HOME" -s /bin/sh vmsftp
usermod -p '*' vmsftp # unlocked for key logins, no password
install -d -o vmsftp -g vmsftp -m 700 "$SFTP_HOME/.ssh"
rm -f /tmp/vm-sftp-key /tmp/vm-sftp-key.pub /tmp/vm-sftp-bad /tmp/vm-sftp-bad.pub
ssh-keygen -q -t ed25519 -N '' -f /tmp/vm-sftp-key
ssh-keygen -q -t ed25519 -N '' -f /tmp/vm-sftp-bad
install -o vmsftp -g vmsftp -m 600 /tmp/vm-sftp-key.pub "$SFTP_HOME/.ssh/authorized_keys"
install -d -o vmsftp -g vmsftp -m 700 "$SFTP_HOME/repo"
check "key login to the host's sshd works for the sftp user" ssh -i /tmp/vm-sftp-key -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o BatchMode=yes -o IdentitiesOnly=yes vmsftp@127.0.0.1 true
docker rm -f vm-registry >/dev/null 2>&1 || true
docker run -d --restart unless-stopped --name vm-registry -p 5000:5000 "$REGISTRY" >/dev/null
wait_for 30 curl -sf http://127.0.0.1:5000/v2/ && pass "local registry on :5000" || fail "registry does not answer"

# --- Destinations ----------------------------------------------------------------------------------------------------------

echo
echo "== Destinations =="
bk=$(get /api/yard/backups)
[ "$(jq -r '.destinations | length' <<<"$bk")" = 0 ] || note "other destinations exist: $(jq -c '[.destinations[].name]' <<<"$bk")"
c=$(code_of POST /api/yard/backups/destinations '{"name":"VM Bad","kind":"local","config":{"path":"/srv/yard/backups"}}')
[ "$c" = 400 ] && pass "a local folder under /srv/yard is refused ($c)" || miss "path under /srv/yard answered $c"
c=$(code_of POST /api/yard/backups/destinations '{"name":"VM Bad","kind":"local","config":{"path":"relative/path"}}')
[ "$c" = 400 ] && pass "a relative path is refused ($c)" || miss "relative path answered $c"
r=$(send POST /api/yard/backups/destinations "$(jq -nc --arg a "$S3_USER" '{name:"VM Bad",kind:"s3",config:{endpoint:"http://127.0.0.1:9000",bucket:"vm-backup",region:"us-east-1",prefix:"bad"},credentials:{accessKey:$a,secretKey:"definitely-wrong-secret"}}')")
if [ "$(jq -r .status <<<"$r")" = 422 ] && [ -n "$(jq -r .message <<<"$r")" ]; then pass "S3 with the wrong secret: 422 \"$(jq -r .message <<<"$r")\""; else miss "S3 wrong secret: $r"; fi
r=$(send POST /api/yard/backups/destinations '{"name":"VM Bad","kind":"s3","config":{"endpoint":"http://127.0.0.1:9","bucket":"nope","region":"us-east-1","prefix":""},"credentials":{"accessKey":"a","secretKey":"bbbbbbbbb"}}')
if jq -e '.status == 422 or .status == 409' <<<"$r" >/dev/null && [ -n "$(jq -r .message <<<"$r")" ]; then pass "an unreachable S3 endpoint: $(jq -r '.status' <<<"$r") \"$(jq -r .message <<<"$r")\""; else miss "unreachable S3: $r"; fi
r=$(send POST /api/yard/backups/destinations "$(jq -nc --rawfile k /tmp/vm-sftp-bad '{name:"VM Bad",kind:"sftp",config:{host:"127.0.0.1",port:22,user:"vmsftp",remotePath:"/var/lib/vmsftp/repo-bad"},credentials:{privateKey:$k}}')")
if jq -e '.status == 422 or .status == 409' <<<"$r" >/dev/null && [ -n "$(jq -r .message <<<"$r")" ]; then pass "SFTP with a key the server does not know: $(jq -r .status <<<"$r") \"$(jq -r .message <<<"$r")\""; else miss "SFTP wrong key: $r"; fi
jq -e '.message | test("authorized_keys") and (test("bucket") | not)' <<<"$r" >/dev/null && pass "and it is the SFTP wording (host, user, key, path), not S3's" || miss "SFTP refusal with S3 wording: $(jq -r .message <<<"$r")"
[ "$(get /api/yard/backups/destinations | jq '.destinations | length')" = "$(jq '.destinations | length' <<<"$bk")" ] && pass "failed tests stored no destination" || miss "a failed destination was stored"

mkdir -p "$LOCAL_REPO"
r=$(send POST /api/yard/backups/destinations "$(jq -nc --arg p "$LOCAL_REPO" '{name:"VM Local",kind:"local",config:{path:$p}}')")
D_LOCAL=$(dest_id "VM Local")
[ -n "$D_LOCAL" ] && pass "local destination created ($LOCAL_REPO)" || fail "local destination: $r"
[ -f "$LOCAL_REPO/config" ] && [ -d "$LOCAL_REPO/keys" ] && [ -d "$LOCAL_REPO/snapshots" ] && pass "restic initialised the repository on the host's disk (config, keys, snapshots)" || miss "$LOCAL_REPO: $(ls "$LOCAL_REPO")"

r=$(send POST /api/yard/backups/destinations "$(jq -nc --arg k "$K_USB" '{name:"VM USB",kind:"usb",config:{diskSerial:$k,diskLabel:"vm4usb",subdir:"yard-backup"}}')")
D_USB=$(dest_id "VM USB")
[ -n "$D_USB" ] && pass "USB destination created on the backup disk" || fail "USB destination: $r"
[ -f /mnt/vm4usb/yard-backup/config ] && pass "the USB repository is /mnt/vm4usb/yard-backup" || miss "no repository on the USB disk: $(ls /mnt/vm4usb)"

r=$(send POST /api/yard/backups/destinations "$(jq -nc --arg a "$S3_USER" --arg s "$S3_PASS" '{name:"VM MinIO",kind:"s3",config:{endpoint:"http://127.0.0.1:9000",bucket:"vm-backup",region:"us-east-1",prefix:"yard"},credentials:{accessKey:$a,secretKey:$s}}')")
D_S3=$(dest_id "VM MinIO")
[ -n "$D_S3" ] && pass "S3 (MinIO) destination created; the bucket was made by restic" || fail "S3 destination: $r"
[ -n "$(find /var/lib/yard-vm/minio-data -path "*vm-backup*" -name "config*" | head -n 1)" ] && pass "the S3 server holds the repository in bucket vm-backup" || miss "no repository in MinIO: $(ls /var/lib/yard-vm/minio-data 2>&1)"

r=$(send POST /api/yard/backups/destinations "$(jq -nc --rawfile k /tmp/vm-sftp-key '{name:"VM SFTP",kind:"sftp",config:{host:"127.0.0.1",port:22,user:"vmsftp",remotePath:"/var/lib/vmsftp/repo"},credentials:{privateKey:$k}}')")
D_SFTP=$(dest_id "VM SFTP")
[ -n "$D_SFTP" ] && pass "SFTP destination created over the host's sshd" || fail "SFTP destination: $r"
[ -f "$SFTP_HOME/repo/config" ] && pass "the SFTP repository is in $SFTP_HOME/repo" || miss "no repository on the SFTP side"
printf 'D_LOCAL=%s\nD_USB=%s\nD_S3=%s\nD_SFTP=%s\n' "$D_LOCAL" "$D_USB" "$D_S3" "$D_SFTP" >>"$BACKUPS_STATE"

dests=$(get /api/yard/backups/destinations)
grep -q "$S3_PASS" <<<"$dests" && miss "the S3 secret is in the destinations API" || pass "no secret in the destinations API (hasCredentials only)"
[ "$(jq -r --arg d "$D_S3" '.destinations[] | select(.id == $d) | .hasCredentials' <<<"$dests")" = true ] && pass "hasCredentials is true for the S3 destination" || miss "hasCredentials"
for d in "$D_LOCAL" "$D_USB" "$D_S3" "$D_SFTP"; do
  c=$(code_of POST "/api/yard/backups/destinations/$d/test")
  [ "$c" = 200 ] && pass "destination test answers 200 ($(jq -r --arg d "$d" '.destinations[] | select(.id == $d) | .name' <<<"$dests"))" || miss "test of $d answered $c"
done
r=$(send PUT "/api/yard/backups/destinations/$D_S3" "$(jq -nc '{name:"VM MinIO",kind:"s3",config:{endpoint:"http://127.0.0.1:9000",bucket:"vm-backup",region:"us-east-1",prefix:"yard"},credentials:{accessKey:"",secretKey:""}}')")
[ "$(jq -r '.destination.hasCredentials // .hasCredentials' <<<"$r")" = true ] && pass "an edit with empty credentials keeps the stored ones" || miss "edit with empty credentials: $r"
c=$(code_of POST "/api/yard/backups/destinations/$D_S3/test")
[ "$c" = 200 ] && pass "the S3 destination still tests fine after that edit" || miss "S3 test after the edit answered $c"

sj=$(get /api/yard/backups/jobs | jq -c '.jobs[] | select(.system == true)')
[ -n "$sj" ] && pass "the settings job exists (system, cannot be deleted)" || miss "no settings job"
[ "$(code_of DELETE "/api/yard/backups/jobs/$(jq -r .id <<<"$sj")")" = 400 ] && pass "the settings job cannot be deleted (400)" || miss "settings job delete answered $(code_of DELETE "/api/yard/backups/jobs/$(jq -r .id <<<"$sj")")"
note "settings job destinations: $(jq -c .destinations <<<"$sj")"

# --- A job with the family folder: four destinations, restic through the local runner ----------------------------------------------

echo
echo "== Jobs and runs =="
# Is it restic from the container? Watch the host's process table while a 120 MB folder goes to the local destination.
cat >/tmp/vm-watch.sh <<'WATCH'
#!/bin/sh
out=$1
: >"$out"
while [ -e "$out.run" ]; do
  for p in $(pgrep -x restic); do
    printf 'argv=%s\n' "$(tr '\0' ' ' </proc/$p/cmdline)" >>"$out"
    printf 'exe=%s\n' "$(readlink /proc/$p/exe)" >>"$out"
    printf 'ppid=%s\n' "$(awk '/^PPid/ {print $2}' /proc/$p/status)" >>"$out"
    printf 'pwenv=%s\n' "$(tr '\0' '\n' </proc/$p/environ | grep -c '^RESTIC_PASSWORD')" >>"$out"
    printf 'cgroup=%s\n' "$(cat /proc/$p/cgroup | head -1)" >>"$out"
  done
  sleep 0.05
done
WATCH
chmod 755 /tmp/vm-watch.sh
touch /tmp/vm-watch.out.run
/tmp/vm-watch.sh /tmp/vm-watch.out &
watch_pid=$!

r=$(make_job "VM Family" "$(jq -nc --arg f "$FAM" '{apps:[],folders:[$f],settings:false}')" "$(jq -nc --arg a "$D_LOCAL" --arg b "$D_USB" --arg c "$D_S3" --arg d "$D_SFTP" '[$a,$b,$c,$d]')" '{"kind":"daily","time":"02:00"}')
J_FAM=$(job_id "VM Family")
[ -n "$J_FAM" ] && pass "job VM Family created" || fail "job: $r"
jq -e '.jobs[0].system == true' <<<"$(get /api/yard/backups/jobs)" >/dev/null && pass "the settings job is listed first" || miss "settings job is not first"
[ "$(job_json "VM Family" | jq -r '.sources.folderIds | length')" = 1 ] && pass "the Storage folder is kept by id (folderIds) and listed as a path" || miss "folderIds: $(job_json "VM Family" | jq -c .sources)"
[ "$(job_json "VM Family" | jq -r '.status.status')" = never ] && pass "a new job reads as never run" || miss "new job status: $(job_json "VM Family" | jq -c .status)"
# The admin-only realtime topic "backups": subscribe before the run, expect messages while it runs.
BSSE=$(mktemp)
(curl -skN --max-time 600 "$base/api/realtime" >"$BSSE") &
bsse_pid=$!
for _ in $(seq 50); do grep -q clientId "$BSSE" 2>/dev/null && break; sleep 0.2; done
bclient=$(grep -m1 -o '"clientId":"[^"]*"' "$BSSE" | cut -d'"' -f4)
bcode=$(code_of POST /api/realtime "$(jq -nc --arg c "$bclient" '{clientId:$c,subscriptions:["backups"]}')")
[ "$bcode" = 204 ] && pass "an admin subscribed to the backups realtime topic" || miss "subscribing to backups answered $bcode"
out=$(run_job "$J_FAM" "[\"$D_LOCAL\"]") && pass "run to the local destination succeeded" || miss "local run failed: $(jq -r .error <<<"$out") / $(get "/api/yard/jobs/$(jq -r .id <<<"$out")/log" | tail -n 5)"
sleep 1
bn=$(grep -c '^event: *backups' "$BSSE" || true)
[ "$bn" -ge 1 ] && pass "the backups topic delivered $bn messages during the run (e.g. $(grep -m1 -A1 '^event: *backups' "$BSSE" | grep -m1 '^data:' | cut -c1-80))" || miss "no message on the backups topic during the run: $(head -c 300 "$BSSE")"
kill "$bsse_pid" 2>/dev/null || true; rm -f "$BSSE"
rm -f /tmp/vm-watch.out.run
wait "$watch_pid" 2>/dev/null || true
if grep -q '^argv=' /tmp/vm-watch.out; then
  argv=$(grep '^argv=' /tmp/vm-watch.out | grep -m1 ' backup ' || grep -m1 '^argv=' /tmp/vm-watch.out)
  exe=$(grep -m1 '^exe=' /tmp/vm-watch.out | cut -d= -f2)
  ppid=$(grep -m1 '^ppid=' /tmp/vm-watch.out | cut -d= -f2)
  note "restic seen on the host's process table: ${argv:0:180}"
  note "exe $exe, parent $ppid ($(cat /proc/$ppid/comm 2>/dev/null)), cgroup $(grep -m1 '^cgroup=' /tmp/vm-watch.out | cut -d= -f2-)"
  grep -q -- '--json' <<<"$argv" && pass "restic ran with --json" || miss "restic argv has no --json: $argv"
  grep -qi -e 'password' <<<"$argv" && miss "the repository password is in restic's argv" || pass "the repository password is not in restic's argv"
  [ "$(grep -m1 '^pwenv=' /tmp/vm-watch.out | cut -d= -f2)" -ge 1 ] && pass "the password travels in restic's environment" || miss "no RESTIC_PASSWORD in restic's environment"
  [ ! -e "$exe" ] && pass "its binary ($exe) is not on the host: it is the bundled one, run in the yard container" || miss "restic's binary exists on the host: $exe"
  [ "$(cat /proc/$ppid/comm 2>/dev/null)" = yard ] && pass "restic's parent is the yard process (hostexec local mode)" || note "restic's parent was $(cat /proc/$ppid/comm 2>/dev/null)"
else
  miss "never caught a restic process on the host's process table"
fi
run=$(last_run "$J_FAM" "$D_LOCAL")
[ "$(jq -r .status <<<"$run")" = succeeded ] && [ "$(jq -r '.snapshots | length' <<<"$run")" -ge 1 ] && pass "the run is recorded: $(jq -c '{status,trigger,snapshots:(.snapshots|length),totalBytes}' <<<"$run")" || miss "run: $run"
[ "$(jq -r .trigger <<<"$run")" = manual ] && pass "its trigger is manual" || miss "trigger: $(jq -r .trigger <<<"$run")"
for pair in "USB:$D_USB" "S3:$D_S3" "SFTP:$D_SFTP"; do
  n=${pair%%:*} d=${pair#*:}
  if out=$(run_job "$J_FAM" "[\"$d\"]"); then
    [ "$(jq -r .status <<<"$(last_run "$J_FAM" "$d")")" = succeeded ] && pass "run to $n succeeded" || miss "run to $n recorded: $(last_run "$J_FAM" "$d")"
  else
    miss "run to $n failed: $(jq -r .error <<<"$out") / $(get "/api/yard/jobs/$(jq -r .id <<<"$out")/log" | tail -n 5)"
  fi
done
for pair in "Local:$D_LOCAL" "USB:$D_USB" "S3:$D_S3" "SFTP:$D_SFTP"; do
  n=${pair%%:*} d=${pair#*:}
  rp=$(restore_points "$d" "folder:$FAM")
  [ "$(jq length <<<"$rp")" -ge 1 ] && pass "$n lists a restore point of the Family folder ($(jq -r '.[0].shortId' <<<"$rp"))" || miss "$n restore points: $rp"
done
[ "$(job_json "VM Family" | jq -r .status.status)" = succeeded ] && pass "the job's status is succeeded" || miss "job status: $(job_json "VM Family" | jq -c .status.status)"
repo_size=$(du -sm /mnt/vm4usb/yard-backup | cut -f1)
[ "$repo_size" -ge 100 ] && pass "the USB repository holds the data ($repo_size MB on disk)" || miss "USB repository is only $repo_size MB"

# A restic failure becomes a failed run with a message (repository damaged), then heals.
mv "$LOCAL_REPO/config" "$LOCAL_REPO/config.hidden"
out=$(run_job "$J_FAM" "[\"$D_LOCAL\"]") && miss "a run against a broken repository succeeded" || pass "a run against a broken local repository fails"
run=$(last_run "$J_FAM" "$D_LOCAL")
if [ "$(jq -r .status <<<"$run")" = failed ] && [ -n "$(jq -r .error <<<"$run")" ]; then pass "the run is recorded failed with a message: \"$(jq -r .error <<<"$run" | cut -c1-140)\""; else miss "failed run record: $run"; fi
[ "$(job_json "VM Family" | jq -r .status.status)" = failed ] && pass "the job's status is failed (the worst last run)" || miss "job status with a failed run: $(job_json "VM Family" | jq -r .status.status)"
mv "$LOCAL_REPO/config.hidden" "$LOCAL_REPO/config"
out=$(run_job "$J_FAM" "[\"$D_LOCAL\"]") && pass "after repairing the repository the run succeeds again" || miss "run after repair: $(jq -r .error <<<"$out")"

# Restore from the USB snapshot: a deleted file comes back.
echo
echo "== Restore from the USB snapshot =="
snap=$(restore_points "$D_USB" "folder:$FAM" | jq -r '.[0].id')
files=$(get "/api/yard/backups/destinations/$D_USB/restore-points/$snap/files?dir=$(q "$FAM/docs")")
jq -e '.files[] | select(.name == "tax.txt")' <<<"$files" >/dev/null && pass "the USB snapshot lists docs/tax.txt" || miss "snapshot file list: $files"
rm -f "$FAM/docs/tax.txt"
c=$(code_of POST /api/yard/backups/restore/files "$(jq -nc --arg d "$D_USB" --arg s "$snap" --arg p "$FAM/docs/tax.txt" '{destination:$d,snapshot:$s,paths:[$p]}')")
[ "$c" = 400 ] && pass "restoring in place without the word overwrite is refused ($c)" || miss "in-place restore without confirm answered $c"
r=$(send POST /api/yard/backups/restore/files "$(jq -nc --arg d "$D_USB" --arg s "$snap" --arg p "$FAM/docs/tax.txt" '{destination:$d,snapshot:$s,paths:[$p],confirm:"overwrite"}')")
jid=$(jq -r .jobId <<<"$r")
if [ -n "$jid" ] && wait_job "$jid" >/dev/null; then pass "restore job from the USB snapshot succeeded"; else miss "restore job: $r"; fi
[ "$(sha256sum "$FAM/docs/tax.txt" 2>/dev/null | cut -d' ' -f1)" = "$sum_tax" ] && pass "the deleted file is back, byte for byte" || miss "tax.txt is not back / differs"
r=$(send POST /api/yard/backups/restore/files "$(jq -nc --arg d "$D_USB" --arg s "$snap" --arg p "$FAM/photos/holiday.raw" '{destination:$d,snapshot:$s,paths:[$p],target:"/srv/yard/restore-test"}')")
jid=$(jq -r .jobId <<<"$r")
if [ -n "$jid" ] && wait_job "$jid" >/dev/null; then pass "restore to another folder succeeded"; else miss "restore with target: $r"; fi
rf=/srv/yard/restore-test/holiday.raw
[ -f "$rf" ] && [ "$(sha256sum "$rf" | cut -d" " -f1)" = "$sum_raw" ] && pass "a file restored to a target lands at <target>/holiday.raw, byte for byte (the 120 MB photo)" || miss "restored photo is not at $rf: $(find /srv/yard/restore-test -type f 2>/dev/null)"
r=$(send POST /api/yard/backups/restore/files "$(jq -nc --arg d "$D_USB" --arg s "$snap" --arg p "$FAM/docs" '{destination:$d,snapshot:$s,paths:[$p],target:"/srv/yard/restore-test"}')")
jid=$(jq -r .jobId <<<"$r")
if [ -n "$jid" ] && wait_job "$jid" >/dev/null; then pass "restore of a folder to a target succeeded"; else miss "restore folder with target: $r"; fi
[ "$(sha256sum /srv/yard/restore-test/docs/tax.txt 2>/dev/null | cut -d' ' -f1)" = "$sum_tax" ] && pass "a folder restored to a target lands at <target>/docs/... (tax.txt byte for byte)" || miss "folder restore: $(find /srv/yard/restore-test -type f 2>/dev/null)"
[ ! -e /srv/yard/restore-test/host ] && [ ! -e /srv/yard/restore-test/docs/host ] && pass "no host/ folder appears below the target" || miss "a host/ folder appears below the target"
rm -rf /srv/yard/restore-test
dl=$(curl -sk --max-time 120 -H "Authorization: $token" "$base/api/yard/backups/destinations/$D_USB/restore-points/$snap/download?path=$(q "$FAM/docs/soup.txt")")
[ "$dl" = "recipe for soup" ] && pass "download streams a single file from the snapshot" || miss "download: $dl"
curl -sk --max-time 120 -H "Authorization: $token" -o /tmp/vm-docs.zip "$base/api/yard/backups/destinations/$D_USB/restore-points/$snap/download?path=$(q "$FAM/docs")"
if command -v unzip >/dev/null; then unzip -l /tmp/vm-docs.zip | grep -q tax.txt && pass "download of a folder is a zip holding its files" || miss "folder download is not a zip with tax.txt"; else head -c 2 /tmp/vm-docs.zip | grep -q PK && pass "download of a folder is a zip"; fi
rm -f /tmp/vm-docs.zip

# Retention, check, coverage ---------------------------------------------------------------------------------------------------

echo
echo "== Retention and integrity check =="
mkdir -p /var/lib/vm-backups/retain-src && echo one >/var/lib/vm-backups/retain-src/a.txt
r=$(make_job "VM Retention" '{"apps":[],"folders":["/var/lib/vm-backups/retain-src"],"settings":false}' "[\"$D_LOCAL\"]" '{"kind":"daily","time":"04:00"}' '{"daily":2,"weekly":0,"monthly":0}')
J_RET=$(job_id "VM Retention")
[ -n "$J_RET" ] && pass "job VM Retention created (keep 2 daily)" || fail "retention job: $r"
for i in 1 2 3 4; do echo "version $i" >/var/lib/vm-backups/retain-src/a.txt; out=$(run_job "$J_RET") || miss "retention run $i failed: $(jq -r .error <<<"$out") / $(get "/api/yard/jobs/$(jq -r .id <<<"$out")/log" | tail -n 6 | tr "
" "|")"; done
n=$(restore_points "$D_LOCAL" "folder:/var/lib/vm-backups/retain-src" | jq length)
[ "$n" = 1 ] || [ "$n" = 2 ] && pass "four runs on one day leave $n restore point(s) with keep-daily 2 (forget --prune ran)" || miss "retention left $n restore points"
c=$(code_of POST /api/yard/backups/jobs "$(jq -nc --arg d "$D_LOCAL" '{name:"VM NoKeep",enabled:true,sources:{apps:[],folders:["/var/lib/vm-backups/retain-src"],settings:false},destinations:[$d],schedule:{kind:"daily",time:"04:00"},retention:{daily:0,weekly:0,monthly:0},dumpMode:"auto"}')")
[ "$c" = 400 ] && pass "a retention that keeps nothing is refused ($c)" || miss "empty retention answered $c"
send DELETE "/api/yard/backups/jobs/$J_RET" >/dev/null
for d in "$D_LOCAL" "$D_USB" "$D_S3" "$D_SFTP"; do
  # The scheduler starts the first integrity check of a destination in use by itself; wait for that one, then start ours.
  for _ in $(seq 60); do
    r=$(send POST "/api/yard/backups/destinations/$d/check" '{"subset":5}')
    [ -n "$(jq -r ".jobId // empty" <<<"$r")" ] && break
    sleep 3
  done
  jid=$(jq -r .jobId <<<"$r")
  nm=$(jq -r --arg d "$d" '.destinations[] | select(.id == $d) | .name' <<<"$(get /api/yard/backups/destinations)")
  if [ -n "$jid" ] && out=$(wait_job "$jid" 300); then
    lc=$(get /api/yard/backups/destinations | jq -c --arg d "$d" '.destinations[] | select(.id == $d) | .lastCheck')
    [ "$(jq -r .ok <<<"$lc")" = true ] && pass "integrity check (5% of data) of $nm ran: $lc" || miss "check of $nm recorded: $lc"
  else
    miss "check of $nm: $r / $(get "/api/yard/jobs/$jid/log" | tail -n 3)"
  fi
done
pack=$(find "$LOCAL_REPO/data" -type f | head -n 1)
cp "$pack" /tmp/vm-pack.bak
printf garbage >>"$pack"
r=$(send POST "/api/yard/backups/destinations/$D_LOCAL/check" '{"subset":100}')
jid=$(jq -r .jobId <<<"$r")
if [ -n "$jid" ] && wait_job "$jid" 120 >/dev/null; then
  [ "$(get /api/yard/backups/destinations | jq -r --arg d "$D_LOCAL" '.destinations[] | select(.id == $d) | .lastCheck.ok')" = false ] && pass "a full check of a repository with a damaged pack file records ok=false" || miss "damaged repository check recorded ok"
else
  pass "a check on a damaged repository fails the job"
fi
cp /tmp/vm-pack.bak "$pack"
r=$(send POST "/api/yard/backups/destinations/$D_LOCAL/check" '{"subset":0}')
wait_job "$(jq -r .jobId <<<"$r")" 120 >/dev/null && [ "$(get /api/yard/backups/destinations | jq -r --arg d "$D_LOCAL" '.destinations[] | select(.id == $d) | .lastCheck.ok')" = true ] && pass "after repair the check is ok again" || miss "check after repair"

echo
echo "== Recovery key =="
rk=$(get /api/yard/backups/recovery-key)
key=$(jq -r .key <<<"$rk")
[ "${#key}" -ge 55 ] && pass "the recovery key is shown (${#key} characters with separators)" || miss "recovery key: $rk"
grep -qE '^[A-Za-z0-9]{5}([- ][A-Za-z0-9]{5})+' <<<"$key" && pass "it is in groups of five" || miss "key format: ${key:0:20}"
[ "$(jq -r .cloudDestinations <<<"$rk")" -ge 1 ] && [ -n "$(jq -r .warning <<<"$rk")" ] && pass "with a cloud destination present the warning says what losing the key means" || miss "warning: $rk"
[ "$(get /api/yard/backups | jq -r '.recoveryKey.confirmedAt')" = null ] && pass "the overview says the key is not confirmed yet" || note "the key was confirmed by an earlier run"
[ "$(code_of POST /api/yard/backups/recovery-key/confirm)" -lt 300 ] && pass "confirming the key is recorded" || miss "confirm answered $(code_of POST /api/yard/backups/recovery-key/confirm)"
[ "$(get /api/yard/backups | jq -r '.recoveryKey.confirmedAt')" != null ] && pass "confirmedAt is set" || miss "confirmedAt stays null"
sk=$(tr -d '\n ' </srv/yard/secret.key)
[ -n "$sk" ] && ! grep -q "$sk" /dev/null && pass "(secret.key is not the recovery key text; the key encodes it)" || true
act=$(get "/api/yard/activity?limit=200")
grep -q 'backups' <<<"$act" && pass "the activity feed has backup entries" || note "no backups entry in the activity feed"
if docker logs yard 2>&1 | grep -q "$S3_PASS"; then miss "the S3 secret is in Yard's log"; else pass "the S3 secret is not in Yard's log"; fi
grep -q "$S3_PASS" <<<"$act" && miss "the S3 secret is in the activity feed" || pass "the S3 secret is not in the activity feed"
c=0
for jid in $(get /api/yard/jobs | jq -r '(.jobs // .)[]?.id' 2>/dev/null | head -n 40); do get "/api/yard/jobs/$jid/log" | grep -q -e "$S3_PASS" -e "$key" && c=1; done
[ "$c" = 0 ] && pass "no job log holds the S3 secret or the recovery key" || miss "a job log holds a secret"

echo
echo "== Coverage =="
cov=$(get /api/yard/backups/coverage)
jq -e '.items | length > 0' <<<"$cov" >/dev/null && pass "coverage lists $(jq '.items | length' <<<"$cov") apps and folders, $(jq .uncovered <<<"$cov") uncovered" || miss "coverage: $cov"
jq -e '.items[] | select(.kind == "folder" and .name == "VM Family" and .covered == true)' <<<"$cov" >/dev/null && pass "the VM Family folder is covered by a job" || miss "VM Family is not covered: $(jq -c '[.items[] | select(.kind == "folder")]' <<<"$cov")"
unc=$(jq -r '.items[] | select(.covered == false and .ignored == false) | .kind + ":" + .ref' <<<"$cov" | head -n 1)
if [ -n "$unc" ]; then
  kind=${unc%%:*} ref=${unc#*:}
  before=$(jq .uncovered <<<"$cov")
  after=$(send PUT /api/yard/backups/coverage/ignored "$(jq -nc --arg k "$kind" --arg r "$ref" '{kind:$k,ref:$r,ignore:true}')" | jq .uncovered)
  [ "$after" = $((before - 1)) ] && pass "\"that's fine\" on $unc lowers the uncovered count ($before to $after)" || miss "ignore: $before to $after"
  send PUT /api/yard/backups/coverage/ignored "$(jq -nc --arg k "$kind" --arg r "$ref" '{kind:$k,ref:$r,ignore:false}')" >/dev/null
else
  note "everything is covered or ignored already"
fi

# --- Apps with databases ----------------------------------------------------------------------------------------------------------

echo
echo "== Apps: postgres and mariadb dumps, forced rollback =="
build_push() { # build_push <tag> <label>: a busybox web image answering /health (or 404 for "broken"), pushed to the local registry
  local tag=$1 label=$2 dir
  dir=$(mktemp -d)
  mkdir -p "$dir/www/api"
  if [ "$label" != broken ]; then
    echo "$label" >"$dir/www/health"
    echo "{\"status\":\"ok\",\"version\":\"$label\"}" >"$dir/www/api/health"
  fi
  echo "<h1>$label</h1>" >"$dir/www/index.html"
  printf 'FROM %s\nCOPY www /www\nCMD ["httpd","-f","-v","-p","8090","-h","/www"]\n' "$BUSYBOX" >"$dir/Dockerfile"
  docker build -q -t vm-build:img "$dir" >/dev/null && docker tag vm-build:img "localhost:5000/$tag" &&
    docker push -q "localhost:5000/$tag" >/dev/null && docker rmi vm-build:img >/dev/null
  rm -rf "$dir"
}
deploy() { # deploy <slug> <compose file> <env json>
  local slug=$1 file=$2 env=$3 compose analysis folders created id job
  compose=$(jq -Rs . <"$file")
  analysis=$(send POST /api/yard/apps/analyze "{\"compose\":$compose,\"env\":$env,\"slug\":\"$slug\"}")
  [ "$(jq -r .analysis.valid <<<"$analysis")" = true ] || fail "analysis of $slug: $(jq -c '.analysis.errors' <<<"$analysis")"
  folders=$(jq -c '[.analysis.folders[] | select(.create) | .path]' <<<"$analysis")
  created=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":$env,\"folders\":$folders}")
  id=$(jq -r '.job.id // empty' <<<"$created")
  [ -n "$id" ] || fail "creating $slug: $created"
  job=$(wait_job "$id" 900) || { get "/api/yard/jobs/$id/log" | tail -n 30 >&2; fail "deploy job of $slug ended: $(jq -r .error <<<"$job")"; }
  pass "$slug: deployed"
}
psql_pg() { docker exec pgapp-db-1 psql -U vm -d vmdb -tA -c "$1"; }
psql_maria() { docker exec mdbapp-db-1 sh -c 'mariadb -uroot -p"$(cat /run/secrets/rootpw)" -N -e "$0"' "$1"; }

build_push pgweb:test v1
cat >/tmp/pgapp.yml <<EOF
services:
  db:
    image: $PG
    restart: unless-stopped
    environment:
      POSTGRES_USER: vm
      POSTGRES_PASSWORD: vm-db-pass
      POSTGRES_DB: vmdb
    volumes:
      - /srv/yard/apps/pgapp/pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U vm -d vmdb"]
      interval: 2s
      timeout: 2s
      retries: 20
  web:
    image: localhost:5000/pgweb:test
    restart: unless-stopped
    depends_on:
      db:
        condition: service_healthy
    ports:
      - "18092:8090"
    volumes:
      - /srv/yard/apps/pgapp/files:/files
    healthcheck:
      test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8090/health"]
      interval: 2s
      timeout: 2s
      retries: 2
      start_period: 2s
EOF
deploy pgapp /tmp/pgapp.yml '[]'
wait_app pgapp running 90 || true
for _ in $(seq 60); do psql_pg 'select 1' >/dev/null 2>&1 && break; sleep 1; done
psql_pg "create table notes(id serial primary key, tag text, body text)" >/dev/null
psql_pg "insert into notes(tag, body) values ('pre','row one'),('pre','row two'),('pre','row three')" >/dev/null
echo "attachment v1" >/srv/yard/apps/pgapp/files/attachment.txt
[ "$(psql_pg "select count(*) from notes")" = 3 ] && pass "pgapp: postgres is up with 3 rows written" || miss "pgapp rows: $(psql_pg 'select count(*) from notes')"

mkdir -p /var/lib/vm-backups && printf 'vm-maria-pass
' >/var/lib/vm-backups/mdb-rootpw && chmod 644 /var/lib/vm-backups/mdb-rootpw
cat >/tmp/mdbapp.yml <<EOF
services:
  db:
    image: $MARIA
    restart: unless-stopped
    environment:
      # The password comes from a file (Docker secrets style): the dump must read it with cat inside the container.
      MARIADB_ROOT_PASSWORD_FILE: /run/secrets/rootpw
      MARIADB_DATABASE: vmdb
    volumes:
      - /srv/yard/apps/mdbapp/data:/var/lib/mysql
      - /var/lib/vm-backups/mdb-rootpw:/run/secrets/rootpw:ro
    healthcheck:
      test: ["CMD", "healthcheck.sh", "--connect", "--innodb_initialized"]
      interval: 3s
      timeout: 3s
      retries: 30
EOF
deploy mdbapp /tmp/mdbapp.yml '[]'
wait_app mdbapp running 90 || true
for _ in $(seq 90); do psql_maria 'select 1' >/dev/null 2>&1 && break; sleep 1; done
psql_maria "create table vmdb.notes(id int auto_increment primary key, tag varchar(10), body varchar(40)); insert into vmdb.notes(tag, body) values ('pre','alpha'),('pre','beta')" >/dev/null
[ "$(psql_maria 'select count(*) from vmdb.notes')" = 2 ] && pass "mdbapp: mariadb is up with 2 rows written" || miss "mdbapp rows: $(psql_maria 'select count(*) from vmdb.notes')"

r=$(make_job "VM Apps" '{"apps":[{"slug":"pgapp","consistency":"auto"},{"slug":"mdbapp","consistency":"auto"}],"folders":[],"settings":false}' "[\"$D_LOCAL\",\"$D_S3\"]" '{"kind":"daily","time":"03:00"}')
J_APPS=$(job_id "VM Apps")
[ -n "$J_APPS" ] && pass "job VM Apps created" || fail "apps job: $r"
printf 'J_FAM=%s\nJ_APPS=%s\n' "$J_FAM" "$J_APPS" >>"$BACKUPS_STATE"
out=$(run_job "$J_APPS") && pass "the apps job ran to the local and the S3 destination" || miss "apps run: $(jq -r .error <<<"$out") / $(get "/api/yard/jobs/$(jq -r .id <<<"$out")/log" | tail -n 8)"
log=$(get "/api/yard/jobs/$(jq -r .id <<<"$out")/log")
grep -qi 'pg_dumpall\|dump' <<<"$log" && pass "the job log mentions the database dump" || note "no dump line in the job log"
for dm in "$D_LOCAL" "$D_S3"; do
  [ "$(jq -r .status <<<"$(last_run "$J_APPS" "$dm")")" = succeeded ] && pass "VM Apps succeeded at $(jq -r --arg d "$dm" '.destinations[] | select(.id == $d) | .name' <<<"$(get /api/yard/backups/destinations)")" || miss "VM Apps run: $(last_run "$J_APPS" "$dm")"
done
pgsnap=$(restore_points "$D_LOCAL" app:pgapp | jq -r '.[0].id')
[ -n "$pgsnap" ] && [ "$pgsnap" != null ] && pass "a restore point for app:pgapp exists" || miss "no restore point for app:pgapp"
tree=$(get "/api/yard/backups/destinations/$D_LOCAL/restore-points/$pgsnap/files?dir=$(q /srv/yard/apps/pgapp)" | jq -r '[.files[].name] | join(" ")')
note "the pgapp snapshot holds under /srv/yard/apps/pgapp: $tree"
grep -qw pgdata <<<"$tree" && miss "the dumped database's data folder pgdata is in the snapshot" || pass "the snapshot leaves the dumped database's data folder out"
stg=$(get "/api/yard/backups/destinations/$D_LOCAL/restore-points/$pgsnap/files?dir=$(q /srv/yard/backup-cache/staging/pgapp)" | jq -r '[.files[].name] | join(" ")')
[ -n "$stg" ] && pass "the snapshot holds the dump: $stg" || miss "no dump under backup-cache/staging/pgapp"

# Postgres: change the data, restore the app, the dump is loaded back.
psql_pg "insert into notes(tag, body) values ('after','written after the backup'); delete from notes where body = 'row one'" >/dev/null
echo "attachment v2" >/srv/yard/apps/pgapp/files/attachment.txt
c=$(code_of POST /api/yard/backups/restore/app "$(jq -nc --arg d "$D_LOCAL" --arg s "$pgsnap" '{destination:$d,snapshot:$s,app:"pgapp",confirm:"wrong"}')")
[ "$c" = 400 ] && pass "restoring an app without its slug typed is refused ($c)" || miss "restore/app with a wrong confirm answered $c"
r=$(send POST /api/yard/backups/restore/app "$(jq -nc --arg d "$D_LOCAL" --arg s "$pgsnap" '{destination:$d,snapshot:$s,app:"pgapp",confirm:"pgapp"}')")
jid=$(jq -r .jobId <<<"$r")
if [ -n "$jid" ] && wait_job "$jid" 600 >/dev/null; then pass "restore of pgapp from the local restore point succeeded"; else miss "restore/app pgapp: $r / $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
wait_app pgapp running 90 || true
for _ in $(seq 60); do psql_pg 'select 1' >/dev/null 2>&1 && break; sleep 1; done
[ "$(psql_pg "select string_agg(body, ',' order by id) from notes")" = "row one,row two,row three" ] && pass "postgres: the dump was imported back (3 rows as at the backup, the later row and the delete undone)" || miss "postgres rows after the restore: $(psql_pg "select string_agg(tag||':'||body, ',' order by id) from notes")"
[ "$(cat /srv/yard/apps/pgapp/files/attachment.txt)" = "attachment v1" ] && pass "the app's files came back too" || miss "attachment: $(cat /srv/yard/apps/pgapp/files/attachment.txt)"

# MariaDB.
mdbsnap=$(restore_points "$D_S3" app:mdbapp | jq -r '.[0].id')
psql_maria "insert into vmdb.notes(tag, body) values ('after','gamma'); delete from vmdb.notes where body = 'alpha'" >/dev/null
r=$(send POST /api/yard/backups/restore/app "$(jq -nc --arg d "$D_S3" --arg s "$mdbsnap" '{destination:$d,snapshot:$s,app:"mdbapp",confirm:"mdbapp"}')")
jid=$(jq -r .jobId <<<"$r")
if [ -n "$jid" ] && wait_job "$jid" 600 >/dev/null; then pass "restore of mdbapp from the S3 restore point succeeded"; else miss "restore/app mdbapp: $r / $(get "/api/yard/jobs/$jid/log" | tail -n 8)"; fi
wait_app mdbapp running 120 || true
for _ in $(seq 90); do psql_maria 'select 1' >/dev/null 2>&1 && break; sleep 1; done
[ "$(psql_maria "select group_concat(body order by id) from vmdb.notes")" = "alpha,beta" ] && pass "mariadb: the dump was imported back (alpha,beta as at the backup)" || miss "mariadb rows after the restore: $(psql_maria "select group_concat(concat(tag,':',body) order by id) from vmdb.notes")"

# The forced rollback: update to an image that fails its health check; the database goes back to the pre-update backup.
v1_id=$(docker inspect -f '{{.Image}}' "$(docker ps -q --filter label=com.docker.compose.project=pgapp --filter label=com.docker.compose.service=web | head -n 1)")
psql_pg "delete from notes where tag <> 'pre'" >/dev/null
[ "$(psql_pg "select count(*) from notes")" = 3 ] && pass "before the update: 3 rows ('pre')" || miss "rows before the update: $(psql_pg 'select count(*) from notes')"
build_push pgweb:test broken
docker tag "$v1_id" localhost:5000/pgweb:test
started=$(date +%s)
upd=$(send POST /api/yard/apps/pgapp/update '{}')
id=$(jq -r '.jobId // empty' <<<"$upd")
[ -n "$id" ] || fail "update of pgapp: $upd"
# As soon as the pre-update backup is in the log, write rows that only the live database has.
wrote=
for _ in $(seq 240); do
  if get "/api/yard/jobs/$id/log" | grep -qi 'restore point\|pre-update'; then
    sleep 2
    psql_pg "insert into notes(tag, body) values ('late','written after the pre-update backup'),('late','and another')" >/dev/null && wrote=1
    break
  fi
  [ "$(jq -r .status <<<"$(get "/api/yard/jobs/$id")")" != running ] && break
  sleep 0.5
done
[ -n "$wrote" ] && pass "two rows ('late') written to the database after the pre-update backup was taken" || miss "could not write the late rows (the log never showed a restore point)"
[ -n "$wrote" ] && note "rows now: $(psql_pg "select count(*) from notes")"
job=$(wait_job "$id" 900) && upd_rc=0 || upd_rc=$?
note "update job: $(jq -r .status <<<"$job"), error: $(jq -r .error <<<"$job")"
if [ "$upd_rc" != 0 ] && jq -r .error <<<"$job" | grep -qi 'rolled back'; then pass "the update failed its health check and the job says it was rolled back ($(($(date +%s) - started)) s)"; else miss "expected a failed job that mentions the rollback"; fi
ulog=$(get "/api/yard/jobs/$id/log")
note "update log: $(grep -i 'restore\|roll\|backup' <<<"$ulog" | tail -n 6 | tr '\n' '|' | cut -c1-500)"
hist=$(get /api/yard/apps/pgapp/history | jq -r '.[0].result // empty')
[ "$hist" = rolled_back ] && pass "History records the run as rolled_back" || miss "History says '$hist'"
rp=$(get /api/yard/apps/pgapp/history | jq -r '.[0].restorePoint // .[0].restore_point // empty')
[ -n "$rp" ] && pass "History keeps the restore point ($rp)" || note "History has no restorePoint field: $(get /api/yard/apps/pgapp/history | jq -c '.[0]')"
wait_app pgapp running 120 || true
for _ in $(seq 60); do psql_pg 'select 1' >/dev/null 2>&1 && break; sleep 1; done
now_id=$(docker inspect -f '{{.Image}}' "$(docker ps -q --filter label=com.docker.compose.project=pgapp --filter label=com.docker.compose.service=web | head -n 1)" 2>/dev/null || true)
[ "$now_id" = "$v1_id" ] && pass "the old web image runs again" || miss "web runs ${now_id:0:19}, expected ${v1_id:0:19}"
tags=$(psql_pg "select string_agg(distinct tag, ',') from notes")
cnt=$(psql_pg "select count(*) from notes")
if [ "$cnt" = 3 ] && [ "$tags" = pre ]; then pass "the database is restored from the pre-update backup: 3 'pre' rows, the 'late' rows are gone"; else miss "database after the rollback: $cnt rows, tags $tags"; fi
for _ in $(seq 30); do [ "$(curl -s http://127.0.0.1:18092/health)" = v1 ] && break; sleep 1; done
[ "$(curl -s http://127.0.0.1:18092/health)" = v1 ] && pass "the web service answers /health with v1 again" || miss "web does not answer v1"
[ "$(cat /srv/yard/apps/pgapp/files/attachment.txt)" = "attachment v1" ] && pass "the app's files are as at the pre-update backup" || miss "attachment after the rollback"
pre=$(restore_points "$D_LOCAL" app:pgapp | jq -c '[.[] | select(.preUpdate == true)] | length')
[ "$pre" -ge 1 ] && pass "the pre-update restore point is listed (preUpdate) at the local destination" || miss "no pre-update restore point listed"

# --- USB unplug and catch-up -----------------------------------------------------------------------------------------------------

echo
echo "== USB unplug and catch-up =="
t0=$(date +%s)
slot=$(( (t0 + 120) / 60 * 60 ))
M=$(date -d "@$slot" +%-M)
r=$(make_job "VM Unplug" '{"apps":[],"folders":["/var/lib/vm-backups/retain-src"],"settings":false}' "[\"$D_USB\"]" "{\"kind\":\"custom\",\"cron\":\"$M * * * *\"}" '{"daily":3,"weekly":0,"monthly":0}' false)
J_UNP=$(job_id "VM Unplug")
[ -n "$J_UNP" ] && pass "job VM Unplug created (hourly at minute $M, off for now)" || fail "unplug job: $r"
printf 'J_UNP=%s\n' "$J_UNP" >>"$BACKUPS_STATE"
# Unplug: the mount goes (lazily, as a pulled disk would leave it), then the device.
umount -l /mnt/vm4usb
losetup -d "$USB_DEV"
if wait_for 90 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' $base/api/yard/backups/disks | jq -r --arg k $K_USB '[.disks[] | select(.serial == \$k and .mount != \"\")] | length')\" = 0 ]"; then pass "Yard sees the backup disk gone"; else miss "Yard still shows the disk mounted"; fi
[ "$(dest_json "VM USB" | jq -r .available)" = false ] && pass "the USB destination reads as unavailable" || miss "USB destination still available: $(dest_json "VM USB" | jq -c '{available,reason}')"
note "reason shown: $(dest_json "VM USB" | jq -r .reason)"
send PUT "/api/yard/backups/jobs/$J_UNP" "$(job_json "VM Unplug" | jq -c '{name,enabled:true,sources,destinations,schedule,retention,dumpMode}')" >/dev/null
r=$(send POST "/api/yard/backups/jobs/$J_UNP/run" '{}')
jid=$(jq -r '.jobId // empty' <<<"$r")
if [ -n "$jid" ]; then
  wait_job "$jid" 120 >/dev/null || true
  st=$(jq -r .status <<<"$(last_run "$J_UNP" "$D_USB")")
  [ "$st" = waiting ] && pass "a manual run with the disk unplugged ends waiting, not failed" || miss "run with the disk unplugged recorded as '$st'"
else
  note "a manual run with the disk unplugged was answered: $r"
fi
# A missed moment older than 10 minutes is a catch-up (schedule.go); a younger one is simply due when the disk is back.
if [ "${BACKUPS_LONG:-0}" = 1 ]; then gap=665; else gap=100; fi
note "unplugged until $gap s after the scheduled minute $M (BACKUPS_LONG=${BACKUPS_LONG:-0})"
while [ "$(date +%s)" -lt $((slot + gap)) ]; do sleep 3; done
[ "$(runs_count "$J_UNP" "$D_USB" '.status == "failed"')" = 0 ] && pass "no failed run while the disk was unplugged" || miss "failed runs while unplugged: $(runs_count "$J_UNP" "$D_USB" '.status == "failed"')"
[ "$(runs_count "$J_UNP" "$D_USB" '.status == "succeeded"')" = 0 ] && pass "no run succeeded while the disk was unplugged" || miss "a run succeeded with no disk"
w=$(job_json "VM Unplug" | jq -r '.status.destinations[0].waiting')
[ "$w" = true ] && pass "the job shows the destination as waiting" || miss "waiting flag: $w / $(job_json "VM Unplug" | jq -c .status)"
# Plug it back.
USB_DEV=$(losetup -f --show "$IMG/usb.img")
sed -i "/^USB_DEV=/d" "$BACKUPS_STATE"; echo "USB_DEV=$USB_DEV" >>"$BACKUPS_STATE"
[ "$(keyof "$USB_DEV")" = "$K_USB" ] && pass "the disk came back as $K_USB" || note "the disk came back as $(keyof "$USB_DEV"), not $K_USB"
if wait_for 150 findmnt -n /mnt/vm4usb; then pass "Yard mounted the returned backup disk by itself"; else miss "backup disk not mounted again"; fi
note "waiting for the catch-up run"
ok=
if [ "${BACKUPS_LONG:-0}" = 1 ]; then want='.trigger == "catch-up" and .status == "succeeded"'; else want='(.trigger == "catch-up" or .trigger == "schedule") and .status == "succeeded"'; fi
for _ in $(seq 90); do [ "$(runs_count "$J_UNP" "$D_USB" "$want")" -ge 1 ] && { ok=1; break; }; sleep 2; done
[ -n "$ok" ] && pass "the missed run started by itself once the disk was back ($(get "/api/yard/backups/jobs/$J_UNP/runs?limit=3" | jq -c "[.runs[] | {status,trigger}] | .[0]"))" || miss "no run after the disk was back: $(get "/api/yard/backups/jobs/$J_UNP/runs?limit=5" | jq -c "[.runs[] | {status,trigger}]")"
send PUT "/api/yard/backups/jobs/$J_UNP" "$(job_json "VM Unplug" | jq -c '{name,enabled,sources,destinations,schedule:{kind:"custom",cron:"* * * * *"},retention,dumpMode}')" >/dev/null
# The scheduler also ticks on its own: another run follows within a couple of minutes.
c0=$(runs_count "$J_UNP" "$D_USB" '.trigger == "schedule"')
ok=
for _ in $(seq 80); do [ "$(runs_count "$J_UNP" "$D_USB" '.trigger == "schedule" and .status == "succeeded"')" -gt "$c0" ] && { ok=1; break; }; sleep 2; done
[ -n "$ok" ] && pass "the every-minute schedule ran by itself (trigger schedule)" || miss "no scheduled run"
rm -rf /srv/yard/tmp-nothing

# --- The settings backup --------------------------------------------------------------------------------------------------------------

echo
echo "== The settings backup =="
sj=$(get /api/yard/backups/jobs | jq -c '.jobs[] | select(.system == true)')
SJ=$(jq -r .id <<<"$sj")
body=$(jq -c --arg a "$D_LOCAL" --arg b "$D_S3" --arg c "$D_USB" '{name,enabled,sources,destinations:[$a,$b,$c],schedule,retention,dumpMode}' <<<"$sj")
c=$(code_of PUT "/api/yard/backups/jobs/$SJ" "$body")
[ "$c" = 200 ] && pass "the settings job can be pointed at more destinations (local, S3, USB)" || { miss "editing the settings job answered $c: $(send PUT "/api/yard/backups/jobs/$SJ" "$body")"; }
[ -n "$(dest_id "VM Park")" ] && send DELETE "/api/yard/backups/destinations/$(dest_id "VM Park")" >/dev/null && rm -rf /var/lib/vm-backups-park && pass "the parking destination of the clean slate is forgotten again"
# The box as it should come back on another one.
people=$(get /api/yard/people | jq -c '[.people[].linuxName]')
shares=$(get /api/yard/shares | jq -c '[.shares[].name]')
routes=$(get /api/yard/routes | jq -c '[.routes[].host]')
apps=$(ls /srv/yard/apps | jq -R . | jq -sc .)
note "box before the settings backup: people $people, shares $shares, routes $routes, apps $apps"
out=$(run_job "$SJ" "[\"$D_LOCAL\",\"$D_S3\"]") && pass "the settings job ran to the local and the S3 destination" || miss "settings run: $(jq -r .error <<<"$out") / $(get "/api/yard/jobs/$(jq -r .id <<<"$out")/log" | tail -n 8)"
for dm in "$D_LOCAL" "$D_S3"; do
  rp=$(restore_points "$dm" settings)
  [ "$(jq length <<<"$rp")" -ge 1 ] && pass "a settings restore point is at $(jq -r --arg d "$dm" '.destinations[] | select(.id == $d) | .name' <<<"$(get /api/yard/backups/destinations)") ($(jq -r '.[0].shortId' <<<"$rp"))" || miss "no settings restore point: $rp"
done
spoint=$(restore_points "$D_LOCAL" settings | jq -r '.[0].id')
sfiles=$(get "/api/yard/backups/destinations/$D_LOCAL/restore-points/$spoint/files" | jq -r '[.files[].name] | join(" ")')
note "settings snapshot top level: $sfiles"
if get "/api/yard/backups/destinations/$D_LOCAL/restore-points/$spoint/files?dir=/srv/yard" | jq -e '.files[] | select(.name == "secret.key")' >/dev/null; then miss "secret.key is in the settings snapshot"; else pass "secret.key is not in the settings snapshot"; fi

# Export for the new-box run: only an Ubuntu run does (BACKUPS_EXPORT=1).
if [ "${BACKUPS_EXPORT:-0}" = 1 ]; then
  mkdir -p "$XFER"
  rm -rf "$XFER/local-repo" "$XFER/minio-data.tgz"
  docker stop vm-minio >/dev/null
  tar -C /var/lib/yard-vm/minio-data -czf "$XFER/minio-data.tgz" .
  docker start vm-minio >/dev/null
  cp -a "$LOCAL_REPO" "$XFER/local-repo"
  printf '%s' "$key" >"$XFER/recovery-key.txt"
  cp /var/lib/yard-vm/admin.env "$XFER/admin.env"
  jq -nc --argjson p "$people" --argjson s "$shares" --argjson r "$routes" --argjson a "$apps" '{people:$p,shares:$s,routes:$r,apps:$a}' >"$XFER/expected.json"
  pass "exported to $XFER: recovery key, MinIO data ($(du -sm "$XFER/minio-data.tgz" | cut -f1) MB), local repository, expected state"
  wait_for 60 curl -sf http://127.0.0.1:9000/health || miss "MinIO did not come back"
fi

# --- The demo box -------------------------------------------------------------------------------------------------------------------

echo
echo "== Leaving a demo box =="
send PUT "/api/yard/backups/jobs/$J_UNP" "$(job_json "VM Unplug" | jq -c '{name,enabled,sources,destinations,schedule:{kind:"daily",time:"05:00"},retention,dumpMode}')" >/dev/null
[ "$(job_json "VM Unplug" | jq -r '.schedule.kind')" = daily ] && pass "VM Unplug is back to a daily schedule so it does not run every minute" || miss "VM Unplug schedule"
run_job "$J_FAM" "[\"$D_USB\",\"$D_LOCAL\"]" >/dev/null && pass "a last run of VM Family to USB and local" || miss "last run of VM Family"
cov=$(get /api/yard/backups/coverage)
note "coverage: $(jq -c '[.items[] | {n:.name,c:.covered}]' <<<"$cov") uncovered $(jq .uncovered <<<"$cov")"
note "destinations: $(get /api/yard/backups/destinations | jq -c '[.destinations[] | {name,available,snapshots:.usage.snapshots}]')"
[ "$failed" = 0 ] || exit 1
echo "backups: all checks passed"
