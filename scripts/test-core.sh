#!/usr/bin/env bash
# Builds and tests the core for the given presets (default: dev asan tsan).
# Tests that need no server run in parallel; live tests (names containing "live")
# share one SIP account on the test server and run serially, only when
# infrastructure/sip-test-server is reachable (set DRINGG_IT_REQUIRED=1 to fail instead of skip).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; cd "$ROOT"
# CTest splits test names at ';': such a test is silently replaced by an empty run that "passes".
if grep -nE 'TEST_CASE\("[^"]*;' core/tests/*.cpp; then
  echo "error: test names must not contain ';' (ctest would not run them)" >&2; exit 1
fi
PRESETS=("$@"); [ ${#PRESETS[@]} -gt 0 ] || PRESETS=(dev asan tsan)
JOBS="${DRINGG_TEST_JOBS:-8}"
LIVE=0
if nc -z 127.0.0.1 5060 2>/dev/null && [ -f infrastructure/sip-test-server/test-accounts.env ]; then LIVE=1; fi
if [ "$LIVE" = 0 ] && [ "${DRINGG_IT_REQUIRED:-0}" = 1 ]; then echo "test server not reachable" >&2; exit 1; fi
for p in "${PRESETS[@]}"; do
  cmake --preset "$p" >/dev/null
  build_log="$(mktemp)"
  if cmake --build --preset "$p" >"$build_log" 2>&1; then
    grep -E "warning:|error" "$build_log" || true
    rm -f "$build_log"
  else
    cat "$build_log" >&2
    rm -f "$build_log"
    exit 1
  fi
  echo "== $p: offline tests (-j$JOBS)"
  env -u DRINGG_IT_SERVER ctest --preset "$p" -j"$JOBS" -E "live" | tail -3
  if [ "$LIVE" = 1 ]; then
    echo "== $p: live tests (serial)"
    ( set -a; . infrastructure/sip-test-server/test-accounts.env; set +a
      export DRINGG_IT_SERVER=127.0.0.1 DRINGG_IT_PASSWORD_1001="$EXT1001_PASSWORD" \
             DRINGG_IT_PASSWORD_1002="$EXT1002_PASSWORD" DRINGG_IT_PASSWORD_1003="$EXT1003_PASSWORD"
      ctest --preset "$p" -j1 -R "live" | tail -3 )
  else
    echo "== $p: live tests SKIPPED (test server not reachable)"
  fi
done
