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

# Records the demo of use_cases/agent_sandbox.md against the examples/agent-sandbox stand.
#
#   examples/quickstart/tapes/agent-sandbox.record.sh
#
# The video goes to docs/assets/demo/. The run is a real one: it needs `sbx` signed in with credentials for
# OpenRouter stored, and it spends the model's tokens. Off screen: `make setup` over /tmp/orders-service, a neutral
# path. The agent's run, minutes long, is played back in RUN_SECONDS; its plan stays in real time. Everything it
# brought up is taken down at the end.
set -euo pipefail

TAPES_DIR=$(cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(cd "$TAPES_DIR/../../.." && pwd)
STAND="$REPO_ROOT/examples/agent-sandbox"
OUT_DIR="$REPO_ROOT/docs/assets/demo"
WORKSPACE=/tmp/orders-service
TAPE=agent-sandbox
# Seconds of tape, as the tape types and sleeps them: until the first prompt is sent, until the go is sent, and
# after the agent's report. The start plays at START_SPEED, the plan in real time, the run in RUN_SECONDS.
PLAN_START=41
RUN_START=76
TAIL_SECONDS=48
START_SPEED=1.5
RUN_SECONDS=40

for program in vhs ffmpeg ffprobe docker sbx; do
  command -v "$program" >/dev/null || { echo "agent-sandbox.record.sh: $program is required" >&2; exit 1; }
done
if sbx ls | grep -q '^orders-agent '; then
  echo "agent-sandbox.record.sh: the sandbox orders-agent exists; 'make clean' in examples/agent-sandbox first" >&2
  exit 1
fi
if [ -e "$WORKSPACE" ]; then
  echo "agent-sandbox.record.sh: $WORKSPACE exists; remove it first" >&2
  exit 1
fi

make -C "$REPO_ROOT" build >/dev/null

WORK_DIR=$(mktemp -d)
cleanup() {
  make -C "$STAND" clean WORKSPACE="$WORKSPACE" >/dev/null 2>&1 || true
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

export PATH="$REPO_ROOT/bin:$PATH"
export PAGER=cat
unset ARCAVE_COMPOSE_PROJECT_NAME ARCAVE_SESSION ARCAVE_FORMAT ARCAVE_PROGRESS ARCAVE_LOG_LEVEL

sed "s|^Source \"common.tape\"|Source \"$TAPES_DIR/common.tape\"|" "$TAPES_DIR/$TAPE.tape" >"$WORK_DIR/$TAPE.tape"
make -C "$STAND" setup WORKSPACE="$WORKSPACE" >/dev/null
# The gateway answers the first call after a load with no servers; the next one connects.
sbx exec orders-agent opencode mcp list >/dev/null 2>&1 || true

cd "$STAND"
vhs -q "$WORK_DIR/$TAPE.tape"
mv "$TAPE.mp4" "$WORK_DIR/raw.mp4"

duration=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$WORK_DIR/raw.mp4")
run_end=$(echo "$duration - $TAIL_SECONDS" | bc)
speed=$(echo "scale=4; ($run_end - $RUN_START) / $RUN_SECONDS" | bc)
mkdir -p "$OUT_DIR"
ffmpeg -v error -y -i "$WORK_DIR/raw.mp4" -filter_complex "
  [0:v]trim=0:$PLAN_START,setpts=(PTS-STARTPTS)/$START_SPEED[start];
  [0:v]trim=$PLAN_START:$RUN_START,setpts=PTS-STARTPTS[plan];
  [0:v]trim=$RUN_START:$run_end,setpts=(PTS-STARTPTS)/$speed[run];
  [0:v]trim=start=$run_end,setpts=PTS-STARTPTS[tail];
  [start][plan][run][tail]concat=n=4:v=1[out]" -map "[out]" -r 24 -pix_fmt yuv420p -movflags +faststart \
  "$OUT_DIR/$TAPE.mp4"
ls -lh "$OUT_DIR/$TAPE.mp4" >&2
