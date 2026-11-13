#!/usr/bin/env bash
# Builds the release executable and assembles build/macos-app/DringgPhone.app (ad-hoc signed).
# Usage: apps/macos/Scripts/bundle.sh
set -euo pipefail

: "${DEVELOPER_DIR:=/Applications/Xcode.app/Contents/Developer}"
export DEVELOPER_DIR

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PKG="$(cd "$HERE/.." && pwd)"
ROOT="$(cd "$PKG/../.." && pwd)"
OUT="$ROOT/build/macos-app"
APP="$OUT/DringgPhone.app"
VERSION="${DRINGG_APP_VERSION:-0.1.0}"
MIN_OS="14.0"   # keep in sync with platforms in Package.swift

if [ ! -d "$ROOT/build/apple/DringgCore.xcframework" ]; then
  echo "DringgCore.xcframework missing: run scripts/build-core-apple.sh first" >&2
  exit 1
fi

cd "$PKG"
swift build -c release --product DringgPhone
BIN="$(swift build -c release --product DringgPhone --show-bin-path)/DringgPhone"
[ -x "$BIN" ] || { echo "built executable not found at $BIN" >&2; exit 1; }

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BIN" "$APP/Contents/MacOS/DringgPhone"

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key><string>en</string>
  <key>CFBundleExecutable</key><string>DringgPhone</string>
  <key>CFBundleIdentifier</key><string>org.dringg.phone</string>
  <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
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

# Ad-hoc signature: enough for the microphone permission prompt on this machine.
# Developer ID signing, hardened runtime and notarisation belong to the REL tasks.
codesign --force --sign - --identifier org.dringg.phone "$APP"
codesign --verify --strict "$APP"
echo "$APP"
