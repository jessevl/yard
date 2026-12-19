#!/bin/bash
# @file vm-recreate.sh
# @description The recreate repair on a real engine: Yard is stopped (docker stop) or killed (docker kill) while `docker compose up -d --force-recreate`
# of an app is in flight, then started again. Checks that the app is running again, that no container of its project is left Created under compose's
# `<12 hex>_` name, and that the activity feed says so in the words of backend/internal/recreate/repair.go; and that an app stopped on purpose stays stopped.
#
# Usage: vm-recreate.sh <path to install.sh>   (needs curl, jq, oathtool, docker; the admin vm-smoke.sh left in admin.env). Run it through scripts/vm.sh recreate.
# The window is made wide on purpose: recslow ignores SIGTERM and has a 40 s stop grace, and compose creates the replacement (the stray `<hex>_` container)
# before it stops the old one. recstopped has a service that needs 30 s to become healthy and another that waits for it (depends_on service_healthy).
# Leaves the apps recslow and recstopped in place; the next run removes them first.
set -euo pipefail

INSTALL=$1
STATE=/var/lib/yard-vm/admin.env
RSTATE=/var/lib/yard-vm/recreate.env
failed=0
first_step=$(($(date +%s) / 30))
pass() { printf 'ok    %s\n' "$*"; }
miss() { printf 'FAIL  %s\n' "$*" >&2; failed=1; }
fail() { printf 'FAIL  %s\n' "$*" >&2; exit 1; }
note() { printf '      %s\n' "$*"; }

ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 30 "$@"; }
get() { api -H "Authorization: $token" "$base$1"; }
send() { api -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"}; }
yard_up() { for _ in $(seq "${1:-120}"); do [ "$(api "$base/api/health" 2>/dev/null | jq -r .status 2>/dev/null)" = ok ] && return 0; sleep 1; done; return 1; }

[ -f "$STATE" ] || fail "$STATE is missing: run vm-smoke.sh first"
# shellcheck disable=SC1090
. "$STATE"
token=
[ -f "$RSTATE" ] && . "$RSTATE"
if [ -n "${TOKEN:-}" ] && [ "$(api -o /dev/null -w '%{http_code}' -H "Authorization: $TOKEN" "$base/api/yard/apps")" = 200 ]; then
  token=$TOKEN
else
  while [ $(($(date +%s) / 30)) -le "$first_step" ] || [ $(($(date +%s) % 30)) -gt 27 ]; do sleep 1; done
  login=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/auth/login" \
    -d "$(jq -nc --arg n "$NAME" --arg p "$PASSWORD" --arg c "$(oathtool --totp -b "$SECRET")" '{name:$n,password:$p,code:$c}')")
  token=$(printf '%s' "$login" | jq -r '.token // empty')
  [ -n "$token" ] || fail "sign-in as $NAME: $login"
fi
printf 'TOKEN=%s\n' "$token" >"$RSTATE"
pass "signed in as $NAME"

wait_job() { # wait_job <id> <seconds>
  local id=$1 job status
  for _ in $(seq "$2"); do
    job=$(get "/api/yard/jobs/$id"); status=$(jq -r .status <<<"$job")
    case $status in succeeded) return 0 ;; failed | cancelled) return 1 ;; esac
    sleep 1
  done
  return 1
}
app_state() { get "/api/yard/apps/$1" | jq -r '.state // empty'; }
wait_app() { for _ in $(seq "$3"); do [ "$(app_state "$1")" = "$2" ] && return 0; sleep 1; done; return 1; }
containers() { docker ps -a --filter "label=com.docker.compose.project=$1" --format '{{.Names}}={{.State}}' | sort | tr '\n' ' '; }
strays() { docker ps -a --filter "label=com.docker.compose.project=$1" --format '{{.Names}} {{.State}}' | grep -E '^[0-9a-f]{12}_' || true; }
running_count() { docker ps --filter "label=com.docker.compose.project=$1" --format '{{.Names}}' | wc -l; }
remove_app() {
  [ -n "$(app_state "$1")" ] || return 0
  local id
  id=$(send DELETE "/api/yard/apps/$1" "{\"deleteData\":true,\"confirm\":\"$1\"}" | jq -r '.job.id // empty')
  [ -n "$id" ] && wait_job "$id" 120 || true
}
deploy() { # deploy <slug> <file>
  local compose analysis folders created id
  compose=$(jq -Rs . <"$2")
  analysis=$(send POST /api/yard/apps/analyze "{\"compose\":$compose,\"env\":[],\"slug\":\"$1\"}")
  [ "$(jq -r .analysis.valid <<<"$analysis")" = true ] || fail "analysis of $1: $(jq -c '.analysis.errors' <<<"$analysis")"
  folders=$(jq -c '[.analysis.folders[] | select(.create) | .path]' <<<"$analysis")
  created=$(send POST /api/yard/apps "{\"slug\":\"$1\",\"compose\":$compose,\"env\":[],\"folders\":$folders}")
  id=$(jq -r '.job.id // empty' <<<"$created")
  [ -n "$id" ] || fail "creating $1: $created"
  wait_job "$id" 300 || fail "deploy of $1 failed: $(get "/api/yard/jobs/$id/log" | tail -n 10)"
}
# say <fragment>: is a line with this text in the activity feed (any entry newer than $since)?
say() { get "/api/yard/activity?limit=100" | jq -e --arg s "$1" --arg t "$since" '[.items[] | select(.created >= $t) | select((.title + " " + .detail) | contains($s))] | length > 0' >/dev/null; }
now_ts() { date -u '+%Y-%m-%d %H:%M:%S'; }

docker pull -q busybox:1.37.0 >/dev/null || fail "docker pull busybox"
remove_app recslow
remove_app recstopped
cat >/tmp/recslow.yml <<'YML'
services:
  recslow:
    image: busybox:1.37.0
    command: ["sh", "-c", "trap '' TERM; while true; do sleep 1; done"]
    stop_grace_period: 40s
    restart: unless-stopped
YML
cat >/tmp/recstopped.yml <<'YML'
services:
  first:
    image: busybox:1.37.0
    command: ["sh", "-c", "sleep 30; touch /tmp/ok; sleep 100000"]
    healthcheck:
      test: ["CMD", "test", "-f", "/tmp/ok"]
      interval: 2s
      retries: 30
    restart: unless-stopped
  second:
    image: busybox:1.37.0
    command: ["sleep", "100000"]
    depends_on:
      first:
        condition: service_healthy
    restart: unless-stopped
YML
deploy recslow /tmp/recslow.yml
wait_app recslow running 60 && pass "recslow is running" || fail "recslow is $(app_state recslow)"
deploy recstopped /tmp/recstopped.yml
wait_app recstopped running 120 || note "recstopped is $(app_state recstopped)"

# --- interrupt: start a recreate, wait for the half state, then end Yard the given way ------------------------------------------------
interrupt() { # interrupt <slug> <stop|kill> <label>: leaves the notes of what was seen in $SEEN
  local slug=$1 how=$2 seen= i
  send POST "/api/yard/apps/$slug/recreate" >/dev/null
  for i in $(seq 120); do
    if [ -n "$(strays "$slug")" ] || { [ "$slug" = recstopped ] && docker ps --filter label=com.docker.compose.project=recstopped --filter label=com.docker.compose.service=first --format '{{.Status}}' | grep -q 'Up'; }; then seen=yes; break; fi
    sleep 0.25
  done
  SEEN="before $how: $(containers "$slug")"
  [ -n "$seen" ] || note "the half state did not show up within 30 s: $SEEN"
  docker "$how" yard >/dev/null
  SEEN="$SEEN | after $how of yard: $(containers "$slug")"
  note "$SEEN"
}
restart_yard() {
  docker start yard >/dev/null
  yard_up 120 || fail "Yard does not answer after it was started again"
  for i in $(seq 60); do [ -n "$(get /api/yard/apps 2>/dev/null)" ] && break; sleep 1; done
}

for how in stop kill; do
  echo "== $how while recslow is being recreated"
  since=$(now_ts)
  interrupt recslow "$how"
  restart_yard
  if wait_app recslow running 180 && [ "$(running_count recslow)" = 1 ]; then pass "$how: recslow is running again ($(containers recslow))"; else miss "$how: recslow is $(app_state recslow), containers: $(containers recslow)"; fi
  [ -z "$(strays recslow)" ] && pass "$how: no container of recslow is left under compose's temporary name" || miss "$how: stray left: $(strays recslow)"
  for _ in $(seq 60); do say "It finished restarting it when it started again." && break; sleep 1; done
  say "Yard was stopped while it was restarting" && say "It finished restarting it when it started again." && pass "$how: the activity feed says Yard finished restarting it" || miss "$how: no repair line in the feed: $(get '/api/yard/activity?limit=5' | jq -c '[.items[].title]')"
done

echo "== stop while an app that was stopped on purpose is being recreated"
send POST /api/yard/apps/recstopped/stop >/dev/null
wait_app recstopped stopped 60 || wait_app recstopped exited 30 || note "recstopped state: $(app_state recstopped)"
note "recstopped before: $(containers recstopped)"
since=$(now_ts)
interrupt recstopped stop
restart_yard
for _ in $(seq 60); do say "stays stopped" && break; sleep 1; done
sleep 5
[ "$(running_count recstopped)" = 0 ] && pass "recstopped is still stopped ($(containers recstopped))" || miss "recstopped runs after the repair: $(containers recstopped)"
[ -z "$(strays recstopped)" ] && pass "no stray container of recstopped" || miss "stray left: $(strays recstopped)"
say "was stopped before, so it stays stopped" && pass "the feed says it stays stopped" || miss "no 'stays stopped' line: $(get '/api/yard/activity?limit=5' | jq -c '[.items[].title]')"

[ "$failed" = 0 ] || exit 1
echo "Recreate repair: all checks passed"
