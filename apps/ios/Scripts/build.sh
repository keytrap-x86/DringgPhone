#!/bin/zsh
# Builds the iOS app for the simulator into build/ios/DerivedData (git-ignored).
set -euo pipefail
export DEVELOPER_DIR=${DEVELOPER_DIR:-/Applications/Xcode.app/Contents/Developer}
ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
DEST=${DRINGG_IOS_DESTINATION:-'platform=iOS Simulator,name=iPhone 17 Pro,OS=26.5'}
xcodebuild build -project "$ROOT/apps/ios/DringgPhone.xcodeproj" -scheme DringgPhone -configuration Debug \
  -destination "$DEST" -derivedDataPath "$ROOT/build/ios/DerivedData" -quiet
