# ADR 0010 — macOS app is a SwiftPM package
Status: accepted (2026-11-13)

**Context.** The macOS app (apps/macos) needs a build that works headless with `DEVELOPER_DIR` (xcode-select points
at the Command Line Tools), is reviewable as text, and keeps app code unit-testable. A hand-written `.xcodeproj`
is opaque and merge-hostile; generators (XcodeGen) add a tool dependency.

**Decision.** `apps/macos` is a Swift package (swift-tools 6.0, Swift 6 mode, macOS 14 floor for Observation):
library `DringgPhoneUI` (all app code), thin executable `DringgPhone` (`@main`), test target, and
`Scripts/bundle.sh` which builds release and assembles `build/macos-app/DringgPhone.app` (Info.plist with bundle id
`org.dringg.phone` and `NSMicrophoneUsageDescription`, ad-hoc `codesign -s -`). It depends on `bindings/swift` by
path. No third-party packages.

**Consequences.**
- XCUITest-based UI tests (MAC-015) need an Xcode project wrapper around the package, or a different approach
  (for example accessibility-API driven tests against the bundled app).
- App Store or notarised distribution needs a real signing step (Developer ID or distribution identity, hardened
  runtime, entitlements, sandbox decision per ADR 0005 R-01) added by the REL tasks; the script only ad-hoc signs.
- Asset catalogues, Info.plist keys and entitlements are produced by the bundle script, not by Xcode.
- The prebuilt core (macOS 27.2) forces linker "newer macOS" warnings until it is built for the macOS 14 target.
