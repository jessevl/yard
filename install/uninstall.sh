#!/bin/sh
# @file uninstall.sh
# @description Removes the Yard containers. Data in /srv/yard stays unless --purge is given and confirmed by typing.
#
# Usage (as root):
#   sh uninstall.sh            remove yard and yard-proxy; keep /srv/yard, so install.sh brings it all back
#   sh uninstall.sh --purge    also delete /srv/yard (Yard's database, keys, app files and app data stored there)
#
# Without --purge the apps keep running, and so does Compass (yard-compass), which they use for AI: apps are plain
# compose projects under /srv/yard/apps. --purge removes Compass and those apps too, because their files go. Docker
# stays installed and held. Host changes Yard made (people, shares, mounts) and app files in folders outside /srv/yard
# stay; undo them in Yard first if you want them gone.
set -eu

DATA=/srv/yard
CONTAINERS="yard yard-previous yard-proxy"

say() { printf '%s\n' "$*"; }
die() {
  printf 'yard uninstall: %s\n' "$*" >&2
  exit 1
}

purge=0
for arg in "$@"; do
  case "$arg" in
    --purge) purge=1 ;;
    -h | --help)
      sed -n '5,12p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *) die "unknown argument $arg (see --help)" ;;
  esac
done

[ "$(id -u)" = 0 ] || die "run this as root"

if [ "$purge" = 1 ]; then
  # Read from the terminal, not stdin: this script may itself be piped in through curl.
  [ -r /dev/tty ] || die "--purge needs a terminal to confirm on"
  say "This removes the apps Yard runs and deletes $DATA: Yard's database, its secret key, and every app's files and data stored there."
  say "It can't be undone. Type 'delete $DATA' to go on:"
  printf '> '
  read -r answer </dev/tty || answer=""
  [ "$answer" = "delete $DATA" ] || die "not confirmed; nothing was removed"
fi

# Compass reads its models from $DATA, so it can't outlive it.
[ "$purge" = 0 ] || CONTAINERS="$CONTAINERS yard-compass"

if command -v docker >/dev/null 2>&1; then
  for c in $CONTAINERS; do
    if docker container inspect "$c" >/dev/null 2>&1; then
      docker rm -f "$c" >/dev/null
      say "Removed the $c container"
    fi
  done
  if [ "$purge" = 1 ]; then
    # An app's files are in $DATA, so its containers and networks go with them. Compose projects elsewhere stay.
    projects=$(docker ps -a --format '{{.Label "com.docker.compose.project"}} {{.Label "com.docker.compose.project.working_dir"}}' |
      while read -r project dir; do
        case "$dir" in "$DATA"/apps/*) printf '%s\n' "$project" ;; esac
      done | sort -u)
    for p in $projects; do
      docker ps -aq --filter "label=com.docker.compose.project=$p" | xargs -r docker rm -f >/dev/null
      docker network ls -q --filter "label=com.docker.compose.project=$p" | xargs -r docker network rm >/dev/null 2>&1 || true
      say "Removed the app $p"
    done
    # The networks Yard made for its apps to find each other.
    docker network ls -q --filter "label=yard.managed=true" | xargs -r docker network rm >/dev/null 2>&1 || true
  fi
else
  say "Docker isn't installed; no containers to remove"
fi

if [ "$purge" = 1 ]; then
  rm -rf -- "$DATA"
  say "Deleted $DATA"
else
  say "Kept $DATA. Run install.sh to bring Yard back, or uninstall.sh --purge to delete it."
fi
