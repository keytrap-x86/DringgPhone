#!/usr/bin/env bash
# Builds the release executable and assembles build/macos-app/DringgPhone.app (ad-hoc signed).
# Usage: apps/macos/Scripts/bundle.sh [output-dir]
#   output-dir   default: <repo>/build/macos-app   (env DRINGG_BUNDLE_OUT is the same thing)
#   DRINGG_BUNDLE_CONFIG  SwiftPM configuration, default release (debug is for checking the bundle when the optimiser is the problem)
#   DRINGG_MACOS_ARCHS    architectures of the executable, default "arm64 x86_64" (universal: Apple silicon and Intel
#                         Macs). Each is built separately and merged with lipo; the core xcframework's macOS library
#                         must contain every one (scripts/build-core-apple.sh builds both by default).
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

XCF="$ROOT/build/apple/DringgCore.xcframework"
if [ ! -d "$XCF" ]; then
  echo "DringgCore.xcframework missing: run scripts/build-core-apple.sh first" >&2
  exit 1
fi
ARCHS="${DRINGG_MACOS_ARCHS:-arm64 x86_64}"
CORE_LIB="$(ls "$XCF"/macos-*/libDringgCore.a 2>/dev/null | head -1)"
[ -n "$CORE_LIB" ] || { echo "no macOS library in $XCF: run scripts/build-core-apple.sh" >&2; exit 1; }
for a in $ARCHS; do
  case "$a" in arm64|x86_64) ;; *) echo "unsupported architecture in DRINGG_MACOS_ARCHS: $a" >&2; exit 1;; esac
  lipo "$CORE_LIB" -verify_arch "$a" || {
    echo "the core's macOS library has no $a slice ($(lipo -archs "$CORE_LIB")): run scripts/build-core-apple.sh, or set DRINGG_MACOS_ARCHS" >&2
    exit 1
  }
done

# Signing identity, resolved before the build so a wrong combination fails at once (the variables are described at
# the signing step below).
IDENTITIES="$(security find-identity -v -p codesigning 2>/dev/null || true)"
SIGN_ID="${DRINGG_SIGN_IDENTITY:-}"
if [ -z "$SIGN_ID" ]; then
  SIGN_ID="$(printf '%s\n' "$IDENTITIES" | awk '/^ *[0-9]+\)/ && !/"Developer ID / {print $2; exit}')"
  [ -n "$SIGN_ID" ] || SIGN_ID="-"
fi
NOTARY_PROFILE="${DRINGG_NOTARY_PROFILE:-}"
DEVELOPER_ID=0
if [ "$SIGN_ID" != "-" ]; then
  # The identity may be given as a SHA-1 (any case) or as (part of) its name.
  DEVELOPER_ID="$(printf '%s\n' "$IDENTITIES" | SIGN_ID="$SIGN_ID" awk '
    BEGIN { want = tolower(ENVIRON["SIGN_ID"]) }
    /^ *[0-9]+\)/ && index(tolower($0), want) && /"Developer ID Application: / { found = 1 }
    END { print found + 0 }')"
fi
if [ -n "$NOTARY_PROFILE" ] && [ "$DEVELOPER_ID" != 1 ]; then
  echo "DRINGG_NOTARY_PROFILE needs DRINGG_SIGN_IDENTITY set to a \"Developer ID Application\" identity in the keychain (Apple notarises nothing else)" >&2
  exit 1
fi

cd "$PKG"
CONFIG="${DRINGG_BUNDLE_CONFIG:-release}"
ARCH_BINS=()
BIN_DIR=""
# Newer SwiftPM (swift-build) writes every --arch into the same Products/<Config> folder, so each executable is copied
# aside before the next architecture overwrites it.
ARCH_TMP="$(mktemp -d)"
trap 'rm -rf "$ARCH_TMP"' EXIT
for a in $ARCHS; do
  swift build -c "$CONFIG" --product DringgPhone --arch "$a"
  dir="$(swift build -c "$CONFIG" --product DringgPhone --arch "$a" --show-bin-path)"
  [ -x "$dir/DringgPhone" ] || { echo "built executable not found at $dir/DringgPhone" >&2; exit 1; }
  lipo "$dir/DringgPhone" -verify_arch "$a" || { echo "$dir/DringgPhone is not a $a executable" >&2; exit 1; }
  cp "$dir/DringgPhone" "$ARCH_TMP/DringgPhone-$a"
  ARCH_BINS+=("$ARCH_TMP/DringgPhone-$a")
  # Resource bundles hold no code, so any architecture's copies serve the universal app.
  BIN_DIR="$dir"
done

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
lipo -create "${ARCH_BINS[@]}" -output "$APP/Contents/MacOS/DringgPhone"
echo "executable: $(lipo -archs "$APP/Contents/MacOS/DringgPhone")" >&2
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
#   unset                                first valid development identity in the keychain, else ad-hoc.
#                                        A "Developer ID Application" identity is never picked automatically:
#                                        distribution signing happens only when it is named here.
# Distribution (the app opens on other Macs without a Gatekeeper workaround):
#   DRINGG_SIGN_IDENTITY="Developer ID Application: ..."  signs with the hardened runtime, a secure timestamp and
#                                        Resources/DringgPhone.entitlements (microphone).
#   DRINGG_NOTARY_PROFILE=<name>         then uploads the app to Apple's notary service, waits for the verdict and
#                                        staples the ticket. <name> is a keychain profile created once with
#                                        `xcrun notarytool store-credentials <name> --apple-id ... --team-id ...`.
#                                        Requires a Developer ID identity.
#   DRINGG_HARDENED_RUNTIME=1            hardened runtime + entitlements with any real identity (to try the
#                                        distribution configuration locally without a Developer ID certificate).
SIGN_ARGS=(--force --sign "$SIGN_ID" --identifier "$BUNDLE_ID")
if [ "$DEVELOPER_ID" = 1 ] || { [ "${DRINGG_HARDENED_RUNTIME:-0}" = 1 ] && [ "$SIGN_ID" != "-" ]; }; then
  SIGN_ARGS+=(--options runtime --entitlements "$PKG/Resources/DringgPhone.entitlements")
  [ "$DEVELOPER_ID" = 1 ] && SIGN_ARGS+=(--timestamp)
  echo "signature: hardened runtime, identity $SIGN_ID" >&2
fi
if [ "$SIGN_ID" = "-" ]; then
  echo "note: ad-hoc signature - the Keychain will ask for your login password after every rebuild, and other Macs refuse to open the app" >&2
fi
codesign "${SIGN_ARGS[@]}" "$APP"
codesign --verify --strict "$APP"

if [ -n "$NOTARY_PROFILE" ]; then
  NOTARY_ZIP="$ARCH_TMP/DringgPhone-notarize.zip"
  ditto -c -k --keepParent "$APP" "$NOTARY_ZIP"
  echo "notarization: uploading to Apple (keychain profile $NOTARY_PROFILE)" >&2
  # The verdict is read from the output: an "Invalid" submission must stop here with the way to read Apple's log.
  NOTARY_LOG="$ARCH_TMP/notarytool.log"
  xcrun notarytool submit "$NOTARY_ZIP" --keychain-profile "$NOTARY_PROFILE" --wait 2>&1 | tee "$NOTARY_LOG" >&2 || true
  if ! grep -q 'status: Accepted' "$NOTARY_LOG"; then
    NOTARY_SUBMISSION="$(awk '$1 == "id:" {print $2; exit}' "$NOTARY_LOG")"
    echo "notarization was not accepted; details: xcrun notarytool log ${NOTARY_SUBMISSION:-<submission id>} --keychain-profile $NOTARY_PROFILE" >&2
    exit 1
  fi
  xcrun stapler staple "$APP" >&2
  xcrun stapler validate "$APP" >&2
  spctl --assess --type execute -vv "$APP" >&2
elif [ "$DEVELOPER_ID" = 1 ]; then
  echo "note: signed with Developer ID but not notarized - other Macs still refuse it; set DRINGG_NOTARY_PROFILE" >&2
fi
echo "$APP"
