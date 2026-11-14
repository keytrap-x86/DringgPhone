# GPUI spike (SPIKE-002)

Status: **throwaway spike** for the desktop UI evaluation in
[ADR 0011, addendum 2026-11-14](../../docs/architecture/decisions/0011-desktop-ui-native-shell-evaluation.md).
Not a product app. Nothing here is wired into the build, CI or packaging.

The smallest DringgPhone UI on **GPUI** (Zed's UI framework) with **gpui-component** widgets, through
**GPUI Kit 0.9.1**: one window with the account status, a destination field, Call / Hang up and a
call-state + media line, driven by the shared C++ core through the existing Rust binding
(`bindings/rust/dringg`, path dependency, unchanged).

## What is pinned

| Crate | Version | Source |
|---|---|---|
| `gpui-kit` | `=0.9.1` (2026-11-09) | crates.io (Longbridge, Apache-2.0); re-exports the two below |
| `gpui-component` / `gpui-base` / `gpui-kit-assets` | 0.9.1 | crates.io (Longbridge) |
| `gpui` | **`gpui-pre` `=0.3.12`** (2026-11-09) | crates.io — Longbridge's republished snapshot of `zed-industries/zed@d2a4fb6`; Zed's own `gpui` on crates.io is 0.2.2 of 2025-10-22 |
| toolchain | stable 1.100.0 (Homebrew rustup) | no `rust-toolchain.toml` needed (GPUI Kit asks for Rust ≥ 1.92) |

`Cargo.lock` lives next to `Cargo.toml` (keep it with the spike): 852 packages for all targets, no git
dependencies.

## Files

| File | What |
|---|---|
| `src/model.rs` | Copy of `apps/shell-spike/src/model.rs`: UI-independent call/registration model incl. "CALL_MEDIA ACTIVE before CALL_STATE ACTIVE". |
| `src/lib.rs` | `PhoneView` (GPUI `Render`): gpui-component `Input` + two `Button`s, AccessKit roles/names on the status lines, System/Light/Dark appearance, `attach_events` (channel → `cx.spawn` → `WeakEntity::update` + `cx.notify`). The engine is behind a small `Phone` trait so the view is testable without the core. |
| `src/main.rs` | Creates the engine (`null_audio = true`), the window, the event pump, a 14 s watchdog and the autopilot. |
| `tests/ui.rs` | Headless UI tests (GPUI `TestAppContext` + GPUI Kit `test-support`). |
| `examples/core_idle.rs` | Core-only idle baseline for the idle measurement. |

## Threading

Core event thread → `dringg` handler copies the event and `unbounded_send`s it on a `futures` channel (the only
thing that crosses threads) → a foreground task started with `cx.spawn` (GPUI main thread) awaits the receiver and
calls `PhoneView::apply` through its `WeakEntity`, then `cx.notify()`. This is the documented GPUI way to bring
async results into entity state (GPUI Kit `website/docs/task.md`, table "Start from `cx.spawn(...)` in
`Context<T>`"; gpui `app/context.rs` `Context::spawn`). The task is owned by the view and cancelled with it. Button
handlers call the engine directly (`dg_*` never blocks on the network).

## Build and run (macOS)

Needs `build/rust-spike/core-macos-aarch64/libDringgCore.a` (see `bindings/rust/README.md`). Output goes to
`build/gpui-spike/target` (`.cargo/config.toml`).

```sh
cd apps/gpui-spike
cargo test --offline                       # 4 model tests + 4 headless UI tests, no window, no network
cargo build --release --offline
# Live autopilot (registers 1002, clicks Call, waits for media, reads RTP counters, clicks Hang up, exits 0/1):
set -a; . ../../infrastructure/sip-test-server/test-accounts.env; set +a
DRINGG_SPIKE_SERVER=127.0.0.1:5060 DRINGG_SPIKE_PASSWORD="$EXT1002_PASSWORD" SPIKE_AUTOPILOT=600 SPIKE_TRACE=1 \
  lockf <shared lock file> ../../build/gpui-spike/target/release/dringg-gpui-spike
```

Environment: `DRINGG_SPIKE_SERVER`, `DRINGG_SPIKE_USER` (default 1002), `DRINGG_SPIKE_PASSWORD` (env only, never
stored), `SPIKE_AUTOPILOT=<destination>`, `SPIKE_AUTOPILOT_MODE=click|handler` (default `click`),
`SPIKE_THEME=system|light|dark`, `SPIKE_EXIT_AFTER=<s>`, `SPIKE_TRACE=1`, `SPIKE_LOG=1` (GPUI's own log). A watchdog
ends the process after 14 s in every mode.

## Linux (container, no display)

Throwaway image = `dringg-linux-build:ubuntu24.04` + `libxkbcommon-dev libxkbcommon-x11-dev libwayland-dev
libx11-xcb-dev libxcb1-dev libvulkan-dev libfontconfig-dev libfreetype-dev libzstd-dev libglib2.0-dev libssl-dev
libasound2-dev pkg-config clang rustup`; the core archive from `build/rust-spike/core-linux-aarch64`:

```sh
CARGO_TARGET_DIR=/src/build/gpui-spike/target-linux DRINGG_CORE_LIB_DIR=/src/build/rust-spike/core-linux-aarch64 \
  cargo build --release --locked
CARGO_PROFILE_DEV_DEBUG=0 cargo test --locked -j 2   # debug links with full debuginfo were OOM-killed in a small VM
```

## What it proves

- GPUI + gpui-component build as an ordinary crates.io dependency outside the Zed workspace, with stock cargo,
  on macOS arm64 and Linux aarch64 (Ubuntu 24.04), and the unchanged `dringg` binding links into it.
- The core's own event thread fits GPUI's model with one channel and one `cx.spawn` task.
- Live (macOS, Asterisk): register → **GPUI-dispatched clicks** on the real Call button → Active + media
  `opus/48000` → RTP rx/tx > 0 → click Hang up → Ended 200 OK → engine shutdown → exit 0.
- Headless UI tests can click the gpui-component Buttons by id (real hit testing), type into the Input, press keys,
  and read AccessKit role/name/value/focus — on macOS and in the Linux container without a display.
- GPUI redraws only on change (2–4 renders in 12 s idle).
- Linux without a GPU: the release binary ran under Xvfb (X11) with Mesa llvmpipe as the only Vulkan device; GPUI
  picked it, the window was visible, and the live autopilot clicked Call/Hang up on the visible window (media
  ACTIVE, Ended 200 OK; RTP rx stayed 0 because Asterisk's RTP does not return through Docker Desktop's NAT, so that
  run exits 1 by design). Scripts: `build/gpui-spike/xvfb-live.sh` (git-ignored output dir).

## What it does not prove

- Nothing ran on **Windows**. Nothing was **seen**: no screenshots (no Screen Recording permission); on this
  machine the window reported `is_visible() == false` during every run (display asleep/occluded), so the
  "visible window idle" cost was not measured.
- No screen reader (Narrator, NVDA, JAWS, Orca, VoiceOver) was run. The AccessKit assertions check the tree GPUI
  builds, not what a platform adapter exposes or what is announced.
- The autopilot click is `Window::dispatch_event` (GPUI hit testing and listeners), not an OS-level click; it is
  preceded by a forced, unpresented frame when the window is hidden (see ADR addendum, "click on a stale frame").
- No tray, notifications, credential store, URL handlers, packaging or signing were built.
