# Mobile lifecycle

Design document for iOS and Android. Governing decision: ADR 0007 (push gateway optional, external, infrastructure
choice open). OS behaviour is described from design-time knowledge of the platform APIs and must be re-checked
against current Apple/Android documentation before implementation. Nothing is implemented or tested.

## 1. iOS

| Topic | Design |
|---|---|
| CallKit | App reports incoming calls via `CXProvider.reportNewIncomingCall`; outgoing and user actions via `CXCallController`/`CXTransaction`. CallKit actions (answer, end, hold, mute, DTMF) are translated by the app into `dg_call_*` calls. Core has no CallKit knowledge. |
| PushKit | VoIP push (`PKPushRegistry`) wakes the app; the app must report a CallKit call immediately on every VoIP push (OS policy; failing leads to push delivery being throttled). Requires APNs credentials held by a server (ADR 0007). |
| Push token | App obtains the PushKit token and hands it to the core through the planned `pn-*` hooks (RFC 8599, ADR 0007). Hook is not in the header. |
| AVAudioSession order | 1) configure category `playAndRecord`, mode `voiceChat` (or `videoChat`-free) before call; 2) wait for CallKit `provider(_:didActivate:)`; 3) only then tell the core to start the sound device (ABI hook "M9", `threading-model.md`, not yet defined); 4) on `didDeactivate` stop the device. The core must not activate the session itself. |
| Interruptions | `AVAudioSession.interruptionNotification` and route changes handled by the app; core is told to stop/restart the device. |
| Background limits | Apps are suspended shortly after backgrounding; sockets are not kept alive for VoIP. No background `voip` socket mode is relied on. |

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
