# Hosted push gateway beta source

This is the source for the separate DringgPhone-hosted SIP push gateway at `phone.dringg.com`. It keeps the
single-phone APNs trial in `../push-gateway` intact. The French server now runs the schema9 negotiated direct-registration
recovery update (2026-11-27), with the 233-test candidate suite and copy migration/rollback rehearsals successful. Schema5–8 and
earlier SIP/FCM checkpoints remain historical. Public HTTPS health and internal/Tailscale hostname-trusted SIP TLS
passed; public SIP 5061 was refused from the tested server/Mac paths, with hairpin behavior still unproven. Executed
host/Firebase evidence and exact limits are in [DEPLOYMENT.md](DEPLOYMENT.md). Real WeAccess recovery, calls/media/wake
and reboot after this update remain unverified.
The [deployment receipt](../../build/releases/direct-recovery-gateway-20261127.json) records the downloaded phase evidence,
232 candidate tests passed/one Docker CLI probe skipped, and the failed public SIP 5061 check.

The gateway holds each explicitly consented saved account’s upstream SIP credentials, registers to their provider, and sends an FCM call
wake-up to their Android installations. The phone registers to the gateway using separate, generated SIP credentials.
The SIP INVITE remains authoritative for ringing and answering. A push is an expiring announcement, never an instruction
to answer a call or enable the microphone.

## Source responsibilities

| File | Responsibility |
|---|---|
| `server.py` | Loopback-only HTTP API; authenticated ownership checks; strict JSON, bounded bodies/concurrency, rate limits and request deadlines |
| `registry.py` | Hashed installation bearers, tenant ownership, encrypted accounts/device credentials/FCM tokens, desired availability, safe status, call leases and revisions; legacy operator invitation redemption |
| `enrollment.py` | P256 installation-key proof, origin-bound expiring challenges, private-bearer hash binding, retry/revocation rules and persistent bounded public-enrollment budgets |
| `crypto.py` | AES-256-GCM with tenant, record, purpose and revision as associated data; private binary key-file handling |
| `validation.py` | Typed provider configuration, bounded DNS work, validation of every IPv4/IPv6 result, public-only destinations and approved SIP ports |
| `renderer.py` | Generated opaque Asterisk identities and tenant routes; atomic private tmpfs generations; serialized reload callback and rollback |
| `config_worker.py` | Reconciles desired generations and actual revision-specific Asterisk registration results through fixed, bounded local commands |
| `push_sender.py` | Server-only OAuth RS256 authorization and bounded FCM HTTP v1 sends; short-lived high-priority call data; no secret logging |
| `call_worker.py` | Private AGI controller: fanout, bounded wake wait, TLS contact checks, parallel dialing of generated device endpoints, cancellation and call-token header |
| `admin.py` | Offline key creation, invitation creation into a private file and manual configuration rendering |

Python 3.13 is the tested interpreter. Install the pinned requirements into an isolated virtual environment. The
service uses Python's standard HTTP and SQLite modules plus `cryptography`; no web framework or public Asterisk control
API is introduced. Install `call_worker.py` as executable at `/opt/dringg/hosted/call_worker.py` with its sibling modules
and the selected Python interpreter on its shebang PATH.

## Authentication and ownership

Normal Android setup starts from an existing saved SIP account and its explicit provider-credential consent. The
app automatically enrolls its installation using a non-exportable Keystore P256 key; no extra person account,
email, password or invitation input is required. It persists a random private `dpi_` bearer before the first network
request. Begin receives a DER-SPKI public key, client nonce and SHA256 bearer hash; complete verifies an origin-bound
SHA256/ECDSA ASN.1-DER signature and returns only installation/tenant IDs. No SIP settings or provider password enter
the public bootstrap. Account/token routes continue to require the installation bearer and tenant ownership.

Default persistent limits are 120-second challenges (two live per peer, 128 total), five begins per peer/10 minutes,
60 globally/minute, 20 completes per peer/10 minutes and 240 globally/minute. There is no per-peer or global daily
device-enrollment quota. Registry resource caps remain 50 tenants and three accounts/installations per tenant;
independent automatic installations each own a tenant. Account association still supports eight installations per
SIP credential group and three saved accounts per installation, bounding observations to 24 peer devices. Proofs have
five attempts and exact successful-proof retries last 300 seconds. Key possession is not
app attestation, a verified person identity, SIP-provider ownership or account recovery; the beta retains one
shared Asterisk trust boundary and requires operational abuse/resource limits.

Legacy daily creation counters are ignored and need no reset. Existing identities are preserved; obsolete daily
configuration no longer controls enrollment. HTTP429 keeps the fixed `rate_limited` JSON code and adds a positive
integer `Retry-After` in seconds: persistent begin/complete buckets reset at their aligned ten-minute boundary,
and a pending-challenge-slot limit at the earliest pending expiry. Request-rate buckets report their next available
sliding-window slot. Clients retain the same private identity and wait until that deadline, reusing an unexpired
pending proof; after its 120-second challenge expires, they obtain a fresh challenge with the same key and bearer.

Same-key/same-bearer-hash retries recover the same installation. An active key with a different hash conflicts;
revoked bearers cannot re-enroll. Confirmed installation deletion cascades its key mapping, permitting a fresh bearer
with the same non-exportable key. Legacy offline administrator invitations remain random, expiring and single-use,
and may explicitly pair another installation into a tenant for controlled internal use.

The earlier Android beta used **one installation per tenant**. Schema7 source associates independently enrolled devices
by exact saved SIP credential proof, per account, without code association or tenant-wide sharing. It deduplicates a
matching hosted provider registration and supplies a separate generated gateway route only to authorized members.
The prior schema6 deployment checkpoint remains historical; schema7 execution/deployment evidence is recorded separately.

IDs are opaque strings: `ten_<32 hex>`, `ins_<32 hex>`, `acc_<32 hex>` and generated SIP device usernames
`dgp_<32 hex>`. They are not UUIDs. The optional `client_account_id` is the original app account UUID and is unique
within an installation's local aliases. Bearers use `dpi_<43 base64url characters>`; legacy administrative invitations
use `dgi_<43 base64url characters>`.

Every public account and call operation authenticates the installation and checks its account membership in the
database. The client cannot select another installation when registering an FCM token. A token is unique to one active
installation. Revoking one installation removes its bearer, memberships, token and SIP device records. A surviving
authorized gateway member retains its provider and generated credentials; encrypted ownership is rehomed before an
empty original tenant is deleted. A provider with no gateway devices is removed, while direct presence members remain. Generated
configuration is removed on the next reconciliation; upstream unregister completion must still be verified against
the running Asterisk instance.

Revocation retains only the SHA-256 bearer hash as a retry tombstone for up to 30 days (hard cap 16,384 records;
oldest records are evicted if that cap is reached). Repeating only `DELETE /v1/installation` with that bearer returns
204, allowing recovery after a lost response or local secure-storage cleanup failure. It grants no account, token or
call access; all other authenticated routes reject revoked bearers. `Registry.maintenance()` deletes expired retry
records and expired call metadata and should be scheduled by the trusted worker.

## HTTP contract, version 1

Remote access requires HTTPS through a trusted reverse proxy. The Python listener refuses non-loopback bind addresses.
The host mapping is `127.0.0.1:8091` behind the existing TLS proxy; container-internal port 8080 may be used.
Responses use `Cache-Control: no-store`. Errors are fixed JSON codes, such as `{"error":"unauthorized"}`; raw request
values, database failures, provider credentials and cryptographic details are never returned in errors or logs.

All authenticated requests use `Authorization: Bearer <installation bearer>`. POST and PATCH require an object JSON
body with `Content-Type: application/json`. Unknown/duplicate fields, non-finite JSON numbers, invalid UTF-8, transfer
encoding and bodies above 16 KiB are rejected. Request processing has a 10-second total socket deadline, a five-second
socket timeout and at most 12 handlers; the proxy must additionally enforce header/body/time limits. The API ignores
forwarded IP headers unless `DG_GATEWAY_TRUST_PROXY=1`. When enabled, the proxy must overwrite `X-Real-IP` with the
actual client address rather than preserving an inbound user-supplied value.

| Method and path | Request | Success |
|---|---|---|
| `POST /v1/enrollment/begin` | `public_key` (base64url DER-SPKI), `client_nonce` (32 bytes/base64url), `bearer_hash` (SHA256 hex), optional `installation_name` | 201: `challenge_id`, `nonce`, `expires_at`; body limit 2KiB |
| `POST /v1/enrollment/complete` | `challenge_id`, base64url ASN.1-DER `signature` | 201: `installation_id`, `tenant_id`; never a bearer |
| `POST /v1/enroll` | `{"invite":"…","installation_name":"Android"}`, optional private `installation_bearer` | 201: `installation_id`, `tenant_id`, `bearer`; exact private-bearer retry recovers the same device |
| `GET /v1/accounts` | None | 200: `{"accounts":[…]}`; existing tenant accounts with this installation's generated SIP credentials |
| `POST /v1/presence/accounts` | Saved native account UUID, label and credential proof list | Account-scoped automatic memberships; no provider upload |
| `POST /v1/presence/route` | `account_id` | Own generated route for an existing enabled hosted provider |
| `POST /v1/realtime/sync` | Device heartbeat and bounded long-poll object below | 200: credential-free master/device snapshot |
| `POST /v1/accounts` | Account creation object below | 201 on creation; 200 for an identical idempotent retry |
| `GET /v1/accounts/{id}` | None | 200: sensitive account object |
| `GET /v1/accounts/{id}/status` | None | 200: credential-free status below |
| `PATCH /v1/accounts/{id}` | Complete `provider` replacement, optional `label`, **or only** `desired_enabled:boolean` | 200: sensitive account object for provider replacement; safe status for availability |
| `DELETE /v1/accounts/{id}` | None | 204; owner deletion detaches devices on that hosted account |
| `POST /v1/push/token` | `{"token":"case-preserved FCM registration token"}` | 204; replaces only this installation's token |
| `DELETE /v1/push/token` | None | 204; removes only this installation's token |
| `GET /v1/calls/{uuid}` | None | 200: owned call announcement lease, or 404 |
| `DELETE /v1/installation` | None | 204; revokes this installation |

Account creation example, using placeholders only:

```json
{
  "client_account_id": "3aa3fb4a-e69f-46f4-97df-0848ac24ec14",
  "label": "Office",
  "provider": {
    "host": "sip.example.com",
    "port": 5061,
    "transport": "tls",
    "username": "alice",
    "password": "<entered by the user; never logged>",
    "auth_username": "alice",
    "domain": "sip.example.com",
    "srtp": "mandatory",
    "registration_expiry": 300
  }
}
```

Required provider fields are `host`, `username`, `password`. Defaults are UDP/5060 (5061 when TLS is chosen),
`auth_username=username`, `domain=host`, SRTP `no` and expiry 300 seconds. SRTP choices are `no`, `optional`, `mandatory`;
SRTP requires TLS. Optional `outbound_proxy` is an object with `host`, optional `port`, optional `transport`; a TLS
account requires a TLS proxy. Only ports 5060 and 5061 are enabled by default. Extra ports require an explicit operator
policy and matching egress rules. Usernames support a bounded SIP user subset; unsupported values fail validation.
Leading or trailing ASCII spaces in provider passwords are rejected because Asterisk trims configuration values;
credentials are never silently altered. Internal spaces, quotes, semicolons and literal backslashes are preserved.

An account response includes `id`, nullable `client_account_id`, `revision`, `label`, sanitized provider metadata
without its password, `status`, and `gateway` with `host`, `port`, `transport:"tls"`, `srtp:"mandatory"`, opaque
`username` and generated `password`. Treat the complete response as sensitive; store credentials in the device's
protected secret storage. `pending` means provisioning/registration is not yet proven. Only actual matching Asterisk
registration evidence may set `registered`; `failed` represents an observed refusal and `disabled` represents acknowledged gateway shutdown. A configuration reload alone
never means registered.

Creating an account first provisions only its phone credentials/endpoints and routing objects. It does **not** start
an upstream provider registration. The trusted configuration worker must observe an authenticated TLS contact for
an authorized device and activate the exact account revision; the registry independently checks that endpoint's
account ownership and requires that installation's registered FCM token. A different device/tenant's token cannot
satisfy the gate. Token presence alone does not prove Google delivery. Only a subsequent generation includes the upstream REGISTER object. This avoids replacing the
phone's original provider registration while its local switch is deferred by an existing call. Editing provider
configuration resets activation. Once activated, the gateway remains registered while the phone sleeps; temporary
contact loss does not disable push delivery.

If a POST response is lost, repeat it with the same `client_account_id` and equivalent provider configuration. It
returns the same remote account and installation credentials, without creating another registration. A changed
provider configuration for that key returns 409 `idempotency_conflict`; use explicit PATCH. DNS address changes do
not count as a changed provider identity. A label change on a retry does not overwrite the existing label. Decrypted
configuration is compared internally; no plaintext password fingerprint is stored.

Account POST, PATCH, GET and list responses with gateway credentials wait for the native configuration
acknowledgement. The worker acknowledges only after reload and one fixed endpoint query verifies the generated
phone/trunk endpoint set. The supervisor resets old readiness before boot and acknowledges its exact initial
snapshot before starting HTTP. A first phone REGISTER therefore cannot race ahead of endpoint provisioning.
The API waits at most 3.5 seconds, with a 4.5-second total operation budget including provider DNS. If native
configuration is still unavailable it returns HTTP 503 `configuration_pending` without credentials; the committed
account remains stored. Retry with the same stable `client_account_id` to recover it without duplication. The
Android client always sends its original profile UUID. After waiting, the API atomically rechecks owner scope,
credentials and generation, so concurrent revocation or provider changes cannot return an old response.

## Availability and credential-free observations

### Automatic account association and master routing (schema7 source)

Every active hosted client sends `POST /v1/realtime/sync` with its installation bearer and:

```json
{"kind":"desktop","name":"Office PC","ready_accounts":["acc_00000000000000000000000000000000"],"enabled_accounts":["acc_00000000000000000000000000000000"],"after_revision":42,"wait_seconds":4}
```

`kind` is `desktop` or `mobile`; `name` is nonempty, control-free and at most 80 UTF-8 bytes. Only this installation's claimed
account IDs are accepted, without duplicates. `ready_accounts` must contain only accounts that the device's native
SIP engine has registered using the current effective direct or generated gateway route. An empty array withdraws readiness. A
request may also provide `enabled_accounts`, the durable local intent for this installation, independently of current
SIP registration. Ready accounts must be a subset. An explicit empty enabled array excludes this device even if its
push token remains stored; an enabled mobile with no ready accounts remains the sleeping-phone fallback. Omitting
the field preserves all-owned-account eligibility for legacy clients. Per-device intent survives lease expiry and
restart, cascades on device/account deletion, and does not change another device's or the upstream account's On/Off.
The first request can omit `after_revision`; subsequent requests use the last received nonnegative integer revision and
`wait_seconds:4`. The maximum wait is four seconds, inside existing socket/operation deadlines. This is authenticated
HTTP long polling: changes wake observations within the 100ms database polling interval, without a separate public
WebSocket server. Clients must reconnect with bounded backoff and clear stale master displays after transport failure.

The exact response is `revision`, `lease_seconds:3`, `accounts:[{account_id,label,master}]` and
`devices:[{installation_id,name,kind,online}]`. A master is `null` or `{installation_id,name,kind}`. These views contain no
provider credentials, generated SIP password, bearer or push token. Revision is persisted and monotonic across process
opens and service restarts. Only HTTP-service startup explicitly invalidates previous live leases; opening an AGI or
configuration-worker registry does not disconnect devices. Presence is separate from SIP contact availability and
from provider registration evidence.

Clients send `X-Dringg-Realtime-Lease: 3` on sync and master-selection requests and renew presence about once per
second. Every authoritative server lease is three seconds. For deployed clients that strictly require the old
response, an omitted header retains the historical wire value `lease_seconds:15` solely for parser compatibility;
it does not grant fifteen seconds of server eligibility. The response header always states the actual
`X-Dringg-Realtime-Lease: 3`. Accepted `wait_seconds` values remain 0–4, but the server caps an actual hold at one
second so a healthy held request cannot expire its own lease. New clients must bound local master authority to
three seconds even when reading the legacy wire response.

Fast syncs also send `X-Dringg-Realtime-Gateway-Ready`, a comma-separated subset of `ready_accounts` (at most three
account IDs) whose accepted generated gateway route has actually completed native REGISTER. Missing/empty means no
gateway registrations. Within the heartbeat transaction, direct readiness is accepted only without that account in
the header, and gateway readiness only with it. This prevents an independent cached direct heartbeat from restoring
readiness after route allocation clears it but before configuration acknowledgement and gateway REGISTER. Enabled
intent remains unchanged; repeated direct 404 route probes do not withdraw readiness. Invalid, duplicate, non-ready
or unowned header IDs return HTTP400 `invalid_gateway_ready`. Clients without the fast lease opt-in retain the legacy
sequential readiness contract.

### Call handoff between devices of one account

Devices that share a presence account can pass a call parked at the SIP provider to each other. No SIP goes through the
gateway: it is only the device channel and the arbiter of "first to accept wins". All endpoints are `POST`, need the
installation bearer, strict JSON bodies (unknown keys are 400) and membership of `account_id` (404 for non-members, and
404 for a handoff id the caller is neither source nor target of). Handoff changes never touch the global sync `revision`.
A device that sends `X-Dringg-Realtime-Handoff: 1` on `/v1/realtime/sync` gets one extra field, `"handoff_revision"`: a
per-installation non-negative integer, persisted (never decreases across restarts), that increases whenever that
installation's `/v1/handoff/list` would change in any field except `expires_in` (created, state change, `claimed_by`,
expiry, void, leaving the listing window, or a membership/name change visible in the list). Other installations' activity
never moves it. It is computed at response time after deadlines were applied, also at the end of a held poll; a held sync
does not wake early for handoff changes. Without the header the sync response is byte-identical to before; any other header
value is 400 `invalid_handoff_header`. Clients fetch `/v1/handoff/list` when the value changes.
Rate limits: all `/v1/handoff/*` requests (including unknown paths) count only in their own 60/min per-installation bucket, never
in the 120/min bucket of `/v1/realtime/sync`; offer is additionally limited to 10/min and claim/complete/release/decline/cancel
to 30/min. Every 429 carries `Retry-After` (seconds, at least 1).

| Endpoint | Body | Success / errors |
|---|---|---|
| `/v1/handoff/peers` | `account_id` | 200 `{devices:[{installation_id,name,kind,online}]}`: the other members of exactly this account (caller excluded), `online` as in the sync snapshot; 404 non-member |
| `/v1/handoff/offer` | `account_id`, `targets` (1-7 distinct other members' installation ids), `slot` (1-32 of `0-9*#+`), `caller_name` (0-128 chars), `caller_number` (0-64 chars); characters of Unicode categories Cc, Cf, Zl and Zp are refused | 201 `{handoff_id,expires_in:20}`; 400 invalid/unknown target; 409 `handoff_active` (one live offered/claimed handoff per account and source) |
| `/v1/handoff/list` | `{}` | 200 `{handoffs:[{handoff_id,account_id,role,state,from,caller_name,caller_number,claimed_by,expires_in}]}`; never the slot; `from`/`claimed_by` are `{installation_id,name,kind}` |
| `/v1/handoff/claim` | `handoff_id` | target only (403 otherwise); 200 `{slot}` to exactly one winning target, who may repeat the call (same slot, deadline not extended) while `claimed` and before its deadline; every other call 409 `handoff_unavailable` |
| `/v1/handoff/complete`, `/release` | `handoff_id` | claimer only (403), state `claimed` (409); 200 `{state:"completed"}` / `{state:"failed"}` |
| `/v1/handoff/decline` | `handoff_id` | target only; 200 `{state}`; idempotent per target; 409 once no longer `offered`; the last decline makes it `declined` |
| `/v1/handoff/cancel` | `handoff_id` | source only; 200 `{state:"cancelled"}` while `offered`, 409 once `claimed` or finished |

States: `offered` (20 s) -> `claimed` (12 s claim deadline) -> `completed` or `failed`; `offered` -> `declined`, `cancelled`
or `expired`. Offers with no remaining target in the account (revoked or left) become `declined`. Finished handoffs stay
listed for 10 s (`expires_in` is then the time until removal). Constants: offer 20 s, claim deadline 12 s, listing window 10 s. The service also runs a 2 s housekeeping thread that calls `maintenance()` (purge and WAL truncate without traffic). Deadlines are applied lazily on every handoff request, every
sync poll (the held-poll loop re-evaluates each 100 ms; a held poll lasts at most 1 s) and `maintenance()`. The slot is erased when a handoff finishes; caller name/number and ids are deleted when it
leaves the listing, and SQLite `secure_delete` is on. Request bodies are never logged. Revoking an installation deletes
its handoffs. Device names in handoff responses have Cc/Cf/Zl/Zp characters removed; if nothing is left the default is `Desktop` for a desktop and `Android` otherwise. A claimer that left the account is shown as `claimed_by:null` and the claim expires to `failed`.

Upgrade and rollback of the handoff tables: they are created on open (`IF NOT EXISTS`, `user_version` stays 9), covered by
`tests/test_handoff_upgrade.py`. Rollback check (manual, last run 2026-12-01 with the committed code at 563d0c1): the previous
code opens and syncs a database the new code has already upgraded; it ignores the extra tables.

### Direct registration recovery token (schema9, deployed 2026-11-27)

Clients can negotiate `X-Dringg-Realtime-Direct-Recovery: 1` on sync and master-selection requests. Only negotiated
responses add `direct_registration_epoch` to each account, initially integer zero. Requests without the header retain
the existing exact response shape, including accounts with only `account_id`, `label` and `master`. Unsupported or
repeated capability headers return HTTP400 `invalid_direct_recovery`; the request body cannot supply an epoch.

An authenticated installation explicitly withdrawing an enabled **direct** account increments only that account's
durable epoch, even if the elected master stays unchanged. Removing the enabled direct membership or revoking its
installation also counts once. An identical repeated withdrawal, a ready-only drop during REGISTER, lease expiry,
renewal, master preference, or hosted gateway-member withdrawal never increments it. The schema9 addition is a separate
account-keyed table; upgrading existing databases starts tokens at zero and preserves memberships and credentials.
Tokens saturate at SQLite's signed 64-bit maximum; exhaustion cannot wrap or reset a token, but cannot signal further
withdrawals after that bound.

The signal lets an eligible remaining direct client request a bounded, deduplicated native REGISTER after revalidating
its own account and route. It does not command the SIP engine or gateway, prove the provider's Contact behavior, or
change another installation's enabled flag. Local temporary-database and loopback HTTP tests cover the signal and
legacy compatibility. The French schema9 deployment passed the 233-test candidate suite, copy migration/downgrade/legacy-open
rehearsals and post-cutover data/runtime checks; [DEPLOYMENT.md](DEPLOYMENT.md) records the public SIP 5061 limit.
No real-provider recovery test is implied.

Election runs per enabled account. A desktop with an unexpired 3-second lease and that account in `ready_accounts`
outranks every phone. Live ready phones follow; otherwise one enrolled mobile with a push token is the sleeping-phone
fallback. Stable installation IDs resolve ties in the same class, so heartbeats do not move the master. Legacy devices
that have never synced are treated as mobile. A desktop needs no FCM token: the worker can activate its account only
after independently observing its authenticated TLS contact, validating account/revision ownership, and checking its
live readiness lease. Expired desktop leases can never satisfy that gate.

Mobile operating systems may suspend network connections in the background; the gateway retains the mobile push
fallback without claiming its realtime connection is online. An unreachable desktop loses priority after at most its
3-second lease. The trusted incoming-call worker sends a push and starts a SIP leg only for the current master,
rechecks selection immediately before each push and after contact lookup, and refreshes election during the wake wait.
A computer connecting during the phone's wake wait therefore prevents a phone SIP leg. Already started ringing/answered
legs remain governed by SIP; this change does not transfer an established call or preempt a blocking native Dial.

Devices enroll automatically using native P256 key possession. Authenticated `POST /v1/presence/accounts`
replaces only that installation’s saved-account aliases. Accounts match a length-prefixed SHA-256 proof of the
canonical SIP host, username, effective auth username and original password. The proof is a password-equivalent
capability sent only over HTTPS; the registry stores only a domain-separated server-key HMAC. Matching never merges
tenants or grants access to unrelated accounts.

The proof preimage is UTF-8 `DRINGGPHONE-ACCOUNT-V1\n` followed by four UTF-8 fields, each prefixed by its decimal byte
length and `:`: canonical registrar host, case-preserved SIP username, effective authentication username, and original
password bytes. Host normalization removes port/brackets/trailing dot and lowercases the IDNA hostname; transport,
port, SRTP and registration expiry do not split the account identity. Claims accept up to three local aliases; duplicate
proofs with distinct local UUIDs return the same shared account ID. Each account admits at most eight devices, while
the credential-free device snapshot may include up to 24 relevant peers across the installation's accounts.

Direct accounts keep native SIP routing. A desktop matching an already-enabled hosted account automatically calls
`POST /v1/presence/route` and receives only its own generated TLS/SRTP route. This reuses the provider configuration
already uploaded with hosted consent. It does not upload the desktop’s original SIP password. The desktop saves the
route in native protected storage, reserves its profile before registration, and atomically replaces only an idle
native account. It advertises readiness after gateway REGISTER succeeds. An enabled hosted account excludes direct
registrations from master election, so single-contact providers cannot lose calls during the handoff. Legacy admin
invitation endpoints remain for compatibility; current applications have no invitation or code association flow.

A desktop's prior direct REGISTER can have displaced the gateway on a single-contact registrar. The first live
gateway-ready transition therefore queues a durable account/revision/endpoint refresh receipt, only for an already
activated, enabled provider. The trusted configuration worker independently observes an authenticated TLS contact
for that generated desktop endpoint and the exact existing upstream registration object before sending the fixed
`pjsip send register dgr_<account>_r<revision>` command. Each step runs at most one such five-second native command.
Successful dispatch compare-deletes only its receipt; failures retry, stale/disabled/revoked requests are discarded,
and ordinary heartbeats do not repeat provider registrations. Dispatch is not provider acceptance: actual matching
Asterisk registration observations remain authoritative. Unactivated synthetic smoke accounts never queue a refresh.

Resource bounds remain explicit: at most one pending sync per installation, eight long polls globally and 12 total HTTP
handlers. Saturation returns 429 instead of creating unbounded worker threads. Production PID/memory headroom and
expected concurrent-device load must be checked before rollout; the existing deployment has not been load-verified
at the full configured simultaneous call/request limits. The local full synthetic suite, including HTTP pairing, tenant isolation,
cross-connection election, automatic proof association, alias isolation, generated-route handoff, upstream refresh,
lease expiry/restart and single-master call-routing races, is recorded with this change. Request limits are 1024/minute
per peer, 120/minute per installation, 20 claim batches/minute and 30 generated-route requests/minute per installation;
the independent persistent public enrollment/abuse budgets remain unchanged.

### Account availability

Routing and On/Off are separate. `PATCH {"desired_enabled":false}` persists the pause, cancels pending call work,
suppresses new push/Dial and removes upstream registration configuration without deleting saved provider credentials.
Resume preserves generated phone credentials and requires the existing TLS-contact/current-token activation gate.
Both availability PATCH and `GET /v1/accounts/{id}/status` return exactly `id`, `revision`, `desired_enabled`,
`provider_status` (`pending`, `registered`, `failed`, `disabled`), `observed_at` (UTC seconds/null) and
`configuration_ready`. They contain no provider password, generated SIP password or token. Use this API for UI polling;
the older account GET/list responses remain credential-bearing.

A pause is pending until native generation acknowledgement and the account’s old registration objects are absent.
Disabled establishes gateway shutdown; it does not promise acknowledgement by an unreachable external PBX. Phone
registration and provider registration are separate observations. The Android source persists/unregisters locally
before remote pause, retains fail-closed routing on errors, and disconnects hosted access without silently enabling
direct SIP. Its safe UI rejects older revisions and keeps pending/unknown status visible.

The source suite passed 134 tests, plus actual isolated Asterisk synthetic REGISTER200 → Expires:0/200 → object
removal → Disabled → resume. See deployment evidence; current Android/live rollout evidence is recorded below; real-provider delivery/media remains separate.

## Encrypted storage and runtime configuration

The database, WAL and key file are private. Provider configurations, generated device SIP passwords and FCM tokens
are AES-GCM encrypted. Associated data prevents moving ciphertext between tenants, accounts/installations, purposes
or revisions. A key check refuses opening an existing database with a different key. A database backup alone does not
contain usable credentials. Keep the storage key and its recovery backup separately from database backups. Key
rotation and external KMS integration are release work; the current source uses a private 32-byte binary key file.

Asterisk requires plaintext credentials while registering. Only the trusted renderer decrypts them into mode-0600
files under a mode-0700 Linux tmpfs. The `current` symlink switches an entire generation atomically while a filesystem
lock covers the switch and supplied reload callback. A failed callback restores the prior generation. Old generations
are removed after success. `admin.py render` writes files but does not itself claim application or registration.

The static operator-owned Asterisk configuration must provide transports named `phone-tls`, `trunk-udp`, `trunk-tcp`
and `trunk-tls`, keep `allow_reload=no`, and include `current/pjsip.conf` and `current/extensions.conf`. Public CA
certificates must match `phone.dringg.com`; phone-to-gateway signaling uses TLS and mandatory SRTP. TLS upstream
certificate verification must remain enabled. Use fixed local Asterisk control commands; never expose AMI, ARI,
the Asterisk control socket or a Docker socket to the public API.

Each outbound registration is named `dgr_<account hex>_r<revision>` with `line=yes`, a unique contact user and its own
trunk endpoint. A stale registration result from an older revision cannot mark edited credentials ready. There are
no broad provider-IP identify objects: many tenants can share a registrar IP and username. Incoming source ACLs
contain only validated registrar/proxy addresses. Providers using other inbound addresses need an explicit validated
operator policy. Providers must preserve usable Contact/line routing; compatibility is not assumed from registration
alone. Generated routes and secret delimiter escaping still require execution against the exact shipped Asterisk
version, including passwords containing semicolons, backslashes and whitespace.

## FCM and incoming-call behavior

FCM server authorization uses only a private server-side service account from the separate Android Firebase project.
The public Android Firebase client configuration cannot send pushes. The sender pins the OAuth endpoint and scope,
verifies HTTPS, disables redirects/proxy discovery, bounds response sizes, shares a five-second authorization/send
budget, and retries authorization at most once. No provider credentials, service-account keys, access tokens,
registration tokens or payloads are logged. Only explicit FCM `UNREGISTERED` errors remove a token, with compare-delete
so a delayed failure cannot remove a freshly rotated token.

The AGI worker receives only a generated immutable account ID on its command line. Caller data arrives through AGI
stdin and is sanitized/bounded. The worker persists an announcement, sends to authorized device tokens concurrently,
waits at most 15 seconds for TLS contacts, and rings only the elected master's generated endpoint for at most
45 seconds. It never inserts a raw Contact URI into a Dial command. The pre-dial subroutine sets the validated
`X-Dringg-Call-Token`. Caller cancellation clears the pending lease before waiting for bounded push tasks. Disable
SIP/AGI debugging in deployment because protocol traces can expose tokens and credentials.

The call status endpoint reports an announcement lease, not a live replacement for SIP call state. In the AGI path,
`answered` is recorded after Dial returns; real-time answer/media state remains the phone's SIP engine authority.
Android Force stop still prevents background delivery until the app is reopened.

## Local administrator and environment

Create an isolated environment and run the source tests:

```sh
python3.13 -m venv .venv
.venv/bin/python -m pip install -r requirements.txt
.venv/bin/python -m unittest discover -v
```

Required runtime settings contain paths and public configuration, never raw secrets:

| Variable | Meaning |
|---|---|
| `DG_GATEWAY_DATABASE` | Private SQLite file path |
| `DG_GATEWAY_KEY_FILE` | Private 32-byte storage-key file path, owned by the process user |
| `DG_GATEWAY_PUBLIC_ADDRESS` | Public IPv4 advertised in SIP/media; required by Compose |
| `DG_GATEWAY_LOCAL_NET` | Canonical RFC1918 IPv4 Docker subnet, default `172.31.84.0/24`; shared by native transports and Compose |
| `DG_GATEWAY_DOCKER_ADDRESS` | Canonical container IPv4 within that subnet, default `172.31.84.2`; shared by Compose and the scoped host firewall |
| `DG_GATEWAY_SIP_HOST` | Planned `phone.dringg.com` after DNS/certificate setup |
| `DG_GATEWAY_SIP_PORT` | Phone SIP TLS port, default 5061 |
| `DG_GATEWAY_API_BIND` | Loopback only, default 127.0.0.1 |
| `DG_GATEWAY_API_PORT` | Internal API port, default 8080; planned host binding 8091 |
| `DG_GATEWAY_TRUST_PROXY` | Default 0; enable only behind a proxy overwriting X-Real-IP |
| `DG_FIREBASE_PROJECT_ID` | Separate Android Firebase project ID |
| `DG_FCM_SERVICE_ACCOUNT_FILE` | Server-only Firebase service-account file path, private and owned by process user |

With those paths configured by the operator, `python admin.py keygen --output /private/operator/registry.key`
creates the key once without printing it. `python admin.py invite --output /private/operator/device.invite` writes a
single-use enrollment invitation to a new mode-0600 file; it refuses to overwrite an existing file. Optional
`--tenant ten_<hex>` pairs an additional device with an existing tenant. These are examples, not commands executed
against a host. Deliver invitation contents through an approved private channel; do not paste server keys into chat.

## Deployment boundaries and remaining gates

**Do not expose this beta merely because unit tests pass.** Public deployment requires validated DNS/certificates,
host firewall and egress rules, actual Asterisk parsing/reload/call evidence, Firebase project credentials, Android
FCM/Telecom integration and resource limits appropriate to the existing host. The planned listeners are HTTPS 443,
phone SIP TLS 5061 and RTP UDP 20000–20031. Provider SIP transports must be restricted by validated source policy;
internal HTTP 8091/8080, AMI 5038 and control sockets remain private. Preserve other services already using port 8080.

DNS checks alone do not prevent DNS rebinding, SIP redirects, malicious Contact/SDP targets or later DNS changes.
Enforce public-only egress at the network layer, including IPv6, all DNS/SRV outcomes, proxies and media destinations.
Block private/loopback/link-local/metadata/multicast destinations and unapproved service ports. LAN/VPN-only PBXs
cannot be reached by this shared public host; they require a future separate authenticated connector. No private
network egress exception is implemented.

Defaults cap tenants at 50, accounts at 3 per tenant, installations at 3 per tenant, and pending call leases at 2 per
account. These registry bounds do not replace a hard global Asterisk call limit, per-tenant outgoing call/rate limits,
an invite issuance policy or measured CPU/memory/media capacity. Use a small invited beta and a conservative global
call limit on the existing single-CPU host. Credential deletion, restart/recovery, encrypted backups/key recovery,
certificate renewal, caller metadata retention, monitoring with no sensitive fields and abuse response need operational
verification. Pending call rows are removed opportunistically after their expiry plus five minutes on later call
creation; scheduled retention cleanup is still required for an idle deployment.

Executed source evidence is recorded in `docs/ANDROID_BACKGROUND_CALLS.md` and `DEPLOYMENT.md`. Tests cover actual isolated loopback
HTTP requests, tenant crossing, one-use/expired/concurrent invitation redemption, bearer revocation, ciphertext binding,
absence of plaintext credentials in SQLite/WAL, idempotent lost-response recovery, token rotation/fanout, malformed and
private destinations, private atomic configuration generations/rollback, AGI command boundaries, bounded call wake/
cancellation, and mocked OAuth/FCM contracts. They do not prove live FCM delivery, Asterisk registration/media, real
device background wake, a deployed service or arbitrary-provider compatibility. Separately executed host and
live Firebase evidence, with its remaining SIP/media gates, is recorded in `DEPLOYMENT.md`.

The Android automatic-setup/Offline checkpoint passed 113/113 app JVM tests across 18 suites, native
FCM debug assembly and zero-warning/error lint. Actual Android Keystore interoperability passed 1/1 with four Python/four Java verifications and no SIP accounts; all 9 public HTTPS enrollment smoke checks passed on deployed image `3839918f…` with no SIP accounts and exact ephemeral cleanup. Registry schema5 requires a verified compatible rollback/backup plan for image upgrades.

The final Android debug APK was installed over the existing emulator with unchanged UID and preserved data.
No provider credentials were uploaded by the smoke/install operation. Actual hosted routing/media for the saved
real SIP account still requires the user’s per-account consent and test. Schema4 was backed up privately before
migration; no image-only downgrade or rollback exercise is claimed. See the current deployment checkpoint.

## Portable network and active French gateway

The active French gateway uses public IPv4 `82.66.253.245`, bridge `172.30.84.0/24` / `.2`, and image
`10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430`. Original network defaults remain compatible
with Amsterdam. Both units load the managed environment, and strict private-network validation precedes runtime or
firewall changes. Explicit public DNS `1.1.1.1`/`1.0.0.1` avoids the confirmed blocked host/LAN-resolver startup path
without weakening private-egress rules. Network-portability validation passed 141/141 including actual Compose JSON checks; the current caller-repair suite passed 150/150.

Consistent encrypted schema5 data, sender/storage/TLS secrets and all enrollment/revocation state were preserved and
vault-validated. Real provider registration is Registered; public health, hostname-TLS and 36 exact NAT mappings passed.
The user’s DNS-only CNAME/DDNS alias was preserved. The old gateway/timer and phone proxy site are retired; private
old backups remain intact. Temporary migration access/keys/exchange duplicates were removed, with existing services
preserved. Only the phone-domain certificate/key/public metadata were copied for managed TLS bootstrap, not the old
ACME account key.

Post-migration real calls, FCM wake, media, forced renewal/reboot and physical Android behavior were not exercised.
[DEPLOYMENT.md](DEPLOYMENT.md) records exact staging, resolved DNS failure and final verification evidence.


## Hosted caller-name encoding correction (2026-11-16)

The hosted worker now repairs only a public caller name that already contains U+FFFD, when the raw SIP From display is malformed UTF-8 and its bounded lossy form exactly matches Asterisk’s current name. It uses a whole-display Windows-1252 fallback before a literal AGI caller-name update. Valid Unicode, restricted/anonymous identities, mismatches, oversized and escaped/unsupported headers are left unchanged; number and presentation are preserved. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. Android/JNI/notification code and APK `82035297…414c37`/native core `f0777527…8053c` are unchanged. Binary/source provenance confirms the existing native legacy fallback and byte-array UTF-8 bridge; no Android rebuild is needed. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks. See [DEPLOYMENT.md](DEPLOYMENT.md) for rollout evidence.
