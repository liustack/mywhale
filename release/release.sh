#!/bin/bash
# Builds, signs, notarizes, checks and uploads a release (docs/internals/release.md).
#
#   make app                     a bundle signed ad hoc, for this Mac only
#   make release                 everything, upload last
#   make release NO_UPLOAD=1     everything but the upload
#   make release UPLOAD_ONLY=1   checks what NO_UPLOAD=1 built again, then uploads it
#   make release TRIAL=1         signs and packs, does not notarize. Never uploadable
#
# Nothing secret lives here or is printed. The Developer ID identity, the
# notarytool profile and the key that signs updates are in the keychain.
#
# Can be set from outside:
#   MAIN             directory of the main package (./cmd/mywhale)
#   ARCH             arm64 or amd64 (arm64)
#   SIGN_IDENTITY    SHA-1 of the identity, when the keychain has several
#   NOTARY_PROFILE   notarytool keychain profile
#   UPDATE_FEED      where installed apps look for updates
#   DOWNLOAD_BASE    where the archive of this version will be
#   COMPUTER         program that builds the one that controls the computer, called
#                    as cmd/computer/build.sh, which takes DSH_PACKAGE from outside
#   CALENDAR         program that builds the one that reads the calendar, called as
#                    cmd/calendar/build.sh
#   UPLOADER         program that uploads, called with the version and the folder
#   UPDATE_KEYCHAIN  keychain file with the update key (the login keychain)
#   UPDATE_KEYS      file with the public update keys
#   NOTES            folder with the release notes, one file for each language of the
#                    app, such as en.md
#   ICON, OUT        icon file and output folder
#   ICON_CAR         the layered icon that macOS 26 and later draw, compiled
#                    (brand/mywhale.car)
set -euo pipefail
# A release is built from go.mod as it is committed, never from a go.work that
# points at folders on this Mac.
export GOWORK=off

root=$(cd "$(dirname "$0")/.." && pwd)
here=$root/release
mode=${1:-all}
if [ "$mode" = all ]; then
	picked=0
	[ "${NO_UPLOAD:-}" = 1 ] && { mode=build; picked=$((picked + 1)); }
	[ "${UPLOAD_ONLY:-}" = 1 ] && { mode=upload; picked=$((picked + 1)); }
	[ "${TRIAL:-}" = 1 ] && { mode=trial; picked=$((picked + 1)); }
	if [ $picked -gt 1 ]; then
		echo "release: choose one of NO_UPLOAD, UPLOAD_ONLY and TRIAL." >&2
		exit 1
	fi
fi

NOTARY_PROFILE=${NOTARY_PROFILE:-swanslides-notary}
UPDATE_KEY_ITEM=mywhale-update-key
UPDATE_KEYS=${UPDATE_KEYS:-$here/update-keys.pub}
ICON=${ICON:-$root/brand/mywhale.icns}
ICON_CAR=${ICON_CAR:-$root/brand/mywhale.car}
ARCH=${ARCH:-arm64}
MAIN=${MAIN:-$root/cmd/mywhale}
UPLOADER=${UPLOADER:-$here/upload-github.sh}
COMPUTER=${COMPUTER:-$root/cmd/computer/build.sh}
CALENDAR=${CALENDAR:-$root/cmd/calendar/build.sh}
# The most the downloads may weigh, in MB (a million bytes). Raise it on
# purpose, with the reason in the commit.
BUDGET_MB=${BUDGET_MB:-31}

die() {
	echo >&2
	echo "release: $*" >&2
	exit 1
}
step() { echo; echo "== $*"; }

# --- What is released ---

version=${VERSION:-$(tr -d '[:space:]' <"$here/version")}
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || die "the version '$version' in release/version is not like 1.2.3."
case "$ARCH" in arm64 | amd64) ;; *) die "ARCH is '$ARCH', not arm64 or amd64." ;; esac
target=darwin-$ARCH
repo=https://github.com/liustack/mywhale/releases
UPDATE_FEED=${UPDATE_FEED:-$repo/latest/download/update-$target.json}
DOWNLOAD_BASE=${DOWNLOAD_BASE:-$repo/download/v$version}
name=mywhale-$version-$ARCH
out=${OUT:-$root/dist}/$version
app=$out/MyWhale.app
helper=$app/Contents/Helpers/mywhale
computer="$app/Contents/Helpers/MyWhale Computer Use.app"
calendar="$app/Contents/Helpers/MyWhale Calendar and Reminders.app"
menu=$app/Contents/PlugIns/FinderMenu.appex
zip=$out/$name.zip
dmg=$out/$name.dmg
feed=$out/update-$target.json
notes=${NOTES:-$here/notes/$version}
# One for each language of the app, English first.
notes_files=("$notes/en.md")
for catalog in "$root"/locales/*.json; do
	tag=$(basename "$catalog" .json)
	[ "$tag" = en ] || notes_files+=("$notes/$tag.md")
done
plist() { /usr/libexec/PlistBuddy -c "Print :$1" "${2:-$app}/Contents/Info.plist"; }

feedtool() { (cd "$root" && go run ./release/feed "$@"); }
# Hands the secret key to a program through a pipe.
with_update_key() {
	security find-generic-password -s "$UPDATE_KEY_ITEM" -w ${UPDATE_KEYCHAIN:+"$UPDATE_KEYCHAIN"} | feedtool "$@"
}

[ "$mode" = app ] || echo "mywhale $version ($target), updates from $UPDATE_FEED"

# --- Ready? Everything missing is said at once ---

missing=()
[ -d "$MAIN" ] || missing+=("The main package: $MAIN is not a directory. Name another with MAIN=.")
[ "$mode" = upload ] || command -v swiftc >/dev/null || missing+=("The Swift compiler, for the item in Finder's menu and the program that reads the calendar. It comes with Xcode and with xcode-select --install.")
if [ "$mode" != upload ] && ! why=$(ARCH=$ARCH "$COMPUTER" --check 2>&1); then
	missing+=("What the program that controls the computer is built from. $why")
fi
case "$mode" in
all | build | trial)
	ids=$(security find-identity -v -p codesigning | grep '"Developer ID Application: ' | awk '{print $2}' | sort -u || true)
	if [ -n "${SIGN_IDENTITY:-}" ]; then
		identity=$SIGN_IDENTITY
	elif [ -z "$ids" ]; then
		missing+=("A Developer ID Application certificate in the keychain to sign with.")
	elif [ "$(echo "$ids" | wc -l | tr -d ' ')" != 1 ]; then
		missing+=("One Developer ID Application identity: the keychain has several. Name one with SIGN_IDENTITY=<its SHA-1>.")
	else
		identity=$ids
	fi
	if [ ! -s "$UPDATE_KEYS" ]; then
		missing+=("The public key that installed apps check updates with, in $UPDATE_KEYS. Make a pair with: make update-key")
	elif ! security find-generic-password -s "$UPDATE_KEY_ITEM" ${UPDATE_KEYCHAIN:+"$UPDATE_KEYCHAIN"} >/dev/null 2>&1; then
		missing+=("The secret key that signs updates, in the keychain as '$UPDATE_KEY_ITEM'. Restore it from its backup, a new one strands every installed app.")
	elif ! with_update_key check-key -keys "$UPDATE_KEYS" >/dev/null 2>&1; then
		missing+=("The secret key '$UPDATE_KEY_ITEM' that belongs to $UPDATE_KEYS: the one in the keychain is another.")
	fi
	for f in "${notes_files[@]}"; do
		grep -qs '[^[:space:]]' "$f" || missing+=("Release notes in $f, what this version changes for the user.")
	done
	;;
esac
case "$mode" in
all | build)
	[ -f "$ICON" ] || missing+=("The icon, $ICON (brand/build.sh makes it).")
	[ -f "$ICON_CAR" ] || missing+=("The layered icon, $ICON_CAR (brand/build.sh makes it).")
	if ! xcrun notarytool history --keychain-profile "$NOTARY_PROFILE" >/dev/null 2>&1; then
		missing+=("The notarytool keychain profile '$NOTARY_PROFILE' (save one with xcrun notarytool store-credentials, or name another with NOTARY_PROFILE=).")
	fi
	;;
esac
case "$mode" in
all | upload)
	if [ ! -x "$UPLOADER" ]; then
		missing+=("The uploader $UPLOADER.")
	elif ! why=$("$UPLOADER" --check "$version" 2>&1); then
		missing+=("$why")
	fi
	;;
app | build | trial) ;;
*) die "unknown mode '$mode'." ;;
esac
if [ ${#missing[@]} -gt 0 ]; then
	echo >&2
	echo "release: not ready. Still needed:" >&2
	for m in "${missing[@]}"; do echo "  - $m" >&2; done
	exit 1
fi

# --- Build ---

# The item in Finder's shortcut menu. Finder loads such things only from a bundle
# of their own inside the app, written with its own framework. No Xcode project:
# it is one small program.
build_menu() {
	local from=$root/cmd/finder cpu=$ARCH
	[ "$cpu" = amd64 ] && cpu=x86_64
	mkdir -p "$menu/Contents/MacOS" "$menu/Contents/Resources"
	cp "$from/Info.plist" "$menu/Contents/Info.plist"
	plutil -replace CFBundleIdentifier -string "$(plist CFBundleIdentifier).finder" "$menu/Contents/Info.plist"
	plutil -replace CFBundleShortVersionString -string "$version" "$menu/Contents/Info.plist"
	plutil -replace CFBundleVersion -string "$version" "$menu/Contents/Info.plist"
	plutil -replace LSMinimumSystemVersion -string "$(plist LSMinimumSystemVersion)" "$menu/Contents/Info.plist"
	cp -R "$from"/*.lproj "$from"/MenuTemplate*.png "$menu/Contents/Resources/"
	swiftc -O -target "$cpu-apple-macos$(plist LSMinimumSystemVersion)" -module-name FinderMenu -parse-as-library -application-extension \
		-framework Cocoa -framework FinderSync -Xlinker -e -Xlinker _NSExtensionMain -o "$menu/Contents/MacOS/FinderMenu" "$from"/*.swift
	strip -x "$menu/Contents/MacOS/FinderMenu"
}

build_app() {
	local stamp=${1:-} ldflags="-s -w" deps mygo
	rm -rf "$app"
	mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
	cp "$here/Info.plist" "$app/Contents/Info.plist"
	[ -z "$stamp" ] || ldflags="$ldflags -X github.com/liustack/mywhale/update.stamp=$stamp"
	# The linker says nothing when -X names a variable that is gone, and mygo
	# would then run in development mode at every user's.
	deps=$(CGO_ENABLED=0 GOOS=darwin GOARCH=$ARCH go -C "$MAIN" list -deps -f '{{.ImportPath}} {{.Dir}}' .)
	mygo=$(awk '$1 == "github.com/egoist/mygo" {print $2}' <<<"$deps")
	if [ -n "$mygo" ]; then
		grep -qx 'var production string' "$mygo"/*.go || die "mygo no longer has the variable 'production' that marks a release build. Look up what its own 'mygo build' links in now."
		ldflags="$ldflags -X github.com/egoist/mygo.production=1"
	fi
	CGO_ENABLED=0 GOOS=darwin GOARCH=$ARCH go -C "$MAIN" build -trimpath \
		-tags mygo_noinspector,mygo_nodownload -ldflags "$ldflags" -o "$app/Contents/MacOS/mywhale" .
	if [ -n "$stamp" ]; then
		LC_ALL=C grep -qF "$stamp" "$app/Contents/MacOS/mywhale" || die "the version did not get into the program. Does $MAIN use the package update?"
	fi
	# The commands whales run. They have the name of the main program, so they are
	# in a folder of their own.
	mkdir -p "$app/Contents/Helpers"
	CGO_ENABLED=0 GOOS=darwin GOARCH=$ARCH go -C "$root" build -trimpath \
		-ldflags "-s -w${stamp:+ -X main.version=$version}" -o "$helper" ./cmd/whalekit
	if [ -n "$stamp" ] && [ "$(go env GOHOSTARCH)" = "$ARCH" ]; then
		[ "$("$helper" --version)" = "mywhale $version" ] || die "the version did not get into the commands for whales."
	fi
	build_menu
	if [ -f "$ICON" ]; then export ICON; fi
	if [ -f "$ICON_CAR" ]; then export ICON_CAR; fi
	ARCH=$ARCH "$COMPUTER" "$app/Contents/Helpers" "$version"
	ARCH=$ARCH CALLER=$(plist CFBundleIdentifier) "$CALENDAR" "$app/Contents/Helpers" "$version"
	# What is in the two Go programs is read from them, so nothing can be left out.
	(cd "$root" && go run ./release/licenses -out "$app/Contents/Resources/Acknowledgements.txt" -libraries page/build/lib -libraries connector/chrome/lib -libraries cmd/computer/licenses \
		"$app/Contents/MacOS/mywhale=$MAIN" "$helper=$root/cmd/whalekit") ||
		die "the licenses of what is in the app are not all there, see above."
	plutil -replace CFBundleShortVersionString -string "$version" "$app/Contents/Info.plist"
	plutil -replace CFBundleVersion -string "$version" "$app/Contents/Info.plist"
	printf 'APPL????' >"$app/Contents/PkgInfo"
	# A folder for each language is what makes macOS say its own words, as in
	# the open panel, in it. The name of the app is the same in all of them.
	local catalog lproj
	for catalog in "$root"/locales/*.json; do
		lproj=$app/Contents/Resources/$(basename "$catalog" .json).lproj
		mkdir -p "$lproj"
		echo '/* The same in every language. */' >"$lproj/InfoPlist.strings"
	done
	if [ -f "$ICON" ]; then
		cp "$ICON" "$app/Contents/Resources/AppIcon.icns"
		plutil -replace CFBundleIconFile -string AppIcon "$app/Contents/Info.plist"
	fi
	# From macOS 26 the system draws the icon from its layers. With the .icns
	# alone it puts the tile on a grey plate.
	if [ -f "$ICON_CAR" ]; then
		cp "$ICON_CAR" "$app/Contents/Resources/Assets.car"
		plutil -replace CFBundleIconName -string mywhale "$app/Contents/Info.plist"
	fi
	xattr -cr "$app"
}

# What Finder and the system want of the item in Finder's menu. They say nothing
# when it is not so, the item is just not there.
check_menu() {
	local d key
	d=$(codesign -d --entitlements - --xml "$menu" 2>/dev/null || true)
	d=$(plutil -extract 'com\.apple\.security\.app-sandbox' raw -o - - <<<"$d" 2>/dev/null || true)
	[ "$d" = true ] || die "the item in Finder's menu is not signed for the sandbox, Finder would not load it."
	[ "$(plist CFBundleIdentifier "$menu")" = "$(plist CFBundleIdentifier).finder" ] ||
		die "the identifier of the item in Finder's menu is $(plist CFBundleIdentifier "$menu"), it has to begin with the one of the app."
	for key in CFBundleShortVersionString CFBundleVersion; do
		[ "$(plist $key "$menu")" = "$version" ] || die "the item in Finder's menu is version $(plist $key "$menu"), this release is $version."
	done
}

# macOS gives the permissions to this one by its identifier and signature, and dsh
# understands the version it was made for.
check_computer() {
	local key want signed
	want=$(plist CFBundleIdentifier).computer
	[ "$(plist CFBundleIdentifier "$computer")" = "$want" ] ||
		die "the identifier of the program that controls the computer is $(plist CFBundleIdentifier "$computer"), it has to be $want."
	signed=$(codesign -d --verbose=2 "$computer" 2>&1 || true)
	grep -qxF "Identifier=$want" <<<"$signed" || die "the program that controls the computer is not signed as $want."
	for key in CFBundleShortVersionString CFBundleVersion; do
		[ "$(plist $key "$computer")" = "$version" ] || die "the program that controls the computer is version $(plist $key "$computer"), this release is $version."
	done
	want=$(tr -d '[:space:]' <"$root/cmd/computer/harness-version")
	[ "$(plist MyWhaleHarnessVersion "$computer")" = "$want" ] ||
		die "the program that controls the computer is made for dsh $(plist MyWhaleHarnessVersion "$computer"), this MyWhale works with $want."
}

# The same for this one. Besides, macOS says no without a word when the entitlement is
# missing, and without a caller any program on the Mac could change the calendar
# through it, around the questions the app asks.
check_calendar() {
	local key want signed
	want=$(plist CFBundleIdentifier).calendar
	[ "$(plist CFBundleIdentifier "$calendar")" = "$want" ] ||
		die "the identifier of the program that reads the calendar is $(plist CFBundleIdentifier "$calendar"), it has to be $want."
	signed=$(codesign -d --verbose=2 "$calendar" 2>&1 || true)
	grep -qxF "Identifier=$want" <<<"$signed" || die "the program that reads the calendar is not signed as $want."
	for key in CFBundleShortVersionString CFBundleVersion; do
		[ "$(plist $key "$calendar")" = "$version" ] || die "the program that reads the calendar is version $(plist $key "$calendar"), this release is $version."
	done
	[ "$(plist MyWhaleCaller "$calendar")" = "$(plist CFBundleIdentifier)" ] ||
		die "the program that reads the calendar works for '$(plist MyWhaleCaller "$calendar")', it has to be this app alone."
	signed=$(codesign -d --entitlements - --xml "$calendar" 2>/dev/null || true)
	signed=$(plutil -extract 'com\.apple\.security\.personal-information\.calendars' raw -o - - <<<"$signed" 2>/dev/null || true)
	[ "$signed" = true ] || die "the program that reads the calendar is not signed with the entitlement for it, macOS would never ask the user."
}

# From macOS 26 the system draws an icon from its layers. One that brings only the
# picture of a tile is made small and put on a grey plate, in the Dock and in
# System Settings alike.
check_icons() {
	local b
	for b in "$app" "$computer" "$calendar"; do
		[ "$(plist CFBundleIconName "$b" 2>/dev/null)" = mywhale ] && [ -s "$b/Contents/Resources/Assets.car" ] ||
			die "${b##*/} is without the layered icon (Contents/Resources/Assets.car and CFBundleIconName, from brand/mywhale.car)."
	done
}

if [ "$mode" = app ]; then
	build_app
	codesign --force --sign - "$helper"
	codesign --force --sign - --options runtime "$computer"
	codesign --force --sign - --options runtime --entitlements "$root/cmd/calendar/entitlements.plist" "$calendar"
	codesign --force --sign - --entitlements "$root/cmd/finder/entitlements.plist" "$menu"
	codesign --force --sign - --entitlements "$here/entitlements.plist" "$app"
	codesign --verify --deep --strict "$app"
	check_menu
	check_computer
	check_calendar
	check_icons
	echo "$app"
	exit 0
fi

# --- Checks of what was built, run again before an upload ---

check_signature() {
	step "Signature"
	# Also finds what is not signed inside, or was signed again after the app.
	codesign --verify --deep --strict --verbose=2 "$app" || die "the signature of the app does not hold, see above."
	# Everything that holds code must be known here. A new helper program needs
	# its own signature, made before the app's.
	local found f d
	found=$(find "$app" -type f -print0 | xargs -0 file --no-pad | sed -n 's/^\(.*\): Mach-O.*/\1/p' | LC_ALL=C sort -u)
	[ "$found" = "$calendar/Contents/MacOS/mywhale-calendar
$computer/Contents/MacOS/mywhale-computer
$helper
$app/Contents/MacOS/mywhale
$menu/Contents/MacOS/FinderMenu" ] || die "the app holds other code than this script signs:
$found"
	for f in "$app" "$app/Contents/MacOS/mywhale" "$helper" "$computer" "$calendar" "$menu"; do
		d=$(codesign -d --verbose=4 "$f" 2>&1)
		grep -q 'Authority=Developer ID Application' <<<"$d" || die "${f#"$out"/} is not signed with Developer ID."
		grep -Eq 'flags=0x[0-9a-f]+\([^)]*runtime' <<<"$d" || die "${f#"$out"/} does not use the hardened runtime."
		grep -q '^Timestamp=' <<<"$d" || die "${f#"$out"/} has no secure timestamp."
	done
	d=$(codesign -d --entitlements - --xml "$menu" 2>/dev/null || true)
	if grep -q 'get-task-allow' <<<"$d"; then die "the item in Finder's menu can be debugged by others (get-task-allow)."; fi
	d=$(codesign -d --entitlements - --xml "$computer" 2>/dev/null || true)
	if grep -q 'get-task-allow' <<<"$d"; then die "the program that controls the computer can be debugged by others (get-task-allow)."; fi
	d=$(codesign -d --entitlements - --xml "$calendar" 2>/dev/null || true)
	if grep -q 'get-task-allow' <<<"$d"; then die "the program that reads the calendar can be debugged by others (get-task-allow)."; fi
	check_menu
	check_computer
	check_calendar
	check_icons
	d=$(codesign -d --entitlements - --xml "$app" 2>/dev/null || true)
	if grep -q 'get-task-allow' <<<"$d"; then die "the app can be debugged by others (get-task-allow)."; fi
	if grep -Eq 'com\.apple\.developer\.|com\.apple\.application-identifier' <<<"$d" && [ ! -f "$app/Contents/embedded.provisionprofile" ]; then
		die "the app has entitlements that need a provisioning profile, and has none."
	fi
	[ "$(plist CFBundleShortVersionString)" = "$version" ] || die "the built app is version $(plist CFBundleShortVersionString), this release is $version."
	echo "Developer ID, hardened runtime, timestamp."
}

check_notarized() {
	step "Gatekeeper and the stapled tickets"
	local said
	said=$(spctl --assess --type execute --verbose=2 "$app" 2>&1) || true
	grep -q 'source=Notarized Developer ID' <<<"$said" || die "Gatekeeper doesn't see the app as notarized: $said"
	xcrun stapler validate "$app"
	said=$(spctl --assess --type open --context context:primary-signature --verbose=2 "$dmg" 2>&1) || true
	grep -q 'source=Notarized Developer ID' <<<"$said" || die "Gatekeeper doesn't see the disk image as notarized: $said"
	xcrun stapler validate "$dmg"
}

check_files() {
	step "Downloads and the update information"
	local f bytes look
	for f in "$zip" "$dmg" "$feed"; do [ -f "$f" ] || die "$f is missing: run make release NO_UPLOAD=1 first."; done
	codesign --verify --strict "$dmg"
	for f in "$zip" "$dmg"; do
		bytes=$(stat -f %z "$f")
		printf '%s: %.1f MB (budget %s MB)\n' "${f##*/}" "$(echo "$bytes / 1000000" | bc -l)" "$BUDGET_MB"
		[ "$bytes" -le $((BUDGET_MB * 1000000)) ] || die "${f##*/} is over its budget of $BUDGET_MB MB (BUDGET_MB in release/release.sh)."
	done
	# What users get is what is in the zip, so that is what is looked at.
	look=$(mktemp -d)
	ditto -x -k "$zip" "$look"
	codesign --verify --deep --strict "$look/MyWhale.app" || die "the app in the zip is damaged."
	[ "$mode" = trial ] || xcrun stapler validate -q "$look/MyWhale.app" || die "the app in the zip has no ticket."
	diff -r "$app" "$look/MyWhale.app" >/dev/null || die "the app in the zip is not the one that was checked."
	rm -rf "$look"
	feedtool verify -keys "$UPDATE_KEYS" -feed "$feed" -archive "$zip" -version "$version" \
		-app "$(plist CFBundleIdentifier)" -target "$target" -url "$DOWNLOAD_BASE/$name.zip" >/dev/null ||
		die "installed apps would refuse this update information."
	echo "${feed##*/}: version $version, signed, pointing at $DOWNLOAD_BASE/$name.zip"
}

upload() {
	step "Upload"
	"$UPLOADER" "$version" "$out"
}

if [ "$mode" = upload ]; then
	[ -d "$app" ] || die "$app is missing: run make release NO_UPLOAD=1 first."
	[ -f "$out/uncommitted.txt" ] && [ ! -s "$out/uncommitted.txt" ] || die "this build was made with changes not committed. Commit them, then make release NO_UPLOAD=1 again."
	[ "$(cat "$out/commit.txt")" = "$(git -C "$root" rev-parse HEAD)" ] || die "this build is from another commit than the one checked out."
	check_signature
	check_notarized
	check_files
	upload
	exit 0
fi

# --- 1. Build ---

step "Build"
rm -rf "$out"
mkdir -p "$out"
# What is released is a commit.
git -C "$root" rev-parse HEAD >"$out/commit.txt"
git -C "$root" status --porcelain >"$out/uncommitted.txt"
# So is every module that go.mod takes from a folder next door. Its commit is
# written down in modules.txt, go.mod doesn't say it.
modules=$(CGO_ENABLED=0 GOOS=darwin GOARCH=$ARCH go -C "$MAIN" list -deps \
	-f '{{with .Module}}{{with .Replace}}{{if not .Version}}{{$.Module.Path}} {{.Dir}}{{end}}{{end}}{{end}}' .)
: >"$out/modules.txt"
while read -r module dir; do
	[ -n "$module" ] || continue
	if ! commit=$(git -C "$dir" rev-parse HEAD 2>/dev/null); then
		echo "$module comes from a folder that is not in git" >>"$out/uncommitted.txt"
		continue
	fi
	echo "$module $commit" >>"$out/modules.txt"
	git -C "$dir" status --porcelain . | sed "s|^|$module: |" >>"$out/uncommitted.txt"
done < <(sort -u <<<"$modules")
if [ -s "$out/modules.txt" ]; then
	echo "From folders next door:"
	sed 's/^/  /' "$out/modules.txt"
fi
if [ -s "$out/uncommitted.txt" ]; then
	[ "$mode" = all ] && die "there are changes not committed:
$(cat "$out/uncommitted.txt")
Commit them first: a release is built from a commit."
	echo "release: building with changes not committed. This build can't be uploaded:"
	sed 's/^/  /' "$out/uncommitted.txt"
fi
[ "$mode" = trial ] && echo "This is a trial, not notarized." >>"$out/uncommitted.txt"
stamp=$(feedtool stamp -version "$version" -feed "$UPDATE_FEED" -keys "$UPDATE_KEYS")
build_app "$stamp"

# --- 2. Sign ---

# Apple's timestamp server now and then gives no answer.
sign() {
	local try
	for try in 1 2 3; do
		codesign --force --timestamp --sign "$identity" "$@" && return
		sleep $((try * 5))
	done
	die "signing failed three times, see above."
}

step "Sign"
# What is inside first, the signature of the app covers it. It needs none of the
# entitlements of the app.
sign --options runtime --identifier "$(plist CFBundleIdentifier).whalekit" "$helper"
# These two are bundles with identifiers of their own, which macOS keeps the
# permissions by.
sign --options runtime "$computer"
sign --options runtime --entitlements "$root/cmd/calendar/entitlements.plist" "$calendar"
# Finder loads this one only when it is signed for the sandbox.
sign --options runtime --entitlements "$root/cmd/finder/entitlements.plist" "$menu"
sign --options runtime --entitlements "$here/entitlements.plist" "$app"
check_signature

# --- 3. Notarize the app, so that a copy dragged out of the disk image
# carries its own ticket ---

# Submits a file to Apple's notary service and waits. Dies unless the answer
# is Accepted, and leaves Apple's log beside the build.
notarize() {
	local file=$1 tag=$2 status id
	xcrun notarytool submit "$file" --keychain-profile "$NOTARY_PROFILE" --wait --output-format json >"$out/$tag.json" || true
	status=$(plutil -extract status raw "$out/$tag.json" 2>/dev/null || echo unknown)
	id=$(plutil -extract id raw "$out/$tag.json" 2>/dev/null || echo "")
	echo "notarytool: $status${id:+ (submission $id)}"
	# Apple asks to read the log even when it accepts: it may hold warnings.
	[ -n "$id" ] && xcrun notarytool log "$id" --keychain-profile "$NOTARY_PROFILE" "$out/$tag-log.json" >/dev/null 2>&1 &&
		echo "Apple's log: $out/$tag-log.json"
	[ "$status" = Accepted ] || die "notarization of ${file##*/} returned $status."
}

if [ "$mode" != trial ]; then
	step "Notarize the app (this takes a few minutes)"
	ditto -c -k --keepParent "$app" "$out/notarize.zip"
	notarize "$out/notarize.zip" notary-app
	rm -f "$out/notarize.zip"
	xcrun stapler staple "$app"
fi

# --- 4. The zip for updates and the disk image for people ---

step "Pack"
ditto -c -k --keepParent "$app" "$zip"
image=$out/image
mkdir -p "$image"
ditto "$app" "$image/MyWhale.app"
ln -s /Applications "$image/Applications"
hdiutil create -quiet -volname MyWhale -srcfolder "$image" -fs HFS+ -format ULMO -ov "$dmg"
rm -rf "$image"
sign --identifier "$(plist CFBundleIdentifier).dmg" "$dmg"
if [ "$mode" != trial ]; then
	step "Notarize the disk image"
	notarize "$dmg" notary-dmg
	xcrun stapler staple "$dmg"
	check_notarized
fi

# --- 5. The signed update information ---

step "Update information"
with_update_key sign -feed "$feed" -archive "$zip" -version "$version" -app "$(plist CFBundleIdentifier)" \
	-target "$target" -minimum-os "$(plist LSMinimumSystemVersion)" -url "$DOWNLOAD_BASE/$name.zip" -notes "$notes"
# The page of the release on GitHub has them all, one after the other.
for f in "${notes_files[@]}"; do
	[ "$f" = "${notes_files[0]}" ] || echo
	printf '%s\n' "$(cat "$f")"
done >"$out/notes.md"
check_files

case "$mode" in
trial)
	echo
	echo "Signed and packed MyWhale $version in $out. It is not notarized and cannot be uploaded."
	;;
build)
	echo
	echo "Built, notarized and checked MyWhale $version in $out. Nothing was uploaded."
	if [ -s "$out/uncommitted.txt" ]; then
		echo "It was built with changes not committed, so it can't be uploaded."
	else
		echo "To publish this build: make release UPLOAD_ONLY=1"
	fi
	;;
all) upload ;;
esac
