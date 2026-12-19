#!/bin/sh
# @file vm-smoke.sh
# @description The host suite's install checks, run as root inside the WSL test distro by scripts/vm.sh test: health
# over :7443, setup with the setup code and TOTP, sign-in, the hidden dashboard, and repair by install.sh.
#
# Usage: vm-smoke.sh <path to install.sh>   (needs curl, jq and oathtool; vm.sh installs them in the distro)
# The admin it creates is kept in /var/lib/yard-vm/admin.env, so later runs on the same distro sign in with it.
set -eu

INSTALL=$1
IMAGE=${YARD_IMAGE:-yard:dev}
STATE=/var/lib/yard-vm/admin.env

pass() { printf 'ok    %s\n' "$*"; }
fail() {
  printf 'FAIL  %s\n' "$*" >&2
  exit 1
}

ip=$(ip -4 route get 1.1.1.1 | awk '{for (i = 1; i < NF; i++) if ($i == "src") { print $(i + 1); exit }}')
base="https://$ip:7443"
api() { curl -sk --max-time 10 "$@"; }
post() { api -H 'Content-Type: application/json' -X POST "$1" -d "$2"; }

# next_code sets CODE to a TOTP code from a step later than the last one used, since Yard refuses a code twice
# (replay protection). It sets a variable rather than printing: in $(...) the update of last_step would be lost.
last_step=0
next_code() {
  while [ "$(($(date +%s) / 30))" -le "$last_step" ]; do sleep 1; done
  last_step=$(($(date +%s) / 30))
  CODE=$(oathtool --totp -b "$1")
}

check_health() {
  status=$(api "$base/api/health" | jq -r .status)
  [ "$status" = ok ] || fail "$base/api/health answered '$status'"
  pass "$base/api/health answers over HTTPS"
}

check_labels() {
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.schema"}}' yard)" = 1 ] || fail "run configuration labels missing"
  [ "$(docker inspect -f '{{index .Config.Labels "yard.run.image"}}' yard)" = "$IMAGE" ] || fail "yard.run.image is not $IMAGE"
  pass "run configuration stored in the container's labels"
}

sign_in() {
  # shellcheck disable=SC1090
  . "$STATE"
  next_code "$SECRET"
  login=$(post "$base/api/yard/auth/login" "$(jq -nc --arg n "$NAME" --arg p "$PASSWORD" --arg c "$CODE" '{name:$n,password:$p,code:$c}')")
  token=$(printf '%s' "$login" | jq -r '.token // empty')
  [ -n "$token" ] || fail "sign-in as $NAME failed: $login"
  me=$(api -H "Authorization: $token" "$base/api/yard/me" | jq -r '.linuxName // empty')
  pass "signed in as $NAME with password and TOTP${me:+ (/api/yard/me: $me)}"
}

check_health
check_labels

fingerprint=$(docker logs yard 2>&1 | sed -n 's/.*certSHA256=\([0-9A-F:]*\).*/\1/p' | tail -n 1)
served=$(echo | openssl s_client -connect "$ip:7443" 2>/dev/null | openssl x509 -noout -fingerprint -sha256 2>/dev/null | cut -d= -f2 || true)
if [ -n "$served" ]; then
  [ "$served" = "$fingerprint" ] || fail "printed fingerprint $fingerprint, served $served"
  pass "served certificate matches the printed fingerprint"
else
  [ -n "$fingerprint" ] || fail "no certSHA256= line in docker logs"
  pass "certSHA256= is in docker logs (openssl not installed, so not compared)"
fi

needed=$(api "$base/api/yard/setup" | jq -r .needed)
if [ "$needed" = true ]; then
  code=$(docker logs yard 2>&1 | sed -n 's/.*setupCode=\([A-Z0-9-]*\).*/\1/p' | tail -n 1)
  [ -n "$code" ] || fail "setup is needed but no setupCode= line in docker logs"
  pass "setup code printed ($code)"
  start=$(post "$base/api/yard/setup/start" "$(jq -nc --arg c "$code" '{code:$c}')")
  setup_token=$(printf '%s' "$start" | jq -r '.setupToken // empty')
  secret=$(printf '%s' "$start" | jq -r '.totpSecret // empty')
  [ -n "$setup_token" ] && [ -n "$secret" ] || fail "setup/start: $start"
  password="smoke-$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
  next_code "$secret"
  finish=$(post "$base/api/yard/setup/finish" "$(jq -nc --arg t "$setup_token" --arg p "$password" --arg c "$CODE" \
    '{setupToken:$t,name:"smoke",email:"smoke@example.com",password:$p,totpCode:$c}')")
  [ -n "$(printf '%s' "$finish" | jq -r '.token // empty')" ] || fail "setup/finish: $finish"
  umask 077
  printf 'NAME=smoke\nPASSWORD=%s\nSECRET=%s\n' "$password" "$secret" >"$STATE"
  pass "setup finished: admin 'smoke' created with TOTP"
else
  [ -f "$STATE" ] || fail "Yard is already set up, but $STATE is missing"
  pass "already set up (earlier run)"
fi

sign_in

for port in 7080 7443; do
  if [ "$port" = 7080 ]; then url="http://127.0.0.1:7080/_/"; else url="$base/_/"; fi
  status=$(api -o /dev/null -w '%{http_code}' "$url")
  [ "$status" = 404 ] || fail "$url answered $status, want 404"
done
pass "/_/ is a 404 on :7080 and :7443"

# Repair, healthy case: install.sh again recreates the container from its labels and keeps the data.
before=$(docker inspect -f '{{.Id}}' yard)
YARD_PULL=0 sh "$INSTALL" >/dev/null
[ "$(docker inspect -f '{{.Id}}' yard)" != "$before" ] || fail "install.sh didn't recreate the container"
check_health
check_labels
[ "$(api "$base/api/yard/setup" | jq -r .needed)" = false ] || fail "setup is needed again after repair: data lost"
sign_in
pass "re-running install.sh recreated the container and kept the data"

# Repair, broken case: the container is gone; install.sh brings it back with the same data.
docker rm -f yard >/dev/null
YARD_PULL=0 YARD_IMAGE="$IMAGE" sh "$INSTALL" >/dev/null
check_health
check_labels
sign_in
pass "install.sh rebuilt a deleted container and kept the data"

echo "all install checks passed"
