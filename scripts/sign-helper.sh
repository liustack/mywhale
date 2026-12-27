#!/bin/bash
# Signs one of our small programs that macOS gives a permission to, for this
# computer: with the Developer ID in the keychain when there is exactly one, or
# SIGN_IDENTITY=<its SHA-1>. macOS ties the permissions to the signature, so one
# signed ad hoc has to be allowed again after every build. A release is signed by
# release/release.sh.
#
#   scripts/sign-helper.sh <the .app> [entitlements]
set -euo pipefail
id=${SIGN_IDENTITY:-$(security find-identity -v -p codesigning | grep '"Developer ID Application: ' | awk '{print $2}' | sort -u || true)}
if [ "$(wc -w <<<"$id" | tr -d ' ')" != 1 ]; then
	echo "sign-helper: not exactly one Developer ID, so it is signed ad hoc." >&2
	id=-
fi
codesign --force --timestamp=none --options runtime ${2:+--entitlements "$2"} --sign "$id" "$1"
codesign --verify --strict "$1"
