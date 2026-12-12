#!/bin/sh
# guard.sh — the main process of every one-shot container arcave runs.
#
#   guard.sh run -- <command> [args...]
#
# Runs the command in the background, its stdin /dev/null, and exits with its code.
# The container's own stdin is arcave's attach: when it reaches EOF — arcave closed
# it, or arcave died and the daemon closed it — the command gets TERM, and KILL five
# seconds later. The daemon then removes the container (AutoRemove).
#
# The stdin reader runs in the background, on a copy of stdin (fd 3): a background
# job's stdin is /dev/null, and a reader in the foreground would wait for an EOF that
# arcave sends only after it has the exit code.

[ "$1" = run ] && shift
[ "$1" = -- ] && shift
exec 3<&0
"$@" </dev/null &
work=$!
( cat <&3 >/dev/null; kill -TERM "$work" 2>/dev/null; sleep 5; kill -KILL "$work" 2>/dev/null ) &
watcher=$!
exec 3<&-
wait "$work"; code=$?
kill "$watcher" 2>/dev/null
exit "$code"
