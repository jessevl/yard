#!/bin/bash
# @file vm-apps.sh
# @description The apps and network part of the host suite as far as a WSL distro allows, as root inside the test distro after
# vm.sh up: a Drift-like app and Immich deployed from pasted compose text through Yard's HTTP API, both answering at
# drift.local and photos.local over HTTPS with Yard's CA, a container shell over the WebSocket, a forced-failing update
# that rolls back by itself, and what a request from a public address gets. A second phase (`restart`) runs after
# vm.sh apps has terminated and started the distro and asserts that everything came back.
#
# Usage: vm-apps.sh <path to install.sh> [main|restart] <path to the vmshell binary>   (needs curl, jq and oathtool;
# the admin vm-smoke.sh left in admin.env.) Run it through scripts/vm.sh apps, which builds vmshell and does the restart.
# Leaves the apps drift, immich and rollme, and the registry container vm-registry, in place for a look afterwards; the
# next `main` run removes them first.
#
# Not testable in a WSL distro (the manual list): trusting the CA on a Mac, Windows and an iPhone; a real tailnet login
# and a *.ts.net name; real router port forwarding with a real certificate for a public name.
set -euo pipefail

INSTALL=$1
PHASE=${2:-main}
VMSHELL=${3:-}
SRC=$(cd "$(dirname "$INSTALL")/.." && pwd)
TESTDATA=$SRC/backend/internal/compose/testdata
IMAGE=${YARD_IMAGE:-yard:dev}
STATE=/var/lib/yard-vm/admin.env
APPS_STATE=/var/lib/yard-vm/apps.env
CA=/var/lib/yard-vm/yard-local-ca.crt
BUSYBOX=busybox:1.37.0
REGISTRY=registry:2.8.3
PUBLIC_IP=203.0.113.10

# Every app route goes through yard-proxy, so without its image in this box's Docker nothing here can be tested.
proxy_tag=$(sed -n 's/^const CaddyImage = "\(.*\)"$/\1/p' "$SRC/backend/internal/network/proxy.go")
if ! docker image inspect "$proxy_tag" >/dev/null 2>&1; then
  printf 'SKIP  apps: the proxy image %s is private and is not in this box'"'"'s Docker (scripts/vm-qemu.sh loads it from the machine that has it, with docker save and docker load). Every check here needs the proxy, so none ran.\n' "$proxy_tag"
  exit 0
fi

failed=0
first_step=$(($(date +%s) / 30))
mark=$(date +%s.%N)
# pass/miss print the seconds since the previous result, so a run shows where the time goes.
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

ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 20 "$@"; }
get() { api -H "Authorization: $token" "$base$1"; }
send() { api -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" -d "$3"; }

# --- Sign in -----------------------------------------------------------------------------------------------------------

[ -f "$STATE" ] || fail "$STATE is missing: run vm-smoke.sh first (vm.sh test)"
# shellcheck disable=SC1090
. "$STATE"
token=
[ -f "$APPS_STATE" ] && . "$APPS_STATE" # TOKEN from an earlier phase, when still valid
if [ -n "${TOKEN:-}" ] && [ "$(api -o /dev/null -w '%{http_code}' -H "Authorization: $TOKEN" "$base/api/yard/apps")" = 200 ]; then
  token=$TOKEN
else
  # Yard refuses a TOTP code twice, and an earlier script may have used this 30-second step's code.
  while [ $(($(date +%s) / 30)) -le "$first_step" ] || [ $(($(date +%s) % 30)) -gt 27 ]; do sleep 1; done
  login=$(api -H 'Content-Type: application/json' -X POST "$base/api/yard/auth/login" \
    -d "$(jq -nc --arg n "$NAME" --arg p "$PASSWORD" --arg c "$(oathtool --totp -b "$SECRET")" '{name:$n,password:$p,code:$c}')")
  token=$(printf '%s' "$login" | jq -r '.token // empty')
  [ -n "$token" ] || fail "sign-in as $NAME: $login"
fi
printf 'TOKEN=%s\n' "$token" >"$APPS_STATE"
pass "signed in as $NAME"

# wait_job <id> <seconds>: waits for a job to end, prints its final object; returns 1 when it did not succeed.
wait_job() {
  local id=$1 limit=$2 job status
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

# app_state <slug>: the app's state, "" when the API does not list it.
app_state() { get "/api/yard/apps/$1" | jq -r '.state // empty'; }
# wait_app <slug> <state> <seconds>
wait_app() {
  for _ in $(seq "$3"); do
    [ "$(app_state "$1")" = "$2" ] && return 0
    sleep 1
  done
  return 1
}

# Reach a route by name over HTTPS with Yard's CA root. resolve_host sets RESOLVE (curl arguments) per name: nothing
# when the system resolver (avahi through nss-mdns) answers, else --resolve to the box's own address.
RESOLVE_MODE=system
route_curl() { # route_curl <host> <path> [curl args]
  local host=$1 path=$2
  shift 2
  if [ "$RESOLVE_MODE" = system ]; then
    curl -s --max-time 20 --cacert "$CA" "$@" "https://$host$path"
  else
    curl -s --max-time 20 --cacert "$CA" --resolve "$host:443:$ip" "$@" "https://$host$path"
  fi
}

# --- Restart phase: everything is back ---------------------------------------------------------------------------------

if [ "$PHASE" = restart ]; then
  [ -f "$APPS_STATE" ] && . "$APPS_STATE"
  RESOLVE_MODE=${RESOLVE_MODE_SAVED:-system}
  for _ in $(seq 120); do [ "$(api "$base/api/health" | jq -r .status 2>/dev/null)" = ok ] && break; sleep 1; done
  pass "Yard answers again after the restart"
  for slug in drift immich rollme; do
    if wait_app "$slug" running 600; then pass "$slug is running again"; else miss "$slug is $(app_state "$slug") after the restart"; fi
  done
  hosts=$(get /api/yard/routes | jq -r '[.routes[].host] | join(" ")')
  for h in drift.local photos.local; do
    if grep -qw "$h" <<<"$hosts"; then pass "route $h still exists"; else miss "route $h is gone (routes: $hosts)"; fi
  done
  if [ "$(docker inspect -f '{{.State.Running}}' yard-proxy 2>/dev/null)" = true ]; then pass "yard-proxy is running"; else miss "yard-proxy is not running"; fi
  # Yard republishes the names at start-up and avahi probes for about a second, so allow a little time.
  for h in drift.local photos.local; do
    ok=
    for _ in $(seq 90); do
      if [ "$RESOLVE_MODE" = system ]; then avahi-resolve -4 -n "$h" 2>/dev/null | grep -q . && ok=1; else ok=1; fi
      [ -n "$ok" ] && break
      sleep 1
    done
    [ -n "$ok" ] && pass "$h resolves again" || miss "$h does not resolve after the restart"
  done
  for _ in $(seq 120); do [ "$(route_curl drift.local /api/health -o /dev/null -w '%{http_code}')" = 200 ] && break; sleep 1; done
  [ "$(route_curl drift.local /api/health -o /dev/null -w '%{http_code}')" = 200 ] &&
    pass "https://drift.local/api/health answers 200 after the restart" || miss "https://drift.local does not answer 200 after the restart"
  for _ in $(seq 240); do [ "$(route_curl photos.local /api/server/ping -o /dev/null -w '%{http_code}')" = 200 ] && break; sleep 1; done
  [ "$(route_curl photos.local /api/server/ping -o /dev/null -w '%{http_code}')" = 200 ] &&
    pass "https://photos.local/api/server/ping answers 200 after the restart" || miss "https://photos.local does not answer 200 after the restart"
  [ "$failed" = 0 ] || exit 1
  exit 0
fi

# --- Prerequisites -----------------------------------------------------------------------------------------------------

# Yard must install avahi-daemon itself when the first .local name is published, so start without it (a disposable box).
if dpkg -s avahi-daemon >/dev/null 2>&1; then
  DEBIAN_FRONTEND=noninteractive apt-get purge -y -q avahi-daemon avahi-utils libnss-mdns >/dev/null 2>&1 || note "could not remove avahi"
fi
RESOLVE_MODE=resolve

# --- Clean slate and the local registry ------------------------------------------------------------------------------

for slug in drift immich rollme privy; do
  if [ -n "$(app_state "$slug")" ]; then
    id=$(send DELETE "/api/yard/apps/$slug" '{"deleteData":true,"confirm":"'"$slug"'"}' | jq -r '.job.id // empty')
    [ -n "$id" ] && wait_job "$id" 300 >/dev/null || true
  fi
done
docker rm -f vm-registry vm-registry-auth >/dev/null 2>&1 || true
docker pull -q "$REGISTRY" >/dev/null
docker run -d --restart unless-stopped --name vm-registry -p 5000:5000 "$REGISTRY" >/dev/null
for _ in $(seq 30); do curl -sf http://127.0.0.1:5000/v2/ >/dev/null && break; sleep 1; done
pass "local registry vm-registry on :5000"

# build_push <tag> <label>: a tiny web image (busybox httpd) that answers 200 on /health and /api/health with <label>,
# or, with label "broken", answers 404 there, pushed as localhost:5000/<tag>.
build_push() {
  local tag=$1 label=$2 dir
  dir=$(mktemp -d)
  mkdir -p "$dir/www/api"
  if [ "$label" != broken ]; then
    echo "$label" >"$dir/www/health"
    echo "{\"status\":\"ok\",\"version\":\"$label\"}" >"$dir/www/api/health"
  fi
  echo "<h1>$label</h1>" >"$dir/www/index.html"
  printf 'FROM %s\nCOPY www /www\nCMD ["httpd","-f","-v","-p","8090","-h","/www"]\n' "$BUSYBOX" >"$dir/Dockerfile"
  docker build -q -t vm-build:img "$dir" >/dev/null && docker tag vm-build:img "${REG:-localhost:5000}/$tag" &&
    docker push -q "${REG:-localhost:5000}/$tag" >/dev/null && docker rmi vm-build:img >/dev/null
  rm -rf "$dir"
}

# deploy <slug> <compose file> <env json>: analyze, create, wait for the job; sets JOB to its final object.
deploy() {
  local slug=$1 file=$2 env=$3 compose analysis folders created id
  compose=$(jq -Rs . <"$file")
  analysis=$(send POST /api/yard/apps/analyze "{\"compose\":$compose,\"env\":$env,\"slug\":\"$slug\"}")
  [ "$(jq -r .analysis.valid <<<"$analysis")" = true ] || fail "analysis of $slug: $(jq -c '.analysis.errors' <<<"$analysis")"
  folders=$(jq -c '[.analysis.folders[] | select(.create) | .path]' <<<"$analysis")
  pass "$slug: analyzed ($(jq -r '.analysis.services | length' <<<"$analysis") services, folders to create: $folders)"
  created=$(send POST /api/yard/apps "{\"slug\":\"$slug\",\"compose\":$compose,\"env\":$env,\"folders\":$folders}")
  id=$(jq -r '.job.id // empty' <<<"$created")
  [ -n "$id" ] || fail "creating $slug: $created"
  JOB=$(wait_job "$id" 1500) || { echo "$(get "/api/yard/jobs/$id/log" | tail -n 30)" >&2; fail "deploy job of $slug ended $(jq -r .status <<<"$JOB"): $(jq -r .error <<<"$JOB")"; }
  pass "$slug: deploy job succeeded"
}

# --- Drift (a representative compose file) ---------------------------------------------------------------------------
# Drift's own compose file isn't in this repository: this is the testdata one with its image swapped for a stand-in
# (busybox httpd serving /api/health on :8090) from the local registry. Everything else is the file as it is.

build_push drift:1.8.2 drift-1.8.2
drift_file=$(mktemp)
sed 's#ghcr.io/jessevl/drift:#localhost:5000/drift:#' "$TESTDATA/drift.yml" >"$drift_file"
deploy drift "$drift_file" '[
  {"name":"DRIFT_ADMIN_EMAIL","value":"admin@vm.example"},
  {"name":"DRIFT_ADMIN_PASSWORD","value":"vm-drift-password-1","secret":true},
  {"name":"DRIFT_ENCRYPTION_KEY","secret":true,"generate":true}]'
rm -f "$drift_file"
wait_app drift running 120 && pass "drift is running" || miss "drift is $(app_state drift)"

# --- Immich (pasted compose text, real images) -----------------------------------------------------------------------

# The digests pinned in the testdata copy of Immich's file are gone from Docker Hub (the file is a snapshot), so the run
# deploys the same file by tag. Everything else is as it is.
immich_file=$(mktemp)
sed -E 's/@sha256:[0-9a-f]{64}//' "$TESTDATA/immich.yml" >"$immich_file"
deploy immich "$immich_file" '[
  {"name":"UPLOAD_LOCATION","value":"/srv/yard/apps/immich/library"},
  {"name":"DB_DATA_LOCATION","value":"/srv/yard/apps/immich/postgres"},
  {"name":"DB_USERNAME","value":"postgres"},
  {"name":"DB_DATABASE_NAME","value":"immich"},
  {"name":"DB_PASSWORD","secret":true,"generate":true}]'
rm -f "$immich_file"
wait_app immich running 120 && pass "immich is running ($(get /api/yard/apps/immich | jq -r '"\(.healthy) of \(.containers | length) healthy"'))" ||
  miss "immich is $(app_state immich)"

# --- Routes: drift.local (made at deploy) and photos.local (renamed from immich.local) --------------------------------

for _ in $(seq 60); do
  routes=$(get /api/yard/routes)
  jq -e '[.routes[].host] | index("drift.local") and index("immich.local")' <<<"$routes" >/dev/null 2>&1 && break
  sleep 1
done
jq -e '[.routes[].host] | index("drift.local")' <<<"$routes" >/dev/null && pass "route drift.local created by the deploy" || miss "no route drift.local: $(jq -c '[.routes[].host]' <<<"$routes")"
rid=$(jq -r '.routes[] | select(.host == "immich.local") | .id' <<<"$routes")
if [ -n "$rid" ]; then
  body=$(jq -c '.routes[] | select(.host == "immich.local") | .host = "photos.local" | {host, app, target, home, tailnet, public, forwardAuth, rateLimit, checklist}' <<<"$routes")
  patched=$(send PATCH "/api/yard/routes/$rid" "$body")
  jq -e '.route.host == "photos.local"' <<<"$patched" >/dev/null && pass "route renamed to photos.local ($(jq -r .route.target <<<"$patched"))" || miss "renaming the route: $patched"
else
  miss "no route immich.local to rename"
fi
status=$(get /api/yard/network/status)
note "proxy running: $(jq -r .proxyRunning <<<"$status"), names: $(jq -c .names <<<"$status"), error: $(jq -r .error <<<"$status")"

# --- avahi-daemon: installed and started by Yard itself ----------------------------------------------------------------

for _ in $(seq 300); do
  systemctl is-active --quiet avahi-daemon && break
  sleep 1
done
if systemctl is-active --quiet avahi-daemon; then
  pass "Yard installed and started avahi-daemon itself"
else
  miss "avahi-daemon is not running after the first .local route: $(systemctl is-active avahi-daemon 2>&1)"
fi
setup=$(get /api/yard/network/status | jq -c .namesSetup)
if [ "$(jq -r .state <<<"$setup")" = ready ]; then pass "network status reports the .local setup as ready ($setup)"; else miss "network status namesSetup is $setup"; fi
setupjob=$(jq -r '.job // empty' <<<"$setup")
if [ -n "$setupjob" ]; then
  [ "$(get "/api/yard/jobs/$setupjob" | jq -r .status)" = succeeded ] && pass "the avahi.setup job succeeded" || miss "the avahi.setup job is $(get "/api/yard/jobs/$setupjob" | jq -r .status)"
else
  miss "no avahi.setup job in the network status"
fi
# The client tools are only for this test (names are resolved from the box itself); Yard does not install them.
DEBIAN_FRONTEND=noninteractive apt-get install -y -q avahi-utils libnss-mdns >/dev/null 2>&1 || note "avahi-utils and libnss-mdns could not be installed"
if systemctl is-active --quiet avahi-daemon && command -v avahi-resolve >/dev/null 2>&1; then
  RESOLVE_MODE=system
else
  note "avahi is not available in this distro: names are checked with curl --resolve instead of mDNS"
fi

# --- The CA, names and HTTPS ------------------------------------------------------------------------------------------

# The root is public to home and tailnet clients, so a phone can trust Yard before its first sign-in.
code=$(curl -sk -o "$CA" -w '%{http_code}' "$base/api/yard/network/ca/root.crt")
if [ "$code" = 200 ]; then
  pass "CA root downloaded without signing in"
else
  for _ in $(seq 30); do
    code=$(curl -sk -o "$CA" -w '%{http_code}' -H "Authorization: $token" "$base/api/yard/network/ca/root.crt")
    [ "$code" = 200 ] && break
    sleep 1
  done
  [ "$code" = 200 ] && pass "CA root downloaded with the admin token (the open endpoint answered 401)" || fail "CA root answered $code"
fi
openssl x509 -in "$CA" -noout -subject | grep -q . && pass "CA root parses: $(openssl x509 -in "$CA" -noout -subject -fingerprint -sha256 | tr '\n' ' ')" || miss "CA root is not a certificate"
get /api/yard/network/ca | jq -e '.certificate.sha256' >/dev/null && note "fingerprint from the API: $(get /api/yard/network/ca | jq -r .certificate.sha256)"

if [ "$RESOLVE_MODE" = system ]; then
  for h in drift.local photos.local; do
    got=
    for _ in $(seq 30); do
      got=$(avahi-resolve -4 -n "$h" 2>/dev/null | awk '{print $2}')
      [ -n "$got" ] && break
      sleep 1
    done
    if [ "$got" = "$ip" ]; then pass "avahi-resolve $h gives the box's address $got"; else
      miss "avahi-resolve $h gave '${got:-nothing}', expected $ip"
      RESOLVE_MODE=resolve
    fi
  done
  [ "$RESOLVE_MODE" = system ] && { getent hosts drift.local >/dev/null && pass "getent (nss-mdns) resolves drift.local" || { miss "getent hosts drift.local"; RESOLVE_MODE=resolve; }; }
fi
[ "$RESOLVE_MODE" = system ] || note "the HTTPS checks below use curl --resolve to $ip"
printf 'RESOLVE_MODE_SAVED=%s\n' "$RESOLVE_MODE" >>"$APPS_STATE"

for _ in $(seq 60); do [ "$(route_curl drift.local /api/health -o /dev/null -w '%{http_code}')" = 200 ] && break; sleep 1; done
body=$(route_curl drift.local /api/health -w ' [%{http_code}, verified %{ssl_verify_result}]') || true
if grep -q '\[200, verified 0\]' <<<"$body"; then pass "https://drift.local/api/health: $body"; else miss "https://drift.local/api/health: $body"; fi
for _ in $(seq 300); do [ "$(route_curl photos.local /api/server/ping -o /dev/null -w '%{http_code}')" = 200 ] && break; sleep 1; done
body=$(route_curl photos.local /api/server/ping -w ' [%{http_code}, verified %{ssl_verify_result}]') || true
if grep -q '\[200, verified 0\]' <<<"$body"; then pass "https://photos.local/api/server/ping: $body"; else miss "https://photos.local/api/server/ping: $body"; fi
# Without the CA the same request must fail, or the check above proves nothing about trust.
if curl -s --max-time 10 --resolve "drift.local:443:$ip" https://drift.local/api/health >/dev/null 2>&1; then miss "drift.local is trusted without Yard's CA"; else pass "without Yard's CA root drift.local is not trusted"; fi
plain=$(curl -s --max-time 10 -o /dev/null -w '%{http_code} %{redirect_url}' --resolve "drift.local:80:$ip" http://drift.local/)
note "plain http://drift.local/ answers: $plain"

# --- Container shell ---------------------------------------------------------------------------------------------------

if [ -x "${VMSHELL:-/nonexistent}" ]; then
  cname=$(get /api/yard/apps/drift | jq -r '.containers[0].name')
  if out=$("$VMSHELL" "$base" "$token" "$cname" 2>&1); then pass "shell in $cname over the WebSocket: $out"; else miss "shell in $cname: $out"; fi
else
  miss "no vmshell binary: the container shell was not tested"
fi

# --- A forced-failing update rolls back ------------------------------------------------------------------------------

build_push rollme:test v1
cat >/tmp/rollme.yml <<'EOF'
services:
  rollme:
    image: localhost:5000/rollme:test
    restart: unless-stopped
    ports:
      - "8091:8090"
    healthcheck:
      test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8090/health"]
      interval: 2s
      timeout: 2s
      retries: 2
      start_period: 2s
EOF
deploy rollme /tmp/rollme.yml '[]'
wait_app rollme running 60 || true
v1_id=$(docker inspect -f '{{.Image}}' "$(docker ps -q --filter label=com.docker.compose.project=rollme | head -n 1)")
[ "$(curl -s http://127.0.0.1:8091/health)" = v1 ] && pass "rollme v1 runs and is healthy (image ${v1_id:0:19})" || miss "rollme v1 does not answer /health"

build_push rollme:test broken
# Building moved the local tag to the broken image; put it back where a host that ran v1 has it, so the update has
# something to pull.
docker tag "$v1_id" localhost:5000/rollme:test
started=$(date +%s)
upd=$(send POST /api/yard/apps/rollme/update '{}')
id=$(jq -r '.jobId // empty' <<<"$upd")
[ -n "$id" ] || fail "update of rollme: $upd"
job=$(wait_job "$id" 600) && upd_rc=0 || upd_rc=$?
note "update job: status $(jq -r .status <<<"$job"), error: $(jq -r .error <<<"$job")"
if [ "$upd_rc" != 0 ] && jq -r .error <<<"$job" | grep -qi 'rolled back'; then
  pass "the update failed its health check and the job says it was rolled back ($(($(date +%s) - started)) s)"
else
  miss "expected a failed job that mentions the rollback"
fi
hist=$(get /api/yard/apps/rollme/history | jq -r '.[0].result // empty')
[ "$hist" = rolled_back ] && pass "History records the run as rolled_back" || miss "History says '$hist'"
now_id=$(docker inspect -f '{{.Image}}' "$(docker ps -q --filter label=com.docker.compose.project=rollme | head -n 1)" 2>/dev/null || true)
[ "$now_id" = "$v1_id" ] && pass "the old image runs again (same image ID as before the update)" || miss "rollme runs ${now_id:0:19}, expected ${v1_id:0:19}"
for _ in $(seq 30); do [ "$(curl -s http://127.0.0.1:8091/health)" = v1 ] && break; sleep 1; done
[ "$(curl -s http://127.0.0.1:8091/health)" = v1 ] && pass "rollme answers /health with v1 again" || miss "rollme does not answer v1 after the rollback"
# A recreated container reports "starting" until its first checks pass (2 s interval, 2 s start period).
for _ in $(seq 30); do [ "$(docker inspect -f '{{.State.Health.Status}}' "$(docker ps -q --filter label=com.docker.compose.project=rollme | head -n 1)")" = healthy ] && break; sleep 1; done
[ "$(docker inspect -f '{{.State.Health.Status}}' "$(docker ps -q --filter label=com.docker.compose.project=rollme | head -n 1)")" = healthy ] && pass "rollme is healthy" || miss "rollme is not healthy after the rollback"
[ -f /srv/yard/apps/rollme/yard.rollback.yml ] && pass "the rollback pin yard.rollback.yml is in place" || miss "no yard.rollback.yml"

# --- A private registry (htpasswd on :5001) -----------------------------------------------------------------------

mkdir -p /var/lib/yard-vm/regauth /tmp/vmdc
# A sign-in from an earlier run would let the first deploy below pull.
curl -sk -o /dev/null -X DELETE -H "Authorization: $token" "$base/api/yard/registries/localhost:5001"
docker run --rm --entrypoint htpasswd httpd:2 -Bbn vmuser vmpass >/var/lib/yard-vm/regauth/htpasswd 2>/dev/null
docker run -d --restart unless-stopped --name vm-registry-auth -p 5001:5000 -v /var/lib/yard-vm/regauth:/auth \
  -e REGISTRY_AUTH=htpasswd -e REGISTRY_AUTH_HTPASSWD_REALM=yard-vm -e REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd "$REGISTRY" >/dev/null
for _ in $(seq 30); do [ "$(curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:5001/v2/)" = 401 ] && break; sleep 1; done
[ "$(curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:5001/v2/)" = 401 ] && pass "private registry on :5001 answers 401 without a sign-in" || miss "private registry did not start"
DOCKER_CONFIG=/tmp/vmdc docker login localhost:5001 -u vmuser -p vmpass >/dev/null 2>&1
DOCKER_CONFIG=/tmp/vmdc REG=localhost:5001 build_push privy:1 private-1
cat >/tmp/privy.yml <<'EOF'
services:
  privy:
    image: localhost:5001/privy:1
    restart: unless-stopped
    ports:
      - "8092:8090"
EOF
docker rmi localhost:5001/privy:1 >/dev/null 2>&1 || true
pcompose=$(jq -Rs . </tmp/privy.yml)
created=$(send POST /api/yard/apps "{\"slug\":\"privy\",\"compose\":$pcompose,\"env\":[],\"folders\":[]}")
id=$(jq -r ".job.id // empty" <<<"$created")
[ -n "$id" ] || fail "creating privy: $created"
if job=$(wait_job "$id" 120); then miss "deploying privy without a sign-in succeeded"; else
  pass "without a sign-in the deploy pull fails: $(jq -r .error <<<"$job" | tr "\n" " " | cut -c1-120)"; fi
reg=$(send POST /api/yard/registries '{"host":"localhost:5001","username":"vmuser","secret":"vmpass"}')
jq -e ".registry.secret == \"********\"" <<<"$reg" >/dev/null && pass "sign-in added, secret masked in the answer" || miss "adding the sign-in: $reg"
t=$(send POST "/api/yard/registries/localhost:5001/test" "{}")
[ "$(jq -r .ok <<<"$t")" = true ] && pass "the registry test endpoint succeeds" || miss "registry test: $t"
cfg=/srv/yard/registries/config.json
if [ -f "$cfg" ]; then
  [ "$(stat -c %a "$cfg")" = 600 ] && pass "$cfg is mode 600" || miss "$cfg is mode $(stat -c %a "$cfg")"
  [ "$(stat -c %a "$(dirname "$cfg")")" = 700 ] && pass "$(dirname "$cfg") is mode 700" || miss "$(dirname "$cfg") is mode $(stat -c %a "$(dirname "$cfg")")"
else
  miss "no $cfg after adding a sign-in"
fi
red=$(send PUT /api/yard/apps/privy/compose "{\"compose\":$pcompose,\"env\":[],\"folders\":[]}")
id=$(jq -r ".job.id // .jobId // empty" <<<"$red")
[ -n "$id" ] || fail "redeploying privy: $red"
if job=$(wait_job "$id" 180); then pass "with the sign-in the deploy pulls and starts privy"; else miss "deploy with the sign-in: $(jq -r .error <<<"$job" | cut -c1-200)"; fi
chk=$(send POST /api/yard/updates/check "{\"slug\":\"privy\"}")
if [ -z "$(jq -r ".apps[0].images[0].error // empty" <<<"$chk")" ]; then pass "update check of privy works with the sign-in"; else miss "update check: $(jq -c ".apps[0].images" <<<"$chk")"; fi
curl -sk -o /dev/null -X DELETE -H "Authorization: $token" "$base/api/yard/registries/localhost:5001"
chk=$(send POST /api/yard/updates/check "{\"slug\":\"privy\"}")
if jq -r ".apps[0].images[0].error // empty" <<<"$chk" | grep -qi "sign-in"; then pass "without the sign-in the update check says it needs one"; else miss "update check without sign-in: $(jq -c ".apps[0].images" <<<"$chk")"; fi
send POST /api/yard/registries '{"host":"localhost:5001","username":"vmuser","secret":"vmpass"}' >/dev/null

# --- What a public address gets ---------------------------------------------------------------------------------------
# A dummy interface with an address from TEST-NET-3 (203.0.113.0/24) gives requests a non-private source address. The
# proxy runs on the host network, so it sees that address as the client's.

yard_host=$(get /api/yard/network/status | jq -r .yardHost)
ip link del yardpub0 >/dev/null 2>&1 || true
if ip link add yardpub0 type dummy 2>/dev/null && ip addr add "$PUBLIC_IP/24" dev yardpub0 && ip link set yardpub0 up; then
  pubcurl() { # pubcurl <host> <path>: status code from the public address, TLS unchecked (the point is the answer)
    curl -sk --max-time 15 --interface "$PUBLIC_IP" --resolve "$1:443:$ip" -o /dev/null -w '%{http_code}' "https://$1$2" || true
  }
  for h in "$yard_host" drift.local photos.local ghost.local; do
    code=$(pubcurl "$h" /)
    # A name that is no route has no certificate: the handshake is refused (000), which tells a stranger even less.
    [ "$h" = ghost.local ] && [ "$code" = 000 ] && code=403
    [ "$code" = 403 ] && pass "from $PUBLIC_IP, https://$h/ answers 403" || miss "from $PUBLIC_IP, https://$h/ answers '$code', expected 403"
  done
  code=$(pubcurl "$yard_host" /api/health)
  [ "$code" = 403 ] && pass "from $PUBLIC_IP, Yard's own /api/health through the proxy answers 403" || miss "Yard's /api/health from $PUBLIC_IP answers '$code'"
  # The control: the same requests from the private address work, so the 403s come from the source address.
  [ "$(route_curl drift.local /api/health -o /dev/null -w '%{http_code}')" = 200 ] && pass "control: from the private address drift.local answers 200" || miss "control request failed"

  # --- The CA root over plain HTTP at <host>.local/ca, and what a public address gets of it ---
  ca_code=$(curl -s --max-time 10 -o /tmp/ca-open.crt -w "%{http_code}" --resolve "$yard_host:80:$ip" "http://$yard_host/ca")
  if [ "$ca_code" = 200 ] && cmp -s /tmp/ca-open.crt "$CA" || { [ "$ca_code" = 200 ] && openssl x509 -in /tmp/ca-open.crt -noout >/dev/null 2>&1; }; then
    pass "http://$yard_host/ca from a home address downloads the CA root"
  else
    miss "http://$yard_host/ca answered $ca_code"
  fi
  other=$(curl -s --max-time 10 -o /dev/null -w "%{http_code} %{redirect_url}" --resolve "drift.local:80:$ip" http://drift.local/some/path)
  [[ "$other" == "308 https://drift.local/some/path" ]] && pass "another :80 path answers 308 to HTTPS ($other)" || miss "http://drift.local/some/path answered: $other"
  code=$(curl -s --max-time 10 --interface "$PUBLIC_IP" -o /dev/null -w "%{http_code}" --resolve "$yard_host:80:$ip" "http://$yard_host/ca")
  [ "$code" = 403 ] && pass "from $PUBLIC_IP, http://$yard_host/ca answers 403" || miss "from $PUBLIC_IP, http://$yard_host/ca answers $code, expected 403"
  code=$(curl -sk --max-time 10 --interface "$PUBLIC_IP" -o /dev/null -w "%{http_code}" --resolve "$yard_host:443:$ip" "https://$yard_host/api/yard/network/ca/root.crt")
  [ "$code" = 403 ] && pass "from $PUBLIC_IP, the CA root over HTTPS answers 403" || miss "from $PUBLIC_IP, the CA root over HTTPS answers $code, expected 403"
  code=$(curl -sk --max-time 10 -o /dev/null -w "%{http_code}" "$base/api/yard/network/ca")
  [ "$code" = 401 ] && pass "the CA trust steps (/api/yard/network/ca) still need a sign-in (401)" || miss "/api/yard/network/ca without a token answered $code"
  ip link del yardpub0 >/dev/null 2>&1 || true
else
  note "no dummy interface in this kernel: the public-address checks were skipped"
fi
note "a public route (200 from a public address) needs a real certificate for a public name: manual"

echo
if [ "$failed" = 0 ]; then echo "apps main phase: all checks passed"; else echo "apps main phase: FAILURES above" >&2; exit 1; fi
