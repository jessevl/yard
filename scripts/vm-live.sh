#!/bin/bash
# @file vm-live.sh
# @description The live-data part of the host suite, as root inside the WSL test distro after vm-smoke.sh: containers that
# exist before Yard starts, live numbers checked against /proc, df and docker stats, how fast a change reaches the
# realtime topics and the activity feed, and the unhealthy-container alert arriving by e-mail (and its resolution).
#
# Usage: vm-live.sh <path to install.sh>   (needs curl, jq and oathtool, and the admin vm-smoke.sh left in admin.env)
# It recreates the yard container so the test containers predate it, and leaves them running (Mailpit included) for a
# look afterwards; the next run replaces them. LIVE_TIMING_STRICT=1 makes the 2-second latency targets fail the run
# instead of only being reported.
set -euo pipefail

INSTALL=$1
IMAGE=${YARD_IMAGE:-yard:dev}
STATE=/var/lib/yard-vm/admin.env
MAILPIT=axllent/mailpit:v1.31.4
BUSYBOX=busybox:1.37.0
DEMO=/home/$(ls /home | head -n 1)/demo
TO=alerts@yard-test.example

failed=0
# Yard refuses a TOTP code twice, and vm-smoke.sh may have just used this 30-second step's code.
first_step=$(($(date +%s) / 30))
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
now() { date +%s.%N; }
# within <a> <b> <tolerance>: |a - b| <= tolerance
within() { awk -v a="$1" -v b="$2" -v t="$3" 'BEGIN { d = a - b; if (d < 0) d = -d; exit !(d <= t) }'; }
secs() { awk -v a="$1" -v b="$2" 'BEGIN { printf "%.1f", a - b }'; }

ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 10 "$@"; }
get() { api -H "Authorization: $token" "$base$1"; }
send() { api -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" -d "$3"; }

# --- Containers that exist before Yard starts -------------------------------------------------------------------------

mkdir -p "$DEMO"
cat >"$DEMO/compose.yml" <<'EOF'
services:
  web:
    image: nginx:1.27.5-alpine
    ports: ["8080:80"]
    restart: unless-stopped
  cache:
    image: redis:7.4.2-alpine
    restart: unless-stopped
EOF
docker compose -p demo -f "$DEMO/compose.yml" up -d --quiet-pull >/dev/null 2>&1 || fail "docker compose up in $DEMO"
docker rm -f standalone flaky burn mailpit >/dev/null 2>&1 || true
# unless-stopped: WSL shuts an idle distro down, and the containers should be there when it boots again.
docker run -d --restart unless-stopped --name standalone "$BUSYBOX" sleep 1d >/dev/null
# flaky's health check passes while /tmp/ok exists; deleting the file makes it unhealthy within 5 s.
docker run -d --restart unless-stopped --name flaky --health-cmd 'test -f /tmp/ok' --health-interval 5s --health-retries 1 --health-timeout 2s \
  "$BUSYBOX" sh -c 'touch /tmp/ok; exec sleep 1d' >/dev/null
docker run -d --restart unless-stopped --name mailpit -p 1025:1025 -p 8025:8025 "$MAILPIT" >/dev/null
pass "test containers running: demo (nginx + redis, $DEMO), standalone, flaky, mailpit"

docker rm -f yard >/dev/null 2>&1 || true
YARD_PULL=0 YARD_IMAGE="$IMAGE" sh "$INSTALL" >/dev/null
for _ in $(seq 60); do
  [ "$(api "$base/api/health" | jq -r .status 2>/dev/null)" = ok ] && break
  sleep 1
done
pass "Yard recreated after the containers, so they are existing ones"

# Sign in with the admin vm-smoke.sh created, with a code from a step later than any it used.
[ -f "$STATE" ] || fail "$STATE is missing: run vm-smoke.sh first"
# shellcheck disable=SC1090
. "$STATE"
while [ $(($(date +%s) / 30)) -le "$first_step" ] || [ $(($(date +%s) % 30)) -gt 27 ]; do sleep 1; done
login=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/auth/login" \
  -d "$(jq -nc --arg n "$NAME" --arg p "$PASSWORD" --arg c "$(oathtool --totp -b "$SECRET")" '{name:$n,password:$p,code:$c}')")
token=$(printf '%s' "$login" | jq -r '.token // empty')
[ -n "$token" ] || fail "sign-in as $NAME: $login"
pass "signed in as $NAME"

# --- Realtime: everything Yard pushes, timestamped on arrival ----------------------------------------------------------

SSE=$(mktemp)
# The listener must not keep the caller's stdout open (ssh waits for every holder of the channel after the script has ended), and its
# curl is killed with it.
trap 'pkill -P $sse_pid 2>/dev/null || true; kill $sse_pid 2>/dev/null || true; rm -f "$SSE"' EXIT
(curl -skN "$base/api/realtime" | while IFS= read -r line; do printf '%s %s\n' "$(now)" "$line"; done >"$SSE") >/dev/null 2>&1 </dev/null &
sse_pid=$!
for _ in $(seq 50); do grep -q 'clientId' "$SSE" 2>/dev/null && break; sleep 0.2; done
client=$(grep -m1 -o '"clientId":"[^"]*"' "$SSE" | cut -d'"' -f4)
[ -n "$client" ] || fail "no PB_CONNECT on /api/realtime"
status=$(api -o /dev/null -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X POST \
  "$base/api/realtime" -d "$(jq -nc --arg c "$client" '{clientId:$c,subscriptions:["metrics/host","metrics/apps","activity","alerts","apps/burn"]}')")
[ "$status" = 204 ] || fail "realtime subscription answered $status"
pass "subscribed to metrics/host, metrics/apps, activity, alerts and apps/burn"

# events <topic> <after>: "<arrival> <data json>" for each message on topic that arrived after the given time.
events() {
  awk -v t="$1" -v after="$2" '
    { ts = $1; rest = substr($0, length($1) + 2) }
    rest ~ /^event:/ { topic = substr(rest, 7); next }
    rest ~ /^data:/ && topic == t && ts > after { print ts, substr(rest, 6); topic = "" }' "$SSE"
}

# cont_latest: the newest container readings pushed on metrics/apps (a JSON array; "[]" before the first push).
cont_latest() { events metrics/apps 0 | tail -n 1 | cut -d' ' -f2- | grep . || echo '[]'; }

# Wait for the first container sample (Yard samples containers 5 s after start, then every 30 s).
for _ in $(seq 60); do [ "$(cont_latest | jq 'length' 2>/dev/null)" -gt 0 ] 2>/dev/null && break; sleep 1; done

# --- Live numbers: host --------------------------------------------------------------------------------------------------

# cpu_busy/cpu_total from /proc/stat's first line; I/O wait counts as idle, as in Yard.
read_stat() { awk '/^cpu / { t = 0; for (i = 2; i <= NF; i++) t += $i; print t, $5 + $6 }' /proc/stat; }
sample_time() { get /api/yard/metrics/host/current | jq -r .time; }
wait_sample() {
  local was=$1 t
  for _ in $(seq 150); do
    t=$(sample_time)
    [ "$t" != "$was" ] && { echo "$t"; return; }
    sleep 0.1
  done
  fail "no new host sample in 15 s"
}
# Yard's number and /proc/stat are read around the same host sample, but a burst of work elsewhere in the box (a guest that has only just
# booted) can land between them; the same check is tried up to three times, each with a fresh window, and passes only when one agrees within 3 points.
cpu_ok=
for _try in 1 2 3; do
  t0=$(wait_sample "$(sample_time)")
  read -r tot0 idle0 < <(read_stat)
  wait_sample "$t0" >/dev/null
  read -r tot1 idle1 < <(read_stat)
  cur=$(get /api/yard/metrics/host/current)
  mine=$(awk -v a="$tot0" -v b="$tot1" -v i="$idle0" -v j="$idle1" 'BEGIN { printf "%.1f", 100 * (1 - (j - i) / (b - a)) }')
  yard=$(jq -r .cpu <<<"$cur")
  if within "$yard" "$mine" 3; then cpu_ok=1; break; fi
  note "CPU try $_try: Yard $yard %, /proc/stat $mine %"
done
if [ -n "$cpu_ok" ]; then pass "CPU: Yard $yard %, /proc/stat $mine % over the same 10 s"; else miss "CPU: Yard $yard %, /proc/stat $mine %"; fi

meminfo() { awk -v k="$1:" '$1 == k { printf "%.0f\n", $2 * 1024 }' /proc/meminfo; }
total=$(meminfo MemTotal)
avail=$(meminfo MemAvailable)
used=$((total - $(meminfo MemFree)))
y_total=$(jq -r .mem.total <<<"$cur")
y_avail=$(jq -r .mem.available <<<"$cur")
y_used=$(jq -r .mem.used <<<"$cur")
y_sum=$(jq -r '.mem.apps + .mem.system + .mem.cache' <<<"$cur")
mib() { awk -v b="$1" 'BEGIN { printf "%.0f MiB", b / 1048576 }'; }
tol=$((total / 50))
[ "$y_total" = "$total" ] && pass "memory total: $(mib "$total")" || miss "memory total: Yard $y_total, /proc $total"
if within "$y_avail" "$avail" "$tol"; then pass "memory available: Yard $(mib "$y_avail"), /proc $(mib "$avail")"; else miss "memory available: Yard $y_avail, /proc $avail"; fi
if within "$y_used" "$used" "$tol"; then pass "memory used: Yard $(mib "$y_used"), /proc (total - free) $(mib "$used")"; else miss "memory used: Yard $y_used, /proc $used"; fi
[ "$y_sum" = "$y_used" ] && pass "memory split adds up: apps + system + cache = used" || miss "apps + system + cache = $y_sum, used = $y_used"

read -r l1 l5 l15 _ </proc/loadavg
y_load=$(jq -r '"\(.load.one) \(.load.five) \(.load.fifteen)"' <<<"$cur")
read -r y1 y5 y15 <<<"$y_load"
if within "$y1" "$l1" 0.3 && within "$y5" "$l5" 0.2 && within "$y15" "$l15" 0.1; then
  pass "load: Yard $y_load, /proc/loadavg $l1 $l5 $l15"
else miss "load: Yard $y_load, /proc/loadavg $l1 $l5 $l15"; fi

# --- Live numbers: storage -------------------------------------------------------------------------------------------

storage=$(get /api/yard/storage/summary)
n=$(jq '.filesystems | length' <<<"$storage")
[ "$n" -gt 0 ] || miss "storage summary lists no filesystems: $storage"
while read -r mount size usedb free; do
  read -r dsize dused dfree < <(df -B1 --output=size,used,avail "$mount" | tail -n 1)
  slack=$((1 << 20)) # files written between the two reads; 1 MiB is plenty on an idle box
  if within "$size" "$dsize" "$slack" && within "$usedb" "$dused" "$slack" && within "$free" "$dfree" "$slack"; then
    pass "storage $mount: Yard size/used/free $size/$usedb/$free, df $dsize/$dused/$dfree"
  else miss "storage $mount: Yard $size/$usedb/$free, df -B1 $dsize/$dused/$dfree"; fi
done < <(jq -r '.filesystems[] | "\(.mount) \(.size) \(.used) \(.free)"' <<<"$storage")
note "Yard's filesystems: $(jq -c '[.filesystems[] | {mount, device, fsType, disk}]' <<<"$storage")"
note "df's real filesystems: $(df -B1 -x tmpfs -x devtmpfs -x overlay -x squashfs -x 9p -x drvfs -x fuse --output=target,fstype 2>/dev/null | tail -n +2 | tr -s ' ' | paste -sd ';')"
jq -e '(.total.size == ([.filesystems[].size] | add)) and (.total.used == ([.filesystems[].used] | add))' <<<"$storage" >/dev/null &&
  pass "storage total is the sum of its filesystems" || miss "storage total: $(jq -c .total <<<"$storage")"

# --- Live numbers: apps and containers --------------------------------------------------------------------------------

apps=$(get /api/yard/apps)
for slug in demo standalone flaky mailpit; do
  jq -e --arg s "$slug" '.apps[] | select(.slug == $s and .managed == false)' <<<"$apps" >/dev/null &&
    pass "app $slug listed as unmanaged" || miss "app $slug missing from /api/yard/apps"
done
jq -e '.apps[] | select(.slug == "demo") | .kind == "compose" and .adoptable == true and (.containers | length) == 2' <<<"$apps" >/dev/null &&
  pass "demo is a compose project with 2 containers, adoptable" || miss "demo: $(jq -c '.apps[] | select(.slug == "demo") | {kind, adoptable, n: (.containers | length)}' <<<"$apps")"
jq -e '.system[] | select(.name == "yard")' <<<"$apps" >/dev/null && pass "yard listed under system, not as an app" || miss "yard not under system"

cores=$(nproc)
# bytes "12.5MiB" -> 13107200
tobytes() { awk -v s="$1" 'BEGIN { n = s + 0; u = s; sub(/^[0-9.]+/, "", u); m = 1
  if (u == "KiB" || u == "kB") m = 1024; if (u == "MiB" || u == "MB") m = 1048576; if (u == "GiB" || u == "GB") m = 1073741824
  printf "%.0f", n * m }'; }
# Compare right after a fresh container round, so both see the same moment (memory moves while a program warms up).
was=$(cont_latest | jq -r ".[0].time")
for _ in $(seq 70); do
  cont=$(cont_latest)
  [ "$(jq -r ".[0].time" <<<"$cont")" != "$was" ] && break
  sleep 0.5
done
while IFS=$'\t' read -r name cpu memu; do
  dmem=$(tobytes "${memu%% /*}")
  dcpu=$(awk -v c="${cpu%\%}" -v n="$cores" 'BEGIN { printf "%.2f", c / n }')
  ymem=$(jq -r --arg n "$name" '.[] | select(.name == $n) | .mem' <<<"$cont")
  ycpu=$(jq -r --arg n "$name" '.[] | select(.name == $n) | .cpu' <<<"$cont")
  [ -n "$ymem" ] || { miss "container $name has no sample in Yard"; continue; }
  # Memory moves between Yard's sample (up to 30 s old) and docker stats: allow 10 % or 4 MiB.
  mtol=$(awk -v m="$dmem" 'BEGIN { t = m / 10; if (t < 4194304) t = 4194304; printf "%.0f", t }')
  if within "$ymem" "$dmem" "$mtol" && within "$ycpu" "$dcpu" 1; then
    pass "container $name: Yard cpu $ycpu % mem $(mib "$ymem"), docker stats $cpu (/$cores = $dcpu %) $memu"
  else
    # A program that is busy for a moment (a model loading) differs between Yard's last reading and docker stats: look
    # again a few times, on the same footing, before calling it a mismatch.
    ok_again=""
    for _ in 1 2 3; do
      sleep 8
      read -r cpu memu < <(docker stats --no-stream --format '{{.CPUPerc}}\t{{.MemUsage}}' "$name" | tr '\t' ' ' | sed 's/ \/ / \/ /')
      dcpu=$(awk -v c="${cpu%\%}" -v n="$cores" 'BEGIN { printf "%.2f", c / n }')
      cc=$(cont_latest); ycpu=$(jq -r --arg n "$name" '.[] | select(.name == $n) | .cpu' <<<"$cc"); ymem=$(jq -r --arg n "$name" '.[] | select(.name == $n) | .mem' <<<"$cc"); dmem=$(tobytes "${memu%% /*}")
      [ -n "$ycpu" ] && within "$ycpu" "$dcpu" 1 && within "$ymem" "$dmem" "$mtol" && { ok_again=1; break; }
    done
    if [ -n "$ok_again" ]; then pass "container $name: Yard cpu $ycpu %, docker stats $cpu (/$cores = $dcpu %) on a second look (busy at the first)"
    else miss "container $name: Yard cpu $ycpu % mem $ymem, docker stats $cpu $memu ($dmem)"; fi
  fi
done < <(docker stats --no-stream --format '{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}')

# --- How fast a change shows ------------------------------------------------------------------------------------------

base_cpu=$(jq -r .cpu <<<"$cur")
start=$(now)
docker run --rm -d --name burn "$BUSYBOX" sh -c 'while :; do :; done' >/dev/null
started=$(now)
# The new container is in the apps list and has container readings within 2 s (Docker's start event triggers a read).
seen_app="" seen_cont=""
while awk -v n="$(now)" -v d="$(awk -v s="$started" 'BEGIN { printf "%.3f", s + 2 }')" 'BEGIN { exit !(n < d) }'; do
  [ -n "$seen_app" ] || { jq -e '.apps[] | select(.slug == "burn")' <<<"$(get /api/yard/apps)" >/dev/null 2>&1 && seen_app=$(secs "$(now)" "$start"); }
  [ -n "$seen_cont" ] || { events metrics/apps "$started" | cut -d' ' -f2- | jq -e 'select(any(.[]; .name == "burn"))'  >/dev/null 2>&1 && seen_cont=$(secs "$(now)" "$start"); }
  [ -n "$seen_app" ] && [ -n "$seen_cont" ] && break
  sleep 0.1
done
[ -n "$seen_app" ] && pass "a new container is in the apps list $seen_app s after docker run" || miss "burn is not in the apps list 2 s after docker run"
[ -n "$seen_cont" ] && pass "and has container readings (metrics/apps) $seen_cont s after docker run" || miss "no container reading for burn within 2 s of docker run"
want=$(awk -v b="$base_cpu" -v n="$cores" 'BEGIN { printf "%.1f", b + 50 / n }') # half a core over the baseline
host_at="" apps_at="" stats_cpu=""
deadline=$(awk -v s="$start" 'BEGIN { printf "%.3f", s + 45 }')
while awk -v n="$(now)" -v d="$deadline" 'BEGIN { exit !(n < d) }'; do
  [ -n "$host_at" ] || host_at=$(events metrics/host "$started" | jq -Rr --argjson w "$want" 'split(" ") as $p | ($p[1:] | join(" ") | fromjson) as $s | select($s.cpu >= $w) | "\($p[0]) \($s.cpu) \($s.time)"' | head -n 1)
  [ -n "$apps_at" ] || apps_at=$(events metrics/apps "$started" | jq -Rr 'split(" ") as $p | ($p[1:] | join(" ") | fromjson) as $s | ($s[] | select(.name == "burn" and .cpu > 5)) as $b | "\($p[0]) \($b.cpu) \($b.time)"' | head -n 1)
  [ -n "$host_at" ] && [ -n "$apps_at" ] && break
  sleep 0.5
done
stats_cpu=$(docker stats --no-stream --format '{{.CPUPerc}}' burn)
removed=$(now)
docker rm -f burn >/dev/null
api_cpu=$(get /api/yard/metrics/host/current | jq -r .cpu)
strict=${LIVE_TIMING_STRICT:-0}
report() { # report <what> <"arrival value time" or empty>
  if [ -z "$2" ]; then miss "$1: no change within 45 s"; return; fi
  read -r at val _ <<<"$2"
  lat=$(secs "$at" "$start")
  if within "$lat" 0 2; then pass "$1 showed the burner after $lat s ($val %)"
  elif [ "$strict" = 1 ]; then miss "$1 showed the burner after $lat s ($val %), over 2 s"
  else note "OVER 2 s: $1 showed the burner after $lat s ($val %)"; fi
}
# State changes are pushed from Docker events, not sampled: requirement "state changes reach the UI within 2 s".
state_at=$(events apps/burn "$start" | jq -Rr 'split(" ") as $p | ($p[1:] | join(" ") | fromjson) as $s | select($s.state == "running") | $p[0]' | head -n 1)
if [ -n "$state_at" ] && within "$(secs "$state_at" "$start")" 0 2; then
  pass "apps/burn pushed the started app after $(secs "$state_at" "$start") s"
else miss "apps/burn: no running state within 2 s (${state_at:+after $(secs "$state_at" "$start") s})"; fi
sleep 2
gone_at=$(events apps/burn "$removed" | grep -m1 '"removed":true' | cut -d" " -f1 || true)
if [ -n "$gone_at" ] && within "$(secs "$gone_at" "$removed")" 0 2; then
  pass "apps/burn pushed the removal after $(secs "$gone_at" "$removed") s"
else miss "apps/burn: no removal within 2 s"; fi
report "metrics/host" "$host_at"
report "metrics/apps" "$apps_at"
note "burner: docker stats $stats_cpu = $(awk -v c="${stats_cpu%\%}" -v n="$cores" 'BEGIN { printf "%.1f", c / n }') % of $cores CPUs; host cpu was $base_cpu %"

# --- Docker events reach the activity feed ----------------------------------------------------------------------------

# A repeat merges into its first entry, which keeps its place (by created), so look further than the top few.
latest_activity() { get "/api/yard/activity?limit=50"; }
# activity_wait <kind> <title fragment> <after epoch> <timeout s>: prints the seconds it took, or nothing. Only entries
# updated after the given time count, so an earlier run's entries (or a merged repeat's first time) don't.
activity_wait() {
  local end=$(($(date +%s) + $4)) items since
  since=$(date -u -d "@$3" "+%Y-%m-%d %H:%M:%S.%3NZ")
  while :; do
    items=$(latest_activity)
    if jq -e --arg k "$1" --arg f "$2" --arg s "$since" '.items[] | select(.kind == $k and (.title | contains($f)) and .updated >= $s)' <<<"$items" >/dev/null 2>&1; then
      secs "$(now)" "$3"
      return
    fi
    [ "$(date +%s)" -lt "$end" ] || return 0
    sleep 0.5
  done
}
before=$(latest_activity | jq -r '[.items[] | select(.title | contains("standalone"))] | length')
t=$(now)
docker restart -t 1 standalone >/dev/null
lat=$(activity_wait container.restart standalone "$t" 30)
[ -n "$lat" ] && pass "stop + start of standalone: container.restart in /api/yard/activity after $lat s" ||
  miss "no container.restart for standalone within 30 s: $(latest_activity | jq -c '[.items[:5][] | {kind, title}]')"
sleep 1 # the push follows the write
evt=$(events activity "$t" | grep -c standalone || true)
[ "$evt" -gt 0 ] && pass "the activity topic pushed it too" || miss "nothing on the activity topic for standalone"

# --- The unhealthy alert by e-mail ------------------------------------------------------------------------------------

mail_api() { curl -s --max-time 5 "http://127.0.0.1:8025/api/v1/$1"; }
for _ in $(seq 30); do mail_api messages >/dev/null && break; sleep 1; done
curl -s -X DELETE "http://127.0.0.1:8025/api/v1/messages" >/dev/null

settings=$(get /api/yard/settings/notifications)
body=$(jq -c --arg to "$TO" '
  del(.smtpReady)
  | .email.enabled = true | .email.recipients = [$to] | .email.quiet.enabled = false
  | .smtp = { host: "127.0.0.1", port: 1025, tls: "starttls", username: "", password: "",
              fromAddress: "yard@yard-test.example", fromName: "Yard" }
  | .notifyResolved = true' <<<"$settings")
saved=$(send PUT /api/yard/settings/notifications "$body")
jq -e '.smtpReady == true and .email.enabled == true' <<<"$saved" >/dev/null &&
  pass "SMTP set to Mailpit on 127.0.0.1:1025 and e-mail on" || fail "PUT settings/notifications: $saved"
# No body: the saved settings are tested. A body, even {}, is the form as typed and unsaved (docs/api/alerts.md), and {} has every channel off.
test_result=$(api -X POST -H "Authorization: $token" "$base/api/yard/settings/notifications/test")
if jq -e '.email.ok == true' <<<"$test_result" >/dev/null; then
  pass "test e-mail sent"
else miss "test e-mail: $test_result"; fi
send PUT /api/yard/alert-rules '[{"key":"container_unhealthy","enabled":true,"forSeconds":120}]' >/dev/null

# Stop standalone for good meanwhile: a stop with no start becomes container.stop once the 90 s hold ends.
t_stop=$(now)
docker stop -t 1 standalone >/dev/null

t_flip=$(now)
docker exec flaky rm -f /tmp/ok
lat=$(activity_wait container.unhealthy flaky "$t_flip" 30)
[ -n "$lat" ] && pass "flaky's health failed: container.unhealthy in the feed after $lat s" || miss "no container.unhealthy for flaky in 30 s"
jq -e '.apps[] | select(.slug == "flaky") | .state == "unhealthy"' <<<"$(get /api/yard/apps)" >/dev/null &&
  pass "flaky's app state is unhealthy" || miss "flaky's app state: $(get /api/yard/apps | jq -c '.apps[] | select(.slug == "flaky") | .state')"

opened="" mailed="" stopped=""
end=$(($(date +%s) + 200))
while [ "$(date +%s)" -lt "$end" ]; do
  if [ -z "$opened" ]; then
    a=$(get "/api/yard/alerts?state=open" | jq -c '[.[] | select(.key == "container:flaky")][0] // empty')
    if [ -n "$a" ]; then opened=$(secs "$(now)" "$t_flip"); alert=$a; fi
  fi
  if [ -z "$mailed" ]; then
    m=$(mail_api messages | jq -c '[.messages[] | select(.Subject | test("Failed: .*flaky"))][0] // empty')
    if [ -n "$m" ]; then mailed=$(secs "$(now)" "$t_flip"); mail=$m; fi
  fi
  [ -n "$stopped" ] || { s=$(activity_wait container.stop standalone "$t_stop" 0); [ -n "$s" ] && stopped=$s; }
  [ -n "$opened" ] && [ -n "$mailed" ] && [ -n "$stopped" ] && break
  sleep 1
done
if [ -n "$opened" ]; then
  if awk -v o="$opened" 'BEGIN { exit !(o >= 115) }'; then
    pass "alert opened $opened s after the health check started failing: $(jq -r '"\(.level): \(.title)"' <<<"$alert")"
  else miss "alert opened after only $opened s (want 120 s)"; fi
else miss "no open alert for flaky 200 s after the flip"; fi
if [ -n "$mailed" ]; then
  pass "e-mail in Mailpit $mailed s after the flip: \"$(jq -r .Subject <<<"$mail")\" to $(jq -r '[.To[].Address] | join(",")' <<<"$mail")"
  body_text=$(mail_api "message/$(jq -r .ID <<<"$mail")" | jq -r .Text)
  grep -q '/apps/flaky' <<<"$body_text" && pass "the e-mail links /apps/flaky" || miss "e-mail body has no /apps/flaky link: $body_text"
else miss "no e-mail for flaky in Mailpit: $(mail_api messages | jq -c '[.messages[].Subject]')"; fi
[ -n "$stopped" ] && pass "docker stop standalone: container.stop in the feed after $stopped s (the 90 s hold)" ||
  miss "no container.stop for standalone"
jq -e '.notified != ""' <<<"$(get "/api/yard/alerts?state=open" | jq -c '[.[] | select(.key == "container:flaky")][0] // {"notified":""}')" >/dev/null &&
  pass "the alert is marked notified" || miss "alert not marked notified"
events alerts "$t_flip" | grep -q '"opened"' && pass "the alerts topic pushed the opening" || miss "nothing opened on the alerts topic"

t_fix=$(now)
docker exec flaky touch /tmp/ok
resolved="" rmail=""
end=$(($(date +%s) + 60))
while [ "$(date +%s)" -lt "$end" ]; do
  [ -n "$resolved" ] || { get "/api/yard/alerts?state=resolved" | jq -e '.[] | select(.key == "container:flaky")' >/dev/null && resolved=$(secs "$(now)" "$t_fix"); }
  [ -n "$rmail" ] || { m=$(mail_api messages | jq -c '[.messages[] | select(.Subject | test("Resolved: .*flaky"))][0] // empty'); [ -n "$m" ] && rmail=$(secs "$(now)" "$t_fix") && rsubj=$(jq -r .Subject <<<"$m"); }
  [ -n "$resolved" ] && [ -n "$rmail" ] && break
  sleep 1
done
[ -n "$resolved" ] && pass "alert resolved $resolved s after the health check passed again" || miss "alert not resolved 60 s after the fix"
[ -n "$rmail" ] && pass "resolution e-mail after $rmail s: \"$rsubj\"" || miss "no resolution e-mail: $(mail_api messages | jq -c '[.messages[].Subject]')"
docker start standalone >/dev/null

[ "$failed" = 0 ] || fail "some live-data checks failed"
echo "all live-data checks passed"
