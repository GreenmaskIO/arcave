#!/bin/sh
# setup.sh DIR — the environment on the host, its baseline savepoint, the service's code in DIR, and a Docker Sandbox
# for OpenCode over DIR with arcave's MCP server and the two host ports it needs. Run by 'make setup'; then: make agent
set -eu

[ $# -eq 1 ] || { echo "usage: $0 DIR" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
orders=$(cd "$here/../stateless-services" && pwd)
workspace=$1
sandbox=orders-agent

# Everything that can refuse, refuses before anything is started.
for tool in docker git arcave sbx; do
  command -v "$tool" >/dev/null || { echo "$tool is not on PATH: see the prerequisites" >&2; exit 1; }
done
docker info >/dev/null 2>&1 || { echo "the Docker daemon is not running" >&2; exit 1; }
sbx ls >/dev/null 2>&1 || { echo "sbx does not answer: run 'sbx login'" >&2; exit 1; }
[ ! -e "$workspace" ] || { echo "$workspace exists: 'make clean', or pass another directory" >&2; exit 1; }
! sbx ls | grep -q "^$sandbox " || { echo "the sandbox $sandbox exists: 'make clean' first" >&2; exit 1; }
arcave=$(command -v arcave)

# The environment, published on the host's loopback for the sandbox.
cd "$orders/env"
docker compose -f compose.yaml -f "$here/compose.sandbox.yaml" up -d --wait
[ -f .arcave/config.yaml ] || arcave init

# v1's schema and data, folded by v1's worker on the host, which then goes: the sandbox runs its own.
if ! arcave savepoint list -p orders-env --format json | grep -q '"name": *"baseline"'; then
  cd "$orders/app"
  docker compose build --quiet
  docker compose run --rm --quiet orders migrate
  docker compose up -d --wait worker
  docker compose run --rm --quiet orders seed
  docker compose down
  cd "$orders/env"
  arcave savepoint create -p orders-env baseline
fi

# The service's code, its own git repository: the agent's commits stay out of arcave's. Built beside the workspace
# and moved in whole, so a setup that stops here leaves no directory behind.
mkdir -p "$(dirname "$workspace")"
staging=$(mktemp -d "$(dirname "$workspace")/.orders-setup.XXXXXX")
trap 'rm -rf "$staging"' EXIT
trap 'exit 130' INT TERM
cp -R "$orders/app/v1/." "$staging/"
cp "$here/workspace/AGENTS.md" "$here/workspace/TASK.md" "$here/workspace/compose.yaml" "$staging/"
git -C "$staging" init -q
git -C "$staging" add -A
git -C "$staging" commit -qm "orders v1"
mv "$staging" "$workspace"
trap - EXIT INT TERM

# arcave runs on the host, behind the sandbox's MCP gateway; the sandbox reaches the environment's two ports only.
sbx mcp ls | grep -q '^arcave-orders ' && sbx mcp rm -f arcave-orders
sbx mcp add arcave-orders --command "$arcave" --args mcp,--log-level,warn --dir "$orders/env"
sbx create --name "$sandbox" opencode "$workspace"
sbx mcp load arcave-orders --sandbox "$sandbox"
sbx policy allow network --sandbox "$sandbox" localhost:55432
sbx policy allow network --sandbox "$sandbox" localhost:59092

echo "ready: make agent"
