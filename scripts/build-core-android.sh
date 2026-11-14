#!/usr/bin/env bash
# Builds the DringgPhone core for Android (minSdk 26) with the pinned NDK, after its dependencies
# (scripts/build-deps-android.sh, scripts/build-pjsip-android.sh; run automatically, idempotent).
#
# Usage: scripts/build-core-android.sh [--tests] [abi...]     abi: arm64-v8a (default) | x86_64
# Output (git-ignored, under build/android/):
#   jniLibs/<abi>/libdringg.so        the C ABI (dg_*) as one shared library: core + PJSIP + OpenSSL + Opus
#                                     + SQLite + static libc++; stripped; Gradle jniLibs layout
#   static/<abi>/libDringgCore.a      the same as ONE merged static archive (core + all dependencies)
#   include/dringg/dringg.h           the public header
#   <abi>/                            the CMake build tree (unstripped libdringg.so, libdringg_core.a)
#   <abi>/core/tests/dringg_core_tests   with --tests: the doctest suite as an Android executable
#                                     (API 28+; run it on a device/emulator with scripts/test-core-android.sh)
# Checks: libdringg.so exports only dg_* (+ JNI_On*/Java_* when a JNI layer is linked in), every LOAD
# segment is 16 KB aligned, NEEDED lists only NDK system libraries.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/scripts/android-env.sh"
OUT="$ROOT/build/android"
NEEDED_OK="libc.so libm.so libdl.so liblog.so libOpenSLES.so"

TESTS=0; ABIS=()
for a in "$@"; do
  case "$a" in
    --tests) TESTS=1 ;;
    arm64-v8a|x86_64) ABIS+=("$a") ;;
    *) echo "usage: $0 [--tests] [${ALL_ABIS[*]}]" >&2; exit 2 ;;
  esac
done
[[ ${#ABIS[@]} -gt 0 ]] || ABIS=(arm64-v8a)
command -v cmake >/dev/null && command -v ninja >/dev/null || { echo "cmake and ninja must be on PATH (Homebrew)" >&2; exit 1; }

for abi in "${ABIS[@]}"; do
  "$ROOT/scripts/build-deps-android.sh" "$abi"
  "$ROOT/scripts/build-pjsip-android.sh" "$abi"
  android_abi_env "$abi"
  BDIR="$OUT/$abi"
  ARGS=(-G Ninja -DCMAKE_TOOLCHAIN_FILE="$NDK_TOOLCHAIN_FILE" -DANDROID_ABI="$abi"
        -DANDROID_PLATFORM="android-$ANDROID_API" -DANDROID_STL=c++_static -DCMAKE_BUILD_TYPE=Release
        -DDRINGG_PJSIP_PREFIX="$PREFIX/pjsip")
  TARGETS=(dringg_core dringg_shared)
  if [[ $TESTS -eq 1 ]]; then
    ARGS+=(-DDRINGG_BUILD_TESTS=ON)
    TARGETS+=(dringg_core_tests)
    # doctest (pinned in core/tests/CMakeLists.txt, ADR 0008): reuse a copy an earlier host build already
    # fetched and hash-checked, if any; otherwise FetchContent downloads the pinned archive itself.
    for d in "$ROOT"/build/*/_deps/doctest-src; do
      if [[ -f "$d/doctest/doctest.h" && -f "$d/scripts/cmake/doctest.cmake" ]]; then
        ARGS+=(-DFETCHCONTENT_SOURCE_DIR_DOCTEST="$d"); break
      fi
    done
  else
    ARGS+=(-DDRINGG_BUILD_TESTS=OFF)
  fi
  echo "[$abi] configuring the core ($CLANG_TARGET, NDK $NDK_VERSION)"
  # The core's CMake reads OPENSSL_ROOT_DIR / OPUS_ROOT_DIR as hints (as for the Apple slices).
  OPENSSL_ROOT_DIR="$PREFIX" OPUS_ROOT_DIR="$PREFIX" cmake -S "$ROOT" -B "$BDIR" "${ARGS[@]}" > "$BDIR.configure.log" 2>&1 \
    || { cat "$BDIR.configure.log" >&2; exit 1; }
  cmake --build "$BDIR" --target "${TARGETS[@]}"

  SO="$BDIR/core/libdringg.so"
  # ---- checks ----
  extra="$("$NDK_BIN/llvm-nm" -D --defined-only "$SO" | awk '{print $3}' | grep -Ev '^(dg_|JNI_On|Java_)' || true)"
  [[ -z "$extra" ]] || { echo "[$abi] libdringg.so exports more than the C ABI:"$'\n'"$extra" >&2; exit 1; }
  while read -r align; do
    (( align >= 0x4000 )) || { echo "[$abi] libdringg.so has a LOAD segment aligned to $align (< 16 KB)" >&2; exit 1; }
  done < <("$NDK_BIN/llvm-readelf" -lW "$SO" | awk '$1=="LOAD"{print $NF}')
  for n in $("$NDK_BIN/llvm-readelf" -d "$SO" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p'); do
    [[ " $NEEDED_OK " == *" $n "* ]] || { echo "[$abi] libdringg.so needs unexpected $n" >&2; exit 1; }
  done

  # ---- staging ----
  mkdir -p "$OUT/jniLibs/$abi" "$OUT/static/$abi" "$OUT/include/dringg"
  "$STRIP" --strip-unneeded -o "$OUT/jniLibs/$abi/libdringg.so" "$SO"
  cp "$ROOT/core/include/dringg/dringg.h" "$OUT/include/dringg/dringg.h"
  libs=("$BDIR/core/libdringg_core.a")
  while IFS= read -r f; do libs+=("$f"); done < <(ls "$PREFIX"/pjsip/lib/lib*.a | sort)
  libs+=("$PREFIX/lib/libssl.a" "$PREFIX/lib/libcrypto.a" "$PREFIX/lib/libopus.a" "$PREFIX/lib/libsqlite3.a")
  rm -f "$OUT/static/$abi/libDringgCore.a"
  "$AR" qcsL "$OUT/static/$abi/libDringgCore.a" "${libs[@]}"

  echo "[$abi] core built:"
  echo "    $OUT/jniLibs/$abi/libdringg.so  $(du -h "$OUT/jniLibs/$abi/libdringg.so" | cut -f1)  exports $("$NDK_BIN/llvm-nm" -D --defined-only "$SO" | grep -c ' dg_') dg_* functions, NEEDED: $("$NDK_BIN/llvm-readelf" -d "$SO" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p' | paste -sd' ' -)"
  echo "    $OUT/static/$abi/libDringgCore.a  $(du -h "$OUT/static/$abi/libDringgCore.a" | cut -f1)"
  [[ $TESTS -eq 1 ]] && echo "    $BDIR/core/tests/dringg_core_tests"
done
echo "done: ${ABIS[*]}"
