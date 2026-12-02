# Hosted gateway deployment

## Daily device-enrollment quotas removed in this source revision

This revision removes both per-peer and global daily new-installation quotas, plus their obsolete environment
setting. It ignores retained legacy daily counters without deleting or resetting them. P-256 possession proofs,
bearer authentication, idempotent enrollment, revocation, short-term request limits, pending-challenge limits and
registry resource caps are preserved. This is removal of daily enrollment restrictions, not a claim of unlimited
storage or simultaneous connections: association remains eight devices per SIP credential group, observations
remain bounded to 24 devices, and the HTTP service retains eight held polls/12 handlers.

The executed local suite passes 220 tests. Clock-controlled loopback HTTP tests enroll twelve same-peer devices
in one UTC day with both legacy daily counters exhausted, preserving those rows and idempotent proof recovery;
the tests respect the unchanged short-term request limits. Existing proof, revocation, isolation, three-second
election, route-handoff and resource-bound regressions also pass. No live public enrollment is used for this test.

The rollout uses the existing schema8 format, a private stopped-writer SQLite backup, exact runtime-source hashes,
an isolated candidate test run and the established direct French SFTP workflow. Existing public identities and
unexpired counters must be preserved; synthetic live checks use trusted private enrollment rather than consuming
public bootstrap requests. Deployment results belong in the new release receipts; earlier dated checkpoints below
are historical evidence and do not describe this source revision's policy.

## Current automatic account rollout (2026-11-17)

Schema7 image `bf6c3442ada442fb0ccca44c956679721ecd7c42a4093045873a5dfd57850316` is deployed on the French
`phone.dringg.com` gateway. Source manifest `e3ae0a4e903fe9400c1202fa179d168695aac0649e6f8a0408a2c9871709e5a8`
contains 58 files; source archive SHA256 `bdfada5754a2fcca02f0d25b66fc6cc33447af35a9edfdaea52e4d4260688042`.
The local 190-test suite, read-only candidate suite (189 passes/1 Docker-CLI skip), installed-runtime hashes and private
6→7 migration rehearsal passed. A consistent stopped-writer schema 6 backup remains mode0600 in the release directory.
The schema 6 image is retained as `rollback-pre-automatic-20261117`; prior schema 5 recovery material is preserved.

Fifteen live synthetic account-matching/route/election/expiry/isolation checks passed with complete cleanup and no
provider activation, SIP call or push send. Eight held relay polls passed with health 389 ms, sampled 75/96 tasks and
109,441,024/402,653,184 memory bytes. Public health 200, anonymous accounts/realtime/claims/route401 and trusted
hostname SIP TLS 5061 passed independently from the Mac. Original records, all 26 other containers, environment,
mounts, network, DNS, CPU/memory/PID budgets and security settings are preserved. Gateway/firewall/timer active;
zero channels. Source-only relay and eight own French temporary runner files were removed; private backups and
release evidence stay in France. No SSH credential was created.

Receipt: `build/releases/gateway-automatic-devices-20261117.json`. Real provider delivery/media, physical phones,
full concurrent-call/API capacity and renewal/reboot remain field gates. Earlier deployment sections are historical.

## Realtime/master schema6 rollout (2026-11-17)

At the user's explicit build/deploy request, the French service now runs image
`sha256:23be4d303541367bda15ecb1967635262972341ff3ff5ac28a0555be58fed244`, derived from the exact prior native image
`10dad163…edc430`. The source manifest is `91fcfc39fd5b0a43942aa10606404b7c862520584a1b95f101bea9011f92181f`;
all 57 explicit staged-file hashes and installed runtime Python hashes were verified. No secret/env/database was in the
source transfer. Local 168 tests pass; candidate-image discovery runs 168 with 167 passing and one Docker-CLI-dependent
Compose test skipped. Host Compose config validation separately passes.

Read-only preflight found 1 tenant/1 installation, zero accounts/devices/tokens/calls and zero native channels. Those
original records, enrollment/revocation data and all 26 other container IDs/states remain intact after deployment and
fixture cleanup. An SQLite backup API snapshot was taken after stopping the old writer, privately retained mode0600
at `releases/realtime-91fcfc39fd5b/registry-before-schema6-1794912598.sqlite`; the preceding image is retained as
`dringgphone-hosted-gateway:rollback-pre-realtime-20261117`. A private-copy migration and actual schema6 integrity/FK
checks pass. Keys/DB backups stayed on the French host. An old-image rollback needs compatible state and must not
blindly restore this snapshot after newer account/Offline/revocation writes.

HTTP bounds are 12 handlers/eight held syncs, preserving PID 96/384 MiB/0.75 CPU and the 16-child relay. UID/read-only/cap-drop,
no-new-privileges, volumes, environment values, static 172.30.84.2 network/firewall/ports/DNS and native runtime remain
unchanged. Docker reordered environment entries only. Gateway and renewal timer are active; public health 200,
anonymous accounts/realtime 401 and system-trusted hostname-TLS 5061 pass from both server and Mac, DNS remains the
user's French 82.66.253.245 target. No Caddy/DNS/firewall edit was required.

The live ephemeral HTTP smoke passes 10 checks: phone master, pairing/private-bearer retry, shared account with distinct
device credentials, held observation reacting to computer master, actual desktop lease expiry and sleeping-phone
fallback, local phone opt-out, credential-free responses and no upstream activation. No native SIP registration,
INVITE, media or FCM send occurs. All fixture records were removed and original rows/counts restored. Eight separate
held polls through the actual 8081 relay pass alongside 216 ms health; highest sampled PID use 75/96 and memory 106,110,976
of 402,653,184 bytes. Full maximum-call plus maximum-API traffic is not a verified capacity claim.

Only the existing Termius DEV authentication was used; no SSH credential was created. Temporary Mac/old-host static
file listeners, relay uploads and French runner temp files were removed. Release evidence is
`build/releases/gateway-realtime-20261117.json` in the local repository. Android 0.1.2/code 3 was separately built and
signed; APK installation, real paired-device calls/media and FCM/Doze/exit delivery remain field checks.

This is a separate DringgPhone service. It does not use or replace the other Dringg app's signaling containers.
The source and local fixtures are not evidence of production readiness. Executed host and Firebase evidence is
recorded below, with its limits.

The current hostname is `phone.dringg.com` on the user’s French server, public IPv4 `82.66.253.245`. Its DNS-only
CNAME to `keytrap.ddns.net` is preserved. Dated Amsterdam discovery/staging checkpoints below are historical.
The current source supports a small, bounded public device-enrollment beta,
with eight Asterisk channels at most, not a measured multiuser capacity or abuse-resistance promise. The current schema5 rollout is recorded below; earlier dated staging/live checkpoints remain historical evidence. The existing app already uses
loopback port 8080, so DringgPhone's API relay publishes only `127.0.0.1:8091`.

Before deployment:

1. Preserve the current **DNS-only** `phone.dringg.com → keytrap.ddns.net` alias and its French IPv4 target.
   A normal Cloudflare proxy does not carry SIP TLS. Do not add an AAAA record until IPv6 transport/egress has been implemented
   and tested; this beta container network is IPv4 only.
2. Install the separate Caddy site from `Caddyfile.example` and obtain a publicly trusted certificate. Mount a copy of
   its full chain and private key for Asterisk and arrange certificate renewal/restart during a maintenance window.
   Native Android continues verifying certificates against system trust; there is no insecure trust fallback.
3. In Firebase project **dringgphone**, create a dedicated server sender principal with only the project-scoped FCM
   message-sending role. Its service-account JSON is server-only. Never put it in Android, Git, image layers or command
   arguments. On 2026-11-16 the owner authorized creating this DringgPhone-only sender credential, keeping it only on
   `dringg-deploy`, and configuring/deploying the separate `phone.dringg.com` service. This approval is not delivery evidence.
4. Stage `secrets/` outside Git with mode 0700. Its `gateway.key` (32 random bytes), `fcm-service-account.json`,
   `fullchain.pem` and `privkey.pem` must be private files, readable by the image's `asterisk` UID 100. Keep the encryption
   key separate from database backups. Never print those values. The sender rejects private keys with permissive modes.
5. Check that bridge subnet 172.31.84.0/24, TCP 5061/5080/5081 and UDP 5080/20000–20031 do not conflict with existing
   services. Configure host/cloud ingress for the required SIP/RTP ports, install `enforce-egress.sh`, and persist its
   narrow source-container forwarding and host-INPUT policy. Validate private, loopback and metadata destinations remain unreachable from the
   running container, including after DNS changes. Source DNS validation alone cannot prevent rebinding.
6. Set `DG_GATEWAY_PUBLIC_ADDRESS=193.180.212.233` in an ignored `.env`, validate `docker compose -f compose.yml config`
   without printing secrets, then build and start this project under an independent Compose project name.
7. For the revised saved-account flow, expose only the reviewed HTTPS `POST /v1/enrollment/begin` and
   `POST /v1/enrollment/complete` bootstrap routes with trusted-proxy peer attribution. Android enrolls its installation
   automatically after explicit per-account SIP-credential consent; there is no extra email/user signup or invitation
   input. Verify the shared persistent enrollment budgets before accepting traffic: 120-second challenges, two live
   challenges per peer and 128 total. This source has no daily new-installation quota. Registry caps
   remain 50 tenants, three accounts and three installations per tenant. These are beta bounds, not app attestation.
   Legacy short-lived operator invitations remain available through `admin.py invite --output <private-file>` for
   controlled internal fixtures; they are not the normal user setup path.

The service uses one Asterisk trust boundary for this bounded beta. Asterisk necessarily holds usable provider
credentials in private tmpfs files; the API, registry, configuration worker and AGI worker also share that runtime
trust boundary. Durable records and device credentials are authenticated-encrypted. Asterisk native diagnostics and
CLI output are not forwarded to container logs. Installation-key possession does not establish app authenticity, a person’s identity or SIP-account ownership.
Revisit process/tenant isolation, abuse controls and operational observability before expanding this small public
bootstrap beyond its current limits; do not describe it as production hardened.

Before accepting users, verify actual provider registration, exact account and device routing, cancellation, outbound
calling/media, device revocation, reload during a live call, token rotation, certificate renewal, restart recovery,
backup/restore and deletion. Test real Android FCM delivery after ordinary process death, screen-off and Doze; test
the explicit Force stop limitation separately. Public gateways cannot reach a user's LAN-only PBX, and some providers
restrict cloud registrations. Preserve direct calling as an explicit fallback, never a silent response to unreadable
hosted credentials. No source-level or mock test alone establishes those checks.

## Approved host staging evidence (2026-11-16)

The reviewed source was staged only to `/docker_services/dringgphone` on `dringg-deploy`. The directory is owned by
the deployment user (UID 1001/GID 27), mode 0700. A private `.env` contains the selected public IPv4 address only;
`compose.deploy.yml` selects the built `dringgphone-hosted-gateway:deployed` image. Both files are mode 0600.
`docker compose -p dringgphone -f compose.yml -f compose.deploy.yml --env-file .env config --quiet` passed.

The initial image built on the server for amd64, ID
`sha256:49b160bde3eea10a1d42e32dd360f32e79a719fb83941198f6f367c2e43256fa`, approximately 490 MB. A network-disabled,
read-only helper running as UID 100/GID 100 verified Python 3.12.3, cryptography 50.0.2 and Asterisk 20.6.0. The amd64
PJSIP module exists at `/usr/lib/x86_64-linux-gnu/asterisk/modules/res_pjsip.so`.

Only the server holds the generated 32-byte storage key, at `secrets/gateway.key` (UID 100/GID 100, mode 0600). Its
directory is mode 0700 and owned by UID 100/GID 100. A server-local root-only backup is at `key-backup/gateway.key`
(UID 0/GID 0, mode 0400, parent 0700); this is not an off-host disaster-recovery backup. No key values were printed or
copied to the development machine. The independent `dringgphone_registry` volume has a UID 100/GID 100 mode 0700 root
and a mode 0600 encrypted SQLite database; initialization reported zero accounts and generation zero. No invitations
or production provider accounts were created during staging.

At this checkpoint no public gateway container or new listener was started, and no Caddy, DNS or firewall setting
was changed by the staging operation. The five existing Dringg containers remained running. TCP8091/5061/5080/5081
and RTP UDP 20000–20031 were free; the existing TURN relay range 49160–49260 does not overlap. The dedicated
172.31.84.0/24 subnet did not overlap the existing Docker routes. Final startup still depends on the separately
prepared Firebase credential, valid TLS files/DNS, verified egress/ingress policy and explicit coordination of the
service launch.

## Approved live host checkpoint (2026-11-16)

The separate Compose project runs as `dringgphone-gateway-1` under `dringgphone-gateway.service`. Its initial live
amd64 image was `sha256:f05e62b589b314ae22cc46983a206cba8549af58839e73aa2d2a3549fb33dcd2`; the later native-readiness
replacement is recorded below. The resource correction limits published
RTP/RTCP to UDP 20000–20031 rather than creating a thousand Docker port proxies on this small host. SIP and media
publications explicitly bind IPv4; the API relay remains loopback-only at 127.0.0.1:8091. The container has a 384 MiB
memory limit, 96-task limit, 0.75 CPU quota and read-only root filesystem; Asterisk allows at most eight channels.
These bounds are a beta safety limit, not a measured concurrent-call capacity result.

`phone.dringg.com` resolves to 193.180.212.233 through its DNS-only A record; no AAAA record was added. The separate
Caddy site forwards only this hostname to the loopback relay and overwrites `X-Real-IP`. The original Caddy
configuration was backed up privately, the appended configuration validated, and Caddy reloaded. Existing site
blocks and the five other Dringg containers were preserved. Public HTTPS uses a system-trusted certificate.

The dedicated Firebase principal has only the project-scoped `cloudmessaging.messages.create` permission. Its
RSA key was generated on the server; only its public certificate was copied out for Google key registration.
The service-account JSON was assembled on the server and remains UID 100/GID 100 mode 0600 under the mode 0700
secret directory. A server-only OAuth request succeeded before any message was sent. Storage and sender keys
have private root-only server-local backups; an off-host encrypted restore procedure is still unverified.

The host forwarding and host-INPUT policy is restricted to the new source-container address 172.31.84.2 and new
DGPHONE chains. Exact ordered rule-body and jump checks passed, including a second idempotent execution. The
gateway systemd unit requires the firewall oneshot and verifies it before Compose starts. Docker's restart policy
is `no`, so Docker cannot automatically bring this container up before the scoped firewall after a host restart.
The gateway unit is enabled and active; its required firewall unit is active/exited. Reboot recovery itself has
not been exercised on the shared host.

### SIP certificate renewal

The host-only `ops/renew_tls.py` validates captured Caddy certificate/key bytes for hostname, remaining lifetime
and matching public keys before copying them to the UID 100/GID 100 private secret directory. Validation uses
private temporary copies, so a concurrent Caddy rotation cannot validate different bytes. Initial startup uses
`--copy-only`; a successful copy never starts a stopped gateway.

The installed `dringgphone-tls-renew.timer` checks after boot and every six hours with randomized delay. A changed
pair creates a private pending marker and schedules the separate managed `dringgphone-tls-idle-restart.service`.
That job submits Asterisk's native `core restart when convenient` request, bounded to six hours, so an existing
call can finish before the native restart. An uncertain submission or timeout retains the new validated files
and pending marker for review; it never restores old credentials after a restart may already be queued. A
successful job checks the actual served SIP 5061 leaf using system trust before clearing the marker. Copy and
completion both hold the same exclusive lock to protect newer certificate generations.

All five unit files passed `systemd-analyze verify`. On the live host, an unchanged renewal completed successfully,
the actual SIP TLS leaf matched the staged certificate, and the renewal timer is enabled and waiting. No native
restart was needed for this fresh certificate. Separately, the isolated Asterisk 20.6.0 fixture proved that an
active synthetic Local channel delays the native restart; when it ends, the supervised native process keeps its
PID, reloads its original configuration, serves a replacement certificate, and accepts a fresh TLS REGISTER
challenge followed by 200. This is not evidence for preserving a real provider call or accepting new calls while
a restart remains pending. A live shared-host certificate rotation has not been forced.

### Executed Firebase wake check

The disposable FCM-enabled Android debug fixture enrolled over live HTTPS and registered its real Firebase token
with HTTP 204. After ordinary `am kill`, the package was not force-stopped and its process was absent. The server's
FCM HTTP v1 send was accepted; a new app process started without an Activity launch and its foreground status
notification appeared. Its push-only foreground lease then expired after approximately 30 seconds. The fixture
installation was revoked, the debug app uninstalled and the consumed invitation removed. The recorded result is
`/private/tmp/dringg-real-fcm-wake-evidence-v3.json` on the development machine.

This check had **zero provider accounts**, so it did not produce an incoming-call notification or establish SIP
ringing, audio, screen-off/Doze delivery, explicit Force-stop delivery or physical-device behavior. The next
separate synthetic SIP fixture exercises the real AGI-to-phone INVITE path; it does not use production SIP
credentials. Actual upstream-provider delivery and media remain release gates.

The native-readiness checkpoint unit run passed 100 tests with `python -m unittest discover`, including owner isolation,
activation/token guards, revocation retry, sender/worker behavior, bounded Android host-runner checks, resource
limits and certificate copy/restart handling. Native Asterisk and live Firebase evidence above were executed
separately; unit tests do not substitute for them.

### Deployed native configuration acknowledgement

The reviewed first-registration race fix was built as
`sha256:96659e43ef3457dab8468d2a4d5c25937a29326e418db25c24bda87ee5bd9ee6`, approximately 490 MB. At this checkpoint
the coordinator replaced the running gateway with this image and confirmed healthy HTTPS. The previous `f05e62…`
image remains retained as `dringgphone-hosted-gateway:rollback-f05e62b589b3`. A network-disabled, read-only helper without secret mounts verified the new
registry acknowledgement methods, native endpoint verifier and HTTP readiness gate import successfully.

Credential-bearing account POST, PATCH, GET and list responses now require acknowledgement of the current
configuration generation. The worker acknowledges only after its fixed native reload commands succeed and one
bounded `pjsip show endpoints` query matches the exact generated phone and trunk endpoint set. A supervisor boot
explicitly invalidates the old acknowledgement, loads one captured initial snapshot, verifies its native
endpoints and acknowledges that exact generation before exposing HTTP. Merely opening the registry from API,
AGI or admin processes preserves the shared acknowledgement.

The API waits at most 3.5 seconds for acknowledgement and limits its whole provisioning operation to 4.5 seconds,
including provider validation/DNS, to stay within the Android client's five-second response timeout. It releases
registry locks while waiting, then atomically rechecks owner scope, credentials and generation across database
connections. If not ready it returns HTTP 503 with `configuration_pending` and no gateway credentials. A committed
account remains recoverable by retrying the same `client_account_id`; Android always supplies its stable original
profile UUID. This acknowledgement means the gateway can authenticate the phone's first REGISTER. Upstream
provider registration still separately requires the observed phone TLS contact plus its registered push token,
and only the native upstream response may mark it registered.

Executed unit checks cover withheld responses, retry without duplicate accounts or rotated gateway secrets,
PATCH/read gating, concurrent revocation/provider changes, cross-process acknowledgement without holding the
registry lock, startup invalidation and the remaining DNS budget. The isolated Asterisk fixture also verified
the exact endpoint parser against seven real generated phone endpoints and seven trunks. Evidence is
`/private/tmp/dringg-hosted-asterisk-source-evidence-ack.json` on the development machine.

The separate live synthetic SIP fixture subsequently completed HTTPS/token registration and a real native
gateway TLS REGISTER using this image. After process death and expiry of the phone contact, a generated private
Local channel invoked the production AGI worker; FCM woke the app, its native account registered again and the
actual SIP INVITE produced incoming notification 1002 without launching an Activity. This establishes the phone
leg of the synthetic flow, not external-provider delivery, audible ringing or answered media. The v2 run failed
its cancellation-notification retraction deadline even though the registry call became cancelled and the Local
channels disappeared. At that checkpoint cancellation diagnosis remained open; the exact fixture accounts, app and temporary
originate module were cleaned up. See `/private/tmp/dringg-real-sip-wake-evidence-v2.json` for that failed overall
run. No production provider credentials were used.

The separate network-disabled `tests/integration_cancel.py` fixture then passed the actual native caller-cancel
transaction. It uses the production AGI channel, incoming worker, Dial command and generated endpoint/header
configuration, with only a local accepting sender adapter in place of Firebase. A fresh synthetic TLS phone
registered, received the INVITE and returned 180. Asterisk reported the phone channel ringing. Hanging up the exact
Local caller produced a CANCEL matching the INVITE's Call-ID, CSeq and Via; the phone sent 200 to CANCEL and 487 to
INVITE, and Asterisk sent the corresponding ACK. Both Local and phone channels disappeared and the worker ended
the call as cancelled. No live registry, credentials, host ports or external network were used. Evidence is
`/private/tmp/dringg-hosted-asterisk-cancel-evidence.json`. This proves the backend's ordinary cancellation path;
it does not establish Android's receipt or handling of the live CANCEL. That then remained a separate diagnostic.

A separate native PJSIP 2.17 loopback TCP regression reproduced the two-leg symptom: after 180, an explicit network
reset left the first incoming call live without ENDED; a replacement connection received another incoming leg
whose CANCEL ended only that second call. PJSIP's default UAS transport-error policy intentionally preserves an
unanswered INVITE, while the core recovered only confirmed dialogs. The source fix ends unanswered incoming calls
with one temporary 503 terminal event before an explicit transport reset; it leaves answered CONNECTING/ACTIVE
calls to the existing recovery policy. The new regression failed before the fix and passed afterward, including
replacement-leg cancellation and answered-state preservation checks (87 assertions). Evidence is
`/private/tmp/dringg-native-incoming-network-change-evidence.json`. This source result alone did not establish that a
rebuilt Android app passed the live fixture. It involved no gateway deployment change.
The subsequent Darwin native CTest run completed with 322 passed, 0 failed and 1 CTest skip (`cli_live`) out of 323
discovered tests in 213.60 seconds. Twenty doctest subjects also gated their external live-server or public-network
checks because those opt-ins were absent. Local SIPp confirmed/held-call recovery with RTP/RTCP and local TLS
protocol/trust checks did execute and pass; the environment-gated checks are not verification evidence.

### Final synthetic SIP and live health checks

The rebuilt FCM-enabled Android app subsequently passed live synthetic SIP fixture v8 on the API 37 emulator.
After ordinary process death and phone-contact expiry, the production AGI worker sent real FCM, the cold app
registered over TLS, and exactly one PJSIP attempt produced one native incoming call and 180 response. The network
recovery counter stayed zero through the first ENDED event. Caller cancellation removed the incoming notification;
the foreground wake lease expired. Temporary module cleanup, exact fixture revocation and debug-app uninstall all
passed. A later wake-only recovery after ENDED was informational and did not interrupt the call. Evidence is
`/private/tmp/dringg-real-sip-wake-evidence-v8.json`. This supersedes the failed cancellation checkpoints above.

Final read-only checks after that cleanup confirmed public HTTPS health 200, anonymous account access 401,
system-trusted SIP TLS on port 5061 with the `phone.dringg.com` hostname, an active gateway service and the unchanged
`96659e43…` deployed image. All five existing Dringg containers remained running. No fixture installations,
accounts, tokens or calls remained, and neither the temporary originate module nor its ownership markers remained.
The boolean-only record is `/private/tmp/dringg-final-live-health-evidence.json`. These checks made no deployment,
restart or live configuration change.

This verifies cold-process push-to-SIP incoming delivery and caller-cancellation cleanup for the synthetic emulator
flow. Real upstream-provider delivery, answered media, audible ringing on physical hardware, screen-off/Doze and
explicit Force-stop delivery remain unverified.

## Automatic setup and Offline revision (2026-11-16)

The latest source removes invitation entry from the Android user flow. A Keystore P256 installation key signs a
short-lived, origin-bound enrollment challenge. The app commits its private installation bearer before the first
request; only its hash crosses the begin API and only installation/tenant IDs return from complete. Same-key/same-hash
retries recover the installation; confirmed revocation removes its key mapping so the same non-exportable key can
later enroll with a fresh bearer. This adds no person account, email, app attestation or account-recovery guarantee.
Provider settings still require the explicit saved-account upload consent and authenticated installation scope.

Hosted availability is persisted separately from routing. The safe status API exposes desired availability,
revision, provider status, timestamp and native configuration readiness without gateway passwords. Off removes
upstream registration and call work while retaining encrypted setup; the Android app keeps pending Off state if a
request cannot finish and does not restore online direct SIP. Disabled means the gateway removed its native
registration objects, not that an unreachable external PBX acknowledged an unregister. Public HTTPS trust,
source-specific egress/host isolation, resource caps and secret-file ownership remain required.

The revised backend suite passed 134 tests. Its isolated network-none Asterisk fixture executed synthetic
REGISTER200 → Expires:0/200 → native registration-object removal → Disabled → resume. Evidence:
`/private/tmp/dringg-hosted-offline-validation.json` and `/private/tmp/dringg-hosted-offline-native-evidence.json`.
The following live checkpoint separately establishes deployment. These source/fixture results do not prove a real
provider’s contact has expired; earlier dated deployment checkpoints remain historical evidence.

The revised registry uses schema5. Before switching the live image, retain a private consistent pre-migration
registry backup and verify a compatible rollback procedure; a previously retained image tag alone is not validated
schema5 rollback evidence. Android source validation passed 113/113 app JVM tests, native FCM debug assembly and zero-warning/error lint;
Android Keystore interoperability passed 1/1 (four Python/four Java verifications, zero SIP accounts); the subsequent live revised-API smoke passed as recorded below.

### Deployed schema5 automatic enrollment and Offline checkpoint (2026-11-16)

The coordinator deployed image `3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` after preserving
a private, consistent schema4 registry backup on the server. Migration to schema5 preserved the original one
installation/one token and zero provider accounts. The gateway/firewall units are active, root filesystem remains
read-only, restart policy remains no, and all five other container IDs are unchanged. HTTP 200 health and trusted,
hostname-verified SIP 5061 TLS passed. The backup is evidence of preparation, not an executed rollback test; no
image-only downgrade was attempted.

All nine public HTTPS no-signup checks passed: begin/complete HTTP 201, metadata-only completion, same-owner retry,
authenticated empty accounts, revoke HTTP 204 and old-bearer HTTP 401, plus health/anonymous access checks. The exact temporary
installation was removed; final counts again preserved the original installation/token and zero SIP accounts.
This smoke sends no SIP credentials or FCM messages. Evidence on the development machine:
`/private/tmp/dringg-hosted-v5-live-rollout-evidence.json`, `/private/tmp/dringg-no-signup-live-evidence.json` and
`/private/tmp/dringg-no-signup-sip-health.json`.

Android final source passed 113/113 app JVM tests across 18 suites, debug assembly and zero-warning/error lint. Actual Android Keystore
interoperability passed separately with four Python/four Java proof verifications and no SIP accounts. The final
debug APK was installed with -r on the preserved real-account emulator and launched, with unchanged UID, no cleared
data, instrumentation of that emulator or private-value reads. New real-provider hosted registration/calls/media still require explicit
user account consent and field testing. No distribution release was signed or published.

## French-server migration: staged checkpoint (2026-11-16)

The user confirmed WeAccess (`centrex.weaccess.pro`) blocks non-French source IPs and that the active gateway is in
Amsterdam, then explicitly authorized moving `phone.dringg.com` to their own French server and updating its
Cloudflare DNS record. The authorized French public IPv4 is `82.66.253.245`. This section records preparation;
**this is historical staging evidence; final completion is recorded below**.

### Read-only preflight and scoped source preparation

The French host is x86_64 with 4 CPUs, approximately 8 GiB RAM / 4 GiB available and 799 GiB free disk. Baseline inventory
recorded 21 running/26 total containers. Native Caddy owns TCP 80/443 and UDP 443; the requested gateway SIP/API/RTP
listener ports were free. The host is on a Freebox LAN: free local ports do not establish WAN forwarding. Public
SIP 5061, provider 5080/5081 and UDP 20000–20031 readiness remains a separate cutover gate.

The existing `imgforge-deployment_default` bridge owns `172.31.0.0/16`, overlapping the old gateway's
`172.31.84.0/24`. The French environment selects:

```dotenv
DG_GATEWAY_PUBLIC_ADDRESS=82.66.253.245
DG_GATEWAY_LOCAL_NET=172.30.84.0/24
DG_GATEWAY_DOCKER_ADDRESS=172.30.84.2
```

Source now shares these values between Compose, all four native transports and the scoped host firewall. The
original subnet/address remain defaults. Only canonical RFC1918 IPv4 subnets/addresses are accepted; an address
must belong to the subnet and cannot be its network, broadcast or implicit Docker gateway. Validation precedes
runtime-file/firewall work, and shell values remain argv rather than executable text. Ordered egress/host-isolation
rules are unchanged. Both gateway and firewall units load the root-managed `.env`.

The secret-free release is `/docker_services/dringgphone/releases/network-env-057c8c6d8c7e`. Context SHA256 is
`057c8c6d8c7e5677c883adb8515737745f422d427ee7a4bdcf2d412ac6ab6060`; archive SHA256 is
`92a1b9a0cf0fc9bfa65f5d14b700ffde9e1c3ae549b4c842e97165742edc1bcd`. Managed deployment files were prepared under
`/docker_services/dringgphone` with a root-only directory, mode 0600 configuration and mode 0700 scripts;
`docker compose config --quiet` passed. No systemd units were installed/started and no active proxy, firewall,
NAT or DNS settings were changed at this checkpoint. The existing Caddy site files and environment files remain
untouched.

### Derived image and executed source evidence

The source image `3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` was imported into the French
Docker 28 engine as `fbf889e1f91a1f4f262f0d6b4281020316a6c301b5bad5264eef62f52c870729`. All12 RootFS diffIDs,
architecture/OS/creation metadata and effective runtime configuration were verified; the ID difference came from
normalized legacy default metadata. The source-only derived build uses that exact local base, disables build
network access, and copies only `entrypoint.py`.

Candidate tag: `dringgphone-hosted-gateway:france-network-057c8c6d8c7e`.
Candidate ID: `sha256:b02518e12817f911c9bf880335fcc428e764f341f67b82662a6280e048151761`.
It retains all 12 base layers plus one entrypoint-copy layer and labels the original source image.

Validation passed 7 focused bootstrap/network tests, Bash syntax, actual Compose JSON expansion for original and
French settings, and the full 140-test backend suite in 4.965 seconds. An actual derived-image smoke verified default and
custom native configuration plus the entrypoint hash in a network-none, read-only, UID 100 container without
starting Asterisk or public listeners. All 26 preflight container IDs/states remained unchanged afterward.

Preparation evidence on the development machine:

- `/private/tmp/dringg-france-preflight-network.json`
- `/private/tmp/dringg-france-caddy-preflight.json`
- `/private/tmp/dringg-france-migration/image-transfer-evidence.json`
- `/private/tmp/dringg-france-migration/network-source-stage-manifest.json`
- `/private/tmp/dringg-france-migration/network-image-evidence.json`
- `/private/tmp/dringg-france-migration/backend-network-full-tests.log`

### Managed TLS bootstrap before DNS

French Caddy is 2.10.2 with CertMagic 0.24.0, runs as UID/GID 996 and uses its existing default storage at
`/var/lib/caddy/.local/share/caddy`. There is no phone-domain resource there yet at the read-only preflight.
The old phone certificate matches `phone.dringg.com` and has 89 days remaining. Its public sidecar contains only
`sans` and `issuer_data`; issuer metadata keys are account/ca/renewal_info/url, with no private-key/password/token
material. The coordinator copied that reviewed metadata server-to-server to
`/docker_services/dringgphone/phone-certificate-metadata.json`, root-owned mode 0600. No ACME account key was copied.

The minimal bootstrap requires the matching phone certificate/key pair and unchanged sidecar at:

```text
/var/lib/caddy/.local/share/caddy/certificates/acme-v02.api.letsencrypt.org-directory/phone.dringg.com/phone.dringg.com.crt
/var/lib/caddy/.local/share/caddy/certificates/acme-v02.api.letsencrypt.org-directory/phone.dringg.com/phone.dringg.com.key
/var/lib/caddy/.local/share/caddy/certificates/acme-v02.api.letsencrypt.org-directory/phone.dringg.com/phone.dringg.com.json
```

The new domain directory should be mode 0700 and its three files mode 0600, owned by the local Caddy identity 996:996.
Validate hostname, at least seven days' validity and matching public keys from captured bytes before installing.
This makes the existing `renew_tls.py --copy-only` hook usable before DNS changes without a bootstrap source patch.
The hook separately writes UID 100 gateway secret files; no key contents belong in commands, logs or reports.

[CertMagic 0.24.0 loads the managed certificate, key and metadata independently of ACME account storage](https://raw.githubusercontent.com/caddyserver/certmagic/v0.24.0/crypto.go).
[Its account loader uses an existing local CA/email account or creates a new account when absent](https://raw.githubusercontent.com/caddyserver/certmagic/v0.24.0/account.go).
Thus the old ACME account key is unnecessary for this bootstrap. The phone site should remain automatically
managed, with a Let's Encrypt issuer matching the renewal hook's watched directory; loading it through static
`tls cert key` would make it unmanaged. DNS and challenge ports must reach France before future issuance/renewal.
No forced renewal or new-host renewal success is claimed.

### Initial activation/cutover plan (completed below)

Freeze old writers and take a consistent private schema5 snapshot before the final encrypted registry, storage key,
Firebase sender credential and phone TLS transfer. Preserve Offline/revocation choices and avoid simultaneously
running two authoritative gateways. Verify Freebox/public ports, apply only the dedicated container firewall,
install/start only the gateway units, add/validate/reload only the phone Caddy site, and verify direct-IP/SNI health
and TLS before the DNS cutover. Recheck every pre-existing service/container baseline. Preserve the user’s DNS-only CNAME/DDNS alias, verify public resolution and revalidate provider registration and phone behavior. Do not
restore a stale database after new traffic; stop the gateway if a safe rollback cannot preserve newer state.

The temporary marked migration SSH access must be removed after verification. This staged checkpoint establishes
neither final-data consistency nor active French HTTPS/SIP, real WeAccess registration, incoming/outgoing calls,
answered media or physical-phone behavior. Later executed evidence must close those gates separately.

### Initial activation probe: failed, subsequently resolved by public DNS

The coordinator subsequently installed the cached phone certificate/key/JSON with private Caddy ownership and
added a managed Let's Encrypt-only phone site through a validated import/reload. The Caddy PID and all previous
hostnames were preserved. A private empty probe registry and gateway secret files were prepared; only the five
scoped gateway units and dedicated firewall were installed/activated. Public DNS remained unchanged.

The new gateway failed bootstrap with the fixed unavailable diagnostic, HTTPS 502 and SIP TLS EOF. This is a
failed readiness gate at that checkpoint; the public-DNS correction and final cutover below resolved it. Final encrypted production-data transfer, healthy service
readiness, public-port/NAT verification and DNS cutover were incomplete at that checkpoint and are closed by the final cutover below. No raw logs, provider credentials or private account identities are recorded here.

### Public DNS correction and user DDNS update

The controlled bridge probe confirmed a DNS dependency: with the default resolver, native PJSIP startup was not
ready within 15 seconds; changing only the service resolvers to `1.1.1.1`/`1.0.0.1` allowed native boot and queries to
complete with a clean exit under the same bridge/user/resource limits. Compose now specifies those two public
resolvers, preserving all private-egress blocks and image `b02518e1…151761`. The revised source passed 141/141
backend tests, including actual Compose JSON assertions for both original/French network profiles. The French
probe used the equivalent scoped deployment override; no image rebuild was needed.

During migration the coordinator observed the user's concurrent Cloudflare change: DNS-only
`phone.dringg.com` CNAME `keytrap.ddns.net`, resolving to `82.66.253.245`, with no AAAA record. The coordinator
preserves that DDNS alias and does not claim to have edited the record. This supersedes the earlier unchanged-DNS
checkpoint. Final encrypted production-data transfer and production readiness/call verification remain pending;
a clean empty-registry probe does not establish a completed migration.

Source validation is recorded in `/private/tmp/dringg-france-migration/public-dns-source-validation.json` and
`backend-public-dns-full-tests.log` in the same directory:141 tests, zero failures/errors/skips,4.862s. The actual
Compose expansion test excludes operator `.env` files and verifies exactly the two public resolvers for default
and French profiles. The managed deployment should reconcile its equivalent DNS override when updating the base
Compose file, then inspect effective JSON so sequence merging cannot introduce unintended resolver entries.
No private-destination firewall exception or image change is part of this fix.

## Final French cutover verified (2026-11-16)

The completed French gateway runs image `b02518e12817f911c9bf880335fcc428e764f341f67b82662a6280e048151761`
at public IPv4 `82.66.253.245`, using private bridge `172.30.84.0/24` / `.2`. The canonical Compose DNS fix is
promoted; the equivalent override was removed with byte-equivalent effective JSON and no restart. Source validation
passed 141/141 tests with zero failures/errors/skips. The initial bridge-default-DNS failure is resolved by explicit
public resolvers; the private-egress policy and image are unchanged.

| Final gate | Executed evidence |
|---|---|
| Encrypted final data | Five encrypted transfer files (four secrets plus consistent schema5 DB); one account/device/installation/token/tenant, zero calls; enrollment/revocation records preserved and all vault records validated. Final registry directory UID 100/mode 0700 and files mode 0600. |
| Provider state | Actual native and stored registration Registered 1, generation 46/applied 46, zero channels. Phone TLS contacts 0 at verification; no phone call is inferred. |
| Public endpoint | Normal DNS/system-trusted HTTPS health 200 and anonymous accounts 401 reach `82.66.253.245`; trusted hostname-TLS 443/5061/5081 and reachable TCP 5080 pass from the old host. SIP served leaf matches staged certificate. |
| DNS ownership | User’s DNS-only `phone.dringg.com` CNAME `keytrap.ddns.net` preserved, resolving to France without AAAA; coordinator did not edit the record. |
| Network and runtime | All 36 intended NAT mappings exact; scoped firewall verified; UID 100/read-only/cap-dropALL/no-new-privileges/pids 96/memory 384 MiB/cpu 0.75/no Docker auto-restart and exactly two public DNS servers preserved. |
| Service lifecycle | French gateway/firewall/renewal timer enabled/active; renewal oneshot exit 0. Old gateway/container stopped cleanly (exit 0); old main and timer inactive/disabled. Expected Compose stop-status 130 was separately cleared, without restarting old native code. |
| Existing applications | All 26 pre-existing French container IDs/states and 7 other old-host containers preserved. |
| Old proxy retirement | Only the uniquely identified five-line phone site removed after a root-private mode 0600 backup; every other byte and four remaining hostname/full-route/upstream semantics preserved. Validation used existing process environment privately; same-PID Caddy reload passed. |
| Temporary access/transfer cleanup | Approved temporary authorized-key line removed with all other lines preserved; local keypair, recipient private key and initial/final exchange plaintext duplicates removed. Old private DB/secret backup retained. No French temporary access remains. |

The consolidated record is `/private/tmp/dringg-france-migration/migration-completion-evidence.json`. Phase evidence
in that directory is `final-encrypted-stage-evidence.json`, `public-final-readiness-evidence.json`,
`freebox-final-readback-20261116.json`, `bootstrap-dns-diagnosis-evidence.json`, `public-dns-source-validation.json`,
`french-final-server-evidence.json`, `old-final-server-evidence.json`, `final-registration-status-evidence.json`,
`temporary-access-cleanup-evidence.json` and `old-proxy-retirement-evidence.json`.
The old proxy backup remains only on that host at
`/root/dringgphone-migration-backups/caddy-retirement-20261116T211937Z/Caddyfile.original`.

The server migration/cleanup gates are complete. Real incoming/outgoing calls, FCM wake, answered media, forced
ACME renewal and reboot after migration were not exercised. The real-account emulator was unavailable/ADB not
connected; no private UI/log reads, resets or injected tests occurred there during migration. Earlier Android 120,
four Settings cases and SIPv8 retain their original scopes. Retain the old private backup without re-enabling a stale
writer; any rollback after new traffic must preserve newer Offline/revocation state.


## Hosted caller-name encoding correction (2026-11-16)

An isolated native reproduction located the irreversible legacy-name replacement in Asterisk 20.6 before AGI/phone forwarding, not in Android. The hosted worker now repairs only a public caller name that already contains U+FFFD, when the raw SIP From display is malformed UTF-8 and its bounded lossy form exactly matches Asterisk’s current name. It uses a whole-display Windows-1252 fallback before a literal AGI caller-name update. Valid Unicode, restricted/anonymous identities, mismatches, oversized and escaped/unsupported headers are left unchanged; number and presentation are preserved. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. Android/JNI/notification code and APK `82035297…414c37`/native core `f0777527…8053c` are unchanged. Binary/source provenance confirms the existing native legacy fallback and byte-array UTF-8 bridge; no Android rebuild is needed. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks.

Source/build evidence: `/private/tmp/dringg-caller-encoding-build-evidence.json`; actual native wire evidence: `/private/tmp/dringg-caller-encoding-native-evidence.json`. The fixtures use synthetic provider/device credentials and no external provider or Firebase.

The first packaged native fixture failed at its readiness gate before caller cases. A fixture-only change uses 250ms polling and a bounded 45-second startup budget; the unchanged production worker then passed all four cases under the exact resource limits. This is test-harness timing evidence, not a proven CPU-starvation cause or a production readiness/policy change. Limited-run evidence: `/private/tmp/dringg-caller-encoding-limited-native-evidence.json`.

Rollout evidence: `/private/tmp/dringgphone-caller-release/build-result-1fb3076dcf8f.json`, `activate-result-1fb3076dcf8f.json`, `post-status-1fb3076dcf8f.json` and `public-final-evidence.json`. The last three filenames are in the same private release directory. No Android rebuild, install or data change was made.

Release context SHA256: `1fb3076dcf8f869ec2d7b00e5220263d85839dd6887dd33769eed3efd83cfc28`. Existing Termius/SFTP access was used; no new SSH key was granted.

Temporary private upload/archive/SFTP proof copies were removed; private release/proof records were retained, no new SSH credential was created, and final status remains Registered/zero channels with gateway/renewal timer active. Consolidated evidence: `/private/tmp/dringgphone-caller-release/caller-encoding-completion-evidence.json` (mode 0600).

## Direct SIP registration recovery update (2026-11-27)

The user authorized this backend update and Go/MyGo/Android development builds for the direct WeAccess peer-withdrawal
issue. The French `srv-dev` host (`100.100.200.2`, public `82.66.253.245`) now runs schema9 image
`sha256:28db36d9b43784647676813ee8cd197a34701f5cd484c9e5b4a49bdb67c0deb2`, replacing the exact schema8 image
`sha256:229fe3d7fe47dd40e2bc1be86e5784cb0191b244c3e7304dfd6445e8c907cac9`.
Only `registry.py` and `server.py` changed in the runtime overlay; all other runtime bytes, including 15 explicitly
pinned inherited AppleDouble metadata files, were preserved. Existing Termius/SFTP authentication was used; no new
SSH credential was created or exported.

| Gate | Executed result and scope |
|---|---|
| Target and transport | Raw machine-ID digest, hostname/Tailscale profile, old image and complete runtime hashes matched. V4 transport SHA256 `f015c1db2597100d19e115f7bc64f599cb918e76b2487764ed4da04bcfbec683`; manifest SHA256 `177eb03e80cb9a41efa5279807539da7bac92171b20cf0042319ea0f3e49cb71`. |
| Candidate tests | 233 tests reported in 43.534s: 232 passed, one Docker Compose CLI expansion probe skipped because the CLI is absent. The candidate ran network-none/read-only under UID 100, 96-PID/384-MiB/0.75-CPU limits. The local frozen run passed 233 with zero skips. Runtime checks passed. Local deployment helper tests passed 26/26, independently repeated. |
| Migration and rollback rehearsal | Private copy 8→9→8, exact old-image schema8 open and copy 8→9 again passed, preserving all old tables/schema/rows. The active database was never opened by candidate Registry during staging. |
| Cutover | Writers stopped, definitive private backup `registry-before-schema9-1795734744.sqlite` taken, image-only configuration switched and candidate started. Cutover receipt reports schema9, integrity/FK passed, service active and prior renewal timer active. |
| Preservation | Original stable-record hashes remained present; secret/database mounts, environment, isolation/network settings and other container IDs/states matched the captured baseline. Provider configuration and client Enabled flags were preserved. |
| HTTP and TLS | Public GET `/healthz` returned 200 and anonymous GET `/v1/accounts` returned 401. Hostname-trusted SIP TLS 1.2 passed through internal `172.30.84.2:5061` and Tailscale `100.100.200.2:5061`; Asterisk's phone TLS transport and Docker's published 5061 mapping were present. Mac GET/TLS checks sent no SIP messages or credentials. |
| Remaining public SIP limit | The full `verify` phase reports `ConnectionRefusedError` at public-health-and-TLS. Public hostname/public-IP TCP 5061 was refused from the server and tested Mac route. The Mac may share the French LAN; hairpin behavior is possible but unproven. A third-party diagnostic API returned 403 without an external TCP result. No independent WAN-readiness success or network/firewall change is claimed. |
| Production fixture | `smoke` passed deployment invariants and explicitly skipped fixture writes (`fixture_writes:false`). Invite/revocation APIs perform global GC, so no synthetic tenant/account was created in production. Negotiated epoch behavior is covered by candidate/model/isolated-loopback tests. |

The first two V3 stage attempts failed before cutover because root read-only inspection of a WAL-mode backup left
root-owned `-wal`/`-shm` files beside the UID100 copy. The attempts and private copies were retained. V4 fixes only
deployment tooling: new offline copies are checkpointed into DELETE mode before inspection; root SQLite connections
pin private file identities and restore ownership only on newly created exact root-owned sidecars after closing.
Read-only-created WAL must be empty; stopped rollback DDL may preserve nonempty committed WAL. Preexisting foreign
ownership, symlinks, nonprivate files and inode replacement fail closed. No live journal PRAGMA, immutable read,
blanket ownership repair or stale backup restore is used. V4 staging then passed all copy rehearsals. No rollback was
performed; the retained rollback path requires explicit latest-data-preserving 9→8 confirmation.

Sanitized phase receipts are `preflight.json`, `stage.json`, `cutover.json`, `smoke.json` and `verify.json` under
`/docker_services/dringgphone/releases/direct-recovery-61ed8b998881/`; database/inspect/backup records remain private.
Downloaded sanitized copies, exact test summary and Mac GET/TLS evidence are under
`build/field-tests/2026-11-26-direct-recovery/Backend/remote-20261127/`; the consolidated
[deployment receipt](../../build/releases/direct-recovery-gateway-20261127.json) records their hashes and limits.
Additional production POST checks were not executed after automatic approval review rejected them, and were not
repeated through the UI; the separate Mac validation used GET requests and TLS handshakes only.
The local bundle, immutable source/test evidence and manifest are under
`build/field-tests/2026-11-26-direct-recovery/Backend/`. The unchanged source archive contains 63 files and its SHA256 is
`be4dcde6410e20ae9f332648bd2a57ba64f1231cc3ccd20f7d319ec423508063`.

Go/MyGo macOS arm64 and Android arm64-v8a/x86_64 Dev artifacts are recorded separately in
`build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json` and the associated guide. No production client
signing identity, installation, real WeAccess recovery/call, answered media, FCM delivery or hardware test
was used to validate this update. Direct peer recovery uses authenticated HTTPS coordination; the public gateway
SIP 5061 limit is recorded separately and must not be represented as a fully passed gateway readiness check.

## Handoff channel update (2026-12-01)

Deployed at the owner's explicit request from source commit `2e084b4` (branch `feat/move-to-device-and-pickup`, not yet
merged), by hand over SSH from the owner's Mac following the method of the 2026-11-27 rollout: a derived image `FROM`
the running image with only `registry.py`, `server.py` and `validation.py` replaced, built with `--network none`, an
image-ID switch in `compose.deploy.yml`, and a stopped-writer backup. Schema stays 9; the three handoff tables are created
on open.

| Step | Evidence |
|---|---|
| Target and transport | Hostname, Tailscale address, machine-ID digest, running image `sha256:28db36d9…deb2` and its three runtime hashes matched this record. Archive `dringgphone-gateway-2e084b4.tar.gz` SHA256 `6154200206a888718f20e51cefe84229cd6422c2954cbdcd32abfaa3904cf7ea`, `MANIFEST.sha256` SHA256 `8ff1251a25234d504a210ef30f7694b46618cf97dcc854672bf20b86e34b2af6`, 72 files verified on the server. |
| Candidate | Image `sha256:94fbe9718947e3312839a64a457d8b31ecc19d8bbbe745d0f04bea121f8c0516` (tag `handoff-8ff1251a2523`); only the three runtime files differ from the previous image. 283 tests in 62.627s under UID 100, read-only, network none, 96 PID, 384 MiB, 0.75 CPU: OK, one skipped (Docker Compose CLI probe). |
| Copy rehearsals | Backup-API copy of the live database: `9 ok 0`. Candidate opened the copy: schema 9, integrity and foreign keys passed, tables added `handoff_revisions`, `handoff_targets`, `handoffs`, existing rows unchanged. Previous image then opened the upgraded copy: `9 ok 0`, rows unchanged. |
| Cutover | No active channel, renewal timer stopped. Service stopped 23:33:59 UTC, private backup `registry-before-handoff-1796168043.sqlite` (SHA256 `c99f559cf21b9324607aea987f8596388459796ec074556f3ed3bb8bd44fffb2`), single image line switched, Compose config valid, local `/healthz` 200 at 23:34:08 UTC: 9 seconds. Timer restarted. |
| Verification | Units active, container running the candidate with 0 restarts and the three new runtime hashes; schema 9, 3 handoff tables, integrity ok. Public `GET /healthz` 200, anonymous `GET /v1/accounts` 401, anonymous `POST /v1/handoff/list` 401, and `POST /v1/realtime/sync` with `X-Dringg-Realtime-Handoff: 2` answered 400 `invalid_handoff_header` (new code), from the server and from the Mac. SIP TLS 1.2 with hostname verification passed on `172.30.84.2:5061` and `100.100.200.2:5061`. 35 PIDs, 72 MiB, no traceback in the logs. |

Rollback is image-only: restore `compose.deploy.before.private.yml` from
`/docker_services/dringgphone/releases/handoff-8ff1251a2523/` (previous image tagged `rollback-pre-handoff-20261201`) and
restart; the database is not restored, since the previous code opens the upgraded database (rehearsed above). Handoff rows
written before a rollback would stay unpurged.

Not executed: no authenticated request, no handoff between real devices, no call through the gateway, no push delivery.
Upstream registrations were 0 before and after, so the outage was not observed by a registered device. The public
hostname TCP 5061 limit recorded on 2026-11-27 was not retested.
