# Dringg Phone for iOS (IOS-001)

UIKit app (ADR 0012), programmatic UI, UIScene lifecycle, iOS 17+, **iPhone only, portrait only** for now. Swift 6 language
mode, no third-party code. Behaviour comes from the shared package `apps/apple-shared` (`DringgAppCore`, `DringgAppleServices`);
the core from `bindings/swift` (`DringgKit`) and `build/apple/DringgCore.xcframework`.

## Structure
| Path | What |
|---|---|
| `DringgPhone.xcodeproj` | Hand-written project: ONE app target `DringgPhone` (bundle id `org.dringg.phone.ios`) with `main.swift`, `Info.plist`, `Assets.xcassets` (placeholder icon, accent colour = token `accent`, launch colour = token `bg`) and the local package as its only dependency. `DEVELOPMENT_TEAM` is empty, `CODE_SIGN_STYLE = Automatic`. No entitlements file (CallKit and the `voip`/`audio` background modes need none; no PushKit). |
| `DringgPhone/` | `main.swift` (`UIApplicationMain` with `DringgPhoneIOSKit.AppDelegate`), `Info.plist`, assets. |
| `DringgPhoneIOS/` | Swift package, library `DringgPhoneIOSKit` = ALL app code, and its unit tests. |
| `DringgPhoneIOS/Sources/DringgPhoneIOSKit/App` | `AppDelegate`/`SceneDelegate`, `AppEnvironment` (composition root), `RootViewController` (tabs, call screen, return bar, error alerts), `ObservationLoop`, `LaunchConfiguration`. |
| `.../Engine` | `IOSEngineClient` (EngineClient + `setAudioSessionActive` + reject with status), `IOSEngineSetup` (configuration, factory, database folder protection). |
| `.../CallKit` | `CallKitCoordinator` (the contract), protocols + value types (`CallKitTypes`), `SystemCallKit` (CXProvider/CXCallController adapters), `StoreCallIntents` (engine requests through the shared store). |
| `.../Audio` | `AudioSessionCoordinator`, `SystemAudioSession` (AVAudioSession + notifications), `AudioApplicationMicrophonePermission`. |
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
- Engine: `audioSessionMode = .appControlled`, TLS off with the reason shown in the account form ("this version cannot verify
  server certificates on iPhone yet ..."; the core has no iOS system trust store, CORE-040; verification is never switched off),
  DNS servers empty (the core reads them through libresolv and re-reads them on `handleNetworkChange`), database
  `<Application Support>/DringgPhone.ios/dringg.sqlite` in a folder created with file protection
  `completeUntilFirstUserAuthentication` (files inherit it; it is also set on the db/-wal/-shm after start). A database the core
  refuses is left untouched and the engine runs without history (Settings shows why).
- Store: shared `AppStore` with `KeychainSecretStore` (service `org.dringg.phone.ios.sip`, items `AfterFirstUnlockThisDeviceOnly`)
  and `AVAudioApplication` microphone permission (asked before the first call is placed or answered, never at launch).
- Network: shared `NetworkMonitor` with `SystemPathSource` (NWPathMonitor) and `ForegroundWakeSource` (UIApplication
  willEnterForeground): path changes and every return to the foreground call `handleNetworkChange` (coalesced, re-register).
- Background without a call: nothing is done; iOS suspends the app and the registration lapses at the server; calls arriving
  meanwhile are not received. Settings > "About incoming calls" says: "Incoming calls are received only while Dringg Phone is
  open." With a call, CallKit + the `audio` background mode keep the app running. No PushKit, no VoIP push token (ADR 0007).
- Notifications: none (CallKit shows incoming calls; calls only arrive while the app is open).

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

## Settings > Diagnostics
A real screen for support: (1) the last 1000 engine log lines as the binding's log handler delivers them (the core redacts
credentials; the app adds nothing; the lines DO contain server and local IP addresses, which the screen says), kept in an
in-memory ring buffer (`LogRingBuffer`: one lock + one array write per line, no disk), refreshed once a second only while the
screen is open; (2) a network line from a screen-local `NWPathMonitor`: path status, interface types, IPv4/IPv6 support,
constrained/expensive (no addresses, SSIDs, interface or carrier names); (3) per account: registration state, SIP status,
sanitised reason, transport, SRTP; (4) Copy and Share (UIActivityViewController) of the same text. Log level picker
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
TLS (no iOS system trust in the core yet, CORE-040: TLS accounts cannot be selected, with the reason); background/terminated
incoming calls (needs push, ADR 0007); iPad layout and landscape; attended transfer and conference (not in the core);
audio device/codec settings (one fixed iOS device, route follows the system); level meters; localisation (English only);
no local notifications; launch icon is a placeholder.

## Parity with the macOS app (apps/macos/README.md)
| Feature | macOS | iOS (this version) |
|---|---|---|
| Accounts: add/edit/delete, Keychain, core database, enable/disable | yes | yes (swipe Turn Off/On) |
| Account form rules (limits, SRTP opt-in, TLS unavailable with reason) | yes | yes (shared `AccountForm`) |
| TLS with system trust | yes | no (reason shown) |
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
| Background incoming calls | yes (app keeps running) | no (needs push) |

## Shared package changes needed (not made here: apps/apple-shared is read-only for this task)
See the IOS-001 report; in short: `EngineClient`/`RealEngineClient` + an `AppStore` intent for `setAudioSessionActive` and
`hangUp(_:status:)`, `EngineSetup` for iOS (APP_CONTROLLED, TLS reason, file protection), call intents that return a result,
an injectable "place call" for `DialPadModel`/`HistoryModel.callBack` (so they can go through CallKit), platform-neutral
texts in `MicrophoneAccess.detail` and `AudioNotice.failedDetail`, and an actionable 408/timeout text in
`RegistrationNotice` (iOS-side for now: `AccountStatusPanel.timeoutText`/`timeoutHint`). `IOSEngineClient` and `StoreCallIntents` are the interim.
