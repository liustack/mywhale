#!/bin/sh
# Fails when a checked-in file points at the draft folder (.issues/), which is
# not checked in: such a link is dead on any other machine. AGENTS.md defines
# the folder and this script names it, so both are allowed.
set -eu
cd "$(dirname "$0")/.."
hits=$(git grep -n -F '.issues/' -- . ':!AGENTS.md' ':!scripts/check-drafts.sh' || true)
if [ -n "$hits" ]; then
  echo "checked-in files point at the draft folder:" >&2
  echo "$hits" >&2
  exit 1
fi
