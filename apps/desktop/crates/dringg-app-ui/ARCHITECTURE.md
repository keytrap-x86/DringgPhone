# dringg-app-ui — patterns (follow these in History, Transfer, notifications, tray, packaging)

**Law:** views render display models and call intents; no logic in views. Rules live in `dringg_app_core`
(`presentation::*`, `intents::*`); compositions the core lacks go to `src/view_model.rs` (pure, unit tested) and are
candidates to move into the core crate.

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

- One module per feature: `main_window.rs` (shell: header, banner, nav, status bar), `dial.rs`, `calls.rs`,
  `settings/{mod,general,accounts,audio}.rs`; shared pieces in `widgets.rs`. A new feature = a new module + an entry
  in the shell; History becomes `history.rs` + a third `widgets::tab` in `MainWindow::nav_bar` (+ `AppTab::History`
  handling in `show_tab`).
- A view holds `Entity<AppModel>` (`cx.observe` -> `cx.notify`) and reads `model.read(cx).state`; models that block
  (`DialPadModel`, `AudioDeviceModel`) live behind `Arc<Mutex<_>>` touched ONLY by queue jobs; the view renders a
  snapshot copied after each job (`DialSnapshot`, `AudioSnapshot`).
- Cross-view requests are GPUI events (`DialEvent::CallPlaced`, `CallsEvent::ShowKeypad`) handled by the shell, or
  app functions in `src/app/mod.rs` (`open_settings`, `edit_account`, `request_quit`).
- Windows: `app::open_main_window`, settings via `app::open_settings` (one instance; the `DringgApp` global keeps the
  handle). Anything acting on "the current window" from a global action must be a view `on_action` (a window that is
  dispatching cannot be updated again from a global handler).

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
