#!/bin/sh
# Makes the icon of the app from its sources.
#
#   mywhale.icon        the layered icon, in the format of Icon Composer: the sky
#                       is its fill, the sea, the belly, the whale and the spout
#                       are flat layers. From macOS 26 the system draws the shape,
#                       the edge and the shadow itself. An icon that brings its own
#                       tile is put on a grey plate there, so nothing here draws one.
#   mywhale-icon.svg    the same picture as a tile, for systems before macOS 26
#   mywhale-icon-16.svg the tile for 16 and 32 pixels, where the spout blurs
#
# Writes mywhale.car (goes into a bundle as Contents/Resources/Assets.car, with
# CFBundleIconName mywhale), mywhale.icns (CFBundleIconFile) and
# mywhale-icon.png. Needs Xcode 26 or later, librsvg and imagemagick.
set -eu
cd "$(dirname "$0")"
here=$(pwd -P)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
set=$tmp/mywhale.iconset
mkdir "$set" "$tmp/car"

# actool does not read a path from where it is called, so it gets a whole one.
xcrun actool "$here/mywhale.icon" --compile "$tmp/car" --platform macosx --minimum-deployment-target 13.0 \
	--app-icon mywhale --output-partial-info-plist "$tmp/car/partial.plist" >"$tmp/actool.log" 2>&1 || {
	cat "$tmp/actool.log" >&2
	exit 1
}
[ -s "$tmp/car/Assets.car" ] || {
	cat "$tmp/actool.log" >&2
	echo "build.sh: actool made no Assets.car from mywhale.icon." >&2
	exit 1
}
cp "$tmp/car/Assets.car" mywhale.car

# large N FILE draws the tile on Apple's grid for those systems: it takes 824 of
# 1024, over a soft shadow.
large() {
	tile=$(( ($1 * 824 + 512) / 1024 ))
	blur=$(( ($1 * 10 + 512) / 1024 ))
	drop=$(( ($1 * 12 + 512) / 1024 ))
	rsvg-convert -w "$tile" -h "$tile" mywhale-icon.svg -o "$tmp/tile.png"
	magick -size "$1x$1" xc:none \
		\( "$tmp/tile.png" -background black -shadow "30x$blur+0+0" +repage \) -gravity center -geometry "+0+$drop" -composite \
		"$tmp/tile.png" -gravity center -geometry +0+0 -composite "$2"
}
small() { rsvg-convert -w "$1" -h "$1" mywhale-icon-16.svg -o "$2"; }

small 16 "$set/icon_16x16.png"
small 32 "$set/icon_16x16@2x.png"
small 32 "$set/icon_32x32.png"
large 64 "$set/icon_32x32@2x.png"
for n in 128 256 512; do
	large $n "$set/icon_${n}x$n.png"
	large $((n * 2)) "$set/icon_${n}x$n@2x.png"
done
iconutil -c icns "$set" -o mywhale.icns
cp "$set/icon_512x512@2x.png" mywhale-icon.png
