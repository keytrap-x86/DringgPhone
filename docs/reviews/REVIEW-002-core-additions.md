# REVIEW-002 — independent review of core code added since REVIEW-001 (2026-11-14)

Reviewer: independent tier-3 agent, read-only; traced against PJSIP 2.17 sources; nothing compiled or executed.
Scope: everything in `core/` changed between `8a2e23c` and `8013299` (transfer, audio focus, network recovery,
TLS trust, DNS, persistence, audio devices, ABI additions). No critical or high findings.
Status is maintained by the orchestrator; a finding is closed only when its confirming test passes.

| ID | Sev | Conf. | Finding | Decision | Task | Status |
|---|---|---|---|---|---|---|
| S1 | medium | confirmed | A 401/407 challenge to our REFER is reported as final FAILED and the subscription dropped, while PJSIP re-sends the REFER with credentials: the peer may complete a transfer the app was told failed (and a retry double-transfers) | Ignore 401/407 while PJSIP retries; fail only when authentication finally fails | FIX-004 | closed — tests pass under dev/asan/tsan on merged main (2026-11-14); fail-before evidence is the fixing agent's |
| S2 | medium | confirmed | After a failed transfer and a retry, a stale NOTIFY of the first REFER is matched to the new subscription, reported as its outcome (can hang up our leg) and blocks the real NOTIFYs | Match NOTIFY event id to the REFER CSeq; ignore others | FIX-004 | closed — tests pass under dev/asan/tsan on merged main (2026-11-14); fail-before evidence is the fixing agent's |
| S3 | low | confirmed | Repeated 1xx NOTIFYs produce unbounded PROGRESS events and log lines | Report PROGRESS only on change; bound it | FIX-004 | closed — tests pass under dev/asan/tsan on merged main (2026-11-14); fail-before evidence is the fixing agent's |
| S4 | low | plausible | The post-network-change media guard ends calls whose peer legitimately sends no RTP (silence suppression) | Count RTCP as liveness | FIX-005 | closed — RTCP counts as liveness; test fails with the check disabled (agent) |
| S5 | low | plausible | Recovery re-INVITE is not retried when another re-INVITE is pending, yet the call is put under the media guard | Bounded retry before arming the guard | FIX-005 | closed — bounded retry of the recovery re-INVITE; test fails without it (agent) |
| S6 | low | confirmed | A caller built against the pre-trust-mode header that passed `tls_ca_file` as its only trust source now also trusts all OS roots | When `struct_size` does not cover `tls_trust_mode` and a CA file is given, default to FILE_ONLY (no such binary has been released; fixed anyway) | FIX-005 | closed — old struct size + CA file means FILE_ONLY; anchor-count test |
| S7 | low | plausible | macOS trust settings scoped to another application are treated as unconditional anchors | Treat application-scoped grants as constrained (not added) | FIX-005 | closed — application- or error-scoped grants are not anchors; synthetic-settings unit test |
| S8 | low | confirmed | The append-only ABI rule does not stop a future field landing in tail padding (`dg_event` has 4 bytes after `transfer_state`); latent | Add reserved fields, state the rule, static_assert per struct version | FIX-005 | closed — no struct has tail padding today, so no header change; compile-time layout table and rule added |
| S9 | low | plausible | Call-history insert runs synchronously in a PJSIP callback with a 5 s busy timeout: a database locked by another process stalls the engine thread | Short timeout and deferred insert; exclusive open considered | FIX-005 | closed — history writes moved out of PJSIP callbacks, non-blocking with a bounded queue; a second engine on the same database fails fast (not enforced on Windows) |
| S10 | low | plausible | Transfer housekeeping (`tick`, subscription termination, hang-ups) can run inside PJSUA's incoming-call callback, against its own contract | Run only the graveyard part there | FIX-005 | closed — only graveyard collection runs inside the incoming-call callback |
| S11 | medium | confirmed | Test gaps for the above, plus: engine destroy / account removal with a live transfer subscription, network change during a transfer, deterministic DTMF-vs-retire race, database locked by another process | Each fix ships its confirming test; remaining gaps listed in FIX-005 | FIX-004/005 | closed for the listed cases except: deterministic DTMF-vs-retire race, audio refresh on a real device during a call |

## Re-check of REVIEW-001 items whose tests did not prove the fix

| Item | Verdict by reading the current code |
|---|---|
| R15 media-thread DTMF race | Sound: the media-thread path touches only a static table of atomics and posts a task. |
| R16 whole-field struct reads | Sound for every current reader and every copy-out function. The existing test still does not discriminate; S8 is the related latent hazard. |
| R20 non-throwing logging | Sound for the logging functions themselves. Residual: log messages are built with string concatenation at call sites inside `noexcept` functions and catch handlers, so an out-of-memory there still terminates the process. |

## Notes with a decision

| Note | Decision |
|---|---|
| PJSIP is built without `NDEBUG`, so `pj_assert` is live: any assertion a remote peer can reach aborts the process | New backlog task BUILD-002: decide and test the release build configuration of PJSIP (assertions off vs on) before any release |
| A transferee that sends BYE right after 202 yields FAILED although the transfer probably proceeds | Report truthfully as "outcome unknown" rather than FAILED — folded into FIX-004 |
| `/etc/hosts` entries beyond 1024 names fall through to DNS; hosts TTL constant is ineffective | Documented; low priority |
| `db_path` doc says a foreign database is never modified, but its permissions may be tightened to 0600 | Correct the doc (FIX-005) |

Verified correct by the reviewer: REFER rejection codes and callback ordering; no callbacks into dropped
transfer records; subscriptions terminated before `libDestroy`; FAILED before ENDED and nothing after ENDED;
sipfrag parser bounds; Refer-To construction; incoming REFER/Replaces still declined; exactly-one ENDED with the
end-reason override; registration retry (no double retry with PJSIP, no retry on 401/407/403, timers cancelled);
transport-state guard placement; restoration of PJSIP process globals; TLS trust loading (zero anchors fails,
Deny honoured, constrained grants not applied, TLS 1.2/1.3 only); DNS input validation and resolver cache
handling; storage (bound parameters only, defensive mode, foreign/newer/corrupt files refused before any write,
0600 including WAL files, no secret columns, sanitised remote text); audio copy-out bounds.

## Process defect found while fixing (2026-11-14)

Seven test cases whose names contained `;` were never executed by CTest (it splits names at `;` and ran an
empty filter that reported success). They included the S1 and S3 confirming tests. All were renamed, and
`scripts/test-core.sh` now fails if a test name contains `;`. First real execution: all pass.

All rows above were verified on merged main on 2026-11-14: macOS arm64 dev/ASan/TSan 225 offline + 27 live each, integration 33/33, Linux aarch64 dev and ASan+LSan 251/251. Fail-before evidence is the fixing agents' unless stated.
