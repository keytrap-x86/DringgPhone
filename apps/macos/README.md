# Dringg Phone for macOS

SwiftUI app as a SwiftPM package (ADR 0010). Depends on `bindings/swift` (`DringgKit`), which needs
`build/apple/DringgCore.xcframework` (rebuild with `scripts/build-core-apple.sh` if missing), and on `../apple-shared`
(`DringgAppCore`, `DringgAppleServices`: the platform-independent logic shared with the iOS app, ADR 0012).

```
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer   # xcode-select points at CLT here
cd apps/macos
swift build && swift test
Scripts/bundle.sh                       # -> build/macos-app/DringgPhone.app (release, universal arm64 + x86_64, signed for this Mac only)
DRINGG_MACOS_ARCHS=arm64 Scripts/bundle.sh   # faster Apple-silicon-only build
# distribution build that other Macs open without a Gatekeeper workaround (Developer ID + hardened runtime + notarization):
DRINGG_SIGN_IDENTITY="Developer ID Application: NAME (TEAMID)" DRINGG_NOTARY_PROFILE=dringg-notary Scripts/bundle.sh
# development copy that cannot touch the production app's data (own bundle id, folder, Keychain service, log subsystem):
DRINGG_BUNDLE_ID=org.dringg.phone.dev Scripts/bundle.sh ../../build/macos-app-dev
open -n ../../build/macos-app/DringgPhone.app
# live test through the real engine (account 1003 is reserved for this app):
DRINGG_IT_SERVER=127.0.0.1 DRINGG_IT_PASSWORD_1003=<EXT1003_PASSWORD from test-accounts.env> swift test
# the TLS tests also need the git-ignored test CA infrastructure/sip-test-server/certs/ca.crt (override: DRINGG_IT_CA_FILE)
```

The bundle script includes `assets/icons/app-icon.icns` as the Finder and Dock icon.

## Incoming ringtone

Incoming calls loop the supplied Universfield clip through `NSSound`, including while the window is focused or
closed to the menu bar. One loop covers all unanswered callers; answering, declining, cancellation, or engine shutdown
stops it when no caller remains. Incoming notifications are silent to avoid a second sound. The MP3 in
`Sources/DringgPhoneUI/Resources/ringtone.mp3` is a byte-for-byte copy of `assets/audio/ringtone.mp3`; SwiftPM and the
existing bundle script include it. Playback uses the system output device without opening the microphone.

`RingtoneControllerTests` cover call transitions, concurrent callers, shutdown, and resource decoding; shared store tests
cover immediate notification of accepted answer/decline actions. These new Apple tests require macOS and have not been
run from the Windows workspace where the ringtone was added.

## Shared logic lives in `apps/apple-shared` (APPLE-001)
Everything that does not need AppKit or SwiftUI moved to `apps/apple-shared` (see its README): the store (`Store/`),
accounts logic, presentation types (state, call card, call list, history, transfer, menu-bar state), dial logic, notification
decisions, network classifier/coalescing monitor, audio preference and device model, settings model, preferences, app
identity and the design TOKENS as plain values. The folder descriptions below still describe the feature areas; the files
named "pure", the models and the store are now in `DringgAppCore`, the Keychain, UserNotifications, microphone-permission and
`NWPathMonitor` implementations in `DringgAppleServices`.

What stays in `DringgPhoneUI` (macOS only):
- SwiftUI views (`*View.swift`, the Settings panes, `RootView`, `DringgPhoneApp`) and the SwiftUI/AppKit design-system layer
  (`DesignSystem/Colors.swift` builds `Color`/`NSColor` from the shared `ColorToken`s; `Tokens.swift` holds `dgText`,
  `dgAnimation`, `dgElevation`, `DGTypeStyle.font`, `DGMotion.animation`; `Components.swift`).
- AppKit integration: `AppDelegate`, `AppServices` (wiring, dock badge, quit alert), `MenuBarController`, `WindowPresenter`,
  `AppearanceApplier` (+ `AppearanceMode.appearanceName`), `NotificationDelegate`, `AppNavigation`/`AppTab`.
- Platform sources: `CoreAudioHardwareMonitor` (CoreAudio HAL), `SystemWakeSource` (`NSWorkspace`), the Settings window opener
  (`SettingsModel.openSystemWindow`).
- Because the shared models no longer know these implementations, their initialisers take them explicitly
  (`AudioDeviceModel(monitor:permission:)`, `NetworkMonitor(paths:wake:)`, `SettingsModel(opener:)`); the app passes the macOS ones.
- Tests: the logic tests moved with the logic (`apps/apple-shared/Tests`); the macOS tests are the AppKit/SwiftUI-dependent ones
  (`AppearanceTests`, `NavigationTests`, `WakeSourceTests`, `AudioMonitorTests`, `GeneralPaneTests`, `MotionTokenTests`).

## Layout
- `Sources/DringgPhone` thin `@main` executable. All app code is in the library `DringgPhoneUI` so it is unit-testable.
- `Sources/DringgPhoneUI/App` app entry, window, root view, termination handling.
- `Sources/DringgPhoneUI/DesignSystem` tokens from `docs/specifications/ui-design-system.md` (colours, spacing, radii,
  type, motion, elevation), state presentation, status pill, level meter, button styles, call-state badge,
  `DesignGallery` (debug menu "Debug > Design Gallery" in debug builds, and an Xcode `#Preview`).
- `Sources/DringgPhoneUI/Store` `AppStore` (`@MainActor @Observable`), pure `reduce(state, event, now:)`, `EngineClient`
  protocol (real wrapper + test fake).

- `Sources/DringgPhoneUI/Accounts` (MAC-004, MAC-010) `SecretStore` + `KeychainSecretStore` (generic-password items, service
  `org.dringg.phone.sip`, account = account UUID, `AfterFirstUnlockThisDeviceOnly`) + in-memory fake; `StoredAccount` (non-secret
  settings, mapped to the core's `SavedAccount`); `LegacyAccounts` (the retired `accounts.json`: read-only, used for the one-time
  migration and as a fallback); `AccountForm` (validation rules); accounts list and add/edit sheet.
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

- `Sources/DringgPhoneUI/History` (MAC-010) `HistoryRowPresentation` (pure row mapping), `HistoryModel` (paged read-through of
  `engine.history`), `HistoryView`. `Transfer` (MAC-010) `TransferPresentation`, `TransferSheetModel`, sheet and status line.
  `Store/AccountStorage.swift` loads the saved accounts and runs the one-time migration.

Planned folders, created by their tasks (not yet present): `URLHandling` (MAC-013). `Network` (MAC-014) exists, see below.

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
  tones go to the focused call only. Conference/merge and "transfer to another call" do not exist in the core and are not
  offered; blind and supervised (attended) transfer are (see below).

## Audio devices (MAC-009)
Microphone and Speaker pickers in Settings > Audio (the core has no
ringer device). Lists `engine.audioDevices()` with "System default" first and applies `setAudioDevices` immediately. The choice is
saved by device name + driver in UserDefaults (`<bundle id>.pref.audioDevices`), applied at launch and after every refresh; a
missing saved device means the system default plus a visible notice, and the choice is kept for when it is plugged back in.
The core cannot see hot-plug, so a CoreAudio listener (devices, default input, default output; debounced 300 ms) calls
`refreshAudioDevices()` off the main thread; `Event.audioDevicesChanged` reloads the list. No level meters (no core support yet).
The microphone status is read with `AVCaptureDevice.authorizationStatus`, and when it is
denied or restricted a notice ("Microphone access is off - the other party cannot hear you") with an Open System Settings
button appears in the Calls tab and in Settings > Audio.

**Microphone prompt before the first call.** `dringg.h` tells apps to obtain the microphone permission before the first
call (the core no longer stalls while the prompt is up, so this is the right UX rather than a workaround). `AppStore` asks first: before placing
or answering a call, if the status is `.notDetermined` it calls `AVCaptureDevice.requestAccess(for: .audio)` through the
`MicrophonePermissionChecking` protocol and waits for the answer, then proceeds whatever the answer was (denied = the notice
above). Authorized/denied/restricted never ask. Concurrent calls share one prompt, and a call that is answered again while the
prompt is up (button, notification action) is answered once; a call that ended meanwhile is not answered. The store's default
permission object never asks (tests); the app passes `SystemMicrophonePermission`.

## Bundle-derived data locations
`AppIdentity` maps the bundle identifier to: Application Support folder (`org.dringg.phone` -> `DringgPhone`, otherwise
`DringgPhone.<suffix>`; the core database `dringg.sqlite` lives in that folder), Keychain service (`<id>.sip`), log subsystem (`<id>`), UserDefaults keys (`<id>.pref.<name>`). The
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
  `SettingsModel` persists the last selected pane (`<bundle id>.pref.settingsPane`; unknown -> General). Main window tabs: Dial, Calls, History, Contacts.
  With no accounts the Dial tab shows "Add account..." which opens Settings on Accounts. Menu "Accounts..." does the same.
- Theme: `<bundle id>.pref.appearance` = `system` (default) | `light` | `dark`; unknown -> system. `AppearanceApplier` sets
  `NSApp.appearance` (nil for System) at launch from `DringgPhoneApp.init` and on every change, so every window, sheet and menu
  follows; the design-system colours are dynamic `NSColor`s and resolve from it. The applied mode is logged (category `appearance`).

## Accounts and secrets
- Passwords live only in the Keychain (and transiently in memory on the way to the engine). They are not in the core database
  (`SavedAccount` has no password field), UserDefaults, logs or `AppState`. Editing never shows the saved password; leave the
  field blank to keep it.
- **Persistence is the core's (ADR 0004, MAC-010).** The engine is created with `databasePath` =
  `<Application Support>/DringgPhone[.suffix]/dringg.sqlite` (the folder is created with mode 0700, the file by the core with
  0600). Saved account settings are `SavedAccount` rows (same UUID as the Keychain item and `AccountConfiguration.uuid`, so
  history rows link to accounts); call history is recorded by the core. The engine logs `persistence=enabled database=<path>`
  at info level (path only).
- The core has no "has a password" field: at launch an account has a password if the Keychain has an item for its UUID. (During
  the launch that migrates, and when the database is unavailable, the old file's flag is used, so a missing item still shows
  "Password required".)
- **One-time migration of `accounts.json`.** At launch, if persistence is on, `accounts.json` exists and the UserDefaults marker
  `<bundle id>.pref.accountsMigratedToCore` is not set: every account is saved with its own UUID and its file position as sort
  order (an account whose UUID is already in the database is skipped, so a retry never duplicates or overwrites). Only after ALL
  succeeded is `accounts.json` renamed to `accounts.migrated.json` (kept; a name that is taken gets `-2`, `-3`; never deleted)
  and the marker set. If any save fails, the file and marker stay untouched, a non-blocking message appears in Settings >
  General, and the session works from the file's accounts (merged with rows the database already has); the next launch retries.
  If only the rename fails the migration still counts as done (marker set) and a message says so. The Keychain is never touched.
  `accounts.json` is never written again; a file that cannot be parsed is reported and left untouched (not moved aside).
- **Database cannot be opened** (`.storage`: corrupt or newer file, no write access): the file is never modified or deleted. The
  engine starts WITHOUT persistence (history off), Settings > General shows the reason, the path and "Reveal in Finder", and the
  accounts are read from `accounts.json` (or `accounts.migrated.json`) read-only: they register and call normally, enabling or
  disabling works for the session, but adding, editing and removing are refused so nothing is lost. Fix or move the file and
  relaunch.
- The engine has no "update account", so editing removes and re-adds the engine account (the previous one is restored if the new one is rejected).
- TLS can be selected in the account form when the engine was created with it (see TLS below); if engine creation with TLS
  failed, the option shows "TLS (unavailable)" with the engine's reason. SRTP on a TLS account needs no opt-in (the SDES keys
  travel inside the encrypted signalling); the "Allow SRTP keys over unencrypted signalling" toggle appears only for non-TLS + SRTP.
  The account row shows "Signalling: TLS" or "Signalling: unencrypted" (signalling only; the media lock on a call still means
  `srtpActive`). There is no insecure-TLS option and no custom-CA setting.
- Unsigned/ad-hoc builds: the Keychain item's access list is tied to the code signature, so a rebuilt app may trigger a
  Keychain permission prompt for existing items. A stable identity (development or Developer ID) avoids this; the first
  build signed with a different identity asks once ("Always Allow").
- Manual check: `security find-generic-password -s org.dringg.phone.sip` lists items (add `-w` only on your own machine).

## History (MAC-010)
Third tab "History" (Cmd+3), a read-through of `engine.history(offset:limit:)`: newest first, pages of 50 loaded as the last rows
scroll into view, re-read (same range) on `Event.historyChanged`. Only the loaded pages are held (`HistoryModel`); nothing is
mirrored into `AppState`. A row shows direction/missed icon, display name or address, account, date and time ("Today"/"Yesterday"
or a locale-aware date), talk time for answered calls and a lock when the call used SRTP. Remote strings go through
`NotificationText`. Labels use only the entry's fields: "Missed" (incoming, unanswered, `missed`), "Not answered" (incoming,
unanswered, not missed), "Incoming", "Outgoing" (an outgoing call that did not connect also says "Not connected (status reason)").
The core infers missed vs declined from the end status (480/486/600/603 = declined), so "Not answered" is deliberately not
"declined by you". Double-click or Return, or the phone button, calls back through the Dial logic (`AppStore.placeCall`) using the
entry's account when it still exists and is registered (an existing but unregistered account is an inline error, not a silent
switch), otherwise the first registered account, with the recorded URI. Context menu: Call back, Copy number/address, Delete
entry. "Clear history..." asks first. The dock badge and missed-call counter are unchanged (cleared when the Calls tab is
viewed; the spec does not say that History clears them). Without a database the tab explains that calls are not recorded.

## Contacts

The native macOS Contacts tab (Cmd+4) supports creating, editing, searching, copying and confirmed deletion without
a SIP account or a running engine. Contacts have a required name and phone number/SIP address, plus optional email
and multiline notes. Text entry stays in the contact editor and does not send DTMF to a live call. Controls and
feedback are localized in English and French.

Call uses the Dial tab's selected registered account, falling back to the first registered account, and opens Calls
after the engine accepts it. The existing microphone prompt and engine/account/four-call checks apply; the dial
draft is preserved and failures appear in Contacts. Repeated clicks while a call request is pending are ignored.

Each row shows remote SIP availability with a color and readable label: Available, Busy, Away, Offline or Unknown.
Presence uses the configured account's SIP server and authenticated routes. Unsupported/rejected subscriptions and
disconnections remain Unknown; local registration never supplies a remote status. Offline/Unknown does not prevent
calling. The shared presence model watches the first 64 search matches while Contacts is visible and its main window
scene is active; a limit hint suggests narrowing search. Account, filter, visibility and connection changes retire obsolete
subscriptions, and delayed events cannot restore stale availability. Presence is neither persisted nor exported.

The address book uses the shared Apple contacts model and atomic file repository, stored in the bundle identity's
Application Support directory beside the database as `contacts.csv`. Failed loads block writes; failed saves leave
the previous book intact. macOS file dialogs import/export UTF-8 CSV with `name,address,email,notes` columns;
`name` and `address` are required, and telephone/SIP address aliases are accepted. Quoted commas/quotes, multiline
notes and a UTF-8 BOM are supported. Import validates the complete file before saving, skips duplicate destinations
and reports imported/skipped counts. Export includes the whole book while search is active. The portable format
matches Windows/Linux, iOS and Android and is limited to 5 MiB and 10,000 contacts. Name/address/email/notes limits
are 256/1024/320/4096 UTF-8 bytes. No system address-book permission or cloud synchronization is involved.
`ContactsFileAccess` performs bounded file reads and atomic export writes away from the main actor, brackets
security-scoped file access, and refuses exports that would replace the internal address book (including aliases
and links). Its tests cover portable round trips, invalid/oversized files and protected-file identities.

`NavigationTests` cover Cmd+4 and switching from Contacts to Settings/Dial; `UILocalizationTests` cover the Contacts
tab and French availability labels. `MacContactsCallTests` use the real shared store with isolated engine and
microphone fakes to cover selected-account routing, fallback, draft preservation, call guards, inline errors,
Offline presence remaining callable, prompt deferral and duplicate-click suppression. Shared Apple tests cover
CSV validation, transactional persistence and presence reconciliation.

Validation limitation (2026-11-16): the macOS additions were reviewed statically from a Windows workspace without
Swift, Xcode or AppKit. The new macOS tests have not been compiled or executed here. Run `swift build && swift test`
in `apps/macos` on a Mac with the core rebuilt from the same revision, then check the file dialogs, keyboard/VoiceOver
behavior and presence against a server that supports SIP SUBSCRIBE/NOTIFY.

## Robustness rules (MAC-FIX-003)
- Dismissed or ended call ids are tombstoned in `AppState.retiredCalls` (last 256, reset when the engine starts): a late or
  duplicate event for them is ignored, so a dismissed card never comes back. Call ids are unique within one engine lifetime.
- `answer`/`hangUp` mark a call as handled by the user only after the engine call succeeded; a refused answer or hang-up
  followed by the end of the call is a missed call. If the core's ENDED was folded in before a successful decline returned,
  the missed entry (and its notification) is retracted.
- Text from the network (SIP reason phrases in call failures, "No audio" and registration details and notices, remote names
  and URIs on cards and rows, account titles) goes through `NotificationText.sanitize` in the presentation types (control and
  bidi characters removed, length capped), not in views.
- History "Today"/"Yesterday" are decided from the injected `now` and the calendar's time zone; the words and time format
  follow the locale (older entries show a medium date and short time).
- The account form enforces the core's limits inline: user name, auth user name and display name at most 127 UTF-8 bytes,
  server and outbound proxy at most 255 bytes, registration expiry at most 86400 s.
- `CallNotifier` removes the notification of every call that left the missed list, even when the list was refilled in the same
  update.

## Blind transfer (MAC-010)
"Transfer..." appears on the call card and on call-list rows for ACTIVE calls (focused or held). The sheet takes a number or SIP
address with the dial field's input rules; the core validates it and its error shows in the sheet. `Event.callTransfer` is folded
by the reducer into `CallInfo.transfer` (forward-only; ACCEPTED may be skipped; FAILED is final until the user starts a new
transfer; nothing after ENDED) and shown on the card as Requested, Accepted, Transferring (trying/ringing), Transferred or the
dismissible "Transfer failed (status reason)"; Transfer is disabled while one is in flight. If the call ENDS while a transfer
is still Requested/Accepted/in progress (no final state: the peer may well have completed it), the reducer marks it
"outcome unknown": the card reads "Call ended" with the dismissible, neutral "Transfer outcome unknown" ("The call ended before
the transfer was confirmed. The other party may have completed it."), never "failed" or "Transferring...", and the ended card
does not auto-collapse until that message is dismissed. A FAILED delivered right before ENDED and a SUCCEEDED stay as they are. On success the core ends our leg and the
card ends with "Transferred". The core does not hold the call first; use Hold beforehand if the peer should not hear the
hand-over. The later desktop call-window extension adds supervised transfer through the core's attended-transfer API.

## Network changes and sleep (MAC-014)

`Sources/DringgPhoneUI/Network/` watches the network so calls and registrations survive a Wi-Fi switch, a cable plug or
a night's sleep. The core does the recovery (it debounces for 500 ms, resets the registration back-off, re-registers,
re-INVITEs live calls and ends a call with SIP 408 "no media after network change" if no audio arrives within 15 s);
the app only tells it when to start.

- `SystemPathSource` runs an `NWPathMonitor` on a private queue. The first report only sets the baseline; it never triggers.
- `PathChangePolicy` decides which later reports call `Engine.handleNetworkChange()`: unsatisfied to satisfied; while
  satisfied, a different primary interface type, a different set of available interface names, or a change in IPv4/IPv6
  support. Becoming unsatisfied does not call it (the return does), and identical updates do not.
- `SystemWakeSource` observes `NSWorkspace.didWakeNotification`: after sleep the path often looks unchanged while the
  sockets are dead, so every wake calls it too.
- `NetworkMonitor` coalesces triggers in a window of about 1 s (a wake plus a path change is one call) and skips the call
  when the path is unsatisfied at the end of the window. The call runs off the main actor (`AppStore.handleNetworkChange`).
- While the path is unsatisfied `store.state.network == .offline`: the account pill reads "No network", the account area
  and Settings > Accounts show "No network connection", the status bar shows the same, and it takes precedence over any
  registration failure text. Logs contain only the path status word, never addresses, SSIDs or interface names.
- Registration text follows the core's retry policy: 401, 403 and 407 are not retried by the core, so the account shows
  "Sign-in rejected - check the username and password" with Edit... (opens Settings > Accounts on that account) and Try again
  (`setRegistered(true)`); any other failure shows the SIP status and reason and that the app will retry automatically.
- A call that ends with 408 and the reason "no media after network change" reads "Call ended - connection lost".

Manual check for the owner (needs a real network change, not covered by the tests):

1. Place a call to 600 (echo) and talk for a moment.
2. Switch to another Wi-Fi network, or turn Wi-Fi off and on again.
3. Expected: a brief gap in the audio, then the call continues; or, if no audio returns within about 15 s, the call ends with
   "Call ended - connection lost". The account shows "No network connection" while offline and returns to Registered
   without any action.
4. Also try closing the lid for a minute and opening it: the account should be Registered again a few seconds after wake.
5. Check Console.app (subsystem of the app, category `network`) for "network path changed, re-registering" / "woke from sleep".

## Not handled yet
"Call back"/"Retry" on ended cards, call-quality hint from call statistics, level meters, conference and a history toggle in
Settings.

## Notes
- Deployment target is macOS 14: the lowest that provides Observation (`@Observable`). The prebuilt core is compiled
  for macOS 27.2, so the linker prints "built for newer macOS" warnings (no errors). They disappear when the core is
  built with `MACOSX_DEPLOYMENT_TARGET=14.0`.
- **TLS**: the engine is created with `enableTLS = true` and `tlsTrustMode = .system`: servers are verified (chain and host
  name) against the macOS system trust store. Revocation (OCSP/CRL) is not checked. There is no skip-verify and no user-facing
  custom CA. If creation with TLS fails, the app starts an engine without TLS, shows TLS as unavailable with the core's reason
  and logs it (`tls=unavailable reason=...`); a successful start logs `tls=enabled trust=system`. Live tests add the private
  test CA through an app-internal `EngineSetup.configuration(testTrustFile:)` only.
- The store keeps no passwords. Non-secret settings and call history are persisted by the core (see Accounts and secrets).
- The app is not sandboxed yet; the ad-hoc signed bundle asks for microphone access on first audio use
  (`NSMicrophoneUsageDescription`). The sandbox is REL work.
- Distribution signing: an ad-hoc or Apple Development signature only opens on the Mac that built it; another Mac
  quarantines the copy and Gatekeeper refuses it. `Scripts/bundle.sh` signs for distribution only when
  `DRINGG_SIGN_IDENTITY` names a "Developer ID Application" identity (never picked automatically): hardened runtime,
  secure timestamp and `Resources/DringgPhone.entitlements` (microphone only). With `DRINGG_NOTARY_PROFILE=<name>` it
  also uploads the app to Apple's notary service, waits, staples the ticket and runs `spctl`. Create the profile once:
  `xcrun notarytool store-credentials <name> --apple-id <id> --team-id <team>`. `DRINGG_HARDENED_RUNTIME=1` applies the
  hardened runtime and entitlements with a development identity, to try that configuration locally.
- Engine log lines go to the unified log as private (subsystem = bundle identifier, `org.dringg.phone` for the production app).
  View with `/usr/bin/log show --last 5m --info --predicate 'subsystem == "org.dringg.phone"'`.

## Languages

Text is localised through `Sources/DringgPhoneUI/Resources/Localizable.xcstrings` plus the shared catalogs of `apps/apple-shared`
(see its README) and `Resources/InfoPlist.xcstrings` (microphone prompt). Use `L("English text")` in views, never a bare literal:
SwiftUI literals read `Bundle.main` and stay English. `Scripts/bundle.sh` copies the SwiftPM resource bundles into
`Contents/Resources` (`Bundle.module` ends the process without them), compiles `InfoPlist.xcstrings`, and writes
`CFBundleLocalizations` from the languages found, so a new language needs only catalog entries.

Xcode may reorder the catalogs or mark an entry `stale` when it builds (it does not see `L(...)` call sites): expected and
harmless, see the "Languages" section of `apps/apple-shared/README.md`. Entries of `InfoPlist.xcstrings` with
`"shouldTranslate" : false` (the brand name) are not translated.


## Dedicated call window and supervised transfer (2026-11-17)

A new incoming or outgoing call reveals a separate 380×660 call window (320×480 minimum), preserving the main
workspace. Closing hides it without hanging up; the Calls tab/Go menu and notification routes reopen it. New call
returns to the main dialer. Missed-call acknowledgement requires the visible key call window.

Calls retain answer/decline/hangup, mute, hold/resume/switch, call state/duration/codec/security, in-call keypad and
inline microphone/speaker selection. Tone requests carry the explicit focused eligible call ID; typing in a field
or transfer sheet does not send tones. Existing normal ended-card dismissal timing remains, with missed/failure/
unread transfer outcomes retained.

Transfer now offers blind or supervised mode, a searchable local-contact picker and an editable number/SIP field.
Supervised mode holds the original and calls the recipient on that account. Complete transfer is enabled only
after answer and uses the Swift binding's genuine attended REFER/Replaces API. Return to caller ends consultation
and resumes the original; source resume/switch is guarded until completion or cancellation. The panel is available
on original rows as well as cards while the consultation is selected. Errors stay visible and the model handles
failed dialing, declined consultation, stale/duplicate work and unknown outcomes without declaring success.

See `../../docs/TEST_REPORT.md` for current tests/builds and native-window fixture scope. Real provider replacement,
physical audio and full bundled incoming/focus/accessibility checks remain separate gates. The shared Apple store
and binding additions do not add supervised-transfer UI to iOS.

## Transfer to a contact, with a number choice (2026-11-25)

The transfer sheet keeps one layout for both modes: the Blind / Supervised segmented control, then (when the address
book has entries) a contact search field and a Contact menu, then the number/SIP field, which always stays editable.
The contacts are the app's own address book (`ContactsModel`, the same instance as the Contacts tab; the sheet loads
it on demand if that tab was never opened). No second contacts source was added.

- The contact state moved out of the SwiftUI view into `TransferSheetModel` (`DringgAppCore`, shared with iOS):
  `contactQuery`, `contactChoices`, `selectContact`, `selectNumber`, `selectedContact`, `selectedNumberID`.
- **Several numbers.** The address book stores one number per entry and keeps addresses unique, and its CSV format is
  shared with the desktop and Android apps, so it was not changed. Entries with the same name (ignoring case and
  surrounding spaces) are shown as one person, "Alice · 2 numbers"; picking that person shows a second **Number** menu
  and Transfer / Call to consult stays disabled with "Choose which number to use." until one is chosen. Each number is
  labelled with the first line of its entry's notes when there is one ("602 · Desk"). A real multi-number contact
  record would need a schema change on every platform and is not part of this work.
- A person with one number fills the field at once. A picked address is passed to the core exactly as saved; editing
  the field afterwards returns to "Type a number". Searching lists a person when any of their entries matches, always
  with all their numbers; at most 64 people are listed.
- Both modes work for a typed number and for a picked contact: blind sends `transfer`, supervised holds the caller,
  calls the target, then **Complete transfer** or **Return to caller** in the call's supervised panel (unchanged).

Covered by `TransferContactTests` (11 tests, model only). **Not verified, needs your eyes:** the sheet's layout with
the two menus (light/dark, French, the 280-420 pt width), the Contact and Number menus themselves, and a real blind
and a real supervised transfer against a SIP provider. Nothing was launched; see `../../docs/TEST_REPORT.md`.

These changes are in the notarized build staged in `releases/` on 2026-11-25 (still not launched or visually checked).


Current local macOS receipt: `DRINGG_SIGN_IDENTITY=- pnpm build:macos` produced the arm64 release bundle at
`build/macos-app/DringgPhone.app` (`org.dringg.phone`); deep strict ad hoc signature verification passed. Native tests
passed 33 XCTest cases and four Swift Testing functions/five parameterized executions, including the isolated
real-AppKit singleton/hide/reopen fixture. Shared Apple tests passed 370 cases with seven live checks skipped.
These receipts do not include launching the normal bundle with saved accounts or making a real provider call.
