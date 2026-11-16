# DringgPhone engineering instructions

The native macOS source (`apps/macos` and `apps/apple-shared`) is the functional reference. The Tauri v2 migration lives in `apps/tauri`; keep existing applications intact. Reuse the SIP core and the GUI-independent Rust crates under `apps/desktop/crates`.

## UI SDK

Before using UI SDK, follow its installed official skill and read `apps/tauri/node_modules/@ui-sdk/svelte/docs/llms.txt`. When creating a component, search the installed `docs/core.md` by heading and read `docs/rendering.md`. Read the relevant component documentation before implementation. Use `@ui-sdk/svelte` and `@ui-sdk/core` as the behavior foundation, Svelte 5 runes, strict TypeScript, Tailwind v4, and Lucide. Do not replace UI SDK with a different component library.

## Validation and handoff

Keep `docs/FEATURE_PARITY.md`, `ARCHITECTURE.md`, `DESIGN_SYSTEM.md`, `IMPLEMENTATION_PLAN.md`, `PROGRESS.md`, and `TEST_REPORT.md` current. Never mark a feature or operating system verified without executed evidence. No secrets in logs, snapshots, or web storage. All blocking core calls run off the webview/event thread. Use bounded native commands and least privilege capabilities. Do not push, deploy, publish, or use distribution signing identities without explicit authorization. Local ad hoc development signing is part of the authorized build workflow.
