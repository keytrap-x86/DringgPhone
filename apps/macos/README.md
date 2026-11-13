# Dringg Phone for macOS

SwiftUI app as a SwiftPM package (ADR 0010). Depends on `bindings/swift` (`DringgKit`), which needs
`build/apple/DringgCore.xcframework` (rebuild with `scripts/build-core-apple.sh` if missing).

```
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer   # xcode-select points at CLT here
cd apps/macos
swift build && swift test
Scripts/bundle.sh                       # -> build/macos-app/DringgPhone.app (release, ad-hoc signed)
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

Planned folders, created by their tasks (not yet present): `Accounts` (MAC-004), `DialPad` (MAC-005), `CallCard`
(MAC-006), `CallList` (MAC-007), `Notifications` (MAC-008), `Audio` (MAC-009), `History` (MAC-010), `Settings`
(MAC-011), `MenuBar` (MAC-012), `URLHandling` (MAC-013), `Network` (MAC-014).

## Notes
- Deployment target is macOS 14: the lowest that provides Observation (`@Observable`). The prebuilt core is compiled
  for macOS 27.2, so the linker prints "built for newer macOS" warnings (no errors). They disappear when the core is
  built with `MACOSX_DEPLOYMENT_TARGET=14.0`.
- **TLS**: the engine is created with TLS only when a CA bundle path is supplied (`EngineSetup.configuration(caBundlePath:)`).
  The app passes none today, so TLS accounts do not work until the core can load a trust store (CORE-013). TLS
  verification is never disabled.
- The store keeps no passwords, no persistence and no Keychain (MAC-004 and later).
- The app is not sandboxed yet; the ad-hoc signed bundle asks for microphone access on first audio use
  (`NSMicrophoneUsageDescription`). Entitlements, sandbox, Developer ID signing and notarisation are REL work.
- Engine log lines go to the unified log as private (`subsystem org.dringg.phone`).
  View with `/usr/bin/log show --last 5m --info --predicate 'subsystem == "org.dringg.phone"'`.
