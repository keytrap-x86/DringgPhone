# ADR 0007 — Mobile background incoming calls depend on push; the gateway is optional and external
Status: accepted (2026-11-13); iOS infrastructure choice **open**; Android invitation-only gateway deployed 2026-11-16, synthetic cold-process SIP/FCM verified; external-provider/physical validation open

**Context.** iOS suspends apps and forbids long-lived background sockets for VoIP; incoming calls while backgrounded require a PushKit VoIP push, which only a server holding our APNs credentials can send. A generic SIP provider cannot do this. Android permits a foreground service holding a registration (battery/Doze cost) and optionally FCM.

**Decision.** The core exposes push-token/registration hooks (RFC 8599 `pn-*` Contact parameters) but contains no push infrastructure. Out of the box: iOS receives calls only while foregrounded; Android receives calls through an opt-in foreground service. Background delivery on iOS requires either a PBX that implements RFC 8599 with our app's APNs key or a self-hosted push gateway. Running any hosted gateway is paid infrastructure and needs owner approval.

**Consequences.** Honest, documented limitation for "universal SIP" on iOS. Default Android builds have no proprietary cloud runtime; the optional hosted path depends on Google FCM and the selected gateway.

## Android implementation amendment (2026-11-16)

Android now has the opt-in registration service in `apps/android/app/.../telecom/BackgroundCallingService.kt`.
Settings > Incoming calls > Receive calls in the background is off by default; enabling it requires visible
notifications. The service shares the process's `AppContainer`, promotes itself before asynchronous engine startup,
survives removal of the activity task (`stopWithTask=false`), and requests sticky recovery after system reclamation.
Android Force stop and the system task manager's Stop require reopening the app. Service-only operation has no
boot or alarm restart; the optional FCM reboot/unlock path has not been executed.

Persistent SIP registration while awaiting calls uses `specialUse`, with a declared manifest subtype explaining
the user-enabled non-push SIP use case. The `phoneCall` type describes ongoing calls using Telecom/ConnectionService
and is not used to model idle SIP registration. The service and notification action receiver are non-exported;
declines are explicit, immutable, session-scoped PendingIntents dispatched through the serial engine queue.
Incoming CallStyle notifications open a restricted call screen with Answer/Decline. Optional full-screen access enables lock-screen presentation; Android may use a call banner while the device is in use. The service delegates ringing to the system notification channel and suppresses the process MediaPlayer; foreground operation without the service retains that single player. A visible, permitted Answer obtains microphone foreground-service capability before serial native Answer. Telecom remains separate work. Focused JVM/lint/build and nine isolated Android screen/service checks passed; audible media, automatic locked-screen launch and physical-device behavior still require executed evidence.

A partial wake lock is renewed with a bounded timeout while enabled accounts or live calls need it. This costs
battery and does not exempt the app from Doze networking restrictions. The UI explains this and links to system
battery optimization settings. No automatic battery-policy change is introduced. OEM,
deep-sleep and physical-audio behavior require executed device evidence; current results are tracked in
[`docs/ANDROID_BACKGROUND_CALLS.md`](../../ANDROID_BACKGROUND_CALLS.md).

The user subsequently selected a separate Firebase project (`dringgphone`) and an invitation-only DringgPhone-hosted
gateway at `phone.dringg.com`. Optional FCM builds, explicit provider enrollment, encrypted token/
credential storage and gateway source now exist. Current-token server acknowledgement gates provider upload;
unknown routing state fails closed and remote revocation precedes local cleanup. Default builds retain no Google
runtime dependency. The user authorized public DNS, sender credentials and gateway rollout; the invitation-only
service is now deployed with verified HTTPS/SIP TLS and source-specific network isolation. A real zero-account FCM
fixture proved server send → cold Android process/service without an Activity, no phantom call and 30.1-second lease
expiry, followed by precise cleanup. The endpoint-readiness image is deployed and the corrected proxy APKs installed;
final synthetic SIPv8 passed ordinary process death → real AGI/FCM → TLS registration → native incoming SIP/180,
one phone leg without recovery through its first Ended event, caller cancellation/retraction, lease expiry and exact
cleanup. A later wake-only recovery was outside that call. The earlier orphan after a mid-incoming transport reset
was reproduced and fixed; its v5 trigger was not uniquely attributed to a path or wake source. External-provider
INVITEs, audible ringing/media and physical Doze behavior remain unverified. One explicitly approved single-use
24-hour invitation was issued for manual emulator enrollment; issuance alone adds no call-verification evidence.
This does not override Android's explicit Force stop behavior.

The next source revision removes invitation entry from the Android user flow: explicit consent for a saved SIP account automatically establishes installation-key-bound access. It does not add a person account, email login, app attestation or account-recovery claim. Routing and availability are separate. A hosted Off intent survives restart, unregisters locally before remote pause, retains its route on failure, and never becomes an implicit online direct registration. Provider status is a separate safe observation; native phone registration alone cannot establish upstream reachability. This revision passed 113 app JVM tests, lint/debug build, real Android Keystore interoperability and nine public HTTPS enrollment checks on the deployed schema5 backend. Real-provider hosted routing/media remains a separate user opt-in field gate in the Android record.

Current handoff: **113/113 app JVM tests**, zero-warning/error lint and debug build passed. Native FCM debug APK
SHA256 `aa6db40e8dc7b7a19e9a81b14436fbcd25d21fbd64555a722cab01e322ebc313`; backend image
`3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` is deployed. Nine public automatic-enrollment/
revocation smoke checks passed with exact cleanup. The final APK was installed with `-r` on emulator-5554 with
unchanged UID and preserved data, then launched. Real-provider hosted routing/media and physical-hardware behavior
remain unverified; provider credentials still require the user’s explicit account enable/test.
