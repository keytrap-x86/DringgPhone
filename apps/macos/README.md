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

Planned folders, created by their tasks (not yet present): `CallList` (MAC-007), `Audio` (MAC-009), `History` (MAC-010),
`Settings` (MAC-011), `URLHandling` (MAC-013), `Network` (MAC-014).

## Bundle-derived data locations
`AppIdentity` maps the bundle identifier to: Application Support folder (`org.dringg.phone` -> `DringgPhone`, otherwise
`DringgPhone.<suffix>`), Keychain service (`<id>.sip`), log subsystem (`<id>`), UserDefaults keys (`<id>.pref.<name>`). The
production identifier yields exactly the pre-existing names, so nothing migrates. A process that is not an `.app` bundle
(`swift test`, `swift run`) uses `org.dringg.phone.unbundled`, never the production data.

## Notifications, menu bar, dock
- Authorization is requested once, when the first account registers (not at launch). If denied, the Accounts tab shows a
  one-line hint; the in-window banner always works. Incoming notifications use the default sound and the default
  (active) interruption level: time-sensitive needs a restricted entitlement an ad-hoc build cannot carry.
- Not shown as a banner while the app is active with a key window (willPresent). Missed calls (ringing call that ended
  without the user answering or declining) post a passive notification and count on the dock badge until the Calls tab is viewed.
- Status item (AppKit): icon reflects no accounts / registering / registered / failed / in call / incoming. The "App"
  section at the bottom of the Accounts tab holds "Show menu-bar item" and "Keep running in the menu bar when the window is
  closed" (both default on). Quit asks for confirmation while calls are live.

## Accounts and secrets
- Passwords live only in the Keychain (and transiently in memory on the way to the engine). They are not in
  `accounts.json`, UserDefaults, logs or `AppState`. Editing never shows the saved password; leave the field blank to keep it.
- **Interim persistence**: non-secret settings are stored by the app in
  `~/Library/Application Support/DringgPhone/accounts.json` (atomic write, mode 0600) until the core's SQLite persistence
  (CORE-021, ADR 0004) exists; then the core owns them and `AccountRepository` is deleted.
- On launch the store reads the settings, fetches each password from the Keychain and calls `addAccount`. If a saved
  password is missing or unreadable the account stays in the list as "Password required" (edit it to enter the password again).
- The engine has no "update account", so editing removes and re-adds the engine account (the previous one is restored if the new one is rejected).
- TLS is shown as unavailable (no trust store, CORE-013) and cannot be selected. SRTP optional/mandatory on a non-TLS account
  needs the explicit "Allow SRTP keys over unencrypted signalling" opt-in (the core refuses it otherwise). There is no insecure-TLS option.
- Unsigned/ad-hoc builds: the Keychain item's access list is tied to the code signature, so a rebuilt app may trigger a
  Keychain permission prompt for existing items until Developer ID signing (REL).
- Manual check: `security find-generic-password -s org.dringg.phone.sip` lists items (add `-w` only on your own machine).

## Not handled yet
Multi-call management (MAC-007: choosing the focused call, swap, transfer, merge, add call), "Call back"/"Retry" on ended
cards, call-quality hint from call statistics, audio device UI, history, settings other than accounts.

## Notes
- Deployment target is macOS 14: the lowest that provides Observation (`@Observable`). The prebuilt core is compiled
  for macOS 27.2, so the linker prints "built for newer macOS" warnings (no errors). They disappear when the core is
  built with `MACOSX_DEPLOYMENT_TARGET=14.0`.
- **TLS**: the engine is created with TLS only when a CA bundle path is supplied (`EngineSetup.configuration(caBundlePath:)`).
  The app passes none today, so TLS accounts do not work until the core can load a trust store (CORE-013). TLS
  verification is never disabled.
- The store keeps no passwords. Persistence of non-secret settings is app-side and interim (see Accounts and secrets).
- The app is not sandboxed yet; the ad-hoc signed bundle asks for microphone access on first audio use
  (`NSMicrophoneUsageDescription`). Entitlements, sandbox, Developer ID signing and notarisation are REL work.
- Engine log lines go to the unified log as private (subsystem = bundle identifier, `org.dringg.phone` for the production app).
  View with `/usr/bin/log show --last 5m --info --predicate 'subsystem == "org.dringg.phone"'`.
