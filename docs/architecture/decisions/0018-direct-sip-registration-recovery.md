# 0018 — Recover a direct SIP registration after a peer withdraws

Date: 2026-11-26. Updated: 2026-11-27. Status: backend deployed; development client artifacts built; provider execution unverified.

The user reproduced this with a direct `centrex.weaccess.pro` account on Android/phone and the new Go/MyGo desktop: disabling one participant left the remaining participant unreachable, and toggling the remaining PC account off/on restored incoming calls. The provider's exact Contact handling has not been observed in a sanitized exchange. Source inspection confirms that our PJSIP path unregisters its own Contacts, rather than calling wildcard unregister-all. SIP normally removes the specified Contact binding; each client refreshes its own binding ([RFC 3261 sections 10.2.2–10.2.4](https://www.rfc-editor.org/rfc/rfc3261.html)).

Previously, a changed realtime master only caused route discovery. A direct-to-direct plan did not send another REGISTER. Moreover, the provider's last registered device can differ from the selected realtime master: disabling a peer can require recovery while the selected master remains unchanged. A global revision or a master-edge-only trigger cannot identify that event reliably.

The authenticated coordination service now maintains a durable, account-scoped `direct_registration_epoch`. Explicit withdrawal of an enabled direct membership increments it once. Disabling/removing an enabled direct account or revoking that installation qualifies. Readiness changes during REGISTER, unchanged heartbeats, lease expiry, unrelated accounts, master preference changes and hosted membership withdrawals do not. The schema 9 addition is a separate table; existing identities, credentials and memberships are preserved. Signed 64-bit saturation never wraps to an earlier token.

Clients opt in with `X-Dringg-Realtime-Direct-Recovery: 1` on sync/master requests. Only negotiated responses add the integer field to Account. Old clients retain their response shape; updated clients accept an older server without the field and perform no automatic recovery. Malformed, negative, fractional, string, null or out-of-range epochs are rejected. The request body cannot supply an epoch, choose another installation or expand account membership.

An updated Go/MyGo or Android client first establishes a baseline, even for a nonzero epoch. A later increase can schedule one recovery for the same saved profile, account group and native lifetime. A currently fresh self-master authority, enabled direct account, matching settings/native identity and successfully reconciled route are required again before dispatch. Hosted/reserved routes and account mutations block it. Busy/live-call deferral retains work; stale identity, disabled/deleted account, foreign ownership or protocol withdrawal cannot revive an old request. Missing/decreasing epochs establish a new baseline.

Recovery uses the existing serial native-command queue and only `setRegistered(true)` on the captured current account. It does not save/re-add/remove an account, change Enabled, invoke global network recovery or send a call re-INVITE. The epoch is consumed before dispatch so synchronous registration events cannot create a loop. HTTP observation/heartbeat processing remains nonblocking; an expired/disconnected authority cannot authorize a queued effect.

Server model/loopback tests, Go fake-service/app-queue tests and Android fake-client/engine tests cover both changed and unchanged master cases, one-shot behavior, legacy compatibility and stale/disabled/hosted/busy/live-call fences. Executed commands/results are recorded in `../../TEST_REPORT.md`. No provider, real device, production credential store or deployed service is used by these tests.

The user authorized the backend deployment and Go/MyGo/Android development builds. The French backend now runs schema9;
the candidate suite (232 passed, one Docker CLI probe skipped; 43.534s), private copy 8→9→8/legacy-open/9 rehearsals and post-cutover integrity, stable-record and runtime
preservation checks passed. Public HTTPS health passed, as did hostname-trusted SIP TLS on internal/Tailscale paths.
The full public verification phase still fails at TCP 5061 from the tested server/Mac paths; a possible shared-LAN
hairpin explanation has not been proven. No network/firewall change or automatic rollback was performed. See the
[deployment checkpoint](../../../infrastructure/hosted-push-gateway/DEPLOYMENT.md#direct-sip-registration-recovery-update-2026-11-27).
The [deployment receipt](../../../build/releases/direct-recovery-gateway-20261127.json) retains the downloaded phase
results and separate GET/TLS evidence; no independent external-WAN SIP readiness result was obtained.

Local Dev packages for Go/MyGo macOS arm64 and Android arm64-v8a/x86_64 are prepared with development signing only;
installation and real WeAccess recovery/calls remain unexecuted. Exact artifacts and limits are in the
[field-test receipt](../../../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json).
Existing Swift/Rust/Tauri clients remain compatible with the legacy payload; this change does not claim that those
clients implement automatic direct-registration recovery.
