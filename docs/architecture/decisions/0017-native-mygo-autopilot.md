# 0017 — Native widget autopilot through the pinned MyGo surface connection

Date: 2026-11-26. Status: implemented and validated at native-memory/headless level; executed evidence in `apps/desktop-mygo` test output.

## Context

The user requested completion of the native autopilot after the shared Dial/Contacts guard and transfer focus/Dialog work. The earlier conclusion that MyGo lacked a usable runtime input path considered public Window methods only. The installed MyGo v0.10.0 source includes the native path used by its automation plugin: `surface.Automate` attaches to `ui.windowHost`, `surface.Conn.Event` dispatches native content input, and `surface.Automated.Settle` builds pending hidden-window frames.

The shipped general automation plugin also supports page operations and a socket server; the application's no-web guard forbids importing it. The required task is native widget input inside this app.

## Decision

Use a small repository-owned compatibility module whose Go module path is below `github.com/egoist/mygo/`, pinned to the existing v0.10.0 parent dependency. This permits ordinary Go imports of the parent's internal surface/platform interfaces. A root-module local replace points to the reviewed source in this repository; the adapter is locally authored, not an upstream MyGo release. No installed module-cache source is modified.

The adapter exposes native surface attachment, app-local input and hidden-frame preparation only. It installs the hook for an explicitly requested development autopilot and binds the main window. It opens no listener. The general automation plugin remains forbidden by the no-web guard; the local bridge must also be scanned and tested. Builds with `mygo_noinspector` report native autopilot unavailable explicitly.

Per-frame probes contain stable control names, clipped/zoom-correct painted bounds, disabled state and element IDs. They contain no text-field values. Input targets must be present and enabled, and typing must verify the exact field's focus before committing text. Requests run through bounded UI posts and check cancellation before dispatch, so timed-out work cannot later type into another screen.

The scenario drives account creation, SRTP settings, save, dial, hang-up and account deletion through widgets. Engine APIs remain available for state/statistics reads and bounded emergency cleanup of the run's own tracked account/call. Existing accounts and unrelated calls are preserved. A startup read fence completes restoration before baseline tracking; submitted native calls capture the owned UUID and a strict single-snapshot selector refuses later fallback. Normal user fallback remains unchanged.

## Validation and consequences

A prototype attached real `ui.View` content to the SDK's native windowHost over a drawing surface in memory, captured the same surface hook, clicked a Button and typed into a field while hidden. It passed on macOS arm64; it used no ui.Tester or native desktop window. The final implementation proves the complete account/call/cleanup scenario on the production five-screen mount through this same native-host dispatch path with a fake phone engine, and passes normal builds/vet/tests, the no-web guard and Windows/Linux compile-only checks.

The compatibility module deliberately depends on version-private SDK interfaces. An SDK update requires reviewing the bridge and rerunning its own module tests; root `go test ./...` alone does not include a nested module. Real desktop focus/compositor behaviour, Windows/Linux execution, hardware audio and real-provider SIP remain separate execution gates.
