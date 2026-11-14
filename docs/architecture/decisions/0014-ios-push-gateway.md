# ADR 0014 — iOS background ringing through a self-hosted push gateway

Status: **phase 1 approved** by the owner (2026-11-14): option A (Asterisk), trial on the owner's Mac, paid Apple
Developer membership confirmed. Phases 2 and 3 (hosted server, any paid infrastructure) are NOT approved. Nothing here
is built or tested yet.
Extends ADR 0007 (push is optional and external; hosted infrastructure needs owner approval).

Apple and third-party behaviour below is written from design-time knowledge and must be re-checked against current
documentation before implementation.

## Problem

iOS suspends the app shortly after it leaves the screen, and its SIP registration dies with it. The only supported way
to ring in the background is a PushKit VoIP push, sent to Apple (APNs) by a server that holds a push key belonging to
the developer account that owns the app's bundle id. A generic SIP provider will not send that push for our app.

## Decision (proposed)

Run a small **gateway** that stays registered to the SIP provider on the user's behalf and wakes the phone with a VoIP
push when a call arrives. Ship it as a container (`infrastructure/push-gateway`) that anyone can self-host with their
own provider account and their own Apple key; the project runs no shared cloud service.

```
caller -> SIP provider -> gateway (registered as the user, always on)
                             |  1. INVITE arrives; gateway answers 180 Ringing upstream
                             |  2. VoIP push to APNs (caller name/number, call token)
                             v
                          iPhone wakes -> shows the native call screen at once (CallKit)
                             |  3. app starts the engine and registers to the gateway (TLS)
                             v
                          gateway forwards the INVITE -> user answers -> media flows
```

Outgoing calls and foreground use go through the gateway as well, so the phone has one registration only.

### Gateway software

| Option | How it works | For | Against |
|---|---|---|---|
| **A. Asterisk as a small PBX (recommended first)** | Registers to the provider as a trunk; the phone is its one extension. A dial-plan hook sends the push, waits for the phone to register (bounded), then rings it. | Same server we already run in the test suite; full control; works with any provider that accepts a normal registration; needs no provider cooperation. | Holds the provider password; signalling and audio pass through it (it can be told to let audio flow directly, to be tested); the push hook is our own small program. |
| B. Flexisip | SIP proxy built for mobile push, with a bridge mode for external providers. | Purpose-built, widely deployed for this. | AGPL server with its own configuration model and account database; bridge mode is the less common path; more to learn and to verify. |
| C. OpenSIPS / Kamailio proxy with RFC 8599 | Stays in the path of the phone's own registration and adds push. | Lightest; closest to the standard. | Keeping the upstream registration alive while the phone sleeps needs either the password anyway or provider behaviour we cannot rely on; most custom work. |

Recommendation: A for the first working version; revisit B if we want to stop owning the push hook.

### App and core changes

| Where | Change |
|---|---|
| iOS app | PushKit registration; send the device token to the gateway; on every VoIP push report a CallKit call **immediately** (Apple requirement), then start the engine and register; match the arriving INVITE to the push by call token; if no INVITE arrives within about 10 s, end the CallKit call as failed. |
| iOS app | Entitlements and background modes for VoIP push; a "Background calls" settings section (gateway address, status, last push received). |
| Core | Additive ABI: per-account push parameters carried on the registration (RFC 8599 `pn-provider`, `pn-param`, `pn-prid`), and a fast start path so registration completes within a few seconds of the push. |
| Gateway | Container with Asterisk, the push sender (APNs HTTP/2 with a token-signing key), configuration from an env file, TLS certificate, firewall rules, intrusion throttling. |
| Android | Not required (opt-in foreground service); the same gateway could later send FCM pushes to save battery. |

### Security

- The gateway holds the provider password and the Apple push key: both only in its env/secret files, never in the
  repository or logs; the container runs unprivileged; SIP is exposed on TLS only, with rate limiting.
- The phone uses separate gateway-only credentials, so a lost phone is revoked on the gateway without changing the
  provider password.
- Phone to gateway: TLS signalling and SRTP media. iOS currently trusts only a CA bundle shipped with the app
  (system trust is not available to the core on iOS yet, backlog CORE-040), so either the bundle carries the public CA
  used by the gateway's certificate or CORE-040 lands first.
- The push payload carries caller name/number and an opaque call token, nothing else.

## What it needs from the owner

| Need | Cost | Note |
|---|---|---|
| Apple Developer Program membership | 99 USD per year (Apple's published price) | VoIP push is not available to free accounts. |
| A place to run the gateway | Trial: none — it can run on the owner's Mac or PC, reachable from the phone over the existing VPN. Later: a small always-on server, typically a few euros per month (estimate, to be priced before buying). | Paid hosting needs explicit approval (ADR 0007). |
| A host name and certificate for the hosted version | Usually free (existing domain, public CA) | Not needed for the trial. |

## Phases

1. **Trial at home** — gateway container on the owner's machine, Apple's sandbox push environment, development build
   on the owner's iPhone. Exit criterion: phone locked, app not running, an outside call rings with the native call
   screen and audio works both ways; a caller who hangs up early leaves no stuck call screen.
2. **Hosted** — same container on an always-on server with TLS; production push environment (TestFlight build).
3. **Optional** — FCM for Android; second device per account; revisit option B.

## Risks and unknowns

- The provider must accept a registration from the gateway's network. The 2026-11-14 field report (no answer to SIP
  sent through a VPN exit node) shows some network paths to this provider drop SIP; which side dropped it is unknown.
  To be tested from the intended host before anything is bought.
- Apple throttles or stops VoIP pushes to apps that do not report a call for each push; the app must never skip it.
- Push delivery is not instant; the gateway must keep the caller ringing for several seconds while the phone wakes.
- One registration per account at the provider: the gateway replaces the desktop apps' direct registration unless the
  provider allows several, or the desktop apps also register to the gateway.
- Call recording/metadata exposure: the gateway sees call signalling (and audio, unless direct media works).
