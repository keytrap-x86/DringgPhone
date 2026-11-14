# Sourced by scripts/build-{deps,pjsip,core}-android.sh: the pinned NDK and the per-ABI settings.
# Requires ROOT. Sets: SDK NDK_DIR NDK_BIN NDK_TOOLCHAIN_FILE ANDROID_API ABIS(all) JOBS DEPS
# and, through android_abi_env <abi>: ABI TRIPLE CLANG_TARGET SSL_TARGET PREFIX CC CXX AR RANLIB STRIP.
# shellcheck shell=bash
. "$ROOT/third_party/android-ndk.version"
case "$(uname -s)" in
  Darwin) _dg_default_sdk="$HOME/Library/Android/sdk"; _dg_host_tag=darwin-x86_64; JOBS="$(sysctl -n hw.ncpu)" ;;
  Linux)  _dg_default_sdk="$HOME/Android/Sdk";         _dg_host_tag=linux-x86_64;  JOBS="$(nproc)" ;;
  *) echo "unsupported build host $(uname -s)" >&2; exit 1 ;;
esac
SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$_dg_default_sdk}}"
NDK_DIR="${ANDROID_NDK_HOME:-$SDK/ndk/$NDK_VERSION}"
NDK_BIN="$NDK_DIR/toolchains/llvm/prebuilt/$_dg_host_tag/bin"
NDK_TOOLCHAIN_FILE="$NDK_DIR/build/cmake/android.toolchain.cmake"
DEPS="${DRINGG_DEPS_DIR:-$ROOT/.deps}"
ALL_ABIS=(arm64-v8a x86_64)

if [[ ! -f "$NDK_DIR/source.properties" ]] || ! grep -q "^Pkg.Revision *= *$NDK_VERSION" "$NDK_DIR/source.properties"; then
  echo "Android NDK $NDK_VERSION not found at $NDK_DIR: run scripts/android-toolchain.sh (pnpm deps:android)" >&2
  exit 1
fi

android_abi_env() {
  ABI="$1"
  case "$ABI" in
    arm64-v8a) TRIPLE=aarch64-linux-android; SSL_TARGET=android-arm64 ;;
    x86_64)    TRIPLE=x86_64-linux-android;  SSL_TARGET=android-x86_64 ;;
    *) echo "unknown ABI '$ABI' (${ALL_ABIS[*]})" >&2; exit 2 ;;
  esac
  CLANG_TARGET="$TRIPLE$ANDROID_API"
  PREFIX="$ROOT/third_party/install/android-$ABI"
  CC="$NDK_BIN/clang --target=$CLANG_TARGET"
  CXX="$NDK_BIN/clang++ --target=$CLANG_TARGET"
  AR="$NDK_BIN/llvm-ar"
  RANLIB="$NDK_BIN/llvm-ranlib"
  STRIP="$NDK_BIN/llvm-strip"
}

# fetch <name> <url> <sha256-file> <dest>: download once, verify the pinned SHA-256, fail hard on mismatch.
android_fetch() {
  local name="$1" url="$2" sumfile="$3" dest="$4" want got
  want="$(tr -d '[:space:]' < "$sumfile")"
  mkdir -p "$(dirname "$dest")"
  if [[ ! -f "$dest" ]]; then
    echo "downloading $name from $url"
    curl -fsSL --retry 3 "$url" -o "$dest.part"
    mv "$dest.part" "$dest"
  fi
  got="$(shasum -a 256 "$dest" | cut -d' ' -f1)"
  if [[ "$got" != "$want" ]]; then
    echo "$name: SHA-256 mismatch for $dest (expected $want, got $got); refusing to build" >&2
    rm -f "$dest"; exit 1
  fi
}
