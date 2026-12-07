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

# Records the demos of the getting-started example with vhs into docs/assets/demo/.
#
#   examples/quickstart/tapes/getting-started.record.sh                   # both
#   examples/quickstart/tapes/getting-started.record.sh getting-started   # the page's walkthrough, start to finish
#   examples/quickstart/tapes/getting-started.record.sh base-cycle        # the short loop: savepoint, break, rollback
#
# Each tape runs against a fresh copy of examples/getting-started in /tmp/arcave-tapes-gs/myapp. Off screen:
# postgres:16 pulled; for base-cycle the project is up, the notes are in and `arcave init` has run.
set -euo pipefail

TAPES_DIR=$(cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(cd "$TAPES_DIR/../../.." && pwd)
EXAMPLE_DIR="$REPO_ROOT/examples/getting-started"
OUT_DIR="$REPO_ROOT/docs/assets/demo"
PROJECT=myapp

if [ $# -gt 0 ]; then
  TAPES=("$@")
else
  TAPES=(getting-started base-cycle)
fi
for name in "${TAPES[@]}"; do
  case "$name" in
    getting-started | base-cycle) ;;
    *) echo "getting-started.record.sh: unknown tape $name" >&2; exit 1 ;;
  esac
done

for program in vhs docker; do
  command -v "$program" >/dev/null || { echo "getting-started.record.sh: $program is required" >&2; exit 1; }
done
if docker compose ls -a --format json | grep -q "\"$PROJECT\""; then
  echo "getting-started.record.sh: compose project $PROJECT exists; take it down first" >&2
  exit 1
fi

make -C "$REPO_ROOT" build >/dev/null

# A fixed, neutral path: whatever a command prints of it is on screen.
WORK_DIR=/tmp/arcave-tapes-gs
if [ -e "$WORK_DIR" ] && [ ! -f "$WORK_DIR/.arcave-tapes" ]; then
  echo "getting-started.record.sh: $WORK_DIR exists and is not a previous recording's; remove it first" >&2
  exit 1
fi
rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR/$PROJECT"
touch "$WORK_DIR/.arcave-tapes"
reset_project() {
  (cd "$WORK_DIR/$PROJECT" 2>/dev/null && docker compose down -v --remove-orphans >/dev/null 2>&1) || true
  docker image ls --format '{{.Repository}}:{{.Tag}}' --filter "reference=arcave/$PROJECT-*" |
    xargs -r docker image rm >/dev/null 2>&1 || true
  # arcave's markers of the compose project on the daemon; no such project stood when the recording began.
  docker volume ls -q | grep -E "^arcave-(head|inflight)-$PROJECT-[0-9a-f]{8}-" | xargs -r docker volume rm >/dev/null 2>&1 || true
  rm -rf "$WORK_DIR/$PROJECT/.arcave"
}
cleanup() {
  reset_project
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

# The file as the page shows it: without the comments.
grep -v '^#' "$EXAMPLE_DIR/compose.yaml" | sed 's/ *# .*$//' >"$WORK_DIR/$PROJECT/compose.yaml"

export PATH="$REPO_ROOT/bin:$PATH"
export PAGER=cat PSQL_PAGER=cat
unset ARCAVE_COMPOSE_PROJECT_NAME ARCAVE_SESSION ARCAVE_FORMAT ARCAVE_PROGRESS ARCAVE_LOG_LEVEL

cd "$WORK_DIR/$PROJECT"
docker compose pull -q
mkdir -p "$OUT_DIR"

for name in "${TAPES[@]}"; do
  echo "getting-started.record.sh: recording $name" >&2
  reset_project
  if [ "$name" = base-cycle ]; then
    # The page does these on screen; the loop starts with them done.
    export ARCAVE_COMPOSE_PROJECT_NAME=$PROJECT
    docker compose up -d --wait >/dev/null 2>&1
    docker compose exec -T postgres psql -U postgres demo -q -c \
      "create table notes as select g as id, 'note ' || g as text from generate_series(1, 5) g" >/dev/null
    arcave init 2>/dev/null
  else
    unset ARCAVE_COMPOSE_PROJECT_NAME
  fi
  sed "s|^Source \"common.tape\"|Source \"$TAPES_DIR/common.tape\"|" "$TAPES_DIR/$name.tape" >"$WORK_DIR/$name.tape"
  vhs -q "$WORK_DIR/$name.tape"
  for media in "$name".gif "$name".mp4; do
    [ ! -f "$media" ] || mv "$media" "$OUT_DIR/"
  done
done

ls -lh "$OUT_DIR" >&2
