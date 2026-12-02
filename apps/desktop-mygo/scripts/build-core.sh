#!/usr/bin/env bash
# Builds the desktop SHARED library of the core (libdringg.dylib / libdringg.so) into
# build/desktop-mygo/core-<os>-<arch>/ (git-ignored). ADR 0016.
#
#   apps/desktop-mygo/scripts/build-core.sh [arm64|x86_64]   (macOS slice; default arm64)
#
# Reuses the pinned dependencies (OpenSSL, Opus, PJSIP) that scripts/build-deps-apple.sh and
# scripts/build-pjsip-apple.sh install into third_party/install/macos-<slice> (the host must be
# macOS arm64; the x86_64 slice is cross-built); it does NOT build them: when they are missing it says which script to run.
# Linux: not wired (PJSIP must be built with -fPIC first).
# Windows (MSVC, DLL) is not built by this script; see ADR 0016 for the CMake options.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
os="$(uname -s)"; arch="$(uname -m)"
case "$os" in
  Darwin) [[ "$arch" == arm64 ]] || { echo "build-core.sh: only macOS arm64 is wired (got $arch)" >&2; exit 2; }
          case "${1:-arm64}" in
            arm64)  slice=macos-arm64;  tag=macos-aarch64; osx_arch=arm64 ;;
            x86_64) slice=macos-x86_64; tag=macos-x86_64;  osx_arch=x86_64 ;;
            *) echo "usage: build-core.sh [arm64|x86_64]" >&2; exit 2 ;;
          esac
          lib=libdringg.dylib
          if [[ -z "${DEVELOPER_DIR:-}" && -d /Applications/Xcode.app/Contents/Developer ]]; then
            export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
          fi ;;
  Linux)  echo "build-core.sh: Linux is not wired yet (needs PJSIP built with -fPIC, scripts/build-pjsip.sh prefix without /pjsip suffix); see ADR 0016" >&2; exit 2 ;;
  *) echo "build-core.sh: unsupported host $os" >&2; exit 2 ;;
esac

PJ="$ROOT/third_party/install/$slice/pjsip"
if [[ ! -f "$PJ/lib/pkgconfig/libpjproject.pc" ]]; then
  echo "missing $PJ/lib/pkgconfig/libpjproject.pc" >&2
  echo "run scripts/build-deps-apple.sh $slice && scripts/build-pjsip-apple.sh $slice (macOS) or scripts/build-pjsip.sh (Linux)" >&2
  exit 1
fi

BDIR="$ROOT/build/desktop-mygo/core-build-$tag"
OUT="$ROOT/build/desktop-mygo/core-$tag"
export OPENSSL_ROOT_DIR="$ROOT/third_party/install/$slice" OPUS_ROOT_DIR="$ROOT/third_party/install/$slice"
args=(-DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF -DDRINGG_BUILD_DESKTOP_SHARED=ON
      -DDRINGG_PJSIP_PREFIX="$PJ" -G Ninja)
[[ "$os" == Darwin ]] && args+=(-DCMAKE_OSX_ARCHITECTURES="$osx_arch" -DCMAKE_OSX_DEPLOYMENT_TARGET=14.0)

cmake -S "$ROOT" -B "$BDIR" "${args[@]}"
cmake --build "$BDIR" --target dringg_desktop_shared

mkdir -p "$OUT"
cp -f "$BDIR/core/$lib" "$OUT/$lib"
echo "built $OUT/$lib"
if [[ "$os" == Darwin ]]; then
  # A dylib moved next to an executable must name itself relative to the loader.
  install_name_tool -id "@rpath/$lib" "$OUT/$lib"
  codesign --force --sign - "$OUT/$lib" >/dev/null   # local ad hoc signature only
  otool -L "$OUT/$lib" | sed 1d
fi
