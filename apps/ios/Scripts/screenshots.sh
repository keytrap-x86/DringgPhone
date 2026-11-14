#!/bin/zsh
# Screenshots of the iOS app in the simulator (IOS-001 visual check). Run AFTER autopilot.sh loopback (it leaves the 1003 account
# and call history in the simulator's container). Scenes with calls place real calls to the local test server: run under the
# shared lock. Null audio and LoopbackCallKit (the simulator's CallKit would end the calls at once).
# Usage: apps/ios/Scripts/screenshots.sh <output dir> [light|dark] [default|xxxl] [scene ...]
set -euo pipefail
export DEVELOPER_DIR=${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
OUT=${1:?output dir}; APPEARANCE=${2:-light}; SIZE=${3:-default}; shift $(( $# < 3 ? $# : 3 ))
if (( $# )); then SCENES=($@); else SCENES=(keypad recents settings form incall-active incall-hold incall-keypad incall-transfer incall-two); fi
BUNDLE=org.dringg.phone.ios
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
xcrun simctl install booted "$ROOT/build/ios/DerivedData/Build/Products/Debug-iphonesimulator/DringgPhone.app"
mkdir -p "$OUT"
xcrun simctl ui booted appearance "$APPEARANCE"
if [[ $SIZE == xxxl ]]; then xcrun simctl ui booted content_size extra-extra-extra-large; else xcrun simctl ui booted content_size large; fi
DATA=$(xcrun simctl get_app_container booted $BUNDLE data)
for scene in $SCENES; do
  rm -f "$DATA/Documents/scene-ready"
  SIMCTL_CHILD_DRINGG_NULL_AUDIO=1 SIMCTL_CHILD_DRINGG_CALLKIT=loopback SIMCTL_CHILD_DRINGG_SCREENSHOT_SCENE=$scene \
    xcrun simctl launch --terminate-running-process booted $BUNDLE -DringgNullAudio YES >/dev/null
  for i in $(seq 1 60); do [[ -f "$DATA/Documents/scene-ready" ]] && break; sleep 0.5; done
  state=$(cat "$DATA/Documents/scene-ready" 2>/dev/null || echo timeout)
  sleep 0.5
  xcrun simctl io booted screenshot "$OUT/$scene-$APPEARANCE-$SIZE.png" >/dev/null 2>&1
  echo "$scene-$APPEARANCE-$SIZE.png: $state"
  touch "$DATA/Documents/scene-finish"
  for i in $(seq 1 60); do [[ -f "$DATA/Documents/scene-ended" ]] && break; sleep 0.2; done
  xcrun simctl terminate booted $BUNDLE >/dev/null 2>&1 || true
done
xcrun simctl ui booted content_size large
