#!/bin/sh
# Draws every size of the icon from its sources: brand/mywhale.icon, and
# brand/mywhale-icon-16.svg for the two smallest, where the layers blur.
# Needs Xcode 26 or later, librsvg and imagemagick.
set -eu
cd "$(dirname "$0")"
xcode=$(dirname "$(dirname "$(xcode-select -p)")")
ictool="$xcode/Contents/Applications/Icon Composer.app/Contents/Executables/ictool"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
set=$tmp/mywhale.iconset
mkdir "$set"

# large N FILE draws the layered icon on Apple's grid: the tile takes 824 of
# 1024, over a soft shadow.
large() {
	tile=$(( ($1 * 824 + 512) / 1024 ))
	blur=$(( ($1 * 10 + 512) / 1024 ))
	drop=$(( ($1 * 12 + 512) / 1024 ))
	"$ictool" mywhale.icon --export-image --output-file "$tmp/tile.png" --platform macOS --rendition Default \
		--width "$tile" --height "$tile" --scale 1 >/dev/null
	# It comes in Display P3, and leaves in sRGB.
	sips -m "/System/Library/ColorSync/Profiles/sRGB Profile.icc" "$tmp/tile.png" >/dev/null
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

# The one color picture beside the item in Finder's shortcut menu.
rsvg-convert -w 16 -h 16 mywhale-menu.svg -o ../cmd/finder/MenuTemplate.png
rsvg-convert -w 32 -h 32 mywhale-menu.svg -o ../cmd/finder/MenuTemplate@2x.png
