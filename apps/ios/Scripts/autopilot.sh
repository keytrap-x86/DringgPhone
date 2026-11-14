#!/bin/zsh
# End-to-end run of the iOS app in the simulator (IOS-001): null audio, account 1003 on the local Asterisk test server.
# Usage (from the repository root):  apps/ios/Scripts/autopilot.sh [system|loopback]
#   system   (default) the simulator's real CallKit: probes what it does (it disconnects calls: no call UI host)
#   loopback LoopbackCallKit stands in for CXProvider/CXCallController: the full call script
# Needs a booted simulator (xcrun simctl boot "iPhone 17 Pro"; never opens Simulator.app) and the built app
# (apps/ios/Scripts/build.sh). The password comes from infrastructure/sip-test-server/test-accounts.env and is passed through
# the launch environment only (SIMCTL_CHILD_*); it is never printed.
set -euo pipefail
export DEVELOPER_DIR=${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
APP="$ROOT/build/ios/DerivedData/Build/Products/Debug-iphonesimulator/DringgPhone.app"
BUNDLE=org.dringg.phone.ios
TIMEOUT=${DRINGG_AUTOPILOT_TIMEOUT:-150}
MODE=${1:-system}
set -a; source "$ROOT/infrastructure/sip-test-server/test-accounts.env"; set +a
xcrun simctl install booted "$APP"
DATA=$(xcrun simctl get_app_container booted $BUNDLE data)
rm -rf "$DATA/Documents/autopilot"
SIMCTL_CHILD_DRINGG_NULL_AUDIO=1 SIMCTL_CHILD_DRINGG_AUTOPILOT=1 SIMCTL_CHILD_DRINGG_CALLKIT=$MODE \
SIMCTL_CHILD_DRINGG_AUTOPILOT_SERVER=${DRINGG_IT_SERVER:-127.0.0.1} \
SIMCTL_CHILD_DRINGG_AUTOPILOT_PASSWORD="$EXT1003_PASSWORD" \
  xcrun simctl launch --terminate-running-process booted $BUNDLE -DringgNullAudio YES -DringgAutopilot YES >/dev/null
for i in $(seq 1 $TIMEOUT); do
  [[ -f "$DATA/Documents/autopilot/result.json" ]] && break
  sleep 1
done
xcrun simctl terminate booted $BUNDLE >/dev/null 2>&1 || true
if [[ ! -f "$DATA/Documents/autopilot/result.json" ]]; then echo "AUTOPILOT RESULT: FAIL (no result after ${TIMEOUT}s)"; cat "$DATA/Documents/autopilot/trace.jsonl" 2>/dev/null; exit 1; fi
cat "$DATA/Documents/autopilot/trace.jsonl"
tail -n 1 "$DATA/Documents/autopilot/trace.jsonl" | grep -q '"ok":"true"'
