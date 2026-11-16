# Dringg Phone for iOS (IOS-001)

UIKit app (ADR 0012), programmatic UI, UIScene lifecycle, iOS 17+, **iPhone only, portrait only** for now. Swift 6 language
mode, no third-party code. Behaviour comes from the shared package `apps/apple-shared` (`DringgAppCore`, `DringgAppleServices`);
the core from `bindings/swift` (`DringgKit`) and `build/apple/DringgCore.xcframework`.

## Incoming ringtone

CallKit uses `ringtone.wav`, the PCM version of the supplied Universfield clip. The Xcode app target copies
`assets/audio/ringtone.wav` from the repository into the **main app bundle**; it must not live only in a SwiftPM resource
bundle. `SystemCallProvider.configuration()` selects it for incoming calls, including push-reported calls. CallKit
controls repetition, silent-mode/Focus behavior, and stopping on answer, decline, or cancellation; the app does not start
a second audio player or activate the voice audio session for ringing. A provider configuration assertion was added to
`RulesAndAudioTests`; compilation, simulator and device sound checks still require Xcode on macOS.

## Structure

Contacts is a fourth tab alongside Keypad, Recents, and Settings. It creates and edits local contacts (name, phone/SIP
address, optional email and notes), searches them, copies a number, calls directly, and confirms deletion. Call uses the
Keypad's selected registered account (or its usual first-registered fallback), checks the engine and call limit, and
enters the same CallKit and microphone-permission flow. A failure stays visible in Contacts; success opens the call
screen. It does not replace text being composed in Keypad. Import CSV…
and Export CSV… use the system Files picker. No Contacts permission or account is needed. UTF-8 CSV uses
`name,address,email,notes`; name/address are required, with `phone`/`number` aliases accepted. Quoted commas, quotes,
multiline notes, CRLF, and a UTF-8 BOM are supported. Import skips duplicate destinations and reports counts; an invalid
record rejects the entire import. Limits: 5 MiB CSV, 10,000 contacts, 64 columns. Contacts remain in the app's private,
file-protected `contacts.csv` beside its database; failed loads disable writes and offer Reload contacts. File writes
replace atomically before the visible model changes. Exported CSV preserves values as text; import it as text columns
when opening it in spreadsheet software.

Each contact shows availability as text and color: Available, Busy, Away, Offline, or Unknown (English/French and
VoiceOver). These values come only from the contact's SIP presence notifications; registering your own account never
makes contacts Available. Subscriptions use the Keypad's selected registered account, with its first-registered fallback.
They cover the first 64 filtered contacts while Contacts is visible. Above that limit a footer suggests narrowing the
search. Unknown includes unsupported providers, denied sharing, absent updates, and unmonitored contacts. Changing an
address, filter, account, connection, or visibility removes obsolete subscriptions and clears stale values; backgrounding
does the same. Availability is transient and is never saved in the contact file or exported in CSV.

Contacts validation: shared model/CSV tests (`ContactsTests`), file repository tests (`FileContactsRepositoryTests`), and
portable fixtures under `tests/fixtures/contacts` were added. **The iOS change has not been compiled or run on a simulator
in this Windows workspace; Swift and Xcode are unavailable.** Run `swift test` in `apps/apple-shared` and the normal iOS
build/tests on macOS, then exercise Files import/export and VoiceOver on a device or simulator.
Presence adds binding event-layout tests (`PresenceTests`) and shared lifecycle/race tests (`ContactPresenceTests`).
Before running these or building iOS, rebuild `build/apple/DringgCore.xcframework` with `scripts/build-core-apple.sh`
so its header and binaries include the presence ABI. The event reader still guards old event sizes. A SIP server that
supports presence and permits contact sharing is required to check actual status transitions on a device.

| Path | What |
|---|---|
| `DringgPhone.xcodeproj` | Hand-written project: ONE app target `DringgPhone` (bundle id `org.dringg.phone.ios`) with `main.swift`, `Info.plist`, `Assets.xcassets` (placeholder icon, accent colour = token `accent`, launch colour = token `bg`) and the local package as its only dependency. `DEVELOPMENT_TEAM` is empty, `CODE_SIGN_STYLE = Automatic`. Entitlements `DringgPhone/DringgPhone.entitlements` (PUSH-002): only `aps-environment = development` (Push Notifications capability; no team id in it). Info.plist: `UIBackgroundModes` `audio` + `voip`, and `AppIdentifierPrefix = $(AppIdentifierPrefix)` so the app reads its Team ID at run time (pn-param). |
| `DringgPhone/` | `main.swift` (`UIApplicationMain` with `DringgPhoneIOSKit.AppDelegate`), `Info.plist`, assets. |
| `DringgPhoneIOS/` | Swift package, library `DringgPhoneIOSKit` = ALL app code, and its unit tests. |
| `DringgPhoneIOS/Sources/DringgPhoneIOSKit/App` | `AppDelegate`/`SceneDelegate`, `AppEnvironment` (composition root), `RootViewController` (tabs, call screen, return bar, error alerts), `ObservationLoop`, `LaunchConfiguration`. |
| `.../Engine` | `IOSEngineClient` (EngineClient + `setAudioSessionActive` + reject with status), `IOSEngineSetup` (configuration, factory, database folder protection). |
| `.../CallKit` | `CallKitCoordinator` (the contract), protocols + value types (`CallKitTypes`), `SystemCallKit` (CXProvider/CXCallController adapters), `StoreCallIntents` (engine requests through the shared store). |
| `.../Audio` | `AudioSessionCoordinator`, `SystemAudioSession` (AVAudioSession + notifications), `AudioApplicationMicrophonePermission`. |
| `.../Push` | PUSH-002: `VoIPPushSource` (PKPushRegistry .voIP), `BackgroundCallsController` (gateway settings, Keychain password, CA file, PushKit token -> push parameters of the gateway account, status), `GatewayCAFile`. Rules: `apple-shared` `PushCallMachine`, executed by `CallKitCoordinator.handlePush`. |
| `.../Lifecycle`, `.../Links` | `ForegroundWakeSource` (re-register on return), `DialLink` (sip:/sips:/tel: -> keypad text). |
| `.../Screens` | Keypad, Recents, Settings + account form, call screen (+ transfer sheet, call rows). `.../DesignSystem`: UIColor/UIFont from the shared tokens, state badge, notice, round buttons. |
| `.../Autopilot` | SIMULATOR-ONLY: end-to-end script, `LoopbackCallKit`, screenshot scenes (compiled only for the simulator). |
| `Scripts/` | `build.sh`, `autopilot.sh`, `screenshots.sh`. |

The pbxproj is written by hand on purpose: one target, four files, a local package reference (`XCLocalSwiftPackageReference`
`DringgPhoneIOS`) and a product dependency. New source files go into the package, never into the project, so the project file
rarely changes. Xcode may re-save it in its own format; that is fine.

## Observation pattern (UIKit + `@Observable`)
iOS 17 has no automatic observation tracking in UIKit, so every view controller uses ONE pattern, `ObservationLoop`:
`observation = ObservationLoop { [weak self] in self?.render() }`. `render()` reads the shared models (`AppStore`, `DialPadModel`,
`HistoryModel`, `TransferSheetModel`, `AppNavigation`, `MicrophoneStatus`, `AudioSessionCoordinator`) and sets the views from the
display models (idempotent, never incremental). The loop runs `render` inside `withObservationTracking`; a change of anything it
read schedules one re-render on the main actor (bursts coalesce). Timers only refresh durations. No logic in view controllers:
they render shared presentations (`RegistrationPresentation`, `RegistrationNotice`, `CallCardPresentation`, `CallListPresentation`,
`TransferPresentation`, `HistoryRowPresentation`, `AudioNotice`, `AccountForm`, `DialInput`) and call intents.

## Composition root (`AppEnvironment`)
- Engine: `audioSessionMode = .appControlled`. TLS only when the push gateway's CA certificate is installed (Settings >
  Background calls): then `enableTLS`, `DG_TLS_TRUST_FILE_ONLY` and that PEM file as the ONLY trust anchors, read when the
  engine is created (a newly installed certificate applies from the next launch). Without it TLS is off with the reason shown in
  the account form (the core has no iOS system trust store, CORE-040); an unusable file starts the engine without TLS and says
  why; verification is never switched off.
  DNS servers empty (the core reads them through libresolv and re-reads them on `handleNetworkChange`), database
  `<Application Support>/DringgPhone.ios/dringg.sqlite` in a folder created with file protection
  `completeUntilFirstUserAuthentication` (files inherit it; it is also set on the db/-wal/-shm after start). A database the core
  refuses is left untouched and the engine runs without history (Settings shows why).
- Store: shared `AppStore` with `KeychainSecretStore` (service `org.dringg.phone.ios.sip`, items `AfterFirstUnlockThisDeviceOnly`)
  and `AVAudioApplication` microphone permission (asked before the first call is placed or answered, never at launch).
- Network: shared `NetworkMonitor` with `SystemPathSource` (NWPathMonitor) and `ForegroundWakeSource` (UIApplication
  willEnterForeground): path changes and every return to the foreground call `handleNetworkChange` (coalesced, re-register).
- Background without a call: iOS suspends the app and the registration lapses at the server. Without Background calls, calls
  arriving meanwhile are not received (Settings > "About incoming calls" says so). With Background calls (PUSH-002, below) the
  push gateway wakes the app with a VoIP push for every call. With a call, CallKit + the `audio` background mode keep the app
  running.
- Notifications: none (CallKit shows incoming calls).

## CallKit and audio contract (as implemented, mobile-lifecycle.md 1.1)
Every call action goes through CallKit, from the app's buttons as well: the UI asks `CallKitCoordinator`, which requests a
`CXTransaction`; CallKit performs it on `CXProviderDelegate`; only then the engine is asked through the store's intents.
- Provider: `supportsVideo = false`, `maximumCallGroups = 4` (core limit), `maximumCallsPerCallGroup = 1` (no conference),
  handle types generic + phone number, `includesCallsInRecents = true` (a call started from the system Recents opens the app with
  the number pre-filled; nothing is dialled automatically).
- Outgoing: `CXStartCallAction` -> category `.playAndRecord`/mode `.voiceChat`/`.allowBluetoothHFP` set, session NOT activated ->
  `placeCall` -> fulfil (fail with the core's error shown inline) -> `startedConnecting` (dialling/ringing/connecting) ->
  `connected` (ACTIVE) + caller update.
- Incoming (foreground only): a ringing core call is reported once with `reportNewIncomingCall`. If CallKit refuses it, the call is
  rejected in the core: Do Not Disturb/unknown/unentitled -> 480, blocked -> 603, too many calls -> 486 (not counted as the
  user's decline). Answer = `CXAnswerCallAction` (configures the session, `answer`). Decline/hang up = `CXEndCallAction`.
- End reasons when the core ended the call (never reported when the end came through CallKit): incoming never answered:
  200 answeredElsewhere, 600/603 declinedElsewhere, else unanswered; connected: connection lost (408 "no media after network
  change") or any error status -> failed, else remoteEnded (also after our transfer succeeded); outgoing never connected:
  486/600/603 remoteEnded, 408/480/487 unanswered, other/no status failed.
- Hold: the core holds the other calls itself when one takes the audio focus and never resumes anything. CallKit's held state
  follows the core: when they differ the coordinator requests a "sync" `CXSetHeldCallAction` that it fulfils WITHOUT calling the
  engine. A user hold/resume is sent to the engine; until the core's media event confirms it (max 10 s) no sync is made, so a
  slow re-INVITE is never fought.
- Mute = `CXSetMutedCallAction`, DTMF (call screen keypad) = `CXPlayDTMFCallAction`.
- `provider(_:didActivate:)` -> `Engine.setAudioSessionActive(true)`; `didDeactivate` -> `(false)`, strictly in order, whatever
  the call state. Interruption began -> engine false; ended with `shouldResume` while CallKit still holds the session and calls
  are live -> `setActive(true)` + engine true (else wait for CallKit's `didActivate`). Route change: nothing, except a category
  change while active -> engine false/true. Media services reset -> reconfigure + engine false/true. `providerDidReset` -> every
  live call hung up, mapping cleared, engine false. A timed-out start/answer ends the core call.
- Speaker: `overrideOutputAudioPort(.speaker/.none)`; with a headset/Bluetooth route available the button becomes the system
  `AVRoutePickerView`. Disabled (with a reason) under null audio.
- Calls are mapped CallKit UUID <-> core call id in the coordinator; events for a call id may arrive after `makeCall` returned.

## Background calls (PUSH-002, ADR 0014 phase 1)
Settings > Background calls, OFF by default. Fields: gateway address (`host` or `host:port`, default port 5061 = the
gateway's `PUBLIC_ADDRESS:PUBLIC_TLS_PORT`), username and password (the gateway-only `PHONE_USERNAME`/`PHONE_PASSWORD`, not
the provider account; the password goes to the Keychain under the gateway account's id like every account password), the
gateway's CA certificate (`infrastructure/push-gateway/certs/ca/ca.crt`, imported from the Files app or pasted as PEM; only
certificate blocks are stored, as `<Application Support>/DringgPhone.ios/gateway-ca.pem`, file protection until first unlock),
and status lines (push token present, gateway registration, last push received, last push-to-INVITE delay).

**What enabling it does:** it adds ONE ordinary account entry, "Background calls (gateway)" (TLS, SRTP mandatory), that
carries this iPhone's push parameters (`pn-provider=apns`, `pn-param=<Team ID>.<bundle id>.voip`, `pn-prid=<VoIP token
hex>`) in every REGISTER. It does NOT replace, disable or re-route any other account: an account that registers directly
at the same provider keeps doing so (turn it off yourself if the phone should not ring twice). The Team ID is read at run time
from the `AppIdentifierPrefix` Info.plist value (build-setting substitution); nothing in the repository contains it.

**Push handling** (`CallKitCoordinator.handlePush`, rules in `apple-shared` `PushCallMachine`): every VoIP push is reported
to CallKit synchronously inside the PushKit callback, with the payload's `call_token` as CallKit UUID and the payload's caller;
a payload without a valid token is still reported ("Unknown caller") and ended as failed 1 s later. Then the engine is started
(cold launch) or every account re-registers (`handleNetworkChange`). The INVITE whose `push_token` equals the UUID is bound to
the reported call (no second report). INVITE first (app open): reported with the token as UUID; the later push is reported
again with the same UUID and CallKit's "already exists" counts as success. Answer before the INVITE: fulfilled at once and
applied when the INVITE arrives (the gateway keeps the caller ringing); decline before it: the INVITE is rejected when it
arrives. No INVITE 12 s after the push (`PushCallMachine.inviteBudget`): the CallKit call ends (`.unanswered`, or `.failed`
if answered) and the reason shows in Diagnostics. A new PushKit token re-adds the gateway account (next REGISTER carries it);
an invalidated token clears the parameters.

### Background calls trial (owner steps, phase 1)
1. Gateway: on your Mac, set up and start `infrastructure/push-gateway` as its README says (your own `gateway.env`, APNs key,
   `gen-cert.sh`). The phone must reach `PUBLIC_ADDRESS:PUBLIC_TLS_PORT` (same Wi-Fi or your VPN).
2. Xcode: open `apps/ios/DringgPhone.xcodeproj`, target DringgPhone > Signing & Capabilities: your Team (do not commit a
   changed team id), then check that "Push Notifications" is listed (the entitlements file is already there; Xcode adds
   the capability to your App ID when it creates the development profile). "Background Modes" shows Audio and Voice over IP.
   The bundle id must equal the gateway's `APNS_BUNDLE_ID` (topic `<bundle id>.voip`).
3. `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer pnpm build:core:apps`, then Run (Debug) on the iPhone. Debug
   builds use the APNs sandbox: the gateway needs `APNS_ENVIRONMENT=sandbox`.
4. Copy `infrastructure/push-gateway/certs/ca/ca.crt` to the iPhone (AirDrop to Files). In the app: Settings > Background
   calls > Import ca.crt... (or Paste PEM). Quit the app from the app switcher and open it again (TLS uses the certificate from
   the next start).
5. Settings > Background calls: switch on, address `<PUBLIC_ADDRESS>:<PUBLIC_TLS_PORT>`, username `PHONE_USERNAME`, password
   `PHONE_PASSWORD`, Save. Check the status: Push token Yes, Gateway registration Registered. On the gateway:
   `dg-admin token-suffix` shows the last 6 characters of the token that Settings > Diagnostics > Push does not show in full.
6. Foreground call: call your provider number from another phone with the app open: one CallKit call rings (not two).
   Answer, talk both ways (SRTP lock), hang up.
7. Background: lock the phone, wait 1 minute, call: the native call screen appears; answer on the lock screen; audio both
   ways. Diagnostics > Push shows "Push to INVITE: x.xx s".
8. Terminated: swipe the app away in the app switcher, call again: as 7.
9. Caller hangs up early: lock the phone, call and hang up after 2 s: the call screen disappears within about 12 s and no call
   stays stuck; Diagnostics shows the last failure "no INVITE within 12 s" (or the call ended normally if the INVITE had
   arrived).
10. Decline on the lock screen before it connects: the caller hears busy/declined; nothing rings again.
11. Answer immediately after the push (before the app registered): the call connects once the INVITE arrives (a short
    silence first).
12. Report: Diagnostics > Push lines, `dg-admin status`, and anything odd (two calls ringing, a call that never stops, no ring).

## Settings > Diagnostics
A real screen for support: (1) the last 1000 engine log lines as the binding's log handler delivers them (the core redacts
credentials; the app adds nothing; the lines DO contain server and local IP addresses, which the screen says), kept in an
in-memory ring buffer (`LogRingBuffer`: one lock + one array write per line, no disk), refreshed once a second only while the
screen is open; (2) a network line from a screen-local `NWPathMonitor`: path status, interface types, IPv4/IPv6 support,
constrained/expensive (no addresses, SSIDs, interface or carrier names); (3) per account: registration state, SIP status,
sanitised reason, transport, SRTP; (4) PUSH-002 push lines: Background calls on/off, push token present, last push (time,
count this launch), last call token (last 6 characters only), push-to-INVITE delay, last push failure; (5) Copy and Share (UIActivityViewController) of the same text. Log level picker
Info/Debug/Trace (default Info): the core takes the level when the engine is created and has no runtime setter, so a choice
applies from the next launch; Trace is used for ONE launch and then the stored choice returns to Info
(`DiagnosticsLogLevel.levelForLaunch`). The log handler only writes to the unified log (private) and the ring buffer; it never
calls the engine.

## Build, run and test on the simulator (exact commands)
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
lockf <lock file> apps/ios/Scripts/autopilot.sh loopback     # full script through the coordinator (see below)
lockf <lock file> apps/ios/Scripts/autopilot.sh system       # probe of the simulator's real CallKit
lockf <lock file> apps/ios/Scripts/screenshots.sh <dir> light|dark default|xxxl [scenes]
xcrun simctl shutdown "iPhone 17 Pro"
```
Switches (simulator only unless noted): `DRINGG_NULL_AUDIO=1` / `-DringgNullAudio YES` (also on a device),
`DRINGG_AUTOPILOT=1` + `DRINGG_AUTOPILOT_PASSWORD` / `DRINGG_AUTOPILOT_SERVER`, `DRINGG_CALLKIT=loopback`,
`DRINGG_SCREENSHOT_SCENE=<keypad|recents|settings|diagnostics|form|incall-active|incall-hold|incall-keypad|incall-transfer|incall-two|register-udp|register-tcp|register-timeout>`.
The `register-*` scenes drive the Settings UI itself (Add Account form filled through its controls, Save tapped) and report
the registration result in `Documents/scene-ready` (they need `DRINGG_AUTOPILOT_PASSWORD`; `register-timeout` uses
127.0.0.1:5999, where nothing listens, and shows the 408 notice on the Keypad).

**Registration timeouts (SIP 408).** iOS blocks traffic to local-network addresses until the user allows "Local Network"
for the app (Info.plist `NSLocalNetworkUsageDescription`, the prompt appears on the first such connection); a blocked
REGISTER looks exactly like a server that does not answer. The account notice for 408 (or a transport timeout) therefore
reads "No response from the server - will retry automatically" with the hint "Check the server address and that this iPhone
can reach it. For a server on your local network, allow Local Network access for Dringg Phone in Settings." plus Edit / Try
again. The simulator is not subject to Local Network restrictions.
The autopilot writes `Documents/autopilot/trace.jsonl` and `result.json` in the app container (read with
`xcrun simctl get_app_container booted org.dringg.phone.ios data`) and logs to the unified log (category `autopilot`).
It deletes the accounts in the SIMULATOR container before adding 1003.

**CallKit in the simulator.** The simulator's CallKit daemon accepts our transactions and performs the start/answer actions,
then disconnects every call at once ("Disconnecting call because there wont be a UI to host the call", reason 55) by performing
a `CXEndCallAction`, and it never activates an audio session (`didActivate` does not arrive). `autopilot.sh system` records this
(and that the coordinator then ends the core call and does not report the end again). For the full script,
`DRINGG_CALLKIT=loopback` replaces `CXProvider`/`CXCallController` with `LoopbackCallKit`, which performs every requested action
through the same `CallKitCoordinator.perform` and sends `didActivate`/`didDeactivate` like CallKit; everything below the
CallKit framework (coordinator, store, engine, audio coordinator, SIP, SRTP) is the real code.

## What needs a physical iPhone (owner checklist)
Signing setup (once): open `apps/ios/DringgPhone.xcodeproj` in Xcode, target DringgPhone > Signing & Capabilities: keep
"Automatically manage signing", choose your Team (Xcode stores it locally; please do not commit a team id), change the bundle id
if `org.dringg.phone.ios` is taken in your team. Build `scripts/build-core-apple.sh` first (device slice). Run on the iPhone
(Debug). No null-audio switch: real audio.
0. Add an account whose server is on your LAN (e.g. 192.168.x.x): iOS asks for Local Network access; allow it. If you denied it,
   the account shows "No response from the server" (SIP 408) with the Local Network hint; Settings > Privacy & Security >
   Local Network > Dringg Phone fixes it.
1. First call: tap Call -> the microphone prompt appears BEFORE the call starts (not at launch). Deny once in another test: the
   "Microphone access is off" notice with Open Settings appears on the keypad and call screen.
2. Echo call to 600 (with a reachable server and an account that works there): you hear yourself; "Connecting audio..." shows only
   briefly; lock icon when SRTP is on.
3. Lock the phone during the call: the CallKit lock-screen UI shows the call; mute/end from there work and the app's screen
   agrees afterwards. Green pill / Dynamic Island returns to the app.
4. Background: press Home during a call; audio continues; return. Without a call: leave the app a few minutes, call the account:
   it does NOT ring (expected); open the app: it re-registers (Settings shows Registered).
5. Speaker button: switches receiver/loudspeaker. With AirPods/a Bluetooth headset connected: the button becomes "Audio" (route
   picker); choose the headset; the call continues (if it goes silent after the switch, note it: HFP sample-rate change).
6. Interruption: receive a cellular/FaceTime call during a SIP call, choose Hold & Accept, end it: the SIP call resumes audio.
   Also try Siri or an alarm during a call.
7. Incoming while the app is open: call the account from another phone: CallKit banner; answer from the banner and from the
   lock screen; with a call active, a second incoming call: Hold & Accept -> the first is held (app shows "On hold").
8. Hold/resume, transfer (blind) to another extension, DTMF to an IVR, mute: check the other side.
9. Do Not Disturb / Focus on: an incoming call is rejected (480) and appears as missed.
10. Phone app > Recents shows Dringg calls; tapping one opens Dringg with the number pre-filled (no automatic dialling).
11. sip:/tel: links (Notes, Safari): `sip:` opens Dringg with the address pre-filled (iOS keeps `tel:` for the Phone app).
12. Wi-Fi <-> cellular during a call: brief gap, then audio, or "Call ended - connection lost" after 15 s.

## Known gaps
TLS with the system trust store (CORE-040; only the push gateway's CA can be trusted, Background calls); background/terminated
incoming calls work only through your own push gateway (PUSH-002, unverified on a device); iPad layout and landscape; attended transfer and conference (not in the core);
audio device/codec settings (one fixed iOS device, route follows the system); level meters; localisation (English only);
no local notifications; launch icon is a placeholder.

## Parity with the macOS app (apps/macos/README.md)
| Feature | macOS | iOS (this version) |
|---|---|---|
| Accounts: add/edit/delete, Keychain, core database, enable/disable | yes | yes (swipe Turn Off/On) |
| Account form rules (limits, SRTP opt-in, TLS unavailable with reason) | yes | yes (shared `AccountForm`) |
| TLS with system trust | yes | no (only the push gateway's CA, Background calls) |
| Registration status + notices (offline, Sign-in rejected, Edit/Try again) | yes | yes (Keypad, Settings) |
| Dial pad, paste sanitising, long-press 0 = +, account picker | yes | yes |
| Call card (state, duration, SRTP lock, codec), mute, hold, DTMF | yes | yes (through CallKit) |
| Multi-call list (Switch/Hold/End, call waiting) | yes | yes (call screen rows) |
| Blind transfer with progress / outcome unknown | yes | yes |
| Attended transfer, conference | no | no |
| Audio notice (connecting/failed), microphone access notice | yes | yes |
| Audio device pickers | yes | no (route picker / speaker instead) |
| History: rows, call back, delete, clear | yes | yes |
| Notifications, menu bar, dock badge | yes | no (CallKit; Recents tab badge for missed calls) |
| Network change / wake re-register | yes | yes (path changes + return to foreground) |
| Appearance System/Light/Dark | yes | yes |
| sip:/tel: links | planned | pre-fill only |
| Background incoming calls | yes (app keeps running) | through your own push gateway (PUSH-002) |

## Shared package changes needed (not made here: apps/apple-shared is read-only for this task)
See the IOS-001 report; in short: `EngineClient`/`RealEngineClient` + an `AppStore` intent for `setAudioSessionActive` and
`hangUp(_:status:)`, `EngineSetup` for iOS (APP_CONTROLLED, TLS reason, file protection), call intents that return a result,
an injectable "place call" for `DialPadModel`/`HistoryModel.callBack` (so they can go through CallKit), platform-neutral
texts in `MicrophoneAccess.detail` and `AudioNotice.failedDetail`, and an actionable 408/timeout text in
`RegistrationNotice` (iOS-side for now: `AccountStatusPanel.timeoutText`/`timeoutHint`). `IOSEngineClient` and `StoreCallIntents` are the interim.

## Languages

Text is localised through `DringgPhoneIOS/Sources/DringgPhoneIOSKit/Resources/Localizable.xcstrings` plus the shared catalogs of
`apps/apple-shared`; permission prompts through `DringgPhone/InfoPlist.xcstrings` (a resource of the Xcode project; `knownRegions`
lists the languages). Use `L("English text")` for every string assigned to UIKit. A new language = its entries in those catalogs and
its code in the project's known regions.

Xcode may reorder the catalogs or mark an entry `stale` when it builds (it does not see `L(...)` call sites): expected and
harmless, see the "Languages" section of `apps/apple-shared/README.md`. Entries of `InfoPlist.xcstrings` with
`"shouldTranslate" : false` (the brand name) are not translated.
