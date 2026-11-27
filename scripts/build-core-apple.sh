#!/usr/bin/env bash
# Build the DringgPhone core for Apple platforms and package ONE DringgCore.xcframework
# with a universal macOS library (macos-arm64 + macos-x86_64, min macOS 14.0, xcframework
# identifier macos-arm64_x86_64), ios-arm64 (device) and ios-arm64-simulator (min iOS 16.0),
# each with the header, the module map `CDringg` and one merged static archive
# (core + PJSIP + OpenSSL + Opus).
#
# Usage: scripts/build-core-apple.sh [slice...]      (default: all four slices)
#   When both macOS slices are built they are lipo'd into build/apple/stage-macos-universal;
#   a single macOS slice goes into the xcframework on its own (that app then runs on one arch).
#   Output: build/apple/DringgCore.xcframework (printed on stdout), plus the per-slice
#   staging dirs build/apple/stage-<slice>/ (libDringgCore.a + Headers/).
#
# Dependencies: OpenSSL, Opus and PJSIP are built from the pinned sources for every slice
# by scripts/build-deps-apple.sh and scripts/build-pjsip-apple.sh (run automatically,
# idempotent). Homebrew fallback for the macOS slice only:
#   DRINGG_APPLE_DEPS=homebrew scripts/build-core-apple.sh macos-arm64
# uses the host PJSIP (scripts/build-pjsip.sh -> third_party/install/darwin-arm64) and
# Homebrew's openssl@3/opus bottles; the linker then warns "built for newer macOS".
set -euo pipefail

if [[ -z "${DEVELOPER_DIR:-}" && -d /Applications/Xcode.app/Contents/Developer ]]; then
  export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/build/apple"
XCF="$OUT/DringgCore.xcframework"
HEADER="$ROOT/core/include/dringg/dringg.h"
MIN_MACOS=14.0
MIN_IOS=16.0
ALL_SLICES=(macos-arm64 macos-x86_64 ios-arm64 ios-arm64-simulator)
DEPS_MODE="${DRINGG_APPLE_DEPS:-pinned}"

SLICES=("$@")
[[ ${#SLICES[@]} -gt 0 ]] || SLICES=("${ALL_SLICES[@]}")
for s in "${SLICES[@]}"; do
  case "$s" in macos-arm64|macos-x86_64|ios-arm64|ios-arm64-simulator) ;; *) echo "unknown slice '$s' (${ALL_SLICES[*]})" >&2; exit 2 ;; esac
done

# Prints the path of the staged slice dir (contains libDringgCore.a + Headers/).
build_slice() {
  local slice="$1" bdir="$OUT/$1" stage="$OUT/stage-$1"
  local pjroot pjlib deproot ssl_lib crypto_lib opus_lib
  local arch=arm64; [[ "$slice" == macos-x86_64 ]] && arch=x86_64
  local cmake_args=(-DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF -DCMAKE_OSX_ARCHITECTURES=$arch)

  if [[ "$slice" == macos-x86_64 && "$DEPS_MODE" == homebrew ]]; then
    echo "DRINGG_APPLE_DEPS=homebrew supports macos-arm64 only; build macos-x86_64 from the pinned sources" >&2; exit 2
  fi
  if [[ "$slice" == macos-arm64 && "$DEPS_MODE" == homebrew ]]; then
    pjroot="$ROOT/third_party/install/darwin-arm64"
    deproot=""
    ssl_lib="$(brew --prefix openssl@3)/lib/libssl.a"; crypto_lib="$(brew --prefix openssl@3)/lib/libcrypto.a"
    opus_lib="$(brew --prefix opus)/lib/libopus.a"
    cmake_args+=(-DCMAKE_OSX_DEPLOYMENT_TARGET=$MIN_MACOS)
  else
    "$ROOT/scripts/build-deps-apple.sh" "$slice" >&2
    "$ROOT/scripts/build-pjsip-apple.sh" "$slice" >&2
    deproot="$ROOT/third_party/install/$slice"
    pjroot="$deproot/pjsip"
    ssl_lib="$deproot/lib/libssl.a"; crypto_lib="$deproot/lib/libcrypto.a"; opus_lib="$deproot/lib/libopus.a"
    # The core's find_library/find_path hints (root CMakeLists.txt, core/CMakeLists.txt) read these.
    export OPENSSL_ROOT_DIR="$deproot" OPUS_ROOT_DIR="$deproot"
    cmake_args+=(-DDRINGG_PJSIP_PREFIX="$pjroot")
    case "$slice" in
      macos-arm64|macos-x86_64) cmake_args+=(-DCMAKE_OSX_DEPLOYMENT_TARGET=$MIN_MACOS) ;;
      ios-arm64|ios-arm64-simulator)
        local sdk=iphoneos; [[ "$slice" == ios-arm64-simulator ]] && sdk=iphonesimulator
        local sysroot; sysroot="$(xcrun --sdk "$sdk" --show-sdk-path)"
        cmake_args+=(-DCMAKE_SYSTEM_NAME=iOS -DCMAKE_OSX_SYSROOT="$sdk" -DCMAKE_OSX_DEPLOYMENT_TARGET=$MIN_IOS
                     -DCMAKE_TRY_COMPILE_TARGET_TYPE=STATIC_LIBRARY
                     # the pinned OpenSSL/Opus/PJSIP live outside the SDK sysroot
                     -DCMAKE_FIND_ROOT_PATH_MODE_LIBRARY=BOTH -DCMAKE_FIND_ROOT_PATH_MODE_INCLUDE=BOTH
                     -DSQLite3_INCLUDE_DIR="$sysroot/usr/include" -DSQLite3_LIBRARY="$sysroot/usr/lib/libsqlite3.tbd")
        ;;
    esac
  fi

  # DRINGG_BUILD_TESTS=OFF skips core tests; the top-level CMake has no switch for
  # tools/dringg-cli, so we build only the dringg_core target.
  rm -rf "$bdir"
  cmake -S "$ROOT" -B "$bdir" "${cmake_args[@]}" >&2
  cmake --build "$bdir" --target dringg_core >&2

  local libs=("$bdir/core/libdringg_core.a")
  while IFS= read -r f; do libs+=("$f"); done < <(ls "$pjroot"/lib/lib*.a | sort)
  libs+=("$ssl_lib" "$crypto_lib" "$opus_lib")
  for f in "${libs[@]}"; do
    [[ -f "$f" ]] || { echo "missing $f" >&2; exit 1; }
    # A stale or wrong-arch dependency would otherwise only surface as undefined symbols in the app link.
    lipo "$f" -verify_arch "$arch" || { echo "$f is not built for $arch" >&2; exit 1; }
  done

  rm -rf "$stage"; mkdir -p "$stage/Headers"
  libtool -static -o "$stage/libDringgCore.a" "${libs[@]}" 2>/dev/null
  cp "$HEADER" "$stage/Headers/dringg.h"
  cat > "$stage/Headers/module.modulemap" <<'MM'
module CDringg {
    header "dringg.h"
    export *
}
MM
  echo "$stage"
}

main() {
  mkdir -p "$OUT"
  local STAGES=() MAC_STAGES=() s st
  for s in "${SLICES[@]}"; do
    st="$(build_slice "$s")"
    case "$s" in macos-*) MAC_STAGES+=("$st") ;; *) STAGES+=("$st") ;; esac
  done
  # An xcframework allows one library per platform variant, so the two macOS archs become one fat archive.
  if [[ ${#MAC_STAGES[@]} -gt 1 ]]; then
    local uni="$OUT/stage-macos-universal"
    rm -rf "$uni"; mkdir -p "$uni"
    lipo -create "${MAC_STAGES[@]/%//libDringgCore.a}" -output "$uni/libDringgCore.a"
    cp -R "${MAC_STAGES[0]}/Headers" "$uni/Headers"
    lipo -info "$uni/libDringgCore.a" >&2
    STAGES=("$uni" ${STAGES[@]+"${STAGES[@]}"})
  elif [[ ${#MAC_STAGES[@]} -eq 1 ]]; then
    STAGES=("${MAC_STAGES[0]}" ${STAGES[@]+"${STAGES[@]}"})
  fi

  rm -rf "$XCF"
  local args=()
  for s in "${STAGES[@]}"; do args+=(-library "$s/libDringgCore.a" -headers "$s/Headers"); done
  xcodebuild -create-xcframework "${args[@]}" -output "$XCF" >&2
  echo "$XCF"
}
main
