# REVIEW-001 — independent review of the core vertical slice (2026-11-13)

Reviewer: independent tier-3 agent (read-only, traced against PJSIP 2.17 sources; nothing executed).
Scope: `core/include/dringg/dringg.h`, `core/src/**` at commit `8a2e23c`.
Status column is maintained by the orchestrator; a finding is closed only when its confirming test passes.

| ID | Sev | Conf. | Finding | Decision | Task | Status |
|---|---|---|---|---|---|---|
| R1 | critical | confirmed | In-dialog REFER is auto-accepted by PJSUA defaults: core dials an attacker-chosen URI invisibly; shared `pj::Call` leads to id corruption and use-after-free | Reject REFER until transfer is implemented (CORE-030 must give the child its own call object) | FIX-001 | open |
| R2 | high | confirmed | INVITE with Replaces is auto-answered; same shared-object UAF | Reject Replaces until attended transfer exists | FIX-001 | open |
| R3 | high | confirmed | TCP/TLS accounts are not bound to their transport; full `sip:` destinations go out over UDP | Bind account to its transport id | FIX-002 | open |
| R4 | medium | confirmed | `?header=` URI parameters in dial strings become SIP headers | Reject `?` in destinations | FIX-001 | open |
| R5 | medium | confirmed | Redaction misses SDES `inline:` keys, SRTP `key=`, nonce/cnonce | Extend redaction | FIX-003 | closed — test fails pre-fix, passes post-fix |
| R6 | medium | confirmed | SDES keys offered over non-TLS signalling | SRTP on a non-TLS account requires explicit `srtp_allow_insecure_signaling`; TLS accounts require secure signalling | FIX-002 | open |
| R7 | medium | confirmed | No async DNS resolver configured: `getaddrinfo` blocks the engine thread | New task CORE-014 (platform DNS servers through the ABI) | CORE-014 | backlog |
| R8 | medium | confirmed | `set_registered(1)` after a pending unregister is lost | Fix | FIX-002 | open |
| R9 | medium | confirmed | Events emitted for an account id that `dg_account_add` never returned | Fix | FIX-002 | open |
| R10 | medium | plausible | `dg_*` called from `on_log` runs re-entrantly or deadlocks | Refuse with `DG_ERR_INVALID_STATE`; document | FIX-003 | closed — test fails pre-fix, passes post-fix |
| R11 | low | confirmed | TLS protocol left at PJSIP default (no 1.3; 1.0/1.1 allowed) | TLS 1.2 + 1.3 only | FIX-002 | open |
| R12 | low | confirmed | PJSIP keeps plaintext password copies in pools, freed without zeroing | Documented limitation; evaluate HA1 credentials in M11 (SEC) | SEC backlog | accepted risk for now |
| R13 | low | plausible | Hold flag tracks the request, not the negotiated result | Derive from media state | FIX-001 | open |
| R14 | low | plausible | Remote DTMF flood grows queues without bound | Rate-limit per call | FIX-001 | open |
| R15 | low | plausible | Media-thread DTMF callback can race call deletion | Do not touch the call object from the media thread | FIX-001 | open |
| R16 | low | confirmed | `struct_size` splitting a pointer field yields a torn pointer | Round down to whole fields | FIX-003 | fixed — test passes on pre-fix code too, so the test does not prove the fix |
| R17 | low | confirmed | `user_agent` / `stun_server` not validated (header injection) | Validate | FIX-003 | closed — test aborts pre-fix, passes post-fix |
| R18 | low | confirmed | Events for a new id can precede the creating call's return | Document in `dringg.h`; bindings must tolerate | FIX-002 | open |
| R19 | low | plausible | Async media-init failure can leave a call in DIALING forever | Sweep orphaned calls | FIX-001 | open |
| R20 | low | plausible | Logging paths can throw into C code under OOM | Make them non-throwing | FIX-003 | fixed — test passes on pre-fix code too, so the test does not prove the fix |
| R21 | low | confirmed | `auth_username` backslash / `username` colon accepted | Reject | FIX-002 | open |
| R22 | medium | confirmed | Test gaps for all of the above | Each fix ships its confirming test | FIX-001..003 | open |

Also noted: `security.md` §2 still describes a per-account TLS opt-out; the header and ADR 0006 (engine-wide
`tls_insecure_skip_verify`) are authoritative — corrected under FIX-002.

Verified correct by the reviewer: exception containment at every `extern "C"` entry point; enum reads via
`memcpy`; the call graveyard/reap scheme in the normal case; exactly-one-ENDED; poll-waker wake-up protocol;
shutdown ordering; no event-thread deadlock; TLS verification default with host-name matching; account field
validation; `dg_call_get_stats` size handling.
