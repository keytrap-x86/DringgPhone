#!/usr/bin/env bash
# Builds OpenSSL and Opus as STATIC libraries from the pinned, checksum-verified
# sources (third_party/openssl.{version,sha256}, third_party/opus.{version,sha256})
# for the Apple slices the xcframework needs:
#   macos-arm64          min macOS 14.0
#   macos-x86_64         min macOS 14.0 (Intel Macs; lipo'd with macos-arm64 into one universal macOS slice)
#   ios-arm64            min iOS 16.0 (device)
#   ios-arm64-simulator  min iOS 16.0 (simulator)
# Output: third_party/install/<slice>/{include,lib}  (git-ignored).
#
# Usage: scripts/build-deps-apple.sh [--clean] [slice...]     (default: all slices)
# Idempotent: a slice whose stamp (versions + deployment target) matches is skipped.
# --clean first removes the slice's install tree (this includes the PJSIP build that
# scripts/build-pjsip-apple.sh puts under it) and the build trees.
# Homebrew fallback (macOS slice only): see scripts/build-core-apple.sh, DRINGG_APPLE_DEPS=homebrew.
set -euo pipefail

if [[ -z "${DEVELOPER_DIR:-}" && -d /Applications/Xcode.app/Contents/Developer ]]; then
  export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
fi
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/third_party/openssl.version"
. "$ROOT/third_party/opus.version"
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

# Per slice: SDK name, clang -target triple, OpenSSL Configure target, flags.
slice_env() {
  case "$1" in
    macos-arm64)         SDK=macosx;          TARGET="arm64-apple-macos$MIN_MACOS";            SSL_TARGET=darwin64-arm64-cc;          HOST=aarch64-apple-darwin ;;
    macos-x86_64)        SDK=macosx;          TARGET="x86_64-apple-macos$MIN_MACOS";           SSL_TARGET=darwin64-x86_64-cc;         HOST=x86_64-apple-darwin ;;
    ios-arm64)           SDK=iphoneos;        TARGET="arm64-apple-ios$MIN_IOS";                SSL_TARGET=ios64-xcrun;                HOST=aarch64-apple-darwin ;;
    ios-arm64-simulator) SDK=iphonesimulator; TARGET="arm64-apple-ios$MIN_IOS-simulator";      SSL_TARGET=iossimulator-arm64-xcrun;   HOST=aarch64-apple-darwin ;;
  esac
  SYSROOT="$(xcrun --sdk "$SDK" --show-sdk-path)"
  CCBIN="$(xcrun --sdk "$SDK" --find clang)"
  CC_FULL="$CCBIN -target $TARGET -isysroot $SYSROOT"
}

fetch() { # name version url sha256file tarball
  local name="$1" url="$3" sumfile="$4" tarball="$5" want
  want="$(tr -d '[:space:]' < "$sumfile")"
  mkdir -p "$DEPS"
  [[ -f "$tarball" ]] || { echo "downloading $name from $url"; curl -fsSL "$url" -o "$tarball"; }
  local got; got="$(shasum -a 256 "$tarball" | cut -d' ' -f1)"
  if [[ "$got" != "$want" ]]; then
    echo "$name: SHA-256 mismatch for $tarball (expected $want, got $got); refusing to build" >&2
    rm -f "$tarball"; exit 1
  fi
}

OPENSSL_TAR="$DEPS/openssl-$OPENSSL_VERSION.tar.gz"
OPUS_TAR="$DEPS/opus-$OPUS_VERSION.tar.gz"
fetch OpenSSL "$OPENSSL_VERSION" "$OPENSSL_URL" "$ROOT/third_party/openssl.sha256" "$OPENSSL_TAR"
fetch Opus "$OPUS_VERSION" "$OPUS_URL" "$ROOT/third_party/opus.sha256" "$OPUS_TAR"

for slice in "${SLICES[@]}"; do
  slice_env "$slice"
  PREFIX="$ROOT/third_party/install/$slice"
  STAMP="$PREFIX/.deps-stamp"
  WANT="openssl=$OPENSSL_VERSION opus=$OPUS_VERSION target=$TARGET"
  if [[ $CLEAN -eq 1 ]]; then rm -rf "$PREFIX" "$BUILD/$slice"; fi
  if [[ -f "$STAMP" && "$(cat "$STAMP")" == "$WANT" && -f "$PREFIX/lib/libcrypto.a" && -f "$PREFIX/lib/libssl.a" && -f "$PREFIX/lib/libopus.a" ]]; then
    echo "[$slice] up to date ($WANT)"; continue
  fi
  echo "[$slice] building OpenSSL $OPENSSL_VERSION + Opus $OPUS_VERSION ($TARGET)"
  rm -rf "$BUILD/$slice" "$PREFIX/include/openssl" "$PREFIX/include/opus" "$PREFIX/lib/libcrypto.a" "$PREFIX/lib/libssl.a" "$PREFIX/lib/libopus.a" "$STAMP"
  mkdir -p "$BUILD/$slice" "$PREFIX"

  # ---- OpenSSL ----
  tar -xzf "$OPENSSL_TAR" -C "$BUILD/$slice"
  (
    cd "$BUILD/$slice/openssl-$OPENSSL_VERSION"
    case "$slice" in
      macos-arm64|macos-x86_64) MINFLAG="-mmacosx-version-min=$MIN_MACOS" ;;
      ios-arm64)           MINFLAG="-miphoneos-version-min=$MIN_IOS" ;;
      ios-arm64-simulator) MINFLAG="-mios-simulator-version-min=$MIN_IOS" ;;
    esac
    ./Configure "$SSL_TARGET" "$MINFLAG" no-shared no-tests no-apps no-docs no-module no-legacy no-dso \
      --prefix="$PREFIX" --openssldir="$PREFIX/ssl" > "$BUILD/$slice/openssl-configure.log" 2>&1
    make -j"$JOBS" build_libs > "$BUILD/$slice/openssl-make.log" 2>&1
    make install_dev > "$BUILD/$slice/openssl-install.log" 2>&1
  )
  # install_dev may use lib64 on some systems; macOS uses lib.
  [[ -f "$PREFIX/lib/libcrypto.a" ]] || { echo "OpenSSL build for $slice produced no libcrypto.a" >&2; exit 1; }

  # ---- Opus ----
  tar -xzf "$OPUS_TAR" -C "$BUILD/$slice"
  (
    cd "$BUILD/$slice/opus-$OPUS_VERSION"
    export CC="$CC_FULL" CFLAGS="-O2 -fPIC"
    ./configure --host="$HOST" --prefix="$PREFIX" --disable-shared --enable-static \
      --disable-doc --disable-extra-programs > "$BUILD/$slice/opus-configure.log" 2>&1
    make -j"$JOBS" > "$BUILD/$slice/opus-make.log" 2>&1
    make install > "$BUILD/$slice/opus-install.log" 2>&1
  )
  [[ -f "$PREFIX/lib/libopus.a" ]] || { echo "Opus build for $slice produced no libopus.a" >&2; exit 1; }

  echo "$WANT" > "$STAMP"
  echo "[$slice] built:"
  for f in libssl.a libcrypto.a libopus.a; do
    echo "    $PREFIX/lib/$f  $(du -h "$PREFIX/lib/$f" | cut -f1)  $(lipo -info "$PREFIX/lib/$f" | sed 's/.*: //')"
  done
done
echo "done: ${SLICES[*]}"
