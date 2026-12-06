#!/usr/bin/env bash
# Starts or stops the headless test emulator (AVD "dringg-test", scripts/android-toolchain.sh --avd), with the same
# start logic as scripts/test-core-android.sh: HEADLESS only (-no-window -no-audio -no-boot-anim), no snapshot saved.
#
# Usage: scripts/android-emulator.sh start   # no-op when adb already sees a device; else boots the AVD and waits
#        scripts/android-emulator.sh stop    # shuts down only an emulator that `start` booted (marker file)
#        scripts/android-emulator.sh status  # prints the device, Android version, ABI and page size
# The marker build/android/emulator.started records that `start` booted it; the log is build/android/emulator.log.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
case "$(uname -s)" in
  Darwin) DEFAULT_SDK="$HOME/Library/Android/sdk" ;;
  *)      DEFAULT_SDK="$HOME/Android/Sdk" ;;
esac
SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$DEFAULT_SDK}}"
ADB="$SDK/platform-tools/adb"
EMULATOR="$SDK/emulator/emulator"
AVD="${DRINGG_AVD:-dringg-test}"
MARKER="$ROOT/build/android/emulator.started"
LOGF="$ROOT/build/android/emulator.log"

status() {
  echo "device: $("$ADB" shell getprop ro.product.model | tr -d '\r'), Android $("$ADB" shell getprop ro.build.version.release | tr -d '\r') (API $("$ADB" shell getprop ro.build.version.sdk | tr -d '\r')), ABI $("$ADB" shell getprop ro.product.cpu.abi | tr -d '\r'), page size $("$ADB" shell getconf PAGESIZE | tr -d '\r')"
}

case "${1:-}" in
  start)
    "$ADB" start-server >/dev/null
    if "$ADB" get-state >/dev/null 2>&1; then
      echo "a device is already connected; not starting the emulator"
      status; exit 0
    fi
    [[ -f "${ANDROID_AVD_HOME:-$HOME/.android/avd}/$AVD.ini" ]] || { echo "no device and no AVD $AVD: run scripts/android-toolchain.sh --avd" >&2; exit 1; }
    mkdir -p "$(dirname "$LOGF")"
    echo "starting AVD $AVD headless (log: $LOGF)"
    nohup "$EMULATOR" -avd "$AVD" -no-window -no-audio -no-boot-anim -no-snapshot-save > "$LOGF" 2>&1 &
    emu_pid=$!
    echo "$emu_pid" > "$MARKER"
    for _ in $(seq 1 90); do
      "$ADB" get-state >/dev/null 2>&1 && break
      kill -0 "$emu_pid" 2>/dev/null || { rm -f "$MARKER"; echo "emulator exited before adb connected (see $LOGF)" >&2; exit 1; }
      sleep 1
    done
    "$ADB" get-state >/dev/null 2>&1 || { echo "emulator did not connect to adb (see $LOGF)" >&2; exit 1; }
    for _ in $(seq 1 180); do
      [[ "$("$ADB" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" == 1 ]] && break
      kill -0 "$emu_pid" 2>/dev/null || { rm -f "$MARKER"; echo "emulator exited while booting (see $LOGF)" >&2; exit 1; }
      sleep 2
    done
    [[ "$("$ADB" shell getprop sys.boot_completed | tr -d '\r')" == 1 ]] || { echo "emulator did not finish booting (see $LOGF)" >&2; exit 1; }
    # Animations off: Compose tests wait for idle, and the ring pulse would never settle.
    for k in window_animation_scale transition_animation_scale animator_duration_scale; do
      "$ADB" shell settings put global "$k" 0 || true
    done
    status ;;
  stop)
    if [[ -f "$MARKER" ]]; then
      echo "stopping the emulator"
      "$ADB" emu kill >/dev/null 2>&1 || true
      pid="$(cat "$MARKER")"; rm -f "$MARKER"
      for _ in $(seq 1 30); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done
    else
      echo "no emulator started by this script; leaving devices alone"
    fi ;;
  status) status ;;
  *) echo "usage: $0 start|stop|status" >&2; exit 2 ;;
esac
