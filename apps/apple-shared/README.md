# apps/apple-shared: logic shared by the macOS and iOS apps (APPLE-001, ADR 0012)

A SwiftPM package (swift-tools 6.0, Swift 6 mode, macOS 14, iOS 17) with two libraries:

| Target | Purpose | May import |
|---|---|---|
| `DringgAppCore` | Pure logic: store, reducer, models, presentation, tokens, preferences. | `Foundation`, `Observation`, `os`, `DringgKit` only |
| `DringgAppleServices` | Implementations on Apple frameworks that exist on macOS AND iOS. | Core + `Security`, `UserNotifications`, `AVFoundation`, `Network`; never AppKit, UIKit, SwiftUI |

iOS 17 is the floor because the store and the models use `@Observable` (Observation: iOS 17, macOS 14). The binding package
(`bindings/swift`, `DringgKit`) declares iOS 16, which is lower and therefore compatible.

## The import rule
`DringgAppCore` must not import AppKit, UIKit, SwiftUI, UserNotifications, AVFoundation, CoreAudio, Network, Security or any other
UI/system-service framework. `os` (the `Logger`) is the one addition beyond Foundation, Observation and DringgKit: it exists on
every Apple platform and replacing it would change the app's logging. `ImportRuleTests` (in `DringgAppCoreTests`) greps the
target's sources and fails on a violation; `DringgAppleServices` is checked for UI frameworks.

## What lives where
`DringgAppCore/` (folders as in the macOS app)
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
translations to the catalogs (here, in `apps/macos`, `apps/ios` and the two `InfoPlist.xcstrings`); `LocalizationTests` fail while
a key lacks a translation or a key used in code is missing. Tests run in English (`AppLanguage.override`, pinned under XCTest);
`AppLanguage.with("fr") { ... }` checks another language. Building needs Xcode (`xcstringstool`); the command-line tools alone cannot
compile catalogs.

Xcode re-syncs every catalog it builds: it may reorder keys, mark an entry `"extractionState" : "stale"` (it cannot see `L(...)`
call sites, so this is expected and harmless: leave it, the tests ignore the marker and the key stays in use), add a key it
extracts with no French (translate it, or the test fails), and extract `CFBundleDisplayName` / `CFBundleName` into
`InfoPlist.xcstrings` (kept as `"shouldTranslate" : false`: the brand name is not translated). Never "Remove stale strings" in
Xcode without checking the key is unused in code. The code check treats `%@`, `%lld` and `%f` as one placeholder (the type of an
interpolation is unknown without a compiler): when the same text is used with a String and with an Int, add both keys by hand.
