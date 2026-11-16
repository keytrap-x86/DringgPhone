#!/usr/bin/env bash
# Builds the release executable and assembles build/macos-app/DringgPhone.app (ad-hoc signed).
# Usage: apps/macos/Scripts/bundle.sh [output-dir]
#   output-dir   default: <repo>/build/macos-app   (env DRINGG_BUNDLE_OUT is the same thing)
#   DRINGG_BUNDLE_CONFIG  SwiftPM configuration, default release (debug is for checking the bundle when the optimiser is the problem)
#   DRINGG_BUNDLE_ID   bundle identifier, default org.dringg.phone. The app derives its Application Support folder,
#                      Keychain service, log subsystem and preference keys from it, so a development copy such as
#                      DRINGG_BUNDLE_ID=org.dringg.phone.dev with output build/macos-app-dev cannot touch the
#                      data of the production app.
set -euo pipefail

: "${DEVELOPER_DIR:=/Applications/Xcode.app/Contents/Developer}"
export DEVELOPER_DIR

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PKG="$(cd "$HERE/.." && pwd)"
ROOT="$(cd "$PKG/../.." && pwd)"
OUT="${1:-${DRINGG_BUNDLE_OUT:-$ROOT/build/macos-app}}"
case "$OUT" in /*) ;; *) OUT="$PWD/$OUT" ;; esac   # relative paths are relative to the caller
BUNDLE_ID="${DRINGG_BUNDLE_ID:-org.dringg.phone}"
case "$BUNDLE_ID" in *[!A-Za-z0-9.-]*|"") echo "invalid DRINGG_BUNDLE_ID: $BUNDLE_ID" >&2; exit 1;; esac
# The default output holds the production copy; never overwrite it with another bundle id.
if [ "$BUNDLE_ID" != "org.dringg.phone" ] && [ "$(cd "$(dirname "$OUT")" 2>/dev/null && pwd)/$(basename "$OUT")" = "$ROOT/build/macos-app" ]; then
  echo "refusing to write bundle id $BUNDLE_ID into build/macos-app; pass another output directory" >&2
  exit 1
fi
APP="$OUT/DringgPhone.app"
VERSION="${DRINGG_APP_VERSION:-0.1.0}"
MIN_OS="14.0"   # keep in sync with platforms in Package.swift

if [ ! -d "$ROOT/build/apple/DringgCore.xcframework" ]; then
  echo "DringgCore.xcframework missing: run scripts/build-core-apple.sh first" >&2
  exit 1
fi

cd "$PKG"
CONFIG="${DRINGG_BUNDLE_CONFIG:-release}"
swift build -c "$CONFIG" --product DringgPhone
BIN="$(swift build -c "$CONFIG" --product DringgPhone --show-bin-path)/DringgPhone"
[ -x "$BIN" ] || { echo "built executable not found at $BIN" >&2; exit 1; }

BIN_DIR="$(dirname "$BIN")"

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BIN" "$APP/Contents/MacOS/DringgPhone"
cp "$ROOT/assets/icons/app-icon.icns" "$APP/Contents/Resources/AppIcon.icns"

# Resource bundles of the SwiftPM targets (DringgPhone_DringgPhoneUI.bundle, DringgAppShared_DringgAppCore.bundle, ...): the
# compiled String Catalogs, <lang>.lproj/Localizable.strings(dict). SwiftPM's generated `Bundle.module` looks for them in
# the app's Contents/Resources and ends the process when one is missing, so a build without them is refused here.
shopt -s nullglob
RES_BUNDLES=("$BIN_DIR"/*.bundle)
shopt -u nullglob
for need in DringgPhone_DringgPhoneUI DringgAppShared_DringgAppCore DringgAppShared_DringgAppleServices; do
  [ -d "$BIN_DIR/$need.bundle" ] || { echo "resource bundle $need.bundle not found in $BIN_DIR (localisations would be missing)" >&2; exit 1; }
done
for b in "${RES_BUNDLES[@]}"; do cp -R "$b" "$APP/Contents/Resources/"; done

# Info.plist strings (the microphone prompt): compiled from Resources/InfoPlist.xcstrings into <lang>.lproj/InfoPlist.strings.
xcrun xcstringstool compile "$PKG/Resources/InfoPlist.xcstrings" --output-directory "$APP/Contents/Resources"

# CFBundleLocalizations lists every language the app ships, read from what was just copied (plus the development region),
# so a new language needs only its translations in the catalogs. Without the key macOS would not pick French for the app.
LANGS="$( { echo en; find "$APP/Contents/Resources" -name '*.lproj' -type d -exec basename {} .lproj \; ; } | grep -v '^Base$' | sort -u )"
LANG_XML=""
for l in $LANGS; do LANG_XML="$LANG_XML<string>$l</string>"; done

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleLocalizations</key><array>${LANG_XML}</array>
  <key>CFBundleExecutable</key><string>DringgPhone</string>
  <key>CFBundleIdentifier</key><string>${BUNDLE_ID}</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
  <key>CFBundleIconFile</key><string>AppIcon.icns</string>
  <key>CFBundleName</key><string>Dringg Phone</string>
  <key>CFBundleDisplayName</key><string>Dringg Phone</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${VERSION}</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>${MIN_OS}</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSPrincipalClass</key><string>NSApplication</string>
  <key>NSMicrophoneUsageDescription</key>
  <string>Dringg Phone uses the microphone to send your voice during calls.</string>
</dict>
</plist>
PLIST
plutil -lint "$APP/Contents/Info.plist" >/dev/null

# Signing identity. A STABLE identity matters for local use: the login Keychain ties each saved SIP
# password to the code signature of the app that stored it. An ad-hoc signature changes with every
# build, so macOS then asks for the login password on every rebuilt launch. With a real identity the
# item stays readable across rebuilds (at most one "Always Allow" for items stored by an older build).
#   DRINGG_SIGN_IDENTITY=<sha1 or name>  use this identity
#   DRINGG_SIGN_IDENTITY=-               force ad-hoc
#   unset                                first valid code-signing identity in the keychain, else ad-hoc
# Developer ID distribution signing, hardened runtime and notarisation belong to the REL tasks.
SIGN_ID="${DRINGG_SIGN_IDENTITY:-}"
if [ -z "$SIGN_ID" ]; then
  SIGN_ID="$(security find-identity -v -p codesigning 2>/dev/null | awk '/^ *1\)/ {print $2; exit}')"
  [ -n "$SIGN_ID" ] || SIGN_ID="-"
fi
if [ "$SIGN_ID" = "-" ]; then
  echo "note: ad-hoc signature - the Keychain will ask for your login password after every rebuild" >&2
fi
codesign --force --sign "$SIGN_ID" --identifier "$BUNDLE_ID" "$APP"
codesign --verify --strict "$APP"
echo "$APP"
