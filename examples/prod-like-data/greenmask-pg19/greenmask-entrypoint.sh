#!/bin/bash
# Runs greenmask and drops one warning from its stderr: "unable to register domain type ... Name=earth".
# The sample database has the earthdistance extension; greenmask v0.2.26 logs that line dozens of times
# per command and has no log level above warn. No table of this example uses the type.
exec 3>&1
greenmask "$@" 2>&1 >&3 | grep --line-buffered -v 'unable to register domain type.*earth' >&2
exit "${PIPESTATUS[0]}"
