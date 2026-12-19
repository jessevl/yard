#!/bin/bash
# @file vm-ui.sh
# @description Acceptance run for the Docker pages backend (docs/api/docker-pages.md) against the real engine, the Apps
# additions (ignoring an unmanaged container, the settings round trip, a route's Public/Tailnet switch, the logs
# download), the audit filters and the built UI's new routes, as root inside the test distro after vm.sh up.
#
# Usage: vm-ui.sh <path to install.sh> <section>... [-- <transfer folder>]   Sections: docker, apps, audit, spa, edits.
# Everything it creates is named uitest-* and removed again; the demo state stays as it was. It never prunes images
# that are not its own (an unused-image prune would take yard:a and the demo images with it on this box).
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
mkdir -p "$XFER"
exec 9>/var/lib/yard-vm/ui.lock
flock 9
failed=0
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

# --- helpers ---------------------------------------------------------------------------------------------------------------

DOCKER_SOCK=/var/run/docker.sock
engine() { curl -s --unix-socket "$DOCKER_SOCK" "http://localhost$1"; }
layers_size() { engine /system/df | jq '.LayersSize'; }
cache_reclaimable() { engine /system/df | jq '[.BuildCache[]? | select(.InUse == false) | .Size] | add // 0'; }
# status <method> <path> [body]: the HTTP status on stdout, the body left in $BODY (call it as `status ... >$CODEF`, not in a subshell)
BODY=
CODE=
status() {
  local out nl=$'\n'
  out=$(api -w "${nl}%{http_code}" -H "Authorization: $token" -H 'Content-Type: application/json' -X "$1" "$base$2" ${3:+-d "$3"})
  BODY=${out%"$nl"*}
  CODE=${out##*"$nl"}
}
expect() { # expect <description> <code> <method> <path> [body]: passes when the status is the one asked for
  local d=$1 want=$2
  shift 2
  status "$@"
  if [ "$CODE" = "$want" ]; then pass "$d ($want)"; else miss "$d: wanted $want, got $CODE: $(printf '%s' "$BODY" | head -c 300)"; fi
}
body_has() { printf '%s' "$BODY" | grep -qi -- "$1"; }
audit_has() { # audit_has <action> <target substring>: a record exists
  get "/api/yard/audit?limit=200&action=$1" | jq -e --arg t "$2" '[.items[] | select(.target | contains($t))] | length > 0' >/dev/null
}
mkimg() { printf 'FROM scratch\nLABEL uitest=%s\n' "$2" | docker build -q -t "$1" - >/dev/null; } # a layer-less image, free in disk
imgid() { docker image inspect -f '{{.Id}}' "$1"; }
exists_img() { docker image inspect "$1" >/dev/null 2>&1; }
exists_vol() { docker volume inspect "$1" >/dev/null 2>&1; }
exists_net() { docker network inspect "$1" >/dev/null 2>&1; }
exists_ctr() { docker inspect "$1" >/dev/null 2>&1; }

cleanup_docker() {
  docker rm -f uitest-user uitest-stop uitest-stop2 uitest-vuser uitest-netuser >/dev/null 2>&1 || true
  docker rmi -f uitest/unused:1 uitest/multi:1 uitest/multi:2 uitest/inuse:1 uitest/own:1 ghcr.io/jessevl/yard:uitest-own uitest/dang:1 uitest/cache:1 >/dev/null 2>&1 || true
  docker volume rm uitest-vol1 uitest-vol2 uitest-vol3 uitest-vol4 >/dev/null 2>&1 || true
  docker network rm uitest-net1 uitest-net2 uitest-net3 >/dev/null 2>&1 || true
}

# --- Docker pages -----------------------------------------------------------------------------------------------------------

sec_docker() {
  cleanup_docker
  local id r n tok mv rb want before after

  # Images: an unused one goes, with its audit record.
  mkimg uitest/unused:1 unused
  id=$(imgid uitest/unused:1)
  r=$(get "/api/yard/docker/images/$id")
  [ "$(jq -r '.removable' <<<"$r")" = true ] && pass "image detail: the unused image says removable" || miss "image detail: $(jq -c '{removable,blocked}' <<<"$r")"
  expect "remove an unused image" 200 DELETE "/api/yard/docker/images/$id"
  exists_img uitest/unused:1 && miss "the unused image is still there" || pass "the unused image is gone from the engine"
  audit_has docker.image.remove uitest/unused && pass "audit: docker.image.remove names the image" || miss "no audit record for the image removal"

  # One tag of an image with two.
  mkimg uitest/multi:1 multi
  docker tag uitest/multi:1 uitest/multi:2
  id=$(imgid uitest/multi:1)
  expect "remove one tag of a two-tag image" 200 DELETE "/api/yard/docker/images/$id?tag=$(q uitest/multi:1)"
  if exists_img uitest/multi:2 && ! exists_img uitest/multi:1; then pass "only the named tag went; the image still has uitest/multi:2"; else miss "tag removal went wrong"; fi
  expect "a tag the image does not have is 404" 404 DELETE "/api/yard/docker/images/$id?tag=$(q uitest/nothere:9)"
  expect "removing the last name deletes the image" 200 DELETE "/api/yard/docker/images/$id"
  exists_img uitest/multi:2 && miss "multi:2 survived a full removal" || pass "the image is gone once its last tag went"

  # An image a container was created from: 409 naming the container.
  mkimg uitest/inuse:1 inuse
  docker create --name uitest-user --entrypoint /x uitest/inuse:1 >/dev/null
  id=$(imgid uitest/inuse:1)
  expect "an in-use image is refused" 409 DELETE "/api/yard/docker/images/$id"
  body_has uitest-user && pass "the refusal names the container (uitest-user)" || miss "409 text does not name the container: $BODY"
  exists_img uitest/inuse:1 && pass "the in-use image is untouched" || miss "the in-use image was removed"
  docker rm uitest-user >/dev/null

  # Yard's own image (by name) is never removed or pruned; a rollback image is kept by the preview.
  mkimg uitest/own:1 own
  docker tag uitest/own:1 ghcr.io/jessevl/yard:uitest-own
  id=$(imgid uitest/own:1)
  expect "Yard's own image name is refused" 403 DELETE "/api/yard/docker/images/$id"
  r=$(get "/api/yard/docker/images/prunable?dangling=false")
  jq -e '[.items[].name] | map(select(contains("jessevl/yard"))) | length == 0' <<<"$r" >/dev/null && pass "images/prunable never lists Yard's own image" || miss "prunable lists Yard's image"
  jq -e '[.kept[].name] | map(select(contains("jessevl/yard"))) | length > 0' <<<"$r" >/dev/null && pass "images/prunable keeps Yard's own image, with a reason" || miss "kept does not mention Yard's image: $(jq -c '.kept' <<<"$r" | head -c 300)"
  rb=$(get /api/yard/docker/images | jq -r '[(.images // .items // .)[] | select((.rollbackFor // []) | length > 0)] | length')
  note "images that an app can roll back to: $rb"
  if [ "$rb" -gt 0 ]; then
    jq -e '[.kept[].reason] | map(select(test("roll back"; "i"))) | length > 0' <<<"$r" >/dev/null && pass "images/prunable keeps an app's rollback image, saying why" ||
      note "no rollback image is unused right now (in use, or tagged elsewhere): kept=$(jq -c '[.kept[].reason]' <<<"$r" | head -c 300)"
  fi
  docker rmi ghcr.io/jessevl/yard:uitest-own uitest/own:1 >/dev/null

  # Prune: untagged images only (dangling=true). Compare what the answer says with the engine's own numbers.
  # Built without a tag: the containerd image store keeps no dangling image when a tag moves to a newer build.
  printf 'FROM busybox:1.37.0\nRUN echo one && head -c 20000000 /dev/urandom >/f\n' | docker build -q - >/dev/null
  want=$(docker images -f dangling=true -q --no-trunc | sed 's/^sha256://' | sort -u | tr '\n' ' ')
  r=$(get "/api/yard/docker/images/prunable")
  jq -e '.items | length > 0' <<<"$r" >/dev/null && pass "images/prunable lists the untagged image ($(jq '.items | length' <<<"$r") items, $(jq '.size' <<<"$r") bytes)" || miss "prunable is empty: $r"
  [ "$(jq -r '[.items[].id | sub("^sha256:"; "")] | sort | join(" ")' <<<"$r") " = "$want" ] && pass "the preview is exactly the engine's untagged images" ||
    note "preview ids differ from 'docker images -f dangling=true' (in-use or kept ones are left out): $(jq -c '[.items[].id[0:19]]' <<<"$r")"
  before=$(layers_size)
  expect "prune untagged images" 200 POST /api/yard/docker/images/prune '{"dangling":true}'
  after=$(layers_size)
  n=$(jq -r '.freed' <<<"$BODY")
  note "freed says $n bytes; the engine's layer total went from $before to $after ($((before - after)))"
  if [ "$n" -gt 15000000 ] && [ $((before - after)) -ge $((n * 8 / 10)) ] && [ $((before - after)) -le $((n * 12 / 10)) ]; then pass "prune frees what it says (within 20% of the engine's layer total)"; else miss "freed $n against engine delta $((before - after))"; fi
  [ -z "$(docker images -f dangling=true -q)" ] && pass "no untagged image is left" || note "untagged images left: $(docker images -f dangling=true -q | tr '\n' ' ') (in use or kept)"
  audit_has docker.image.prune docker:images && pass "audit: docker.image.prune" || miss "no audit record for the image prune"

  # Volumes.
  for v in 1 2 3 4; do docker volume create uitest-vol$v >/dev/null; done
  docker create --name uitest-vuser -v uitest-vol2:/d busybox:1.37.0 true >/dev/null
  expect "volume remove without a token is refused" 400 DELETE /api/yard/docker/volumes/uitest-vol1 '{}'
  exists_vol uitest-vol1 && pass "the volume is still there" || miss "the volume went without a token"
  expect "volume remove with a made-up token is refused" 400 DELETE /api/yard/docker/volumes/uitest-vol1 '{"confirm":"nonsense"}'
  expect "a wrongly typed name gets no token" 400 POST /api/yard/docker/volumes/uitest-vol1/remove-confirmation '{"typed":"uitest-vol"}'
  expect "the typed name gets a token" 200 POST /api/yard/docker/volumes/uitest-vol1/remove-confirmation '{"typed":"uitest-vol1"}'
  tok=$(jq -r .token <<<"$BODY")
  expect "a token for vol1 does not remove vol3" 400 DELETE /api/yard/docker/volumes/uitest-vol3 "{\"confirm\":\"$tok\"}"
  exists_vol uitest-vol3 && pass "vol3 survived the other volume's token" || miss "vol3 was removed with vol1's token"
  expect "the token removes the volume once" 200 DELETE /api/yard/docker/volumes/uitest-vol1 "{\"confirm\":\"$tok\"}"
  exists_vol uitest-vol1 && miss "vol1 is still there" || pass "vol1 is gone from the engine"
  docker volume create uitest-vol1 >/dev/null
  expect "the spent token is refused the second time" 400 DELETE /api/yard/docker/volumes/uitest-vol1 "{\"confirm\":\"$tok\"}"
  exists_vol uitest-vol1 && pass "the new vol1 is untouched" || miss "vol1 was removed with a spent token"
  audit_has docker.volume.remove volume:uitest-vol1 && pass "audit: docker.volume.remove" || miss "no audit record for the volume removal"
  expect "an in-use volume gets no token" 409 POST /api/yard/docker/volumes/uitest-vol2/remove-confirmation '{"typed":"uitest-vol2"}'
  body_has uitest-vuser && pass "and the refusal names the container" || miss "409 text: $BODY"
  mv=$(docker volume ls -q -f label=com.docker.compose.project=immich | head -1)
  if [ -n "$mv" ]; then
    expect "a managed app's volume ($mv) gets no token (a container mounts it, so 409 comes before the managed-app 403)" 409 POST "/api/yard/docker/volumes/$mv/remove-confirmation" "{\"typed\":\"$mv\"}"
    expect "and cannot be removed with a made-up token" 409 DELETE "/api/yard/docker/volumes/$mv" '{"confirm":"nonsense"}'
    exists_vol "$mv" && pass "the managed volume is untouched" || miss "$mv was removed"
  else note "this box has no volume of the immich project: the managed-volume checks need the Ubuntu demo box"; fi

  # Volumes prune: only the reviewed names.
  r=$(get /api/yard/docker/volumes/prunable)
  jq -e '[.items[].name] | (index("uitest-vol3") != null and index("uitest-vol4") != null and index("uitest-vol2") == null)' <<<"$r" >/dev/null && pass "volumes/prunable lists vol3 and vol4, not the mounted vol2" || miss "prunable names: $(jq -c '[.items[].name]' <<<"$r")"
  expect "a wrong phrase gets no prune token" 400 POST /api/yard/docker/volumes/prune-confirmation '{"typed":"delete"}'
  expect "volumes/prune without a token is refused" 400 POST /api/yard/docker/volumes/prune '{"names":["uitest-vol3"]}'
  expect "volumes/prune without names is refused" 400 POST /api/yard/docker/volumes/prune '{"names":[],"confirm":"x"}'
  expect "the phrase gets a prune token" 200 POST /api/yard/docker/volumes/prune-confirmation '{"typed":"delete volumes"}'
  tok=$(jq -r .token <<<"$BODY")
  expect "prune only the reviewed names (vol3, mounted vol2, a managed volume)" 200 POST /api/yard/docker/volumes/prune "$(jq -nc --arg t "$tok" --arg m "${mv:-none}" '{names:["uitest-vol3","uitest-vol2",$m],confirm:$t}')"
  exists_vol uitest-vol3 && miss "vol3 was reviewed and should be gone" || pass "vol3 was removed"
  exists_vol uitest-vol4 && pass "vol4 was not in the reviewed list and is untouched" || miss "vol4 was removed without being reviewed"
  exists_vol uitest-vol2 && pass "the mounted vol2 is untouched" || miss "vol2 was removed"
  [ -z "${mv:-}" ] || { exists_vol "$mv" && pass "the managed app's volume is untouched" || miss "$mv was pruned"; }
  jq -e '(.skipped | length) >= 1 and (.removed | map(.name) == ["uitest-vol3"])' <<<"$BODY" >/dev/null && pass "the answer lists vol3 as removed and the others as skipped" || miss "prune answer: $(printf '%s' "$BODY" | head -c 300)"
  audit_has docker.volume.prune docker:volumes && pass "audit: docker.volume.prune" || miss "no audit record for the volume prune"

  # Networks.
  docker network create uitest-net1 >/dev/null
  docker network create uitest-net2 >/dev/null
  docker run -d --name uitest-netuser --network uitest-net2 busybox:1.37.0 sleep 1d >/dev/null
  expect "remove an empty network" 200 DELETE /api/yard/docker/networks/uitest-net1
  exists_net uitest-net1 && miss "net1 is still there" || pass "net1 is gone from the engine"
  expect "a network with an endpoint is refused" 409 DELETE /api/yard/docker/networks/uitest-net2
  body_has uitest-netuser && pass "and names the container" || miss "409 text: $BODY"
  exists_net uitest-net2 && pass "net2 is untouched" || miss "net2 was removed"
  for b in bridge host none; do
    expect "built-in network $b is refused" 403 DELETE "/api/yard/docker/networks/$b"
    exists_net $b && pass "$b still exists" || miss "$b is gone"
  done
  audit_has docker.network.remove network:uitest-net1 && pass "audit: docker.network.remove" || miss "no audit record for the network removal"
  docker network create uitest-net3 >/dev/null
  r=$(get /api/yard/docker/networks/prunable)
  if jq -e '(.items | length > 0) and (.items | all(.name | startswith("uitest-")))' <<<"$r" >/dev/null; then
    expect "prune networks (only uitest-net3 is a candidate)" 200 POST /api/yard/docker/networks/prune
    exists_net uitest-net3 && miss "net3 is still there" || pass "net3 was pruned"
    exists_net uitest-net2 && pass "the network with an endpoint stayed" || miss "net2 was pruned"
    audit_has docker.network.prune docker:networks && pass "audit: docker.network.prune" || miss "no audit record for the network prune"
  else
    miss "networks/prunable has candidates besides uitest-*: $(jq -c '[.items[].name]' <<<"$r"); not pruning"
  fi
  jq -e '[.kept[].name] | map(select(test("_default$"))) | length > 0' <<<"$r" >/dev/null && pass "networks/prunable keeps the apps' compose networks" || note "kept: $(jq -c '[.kept[].name]' <<<"$r")"
  docker rm -f uitest-netuser >/dev/null

  # Containers.
  docker create --name uitest-stop busybox:1.37.0 true >/dev/null
  expect "a stopped standalone container is removable" 200 DELETE /api/yard/containers/uitest-stop
  exists_ctr uitest-stop && miss "uitest-stop is still there" || pass "the container is gone from the engine"
  audit_has container.remove container:uitest-stop && pass "audit: container.remove" || miss "no audit record for the container removal"
  expect "a running container is refused" 409 DELETE /api/yard/containers/standalone
  local mc
  mc=$(get /api/yard/apps | jq -r '[.apps[] | select(.managed == true) | .slug] | .[]' | while read -r s; do docker ps -a --filter "label=com.docker.compose.project=$s" --format '{{.Names}} {{.Label "com.docker.compose.project"}}' | head -1; done | head -1)
  if [ -n "$mc" ]; then
    expect "a managed app's container (${mc% *}) is refused" 409 DELETE "/api/yard/containers/${mc% *}"
    body_has "${mc#* }" && pass "and the message names the app" || miss "409 text: $BODY"
    exists_ctr "${mc% *}" && pass "${mc% *} is untouched" || miss "${mc% *} was removed"
  else note "this box has no managed app container: those checks need the Ubuntu demo box"; fi
  expect "Yard's own container is refused" 403 DELETE /api/yard/containers/yard
  expect "Yard's proxy is refused" 403 DELETE /api/yard/containers/yard-proxy
  docker create --name uitest-stop2 busybox:1.37.0 true >/dev/null
  r=$(get /api/yard/docker/containers/prunable)
  if jq -e '(.items | length > 0) and (.items | all(.name | startswith("uitest-")))' <<<"$r" >/dev/null; then
    expect "prune stopped containers (only uitest-stop2 is a candidate)" 200 POST /api/yard/docker/containers/prune
    exists_ctr uitest-stop2 && miss "uitest-stop2 is still there" || pass "uitest-stop2 was pruned"
    audit_has docker.container.prune docker:containers && pass "audit: docker.container.prune" || miss "no audit record for the container prune"
  else
    jq -e '.kept | length > 0' <<<"$r" >/dev/null && pass "containers/prunable keeps managed and Yard containers ($(jq '.kept | length' <<<"$r") kept)" || miss "no kept list"
    note "containers/prunable also lists unmanaged stopped containers ($(jq -c '[.items[].name]' <<<"$r")): not pruning on the demo box"
  fi

  # Build cache.
  printf 'FROM busybox:1.37.0\nRUN echo cache-%s && head -c 5000000 /dev/urandom >/f\n' "$RANDOM" | docker build -q -t uitest/cache:1 - >/dev/null
  docker rmi uitest/cache:1 >/dev/null
  before=$(cache_reclaimable)
  expect "prune the build cache" 200 POST /api/yard/docker/builder/prune
  after=$(cache_reclaimable)
  note "build cache: engine said $before bytes reclaimable before, $after after; Yard says freed $(jq -r .freed <<<"$BODY")"
  if [ "$(jq -r '.freed >= 0' <<<"$BODY")" = true ] && { [ "$after" -lt "$before" ] || [ "$before" = 0 ]; }; then pass "build cache prune freed space ($(jq -r .freed <<<"$BODY") bytes)"; else miss "build cache did not shrink"; fi
  audit_has docker.buildcache.prune docker:buildcache && pass "audit: docker.buildcache.prune" || miss "no audit record for the build cache prune"

  cleanup_docker
}

# --- Apps -------------------------------------------------------------------------------------------------------------------

app_json() { get "/api/yard/apps/$1"; }
ignored_of() { get /api/yard/apps | jq -r --arg s "$1" '[.apps[] | select(.slug == $s)][0].ignored // false'; }
wait_ctr_running() { wait_for "${2:-120}" sh -c "[ \"\$(docker inspect -f '{{.State.Running}}' $1 2>/dev/null)\" = true ]"; }

UITEST_SECRET=uitest-secret-9f3c1d7a-hunter2
uitest_compose() {
  cat <<'YML'
services:
  web:
    image: busybox:1.37.0
    command: ["sh", "-c", "i=0; while [ $$i -lt 3000 ]; do echo \"uitest log line $$i\"; i=$$((i+1)); done; sleep 1d"]
    restart: unless-stopped
    environment:
      DB_PASSWORD: ${DB_PASSWORD}
      PLAIN: hello
    ports:
      - "18080:8080"
  db:
    image: busybox:1.37.0
    command: ["sleep", "1d"]
    restart: "no"
YML
}

sec_apps() {
  local r app_env code jid
  # Ignoring an unmanaged container: it survives a restart of Yard.
  expect "ignore an unmanaged container" 200 POST /api/yard/apps/standalone/ignore
  [ "$(ignored_of standalone)" = true ] && pass "the list marks standalone as ignored" || miss "standalone is not marked ignored"
  expect "ignoring an app that does not exist is 404" 404 POST /api/yard/apps/uitest-nothing/ignore
  docker restart -t 10 yard >/dev/null
  yard_up 120 && pass "Yard restarted" || fail "Yard did not come back"
  [ "$(ignored_of standalone)" = true ] && pass "standalone is still ignored after Yard restarted" || miss "the ignore did not survive the restart"
  audit_has app.ignore app:standalone && pass "audit: app.ignore" || miss "no audit record for app.ignore"
  expect "stop ignoring it" 200 DELETE /api/yard/apps/standalone/ignore
  [ "$(ignored_of standalone)" = false ] && pass "standalone is back in the list" || miss "standalone is still ignored"
  expect "stopping to ignore twice is 404" 404 DELETE /api/yard/apps/standalone/ignore
  audit_has app.unignore app:standalone && pass "audit: app.unignore" || miss "no audit record for app.unignore"
  [ "$(docker inspect -f '{{.State.Running}}' standalone)" = true ] && pass "standalone kept running through all of it" || miss "standalone stopped"

  # A multi-service app deployed from compose text, then its settings round trip.
  docker rm -f uitest-web-1 uitest-db-1 >/dev/null 2>&1 || true
  uitest_compose >/tmp/uitest.yml
  local compose analysis
  compose=$(jq -Rs . </tmp/uitest.yml)
  app_env="[{\"name\":\"DB_PASSWORD\",\"value\":\"$UITEST_SECRET\",\"secret\":true}]"
  analysis=$(send POST /api/yard/apps/analyze "{\"compose\":$compose,\"env\":$app_env,\"slug\":\"uitest\"}")
  [ "$(jq -r .analysis.valid <<<"$analysis")" = true ] && pass "uitest: analyzed (2 services)" || fail "analysis: $(jq -c .analysis.errors <<<"$analysis")"
  r=$(send POST /api/yard/apps "{\"slug\":\"uitest\",\"name\":\"UI test\",\"compose\":$compose,\"env\":$app_env,\"folders\":[]}")
  jid=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$jid" ] || fail "creating uitest: $r"
  wait_job "$jid" 300 >/dev/null && pass "uitest: deploy job succeeded" || fail "deploy of uitest: $(job_log "$jid" | tail -5)"
  wait_ctr_running uitest-web-1 60 && pass "uitest-web-1 runs" || miss "uitest-web-1 does not run"
  [ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}}' uitest-web-1)" = "unless-stopped 0" ] && pass "before: restart unless-stopped, no memory limit" || miss "before: unexpected host config"

  # Logs download: the Logs tab saves tail=5000.
  wait_for 30 sh -c "[ \"\$(curl -sk -H 'Authorization: $token' '$base/api/yard/apps/uitest/logs?service=web&tail=5000' | jq length)\" -ge 3000 ]"
  code=$(api -o /tmp/uitest-logs.json -w '%{http_code}' -H "Authorization: $token" "$base/api/yard/apps/uitest/logs?service=web&tail=5000")
  n=$(jq length /tmp/uitest-logs.json 2>/dev/null || echo 0)
  [ "$code" = 200 ] && [ "$n" = 3000 ] && pass "logs download: tail=5000 returns all 3000 lines of web ($(wc -c </tmp/uitest-logs.json) bytes of JSON)" || miss "logs download: $code, $n lines"
  jq -e 'all(.[]; .service == "web" and .stream != null)' /tmp/uitest-logs.json >/dev/null && pass "every entry carries its service and stream" || miss "log entries lack service/stream"
  [ "$(get '/api/yard/apps/uitest/logs?service=web&tail=10' | jq length)" = 10 ] && pass "tail=10 returns 10 lines" || miss "tail=10"
  expect "tail=5001 is refused" 400 GET '/api/yard/apps/uitest/logs?tail=5001'
  rm -f /tmp/uitest-logs.json

  # Settings: read, change a restart policy and a memory limit, save through PUT compose, redeploy, inspect.
  r=$(get /api/yard/apps/uitest/compose)
  local text
  text=$(jq -r .compose <<<"$r")
  [ "$(jq -r '[.env[] | select(.name == "DB_PASSWORD")][0] | "\(.secret) \(.masked) [\(.value)]"' <<<"$r")" = "true true []" ] && pass "compose read: the secret is masked, with no value" || miss "compose read env: $(jq -c .env <<<"$r")"
  printf '%s' "$r" | grep -q "$UITEST_SECRET" && miss "the stored secret is in GET compose" || pass "GET compose does not contain the secret"
  code=$(api -o /tmp/uitest-set.json -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X POST "$base/api/yard/apps/settings" \
    -d "$(jq -nc --arg c "$text" '{compose:$c,changes:[{service:"web",restart:"always",memLimit:"64m"},{service:"db",restart:"on-failure:3",memLimit:"32m",cpus:"0.5"}]}')")
  [ "$code" = 200 ] && pass "settings endpoint answers 200" || fail "settings: $code $(cat /tmp/uitest-set.json)"
  jq -e '[.services[] | select(.name == "web")][0] | .restart == "always" and .memLimit == "64m"' /tmp/uitest-set.json >/dev/null && pass "settings: web reads back always / 64m" || miss "settings services: $(jq -c .services /tmp/uitest-set.json | head -c 400)"
  jq -e '[.services[] | select(.name == "db")][0] | .restart == "on-failure:3" and .memLimit == "32m" and .cpus == "0.5"' /tmp/uitest-set.json >/dev/null && pass "settings: db reads back on-failure:3 / 32m / 0.5 cpus" || miss "settings db"
  jq -e '[.services[].env[]? | select(.name == "DB_PASSWORD")][0] | .masked == true and .value == "" and .secret == true' /tmp/uitest-set.json >/dev/null && pass "settings: the secret variable is masked with no value" || miss "settings env: $(jq -c '[.services[].env]' /tmp/uitest-set.json | head -c 400)"
  grep -q "$UITEST_SECRET" /tmp/uitest-set.json && miss "the stored secret is in the settings response" || pass "the settings response never contains the secret"
  local newtext
  newtext=$(jq -r .compose /tmp/uitest-set.json)
  grep -q 'mem_limit: 64m' <<<"$newtext" && pass "the returned compose text carries mem_limit: 64m" || miss "no mem_limit in the returned text"
  r=$(send PUT /api/yard/apps/uitest/compose "$(jq -nc --arg c "$newtext" '{compose:$c,env:[{name:"DB_PASSWORD",secret:true,masked:true}],folders:[]}')")
  jid=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$jid" ] || fail "PUT compose: $r"
  wait_job "$jid" 300 >/dev/null && pass "redeploy job succeeded" || fail "redeploy: $(job_log "$jid" | tail -5)"
  wait_ctr_running uitest-web-1 60 || true
  [ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}}' uitest-web-1)" = "always 67108864" ] && pass "docker inspect: web restarts always, 64 MiB" || miss "web host config: $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}}' uitest-web-1)"
  [ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}} {{.HostConfig.Memory}} {{.HostConfig.NanoCpus}}' uitest-db-1)" = "on-failure:3 33554432 500000000" ] && pass "docker inspect: db on-failure:3, 32 MiB, 0.5 cpus" || miss "db host config: $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}:{{.HostConfig.RestartPolicy.MaximumRetryCount}} {{.HostConfig.Memory}} {{.HostConfig.NanoCpus}}' uitest-db-1)"
  docker exec uitest-web-1 printenv DB_PASSWORD | grep -qx "$UITEST_SECRET" && pass "the kept secret still reaches the container after the save" || miss "DB_PASSWORD changed or lost by the masked save"
  r=$(get /api/yard/apps/uitest/compose)
  printf '%s' "$r" | grep -q "$UITEST_SECRET" && miss "the secret is in GET compose after the save" || pass "GET compose after the save: still no secret"
  grep -rq "$UITEST_SECRET" /srv/yard/apps/uitest/compose.yml && miss "the secret is written into compose.yml" || pass "compose.yml refers to \${DB_PASSWORD}, not its value"
  rm -f /tmp/uitest-set.json

  # The Public / Tailnet switch is a PATCH on the route.
  local route rid
  route='{"host":"uitest.local","app":"uitest","target":"uitest-web-1:8080","home":true,"tailnet":false,"public":false,"forwardAuth":false,"rateLimit":false,"checklist":{"appLogin":false,"adminBlocked":false}}'
  # The deploy made the app's home route itself (the app has a web port): switch that one.
  rid=$(get /api/yard/routes | jq -r '[.routes[] | select(.host == "uitest.local")][0].id // empty')
  [ -n "$rid" ] && pass "the deploy created the route uitest.local" || miss "no route uitest.local after the deploy"
  if [ -n "$rid" ]; then
    expect "PATCH tailnet on" 200 PATCH "/api/yard/routes/$rid" "$(jq -c '.tailnet = true' <<<"$route")"
    [ "$(get /api/yard/routes | jq -r --arg i "$rid" '[.routes[] | select(.id == $i)][0].tailnet')" = true ] && pass "the route list says tailnet is on" || miss "tailnet not on in the list"
    expect "PATCH tailnet off again" 200 PATCH "/api/yard/routes/$rid" "$(jq -c '.tailnet = false' <<<"$route")"
    [ "$(get /api/yard/routes | jq -r --arg i "$rid" '[.routes[] | select(.id == $i)][0].tailnet')" = false ] && pass "the route list says tailnet is off" || miss "tailnet still on"
    expect "PATCH public on a .local name is refused" 400 PATCH "/api/yard/routes/$rid" "$(jq -c '.public = true' <<<"$route")"
    expect "PATCH with every way in off is refused" 400 PATCH "/api/yard/routes/$rid" "$(jq -c '.home = false' <<<"$route")"
    [ "$(get /api/yard/routes | jq -r --arg i "$rid" '[.routes[] | select(.id == $i)][0] | "\(.home) \(.tailnet) \(.public)"')" = "true false false" ] && pass "the refused PATCHes changed nothing" || miss "route changed by a refused PATCH"
  fi

  # Clean up: remove the app with its data (the typed slug), which also takes its folder and volumes.
  expect "remove uitest with its data (typed slug)" 202 DELETE /api/yard/apps/uitest '{"deleteData":true,"confirm":"uitest"}'
  jid=$(jq -r '.job.id // empty' <<<"$BODY")
  wait_job "$jid" 120 >/dev/null && pass "remove job succeeded" || miss "remove: $(job_log "$jid" | tail -3)"
  exists_ctr uitest-web-1 && miss "uitest-web-1 still exists" || pass "uitest containers are gone"
  [ "$(get /api/yard/routes | jq '[.routes[] | select(.host == "uitest.local")] | length')" = 0 ] && pass "removing the app removed its route" || miss "the route outlived the app"
  [ -e /srv/yard/apps/uitest ] && miss "/srv/yard/apps/uitest still exists" || pass "its folder is gone"
  rm -f /tmp/uitest.yml
}

# --- Audit filters ----------------------------------------------------------------------------------------------------------

sec_audit() {
  local r
  r=$(get '/api/yard/audit?limit=200&area=docker')
  jq -e '(.items | length > 0) and (.items | all(.action | startswith("docker.")))' <<<"$r" >/dev/null && pass "area=docker: $(jq '.items | length' <<<"$r") records, all docker.*" || miss "area=docker: $(jq -c '[.items[].action] | unique' <<<"$r")"
  r=$(get '/api/yard/audit?limit=200&area=app')
  jq -e '(.items | length > 0) and (.items | all(.action | startswith("app.")))' <<<"$r" >/dev/null && pass "area=app: $(jq '.items | length' <<<"$r") records, all app.* (not apps or application)" || miss "area=app: $(jq -c '[.items[].action] | unique' <<<"$r")"
  r=$(get '/api/yard/audit?limit=200&target=UITEST')
  jq -e '(.items | length > 0) and (.items | all(.target | ascii_downcase | contains("uitest")))' <<<"$r" >/dev/null && pass "target=UITEST (case-insensitive): $(jq '.items | length' <<<"$r") records, all naming uitest" || miss "target=UITEST: $(jq -c '[.items[].target] | unique' <<<"$r" | head -c 300)"
  r=$(get '/api/yard/audit?limit=200&area=docker&target=uitest-vol')
  jq -e '(.items | length > 0) and (.items | all((.action | startswith("docker.")) and (.target | contains("uitest-vol"))))' <<<"$r" >/dev/null && pass "area=docker with target=uitest-vol combine ($(jq '.items | length' <<<"$r") records)" || miss "combined filter: $(jq -c '[.items[] | [.action,.target]]' <<<"$r" | head -c 300)"
  r=$(get '/api/yard/audit?limit=200&area=nosuchthing')
  [ "$(jq '.items | length' <<<"$r")" = 0 ] && pass "an area with no records is an empty list" || miss "area=nosuchthing is not empty"
  r=$(get '/api/yard/audit?limit=1&area=docker')
  local nx
  nx=$(jq -r '.next // empty' <<<"$r")
  if [ -n "$nx" ]; then
    jq -e '.items | length == 1' <<<"$r" >/dev/null && pass "limit=1 returns one record and a cursor" || miss "limit=1"
    r=$(get "/api/yard/audit?limit=200&area=docker&before=$(q "$nx")")
    jq -e '(.items | length > 0) and (.items | all(.action | startswith("docker.")))' <<<"$r" >/dev/null && pass "the next page keeps the filter" || miss "page 2 lost the filter: $(jq -c '[.items[].action] | unique' <<<"$r")"
  else miss "no cursor with limit=1 and more than one docker record"; fi
}

# --- The built UI's new routes ----------------------------------------------------------------------------------------------

sec_spa() {
  local p code
  for p in /docker/images /docker/volumes /docker/networks /docker/containers /updates /backups/history /backups/destinations /backups/restore /network/interfaces /host/scheduled /host/about /host/appearance '/storage/folders?open=x'; do
    code=$(api -o /tmp/spa.html -w '%{http_code}' "$base$p")
    if [ "$code" = 200 ] && grep -qi '<div id="root"' /tmp/spa.html && grep -q '<script' /tmp/spa.html; then pass "$p serves the SPA shell (200)"; else miss "$p: $code, $(head -c 120 /tmp/spa.html)"; fi
  done
  local js
  js=$(grep -o '/assets/[^"]*\.js' /tmp/spa.html | head -1)
  [ -n "$js" ] && [ "$(api -o /dev/null -w '%{http_code}' "$base$js")" = 200 ] && pass "the app bundle ($js) is served" || miss "app bundle not served"
  rm -f /tmp/spa.html
}

# --- Compose edit -----------------------------------------------------------------------------------------------------------------

# A compose file with unusual formatting: 4-space indents, blank lines between services, comments, quoted strings.
edits_compose() {
  cat <<'YML'
# a test app: formatting must survive a settings change
services:

    web:
        # the service that changes
        image: busybox:1.37.0
        command: ["sh", "-c", "sleep 1d"]
        restart: unless-stopped
        environment:
            GREETING: "hello world # not a comment"

    # the service that must not change
    db:
        image: busybox:1.37.0
        command: ["sleep", "1d"]
        restart: "no"   # keep this comment
        environment:
            MODE: 'single quoted'

volumes:
    unused-data: {}
YML
}

# without_web prints a compose file without the web service's block (from "    web:" to the next blank line).
without_web() { awk '/^    web:/ { skip = 1 } skip && /^$/ { skip = 0 } !skip { print }' "$1"; }

sec_edits() {
  local r r2 jid code compose f=/srv/yard/apps/composeedit/compose.yml
  docker rm -f composeedit-web-1 composeedit-db-1 >/dev/null 2>&1 || true

  # (a) A settings change splices only the changed service into the file.
  edits_compose >/tmp/composeedit.yml
  compose=$(jq -Rs . </tmp/composeedit.yml)
  r=$(send POST /api/yard/apps "{\"slug\":\"composeedit\",\"name\":\"Compose edit\",\"compose\":$compose,\"env\":[],\"folders\":[]}")
  jid=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$jid" ] || fail "creating composeedit: $r"
  wait_job "$jid" 300 >/dev/null && pass "composeedit: deploy job succeeded" || fail "deploy of composeedit: $(job_log "$jid" | tail -5)"
  wait_ctr_running composeedit-web-1 60 && pass "composeedit-web-1 runs" || miss "composeedit-web-1 does not run"
  cmp -s /tmp/composeedit.yml "$f" && pass "the deployed file is the person's text, byte for byte" || miss "the deployed file differs from what was sent"
  code=$(api -o /tmp/composeedit-set.json -w '%{http_code}' -H "Authorization: $token" -H 'Content-Type: application/json' -X POST "$base/api/yard/apps/settings" \
    -d "$(jq -nc --rawfile c /tmp/composeedit.yml '{compose:$c,changes:[{service:"web",restart:"always",memLimit:"48m"}]}')")
  [ "$code" = 200 ] && pass "settings endpoint answers 200" || fail "settings: $code $(cat /tmp/composeedit-set.json)"
  [ "$(jq -r .reformatted /tmp/composeedit-set.json)" = false ] && pass "reformatted is false" || miss "reformatted: $(jq -c .reformatted /tmp/composeedit-set.json)"
  r=$(send PUT /api/yard/apps/composeedit/compose "$(jq -c '{compose:.compose,env:[],folders:[]}' /tmp/composeedit-set.json)")
  jid=$(jq -r '.job.id // empty' <<<"$r")
  [ -n "$jid" ] || fail "PUT compose: $r"
  wait_job "$jid" 300 >/dev/null && pass "redeploy job succeeded" || fail "redeploy: $(job_log "$jid" | tail -5)"
  wait_ctr_running composeedit-web-1 60 || true
  [ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}}' composeedit-web-1)" = "always 50331648" ] && pass "docker inspect: web restarts always, 48 MiB" || miss "web host config: $(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}}' composeedit-web-1)"
  [ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}}' composeedit-db-1)" = "no 0" ] && pass "docker inspect: db is unchanged (no restart, no limit)" || miss "db host config changed"
  without_web /tmp/composeedit.yml >/tmp/composeedit.a
  without_web "$f" >/tmp/composeedit.b
  cmp -s /tmp/composeedit.a /tmp/composeedit.b && pass "on the host, every line outside the web service is byte-identical ($(wc -l </tmp/composeedit.a) lines)" || { miss "lines outside web changed"; diff /tmp/composeedit.a /tmp/composeedit.b | head -10 >&2 || true; }
  cmp -s /tmp/composeedit.yml "$f" && miss "the file on the host did not change" || pass "the file on the host did change"
  awk '/^    web:/ { w = 1; next } /^$/ { w = 0 } w' "$f" | grep -q 'restart: always' && grep -q 'mem_limit: 48m' "$f" && pass "web's block carries restart: always and mem_limit: 48m" || miss "web's block lacks the new values"
  grep -q '^            GREETING: "hello world # not a comment"$' "$f" && grep -q 'restart: "no"   # keep this comment' "$f" && grep -q "MODE: 'single quoted'" "$f" && pass "quoted strings and trailing comments are as written" || miss "quotes or comments changed"
  grep -q '^    # the service that must not change$' "$f" && grep -q '^# a test app' "$f" && pass "comments outside web are kept" || miss "comments lost"
  expect "remove composeedit with its data (typed slug)" 202 DELETE /api/yard/apps/composeedit '{"deleteData":true,"confirm":"composeedit"}'
  jid=$(jq -r '.job.id // empty' <<<"$BODY")
  wait_job "$jid" 120 >/dev/null && pass "remove job succeeded" || miss "remove: $(job_log "$jid" | tail -3)"
  exists_ctr composeedit-web-1 && miss "composeedit-web-1 still exists" || pass "composeedit containers are gone"
  [ -e /srv/yard/apps/composeedit ] && miss "/srv/yard/apps/composeedit still exists" || pass "its folder is gone"
  rm -f /tmp/composeedit.yml /tmp/composeedit.a /tmp/composeedit.b /tmp/composeedit-set.json

  # (b) A destination's stored size over time: one run on a local destination of the box, then the history.
  local dests did
  dests=$(get /api/yard/backups/destinations)
  # The cheapest enabled job (fewest sources) that writes to an available local destination; its settings stay as they are.
  r=$(get /api/yard/backups/jobs | jq -c --argjson d "$dests" '
    [.jobs[] | select(.enabled) | . as $j
      | ($j.destinations | map(. as $i | $d.destinations[] | select(.id == $i and .kind == "local" and .available == true)) | .[0]) as $dd
      | select($dd != null)
      | {job: $j.id, name: $j.name, dest: $dd.id, dname: $dd.name, size: (($j.sources.apps | length) + ($j.sources.folders | length))}]
    | sort_by(.size) | .[0] // empty')
  if [ -z "$r" ]; then
    miss "no enabled job writes to an available local destination on this box"
  else
    did=$(jq -r .dest <<<"$r")
    note "running job '$(jq -r .name <<<"$r")' to '$(jq -r .dname <<<"$r")'"
    r2=$(send POST "/api/yard/backups/jobs/$(jq -r .job <<<"$r")/run" "$(jq -nc --arg d "$did" '{destinations:[$d]}')")
    jid=$(jq -r '.jobId // empty' <<<"$r2")
    [ -n "$jid" ] || fail "run: $r2"
    wait_job "$jid" 900 >/dev/null && pass "the backup run succeeded" || miss "backup run: $(job_log "$jid" | tail -3)"
    # Sizes are written as raw samples and read from the 5-minute table (30d) or the hourly one (1y): a new point shows
    # after the next roll-up (PocketBase cron, every 5 minutes); the 1y one only once its hour has ended.
    wait_for 420 sh -c "curl -sk -H 'Authorization: $token' '$base/api/yard/backups/destinations/$did/history?range=30d' | jq -e '.points | any(.[1] > 0)'"
    r2=$(get "/api/yard/backups/destinations/$did/history?range=30d")
    jq -e '.range == "30d" and (.points | length >= 1) and (.points | all(length == 2 and .[0] > 1700000000)) and (.points | any(.[1] > 0))' <<<"$r2" >/dev/null && pass "history?range=30d: $(jq '.points | length' <<<"$r2") point(s), latest $(jq '.points[-1][1]' <<<"$r2") bytes" || miss "history 30d: $(head -c 300 <<<"$r2")"
    r2=$(get "/api/yard/backups/destinations/$did/history?range=1y")
    jq -e '.range == "1y" and (.points | type == "array")' <<<"$r2" >/dev/null && pass "history?range=1y answers ($(jq '.points | length' <<<"$r2") hourly point(s) so far; a new one waits for its hour to end)" || miss "history 1y: $(head -c 300 <<<"$r2")"
    expect "history for another range (7d) is 400" 400 GET "/api/yard/backups/destinations/$did/history?range=7d"
  fi
  expect "history for an unknown destination is 404" 404 GET "/api/yard/backups/destinations/nosuchdestination/history?range=30d"

  # (c) The disks list carries each recorded disk's self-test schedule.
  r=$(get /api/yard/disks)
  local nrec
  nrec=$(jq '[.disks[] | select(.id != "" and .role != "" and .role != "ignored")] | length' <<<"$r")
  [ "$nrec" -ge 1 ] && pass "$nrec recorded disk(s) in the list" || miss "no recorded disks to check"
  jq -e '[.disks[] | select(.id != "" and .role != "" and .role != "ignored")] | all(.tests | type == "object"
      and (.short | has("enabled") and has("weekday") and has("hour") and (.enabled | type == "boolean") and (.hour | type == "number"))
      and (.long | has("enabled") and has("day") and has("hour") and (.enabled | type == "boolean"))
      and has("nextShort") and has("nextLong"))' <<<"$r" >/dev/null && pass "every recorded disk has tests {short, long, nextShort, nextLong}" || miss "tests: $(jq -c '[.disks[] | {name, role, tests}]' <<<"$r" | head -c 500)"
  jq -e '[.disks[] | select(.id != "" and .role != "" and .role != "ignored") | .tests | (.nextShort, .nextLong)]
      | all(. == null or (type == "string" and test("^[0-9]{4}-[0-9]{2}-[0-9]{2}T")))' <<<"$r" >/dev/null && pass "nextShort and nextLong are RFC 3339 times or null" || miss "next times: $(jq -c '[.disks[] | .tests | [.nextShort, .nextLong]]' <<<"$r" | head -c 300)"
  jq -e '[.disks[] | select(.id == "" or .role == "" or .role == "ignored")] | all(.tests == null)' <<<"$r" >/dev/null && pass "new and ignored disks have tests: null" || miss "an unrecorded disk has tests"

  # (d) The first page load does not preload the Lucide catalogue.
  api "$base/" >/tmp/composeedit-index.html
  grep -q '<div id="root"' /tmp/composeedit-index.html && pass "/ serves the SPA shell" || miss "/: no SPA shell"
  if grep -i 'modulepreload' /tmp/composeedit-index.html | grep -qi lucide; then miss "index.html preloads a lucide chunk"; else pass "index.html has no modulepreload of a lucide-react chunk ($(grep -ci modulepreload /tmp/composeedit-index.html) preload line(s))"; fi
  if grep -i '<script' /tmp/composeedit-index.html | grep -qi lucide; then miss "index.html loads a lucide script directly"; else pass "index.html loads no lucide script directly"; fi
  code=$(api -o /tmp/composeedit-sched.html -w '%{http_code}' "$base/host/scheduled")
  [ "$code" = 200 ] && grep -q '<div id="root"' /tmp/composeedit-sched.html && pass "/host/scheduled serves the SPA shell (200)" || miss "/host/scheduled: $code"
  rm -f /tmp/composeedit-index.html /tmp/composeedit-sched.html
}

run_section() {
  case $1 in
  docker) sec_docker ;;
  apps) sec_apps ;;
  audit) sec_audit ;;
  spa) sec_spa ;;
  composeedit) sec_edits ;;
  *) fail "unknown section $1" ;;
  esac
}

for s in "${SECTIONS[@]}"; do run_section "$s"; done
printf '\n%s passed, %s failed\n' "${npass:-0}" "${nfail:-0}"
[ "$failed" = 0 ]
