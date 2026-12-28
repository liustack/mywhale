#!/bin/bash
# Builds "MyWhale Computer Use.app", the program that macOS gives the permissions
# to control the computer and to see the screen. It is not signed here.
#
#   cmd/computer/build.sh <folder to put it in> [version]
#   cmd/computer/build.sh --check    says what is missing to build it, if anything
#
# The Swift comes from the installed dsh (MIT, dsh-cua-macos/native), of the one
# version in harness-version, checked against source.sha256. mywhale.patch is all
# we change of it, and GuideSpot.swift, which says where the card next to System
# Settings goes, is all we add. The licenses of its authors go into the bundle.
#
#   DSH_PACKAGE   folder of the package @deepseek-ai/dsh, by default the one of
#                 the dsh in PATH
#   ARCH          arm64 or amd64 (arm64)
#   ICON          icon file (brand/mywhale.icns)
#   ICON_CAR      the layered icon, compiled (brand/mywhale.car)
#
# For another version of dsh: put it into harness-version, see that the patch
# still fits, write source.sha256 again with --checksums, and go through the list
# in docs/internals/testing.md on a real Mac.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

die() {
	echo "computer: $*" >&2
	exit 1
}

wanted=$(tr -d '[:space:]' <"$here/harness-version")
if [ -z "${DSH_PACKAGE:-}" ]; then
	bin=$(command -v dsh) || die "dsh $wanted is not installed, the helper is built from its source. DSH_PACKAGE= names the folder of its package."
	DSH_PACKAGE=$(cd "$(dirname "$(realpath "$bin")")/.." && pwd)
fi
parts=$DSH_PACKAGE/node_modules/@deepseek-ai
manifest=$parts/dsh-cua-macos/package.json
[ -f "$manifest" ] || die "there is no source of the helper in $DSH_PACKAGE."
got=$(plutil -extract version raw -o - "$manifest")
[ "$got" = "$wanted" ] || die "the source in $DSH_PACKAGE is of dsh $got, the helper is made for $wanted (cmd/computer/harness-version)."

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/source"
cp -R "$parts/dsh-cua-macos/native/Sources" "$parts/dsh-cua-macos/native/LICENSE.cua-driver" "$tmp/source/"
cp "$parts/dsh-cua/LICENSE" "$tmp/source/LICENSE"
sums() { (cd "$tmp/source" && find . -type f | sed 's|^\./||' | LC_ALL=C sort | while read -r f; do shasum -a 256 "$f"; done); }
if [ "${1:-}" = --checksums ]; then
	sums >"$here/source.sha256"
	exit 0
fi
sums | diff "$here/source.sha256" - >&2 || die "the source of the helper is not the one that was looked at, see the lines above."
cmp "$tmp/source/LICENSE" "$here/licenses/deepseek-harness/LICENSE" && cmp "$tmp/source/LICENSE.cua-driver" "$here/licenses/cua-driver/LICENSE" ||
	die "the licenses in cmd/computer/licenses are not those of the source."

ARCH=${ARCH:-arm64}
ICON=${ICON:-$root/brand/mywhale.icns}
ICON_CAR=${ICON_CAR:-$root/brand/mywhale.car}
cpu=$ARCH
[ "$cpu" = amd64 ] && cpu=x86_64
# The first one with the calls that tell some applications from all of them.
sdk=$(xcrun --sdk macosx --show-sdk-version)
[ "$(printf '27.3\n%s\n' "$sdk" | sort -V | head -1)" = 27.3 ] || die "needs the SDK of macOS 27.3 or later, this one is $sdk."

[ "${1:-}" != --check ] || exit 0
out=${1:?say where to put it}
version=${2:-0.0.0}

# Compiling takes a minute or two, so what was made of the same is kept.
key=$(cat "$here/source.sha256" "$here/mywhale.patch" "$here/GuideSpot.swift" <(echo "$cpu $sdk" && swiftc --version 2>&1) | shasum -a 256 | cut -c1-16)
kept=$root/build/computer/$key/mywhale-computer
if [ ! -x "$kept" ]; then
	patch -s -p0 -F0 -d "$tmp/source/Sources" <"$here/mywhale.patch" || die "mywhale.patch does not fit the source."
	cp "$here/GuideSpot.swift" "$tmp/source/Sources/CuaNative/"
	swiftc -O -whole-module-optimization -swift-version 6 -suppress-warnings -parse-as-library -module-name CuaNative \
		-target "$cpu-apple-macos$(plutil -extract LSMinimumSystemVersion raw -o - "$here/Info.plist")" \
		-o "$tmp/mywhale-computer" "$tmp"/source/Sources/CuaNative/*.swift
	strip -x "$tmp/mywhale-computer"
	mkdir -p "$(dirname "$kept")"
	mv "$tmp/mywhale-computer" "$kept"
fi

bundle="$out/MyWhale Computer Use.app"
rm -rf "$bundle"
mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources"
cp "$kept" "$bundle/Contents/MacOS/mywhale-computer"
cp "$here/Info.plist" "$bundle/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$version" "$bundle/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$bundle/Contents/Info.plist"
plutil -replace MyWhaleHarnessVersion -string "$wanted" "$bundle/Contents/Info.plist"
printf 'APPL????' >"$bundle/Contents/PkgInfo"
# System Settings and the card show it small. The large pictures would weigh more
# than the program.
iconutil -c iconset -o "$tmp/icon.iconset" "$ICON"
rm -f "$tmp"/icon.iconset/*512x512* "$tmp"/icon.iconset/icon_256x256@2x.png
iconutil -c icns -o "$bundle/Contents/Resources/AppIcon.icns" "$tmp/icon.iconset"
# What macOS 26 and later draw the icon from. Info.plist names it.
cp "$ICON_CAR" "$bundle/Contents/Resources/Assets.car"
cp "$tmp/source/LICENSE" "$bundle/Contents/Resources/LICENSE.deepseek-harness"
cp "$tmp/source/LICENSE.cua-driver" "$bundle/Contents/Resources/LICENSE.cua-driver"
xattr -cr "$bundle"
