# Dringg Phone for macOS

SwiftUI app as a SwiftPM package (ADR 0010). Depends on `bindings/swift` (`DringgKit`), which needs
`build/apple/DringgCore.xcframework` (rebuild with `scripts/build-core-apple.sh` if missing).

```
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer   # xcode-select points at CLT here
cd apps/macos
swift build && swift test
Scripts/bundle.sh                       # -> build/macos-app/DringgPhone.app (release, ad-hoc signed)
# development copy that cannot touch the production app's data (own bundle id, folder, Keychain service, log subsystem):
DRINGG_BUNDLE_ID=org.dringg.phone.dev Scripts/bundle.sh ../../build/macos-app-dev
open -n ../../build/macos-app/DringgPhone.app
# live test through the real engine (account 1003 is reserved for this app):
DRINGG_IT_SERVER=127.0.0.1 DRINGG_IT_PASSWORD_1003=<EXT1003_PASSWORD from test-accounts.env> swift test
# the TLS tests also need the git-ignored test CA infrastructure/sip-test-server/certs/ca.crt (override: DRINGG_IT_CA_FILE)
```

## Layout
- `Sources/DringgPhone` thin `@main` executable. All app code is in the library `DringgPhoneUI` so it is unit-testable.
- `Sources/DringgPhoneUI/App` app entry, window, root view, termination handling.
- `Sources/DringgPhoneUI/DesignSystem` tokens from `docs/specifications/ui-design-system.md` (colours, spacing, radii,
  type, motion, elevation), state presentation, status pill, level meter, button styles, call-state badge,
  `DesignGallery` (debug menu "Debug > Design Gallery" in debug builds, and an Xcode `#Preview`).
- `Sources/DringgPhoneUI/Store` `AppStore` (`@MainActor @Observable`), pure `reduce(state, event, now:)`, `EngineClient`
  protocol (real wrapper + test fake).

- `Sources/DringgPhoneUI/Accounts` (MAC-004) `SecretStore` + `KeychainSecretStore` (generic-password items, service
  `org.dringg.phone.sip`, account = account UUID, `AfterFirstUnlockThisDeviceOnly`) + in-memory fake; `AccountRepository`
  (non-secret settings as JSON); `AccountForm` (validation rules); accounts list and add/edit sheet.
- `Sources/DringgPhoneUI/DialPad` (MAC-005) `DialInput` (pure rules), `DialPadModel`, `DialView`, `PadGrid`.
- `Sources/DringgPhoneUI/CallCard` (MAC-006) `CallCardPresentation` (spec section 8 table as a pure mapping), call card,
  compact row, incoming-call banner.

- `Sources/DringgPhoneUI/Notifications` (MAC-008) `NotificationCenterProtocol` (+ UserNotifications wrapper, no-op center
  when not running as a `.app`), `CallNotifier` (posts on INCOMING, removes on every exit, missed-call notification, routes
  Answer/Decline/click), `NotificationText` (sanitises untrusted caller strings), `NotificationPresentation` (willPresent rule).
- `Sources/DringgPhoneUI/MenuBar` (MAC-012) `MenuBarState` (pure aggregate state, symbol per state), `MenuBarModel` (pure menu
  contents), `MenuBarController` (NSStatusItem), `QuitPolicy`, `DockBadge`.
- `App/AppIdentity` derives data locations from the bundle identifier; `App/AppPreferences` (two toggles in UserDefaults);
  `App/AppServices` wires store, notifier, status item and dock badge.

- `Sources/DringgPhoneUI/CallList` (MAC-007) `CallListPresentation` (pure: row actions and badge per call from the derived audio
  focus), `CallListView` (rows; the call on the speaker is the expanded card).
- `Sources/DringgPhoneUI/Audio` (MAC-009) `AudioDeviceModel` (device list, saved choice, hot-plug reload), `AudioPreference` +
  `AudioSelectionResolver` (pure), `AudioHardwareMonitor` (protocol + CoreAudio listener), `MicrophoneAccess`, the picker view.

Planned folders, created by their tasks (not yet present): `History` (MAC-010), `URLHandling` (MAC-013),
`Network` (MAC-014).

## Multiple calls (MAC-007)
The core owns the audio-focus policy (see "Multiple calls and audio focus" in `core/include/dringg/dringg.h`): answering,
resuming (`setHold(false)`) or a dialled call whose media starts moves the focus and the core holds the other ACTIVE calls itself;
nothing is resumed automatically; 4 calls at most. The app therefore never holds a call before answering.
- `AppState.audioFocus` is derived in the pure reducer: a call takes it when its media becomes ACTIVE from nothing or from local
  hold; it is cleared when that call ends. A call that stays ACTIVE while another took the focus (automatic hold refused) is
  shown as "Active (not on speaker)" with Switch and Hold.
- Calls tab rows: state badge, duration and per-row actions. Switch to this call = `setHold(false)` (held calls, unfocused
  ACTIVE calls), Hold (focused ACTIVE call), Hang up; Answer/Decline for call waiting (the in-window banner is shown on the
  other tabs). When the focused call ends the held calls stay held and Switch is emphasised.
- Dial tab: stays usable during a call (the pad has "Send tones / Dial a new call"); disabled with a reason at 4 calls. Keypad
  tones go to the focused call only. Transfer and conference/merge do not exist in the core and are not offered.

## Audio devices (MAC-009)
Microphone and Speaker pickers in Settings > Audio (the core has no
ringer device). Lists `engine.audioDevices()` with "System default" first and applies `setAudioDevices` immediately. The choice is
saved by device name + driver in UserDefaults (`<bundle id>.pref.audioDevices`), applied at launch and after every refresh; a
missing saved device means the system default plus a visible notice, and the choice is kept for when it is plugged back in.
The core cannot see hot-plug, so a CoreAudio listener (devices, default input, default output; debounced 300 ms) calls
`refreshAudioDevices()` off the main thread; `Event.audioDevicesChanged` reloads the list. No level meters (no core support yet).
Microphone permission is never requested by the app: only `AVCaptureDevice.authorizationStatus` is read, and when it is
denied or restricted a notice ("Microphone access is off - the other party cannot hear you") with an Open System Settings
button appears in the Calls tab and in Settings > Audio.

## Bundle-derived data locations
`AppIdentity` maps the bundle identifier to: Application Support folder (`org.dringg.phone` -> `DringgPhone`, otherwise
`DringgPhone.<suffix>`), Keychain service (`<id>.sip`), log subsystem (`<id>`), UserDefaults keys (`<id>.pref.<name>`). The
production identifier yields exactly the pre-existing names, so nothing migrates. A process that is not an `.app` bundle
(`swift test`, `swift run`) uses `org.dringg.phone.unbundled`, never the production data.

## Notifications, menu bar, dock
- Authorization is requested once, when the first account registers (not at launch). If denied, Settings > General shows the status, a hint and a button to System Settings; the in-window banner always works. Incoming notifications use the default sound and the default
  (active) interruption level: time-sensitive needs a restricted entitlement an ad-hoc build cannot carry.
- Not shown as a banner while the app is active with a key window (willPresent). Missed calls (ringing call that ended
  without the user answering or declining) post a passive notification and count on the dock badge until the Calls tab is viewed.
- Status item (AppKit): icon reflects no accounts / registering / registered / failed / in call / incoming. Settings > General holds "Show menu-bar item" and "Keep running in the menu bar when the window is
  closed" (both default on). Quit asks for confirmation while calls are live.

## Settings window and theme (MAC-011)
- `Sources/DringgPhoneUI/Settings`: a SwiftUI `Settings` scene (app menu "Settings...", Cmd+,; also the status-item menu and the
  gear in the main window's bottom navigation). One folder per pane (`General`, `Accounts`, `Audio`); `SettingsPane` lists them and
  `SettingsModel` persists the last selected pane (`<bundle id>.pref.settingsPane`; unknown -> General). Main window tabs: Dial, Calls.
  With no accounts the Dial tab shows "Add account..." which opens Settings on Accounts. Menu "Accounts..." does the same.
- Theme: `<bundle id>.pref.appearance` = `system` (default) | `light` | `dark`; unknown -> system. `AppearanceApplier` sets
  `NSApp.appearance` (nil for System) at launch from `DringgPhoneApp.init` and on every change, so every window, sheet and menu
  follows; the design-system colours are dynamic `NSColor`s and resolve from it. The applied mode is logged (category `appearance`).

## Accounts and secrets
- Passwords live only in the Keychain (and transiently in memory on the way to the engine). They are not in
  `accounts.json`, UserDefaults, logs or `AppState`. Editing never shows the saved password; leave the field blank to keep it.
- **Interim persistence**: non-secret settings are stored by the app in
  `~/Library/Application Support/DringgPhone/accounts.json` (atomic write, mode 0600) until the core's SQLite persistence
  (CORE-021, ADR 0004) exists; then the core owns them and `AccountRepository` is deleted.
- On launch the store reads the settings, fetches each password from the Keychain and calls `addAccount`. If a saved
  password is missing or unreadable the account stays in the list as "Password required" (edit it to enter the password again).
- The engine has no "update account", so editing removes and re-adds the engine account (the previous one is restored if the new one is rejected).
- TLS can be selected in the account form when the engine was created with it (see TLS below); if engine creation with TLS
  failed, the option shows "TLS (unavailable)" with the engine's reason. SRTP on a TLS account needs no opt-in (the SDES keys
  travel inside the encrypted signalling); the "Allow SRTP keys over unencrypted signalling" toggle appears only for non-TLS + SRTP.
  The account row shows "Signalling: TLS" or "Signalling: unencrypted" (signalling only; the media lock on a call still means
  `srtpActive`). There is no insecure-TLS option and no custom-CA setting.
- Unsigned/ad-hoc builds: the Keychain item's access list is tied to the code signature, so a rebuilt app may trigger a
  Keychain permission prompt for existing items until Developer ID signing (REL).
- Manual check: `security find-generic-password -s org.dringg.phone.sip` lists items (add `-w` only on your own machine).

## Not handled yet
"Call back"/"Retry" on ended cards, call-quality hint from call statistics, level meters, transfer and conference (not in the
core), history, settings other than accounts.

## Notes
- Deployment target is macOS 14: the lowest that provides Observation (`@Observable`). The prebuilt core is compiled
  for macOS 27.2, so the linker prints "built for newer macOS" warnings (no errors). They disappear when the core is
  built with `MACOSX_DEPLOYMENT_TARGET=14.0`.
- **TLS**: the engine is created with `enableTLS = true` and `tlsTrustMode = .system`: servers are verified (chain and host
  name) against the macOS system trust store. Revocation (OCSP/CRL) is not checked. There is no skip-verify and no user-facing
  custom CA. If creation with TLS fails, the app starts an engine without TLS, shows TLS as unavailable with the core's reason
  and logs it (`tls=unavailable reason=...`); a successful start logs `tls=enabled trust=system`. Live tests add the private
  test CA through an app-internal `EngineSetup.configuration(testTrustFile:)` only.
- The store keeps no passwords. Persistence of non-secret settings is app-side and interim (see Accounts and secrets).
- The app is not sandboxed yet; the ad-hoc signed bundle asks for microphone access on first audio use
  (`NSMicrophoneUsageDescription`). Entitlements, sandbox, Developer ID signing and notarisation are REL work.
- Engine log lines go to the unified log as private (subsystem = bundle identifier, `org.dringg.phone` for the production app).
  View with `/usr/bin/log show --last 5m --info --predicate 'subsystem == "org.dringg.phone"'`.
