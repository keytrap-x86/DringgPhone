#!/usr/bin/env bash
# Runs the core's doctest suite (built by scripts/build-core-android.sh --tests) on an Android emulator
# or device through adb, one process per test case (as ctest does on the host).
#
# Usage: scripts/test-core-android.sh [--live] [--keep-emulator] [abi]     abi: arm64-v8a (default)
#   Offline tests (names without "live") always run. --live also runs the live tests (names with "live",
#   serially) against the SIP test server (pnpm server:up) when it answers on the host's 127.0.0.1:5060:
#   the emulator reaches the host as 10.0.2.2 (DRINGG_IT_SERVER, override with DRINGG_IT_ANDROID_SERVER).
#   Passwords come from infrastructure/sip-test-server/test-accounts.env and reach the device process only
#   through adb's stdin (never on a command line, never printed).
# Device: the first one adb lists; with none, the AVD "dringg-test" (scripts/android-toolchain.sh --avd) is
# started HEADLESS (-no-window -no-audio -no-boot-anim) and, unless --keep-emulator, shut down afterwards.
# Files on the device: /data/local/tmp/dringg (binary, sipp/, tls/, tmp/), removed afterwards.
# Exit status: 0 when no test case failed.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
. "$ROOT/scripts/android-env.sh"
ADB="$SDK/platform-tools/adb"
EMULATOR="$SDK/emulator/emulator"
AVD=dringg-test
DEV_DIR=/data/local/tmp/dringg
LIVE=0; KEEP=0; ABI=arm64-v8a
for a in "$@"; do
  case "$a" in
    --live) LIVE=1 ;;
    --keep-emulator) KEEP=1 ;;
    arm64-v8a|x86_64) ABI="$a" ;;
    *) echo "usage: $0 [--live] [--keep-emulator] [${ALL_ABIS[*]}]" >&2; exit 2 ;;
  esac
done
BIN="$ROOT/build/android/$ABI/core/tests/dringg_core_tests"
[[ -x "$BIN" ]] || { echo "$BIN missing: run scripts/build-core-android.sh --tests $ABI" >&2; exit 1; }

STARTED=0
RUNNER=""
cleanup() {
  [ -n "$RUNNER" ] && rm -f "$RUNNER"
  "$ADB" shell rm -rf "$DEV_DIR" >/dev/null 2>&1 || true
  if [[ $STARTED -eq 1 && $KEEP -eq 0 ]]; then
    echo "stopping the emulator"
    "$ADB" emu kill >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

"$ADB" start-server >/dev/null
if ! "$ADB" get-state >/dev/null 2>&1; then
  [[ -f "${ANDROID_AVD_HOME:-$HOME/.android/avd}/$AVD.ini" ]] || { echo "no device and no AVD $AVD: run scripts/android-toolchain.sh --avd" >&2; exit 1; }
  echo "starting AVD $AVD headless"
  LOGF="$ROOT/build/android/emulator.log"; mkdir -p "$(dirname "$LOGF")"
  nohup "$EMULATOR" -avd "$AVD" -no-window -no-audio -no-boot-anim -no-snapshot-save > "$LOGF" 2>&1 &
  emu_pid=$!
  STARTED=1
  for _ in $(seq 1 90); do
    "$ADB" get-state >/dev/null 2>&1 && break
    kill -0 "$emu_pid" 2>/dev/null || { echo "emulator exited before adb connected (see $LOGF)" >&2; exit 1; }
    sleep 1
  done
  "$ADB" get-state >/dev/null 2>&1 || { echo "emulator did not connect to adb (see $LOGF)" >&2; exit 1; }
  for _ in $(seq 1 180); do
    [[ "$("$ADB" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" == 1 ]] && break
    kill -0 "$emu_pid" 2>/dev/null || { echo "emulator exited while booting (see $LOGF)" >&2; exit 1; }
    sleep 2
  done
  [[ "$("$ADB" shell getprop sys.boot_completed | tr -d '\r')" == 1 ]] || { echo "emulator did not finish booting (see $LOGF)" >&2; exit 1; }
fi
echo "device: $("$ADB" shell getprop ro.product.model | tr -d '\r'), Android $("$ADB" shell getprop ro.build.version.release | tr -d '\r') (API $("$ADB" shell getprop ro.build.version.sdk | tr -d '\r')), ABI $("$ADB" shell getprop ro.product.cpu.abi | tr -d '\r'), page size $("$ADB" shell getconf PAGESIZE | tr -d '\r')"

"$ADB" shell rm -rf "$DEV_DIR"
"$ADB" shell mkdir -p "$DEV_DIR/tmp"
"$ADB" push "$BIN" "$DEV_DIR/" >/dev/null
"$ADB" push "$ROOT/core/tests/sipp" "$DEV_DIR/" >/dev/null
"$ADB" push "$ROOT/core/tests/tls" "$DEV_DIR/" >/dev/null
"$ADB" shell chmod 755 "$DEV_DIR/dringg_core_tests"

# Device-side runner: one process per test case, a 300 s timeout each; prints one line per case and a total.
RUNNER="$(mktemp)"
cat > "$RUNNER" <<'SH'
cd /data/local/tmp/dringg || exit 1
export TMPDIR=/data/local/tmp/dringg/tmp
mode="$1"
./dringg_core_tests --list-test-cases --no-intro=true 2>/dev/null | grep -v '^\[doctest\]' | grep -v '^====' | grep -v '^$' > cases.txt
pass=0; fail=0; total=0
while IFS= read -r name; do
  case "$name" in *live*) [ "$mode" = live ] || continue ;; *) [ "$mode" = offline ] || continue ;; esac
  total=$((total + 1))
  esc=$(printf '%s' "$name" | sed 's/,/\\,/g')
  timeout 300 ./dringg_core_tests "--test-case=$esc" --no-intro=true > case.log 2>&1
  rc=$?
  msg=$(sed -n 's/.*MESSAGE: *//p' case.log | head -1)
  ran=$(sed -n 's/.*test cases: *\([0-9]*\) |.*/\1/p' case.log | head -1)
  if [ $rc -eq 0 ] && [ "$ran" = 1 ]; then
    pass=$((pass + 1)); echo "PASS  $name${msg:+   [$msg]}"
  else
    fail=$((fail + 1)); echo "FAIL  $name (exit $rc, cases run: ${ran:-?})"; sed 's/^/      | /' case.log | tail -40
  fi
done < cases.txt
echo "TOTAL $mode: $total test cases, $pass passed, $fail failed"
[ $fail -eq 0 ]
SH
"$ADB" push "$RUNNER" "$DEV_DIR/run-tests.sh" >/dev/null; rm -f "$RUNNER"

STATUS=0
echo "== offline tests on the device"
"$ADB" shell sh "$DEV_DIR/run-tests.sh" offline || STATUS=1

if [[ $LIVE -eq 1 ]]; then
  ACC="$ROOT/infrastructure/sip-test-server/test-accounts.env"
  if nc -z 127.0.0.1 5060 2>/dev/null && [[ -f "$ACC" ]]; then
    echo "== live tests on the device (server ${DRINGG_IT_ANDROID_SERVER:-10.0.2.2})"
    # The exports travel on adb's stdin into the device shell only.
    ( set -a; . "$ACC"; set +a
      printf 'export DRINGG_IT_SERVER=%q\nexport DRINGG_IT_PASSWORD_1001=%q\nexport DRINGG_IT_PASSWORD_1002=%q\nexport DRINGG_IT_PASSWORD_1003=%q\nsh %s/run-tests.sh live\n' \
        "${DRINGG_IT_ANDROID_SERVER:-10.0.2.2}" "$EXT1001_PASSWORD" "$EXT1002_PASSWORD" "$EXT1003_PASSWORD" "$DEV_DIR" \
      | "$ADB" shell sh -s ) || STATUS=1
  else
    echo "== live tests SKIPPED (test server not reachable on 127.0.0.1:5060 or test-accounts.env missing)"
  fi
fi
exit $STATUS
