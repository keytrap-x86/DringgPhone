# ADR 0012 — iOS app in UIKit; app logic shared with macOS in a Swift package
Status: decided by the owner (2026-11-14: "making the iOS app with UIKit for native performance"); structure by the architect

**Context.** The brief planned Swift/SwiftUI for iOS. The macOS app (SwiftUI) keeps all behaviour in pure, tested
Swift — reducer, intents, presentation — with thin views. The owner wants UIKit on iOS.

**Decision.**
1. The iOS UI is written in UIKit, programmatically (no storyboards): view controllers render display models and
   forward intents; no logic in view controllers.
2. The pure logic of the macOS app moves into a shared Swift package, `apps/apple-shared` (`DringgAppCore`), with
   no AppKit, UIKit or SwiftUI imports. The macOS SwiftUI app and the iOS UIKit app both depend on it. Logic is
   written and tested once; the macOS app keeps its behaviour and tests.
3. iOS call handling goes through CallKit; audio starts only when CallKit activates the audio session, which
   needs an explicit hook in the core ABI (CORE-039). Background incoming calls need PushKit and a push-capable
   server (ADR 0007): out of the box the app receives calls only while it is in the foreground.
4. The core is delivered to both Apple apps as one xcframework with macOS, iOS-device and iOS-simulator slices,
   built from pinned sources of PJSIP, OpenSSL and Opus (BUILD-050).

**Consequences.** Two UI layers on Apple platforms (SwiftUI on macOS, UIKit on iOS) over one logic package. The
iOS app needs an Xcode project (SwiftPM alone cannot produce an iOS app bundle). Known gaps on iOS until further
core work: TLS verification against the system trust store (iOS cannot enumerate system roots, so only
`FILE_ONLY` trust works today — CORE-040), and everything that needs a physical iPhone (CallKit UI, real audio
routes, push) is unverified until the owner tests on a device. The simulator covers registration, calls with the
null audio device, and UI tests.
