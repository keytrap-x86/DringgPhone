#!/usr/bin/env bash
# Build the DringgPhone core for Apple platforms and package DringgCore.xcframework.
# Currently: macOS arm64 only. Add an iOS slice by writing build_slice_ios_* and
# appending its output to SLICES in main().
set -euo pipefail

if [[ -z "${DEVELOPER_DIR:-}" && -d /Applications/Xcode.app/Contents/Developer ]]; then
  export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$ROOT/build/apple"
XCF="$OUT/DringgCore.xcframework"
HEADER="$ROOT/core/include/dringg/dringg.h"

# Prints the path of the staged slice dir (contains libDringgCore.a + Headers/).
build_slice_macos_arm64() {
  local bdir="$OUT/macos-arm64" stage="$OUT/stage-macos-arm64"
  local pjlib="$ROOT/third_party/install/darwin-arm64/lib"
  local ssl_prefix opus_prefix
  ssl_prefix="$(brew --prefix openssl@3)"; opus_prefix="$(brew --prefix opus)"

  # CMAKE_OSX_DEPLOYMENT_TARGET applies to the core's own objects only; the prebuilt
  # PJSIP/OpenSSL/Opus archives stay built for the host OS (ld prints "built for newer macOS").
  # DRINGG_BUILD_TESTS=OFF skips core tests; the top-level CMake has no switch
  # for tools/dringg-cli, so we build only the dringg_core target.
  cmake -S "$ROOT" -B "$bdir" -DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF \
        -DCMAKE_OSX_ARCHITECTURES=arm64 -DCMAKE_OSX_DEPLOYMENT_TARGET=14.0 >&2
  cmake --build "$bdir" --target dringg_core >&2

  local libs=("$bdir/core/libdringg_core.a")
  while IFS= read -r f; do libs+=("$f"); done < <(ls "$pjlib"/lib*.a | sort)
  libs+=("$ssl_prefix/lib/libssl.a" "$ssl_prefix/lib/libcrypto.a" "$opus_prefix/lib/libopus.a")
  for f in "${libs[@]}"; do [[ -f "$f" ]] || { echo "missing $f" >&2; exit 1; }; done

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
  local SLICES=()
  SLICES+=("$(build_slice_macos_arm64)")
  # iOS slices: SLICES+=("$(build_slice_ios_arm64)") etc. (not built yet)

  rm -rf "$XCF"
  local args=()
  for s in "${SLICES[@]}"; do args+=(-library "$s/libDringgCore.a" -headers "$s/Headers"); done
  xcodebuild -create-xcframework "${args[@]}" -output "$XCF" >&2
  echo "$XCF"
}
main "$@"
