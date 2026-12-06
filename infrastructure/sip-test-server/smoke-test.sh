#!/usr/bin/env bash
# Smoke test (host-side sipp against 127.0.0.1): register OK, wrong-password rejected,
# call to 600 answered and torn down. NOTE: does not verify RTP media.
set -uo pipefail
cd "$(dirname "$0")"
set -a; . ./test-accounts.env; set +a
command -v sipp >/dev/null || { echo "sipp not found"; exit 2; }
HOST=127.0.0.1; PORT=5060
FAILED=0
LOG=$(mktemp "${TMPDIR:-/tmp}/sipp-smoke.XXXXXX")
trap 'rm -f "$LOG"' EXIT
run() { # name transport scenario service user pass [extra sipp args...]
  local name=$1 t=$2 scen=$3 svc=$4 user=$5 pass=$6; shift 6
  if sipp $HOST:$PORT -t "$t" -sf "sipp/$scen" -s "$svc" -au "$user" -ap "$pass" \
       -i 127.0.0.1 -mi 127.0.0.1 -mp 16000 -key caller "$user" -m 1 -timeout 15s -timeout_error \
       -nostdin -trace_err -error_file /dev/null "$@" >"$LOG" 2>&1; then
    echo "PASS  $name"
  else
    echo "FAIL  $name"; tail -25 "$LOG"; FAILED=$((FAILED+1))
  fi
}
run "REGISTER 1001 (UDP, digest) -> 200"          u1 register.xml          1001 1001 "$EXT1001_PASSWORD"
run "REGISTER 1001 (TCP, digest) -> 200"          t1 register.xml          1001 1001 "$EXT1001_PASSWORD"
run "REGISTER 1001 wrong password -> 401/403"     u1 register_rejected.xml 1001 1001 "definitely-wrong"
run "INVITE 600 (UDP) answered, BYE clean"        u1 invite.xml            600  1001 "$EXT1001_PASSWORD"
[ "$FAILED" -eq 0 ] && echo "ALL SMOKE TESTS PASSED" || echo "$FAILED SMOKE TEST(S) FAILED"
exit "$FAILED"
