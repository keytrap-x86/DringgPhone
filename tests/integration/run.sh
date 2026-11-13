#!/usr/bin/env bash
# Runs the integration suite serially. See README.md.
set -u
cd "$(dirname "$0")" || exit 2
ROOT="$(cd ../.. && pwd)"
CLI="${DRINGG_CLI:-$ROOT/build/cli/tools/dringg-cli/dringg-cli}"

reachable() {
  python3 - <<'PY'
import socket, sys
try:
    socket.create_connection(("127.0.0.1", 5060), timeout=2).close()
except OSError:
    sys.exit(1)
PY
}

if ! reachable || [ ! -x "$CLI" ] || ! docker exec dringg-sip-test-server true >/dev/null 2>&1; then
  if [ "${DRINGG_IT_REQUIRED:-0}" = "1" ]; then
    echo "FAIL: SIP test server (127.0.0.1:5060 / container dringg-sip-test-server) or CLI ($CLI) unavailable and DRINGG_IT_REQUIRED=1" >&2
    exit 1
  fi
  echo "SKIP: integration suite not run - SIP test server or dringg-cli not available (start infrastructure/sip-test-server/up.sh; set DRINGG_IT_REQUIRED=1 to make this a failure)"
  exit 0
fi
export DRINGG_CLI="$CLI"
exec python3 -W ignore -m unittest discover -s . -p 'test_*.py' -v
