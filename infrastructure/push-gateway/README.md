# Push gateway (PUSH-001, ADR 0014 option A)

A small self-hosted SIP gateway that lets the iOS app ring while it is suspended. It stays registered to
your SIP provider on your behalf; when a call arrives it wakes the iPhone with an Apple VoIP push
(PushKit), waits for the app to register, and then rings it. Outgoing calls from the phone go out
through the same provider account.

It is a container: Asterisk 20 LTS from Ubuntu 24.04 plus a few shell scripts (curl over HTTP/2 and
openssl for the push). Nothing is downloaded besides the Ubuntu base image and its packages.
**Status: trial (ADR 0014 phase 1).** Tested end to end with real SIP against a local provider and a
local APNs stand-in (see [Tests](#tests)); real APNs delivery, PushKit and CallKit are not verified yet.

```
caller -> provider -> gateway (registered as you)        iPhone (app suspended)
                        | 180 Ringing upstream
                        | VoIP push via APNs  ------------>  wakes, reports CallKit call,
                        | waits <= PUSH_WAIT_SECONDS          registers over TLS
                        | INVITE + X-Dringg-Call-Token <---
                        v                                    answers -> SRTP audio
```

## How a call flows

Incoming (provider -> phone), all in the dialplan `dringg-incoming` (`asterisk/extensions.conf`):
1. A random call token (UUID from the kernel) is created and `180 Ringing` is sent upstream.
2. The push is sent in the background (`scripts/dg-push`), for **every** incoming call.
3. The gateway checks every 250 ms for a reachable TLS contact of the phone (`PJSIP_DIAL_CONTACTS`),
   at most `PUSH_WAIT_SECONDS` (default 15). If the phone is already registered and reachable, it is rung
   at once (no waiting).
4. It rings the phone (`RING_TIMEOUT_SECONDS`, default 45) with the header `X-Dringg-Call-Token: <token>`.
   If the contact fails immediately (dead connection of a suspended app) it goes back to waiting for a
   fresh registration within the remaining budget.
5. No registration in time: `480 Temporarily Unavailable` upstream. Caller hangs up (CANCEL) at any point:
   the wait ends at once and nothing stays behind (the push sender is detached and bounded to ~10 s).

Outgoing (phone -> provider): any number the phone dials (digits, `+`, `*`, `#`) goes to the provider
through the trunk, with `OUTBOUND_CALLER_ID` if set. Calls from a non-TLS transport are refused (403).

## Gateway contract for the app

Summary (also in `docs/architecture/mobile-lifecycle.md`, "Gateway contract for the app"):

| Item | Rule |
|---|---|
| Transport | SIP over TLS to `PUBLIC_ADDRESS:PUBLIC_TLS_PORT`, SRTP (SDES) mandatory. Plain UDP/TCP is not offered. |
| Trust | The app embeds `certs/ca/ca.crt` (made by `gen-cert.sh`) as its CA bundle (`DG_TLS_TRUST_FILE_ONLY`). |
| Credentials | `PHONE_USERNAME` / `PHONE_PASSWORD` from `gateway.env` (gateway-only, not the provider's). |
| Device token | RFC 8599 parameters **in the Contact URI** of every REGISTER: `;pn-provider=apns;pn-param=<TeamID>.<bundle id>.voip;pn-prid=<PushKit token as hex>`. The gateway stores the token and keeps it after the registration expires. A REGISTER without `pn-prid` keeps the stored token. Wrong `pn-param` or a non-TLS contact: ignored (logged). |
| Push payload | JSON with exactly `caller_name`, `caller_number`, `call_token` (UUID), `ts` (unix seconds). Headers: `apns-push-type: voip`, `apns-topic: <bundle id>.voip`, `apns-priority: 10`, `apns-expiration: now+30 s`, `apns-id: <call_token>`. |
| Matching | The INVITE to the phone carries `X-Dringg-Call-Token: <call_token>`. |
| De-duplication | The gateway pushes for every incoming call, also when the phone is registered. The app uses `call_token` as the CallKit call UUID: whichever arrives first (push or INVITE) reports the call; the second report with the same UUID is a no-op for the app (CallKit refuses a duplicate UUID; design-time knowledge, to be confirmed on a device), so every push still corresponds to a reported call and the user sees one call. |
| Timing | Push sent < 1 s after the provider's INVITE; the gateway waits up to `PUSH_WAIT_SECONDS` (15 s) for the REGISTER, then rings up to `RING_TIMEOUT_SECONDS`. The app should register within ~5 s of the push and end its CallKit call as failed if no matching INVITE arrived ~10 s after the push (ADR 0014). |
| Background | The gateway sends an OPTIONS ping every `PHONE_QUALIFY_SECONDS` (30); a suspended app that does not answer is treated as unreachable, so calls take the push path. The app may also unregister when it goes to the background. |

Why RFC 8599 contact parameters: Asterisk 20 keeps the Contact URI parameters through `rewrite_contact`
and reports the full URI in the AMI `ContactStatus` event, e.g. (token shortened)
`sip:iphone@172.30.231.1:61766;transport=TLS;pn-provider=apns;pn-param=TEAMID1234.ch.dringg.test.voip;pn-prid=...079035;x-ast-orig-host=127.0.0.1:5062`
(seen in the test run). `scripts/dg-watch` listens to those events on a local, read-only AMI account
and writes `/var/lib/dringg/device.json` (docker volume). No custom header and no extra HTTP endpoint is
needed, and the core only has to add standard parameters.

## Trial setup (owner, step by step)

You do all of this yourself; nobody else needs to see the provider password or the Apple key.

1. **Apple key** (Apple Developer account, paid membership):
   1. developer.apple.com > Certificates, Identifiers & Profiles > Identifiers > the app's App ID:
      make sure the **Push Notifications** capability is enabled.
   2. Keys > "+" > name it (e.g. "Dringg push gateway"), tick **Apple Push Notifications service (APNs)**,
      Continue > Register > **Download** the `AuthKey_<KEYID>.p8` file (it can be downloaded only once).
      Note the **Key ID** shown there and your **Team ID** (Membership details).
   3. Create the folder `infrastructure/push-gateway/secrets/` and move the `.p8` file into it
      (`chmod 600 secrets/*.p8`). The folder is git-ignored.
2. **Configuration:** `cp gateway.env.example gateway.env`, open it in a text editor and fill in the
   provider account, a new `PHONE_PASSWORD` (`openssl rand -base64 24`), `PUBLIC_ADDRESS` (the Mac's VPN IP
   that the phone can reach), `PUBLISH_ADDRESS` (same VPN IP), `APNS_TEAM_ID`, `APNS_KEY_ID`,
   `APNS_KEY_FILE`, `APNS_BUNDLE_ID`. Keep `APNS_ENVIRONMENT=sandbox` for an Xcode development build.
   `gateway.env` is git-ignored; keep it `chmod 600`.
3. **Certificate:** `./gen-cert.sh` creates `certs/ca/ca.crt` (the CA the app must trust),
   `certs/ca/ca.key` (keep private) and `certs/server/` (used by the gateway). Re-run it after changing
   `PUBLIC_ADDRESS` (the CA stays the same, so the app does not need a new file).
4. **Start:** `./up.sh` (builds the image, starts it, prints `dg-admin status`). Check that the provider
   registration says `Registered`. Logs: `docker logs -f dringg-push-gateway`. Stop: `./down.sh`.
   The container restarts with Docker (`restart: unless-stopped`).
5. **App:** server `PUBLIC_ADDRESS:PUBLIC_TLS_PORT`, transport TLS, SRTP mandatory, user/password = the
   phone credentials, CA bundle = `certs/ca/ca.crt`, push enabled (the app adds the `pn-*` parameters).
   After the first registration, `docker exec dringg-push-gateway /opt/dringg/scripts/dg-admin status`
   shows the stored device token (last 6 characters only).
6. **Try:** lock the phone, call your number from another phone; the native call screen should appear.

Admin helper (`docker exec dringg-push-gateway /opt/dringg/scripts/dg-admin <cmd>`): `status`,
`clear-token` (phone lost/app reinstalled), `unban`, `token-suffix`.

## Security notes

- Secrets live only in `gateway.env` and `secrets/` (both git-ignored, mounted read-only). They are not in
  the image, not in the container environment (`docker inspect` does not show them), and never logged:
  the rendered Asterisk configs inside the container are mode 600, dialplan tracing is off, device
  tokens appear only as their last 6 characters, the APNs JWT is passed to curl through a private
  config file, not the command line.
- Everything runs as the unprivileged `asterisk` user (uid 100) with all capabilities dropped and
  `no-new-privileges`. Only the TLS port and the RTP range are published, by default on 127.0.0.1.
- Phone side: TLS 1.2 signalling and mandatory SDES-SRTP. The provider-side transport is not published.
  Asterisk cannot tie an endpoint's authentication to one transport, so as a second line the gateway
  never rings a non-TLS contact (dialplan filter; also the OPTIONS ping marks such a contact unreachable
  behind Docker's NAT), never stores a token from one, and refuses non-TLS outgoing calls with 403
  (test (g), where the internal port is published for the test only). TLS 1.2 only (`method=tlsv1_2`).
- Brute force: Asterisk's own security events feed `dg-watch`, which bans the source address through
  Asterisk's `res_pjsip_acl` after `AUTH_FAIL_LIMIT` failures (default 5 in 60 s, for 900 s). Requests
  that match no account are additionally throttled by Asterisk (`unidentified_request_*`).
  **Docker Desktop caveat:** connections through published ports reach the container from the Docker
  host address, so all clients look alike and a ban locks out every phone for its duration (including
  yours: `dg-admin unban`). On a Linux host with direct routing, bans are per real client address.
- AMI is enabled only on 127.0.0.1 inside the container, with a random secret per start and read-only
  rights. No HTTP/ARI, no IAX2, no voicemail: `modules.conf` loads an explicit module list.
- The phone password is separate from the provider password: a lost phone is revoked by changing
  `PHONE_PASSWORD` and running `dg-admin clear-token`, without touching the provider account.
- The gateway sees call signalling and media (no direct media between phone and provider).

## Limitations

- One phone, one provider account. The provider usually accepts one registration per account: while
  the gateway is registered, the desktop apps should register to the gateway too (not done yet) or use
  another account.
- Real APNs, PushKit and CallKit behaviour is not tested (no real key in the test suite); APNs answers
  other than 200 are handled by code that has only been read, not exercised (410 removes the stored
  token, `ExpiredProviderToken` refreshes the JWT once).
- The provider-side NAT path from Docker Desktop to a real provider is not tested (only a local
  provider). If calls arrive without audio, see Troubleshooting.
- TLS trust: the app must embed the private CA until CORE-040 (system trust on iOS) lands; then a
  public certificate could be used instead.
- A caller who hangs up before the phone registers: the push has already gone out, so the app shows the
  call screen until its own timeout (no INVITE arrives; the app ends the CallKit call ~10 s after the
  push). The gateway sends no "cancel" push.
- Caller ID in the push is what the provider sends (`P-Asserted-Identity` is trusted from the provider).
- Linux hosts: the bind-mounted `server.key` and `.p8` must be readable by uid 100 (`sudo chown 100 ...`).

## Troubleshooting

| Symptom | Check |
|---|---|
| `dg-admin status` shows the provider registration not `Registered` | Wrong account data, or the provider blocks this network path (ADR 0014 risk). `docker logs dringg-push-gateway`; temporarily set `LOG_SIP_DEBUG=1` and restart. |
| Container exits at start with `FATAL: gateway.env: ...` | The named key is missing or malformed (the value is never printed). |
| Phone cannot register | Reachability of `PUBLIC_ADDRESS:PUBLIC_TLS_PORT` over the VPN; `PUBLISH_ADDRESS` must be an address of this machine; the app must trust `certs/ca/ca.crt`; `PUBLIC_ADDRESS` must be in the certificate (re-run `gen-cert.sh`). A ban after wrong passwords: `dg-admin unban`. |
| No push | `dg-admin status` shows no device token: the app's REGISTER lacks `pn-prid`, or `pn-param` differs from `<TeamID>.<bundle id>.voip` (logged). `push rejected by APNs: HTTP 400 BadDeviceToken` usually means sandbox vs production mismatch; `403 InvalidProviderToken`: wrong Key ID/Team ID/key file. |
| Push arrives, call never rings | The app must register within `PUSH_WAIT_SECONDS`; the log line `Phone did not register within the push wait` shows the timeout. |
| No audio | RTP range published and reachable from the phone; provider without NAT support: set `TRUNK_EXTERNAL_ADDRESS` and forward the RTP range on the router. |

## Tests

`test/run-tests.sh` (needs Docker, `sipp` with TLS, python3 and a built `dringg-cli`; takes about 2
minutes plus image builds; when other suites share the machine, run it under the shared integration lock). It starts,
on a private Docker network with everything published on 127.0.0.1 only:
- a private instance of `infrastructure/sip-test-server` as the provider (same image and config,
  accounts from its `test-accounts.env`; the shared `dringg-sip-test-server` container is not touched),
- an APNs stand-in (`nghttpd` from Ubuntu's `nghttp2-server`, test image only) that records pushes,
- the gateway, registered to the provider as account 1002, with a throwaway P-256 APNs key.

Scenarios: (a) phone asleep: push headers/payload/JWT verified, SIPp phone registers 3 s later and gets
the INVITE with the same token, answers; (a2) the same with `dringg-cli` as the phone, SRTP audio both
ways through the provider's echo; (b) phone never registers: 480 after 15 s, no channels left;
(c) caller cancels while waiting; (d) phone already registered: rung at once, push still sent with the
same token; (e) outgoing call from the phone to the provider's echo with audio; (f) wrong passwords:
ban and unban; (g) no non-TLS phone access; (h) container recreated: device token kept.
Results: `test/work/logs/results.json` and the container/SIPp logs in `test/work/logs/` (git-ignored).
Last run (2026-11-14, macOS + Docker Desktop, arm64): all 9 scenarios passed in about 2 minutes.

Not covered by the tests: real APNs (only the stand-in; APNs error answers such as 410/403 were not
exercised), PushKit/CallKit on a device, a provider on the internet behind real NAT, TCP/TLS trunks,
an empty `OUTBOUND_CALLER_ID`, and Linux hosts.
