#!/usr/bin/env bash
# Copyright 2026 Greenmask Inc.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Records one demo of use_cases/prod_like_data.md against the examples/prod-like-data stand.
#
#   examples/quickstart/tapes/prod-like.record.sh <tape>
#
#   prod-like-dump      part 1: the Greenmask subset and anonymization, the dump
#   prod-like-baseline  part 2: restore the dump, save v1.0
#   prod-like-session   part 3: fork, break, roll back
#
# The video goes to docs/assets/demo/.
#
# Off screen: a copy of the stand in /tmp/arcave-tapes-mb, the Greenmask image built, and `greenmask` on PATH as the
# page's alias. For parts 2 and 3 `source` comes up and Greenmask takes the dump; for part 3 `dev` comes up, Greenmask
# restores it, `arcave init` runs and `v1.0` is saved. Everything it brought up is taken down at the end; the pulled
# and built images stay.
set -euo pipefail

TAPES_DIR=$(cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(cd "$TAPES_DIR/../../.." && pwd)
MB_STAND="$REPO_ROOT/examples/prod-like-data"
OUT_DIR="$REPO_ROOT/docs/assets/demo"
TAPE=${1:?usage: prod-like.record.sh prod-like-dump|prod-like-baseline|prod-like-session}
case "$TAPE" in
  prod-like-dump | prod-like-baseline | prod-like-session) ;;
  *) echo "prod-like.record.sh: unknown tape $TAPE" >&2; exit 1 ;;
esac

for program in vhs docker; do
  command -v "$program" >/dev/null || { echo "prod-like.record.sh: $program is required" >&2; exit 1; }
done
for project in musicbrainz-source musicbrainz-dev; do
  if docker compose ls -a --format json | grep -q "\"$project\""; then
    echo "prod-like.record.sh: compose project $project exists; take it down first" >&2
    exit 1
  fi
done

make -C "$REPO_ROOT" build >/dev/null

# A fixed, neutral path: whatever a command prints of it is on screen.
WORK_DIR=/tmp/arcave-tapes-mb
if [ -e "$WORK_DIR" ] && [ ! -f "$WORK_DIR/.arcave-tapes" ]; then
  echo "prod-like.record.sh: $WORK_DIR exists and is not a previous recording's; remove it first" >&2
  exit 1
fi
rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR"
touch "$WORK_DIR/.arcave-tapes"
STAND="$WORK_DIR/prod-like-data"
cleanup() {
  (cd "$STAND/dev" 2>/dev/null && docker compose down -v --remove-orphans >/dev/null 2>&1) || true
  (cd "$STAND/source" 2>/dev/null && docker compose down -v --remove-orphans >/dev/null 2>&1) || true
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

tar -C "$(dirname "$MB_STAND")" --exclude 'dumps/[0-9]*' --exclude .arcave \
  -cf - "$(basename "$MB_STAND")" | tar -C "$WORK_DIR" -xf -
sed "s|^Source \"common.tape\"|Source \"$TAPES_DIR/common.tape\"|" "$TAPES_DIR/$TAPE.tape" >"$WORK_DIR/$TAPE.tape"

# The page's `greenmask` alias, as a program: the tape's shell reads no alias.
mkdir -p "$WORK_DIR/bin"
cat >"$WORK_DIR/bin/greenmask" <<'WRAPPER'
#!/usr/bin/env bash
exec docker compose run --rm --quiet greenmask "$@"
WRAPPER
chmod +x "$WORK_DIR/bin/greenmask"

export PATH="$REPO_ROOT/bin:$WORK_DIR/bin:$PATH"
export PAGER=cat PSQL_PAGER=cat
unset ARCAVE_COMPOSE_PROJECT_NAME ARCAVE_SESSION ARCAVE_FORMAT ARCAVE_PROGRESS ARCAVE_LOG_LEVEL

# A savepoint taken off screen: quiet unless it fails.
savepoint() {
  local log
  log=$(mktemp)
  arcave savepoint create "$1" --format json --progress log --log-level warn >/dev/null 2>"$log" ||
    { cat "$log" >&2; rm -f "$log"; return 1; }
  rm -f "$log"
}

(cd "$STAND/source" && docker compose build -q greenmask >/dev/null 2>&1)
if [ "$TAPE" = prod-like-dump ]; then
  cd "$STAND/source"
else
  (cd "$STAND/source" && docker compose up -d --wait >/dev/null 2>&1 && greenmask dump)
  cd "$STAND/dev"
  if [ "$TAPE" = prod-like-session ]; then
    # Part 2 exports it on screen; part 3 starts with it set.
    export ARCAVE_COMPOSE_PROJECT_NAME=musicbrainz-dev
    docker compose up -d --wait >/dev/null 2>&1
    greenmask restore latest 2>/dev/null
    arcave init 2>/dev/null
    savepoint v1.0
  fi
fi

mkdir -p "$OUT_DIR"
vhs -q "$WORK_DIR/$TAPE.tape"
mv "$TAPE.mp4" "$OUT_DIR/"
ls -lh "$OUT_DIR/$TAPE.mp4" >&2
