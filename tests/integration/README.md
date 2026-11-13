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

## Notes
- Uses accounts 1002 and 1003 only. Passwords come from
  `infrastructure/sip-test-server/test-accounts.env` and reach the CLI via env vars
  (`IT_PW_*`); they are never printed.
- TLS tests trust `infrastructure/sip-test-server/certs/ca.crt` (created by `up.sh`);
  negative tests generate a throwaway CA with `openssl` at run time.
- Tests are serial; each unregisters and quits its CLI on cleanup.
- Tests enabling Asterisk RTP debugging (DTMF check) switch it off again afterwards.
