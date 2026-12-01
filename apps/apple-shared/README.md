# apps/apple-shared: logic shared by the macOS and iOS apps (APPLE-001, ADR 0012)

A SwiftPM package (swift-tools 6.0, Swift 6 mode, macOS 14, iOS 17) with two libraries:

| Target | Purpose | May import |
|---|---|---|
| `DringgAppCore` | Pure logic: store, reducer, models, presentation, tokens, preferences. | `Foundation`, `Observation`, `os`, `DringgKit` only |
| `DringgAppleServices` | Implementations on Apple frameworks that exist on macOS AND iOS. | Core + `Security`, `UserNotifications`, `AVFoundation`, `Network`, `CryptoKit`; never AppKit, UIKit, SwiftUI |

iOS 17 is the floor because the store and the models use `@Observable` (Observation: iOS 17, macOS 14). The binding package
(`bindings/swift`, `DringgKit`) declares iOS 16, which is lower and therefore compatible.

## The import rule
`DringgAppCore` must not import AppKit, UIKit, SwiftUI, UserNotifications, AVFoundation, CoreAudio, Network, Security or any other
UI/system-service framework. `os` (the `Logger`) is the one addition beyond Foundation, Observation and DringgKit: it exists on
every Apple platform and replacing it would change the app's logging. `ImportRuleTests` (in `DringgAppCoreTests`) greps the
target's sources and fails on a violation; `DringgAppleServices` is checked for UI frameworks.

## What lives where
`DringgAppCore/`
- `Store/` `AppStore` (`@MainActor @Observable`), `Models`, pure `reduce`, `EngineClient` (+ the DringgKit-backed client), `AccountStorage`,
  `RegistrationNotice`.
- `Accounts/` `AccountForm`, `StoredAccount`, `LegacyAccounts`, the `SecretStore` protocol and `InMemorySecretStore`.
- `DesignSystem/` `StatePresentation`, tokens (`Tokens.swift`, `Colors.swift`, `LevelMath.swift`, `MobileTokens.swift`).
- `DialPad/`, `CallCard/`, `CallList/`, `History/`, `Transfer/` (pure rules, presentation, models), `MenuBar/` (`MenuBarState`, `MenuBarModel`,
  `QuitPolicy`, `DockBadge`), `Notifications/` (`NotificationText`, `CallNotifier`, `NotificationCenterProtocol`, the no-op center),
  `Network/` (`NetworkPathSnapshot`, `PathChangePolicy`, `NetworkMonitor`, the `NetworkPathSource`/`WakeSource` protocols),
  `Audio/` (`AudioPreference`, `AudioDeviceModel`, `AudioHardwareMonitor` protocol, `MicrophoneAccess`), `Settings/`, `App/`
  (`AppIdentity`, `AppPreferences`, `AppearanceMode`), `Push/` (PUSH-002: `PushCallMachine` = the pure push <-> INVITE rules with
  `PushPayload`/`PushCallCommand`/`PushDiagnostics`; `GatewaySettings` + `UserDefaultsGatewaySettingsStore`, `VoIPPushIdentity`
  (Team ID from `AppIdentifierPrefix`, token hex, push parameters), `GatewayCertificate` (CA import), `BackgroundCallsStatus`).
  `AppStore.setPushParameters(_:for:)` attaches RFC 8599 push parameters to one saved account and re-adds it when they change.

`Push/HostedGateway.swift` connects saved SIP accounts automatically to the hosted realtime service. Native Apple
cryptography provides P-256 installation enrollment; the private key and bearer are saved in Keychain before the first
request so a lost response reuses the same identity. Account membership uses the shared credential-derived SHA-256 proof
and never uploads a provider password for presence. Host identity uses RFC 5952 compressed IPv6 hex and transitional
IDNA mapping compatible with Android and the gateway; canonicalization performs no DNS lookup. Devices with the same SIP credentials see one desktop-first master;
account membership remains separate from tenant-wide access. Original provider settings and credentials stay native. Presence-only groups retain direct SIP routes. If that account
was already enabled for hosted calling, the gateway returns a generated per-device TLS/SRTP route automatically. The
client withdraws readiness, commits the route and fail-closed marker in native storage, then replaces only an idle
registration through the atomic `dg_account_remove_if_idle` command. It advertises readiness after the new registration
actually succeeds. Provider edits immediately use their new original credentials while matching runs; an older account
route is never reused for the edited identity. Existing protected routes remain fail closed if the vault is unreadable.
Route refreshes, account edits, enable/delete actions and push-parameter updates share an account-scoped async queue;
automatic work reads the latest profile after entering the queue, preserving the user's newer settings.

The model publishes credential-free observations, renews a three-second lease through an independent one-second HTTPS heartbeat
with at most one second of held polling, and reports only enabled, actually registered accounts as ready. A fresh observation of another master suppresses
only a new incoming provider fork before notification/ringtone/CallKit projection; the native core sends branch-local 486.
Missing or expired observations retain normal provider fallback and never preempt an existing call. iOS suspends the
connection in the background; automatic presence does not add hosted APNs delivery. Automatic gateway SIP routing on
iOS retains its existing requirement for verified TLS trust from the installed gateway CA. Existing private APNs wiring remains
separate. Product app constructors inject `HostedInstallationCrypto`; shared store fixtures default to no automatic network
bootstrap. Settings displays master devices directly without association codes.

The main macOS window and iOS Keypad show a compact receiving-calls row below the account header. It uses neutral
styling and a single-line destination; long device names truncate visually while remaining available to accessibility.
The eligible **Receive here** action is shown only for another destination, and **Use automatic selection** lives in
the adjacent options menu. Unknown state is one quiet reconnecting row. The account title appears only when several
accounts make its scope ambiguous. Both actions call the account-scoped `/v1/realtime/master` endpoint. The displayed destination
changes only after an authoritative observation arrives; pending, rejection and unknown/offline states remain explicit.
A preference applies to future incoming calls and never issues native call/account commands or interrupts an existing call.
Older held observations cannot replace a newer acknowledged selection.

Native registration, account availability and network changes invalidate stale readiness and wake retry backoff immediately.
Held polls wait at most one second; heartbeat attempts start at one-second intervals, with a 2.5-second realtime request
deadline. Slow route acknowledgements and native Keychain reads run outside the heartbeat. Sync, master commands and
shutdown withdrawal share a cancellable serial gate. Maintenance retries remain bounded to three seconds. A changed authoritative master
or local readiness signal prompts an existing-route probe for the affected unrouted account, with signals coalesced and a
two-second per-account cooldown; the thirty-second maintenance check is retained. These latency bounds exclude network,
server configuration and SIP registration delays.
The lease opt-in and generated-route readiness are sent in headers, retaining the existing JSON protocol. A ready
account is marked gateway-ready only after its accepted generated route is actually registered in the native engine;
a delayed route response cannot relabel a direct registration. Both three-second and legacy fifteen-second response
bodies are accepted, but local authority always expires three seconds after request start, using a monotonic clock.
A scheduled expiry updates the main notice even without another model event. Brief transport jitter keeps an existing
observation only through that original deadline.

An actual app shutdown withdraws ready/enabled eligibility using the cached session, with a two-second deadline;
iOS background suspension retains mobile push eligibility. Abrupt loss still relies on the server lease expiry.

`Handoff/` holds "Move to device" (moving an active call to another device of the same account through provider call
parking, the gateway's `/v1/handoff/*` endpoints) and the directed call pickup, ported from the Android core-logic (the most
recent reference) with its corrected behaviours. `HandoffModel` is a pure state machine: unlike Kotlin it never calls the
engine; it returns effects (gateway requests, place a call, hang one up) and takes their answers back (`parkSent`, `placed`),
with time passed in. `HandoffCoordinator` (owned by `AppStore`, main actor) runs every input through one serial job queue,
announces the party of every retrieve/takeover/pickup call before it is placed (`PartyMemo`, the one party override, memory
only), re-arms one timer at the model's deadline and exposes `display(_:)` for screens. Platforms inject `placeCall`/`hangUpCall`
(iOS: CallKit). `HandoffGatewayClient` (inside `HostedGatewayModel`) runs the requests one at a time, each bounded to 3 s,
outside the realtime gate and independent of the iOS suspension. Sync sends `X-Dringg-Realtime-Handoff: 1`; without
`handoff_revision` in the answer (or with no linked account) no handoff request is ever made and Move is hidden. The listing
follows `handoff_revision` only (paced to one per 3 s), peers are fetched only while the Move sheet is open (every 5 s at
most; a move needs a fetch younger than 15 s), failures back off 2..60 s, a 429 waits `Retry-After`, a 404 on the list locks
handoff requests out for 15 minutes, and at most 30 handoff requests go out per minute (refreshes at most 20; actions run
on their own queue, never behind a refresh, refused rather than delayed past the total). It decodes strictly (`StrictJSON`: duplicate keys, unknown fields, numbers forms; one bad listing record is dropped alone).
`HostedGatewayTransport.handoff` returns the raw HTTP status (409/400/403/404 matter). Per-account settings (`HandoffPrefs`):
defaults keys `park.template.<uuid>`, `park.slots.<uuid>`, `pickup.code.<uuid>`, cleared with the account. The slot and the caller
fields never reach a log or storage; every type carrying them prints `<redacted>`. Tests: `HandoffModelTests`,
`HandoffWireTests`, `HandoffPresentationTests`, `HandoffCoordinatorTests`, `HandoffGatewayClientTests` and one
`HostedGatewayTests` case (the park ring-back stays answerable while another device is master).

`DringgAppleServices/`: `KeychainSecretStore`, `SystemNotificationCenter` + `makeDefaultNotificationCenter()`,
`SystemMicrophonePermission`, `SystemPathSource` (`NWPathMonitor`) and the `NWPath` initialiser of `NetworkPathSnapshot`.

`Contacts/ContactsModel.swift` supplies the local address-book model and UTF-8 CSV interchange used by iOS. The model
requires a successful load before mutation and changes its visible snapshot only after the repository saves. The
`ContactsRepository` protocol is asynchronous; `DringgAppleServices.FileContactsRepository` is an actor with bounded reads
and atomic replacement, separate from UI execution. The versioned private CSV keeps stable UUIDs; exported CSV omits
internal IDs and matches desktop/Android (`name,address,email,notes`). `ContactsTests` shares the portable fixture with
those platforms; `FileContactsRepositoryTests` covers reopening and corrupt-file preservation. These additions were
statically reviewed on Windows; their Swift build and test run still require macOS/Xcode.

Not here, platform specific: SwiftUI/AppKit views, AppDelegate, status item, window handling, `NSApp` appearance, the CoreAudio HAL
hot-plug monitor, `NSWorkspace` wake source, `UNUserNotificationCenterDelegate` (uses `NSApp.isActive`). The iOS app supplies UIKit
equivalents (for example a `UIApplication` lifecycle based wake/foreground source, `AVAudioSession` route monitoring, CallKit).

Models that need a platform piece take it as an initialiser argument instead of a default: `AudioDeviceModel(store:monitor:permission:)`,
`NetworkMonitor(store:paths:wake:)`, `SettingsModel(opener:)`.

## Token sets
- Desktop (`DGSpace`, `DGRadius`, `DGStroke`, `DGSize`, `DGTypeStyle`, `DGMotion`, `DGElevation`, `DGColor`/`ColorToken`): the values of
  `docs/specifications/ui-design-system.md` sections 2-5, as numbers and hex values. Spacing, radii, stroke, motion, elevation and
  colours are the same on mobile (the spec gives no mobile variants).
- Mobile (`DGMobile`): touch target 44 pt, row 56, icon 20 (call controls 24), pill 24, dial key at least 72 x 56, call controls at least 56,
  banner buttons at least 48, 16 pt gutters, tablet breakpoint 600, tab bar items, and the mobile type scale
  (`DGMobile.TypeStyle`: caption 12/16, label 13/18, body 16/22, title 17/24, heading 22/28, display 34/40 tabular) with the iOS
  Dynamic Type style the spec maps each role to (label has none in the spec). Tests: `MobileTokenTests`.
- SwiftUI `Color`/`Font` (macOS app) and `UIColor`/`UIFont` (iOS app) are built from these values by the app, not here. `ColorToken.hex(_:)`
  takes `DGColorScheme` (`.light`/`.dark`).

## How the iOS app consumes it
The Xcode project of the iOS app adds this package as a local Swift package and links `DringgAppCore` and `DringgAppleServices`
(SwiftPM alone cannot produce an iOS app bundle). View controllers render display models from the presentation types and forward
intents to `AppStore`; no logic in view controllers. The iOS app creates `AudioDeviceModel` / `NetworkMonitor` / `SettingsModel` with its
own platform sources. Building for iOS needs the iOS slices in `build/apple/DringgCore.xcframework` (BUILD-050).

## Build and test
```
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
cd apps/apple-shared
swift build && swift test
```
Live tests (`LiveTests`) stay skipped unless `DRINGG_IT_SERVER` is set, as before. `KeychainSecretStoreTests` uses the real Keychain
with a throw-away service name.

## Languages

User-facing text is in String Catalogs: `Sources/DringgAppCore/Resources/Localizable.xcstrings` and
`Sources/DringgAppleServices/Resources/Localizable.xcstrings` (English is the development language, the key is the English text;
French is the first translation). Code writes `L("English text")` (see `Strings.swift`, which always reads the target's own
`Bundle.module`); interpolations become format arguments and plurals are catalog variations. Adding a language = adding its
translations to the catalogs (here, in `apps/ios` and the two `InfoPlist.xcstrings`); `LocalizationTests` fail while
a key lacks a translation or a key used in code is missing. Tests run in English (`AppLanguage.override`, pinned under XCTest);
`AppLanguage.with("fr") { ... }` checks another language. Building needs Xcode (`xcstringstool`); the command-line tools alone cannot
compile catalogs.

Xcode re-syncs every catalog it builds: it may reorder keys, mark an entry `"extractionState" : "stale"` (it cannot see `L(...)`
call sites, so this is expected and harmless: leave it, the tests ignore the marker and the key stays in use), add a key it
extracts with no French (translate it, or the test fails), and extract `CFBundleDisplayName` / `CFBundleName` into
`InfoPlist.xcstrings` (kept as `"shouldTranslate" : false`: the brand name is not translated). Never "Remove stale strings" in
Xcode without checking the key is unused in code. The code check treats `%@`, `%lld` and `%f` as one placeholder (the type of an
interpolation is unknown without a compiler): when the same text is used with a String and with an Int, add both keys by hand.
