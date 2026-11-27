#!/usr/bin/env bash
# Requested Apple deliveries use the standing Developer ID/notarization authorization in AGENTS.md.
# Builds a separate Dev app, signs it, notarizes it and verifies the final ZIP without launching it.
set -euo pipefail
. "$(dirname "${BASH_SOURCE[0]}")/package-lib.sh"

[[ "$(uname -s)" == Darwin ]] || die "macOS delivery builds require macOS" 2
arch="${1:-arm64}"
case "$arch" in arm64|amd64) ;; *) die "usage: release-macos.sh [arm64|amd64]" 2 ;; esac
identity='Developer ID Application: Eugene BALL (5547MCNU8G)'
profile=dringg-notary
security find-identity -v -p codesigning | grep -Fq "\"$identity\"" || die "Required signing identity is unavailable: $identity"

"$APP_DIR/scripts/package-macos.sh" "$arch"
app="$DIST/macos-$arch/$DEV_NAME.app"
work="$(mktemp -d "$DIST/.delivery-$arch.XXXXXX")"
trap 'safe_rm "$work"' EXIT
cat > "$work/entitlements.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>com.apple.security.device.audio-input</key><true/></dict></plist>
PLIST

# The packaging script collects all non-system nested code as dylibs in Frameworks.
for lib in "$app/Contents/Frameworks/"*.dylib; do
  [[ -f "$lib" ]] || continue
  codesign --force --sign "$identity" --options runtime --timestamp "$lib"
done
codesign --force --sign "$identity" --options runtime --timestamp --entitlements "$work/entitlements.plist" "$app"
codesign --verify --deep --strict "$app"
ditto -c -k --keepParent "$app" "$work/submission.zip"
xcrun notarytool submit "$work/submission.zip" --keychain-profile "$profile" --wait
xcrun stapler staple "$app"
xcrun stapler validate "$app"
spctl --assess --type execute "$app"

archive="$DIST/dringgphone-dev-$VERSION-macos-$arch.zip"
ditto -c -k --keepParent "$app" "$work/final.zip"
ditto -x -k "$work/final.zip" "$work/extracted"
final="$work/extracted/$DEV_NAME.app"
codesign --verify --deep --strict "$final"
xcrun stapler validate "$final"
spctl --assess --type execute "$final"
mv -f "$work/final.zip" "$archive"
say "signed and notarized package: $archive"
