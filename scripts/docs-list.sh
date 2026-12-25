#!/usr/bin/env bash
# List docs/ with the summary and read_when from each file's front matter.
#
#   scripts/docs-list.sh           print the index
#   scripts/docs-list.sh --check   print only problems, and fail when there is one
#
# Docs are in section folders: docs/start, docs/guides and docs/reference for people who use the
# app (audience: user), docs/internals for people who develop it (audience: dev). Each folder has
# an index.md with title, order, audience and one sentence on what it holds.
#
# Front matter of every other doc:
#
#   ---
#   summary: 'One line saying what the doc answers'
#   description: 'What the reader can do once they have read it' (user docs only)
#   audience: user
#   order: 1
#   read_when:
#     - Situation in which an agent should read it
#   ---
#
# A user doc, index.md included, has a Chinese partner <name>.zh-CN.md beside it, with the same
# front matter keys (the same audience and order), translatedFrom set to what
# `scripts/doc-hash.sh <english file>` prints, and every heading ending in {#id of the English
# heading}. The description is plain text, 70 to 160 characters in English and 25 to 80 in Chinese.
# A dev doc has no Chinese partner. The index lists neither index.md nor the Chinese files.
#
# Links and images with a relative path, in docs/, the READMEs and AGENTS.md, must lead to a file,
# and #anchors to a heading of it.
#
# The front matter is read line by line, not parsed as YAML.
set -euo pipefail

cd "$(dirname "$0")/.."
check=false
case "${1:-}" in
  "") ;;
  --check) check=true ;;
  *) echo "usage: $0 [--check]" >&2; exit 2 ;;
esac

if [ ! -d docs ]; then
  echo "no docs/ directory" >&2
  exit 1
fi

# front prints the front matter of a file, and fails when there is none or it is not closed.
front() {
  awk 'NR == 1 { if ($0 != "---") exit 1; next } $0 == "---" { closed = 1; exit } { print }
       END { if (!closed) exit 1 }' "$1"
}

# fm prints the value of a front matter key of a file, without its quotes.
fm() {
  front "$1" | awk -v key="$2" -v q="'" 'index($0, key ":") == 1 {
    sub(/^[^:]*:[ \t]*/, ""); sub(/[ \t]+$/, "")
    if (length($0) > 1 && substr($0, 1, 1) == q && substr($0, length($0)) == q) {
      $0 = substr($0, 2, length($0) - 2); gsub(q q, q)
    } else if ($0 ~ /^".*"$/) $0 = substr($0, 2, length($0) - 2)
    print; exit }'
}

keys() { front "$1" | sed -n 's/^\([A-Za-z_]*\):.*/\1/p' | LC_ALL=C sort; }

# read_when prints the read_when items of a file on one line, in the list or the [a, b] form.
read_when() {
  front "$1" | awk -v q="'" '
    function add(s) {
      sub(/^[ \t]+/, "", s); sub(/[ \t]+$/, "", s)
      if (length(s) > 1 && (substr(s, 1, 1) == q || substr(s, 1, 1) == "\"") && substr(s, length(s)) == substr(s, 1, 1)) s = substr(s, 2, length(s) - 2)
      if (s != "") out = out (out == "" ? "" : " | ") s
    }
    /^read_when:/ {
      sub(/^read_when:[ \t]*/, "")
      if ($0 ~ /^\[.*\]$/) { n = split(substr($0, 2, length($0) - 2), a, ","); for (i = 1; i <= n; i++) add(a[i]) }
      else list = 1
      next
    }
    list && /^[ \t]+-[ \t]+/ { sub(/^[ \t]+-[ \t]+/, ""); add($0); next }
    { list = 0 }
    END { print out }'
}

# markdown reads a doc outside its front matter and fenced code.
#   markdown ids FILE     the id of each heading, as written in {#id} or made as GitHub makes it
#   markdown noid FILE    the headings that have no {#id}
#   markdown links FILE   the targets of the links and images
markdown() {
  perl -CSD -e '
    my ($mode, $file) = @ARGV;
    open my $in, "<:encoding(UTF-8)", $file or die "$file: $!\n";
    my @lines = <$in>;
    chomp @lines;
    if (@lines && $lines[0] eq "---") { shift @lines; while (@lines) { last if shift(@lines) eq "---" } }
    my ($fence, %seen);
    for (@lines) {
      if (defined $fence) { undef $fence if /^\s*\Q$fence\E/; next }
      if (/^\s*(```|~~~)/) { $fence = $1; next }
      if ($mode eq "links") {
        (my $prose = $_) =~ s/`[^`]*`//g;
        print "$1\n" while $prose =~ /\]\(([^)\s]+)/g;
      } elsif (/^#{1,6}\s+(.*?)\s*$/) {
        my $text = $1;
        if ($text =~ /\s\{#([A-Za-z0-9_-]+)\}$/) { print "$1\n" if $mode eq "ids"; next }
        if ($mode eq "noid") { print "$text\n"; next }
        my $id = lc $text;
        $id =~ s/\]\([^)]*\)/]/g;
        $id =~ s/[^\p{L}\p{M}\p{N}\p{Pc} -]//g;
        $id =~ s/ /-/g;
        my $n = $seen{$id}++;
        print $n ? "$id-$n\n" : "$id\n";
      }
    }
  ' "$1" "$2"
}

# chars counts the characters of UTF-8 text: its bytes without the continuation bytes.
chars() { printf '%s' "$1" | LC_ALL=C tr -d '\200-\277' | wc -c | tr -d ' '; }

sections="start guides internals reference"
all="$(find docs -type f -name '*.md' | LC_ALL=C sort)"

if ! $check; then
  bad=0
  while IFS= read -r file; do
    case "$file" in ""|*.zh-CN.md|*/index.md) continue ;; esac
    summary="$(fm "$file" summary)" || summary=""
    if [ -z "$summary" ]; then
      echo "warning: $file has no front matter summary" >&2
      bad=1
      continue
    fi
    echo "$file - $summary"
    when="$(read_when "$file")"
    [ -z "$when" ] || echo "  Read when: $when"
  done <<LIST
$all
LIST
  echo
  echo 'Reminder: before coding, check the "Read when" hints above and read the docs that apply.'
  exit "$bad"
fi

bad=0
problem() { echo "$1" >&2; bad=$((bad + 1)); }

# description FILE MIN MAX
description() {
  local text n
  text="$(fm "$1" description)"
  if [ -z "$text" ]; then
    problem "$1: a user doc needs a description"
    return
  fi
  n="$(chars "$text")"
  if [ "$n" -lt "$2" ] || [ "$n" -gt "$3" ]; then
    problem "$1: the description has $n characters, want $2 to $3"
  fi
  case "$text" in *'`'*) problem "$1: the description has a backtick, write it as plain text" ;; esac
}

# pair FILE checks the Chinese partner of the English user doc FILE.
pair() {
  local en="$1" zh="${1%.md}.zh-CN.md" want have key
  if [ ! -f "$zh" ]; then
    problem "$en has no Chinese partner $zh"
    return
  fi
  if ! front "$zh" >/dev/null; then
    problem "$zh has no front matter, or it is not closed with ---"
    return
  fi
  want="$(scripts/doc-hash.sh "$en")"
  have="$(fm "$zh" translatedFrom)"
  [ "$have" = "$want" ] || problem "$zh: translatedFrom is ${have:-missing} but $en hashes to $want. Update the Chinese, then set it to $want"
  have="$(keys "$zh" | grep -vx translatedFrom || true)"
  [ "$have" = "$(keys "$en")" ] || problem "$zh: the front matter keys must be those of $en plus translatedFrom"
  for key in audience order; do
    [ "$(fm "$zh" $key)" = "$(fm "$en" $key)" ] || problem "$zh: $key differs from $en"
  done
  case "$en" in
    */index.md) [ -n "$(fm "$zh" title)" ] || problem "$zh has no title" ;;
    *) [ -n "$(fm "$zh" summary)" ] || problem "$zh has no summary" ;;
  esac
  while IFS= read -r key; do
    [ -z "$key" ] || problem "$zh: the heading \"$key\" has no {#id}"
  done <<NOID
$(markdown noid "$zh")
NOID
  want="$(markdown ids "$en" | tr '\n' ' ')"
  have="$(markdown ids "$zh" | tr '\n' ' ')"
  [ "$have" = "$want" ] || problem "$zh: the heading ids are [${have% }] but those of $en are [${want% }]"
}

for s in $sections; do
  [ -f "docs/$s/index.md" ] || problem "docs/$s has no index.md"
done

orders="" # lines of "<folder> <order> <file>", section indexes under the folder "docs"
while IFS= read -r file; do
  [ -n "$file" ] || continue
  dir="$(dirname "$file")"
  case "$dir" in
    docs/start|docs/guides|docs/reference) section=user ;;
    docs/internals) section=dev ;;
    *) problem "$file is not in a section folder: docs/start, docs/guides, docs/reference or docs/internals"; continue ;;
  esac

  case "$file" in
    *.zh-CN.md)
      en="${file%.zh-CN.md}.md"
      if [ "$section" = dev ]; then
        problem "$file: dev docs have no Chinese partner, delete it"
      elif [ ! -f "$en" ]; then
        problem "$file has no English file $en"
      fi
      continue
      ;;
  esac

  if ! front "$file" >/dev/null; then
    problem "$file has no front matter, or it is not closed with ---"
    continue
  fi
  audience="$(fm "$file" audience)"
  order="$(fm "$file" order)"
  case "$audience" in
    user|dev) [ "$audience" = "$section" ] || problem "$file has audience $audience but is in $dir, which holds $section docs" ;;
    *) problem "$file needs audience: user or audience: dev" ;;
  esac
  group="$dir"
  case "$file" in
    */index.md)
      group=docs
      [ -n "$(fm "$file" title)" ] || problem "$file has no title"
      awk 'NR > 1 && $0 == "---" { body = 1; next } body && NF && !/^#/ { found = 1 } END { exit !found }' "$file" ||
        problem "$file needs one sentence on what the folder holds"
      ;;
    *)
      [ -n "$(fm "$file" summary)" ] || problem "$file has no summary"
      [ -n "$(read_when "$file")" ] || problem "$file has no read_when"
      [ "$section" = dev ] || description "$file" 70 160
      ;;
  esac
  case "$order" in
    ""|*[!0-9]*) problem "$file needs order: <number>" ;;
    *) orders="$orders$group $order $file
" ;;
  esac
  if [ "$section" = user ]; then
    pair "$file"
    zh="${file%.md}.zh-CN.md"
    case "$file" in
      */index.md) ;;
      *) if [ -f "$zh" ] && front "$zh" >/dev/null; then description "$zh" 25 80; fi ;;
    esac
  fi
done <<LIST
$all
LIST

while IFS= read -r line; do
  [ -z "$line" ] || problem "$line"
done <<DUP
$(printf '%s' "$orders" | awk '{ k = $1 " " $2; if (k in seen) print $3 " and " seen[k] " have the same order " $2; else seen[k] = $3 }')
DUP

linking="$all"
for f in README.md README.zh-CN.md AGENTS.md; do
  [ ! -f "$f" ] || linking="$linking
$f"
done
while IFS= read -r file; do
  [ -n "$file" ] || continue
  while IFS= read -r link; do
    case "$link" in ""|*://*|mailto:*) continue ;; esac
    path="${link%%#*}"
    target="$file"
    [ -z "$path" ] || target="$(dirname "$file")/$path"
    if [ ! -e "$target" ]; then
      problem "$file: the link $link leads to no file"
      continue
    fi
    case "$link" in *"#"*) ;; *) continue ;; esac
    anchor="${link#*#}"
    case "$target" in *.md) ;; *) continue ;; esac
    [ -n "$anchor" ] || continue
    ids="$(markdown ids "$target")" # not piped: grep -q leaving early would fail the pipe
    grep -qxF -- "$anchor" <<<"$ids" || problem "$file: the link $link names no heading of $target"
  done <<LINKS
$(markdown links "$file")
LINKS
done <<LIST
$linking
LIST

if [ "$bad" -gt 0 ]; then
  echo "$bad problem(s) with the docs." >&2
  exit 1
fi
