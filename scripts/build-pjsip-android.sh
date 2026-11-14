#!/usr/bin/env bash
# Builds the pinned PJSIP release for Android (minSdk 26, third_party/android-ndk.version) with the
# pinned NDK against the OpenSSL/Opus built by scripts/build-deps-android.sh, using the shared
# third_party/config_site.h (its __ANDROID__ block: OpenSL ES audio, no JNI_OnLoad, video off).
# Output: third_party/install/android-<abi>/pjsip/{include,lib}  (git-ignored).
#
# Usage: scripts/build-pjsip-android.sh [--clean] [abi...]   abi: arm64-v8a (default) | x86_64
# Idempotent: skipped when the stamp (PJSIP version, config_site hash, NDK, target, deps) matches.
#
# Deviations from a plain ./configure --host=<triple>, both applied to the extracted copy only:
#  - pjlib's GUID generator: configure picks guid_android.c for *android*, which calls java.util.UUID
#    through JNI from whatever thread asks (PJSIP's own threads: Call-ID, tags) and returns NULL when no
#    JVM is attached (a native test binary). guid_simple.c (pj_rand based, the generic Unix fallback) is
#    used instead.
#  - the installed libpjproject.pc is made relocatable (prefix=${pcfiledir}/../..) so it never names a
#    stale absolute path; the core's CMake does not read it on Android anyway (core/CMakeLists.txt lists
#    the archives of the prefix).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/scripts/android-env.sh"
. "$ROOT/third_party/pjsip.version"
BUILD="$DEPS/build-android"

CLEAN=0; ABIS=()
for a in "$@"; do
  case "$a" in
    --clean) CLEAN=1 ;;
    arm64-v8a|x86_64) ABIS+=("$a") ;;
    *) echo "usage: $0 [--clean] [${ALL_ABIS[*]}]" >&2; exit 2 ;;
  esac
done
[[ ${#ABIS[@]} -gt 0 ]] || ABIS=(arm64-v8a)

TARBALL="$DEPS/pjproject-$PJSIP_VERSION.tar.gz"
android_fetch PJSIP "$PJSIP_URL" "$ROOT/third_party/pjsip.sha256" "$TARBALL"

for abi in "${ABIS[@]}"; do
  android_abi_env "$abi"
  DEPS_PREFIX="$PREFIX"
  PJ_PREFIX="$DEPS_PREFIX/pjsip"
  STAMP="$PJ_PREFIX/.pjsip-stamp"
  for f in lib/libssl.a lib/libcrypto.a lib/libopus.a; do
    [[ -f "$DEPS_PREFIX/$f" ]] || { echo "[$abi] $DEPS_PREFIX/$f missing: run scripts/build-deps-android.sh $abi first" >&2; exit 1; }
  done
  WANT="pjsip=$PJSIP_VERSION config_site=$(shasum -a 256 "$ROOT/third_party/config_site.h" | cut -c1-16) script=$(shasum -a 256 "$0" | cut -c1-16) ndk=$NDK_VERSION target=$CLANG_TARGET deps=$(cat "$DEPS_PREFIX/.deps-stamp")"
  if [[ $CLEAN -eq 1 ]]; then rm -rf "$PJ_PREFIX" "$BUILD/$abi/pjproject-$PJSIP_VERSION"; fi
  if [[ -f "$STAMP" && "$(cat "$STAMP")" == "$WANT" ]]; then echo "[$abi] PJSIP up to date"; continue; fi
  echo "[$abi] building PJSIP $PJSIP_VERSION ($CLANG_TARGET, NDK $NDK_VERSION)"

  mkdir -p "$BUILD/$abi"
  SRC="$BUILD/$abi/pjproject-$PJSIP_VERSION"
  rm -rf "$SRC" "$PJ_PREFIX"
  tar -xzf "$TARBALL" -C "$BUILD/$abi"
  cp "$ROOT/third_party/config_site.h" "$SRC/pjlib/include/pj/config_site.h"
  LOG="$BUILD/$abi/pjsip"
  (
    cd "$SRC"
    export CC CXX AR="$AR" RANLIB="$RANLIB"
    export TARGET_ABI="$abi"   # aconfigure's *android* branch reads it (ac_target_arch)
    # PJSIP 2.17's opensl_dev.c calls opensl_to_pj_error() (line 229) before defining it (line 336);
    # NDK clang makes that implicit declaration an error. The implicit int(int) signature matches the
    # real pj_status_t(SLresult) on every Android ABI, so it is downgraded to a warning, nothing else.
    export CFLAGS="-O2 -fPIC -Wno-unused-label -Wno-error=implicit-function-declaration"
    export CXXFLAGS="-O2 -fPIC -std=c++17"
    export LDFLAGS=""
    ./configure --host="$TRIPLE" --prefix="$PJ_PREFIX" \
      --disable-video --disable-sdl --disable-ffmpeg --disable-v4l2 --disable-openh264 \
      --disable-libyuv --disable-vpx --disable-android-mediacodec \
      --with-ssl="$DEPS_PREFIX" --with-opus="$DEPS_PREFIX" > "$LOG-configure.log" 2>&1
    grep -E "sound device backend|OpenSSL|[Oo]pus" "$LOG-configure.log" | sed "s/^/[$abi] configure: /" || true
    # See the header: guid_simple.o instead of the JNI-based guid_android.o.
    grep -q 'guid_android.o' pjlib/build/os-auto.mak \
      || { echo "[$abi] expected guid_android.o in pjlib/build/os-auto.mak (PJSIP layout changed?)" >&2; exit 1; }
    sed -i.orig 's/guid_android\.o/guid_simple.o/' pjlib/build/os-auto.mak
    make dep > "$LOG-dep.log" 2>&1
    make -j"$JOBS" > "$LOG-make.log" 2>&1
    make install > "$LOG-install.log" 2>&1
  )
  PC="$PJ_PREFIX/lib/pkgconfig/libpjproject.pc"
  if [[ -f "$PC" ]]; then
    sed -i.orig -e 's|^prefix=.*|prefix=${pcfiledir}/../..|' -e "s|$PJ_PREFIX|\${prefix}|g" -e "s|$DEPS_PREFIX|\${prefix}/..|g" "$PC" \
      && rm -f "$PC.orig"
    if grep -q "$ROOT" "$PC"; then echo "[$abi] $PC still names $ROOT" >&2; exit 1; fi
  fi
  ls "$PJ_PREFIX"/lib/libpj-*.a > /dev/null 2>&1 || { echo "[$abi] PJSIP produced no libpj (see $LOG-*.log)" >&2; exit 1; }
  echo "$WANT" > "$STAMP"
  echo "[$abi] PJSIP installed to $PJ_PREFIX:"
  for f in "$PJ_PREFIX"/lib/lib*.a; do
    echo "    $(basename "$f")  $("$NDK_BIN/llvm-readelf" -h "$f" | sed -n 's/^ *Machine: *//p' | sort -u | paste -sd, -)"
  done
done
echo "done: ${ABIS[*]}"
