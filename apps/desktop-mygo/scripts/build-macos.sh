#!/bin/sh
# Local macOS build: DringgPhone.app with the core library inside, ad hoc signed.
#
#   scripts/build-macos.sh            arm64 only (the only slice the core is built for)
#
# Steps
#   1. check that scripts/build-core.sh produced libdringg.dylib (never built silently:
#      the script tells you to run `make core`);
#   2. mygo build (cgo off) -> build/out/darwin-arm64/<name>.app, unsigned for
#      distribution: -sign - (ad hoc), no DMG, no notarization;
#   3. copy libdringg.dylib NEXT TO THE EXECUTABLE (Contents/MacOS): that is where
#      internal/dgcore looks (DefaultPath: the file beside os.Executable());
#   4. ad hoc re-sign: library first, then the bundle (copying into the bundle
#      invalidates mygo's signature).
#
# This script does not open the app. Output stays in the git-ignored build/.
set -eu
. "$(dirname "$0")/lib.sh"
[ "$(uname -s)" = Darwin ] || die "macOS build runs on macOS"
need codesign "Xcode command line tools"
[ "$(uname -m)" = arm64 ] || die "only macOS arm64 is wired (the core is built for arm64)"

LIB="${DRINGG_CORE_LIB:-$REPO_DIR/build/desktop-mygo/core-macos-aarch64/libdringg.dylib}"
[ -f "$LIB" ] || die "core library not found at $LIB: run 'make core' (scripts/build-core.sh) or set DRINGG_CORE_LIB"

say "mygo build darwin/arm64 (version $VERSION)"
mygo_build -platform darwin/arm64 -skip-dmg -skip-notarize -skip-installer -sign - -o "$OUT_DIR"
dir="$OUT_DIR/darwin-arm64"
app=$(ls -d "$dir"/*.app 2>/dev/null | head -1 || true)
[ -n "$app" ] && [ -d "$app" ] || die "mygo did not produce an .app in $dir"

macos="$app/Contents/MacOS"
[ -d "$macos" ] || die "$macos is missing"
say "core library -> $macos"
cp -f "$LIB" "$macos/libdringg.dylib"
# The library names itself @rpath/libdringg.dylib (build-core.sh); it is opened by full path.
otool -L "$macos/libdringg.dylib" | sed 1d
if otool -L "$macos/libdringg.dylib" | sed 1d | awk '{print $1}' | grep -vE '^(/usr/lib/|/System/|@rpath/libdringg)' | grep -q .; then
  warn "the core library depends on libraries outside the system (listed above): bundle them before this app runs on another Mac"
fi

say "ad hoc signature (local development only)"
codesign --force --sign - "$macos/libdringg.dylib"
codesign --force --sign - "$app"
codesign --verify --strict --deep --verbose=2 "$app"
say "built $app"
