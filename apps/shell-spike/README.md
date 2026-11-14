# Native Shell desktop spike (SPIKE-001)

A throwaway app that answers one question for
[ADR 0011](../../docs/architecture/decisions/0011-desktop-ui-native-shell-evaluation.md): can a Rust UI on
[Native Shell (NSH)](https://nsh.dev) drive the DringgPhone core through the Rust binding
(`bindings/rust`) the way the framework intends? It is not the start of the product app.

One window: account status line, destination field, **Call** / **Hang up**, call-state line, error line.

## What it proves (macOS, AppKit backend, observed 2026-11-14)

- The binding links into an NSH app and the core runs beside NSH's engine thread (null audio).
- Core events reach NSH signals the documented way: the binding's event handler (core event thread) only
  forwards the owned `Event` into a `tokio::sync::mpsc` channel; a task started with `nsh_core::spawn` in the
  root component awaits it on NSH's engine thread and writes signals; NSH commits the changed views.
  With `SPIKE_TRACE=1` every event batch is followed by an `nsh::perf` "commit: … mount items" line.
- Against the shared Asterisk (account 1002, echo extension 600): registration, call, media (opus/48000),
  RTP counters, hang-up — all through the app's own `Ui::call` / `Ui::hang_up`, the functions the buttons'
  `on_press` handlers call. Logs of the trial runs are summarised in ADR 0011.

## What it does NOT prove

- **Nothing visual.** No screenshot could be taken (no Screen Recording permission). Layout, look, focus
  rings, dark mode and DPI were not seen.
- **No real click.** The autopilot calls the same functions the buttons call; it does not synthesise a
  mouse press. NSH's headless driver (`nsh-testing`, `nsh test`) can press by `testID`, but its crate is not
  in this machine's cargo cache and downloading it was not approved.
- **Windows and Linux.** The UI was not built for either: `nsh-platform-windows` / `nsh-platform-linux` are not
  in the local cache (an owner decision; see ADR 0011). The binding itself builds and passes its tests on Linux.
- **NSH 0.5.0.** The app uses the nsh **0.4.0** crates that were already in `~/.cargo/registry` (fetched on
  2026-11-09, before this trial); the installed CLI is 0.5.0. Rust desktop APIs that matter for a softphone
  (tray, `window()`, `quit`, launch at login, global shortcuts) only exist from 0.5.0, so they were read, not run.
- No secret storage: the password comes from an environment variable for the trial only.

## Build and run

Prerequisites: the core archive for the binding (`bindings/rust/README.md`) and Rust from rustup.

```sh
cd apps/shell-spike
cargo build --offline            # macOS only today; output in build/shell-spike/target
cargo test --offline             # the pure UI model (src/model.rs)
```

Run (a window appears; with `SPIKE_AUTOPILOT` it closes itself, a watchdog exits after 14 s):

```sh
set -a; . infrastructure/sip-test-server/test-accounts.env; set +a
DRINGG_SPIKE_SERVER=127.0.0.1:5060 DRINGG_SPIKE_PASSWORD="$EXT1002_PASSWORD" \
SPIKE_AUTOPILOT=600 SPIKE_TRACE=1 \
lockf <shared lock file> build/shell-spike/target/debug/dringg-shell-spike
```

| Variable | Meaning |
|---|---|
| `DRINGG_SPIKE_SERVER` | registrar `host[:port]`; unset: no account, the window shows "Not configured" |
| `DRINGG_SPIKE_USER` | default `1002` |
| `DRINGG_SPIKE_PASSWORD` | trial only; never stored |
| `SPIKE_AUTOPILOT` | destination to call through the UI's own actions; then hang up, shut down, exit |
| `SPIKE_TRACE=1` | NSH's per-commit trace (`nsh::perf`) |

`nsh run` / `nsh package` were not used: they build the runner against the nsh crates of the CLI's version
(0.5.0), which would be downloaded from crates.io.

## Files

- `src/model.rs`: the UI state as a pure projection of core events (unit-tested without NSH).
- `src/lib.rs`: the NSH root component, the event-to-signal task, the autopilot.
- `src/main.rs`: creates the engine (null audio), adds the account, runs `nsh_platform_macos::run_app`,
  destroys the engine after `run_app` returns.
