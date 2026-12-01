# Dringg Phone for iOS

UIKit app (ADR 0012), programmatic UI, UIScene lifecycle, iOS 17+, iPhone only, portrait only. Swift 6 language mode, no
third-party code. Bundle id `org.dringg.phone.ios`. Behaviour comes from the shared package `apps/apple-shared`
(`DringgAppCore`, `DringgAppleServices`); the SIP core comes from `bindings/swift` (`DringgKit`) and
`build/apple/DringgCore.xcframework`. Text is English and French.

## Structure

| Path | What |
|---|---|
| `DringgPhone.xcodeproj` | Hand-written project: ONE app target `DringgPhone` with `main.swift`, `Info.plist`, `Assets.xcassets` (placeholder icon, accent colour = token `accent`, launch colour = token `bg`) and the local package as its only dependency. `DEVELOPMENT_TEAM` is empty, `CODE_SIGN_STYLE = Automatic`. Entitlements `DringgPhone/DringgPhone.entitlements`: only `aps-environment = development` (Push Notifications). Info.plist: `UIBackgroundModes` `audio` + `voip`, and `AppIdentifierPrefix = $(AppIdentifierPrefix)` so the app reads its Team ID at run time (push `pn-param`). The Xcode target copies `assets/audio/ringtone.wav` into the main app bundle. |
| `DringgPhone/` | `main.swift` (`UIApplicationMain` with `DringgPhoneIOSKit.AppDelegate`), `Info.plist`, assets, `InfoPlist.xcstrings`. |
| `DringgPhoneIOS/` | Swift package, library `DringgPhoneIOSKit` = ALL app code, and its unit tests. |
| `.../App` | `AppDelegate`/`SceneDelegate`, `AppEnvironment` (composition root), `RootViewController` (tabs, call screen, return bar, error alerts), `ObservationLoop`, `LaunchConfiguration`. |
| `.../Engine` | `IOSEngineClient` (EngineClient + `setAudioSessionActive` + reject with status), `IOSEngineSetup` (configuration, factory, database folder protection). |
| `.../CallKit` | `CallKitCoordinator` (the contract), protocols + value types (`CallKitTypes`), `SystemCallKit` (CXProvider/CXCallController adapters), `StoreCallIntents`. |
| `.../Audio` | `AudioSessionCoordinator`, `SystemAudioSession` (AVAudioSession + notifications), `AudioApplicationMicrophonePermission`. |
| `.../Push` | `VoIPPushSource` (PKPushRegistry .voIP), `BackgroundCallsController` (gateway settings, Keychain password, CA file, PushKit token to push parameters of the gateway account, status), `GatewayCAFile`. Rules: `apple-shared` `PushCallMachine`, executed by `CallKitCoordinator.handlePush`. |
| `.../Lifecycle`, `.../Links` | `ForegroundWakeSource` (re-register on return), `DialLink` (sip:/sips:/tel: to keypad text). |
| `.../Screens`, `.../DesignSystem` | Keypad, Contacts, Recents, Settings + account form, call screen (+ transfer sheet, call rows); UIColor/UIFont from the shared tokens, state badge, notice, round buttons. |
| `.../Autopilot` | SIMULATOR-ONLY: end-to-end script, `LoopbackCallKit`, screenshot scenes. |
| `Scripts/` | `build.sh`, `autopilot.sh`, `screenshots.sh`. |

The pbxproj is written by hand on purpose: one target, a local package reference (`DringgPhoneIOS`) and a product
dependency. New source files go into the package, never into the project. Xcode may re-save the project in its own format.

**Observation pattern (UIKit + `@Observable`).** iOS 17 has no automatic observation tracking in UIKit, so every view
controller uses `observation = ObservationLoop { [weak self] in self?.render() }`. `render()` reads the shared models
(`AppStore`, `DialPadModel`, `HistoryModel`, `TransferSheetModel`, `AppNavigation`, `MicrophoneStatus`,
`AudioSessionCoordinator`) and sets the views from display models (idempotent). The loop runs `render` inside
`withObservationTracking`; a change schedules one re-render on the main actor. Timers only refresh durations. No logic in
view controllers: they render shared presentations and call intents.

**Composition root (`AppEnvironment`).**
- Engine: `audioSessionMode = .appControlled`. TLS only when the push gateway's CA certificate is installed (Settings > Background calls): then `enableTLS`, `DG_TLS_TRUST_FILE_ONLY` and that PEM file as the ONLY trust anchors, read when the engine is created (a newly installed certificate applies from the next launch). Without it TLS is off with the reason shown in the account form; an unusable file starts the engine without TLS and says why; verification is never switched off. DNS servers are empty (the core reads them through libresolv). Database `<Application Support>/DringgPhone.ios/dringg.sqlite` in a folder with file protection `completeUntilFirstUserAuthentication`. A database the core refuses is left untouched and the engine runs without history (Settings shows why).
- Store: shared `AppStore` with `KeychainSecretStore` (service `org.dringg.phone.ios.sip`, items `AfterFirstUnlockThisDeviceOnly`) and `AVAudioApplication` microphone permission (asked before the first call is placed or answered, never at launch).
- Network: shared `NetworkMonitor` with `SystemPathSource` (NWPathMonitor) and `ForegroundWakeSource`: path changes and every return to the foreground call `handleNetworkChange` (coalesced, re-register).
- iOS suspends the app without a call and the registration lapses; without Background calls, calls arriving meanwhile are not received (Settings > "About incoming calls" says so). With a call, CallKit + the `audio` background mode keep the app running. No local notifications (CallKit shows incoming calls).

## Behaviour notes

- Accounts: add/edit/delete, Keychain, core database, swipe Turn Off/On; form rules shared through `AccountForm` (limits, SRTP opt-in).
- TLS only with the push gateway's CA (no iOS system trust store in the core).
- Call card (state, duration, SRTP lock, codec), mute, hold, DTMF, multi-call rows (Switch/Hold/End, call waiting) and blind transfer with progress all go through CallKit. No attended transfer or conference (not in the core).
- No audio device pickers: the speaker button switches receiver/loudspeaker, and becomes the system route picker when a headset/Bluetooth route exists.
- History: rows, call back, delete, clear; the Recents tab badges missed calls. No notifications, menu bar or dock badge.
- `sip:`/`sips:` links pre-fill the keypad (iOS keeps `tel:` for the Phone app); nothing is dialled automatically.
- Appearance System/Light/Dark.
- Background incoming calls only through your own push gateway (below).

**Contacts** is a tab beside Keypad, Recents and Settings: local contacts (name, phone/SIP address, optional email and notes), search, copy, direct call (the Keypad's selected registered account or its first-registered fallback, through CallKit and the microphone prompt; failures stay visible in Contacts), confirmed delete. Import CSV and Export CSV use the system Files picker; no Contacts permission. UTF-8 CSV `name,address,email,notes` (`phone`/`number` aliases; quoted commas, multiline notes, CRLF, BOM). Import skips duplicate destinations and reports counts; an invalid record rejects the whole import. Limits: 5 MiB, 10,000 contacts, 64 columns. Contacts are stored in the private, file-protected `contacts.csv` beside the database; failed loads disable writes and offer Reload contacts. Exported CSV preserves values as text (import as text columns in spreadsheets). Availability (Available, Busy, Away, Offline, Unknown; English/French/VoiceOver) comes only from the contact's SIP presence notifications for the first 64 filtered contacts while Contacts is visible; it is transient and never saved or exported. Tests: `ContactsTests`, `FileContactsRepositoryTests`, `PresenceTests`, `ContactPresenceTests`, fixtures in `tests/fixtures/contacts`. Rebuild `build/apple/DringgCore.xcframework` with `scripts/build-core-apple.sh` first so it includes the presence ABI.

**Move to device and Pick up** (shared `DringgAppCore/Handoff`, see `apps/apple-shared/README.md`). The call screen's Move
(under Transfer, shown only when the account has valid parking settings in its account form) parks the call at the provider and
rings the account's other devices; the status banner sits above the tabs (and on the call screen while it is up) because the
parked call's screen closes. Retrieve, takeover and pickup calls are CallKit outgoing calls whose handle, caller name and system
Recents entry are the original party ("Picked up from <name>" for a pickup, "Unknown caller" with a generic handle when the
gateway gave no name or number), never the slot or the code; the app's own Recents tab (core history) still shows the dialled
string, and calling back from it dials it, as on desktop. Contacts shows Pick up while a contact rings and the
subscription account has a pickup code. As a target, iOS only offers a takeover while the app is in the foreground (the realtime
sync is suspended in the background; no CallKit report, no ringtone). As a source, a background task keeps the sync running for
the live handoff (about 25 s); when less than 6 s of background time is left the offer is withdrawn first, the task ends once
the cancel is answered (at most 3.5 s later), and the outcome says the app was stopped.

**Incoming ringtone.** CallKit uses `ringtone.wav` (selected by `SystemCallProvider.configuration()`, also for push-reported calls). CallKit controls repetition, silent mode/Focus and stopping; the app starts no second audio player.

## CallKit and audio contract

Every call action goes through CallKit, including the app's own buttons: the UI asks `CallKitCoordinator`, which requests a
`CXTransaction`; CallKit performs it on `CXProviderDelegate`; only then is the engine asked through the store's intents.
- Provider: `supportsVideo = false`, `maximumCallGroups = 4` (core limit), `maximumCallsPerCallGroup = 1`, handle types generic + phone number, `includesCallsInRecents = true` (a call started from system Recents opens the app with the number pre-filled).
- Outgoing: `CXStartCallAction`, category `.playAndRecord`/mode `.voiceChat`/`.allowBluetoothHFP` set, session NOT activated, `placeCall`, fulfil (failures shown inline), `startedConnecting`, then `connected` + caller update.
- Incoming (foreground): a ringing core call is reported once with `reportNewIncomingCall`. If CallKit refuses it the core call is rejected: Do Not Disturb/unknown/unentitled 480, blocked 603, too many calls 486. Answer = `CXAnswerCallAction`; decline/hang up = `CXEndCallAction`.
- End reasons when the core ended the call (never reported when the end came through CallKit): unanswered incoming: 200 answeredElsewhere, 600/603 declinedElsewhere, else unanswered; connected: 408 or any error status failed, else remoteEnded; outgoing never connected: 486/600/603 remoteEnded, 408/480/487 unanswered, other/no status failed.
- Hold: the core holds other calls itself and never resumes anything. When CallKit's held state differs from the core's, the coordinator requests a "sync" `CXSetHeldCallAction` fulfilled WITHOUT calling the engine. A user hold/resume goes to the engine; no sync is made until the core's media event confirms it (max 10 s).
- Mute = `CXSetMutedCallAction`, DTMF = `CXPlayDTMFCallAction`.
- `provider(_:didActivate:)` calls `Engine.setAudioSessionActive(true)`, `didDeactivate` calls `(false)`, strictly in order. Interruption began: engine false; ended with `shouldResume` while CallKit holds the session and calls are live: `setActive(true)` + engine true (else wait for `didActivate`). Route change: nothing, except a category change while active (engine false/true). Media services reset: reconfigure + engine false/true. `providerDidReset`: every live call hung up, mapping cleared, engine false. A timed-out start/answer ends the core call.
- Speaker: `overrideOutputAudioPort(.speaker/.none)`; disabled (with a reason) under null audio.
- Calls are mapped CallKit UUID <-> core call id in the coordinator; events for a call id may arrive after `makeCall` returned.

## Background calls (push gateway, ADR 0014 phase 1)

Settings > Background calls, OFF by default. Fields: gateway address (`host` or `host:port`, default 5061 = the gateway's
`PUBLIC_ADDRESS:PUBLIC_TLS_PORT`), username and password (the gateway-only `PHONE_USERNAME`/`PHONE_PASSWORD`, not the
provider account; the password goes to the Keychain), the gateway's CA certificate (`infrastructure/push-gateway/certs/ca/ca.crt`,
imported from Files or pasted as PEM; only certificate blocks are stored, as `<Application Support>/DringgPhone.ios/gateway-ca.pem`),
and status lines (push token, gateway registration, last push, last push-to-INVITE delay).

Enabling it adds ONE ordinary account, "Background calls (gateway)" (TLS, SRTP mandatory), carrying this iPhone's push
parameters (`pn-provider=apns`, `pn-param=<Team ID>.<bundle id>.voip`, `pn-prid=<VoIP token hex>`) in every REGISTER. It does
NOT replace or re-route any other account; an account registering directly at the same provider keeps doing so (turn it off
yourself if the phone should not ring twice). The Team ID is read at run time from `AppIdentifierPrefix`; nothing in the
repository contains it.

**Push handling** (`CallKitCoordinator.handlePush`, rules in `PushCallMachine`): every VoIP push is reported to CallKit
synchronously inside the PushKit callback, with the payload's `call_token` as CallKit UUID and the payload's caller (a
payload without a valid token is reported as "Unknown caller" and ended as failed 1 s later). Then the engine is started
(cold launch) or every account re-registers. The INVITE whose `push_token` equals the UUID binds to the reported call. If
the INVITE comes first, it is reported with the token as UUID and the later push counts CallKit's "already exists" as
success. Answer before the INVITE is fulfilled at once and applied when it arrives; decline before it rejects the INVITE on
arrival. No INVITE 12 s after the push (`PushCallMachine.inviteBudget`) ends the CallKit call (`.unanswered`, or `.failed` if
answered) and the reason shows in Diagnostics. A new PushKit token re-adds the gateway account; an invalidated token clears
the parameters.

**Setup (owner steps).**
1. Gateway: set up and start `infrastructure/push-gateway` as its README says (your own `gateway.env`, APNs key, `gen-cert.sh`). The phone must reach `PUBLIC_ADDRESS:PUBLIC_TLS_PORT`.
2. Xcode: open `apps/ios/DringgPhone.xcodeproj`, target DringgPhone > Signing & Capabilities: choose your Team (do not commit a team id), check "Push Notifications" and that Background Modes shows Audio and Voice over IP. The bundle id must equal the gateway's `APNS_BUNDLE_ID` (topic `<bundle id>.voip`).
3. `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer pnpm build:core:apps`, then Run (Debug) on the iPhone. Debug builds use the APNs sandbox: the gateway needs `APNS_ENVIRONMENT=sandbox`.
4. Copy `ca.crt` to the iPhone (AirDrop to Files). In the app: Settings > Background calls > Import ca.crt (or Paste PEM). Quit the app and open it again (TLS uses the certificate from the next start).
5. Settings > Background calls: switch on, enter address, `PHONE_USERNAME`, `PHONE_PASSWORD`, Save. Push token Yes and Gateway registration Registered are expected. `dg-admin token-suffix` on the gateway shows the token's last 6 characters (Diagnostics shows it only truncated).
6. Check: foreground call (one CallKit call rings, SRTP lock); locked phone after 1 minute (call screen, answer on the lock screen, Diagnostics > Push shows "Push to INVITE: x.xx s"); app swiped away (same); caller hangs up after 2 s (call screen disappears within about 12 s, Diagnostics shows "no INVITE within 12 s"); decline on the lock screen (caller hears busy); answer right after the push (connects once the INVITE arrives). Report Diagnostics > Push lines and `dg-admin status` for anything odd.

## Settings > Diagnostics

(1) The last 1000 engine log lines from the binding's log handler (the core redacts credentials; lines DO contain server and
local IP addresses, which the screen says), in an in-memory ring buffer (`LogRingBuffer`, no disk), refreshed once a second
while the screen is open; (2) a network line from a screen-local `NWPathMonitor` (status, interface types, IPv4/IPv6,
constrained/expensive; no addresses, SSIDs or carrier names); (3) per account: registration state, SIP status, sanitised
reason, transport, SRTP; (4) push lines: Background calls on/off, token present, last push, last call token (last 6
characters), push-to-INVITE delay, last failure; (5) Copy and Share. Log level Info/Debug/Trace (default Info): the core takes
the level at engine creation, so a choice applies from the next launch; Trace is used for ONE launch, then returns to Info
(`DiagnosticsLogLevel.levelForLaunch`).

## Build, run and test on the simulator

```
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer      # xcode-select stays on the CLT
scripts/build-core-apple.sh                                          # if build/apple/DringgCore.xcframework is missing
xcrun simctl boot "iPhone 17 Pro"                                    # headless; never open Simulator.app
apps/ios/Scripts/build.sh                                            # app -> build/ios/DerivedData
# unit tests of the package (iOS-only package: xcodebuild with the package scheme, run from the package folder)
cd apps/ios/DringgPhoneIOS && xcodebuild test -scheme DringgPhoneIOS \
  -destination 'platform=iOS Simulator,name=iPhone 17 Pro,OS=26.5' -derivedDataPath ../../../build/ios/DerivedData; cd -
# run the app (null audio is forced in the simulator; pass the switch anyway)
xcrun simctl install booted build/ios/DerivedData/Build/Products/Debug-iphonesimulator/DringgPhone.app
SIMCTL_CHILD_DRINGG_NULL_AUDIO=1 xcrun simctl launch booted org.dringg.phone.ios -DringgNullAudio YES
# end to end against the local Asterisk (account 1003; the password is read from test-accounts.env, never printed)
lockf <lock file> apps/ios/Scripts/autopilot.sh loopback     # full script through the coordinator
lockf <lock file> apps/ios/Scripts/autopilot.sh system       # probe of the simulator's real CallKit
lockf <lock file> apps/ios/Scripts/screenshots.sh <dir> light|dark default|xxxl [scenes]
xcrun simctl shutdown "iPhone 17 Pro"
```
The shared package is tested with `pnpm test:apple-shared` (or `swift test` in `apps/apple-shared`); `pnpm test:swift:ios`
and `pnpm build:core:apps` are the root entries for the iOS package tests and the Apple core build.

Switches (simulator only unless noted): `DRINGG_NULL_AUDIO=1` / `-DringgNullAudio YES` (also on a device),
`DRINGG_AUTOPILOT=1` + `DRINGG_AUTOPILOT_PASSWORD` / `DRINGG_AUTOPILOT_SERVER`, `DRINGG_CALLKIT=loopback`,
`DRINGG_SCREENSHOT_SCENE=<keypad|recents|settings|diagnostics|form|incall-active|incall-hold|incall-keypad|incall-transfer|incall-two|register-udp|register-tcp|register-timeout>`.
The `register-*` scenes drive the Settings UI itself and report the registration result in `Documents/scene-ready` (they
need `DRINGG_AUTOPILOT_PASSWORD`; `register-timeout` uses 127.0.0.1:5999, where nothing listens, and shows the 408 notice).
The autopilot writes `Documents/autopilot/trace.jsonl` and `result.json` in the app container (`xcrun simctl get_app_container
booted org.dringg.phone.ios data`), logs to the unified log (category `autopilot`), and deletes the accounts in the
SIMULATOR container before adding 1003.

**CallKit in the simulator.** Its CallKit daemon accepts our transactions, then disconnects every call at once (reason 55)
with a `CXEndCallAction`, and never activates an audio session. `autopilot.sh system` records this. For the full script,
`DRINGG_CALLKIT=loopback` replaces `CXProvider`/`CXCallController` with `LoopbackCallKit`, which performs every requested
action through `CallKitCoordinator.perform` and sends `didActivate`/`didDeactivate`; everything below CallKit (coordinator,
store, engine, audio, SIP, SRTP) is the real code.

**Registration timeouts (SIP 408).** iOS blocks traffic to local-network addresses until the user allows "Local Network"
for the app (`NSLocalNetworkUsageDescription`; the prompt appears on the first such connection), and a blocked REGISTER looks
like a server that does not answer. The 408/transport-timeout notice therefore reads "No response from the server - will
retry automatically" with a hint to check the address and allow Local Network access, plus Edit / Try again. The simulator is
not subject to Local Network restrictions.

## Running on a physical iPhone

Open `apps/ios/DringgPhone.xcodeproj`, target DringgPhone > Signing & Capabilities: keep "Automatically manage signing",
choose your Team (stored locally; do not commit a team id), change the bundle id if `org.dringg.phone.ios` is taken in your
team. Run `scripts/build-core-apple.sh` first (device slice), then Run (Debug) with no null-audio switch. Things worth
checking on a device:
- A LAN server: allow Local Network when asked (Settings > Privacy & Security > Local Network > Dringg Phone otherwise).
- First call shows the microphone prompt BEFORE the call; when denied, "Microphone access is off" with Open Settings appears.
- Echo call to 600; lock icon with SRTP; CallKit lock-screen UI, mute/end from there; Home during a call keeps audio.
- Without Background calls, the app does not ring after being left in the background (expected) and re-registers on open.
- Speaker button; with AirPods/Bluetooth it becomes the route picker (note any silence after the switch: HFP sample-rate change).
- Interruptions (cellular/FaceTime call with Hold & Accept, Siri, alarm); second incoming call holds the first; hold/resume, blind transfer, DTMF.
- Do Not Disturb/Focus rejects incoming calls with 480 (shown as missed); Phone > Recents entries open Dringg with the number pre-filled.
- Wi-Fi <-> cellular during a call: brief gap, then audio, or "Call ended - connection lost" after 15 s.

## Known limitations

TLS with a system trust store (only the push gateway's CA can be trusted); background/terminated incoming calls only through
your own push gateway; iPad layout and landscape; attended transfer and conference (not in the core); audio device/codec
settings (one fixed iOS device, route follows the system); level meters; no local notifications; placeholder launch icon.

## Languages

Text is localised through `DringgPhoneIOS/Sources/DringgPhoneIOSKit/Resources/Localizable.xcstrings` plus the shared
catalogs of `apps/apple-shared`; permission prompts through `DringgPhone/InfoPlist.xcstrings` (`knownRegions` lists the
languages). Use `L("English text")` for every string assigned to UIKit. A new language = its entries in those catalogs and
its code in the project's known regions. Xcode may reorder the catalogs or mark an entry `stale` when it builds (it does
not see `L(...)` call sites): expected and harmless, see the "Languages" section of `apps/apple-shared/README.md`. Entries of
`InfoPlist.xcstrings` with `"shouldTranslate" : false` (the brand name) are not translated.
