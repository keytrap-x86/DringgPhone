# DringgPhone engineering instructions

The native macOS source (`apps/macos` and `apps/apple-shared`) is the functional reference. The Tauri v2 migration lives in `apps/tauri`; keep existing applications intact. Reuse the SIP core and the GUI-independent Rust crates under `apps/desktop/crates`.

## UI SDK

Before using UI SDK, follow its installed official skill and read `apps/tauri/node_modules/@ui-sdk/svelte/docs/llms.txt`. When creating a component, search the installed `docs/core.md` by heading and read `docs/rendering.md`. Read the relevant component documentation before implementation. Use `@ui-sdk/svelte` and `@ui-sdk/core` as the behavior foundation, Svelte 5 runes, strict TypeScript, Tailwind v4, and Lucide. Do not replace UI SDK with a different component library.

## Validation and handoff

Keep `docs/FEATURE_PARITY.md`, `ARCHITECTURE.md`, `DESIGN_SYSTEM.md`, `IMPLEMENTATION_PLAN.md`, `PROGRESS.md`, and `TEST_REPORT.md` current. Never mark a feature or operating system verified without executed evidence. No secrets in logs, snapshots, or web storage. All blocking core calls run off the webview/event thread. Use bounded native commands and least privilege capabilities. Do not push, deploy, publish, or use distribution signing identities without explicit authorization. Local ad hoc development signing is part of the authorized build workflow.

## Apple artifact signing

Standing user instruction (2026-11-27): sign and notarize Apple release artifacts prepared for delivery in requested builds. For macOS, use the existing `Developer ID Application: Eugene BALL (5547MCNU8G)` identity and the existing `dringg-notary` keychain profile; the downloaded certificate is `~/Downloads/developerID_application.cer`. Use hardened runtime, secure timestamps, and only necessary entitlements; sign nested code first, staple the accepted ticket, and verify signatures, tickets, and Gatekeeper on the final extracted artifact. Keep private keys and notarization secrets in their existing stores and out of logs. This instruction authorizes signing and notarization for requested Apple builds; publishing, pushing, and deployment still need their own authorization. Local intermediate smoke packages may remain ad hoc, but delivered Apple releases must follow this instruction.

## MyGo desktop continuation

The separate native Go/MyGo rewrite lives in `apps/desktop-mygo`; its GPUI parity inventory is `apps/desktop-mygo/docs/parity.md`, with decisions and execution limits in `docs/parity-gaps.md` beside it. Read that app's `docs/conventions.md` and `docs/ui-spec.md` before changing it. Preserve the other applications and unrelated local edits. Use the installed MyGo source/API documentation and existing `kit`/tokens; no webview.

Run checks from that module through `./scripts/env.sh` or `make check`. Agents must use headless tests/PNG renders only: never launch the app, `mygo dev`, live SIP tests or deployed hosted services. Never access production application data or real credential stores. Development identity: `org.dringg.phone.mygo.dev`. Windows/Linux cross-compilation is not runtime verification. Update parity states from executed evidence and existing explicit decisions; recommendations remain proposals until accepted.

Native autopilot uses the pinned local module `apps/desktop-mygo/internal/nativeautomationbridge` and actual native windowHost memory tests (`autopilot_native_test.go`). Keep the nested module in build/vet/module/test/cross checks and in no-web source scanning. Do not patch the SDK cache, expose a general automation listener, store field values/Context in probes, bypass native widget handlers or weaken tracked-account ownership/cancellation. Real GUI/provider autopilot runs remain owner-operated.
