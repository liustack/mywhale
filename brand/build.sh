#!/bin/sh
# Draws every size of the icon from its sources: brand/mywhale-icon.svg, the
# felt tile, and brand/mywhale-icon-16.svg for the two smallest, where the
# spout and the grain blur. Needs librsvg and imagemagick.
set -eu
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
set=$tmp/mywhale.iconset
mkdir "$set"

# large N FILE draws the tile on Apple's grid: it takes 824 of 1024, over a
# soft shadow. From 256 up it gets the grain of felt, which is noise below.
large() {
	tile=$(( ($1 * 824 + 512) / 1024 ))
	blur=$(( ($1 * 10 + 512) / 1024 ))
	drop=$(( ($1 * 12 + 512) / 1024 ))
	rsvg-convert -w "$tile" -h "$tile" mywhale-icon.svg -o "$tmp/tile.png"
	if [ "$1" -ge 256 ]; then
		magick "$tmp/tile.png" -channel RGB -seed 7 -attenuate 0.22 +noise Gaussian +channel "$tmp/tile.png"
	fi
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
