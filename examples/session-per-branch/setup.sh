#!/bin/sh
# setup.sh DIR — a git repository in DIR with main and two feature branches, each with a migration of its own, and
# the environment they run against: MySQL with Sakila, compose project rental. Run by 'make setup'.
set -eu

[ $# -eq 1 ] || { echo "usage: $0 DIR" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
workspace=$1

# Everything that can refuse, refuses before anything is started.
for tool in docker git arcave; do
  command -v "$tool" >/dev/null || { echo "$tool is not on PATH: see the prerequisites" >&2; exit 1; }
done
docker info >/dev/null 2>&1 || { echo "the Docker daemon is not running" >&2; exit 1; }
[ ! -e "$workspace" ] || { echo "$workspace exists: 'make clean', or pass another directory" >&2; exit 1; }

docker build --quiet -t sakila-mysql:8.4 "$here/../migration-testing/mysql" >/dev/null

# The repository: main holds no migration, each feature branch adds one.
mkdir -p "$workspace/migrations"
cp "$here/workspace/compose.yaml" "$here/workspace/.gitignore" "$here/workspace/post-checkout" "$workspace/"
touch "$workspace/migrations/.gitkeep"
git -C "$workspace" init -q -b main
git -C "$workspace" add -A
git -C "$workspace" commit -qm "The rental environment"
for branch in rental-days customer-tier; do
  git -C "$workspace" checkout -q -b "feature/$branch" main
  cp "$here/branches/$branch/"*.sql "$workspace/migrations/"
  git -C "$workspace" add -A
  git -C "$workspace" commit -qm "Migration: $branch"
done
git -C "$workspace" checkout -q main

docker network inspect rental >/dev/null 2>&1 || docker network create rental >/dev/null
cd "$workspace"
docker compose up -d --wait

echo "ready: cd $workspace"
