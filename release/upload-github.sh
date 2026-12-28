#!/bin/bash
# Publishes a release on GitHub. release.sh calls it with the version and the
# folder that holds the files, and with --check and the version beforehand to
# hear what is missing.
#
# The files go into a draft, which nobody sees. Publishing the draft is one
# step, so installed apps never find update information whose archive is not
# there yet.
set -euo pipefail

repo=${GITHUB_REPO:-liustack/mywhale}
root=$(cd "$(dirname "$0")/.." && pwd)
fail() {
	echo "$*" >&2
	exit 1
}

if [ "${1:-}" = --check ]; then
	tag=v$2
	command -v gh >/dev/null 2>&1 || fail "The gh CLI, to upload to GitHub."
	gh auth status >/dev/null 2>&1 || fail "A login of the gh CLI (gh auth login)."
	head=$(git -C "$root" rev-parse HEAD)
	gh api "repos/$repo/commits/$head" --silent 2>/dev/null || fail "This commit on GitHub: push it first, the tag points at it."
	releases=$(gh release list --repo "$repo" --limit 100 --json tagName --jq '.[].tagName') || fail "The list of releases of $repo."
	if grep -qx "$tag" <<<"$releases"; then fail "A new version: $tag is on GitHub already, released or as a draft an earlier upload left (release/version)."; fi
	last=$(gh release list --repo "$repo" --exclude-drafts --exclude-pre-releases --limit 100 --json tagName --jq '.[].tagName' | sed 's/^v//' | sort -V | tail -1)
	if [ -n "$last" ] && [ "$(printf '%s\n%s\n' "$last" "$2" | sort -V | tail -1)" != "$2" ]; then
		fail "A version above $last, the newest released (release/version)."
	fi
	exit 0
fi

version=$1 dir=$2 tag=v$1
shopt -s nullglob
files=("$dir"/mywhale-"$version"-*.zip "$dir"/mywhale-"$version"-*.dmg "$dir"/update-darwin-*.json)
[ ${#files[@]} -ge 3 ] || fail "upload: the files of $version are not all in $dir."
gh release create "$tag" --repo "$repo" --draft --title "mywhale $version" --notes-file "$dir/notes.md" \
	--target "$(cat "$dir/commit.txt")" "${files[@]}"
# DRAFT_ONLY=1 stops here, for a person to try the download first.
if [ "${DRAFT_ONLY:-}" = 1 ]; then
	echo "mywhale $version is a draft on GitHub. After trying it: gh release edit $tag --repo $repo --draft=false --latest"
	exit 0
fi
gh release edit "$tag" --repo "$repo" --draft=false --latest
echo "Released mywhale $version."
