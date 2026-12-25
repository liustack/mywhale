#!/bin/bash
# Runs a command and keeps all it prints in a file below the system's temporary
# folder: a failure that takes money or luck to see again must not be lost.
#
#   scripts/logged.sh <name> <command> [arguments]
set -o pipefail

name="$1"
shift
dir="${TMPDIR:-/tmp}"
log="$(mktemp "${dir%/}/mywhale-$name.XXXXXX")" || exit 1
echo "All of the output is kept in $log"
"$@" 2>&1 | tee "$log"
code=$?
if [ "$code" != 0 ]; then
	echo "Failed. All of the output is in $log"
fi
exit "$code"
