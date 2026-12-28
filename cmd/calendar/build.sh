#!/bin/bash
# Builds "MyWhale Calendar and Reminders.app", the program that macOS gives the
# permissions for the calendar and the reminders to. It is not signed here.
#
#   cmd/calendar/build.sh <folder to put it in> [version]
#
#   ARCH     arm64 or amd64 (arm64)
#   ICON     icon file (brand/mywhale.icns)
#   ICON_CAR the layered icon, compiled (brand/mywhale.car)
#   CALLER   identifier of the only application it works for. Without it, as when
#            a developer builds it, it works for any
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${1:?say where to put it}
version=${2:-0.0.0}
ARCH=${ARCH:-arm64}
ICON=${ICON:-$root/brand/mywhale.icns}
ICON_CAR=${ICON_CAR:-$root/brand/mywhale.car}
cpu=$ARCH
[ "$cpu" = amd64 ] && cpu=x86_64

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bundle="$out/MyWhale Calendar and Reminders.app"
rm -rf "$bundle"
mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources"
cp "$here/Info.plist" "$bundle/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "$version" "$bundle/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$bundle/Contents/Info.plist"
plutil -replace MyWhaleCaller -string "${CALLER:-}" "$bundle/Contents/Info.plist"
printf 'APPL????' >"$bundle/Contents/PkgInfo"
cp -R "$here"/*.lproj "$bundle/Contents/Resources/"
swiftc -O -whole-module-optimization -swift-version 5 -module-name MyWhaleCalendar \
	-target "$cpu-apple-macos$(plutil -extract LSMinimumSystemVersion raw -o - "$here/Info.plist")" \
	-o "$bundle/Contents/MacOS/mywhale-calendar" "$here"/*.swift
strip -x "$bundle/Contents/MacOS/mywhale-calendar"
# macOS shows it small. The large pictures would weigh more than the program.
iconutil -c iconset -o "$tmp/icon.iconset" "$ICON"
rm -f "$tmp"/icon.iconset/*512x512* "$tmp"/icon.iconset/icon_256x256@2x.png
iconutil -c icns -o "$bundle/Contents/Resources/AppIcon.icns" "$tmp/icon.iconset"
# What macOS 26 and later draw the icon from. Info.plist names it.
cp "$ICON_CAR" "$bundle/Contents/Resources/Assets.car"
xattr -cr "$bundle"
