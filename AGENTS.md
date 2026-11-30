# DringgPhone engineering instructions

DringgPhone is a SIP softphone: one C++ SIP core (`core/`, PJSIP) and three applications on top of it: the desktop app in `apps/desktop-mygo` (Go/MyGo, macOS and Windows), the iOS app in `apps/ios` (with the shared Swift package `apps/apple-shared` and `bindings/swift`) and the Android app in `apps/android` (with `bindings/kotlin`). `infrastructure/` holds the SIP test server and the push gateways. Keep the repository lean: no new long-form status, progress or parity documents; durable facts go in the README or the `docs/` folder of the app they describe.

## Validation and handoff

Never mark a feature or operating system verified without executed evidence, and say what was not executed. No secrets in logs, snapshots, receipts or web storage. All blocking core calls run off the UI thread. Do not push, deploy, publish, or use distribution signing identities without explicit authorization. Local ad hoc development signing is part of the authorized build workflow.

## Apple artifact signing

Standing user instruction (2026-11-27): sign and notarize Apple release artifacts prepared for delivery in requested builds. For macOS, use the existing `Developer ID Application: Eugene BALL (5547MCNU8G)` identity and the existing `dringg-notary` keychain profile; the downloaded certificate is `~/Downloads/developerID_application.cer`. Use hardened runtime, secure timestamps, and only necessary entitlements; sign nested code first, staple the accepted ticket, and verify signatures, tickets, and Gatekeeper on the final extracted artifact. Keep private keys and notarization secrets in their existing stores and out of logs. This instruction authorizes signing and notarization for requested Apple builds; publishing, pushing, and deployment still need their own authorization. Local intermediate smoke packages may remain ad hoc, but delivered Apple releases must follow this instruction.

## Desktop app (Go/MyGo)

The desktop app is the native Go/MyGo application in `apps/desktop-mygo`. Read that app's `docs/conventions.md` and `docs/ui-spec.md` before changing it, and `docs/packaging.md` before touching a build, release or update script. Preserve the other applications and unrelated local edits. Use the installed MyGo source/API documentation and existing `kit`/tokens; no webview.

Run checks from that module through `./scripts/env.sh` or `make check`. Agents must use headless tests/PNG renders only: never launch the app, `mygo dev`, live SIP tests or deployed hosted services. Never access production application data or real credential stores. Development identity: `org.dringg.phone.mygo.dev`. Windows/Linux cross-compilation is not runtime verification. Recommendations remain proposals until accepted.

Native autopilot uses the pinned local module `apps/desktop-mygo/internal/nativeautomationbridge` and actual native windowHost memory tests (`autopilot_native_test.go`). Keep the nested module in build/vet/module/test/cross checks and in no-web source scanning. Do not patch the SDK cache, expose a general automation listener, store field values/Context in probes, bypass native widget handlers or weaken tracked-account ownership/cancellation. Real GUI/provider autopilot runs remain owner-operated.
