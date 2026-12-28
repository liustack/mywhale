#!/bin/bash
# Puts what a release is signed with into a keychain of its own, on a machine
# that starts with none of it (GitHub's, .github/workflows/release.yml).
# release.sh then finds it all where it looks on a Mac of ours.
#
# From the environment, none of it printed:
#   MAC_CERT_P12                  the Developer ID Application certificate with its key, a .p12 in base64
#   MAC_CERT_PASSWORD             the password of that .p12
#   APPLE_ID                      the Apple ID that notarizes
#   APPLE_APP_SPECIFIC_PASSWORD   an app-specific password of it
#   APPLE_TEAM_ID                 the team of the certificate
#   UPDATE_KEY                    the key that signs updates, as "make update-key" put it into the keychain
#   NOTARY_PROFILE                the name release.sh asks notarytool for
#   RUNNER_TEMP                   a folder that goes away with the machine
set -euo pipefail

for name in MAC_CERT_P12 MAC_CERT_PASSWORD APPLE_ID APPLE_APP_SPECIFIC_PASSWORD APPLE_TEAM_ID UPDATE_KEY NOTARY_PROFILE RUNNER_TEMP; do
	[ -n "${!name:-}" ] || {
		echo "ci-keychain: $name is not set (docs/internals/release.md)." >&2
		exit 1
	}
done

# A secret pasted or piped in may end in a newline, and none of these has a
# blank in it.
for name in APPLE_ID APPLE_APP_SPECIFIC_PASSWORD APPLE_TEAM_ID UPDATE_KEY; do
	printf -v "$name" %s "$(tr -d '[:space:]' <<<"${!name}")"
done
keychain=$RUNNER_TEMP/release.keychain-db
password=$(openssl rand -hex 24)
security create-keychain -p "$password" "$keychain"
security set-keychain-settings -lut 21600 "$keychain"
security unlock-keychain -p "$password" "$keychain"
# First in the list, and the default: notarytool and release.sh ask no other.
# shellcheck disable=SC2046
security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')
security default-keychain -s "$keychain"

# security tells what a file is by its name, unless told.
p12=$RUNNER_TEMP/certificate.p12
trap 'rm -f "$p12"' EXIT
base64 --decode <<<"$MAC_CERT_P12" >"$p12"
security import "$p12" -f pkcs12 -k "$keychain" -P "$MAC_CERT_PASSWORD" -T /usr/bin/codesign -T /usr/bin/security >/dev/null
security find-identity -v -p codesigning "$keychain" | grep -q '"Developer ID Application: ' || {
	echo "ci-keychain: MAC_CERT_P12 holds no Developer ID Application certificate with its key." >&2
	exit 1
}
# Without this codesign asks in a window nobody sees, and waits.
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" >/dev/null

xcrun notarytool store-credentials "$NOTARY_PROFILE" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" \
	--password "$APPLE_APP_SPECIFIC_PASSWORD" --keychain "$keychain" >/dev/null || {
	# The log is public: it says which looks wrong by its shape, and no more.
	why="Apple refused APPLE_ID with APPLE_APP_SPECIFIC_PASSWORD and APPLE_TEAM_ID."
	[ ${#APPLE_APP_SPECIFIC_PASSWORD} = 19 ] || why+=" The password is not shaped like an app-specific one (xxxx-xxxx-xxxx-xxxx)."
	[ ${#APPLE_TEAM_ID} = 10 ] || why+=" The team ID is not 10 characters."
	[[ "$APPLE_ID" == *@* ]] || why+=" The Apple ID is not an address."
	echo "ci-keychain: $why" >&2
	exit 1
}

# Through a pipe, as release/feed does: on a command line other programs could read it.
security -i >/dev/null <<EOF2
add-generic-password -a mywhale -s mywhale-update-key -l "mywhale update signing key" -w $UPDATE_KEY "$keychain"
EOF2
echo "ci-keychain: the certificate, the notarytool profile and the update key are in a keychain of this run."
