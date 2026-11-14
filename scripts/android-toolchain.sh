#!/usr/bin/env bash
# Installs the pinned Android NDK (third_party/android-ndk.version) into the Android SDK
# ($ANDROID_HOME, default ~/Library/Android/sdk on macOS, ~/Android/Sdk on Linux) as
# <sdk>/ndk/<NDK_VERSION>, and optionally creates the headless test AVD.
#
# Usage: scripts/android-toolchain.sh [--accept-android-sdk-license] [--avd]
#   --accept-android-sdk-license  needed for the first NDK install when <sdk>/licenses/android-sdk-license
#                                 does not exist yet (i.e. the Android SDK License was never accepted, e.g.
#                                 in Android Studio). Records nothing else; read the licence at
#                                 https://developer.android.com/studio/terms before passing it.
#   --avd                         also create the AVD "dringg-test" (API 37.1, arm64-v8a, system image
#                                 already installed in the SDK) by hand, without sdkmanager/avdmanager.
#
# Downloads only from dl.google.com. The archive is checked against the size and SHA-1 Google publishes in
# the SDK repository metadata (repository2-3.xml) and, once recorded, the SHA-256 in
# third_party/android-ndk.sha256. Idempotent: an installed NDK whose source.properties names the pinned
# version is left alone. CMake/Ninja come from the host (Homebrew); the NDK's CMake toolchain file
# (<ndk>/build/cmake/android.toolchain.cmake) is used by scripts/build-*-android.sh.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/third_party/android-ndk.version"
case "$(uname -s)" in
  Darwin) DEFAULT_SDK="$HOME/Library/Android/sdk" ;;
  *)      DEFAULT_SDK="$HOME/Android/Sdk" ;;
esac
SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$DEFAULT_SDK}}"
DEPS="${DRINGG_DEPS_DIR:-$ROOT/.deps}/android"
NDK_DIR="$SDK/ndk/$NDK_VERSION"
AVD_NAME=dringg-test
AVD_IMAGE="system-images;android-37.1;google_apis_playstore_ps16k;arm64-v8a"

ACCEPT=0; MAKE_AVD=0
for a in "$@"; do
  case "$a" in
    --accept-android-sdk-license) ACCEPT=1 ;;
    --avd) MAKE_AVD=1 ;;
    *) echo "usage: $0 [--accept-android-sdk-license] [--avd]" >&2; exit 2 ;;
  esac
done

[[ -d "$SDK" ]] || { echo "Android SDK not found at $SDK (set ANDROID_HOME)" >&2; exit 1; }
[[ "$(uname -s)" == Darwin ]] || { echo "only the macOS host is pinned so far (NDK_URL is the darwin archive)" >&2; exit 1; }

ndk_installed() {
  [[ -f "$NDK_DIR/source.properties" ]] && grep -q "^Pkg.Revision *= *$NDK_VERSION" "$NDK_DIR/source.properties" \
    && [[ -f "$NDK_DIR/build/cmake/android.toolchain.cmake" ]]
}

if ndk_installed; then
  echo "NDK $NDK_VERSION ($NDK_RELEASE): up to date at $NDK_DIR"
else
  if [[ ! -f "$SDK/licenses/android-sdk-license" && $ACCEPT -ne 1 ]]; then
    echo "The Android SDK License has not been accepted on this machine ($SDK/licenses/android-sdk-license missing)." >&2
    echo "Read https://developer.android.com/studio/terms and rerun with --accept-android-sdk-license." >&2
    exit 1
  fi
  mkdir -p "$DEPS"
  ZIP="$DEPS/$(basename "$NDK_URL")"
  if [[ ! -f "$ZIP" ]]; then
    echo "downloading NDK $NDK_VERSION from $NDK_URL ($NDK_SIZE bytes)"
    curl -fL --retry 3 -o "$ZIP.part" "$NDK_URL"
    mv "$ZIP.part" "$ZIP"
  fi
  size="$(stat -f %z "$ZIP")"
  sha1="$(shasum -a 1 "$ZIP" | cut -d' ' -f1)"
  if [[ "$size" != "$NDK_SIZE" || "$sha1" != "$NDK_SHA1" ]]; then
    echo "NDK archive mismatch: size $size (want $NDK_SIZE), SHA-1 $sha1 (want $NDK_SHA1); deleting it" >&2
    rm -f "$ZIP"; exit 1
  fi
  sha256="$(shasum -a 256 "$ZIP" | cut -d' ' -f1)"
  SUMFILE="$ROOT/third_party/android-ndk.sha256"
  if [[ -f "$SUMFILE" ]]; then
    want="$(tr -d '[:space:]' < "$SUMFILE")"
    [[ "$sha256" == "$want" ]] || { echo "NDK archive SHA-256 $sha256 != pinned $want; deleting it" >&2; rm -f "$ZIP"; exit 1; }
  else
    echo "$sha256" > "$SUMFILE"
    echo "recorded SHA-256 of the SHA-1-verified archive in $SUMFILE (commit it)"
  fi
  STAGE="$SDK/ndk/.dringg-unpack-$NDK_VERSION"
  rm -rf "$STAGE"; mkdir -p "$STAGE"
  echo "unpacking into $NDK_DIR"
  unzip -q "$ZIP" -d "$STAGE"
  top="$(find "$STAGE" -mindepth 1 -maxdepth 1 -type d | head -1)"
  [[ -f "$top/source.properties" ]] || { echo "unexpected archive layout under $STAGE" >&2; exit 1; }
  rm -rf "$NDK_DIR"; mkdir -p "$SDK/ndk"
  mv "$top" "$NDK_DIR"; rm -rf "$STAGE"
  ndk_installed || { echo "NDK install check failed for $NDK_DIR" >&2; exit 1; }
  echo "NDK $NDK_VERSION installed at $NDK_DIR"
fi

if [[ $MAKE_AVD -eq 1 ]]; then
  IMG_REL="system-images/android-37.1/google_apis_playstore_ps16k/arm64-v8a"
  [[ -f "$SDK/$IMG_REL/system.img" ]] || { echo "system image $IMG_REL not installed in $SDK" >&2; exit 1; }
  AVD_HOME="${ANDROID_AVD_HOME:-$HOME/.android/avd}"
  if [[ -f "$AVD_HOME/$AVD_NAME.ini" && -f "$AVD_HOME/$AVD_NAME.avd/config.ini" ]]; then
    echo "AVD $AVD_NAME: exists ($AVD_HOME/$AVD_NAME.avd)"
  else
    # The files avdmanager writes for `create avd -k "$AVD_IMAGE" -d pixel_7`, reduced to what the
    # emulator needs for a headless test device.
    mkdir -p "$AVD_HOME/$AVD_NAME.avd"
    cat > "$AVD_HOME/$AVD_NAME.ini" <<EOF
avd.ini.encoding=UTF-8
path=$AVD_HOME/$AVD_NAME.avd
path.rel=avd/$AVD_NAME.avd
target=android-37.1
EOF
    cat > "$AVD_HOME/$AVD_NAME.avd/config.ini" <<EOF
AvdId=$AVD_NAME
avd.ini.displayname=$AVD_NAME
avd.ini.encoding=UTF-8
abi.type=arm64-v8a
hw.cpu.arch=arm64
hw.cpu.ncore=4
hw.ramSize=4096
hw.audioInput=no
hw.audioOutput=no
hw.camera.back=none
hw.camera.front=none
hw.gpu.enabled=no
hw.keyboard=yes
hw.lcd.density=420
hw.lcd.height=2400
hw.lcd.width=1080
image.sysdir.1=$IMG_REL/
tag.id=google_apis_playstore
tag.display=Google Play
PlayStore.enabled=true
disk.dataPartition.size=6G
fastboot.forceColdBoot=yes
EOF
    echo "AVD $AVD_NAME created ($AVD_IMAGE) at $AVD_HOME/$AVD_NAME.avd"
  fi
fi

echo "versions:"
echo "  NDK      $(grep '^Pkg.Revision' "$NDK_DIR/source.properties" | sed 's/.*= *//') ($NDK_DIR)"
echo "  clang    $("$NDK_DIR/toolchains/llvm/prebuilt/darwin-x86_64/bin/clang" --version | head -1)"
echo "  cmake    $(cmake --version | head -1) (host)"
echo "  ninja    $(ninja --version) (host)"
echo "  minSdk   $ANDROID_API"
[[ -x "$SDK/emulator/emulator" ]] && echo "  emulator $("$SDK/emulator/emulator" -version 2>/dev/null | head -1)"
[[ -x "$SDK/platform-tools/adb" ]] && echo "  adb      $("$SDK/platform-tools/adb" version | head -1)"
exit 0
