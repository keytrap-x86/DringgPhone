#!/usr/bin/env bash
# Builds OpenSSL, Opus and SQLite as STATIC, position-independent libraries for Android
# (minSdk = ANDROID_API from third_party/android-ndk.version, 26) with the pinned NDK, from the
# pinned, checksum-verified sources:
#   third_party/openssl.{version,sha256}  third_party/opus.{version,sha256}  third_party/sqlite.{version,sha256}
# SQLite: Android has no SQLite the NDK may link (the platform's libsqlite is not an NDK API), so the
# pinned amalgamation (the one the Windows build uses) is compiled in, with the same options.
# Output: third_party/install/android-<abi>/{include,lib}  (git-ignored).
#
# Usage: scripts/build-deps-android.sh [--clean] [abi...]   abi: arm64-v8a (default) | x86_64
# Idempotent: an ABI whose stamp (versions, NDK, API level) matches is skipped. --clean first removes
# the ABI's install tree (including the PJSIP that scripts/build-pjsip-android.sh puts under it).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/scripts/android-env.sh"
. "$ROOT/third_party/openssl.version"
. "$ROOT/third_party/opus.version"
. "$ROOT/third_party/sqlite.version"
BUILD="$DEPS/build-android"
SQLITE_DEFS="-DSQLITE_THREADSAFE=1 -DSQLITE_OMIT_LOAD_EXTENSION"

CLEAN=0; ABIS=()
for a in "$@"; do
  case "$a" in
    --clean) CLEAN=1 ;;
    arm64-v8a|x86_64) ABIS+=("$a") ;;
    *) echo "usage: $0 [--clean] [${ALL_ABIS[*]}]" >&2; exit 2 ;;
  esac
done
[[ ${#ABIS[@]} -gt 0 ]] || ABIS=(arm64-v8a)

OPENSSL_TAR="$DEPS/openssl-$OPENSSL_VERSION.tar.gz"
OPUS_TAR="$DEPS/opus-$OPUS_VERSION.tar.gz"
SQLITE_ZIP="$DEPS/$SQLITE_AMALGAMATION.zip"
android_fetch OpenSSL "$OPENSSL_URL" "$ROOT/third_party/openssl.sha256" "$OPENSSL_TAR"
android_fetch Opus "$OPUS_URL" "$ROOT/third_party/opus.sha256" "$OPUS_TAR"
android_fetch SQLite "$SQLITE_URL" "$ROOT/third_party/sqlite.sha256" "$SQLITE_ZIP"

for abi in "${ABIS[@]}"; do
  android_abi_env "$abi"
  STAMP="$PREFIX/.deps-stamp"
  WANT="openssl=$OPENSSL_VERSION opus=$OPUS_VERSION sqlite=$SQLITE_VERSION sqlite_defs=$SQLITE_DEFS ndk=$NDK_VERSION target=$CLANG_TARGET"
  if [[ $CLEAN -eq 1 ]]; then rm -rf "$PREFIX" "$BUILD/$abi"; fi
  if [[ -f "$STAMP" && "$(cat "$STAMP")" == "$WANT" ]] \
     && [[ -f "$PREFIX/lib/libcrypto.a" && -f "$PREFIX/lib/libssl.a" && -f "$PREFIX/lib/libopus.a" && -f "$PREFIX/lib/libsqlite3.a" ]]; then
    echo "[$abi] up to date ($WANT)"; continue
  fi
  echo "[$abi] building OpenSSL $OPENSSL_VERSION + Opus $OPUS_VERSION + SQLite $SQLITE_VERSION ($CLANG_TARGET, NDK $NDK_VERSION)"
  rm -rf "$BUILD/$abi" "$PREFIX/include/openssl" "$PREFIX/include/opus" "$PREFIX/include/sqlite3.h" "$PREFIX/include/sqlite3ext.h" \
         "$PREFIX"/lib/lib{crypto,ssl,opus,sqlite3}.a "$PREFIX/lib/pkgconfig" "$STAMP"
  mkdir -p "$BUILD/$abi" "$PREFIX/include" "$PREFIX/lib"
  LOG="$BUILD/$abi"

  # ---- OpenSSL (its own android-* targets: ANDROID_NDK_ROOT + the NDK clang on PATH) ----
  tar -xzf "$OPENSSL_TAR" -C "$BUILD/$abi"
  (
    cd "$BUILD/$abi/openssl-$OPENSSL_VERSION"
    export ANDROID_NDK_ROOT="$NDK_DIR" PATH="$NDK_BIN:$PATH"
    ./Configure "$SSL_TARGET" "-D__ANDROID_API__=$ANDROID_API" no-shared no-tests no-apps no-docs no-module no-legacy no-dso \
      --prefix="$PREFIX" --openssldir=/system/etc/security --libdir=lib > "$LOG/openssl-configure.log" 2>&1
    make -j"$JOBS" build_libs > "$LOG/openssl-make.log" 2>&1
    make install_dev > "$LOG/openssl-install.log" 2>&1
  )
  [[ -f "$PREFIX/lib/libcrypto.a" ]] || { echo "[$abi] OpenSSL produced no libcrypto.a (see $LOG/openssl-*.log)" >&2; exit 1; }

  # ---- Opus ----
  tar -xzf "$OPUS_TAR" -C "$BUILD/$abi"
  (
    cd "$BUILD/$abi/opus-$OPUS_VERSION"
    export CC AR RANLIB STRIP CFLAGS="-O2 -fPIC"
    ./configure --host="$TRIPLE" --prefix="$PREFIX" --disable-shared --enable-static \
      --disable-doc --disable-extra-programs > "$LOG/opus-configure.log" 2>&1
    make -j"$JOBS" > "$LOG/opus-make.log" 2>&1
    make install > "$LOG/opus-install.log" 2>&1
  )
  [[ -f "$PREFIX/lib/libopus.a" ]] || { echo "[$abi] Opus produced no libopus.a (see $LOG/opus-*.log)" >&2; exit 1; }

  # ---- SQLite (amalgamation, same options as scripts/build-deps-windows.ps1) ----
  unzip -q "$SQLITE_ZIP" -d "$BUILD/$abi"
  (
    cd "$BUILD/$abi/$SQLITE_AMALGAMATION"
    # shellcheck disable=SC2086
    $CC -c -O2 -fPIC $SQLITE_DEFS sqlite3.c -o sqlite3.o > "$LOG/sqlite.log" 2>&1
    "$AR" rcs "$PREFIX/lib/libsqlite3.a" sqlite3.o
    cp sqlite3.h sqlite3ext.h "$PREFIX/include/"
  )

  # OpenSSL's and Opus' .pc files carry this checkout's absolute prefix; nothing reads them (the core's
  # CMake and PJSIP's configure are given the paths), so drop them rather than ship stale paths.
  rm -rf "$PREFIX/lib/pkgconfig" "$PREFIX/share"

  echo "$WANT" > "$STAMP"
  echo "[$abi] built:"
  for f in libssl.a libcrypto.a libopus.a libsqlite3.a; do
    machines="$("$NDK_BIN/llvm-readelf" -h "$PREFIX/lib/$f" | sed -n 's/^ *Machine: *//p' | sort -u | paste -sd, -)"
    echo "    $PREFIX/lib/$f  $(du -h "$PREFIX/lib/$f" | cut -f1)  $machines"
  done
done
echo "done: ${ABIS[*]}"
