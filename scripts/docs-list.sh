#!/bin/sh
# Lists every doc under docs/ with its summary and read_when hints, so a
# reader (or an agent) can pick the docs a task needs without opening all of
# them. With --check it prints only problems and fails when a doc has no
# summary or read_when.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
check=0
[ "${1:-}" = "--check" ] && check=1
fail=0
for f in "$root"/docs/internals/*.md; do
  rel=${f#"$root"/}
  front=$(awk 'NR==1 && $0!="---" {exit} NR>1 && $0=="---" {exit} NR>1 {print}' "$f")
  summary=$(printf '%s\n' "$front" | sed -n "s/^summary: *'\(.*\)' *$/\1/p")
  hints=$(printf '%s\n' "$front" | awk '/^read_when:/ {on=1; next} on && /^ *- / {sub(/^ *- */, ""); print; next} on {exit}')
  if [ -z "$summary" ] || [ -z "$hints" ]; then
    echo "$rel: missing summary or read_when" >&2
    fail=1
    continue
  fi
  if [ "$check" -eq 0 ]; then
    echo "$rel"
    echo "  $summary"
    printf '%s\n' "$hints" | sed 's/^/  read when: /'
  fi
done
exit "$fail"
