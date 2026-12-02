# Integration tests (IT-001..004)

End-to-end tests that drive the real softphone core through `dringg-cli` (JSON-lines
protocol, see `tools/dringg-cli/README.md`) against the real Asterisk test server
(`infrastructure/sip-test-server`). No mocks. Python 3 standard library only (`unittest`).

## Run
    infrastructure/sip-test-server/up.sh        # once: start the container
    cmake --build build/cli --target dringg-cli # if the CLI is missing
    tests/integration/run.sh                    # whole suite, serial, ~50 s
    cd tests/integration && python3 -m unittest test_calls -v   # one module

Environment:
- `DRINGG_IT_REQUIRED=1` : an unreachable server / missing CLI is a FAILURE (CI).
  Otherwise `run.sh` prints SKIP and exits 0.
- `DRINGG_CLI` : path to dringg-cli (default `build/cli/tools/dringg-cli/dringg-cli`).
- `DRINGG_IT_CONTAINER` : Asterisk container name (default `dringg-sip-test-server`).

## Layout
- `harness.py`  : `Cli` process driver (`wait_for_event` blocks on a condition variable, no
  sleeps; stdout/stderr are attached to assertion failures; processes are always
  terminated), `asterisk()` helper = `docker exec ... asterisk -rx`, `ItCase` base class.
- `test_registration.py` (IT-001), `test_calls.py` (IT-002), `test_tls_srtp.py` (IT-003),
  `test_hold_mute_dtmf.py` (IT-004).
- `test_attended_handoff.py`: hold, consultation call through a non-answering service extension
  (650-652), attended transfer (REFER/Replaces) and failure paths; uses 1001, 1002, 1004 and 1003. Needs
  `dringg-cli` with the `attended` command.
- `test_park_pickup.py`: parking by blind transfer (700, chosen space 87XX, short lot 875X), retrieve,
  timeout call-back, directed (`**1001`) and group (`*8`) pickup; uses 1001-1003 and 1005.
- `test_presence_states.py`: 1003 watches 1001 (`presence`, hint `PJSIP/1001`) while 1002 calls it; asserts the
  `presence_state` sequence available -> ringing -> in_call -> available (answer, hang-up) and
  available -> ringing -> available (caller cancels), with the Asterisk notes as `reason`.

## Media direction on Docker Desktop (macOS)
A host client advertises its LAN address in SDP; Asterisk's first RTP reaches it from the Docker VM address,
PJSIP logs "Remote RTP address switched to 192.168.64.2:100xx" and that client's audio is lost for the call.
No unprivileged fix exists (the container must not get extra capabilities or a changed route; `dringg-cli`
cannot advertise 127.0.0.1). The media assertions of `test_attended_handoff.py` and `test_park_pickup.py`
(RTP counters, DTMF crossing, hold music) use `harness.media_check`: strict everywhere, and excused only when
that log line is present; the test then prints `[MEDIA NOT VERIFIED]` and all signaling assertions still run.
`DRINGG_IT_MEDIA_REQUIRED=1` turns "not verified" into a failure. Older modules are unchanged and strict.

## Notes
- Uses accounts 1002 and 1003 (the handoff and park tests also 1001, 1004 and 1005). Passwords come from
  `infrastructure/sip-test-server/test-accounts.env` and reach the CLI via env vars
  (`IT_PW_*`); they are never printed.
- TLS tests trust `infrastructure/sip-test-server/certs/ca.crt` (created by `up.sh`);
  negative tests generate a throwaway CA with `openssl` at run time.
- Tests are serial; each unregisters and quits its CLI on cleanup.
- Tests enabling Asterisk RTP debugging (DTMF check) switch it off again afterwards.
