#!/usr/bin/env bash
# Builds the pinned PJSIP release for the Apple slices (macos-arm64 and macos-x86_64 min macOS 14.0,
# ios-arm64 and ios-arm64-simulator min iOS 16.0) against the OpenSSL/Opus built by
# scripts/build-deps-apple.sh, with the shared third_party/config_site.h (video off).
# Output: third_party/install/<slice>/pjsip/{include,lib}  (git-ignored).
# The host build used by the core tests is scripts/build-pjsip.sh and is separate.
#
# Usage: scripts/build-pjsip-apple.sh [--clean] [slice...]     (default: all slices)
# Idempotent: skipped when the stamp (PJSIP version, config_site hash, target, deps) matches.
set -euo pipefail

if [[ -z "${DEVELOPER_DIR:-}" && -d /Applications/Xcode.app/Contents/Developer ]]; then
  export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
fi
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/third_party/pjsip.version"
DEPS="${DRINGG_DEPS_DIR:-$ROOT/.deps}"
BUILD="$DEPS/build-apple"
JOBS="$(sysctl -n hw.ncpu)"
MIN_MACOS=14.0
MIN_IOS=16.0
ALL_SLICES=(macos-arm64 macos-x86_64 ios-arm64 ios-arm64-simulator)

CLEAN=0; SLICES=()
for a in "$@"; do
  case "$a" in
    --clean) CLEAN=1 ;;
    macos-arm64|macos-x86_64|ios-arm64|ios-arm64-simulator) SLICES+=("$a") ;;
    *) echo "usage: $0 [--clean] [${ALL_SLICES[*]}]" >&2; exit 2 ;;
  esac
done
[[ ${#SLICES[@]} -gt 0 ]] || SLICES=("${ALL_SLICES[@]}")

TARBALL="$DEPS/pjproject-$PJSIP_VERSION.tar.gz"
mkdir -p "$DEPS"
if [[ ! -f "$TARBALL" ]]; then
  curl -fsSL "$PJSIP_URL" -o "$TARBALL.part"
  mv "$TARBALL.part" "$TARBALL"
fi
want="$(tr -d '[:space:]' < "$ROOT/third_party/pjsip.sha256")"
got="$(shasum -a 256 "$TARBALL" | cut -d' ' -f1)"
[[ "$got" == "$want" ]] || { rm -f "$TARBALL"; echo "PJSIP: SHA-256 mismatch for $TARBALL (expected $want, got $got)" >&2; exit 1; }

for slice in "${SLICES[@]}"; do
  case "$slice" in
    macos-arm64)         SDK=macosx;          TARGET="arm64-apple-macos$MIN_MACOS" ;;
    macos-x86_64)        SDK=macosx;          TARGET="x86_64-apple-macos$MIN_MACOS" ;;
    ios-arm64)           SDK=iphoneos;        TARGET="arm64-apple-ios$MIN_IOS" ;;
    ios-arm64-simulator) SDK=iphonesimulator; TARGET="arm64-apple-ios$MIN_IOS-simulator" ;;
  esac
  SYSROOT="$(xcrun --sdk "$SDK" --show-sdk-path)"
  CCBIN="$(xcrun --sdk "$SDK" --find clang)"
  LIBTOOL="$(xcrun --sdk "$SDK" --find libtool)"
  DEPS_PREFIX="$ROOT/third_party/install/$slice"
  PREFIX="$DEPS_PREFIX/pjsip"
  STAMP="$PREFIX/.pjsip-stamp"
  for f in lib/libssl.a lib/libcrypto.a lib/libopus.a; do
    [[ -f "$DEPS_PREFIX/$f" ]] || { echo "[$slice] $DEPS_PREFIX/$f missing: run scripts/build-deps-apple.sh $slice first" >&2; exit 1; }
  done
  PATCH="$ROOT/third_party/pjsip-apple-ssl-trust.patch"
  WANT="pjsip=$PJSIP_VERSION config_site=$(shasum -a 256 "$ROOT/third_party/config_site.h" | cut -c1-16) patch=$(shasum -a 256 "$PATCH" | cut -c1-16) target=$TARGET deps=$(cat "$DEPS_PREFIX/.deps-stamp")"
  if [[ $CLEAN -eq 1 ]]; then rm -rf "$PREFIX" "$BUILD/$slice/pjproject-$PJSIP_VERSION"; fi
  if [[ -f "$STAMP" && "$(cat "$STAMP")" == "$WANT" ]]; then echo "[$slice] up to date"; continue; fi
  echo "[$slice] building PJSIP $PJSIP_VERSION ($TARGET)"

  mkdir -p "$BUILD/$slice"
  SRC="$BUILD/$slice/pjproject-$PJSIP_VERSION"
  rm -rf "$SRC" "$PREFIX"
  tar -xzf "$TARBALL" -C "$BUILD/$slice"
  patch -d "$SRC" -p1 < "$PATCH" > /dev/null
  cp "$ROOT/third_party/config_site.h" "$SRC/pjlib/include/pj/config_site.h"
  LOG="$BUILD/$slice/pjsip"
  (
    cd "$SRC"
    export CC="$CCBIN -target $TARGET -isysroot $SYSROOT"
    export CXX="$CCBIN++ -target $TARGET -isysroot $SYSROOT"
    export CPP="$CC -E"
    export CFLAGS="-O2 -fPIC -Wno-unused-label"
    export CXXFLAGS="-O2 -fPIC -std=c++17"
    export LDFLAGS="-target $TARGET -isysroot $SYSROOT"
    ARGS=(--prefix="$PREFIX" --disable-video --disable-sdl --disable-ffmpeg --disable-v4l2 --disable-openh264
          --disable-libyuv --disable-vpx --with-ssl="$DEPS_PREFIX" --with-opus="$DEPS_PREFIX")
    if [[ "$slice" == macos-x86_64 ]]; then
      # Cross build for Intel Macs from any host: an explicit --host keeps configure from
      # running test programs and selects the same Darwin/CoreAudio code paths as the native build.
      ARGS+=(--host=x86_64-apple-darwin)
    elif [[ "$slice" != macos-arm64 ]]; then
      # Same cross setup as PJSIP's configure-iphone: the "darwin_ios" triple selects the iOS
      # code paths (os_info_iphone.c, AudioUnit RemoteIO, UIKit/AVFoundation frameworks).
      # TLS uses Apple's Network.framework / SecTrust backend (PJ_SSL_SOCK_IMP_APPLE in config_site.h),
      # while OpenSSL stays linked (--with-ssl) for SRTP and PEM normalisation.
      export CFLAGS="$CFLAGS -DPJ_SDK_NAME=\"\\\"$(basename "$SYSROOT")\\\"\""
      export AR="$LIBTOOL -static -o" AR_FLAGS=" " RANLIB="echo ranlib"
      export LDFLAGS="$LDFLAGS -framework AudioToolbox -framework Foundation -framework Network -framework Security"  # as configure-iphone: PJSIP's own test programs link too
      export LIBS="-framework Network -framework Security"
      ARGS+=(--host=arm64-apple-darwin_ios --disable-darwin-ssl)
    fi
    ./configure "${ARGS[@]}" > "$LOG-configure.log" 2>&1
    make dep > "$LOG-dep.log" 2>&1
    make -j"$JOBS" > "$LOG-make.log" 2>&1
    make install > "$LOG-install.log" 2>&1
  )
  echo "$WANT" > "$STAMP"
  echo "[$slice] PJSIP installed to $PREFIX"
done
