# Mobile lifecycle

Design document for iOS and Android. Governing decision: ADR 0007 (push gateway optional, external, infrastructure
choice open). OS behaviour is described from design-time knowledge of the platform APIs and must be re-checked
against current Apple/Android documentation before implementation. Nothing is implemented or tested, except where a row names a core task (CORE-039: app-controlled audio
session, iOS DNS discovery and TLS trust behaviour, verified on macOS with a fake audio driver; iOS itself not run) and PUSH-002 (push gateway support, section "PUSH-002
status" at the end: verified with SIPp, the gateway test suite and unit tests; not on a device).

## 1. iOS

| Topic | Design |
|---|---|
| CallKit | App reports incoming calls via `CXProvider.reportNewIncomingCall`; outgoing and user actions via `CXCallController`/`CXTransaction`. CallKit actions (answer, end, hold, mute, DTMF) are translated by the app into `dg_call_*` calls. Core has no CallKit knowledge. |
| PushKit | VoIP push (`PKPushRegistry`) wakes the app; the app must report a CallKit call immediately on every VoIP push (OS policy; failing leads to push delivery being throttled). Requires APNs credentials held by a server (ADR 0007). Implemented in the app (PUSH-002, section "PUSH-002 status" below); not run on a device yet. |
| Push token | App obtains the PushKit token and hands it to the core as `dg_account_config.push_provider/push_param/push_prid` (RFC 8599, PUSH-002); the core adds them to the REGISTER Contact URI. |
| AVAudioSession order | Implemented in the core (CORE-039): engine created with `audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED`; the app configures the session, CallKit activates it, the app calls `dg_audio_session_set_active(1)` in `didActivate` and `(0)` in `didDeactivate`. Exact sequence: section 1.1. |
| Interruptions | `AVAudioSession.interruptionNotification`, media-services reset and route changes are handled by the app; it restarts the core's device with `dg_audio_session_set_active(0)` then `(1)` where needed (section 1.1). |
| TLS trust | Implemented in the core (CORE-040): iOS uses PJSIP's Apple SSL backend (`PJ_SSL_SOCK_IMP_APPLE`, `Network.framework` / `SecTrust`), so `DG_TLS_TRUST_SYSTEM` with `enable_tls = 1` verifies directly against the iOS system trust store (plus optional `tls_ca_file` anchors via `SecTrustSetAnchorCertificatesOnly(trust, false)`). `DG_TLS_TRUST_FILE_ONLY` restricts trust strictly to `tls_ca_file` (`SecTrustSetAnchorCertificatesOnly(trust, true)`). |
| DNS | `dns_servers = NULL` works on iOS (CORE-039): the core reads the default resolver through libresolv (`res_getservers`) and re-reads it on `dg_engine_handle_network_change` (call it from `NWPathMonitor` path updates, FR-IOS-008). |
| Background limits | Apps are suspended shortly after backgrounding; sockets are not kept alive for VoIP. No background `voip` socket mode is relied on. |

### 1.1 Audio session with CallKit (CORE-039)

Rule: audio I/O may only start after CallKit's `provider(_:didActivate:)` and must stop at
`provider(_:didDeactivate:)`. Starting the audio unit earlier fails or yields silence; holding it after deactivation
breaks other apps' audio. The core therefore never opens the real device on its own in
`DG_AUDIO_SESSION_APP_CONTROLLED` mode; SIP and RTP never depend on the session (they run on the core's internal
clock, exactly as during a slow device open, `media-engine.md` 6a/6b).

**What PJSIP's iOS backend does with AVAudioSession** (pjproject 2.17, `pjmedia/src/pjmedia-audiodev/coreaudio_dev.m`,
compiled for iOS when `TARGET_OS_IPHONE`, lines 27-31):
- `SETUP_AV_AUDIO_SESSION` is hard-wired to `0` on iOS (line 66, comment: "let the application setup and manage its
  own audio session" for CallKit) and `USE_AUDIO_SESSION_API` to `0` (line 60). So PJSIP never sets the category or
  mode (the `setCategory:PlayAndRecord` / `setMode:VoiceChat` block at lines 356-382 is compiled out), installs no
  interruption or route-change listener (lines 198-201, 1192-1311 compiled out) and never deactivates the session
  (the `setActive:NO` at lines 2279-2290 is compiled out). These are `#define`s inside the `.m` file, not
  `config_site.h` options: nothing to configure, and nothing in our build turns them back on.
- It does call `[AVAudioSession setActive:YES]` itself in `ca_stream_start` (lines 2218-2222, unconditionally on
  iOS, failure only logged). With APP_CONTROLLED that happens only after `didActivate`, when the session is already
  active, so the call is a no-op and does not fight CallKit. In AUTOMATIC mode it would activate the session before
  CallKit does -- one reason iOS apps must use APP_CONTROLLED.
- One device, "iPhone IO device" (lines 289-330), a RemoteIO or VoiceProcessingIO unit (VPIO when echo cancellation
  is on, which gives the hardware AEC; `PJMEDIA_AUD_DEV_CAP_EC`). `ca_factory_refresh` does nothing on iOS (lines
  430-434): the device list never changes, routing follows the AVAudioSession route.
- The `pjmedia_aud_dev_cap` route capabilities (`PJMEDIA_AUD_DEV_CAP_INPUT_ROUTE/OUTPUT_ROUTE`) exist only with
  `USE_AUDIO_SESSION_API` (lines 312-315), i.e. not on iOS: speaker/receiver selection is done by the app with
  `AVAudioSession.overrideOutputAudioPort` or the CallKit UI, never through the core.
- Build: PJSIP's `configure-iphone` (`aconfigure.ac` `*-apple-darwin_ios*`) selects `coreaudio_dev.o` and links
  CoreAudio, CoreFoundation, AudioToolbox, CFNetwork, UIKit and AVFoundation. `PJMEDIA_AUDIO_DEV_HAS_COREAUDIO` is
  0 in `pjmedia-audiodev/config.h` and only 1 through the configure/`PJ_CONFIG_IPHONE` path, so an iOS build that
  does not use `configure-iphone` must define it (build agent: see CORE-039 report).

**Call sequence an iOS app follows.**

| Moment | App does | Core |
|---|---|---|
| Launch | `dg_engine_create` with `audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED`, `null_audio = 0`. Request record permission (`AVAudioApplication.requestRecordPermission`) before the first call. | Session inactive. |
| Outgoing call | `CXStartCallAction` via `CXCallController`; in `provider(_:perform: CXStartCallAction)` configure the session (`setCategory(.playAndRecord, mode: .voiceChat, options: [.allowBluetooth...])`, do NOT activate it), call `dg_call_make`, `action.fulfill()`; report `reportOutgoingCall(startedConnectingAt:)`/`connectedAt:` from `DG_EVENT_CALL_STATE`. | Call starts at once; `DG_EVENT_AUDIO_STATE` WAITING_FOR_SESSION. RTP flows on the internal clock. |
| Incoming call | `reportNewIncomingCall` on INCOMING; in `provider(_:perform: CXAnswerCallAction)` configure the session (same category/mode), call `dg_call_answer`, `action.fulfill()`. | WAITING_FOR_SESSION. |
| `provider(_:didActivate:)` | `dg_audio_session_set_active(engine, 1)` | OPENING -> OPEN off the engine thread (or FAILED with a reason). |
| `provider(_:didDeactivate:)` | `dg_audio_session_set_active(engine, 0)` | Device detached at once and destroyed off-thread; calls continue; WAITING_FOR_SESSION if a call still needs audio, else nothing / CLOSED. |
| Call ends | `CXEndCallAction` -> `dg_call_hangup`; CallKit then deactivates the session -> `set_active(0)`. | Device closes ~1 s after the last call (CLOSED) or at `set_active(0)`, whichever comes first. |
| Hold (`CXSetHeldCallAction`) | `dg_call_set_hold`. CallKit may deactivate the session when no call is unheld: forward it as above. | Held calls stay held across any `set_active(0/1)`; the core never re-INVITEs because of the session. |
| Interruption began (`AVAudioSession.interruptionNotification`, `.began`) | For CallKit calls the system usually also sends `didDeactivate`; if not, call `set_active(0)`. | As deactivation. |
| Interruption ended (`.ended`) | CallKit sends `didActivate` again when it reactivates the session -> `set_active(1)`. If the app reactivates itself (`shouldResume`), `setActive(true)` then `set_active(1)`. | Audio resumes for calls that are still active (a new device open). |
| Route change (`routeChangeNotification`) | Usually nothing: the RemoteIO/VPIO unit follows the route. Restart with `set_active(0)` + `set_active(1)` only when audio stopped (e.g. `.categoryChange`, a sample-rate change of a Bluetooth HFP route that leaves the unit silent). `dg_audio_refresh_devices` is NOT useful on iOS (fixed single device). | Restart = close + reopen off-thread; the call is unaffected meanwhile. |
| `mediaServicesWereResetNotification` | Reconfigure the session, then `set_active(0)` + `set_active(1)` (the old audio unit is dead). | Fresh device. |
| Network path change (`NWPathMonitor`) | `dg_engine_handle_network_change` | Re-reads DNS (libresolv), re-registers, re-INVITEs calls. |

The app shows "connecting audio..." while WAITING_FOR_SESSION/OPENING and an error only on FAILED.

### iOS without push (ADR 0007 default)

| Situation | Result |
|---|---|
| App foreground, registered | Incoming and outgoing calls work |
| App backgrounded, call active | Call audio continues while the audio session is active (background audio mode `audio`); signalling socket may remain until suspension; limits not guaranteed |
| App backgrounded, idle | Registration lapses; incoming calls missed |
| App terminated | Incoming calls missed |
| Network change in foreground | `dg_engine_handle_network_change` re-registers |

## 2. Android

| Topic | Options |
|---|---|
| Telecom integration | **Open choice**, not decided (MOB-1). Option A: self-managed `ConnectionService` (`PhoneAccount` with `CAPABILITY_SELF_MANAGED`) via `TelecomManager`. Option B: `androidx.core:core-telecom` Jetpack library (`CallsManager`). |
| Option A trade-offs | Mature, available on all supported API levels; more boilerplate; manual audio route/focus handling |
| Option B trade-offs | Less code, handles foreground-service tie-in and audio endpoints; newer library with narrower OS-version support and API churn; version floor must be confirmed |
| Foreground service | A foreground service keeps the registration alive in the opt-in mode (ADR 0007). Type (`phoneCall`, `microphone`, `connectedDevice`, `remoteMessaging` etc.) and the exact permission set differ by Android version (Android 14+ requires a declared `foregroundServiceType` and matching `FOREGROUND_SERVICE_*` permission; `phoneCall` type requires `MANAGE_OWN_CALLS`; `microphone` requires `RECORD_AUDIO` granted); selection is open (MOB-2). |
| Other permissions | `RECORD_AUDIO`, `POST_NOTIFICATIONS` (Android 13+), `USE_FULL_SCREEN_INTENT` (incoming call UI; Android 14+ restrictions), `READ_PHONE_STATE` not assumed. Battery-optimisation exemption request is a user decision, not auto-requested. |
| Doze / App Standby | Network access is deferred in Doze; a foreground service lowers but does not remove limits; high-priority FCM messages can wake the app for a short window. Exact behaviour varies by OEM. |
| FCM | Optional: high-priority data message wakes the app, which then registers and receives the INVITE. Needs a push gateway or PBX support (ADR 0007). Token via planned `pn-*` hooks. |
| JNI | Event thread attached to the JVM once; PJSIP threads never call Java (`threading-model.md`). |

## 3. Registration strategy per app state

| State | iOS (no push) | iOS (push available) | Android (foreground service opt-in) | Android (FCM available) |
|---|---|---|---|---|
| Foreground | Registered | Registered | Registered | Registered |
| Background | Not guaranteed; unregister on suspend is open (MOB-3) | Registration refreshed on wake | Registered via service | Unregistered or kept per policy (MOB-4) |
| Terminated | Not registered | Push wakes app, register, answer via CallKit | Service stopped: not registered | FCM wakes app |
| Network change | Re-register (foreground only) | Same | `handle_network_change` | Same |
| Refresh interval | Open (MOB-5): trade-off between keep-alive and battery | | | |

## 4. Explicit limitations (ADR 0007)

| Limitation | Platform | Consequence |
|---|---|---|
| Incoming calls in the background/terminated state need a push gateway or an RFC 8599 PBX with our APNs key | iOS | With a generic SIP provider, calls are received only while foregrounded |
| No hosted push infrastructure is provided; running one needs owner approval | both | Self-hosting or no push |
| Foreground-service mode costs battery and shows a persistent notification | Android | Opt-in only; off by default |
| Doze and OEM task killers can interrupt registration | Android | Delayed or missed calls possible |
| App Store distribution of a GPL PJSIP build unresolved (ADR 0005, R-01) | iOS | Blocks M12 for iOS only |
| CallKit/Telecom APIs are app-layer; core exposes no equivalent | both | Each app maintains a state mapping layer |
| Not usable as a default dialer | both | Out of scope |

## 5. App/core boundary on mobile

| Concern | App | Core |
|---|---|---|
| Push registration with OS, token acquisition | yes | no |
| Token placed in Contact (`pn-*`) | passes to core | adds parameters |
| Call UI (CallKit/Telecom) | yes | emits events only |
| Audio session / focus | yes | opens device when told |
| Network-change detection | yes | reacts to `handle_network_change` |
| Wake handling (start engine, add account, register, answer) | yes | executes commands |

Cold start on push: the engine, account (password from secure store) and registration must complete fast enough
to answer; target latency and whether the INVITE is still alive (gateway behaviour) are open (MOB-6).

## Open questions

| ID | Question |
|---|---|
| MOB-1 | Android Telecom: self-managed ConnectionService vs core-telecom Jetpack library, and minimum API level. |
| MOB-2 | Foreground service type(s) and permission set per Android version. |
| MOB-3 | iOS: unregister on backgrounding vs let registration lapse. |
| MOB-4 | Android: keep registration alongside FCM or unregister when backgrounded. |
| MOB-5 | Registration/keep-alive refresh intervals on mobile. |
| MOB-6 | Cold-start-on-push timing and gateway behaviour for pending INVITEs. |
| MOB-7 | Push gateway infrastructure choice (ADR 0007, owner decision). |
| MOB-8 | ABI shape of push-token and audio-session-active hooks. |

## Gateway contract for the app

Push gateway of ADR 0014 (`infrastructure/push-gateway`, PUSH-001). Verified against a local provider and a
local APNs stand-in only; real APNs/PushKit/CallKit behaviour is unverified.

| Item | Contract |
|---|---|
| Connection | SIP over TLS to the gateway (`PUBLIC_ADDRESS:PUBLIC_TLS_PORT`), SRTP (SDES) mandatory; plain UDP/TCP is not offered. One registration for incoming and outgoing calls. |
| TLS trust | The app embeds `infrastructure/push-gateway/certs/ca/ca.crt` (private CA made by `gen-cert.sh`) and uses `DG_TLS_TRUST_FILE_ONLY` until CORE-040. |
| Credentials | Gateway-only `PHONE_USERNAME`/`PHONE_PASSWORD`, not the provider account. |
| Token registration | RFC 8599 parameters in the **Contact URI** of every REGISTER: `;pn-provider=apns;pn-param=<TeamID>.<bundle id>.voip;pn-prid=<PushKit token, hex>`. The gateway reads them from the stored contact (Asterisk keeps URI parameters; AMI `ContactStatus` event) and persists the token beyond the registration's expiry. A REGISTER without `pn-prid` keeps the stored token; a wrong `pn-param` or a non-TLS contact is ignored. Core: `dg_account_config.push_*` (PUSH-002, answers MOB-8). |
| Call token in the core | `dg_event.push_token` on `DG_EVENT_CALL_STATE` of the incoming call (PUSH-002): the INVITE's `X-Dringg-Call-Token`, lower-case UUID, NULL when missing/duplicated/malformed. |
| Push payload | JSON with exactly `caller_name`, `caller_number`, `call_token` (UUID), `ts` (unix seconds). APNs headers: `apns-push-type: voip`, `apns-topic: <bundle id>.voip`, `apns-priority: 10`, `apns-expiration` now+30 s, `apns-id` = `call_token`. |
| Matching | The INVITE to the phone carries `X-Dringg-Call-Token: <call_token>`. |
| De-dup rule | The gateway pushes for **every** incoming call, also when the phone is registered (a registered contact does not prove the app is awake) and then rings any reachable contact at once. The app uses `call_token` as the CallKit UUID: the first of push or INVITE reports the call; the second report with the same UUID is a no-op (CallKit rejects a duplicate UUID; to be confirmed on a device), so every push maps to a reported call and the user sees one call. |
| Timing budget | Push leaves < 1 s after the provider's INVITE (0.2-0.3 s measured locally). The gateway keeps the caller ringing and waits up to `PUSH_WAIT_SECONDS` (default 15 s) for a reachable contact, then rings up to `RING_TIMEOUT_SECONDS` (45 s); no registration in time: 480 upstream. The app should register within ~5 s of the push and end its CallKit call as failed when no matching INVITE arrived ~10 s after the push (also covers a caller who hung up before the phone registered: no INVITE is sent then). |
| Liveness | The gateway pings the contact with OPTIONS every `PHONE_QUALIFY_SECONDS` (30 s); a suspended app that does not answer is treated as unreachable, so calls take the push path. Unregistering when backgrounded is allowed and keeps the token (answers MOB-3/MOB-6 for the gateway case). |

### PUSH-002 status (2026-11-14)

What is implemented and how it was verified:

| Part | Where | Verified by |
|---|---|---|
| `pn-*` REGISTER Contact parameters, strict validation | core (`dg_account_config.push_*`) | unit tables; SIPp registrar: first REGISTER, user re-registration (incl. the unregister), after PJSUA's NAT Contact rewrite (`registrar_nat.xml`), after `dg_engine_handle_network_change`; outgoing INVITE Contact carries none (`core/tests/test_push.cpp`) |
| `X-Dringg-Call-Token` -> `dg_event.push_token` | core | SIPp UAC: valid, upper case, missing, malformed (6 forms), oversized (2), duplicated (2) |
| End to end through the gateway with the core as the phone | `dringg-cli` (`pn-provider/pn-param/pn-prid` options, `push_token` in `call_state`) | push gateway suite scenario `p`: the gateway stores the token from the core's REGISTER, the push's `call_token` equals the token the core reports, asleep and registered |
| Push <-> INVITE matching rules | `apple-shared` `PushCallMachine` (pure) | unit tests: push-then-INVITE, INVITE-then-push, push only (timeout), answer before INVITE, decline before INVITE, overlapping pushes, duplicate push, malformed payload, push for an ended call, CallKit refusing the push call |
| CallKit wiring (synchronous report, bind, remembered answer/decline, timeout end) | iOS `CallKitCoordinator.handlePush` | unit tests with fake CallKit (`PushCallKitTests`) |
| PushKit token -> push parameters, re-register on change, clear on invalidation | iOS `VoIPPushSource`, `BackgroundCallsController`, `AppStore.setPushParameters` | store tests (re-add with the new token, cleared on nil); PushKit itself not exercised |
| Gateway CA as the only TLS anchor (`DG_TLS_TRUST_FILE_ONLY`) | iOS `IOSEngineSetup` | simulator tests: engine starts with TLS from a PEM file; an unusable file starts without TLS with the reason |

Constants: INVITE budget `PushCallMachine.inviteBudget` = 12 s after the push (the gateway waits 15 s); a push
without a valid call token is shown as "Unknown caller" and ended as failed after 1 s. A push makes the app call
`dg_engine_handle_network_change` (forced re-registration: a registration the core still believes alive may have
lapsed while suspended) or start the engine.

**Unverified (needs the owner's iPhone, a paid team and real APNs):** PushKit token delivery and `pn-param` with the
real Team ID; VoIP push delivery from APNs sandbox to a locked phone with the app not running; that CallKit shows the
call within the PushKit callback on a cold launch; CallKit's `callUUIDAlreadyExists` answer for the duplicate report
(INVITE first) and that it leads to no second ringing; answering on the lock screen before the INVITE (audio session
activation before the engine call exists, then `dg_audio_session_set_active` re-sent when the engine starts); the real
push-to-INVITE delay; behaviour under Low Power Mode / Focus. The owner's manual test script is in `apps/ios/README.md`
("Background calls trial").
