# dringg-app-ui — patterns (follow these in History, Transfer, notifications, tray, packaging)

**Law:** views render display models and call intents; no logic in views. Rules live in `dringg_app_core`
(`presentation::*`, `intents::*`). A composition the core lacks is written in the core crate (`presentation::app_status`
is where the shell's engine line, account statuses, incoming banner, "Calls (n)" and the ticker predicate live) with
tests there; the UI crate has no logic module of its own.

## Threads

| What | Where | File |
|---|---|---|
| Blocking intents (engine, database, credential store) | ONE serial job queue on GPUI's background executor; results come back by oneshot to a `cx.spawn` task on the UI thread | `src/app/intents.rs` (`run`, `run_in`, `submit`) |
| Core events | binding std channel -> dedicated thread `dringg-app-events` -> `Store::apply_event` | `dringg-app-engine/src/lib.rs` (`EventPump`) |
| Store -> UI | `Store::subscribe` pings a futures channel; a `cx.spawn` task coalesces pings, snapshots `AppState` + `Meta`, `cx.notify()` | `src/app/model.rs` (`AppModel::new`, `refresh`) |
| Timers | GPUI timers only while needed: 1 s duration ticker while a call shows a running duration; per ended call the core's `auto_dismiss_after_secs` | `src/app/model.rs` (`start_ticker`), `src/calls.rs` (`schedule_dismissals`) |
| Credential store | `SecretStore` is sync, GPUI's credential API is async + UI-thread: worker -> channel -> UI-thread task awaits the GPUI `Task` -> std reply | `src/platform/secret_store.rs` |
| Engine creation | window first (`DeferredEngine` = NoEngine until set), engine created on the queue, then `Store::start` | `src/app/startup.rs`, `dringg-app-engine/src/deferred.rs` |

Never call a `Store` intent or a `*Model` method that touches the engine from a render or a click handler directly:
wrap it in `intents::run`/`submit`. Pure store mutations (dismiss) also go through the queue (ordering).

## Views

- One module per feature: `main_window.rs` (shell: header, banner, nav, status bar), `call_window.rs` (dedicated call host), `dial.rs`, `calls.rs`, `history.rs`,
  `transfer.rs`, `settings/{mod,general,accounts,audio}.rs`; shared pieces in `widgets.rs`. A new feature = a new module
  + an entry in the shell (a `widgets::tab` in `MainWindow::nav_bar`, the content arm in `render`, `show_tab`, an action
  + key binding in `app/mod.rs`).
- A view holds `Entity<AppModel>` (`cx.observe` -> `cx.notify`) and reads `model.read(cx).state`; models that block
  (`DialPadModel`, `AudioDeviceModel`) live behind `Arc<Mutex<_>>` touched ONLY by queue jobs; the view renders a
  snapshot copied after each job (`DialSnapshot`, `AudioSnapshot`).
- Cross-view requests are GPUI events (`DialEvent::CallPlaced`, `CallsEvent::ShowKeypad`) handled by the shell, or
  app functions in `src/app/mod.rs` (`open_settings`, `edit_account`, `request_quit`).
- **Lists with paging** (`history.rs`). The core model (`HistoryModel`) lives behind `Arc<Mutex<_>>` touched only by
  intent jobs; every job returns a snapshot (`HistorySnapshot`: the rows already as `presentation` models) that the
  view stores and renders. Reload follows `AppState::history_revision` (observe `AppModel`, compare, submit a reload
  job). Rows are plain elements with their own `FocusHandle` per index (`tab_stop(true)`), id, role `ListItem` and the
  presentation's accessibility label; row buttons are ordinary `Button`s after the row in Tab order; Up/Down/Home/End are
  handled by the row's `on_key_down` (focus moves, `stop_propagation`), Enter only when the row itself has focus
  (otherwise Enter on a row button would also fire the row's primary action). Paging triggers: scroll near the end (an
  `on_scroll` listener inspects the `ScrollHandle` one effect cycle later with `cx.defer_in`), keyboard focus reaching one
  of the last rows, and a "Show older" button (fallback and assistive tech); a `loading_more` flag keeps them from
  stacking jobs. gpui-component's virtualised `List` is not used: it owns selection/focus itself and would hide the
  per-row ids and roles the tests and AccessKit rely on; a page is 50 rows, which needs no virtualisation.
- **Dialogs and sheets.** GPUI 0.3.12 has no modal host with focus trapping. Two forms are used: an inline
  confirmation panel (role `AlertDialog`, Cancel + the destructive button, Escape cancels; settings delete, history
  "Clear history…") and a sheet that REPLACES the content area (`transfer.rs`, role `Dialog`; the shell renders it
  instead of the tab content, so nothing underneath can be reached with Tab or the mouse; the tab bar stays, selecting a
  tab cancels it). A sheet is its own entity with its own model behind a mutex (like the dial view), reports
  `Closed` as a GPUI event, the shell remembers the focus before opening and restores it on close. Escape is the
  `CloseSheet` action bound in the window's key context (`DringgMain`, `DringgCall`, `DringgSettings`).
  A key handler on the shell (digits -> tones) must return early while a sheet with a text field is open.
- Windows: `app::open_main_window`, calls via `app::show_call_window`, settings via `app::open_settings` (one instance each; the `DringgApp` global keeps the
  handle). Anything acting on "the current window" from a global action must be a view `on_action` (a window that is
  dispatching cannot be updated again from a global handler).

### Dedicated calls and supervised transfer

`CallWindowPolicy` in the core crate compares live call identities. `AppModel::refresh` defers showing the call
window for a new incoming/outgoing call and closes its presentation when no cards remain. Routine state ticks do
not steal focus, and call arrival does not change the main workspace. Closing this window removes only its GPUI
presentation; `DringgApp` keeps the Store/engine running and Calls can create it again.

`CallWindow` hosts a standalone `CallsView`, its call-ID keypad, audio choices and transfer sheet. The original
caller’s consultation panel is outside the expanded-card selection, so focusing the consultation leaves Complete
transfer and Return to caller reachable. `SupervisedTransferModel` lives behind `Arc<Mutex<_>>` touched only on
the serial intent queue; begin/complete/cancel/reconcile return copied consultation state to `AppModel`. The
GUI-independent model holds the original, dials on its account and uses `Store::transfer_attended` after answer.
Conflicting source actions, stale tones and duplicate requests are guarded; errors and unknown outcomes remain
recoverable. Contact load/search is queued too. Contact rows are `TransferContact` (core crate): address-book entries
sharing a name are one row, and when the picked person has several numbers a `transfer-number` radio group chooses one
(`TransferSheetModel::select_contact` / `select_number`; Transfer stays disabled until then). Shell tone handling excludes editing/popup focus and transfer sheets.

Foreground flags are tracked separately for main and call windows, then ORed for notification suppression. Incoming
OS attention targets `CALL_WINDOW_TITLE`; the call host acknowledges missed calls only while active. Test-platform
window/model evidence and macOS compilation do not establish real Windows/Linux or provider-media behavior.

## Theme

`src/theme.rs`: `theme_config(scheme)` builds the gpui-component `ThemeConfig` from `design::color/radius/typography`;
`install` before the first window, `apply` at run time, `follow_system` per window. Views use `cx.theme()` slots or
`theme::tokens(color::X, cx)` for state colours — never a literal colour.

## Accessibility (from day one)

Every control/status has an element id, a role and a name: gpui-component `Button::accessibility_label`, `Input::aria_label`,
own elements via `div().id().role().aria_label()` + `.test_support()` (before `.track_focus`). States: pill = `Role::Status`,
errors = `Role::Alert`, tabs = `widgets::tab` (`aria_selected`, focusable, Enter/Space), segmented choices =
`widgets::choice_group` (RadioButton + toggled). The app runs with AccessKit ON (`gpui_kit::application()`, never
`Application::new_inaccessible`). GPUI 0.3.12 has no live-region API: alerts are `Role::Alert` only.

## Tests

`tests/ui.rs`: `#[gpui_kit::test]`, `Rig` (FakeEngine + in-memory secrets/prefs) -> `app::init` -> real windows; drive
with `window.click(id)`, `window.input`, `window.press`; assert `find(id).label()/role()/value()/focused()` and the
fake's call log. Engine events via `rig.send(...)` + `run_until_parked`; time via `ManualClock` + `advance_clock`.
Live: `dringg-app-engine/tests/live.rs` (store + real core) and `dringg-desktop --autopilot` (`src/autopilot.rs`:
clicks at `widgets::probed` bounds through `Window::dispatch_event`).

## OS integration (`OsIntegration`, GPUI-006d)

OS code lives in `crates/dringg-app-platform` (NO GPUI dependency, so its Windows/Linux code is type-checked from any
host with `cargo check --target …`). This crate only wires it in, in ONE module: `src/os/mod.rs`.

| Piece | Where |
|---|---|
| Choice of backends | `os::OsBackends` — `system(identity, exe, instance)` in `main.rs`; tests build one with fakes (`FakeAutostart`, `FakeRegistrar`, `NotifierKind::Recorder`, `TrayKind::Fake`) and `..OsBackends::none()` |
| Install | `os::install(backends, cx)` once, after `app::init`, on the UI thread (tray-icon must be created there). Sets the `OsIntegration` global and `QuitMode::Explicit` (the app decides between close-to-tray and `app::request_quit`) |
| Off switch | `--no-os-integration` (and `--autopilot`): `install` is not called, `OsIntegrationDisabled` is set; headless tests never install it unless the test does. Every `os::*` helper is a no-op without the global |
| OS → UI | every OS callback (tray click, notification action, forwarded launch, network path, wake, audio poll, GPUI notifier op) only sends an `os::OsEvent` into ONE futures channel; a `cx.spawn` task drains it and calls `os::handle(ev, cx)` on the UI thread. Store intents still go through the intent queue (`intents::submit`) |
| Store → OS | `cx.observe(&model)` → `state_changed`: the notification worker (`dringg_app_platform::notify::NotificationWorker`, its own thread, runs the core's `CallNotifier`), the tray view (`tray::tray_view` from `presentation::menu_bar`), audio polling armed while a call is live |
| Views → OS | `app::set_main_foreground` / `set_call_foreground` combine activation for `os::set_foreground`, `os::settings_pane_shown` (Audio pane arms polling; General re-reads statuses), `os::keeps_running_after_close` (main-window close), settings rows call `os::set_show_tray / set_keep_running / set_autostart / register_handler` |
| Call links | `os::open_call_links`: `links::parse_call_link` (platform crate, hostile-input table tested) → `MainWindow::prefill_dial` → `DialView::prefill` (the dial model's paste rules). Never dials |

Rules: no OS API call in a view; a new integration = a module in `dringg-app-platform` (with its verification header) +
a field in `OsBackends` + an `OsEvent` variant if it calls back. Close-to-tray CLOSES the main window (GPUI's Windows
vsync thread runs while any window exists, ADR 0011 addendum); `app::show_main_window` reopens it.


The 2026-11-17 call-window checkpoint passes 282 shared-core tests, 65 headless UI cases and the final synthetic
shifted-key regression, plus strict core/UI Clippy. The optimized arm64 macOS development executable builds and its
linker ad hoc signature verifies. See `../../../../docs/TEST_REPORT.md` for exact commands, artifacts and runtime
boundaries; these receipts do not establish real-provider media or current Windows/Linux execution.
