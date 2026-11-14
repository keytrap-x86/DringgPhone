# REVIEW-001 — independent review of the core vertical slice (2026-11-13)

Reviewer: independent tier-3 agent (read-only, traced against PJSIP 2.17 sources; nothing executed).
Scope: `core/include/dringg/dringg.h`, `core/src/**` at commit `8a2e23c`.
Status column is maintained by the orchestrator; a finding is closed only when its confirming test passes.

| ID | Sev | Conf. | Finding | Decision | Task | Status |
|---|---|---|---|---|---|---|
| R1 | critical | confirmed | In-dialog REFER is auto-accepted by PJSUA defaults: core dials an attacker-chosen URI invisibly; shared `pj::Call` leads to id corruption and use-after-free | Reject REFER until transfer is implemented (CORE-030 must give the child its own call object) | FIX-001 | closed — SIPp REFER tests fail with the rejection disabled (orchestrator mutation check), pass with it |
| R2 | high | confirmed | INVITE with Replaces is auto-answered; same shared-object UAF | Reject Replaces until attended transfer exists | FIX-001 | closed — SIPp matching-dialog Replaces test fails with the rejection disabled, passes with it; residual: Replaces against a call already hanging up is handled by the slot sweep, covered only by a unit test |
| R3 | high | confirmed | TCP/TLS accounts are not bound to their transport; full `sip:` destinations go out over UDP | Bind account to its transport id | FIX-002 | closed — socket-level test fails with binding disabled (agent-reported) |
| R4 | medium | confirmed | `?header=` URI parameters in dial strings become SIP headers | Reject `?` in destinations | FIX-001 | closed — validation-table cases (agent-reported fail-before) |
| R5 | medium | confirmed | Redaction misses SDES `inline:` keys, SRTP `key=`, nonce/cnonce | Extend redaction | FIX-003 | closed — test fails pre-fix, passes post-fix |
| R6 | medium | confirmed | SDES keys offered over non-TLS signalling | SRTP on a non-TLS account requires explicit `srtp_allow_insecure_signaling`; TLS accounts require secure signalling | FIX-002 | closed — policy implemented; refusal asserted in unit, CLI and integration tests |
| R7 | medium | confirmed | No async DNS resolver configured: `getaddrinfo` blocks the engine thread | New task CORE-014 (platform DNS servers through the ABI) | CORE-014 | backlog |
| R8 | medium | confirmed | `set_registered(1)` after a pending unregister is lost | Fix | FIX-002 | closed — live test (agent-reported fail-before) |
| R9 | medium | confirmed | Events emitted for an account id that `dg_account_add` never returned | Fix | FIX-002 | closed — unit test (agent-reported fail-before) |
| R10 | medium | plausible | `dg_*` called from `on_log` runs re-entrantly or deadlocks | Refuse with `DG_ERR_INVALID_STATE`; document | FIX-003 | closed — test fails pre-fix, passes post-fix |
| R11 | low | confirmed | TLS protocol left at PJSIP default (no 1.3; 1.0/1.1 allowed) | TLS 1.2 + 1.3 only | FIX-002 | closed — TLS 1.3-only server reachable only with the fix; the TLS 1.1 refusal subcase is a regression guard, not proof |
| R12 | low | confirmed | PJSIP keeps plaintext password copies in pools, freed without zeroing | Documented limitation; evaluate HA1 credentials in M11 (SEC) | SEC backlog | accepted risk for now |
| R13 | low | plausible | Hold flag tracks the request, not the negotiated result | Derive from media state | FIX-001 | closed — SIPp 491/488 hold tests (agent-reported fail-before) |
| R14 | low | plausible | Remote DTMF flood grows queues without bound | Rate-limit per call | FIX-001 | closed — limiter confirmed by mutation (agent-reported); no RTP-level flood test |
| R15 | low | plausible | Media-thread DTMF callback can race call deletion | Do not touch the call object from the media thread | FIX-001 | fixed by construction (media thread touches only atomics); no deterministic test for the race |
| R16 | low | confirmed | `struct_size` splitting a pointer field yields a torn pointer | Round down to whole fields | FIX-003 | fixed — test passes on pre-fix code too, so the test does not prove the fix |
| R17 | low | confirmed | `user_agent` / `stun_server` not validated (header injection) | Validate | FIX-003 | closed — test aborts pre-fix, passes post-fix |
| R18 | low | confirmed | Events for a new id can precede the creating call's return | Document in `dringg.h`; bindings must tolerate | FIX-002 | closed — documented in dringg.h |
| R19 | low | plausible | Async media-init failure can leave a call in DIALING forever | Sweep orphaned calls | FIX-001 | closed — sweep unit test (agent-reported fail-before) |
| R20 | low | plausible | Logging paths can throw into C code under OOM | Make them non-throwing | FIX-003 | fixed — test passes on pre-fix code too, so the test does not prove the fix |
| R21 | low | confirmed | `auth_username` backslash / `username` colon accepted | Reject | FIX-002 | closed — table rows |
| R22 | medium | confirmed | Test gaps for all of the above | Each fix ships its confirming test | FIX-001..003 | closed except where noted in individual rows |

Also noted: `security.md` §2 still describes a per-account TLS opt-out; the header and ADR 0006 (engine-wide
`tls_insecure_skip_verify`) are authoritative — corrected under FIX-002.

Verified correct by the reviewer: exception containment at every `extern "C"` entry point; enum reads via
`memcpy`; the call graveyard/reap scheme in the normal case; exactly-one-ENDED; poll-waker wake-up protocol;
shutdown ordering; no event-thread deadlock; TLS verification default with host-name matching; account field
validation; `dg_call_get_stats` size handling.

## Additional defect found by integration testing

| Finding | Resolution | Residual |
|---|---|---|
| A TLS account with domain `0.0.0.0[:port]` aborted the process (PJSIP assertion in `pj_sockaddr_get_addr`) | Unspecified addresses are rejected by account validation (FIX-002) | A DNS name that resolves to 0.0.0.0 can still reach the PJSIP assertion; needs a transport-level guard (tracked with CORE-014) |

## Later re-check (REVIEW-002, 2026-11-14)

R15, R16 and R20 were re-read by an independent reviewer against the current code and judged sound; see
`REVIEW-002-core-additions.md`. The two SIPp tests that had each failed once under load had test-side causes
(port reservation race, one scenario ordering assumption), fixed under CORE-038.
