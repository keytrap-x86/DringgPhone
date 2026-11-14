# Dringg desktop softphone (Windows + Linux, Rust + GPUI)

Foundation of the one Rust desktop app decided in
`docs/architecture/decisions/0011-desktop-ui-native-shell-evaluation.md`. This workspace holds everything that is **not**
pixels: state, logic and presentation decisions, ported from the macOS reference app (`apps/macos`, Swift/SwiftUI) together
with its tests. The GPUI layer (a later task) only renders display models and forwards intents.

Build and test (output goes to the git-ignored `build/desktop/`, see `.cargo/config.toml`):

```sh
export PATH=/opt/homebrew/opt/rustup/bin:$PATH
cd apps/desktop
cargo test --offline
cargo clippy --offline --all-targets --all-features -- -D warnings
```

No third-party crates are used (standard library only; `Cargo.lock` lists only the crate itself).

## Crate map

```
apps/desktop/
  crates/dringg-app-core/     GUI-independent library, #![forbid(unsafe_code)]            (exists)
  crates/dringg-app-engine/   adapter: EngineClient over the `dringg` binding crate        (later task, not created)
  crates/dringg-app-ui/       GPUI views, theme generated from `design`, OS adapters      (later task, not created)
```

`dringg-app-core` modules (they mirror the Swift folders):

| Module | Content | Swift source |
|---|---|---|
| `domain` | ids (`AccountId`, `CallId`, `Uuid`), core enums with `Unknown(i32)`, `Event`, account/saved-account/history/audio-device types, `EngineError`/`PresentableError`, `Timestamp` | `DringgKit/Types.swift`, `Persistence.swift`, `Store/Models.swift` |
| `engine` | `trait EngineClient`, `NoEngine`, `FakeEngine` (feature `test-util`) | `Store/EngineClient.swift` |
| `state`, `reducer` | `AppState` and the pure `reduce(state, event, now)` | `Store/Models.swift`, `Reducer.swift` |
| `intents` | `Store` (state behind a mutex + subscribers) and the user intents; `DialPadModel`, `TransferSheetModel`, `HistoryModel`, `AudioDeviceModel`, `NetworkCoordinator`; `testkit::Rig` | `Store/AppStore.swift`, `DialPad/`, `Transfer/`, `History/HistoryModel.swift`, `Audio/AudioDeviceModel.swift`, `Network/` |
| `presentation` | pure display models: registration pill and notice, call card/list, dial, history rows, transfer, account form, tray/menu, notifications (decisions + text sanitising), settings/appearance, audio choices, audio notice | `DesignSystem/StatePresentation.swift`, `CallCard/`, `CallList/`, `DialPad/DialInput.swift`, `History/HistoryRowPresentation.swift`, `Accounts/AccountForm.swift`, `MenuBar/`, `Notifications/`, `Settings/`, `App/` |
| `design` | tokens: spacing, radii, type scale, sizes, motion, elevation, every colour (light + dark hex), contrast function | `DesignSystem/Tokens.swift`, `Colors.swift` |
| `platform` | TRAITS only, each with an in-memory fake: `SecretStore`, `Notifier`, `Preferences`, `Clock`, `NetworkPathSource` (+ `WakeSource`), `AudioHardwareSource`, `IdGenerator`; plus the pure `AppIdentity` | `Accounts/SecretStore.swift`, `Notifications/NotificationCenter.swift`, `Network/NetworkSources.swift`, `Audio/AudioHardwareMonitor.swift`, `App/AppIdentity.swift` |
| `storage` | account loading over `EngineClient::saved_accounts` + `SecretStore` (password-required rule) | `Store/AccountStorage.swift` |

## Layering rule

> **Views render display models and call intents. No logic in views.**

```
OS events ──► platform traits ──► Store::apply_event / NetworkCoordinator ──► AppState
                                                    │ subscribers (old, new)
GUI ◄── presentation::*(state) display models ◄─────┘
GUI ──► intents (Store methods, *Model structs) ──► EngineClient (blocking, off the UI thread)
```

- State is a pure value (`AppState`); `reduce` is pure, time is injected (`platform::Clock`), nothing here sleeps or
  spawns threads. Timed behaviour is a pure decision the caller polls (`NetworkCoordinator::poll`, the call card's
  `auto_dismiss_after_secs`, `DialPadModel::clear_zero_suppression`).
- Intents are blocking functions returning `Result<_, PresentableError>`; the GUI runs them on a worker thread and
  re-renders from the `Store::subscribe` callback. The callback runs on the changing thread with no lock held and must not
  call a mutating store method synchronously (hand off to a queue).
- Passwords are passed through `EngineClient::add_account(config, Some(password))` and live in the `SecretStore`; no type in
  `AppState` has a password field. The only places that hold one transiently are the account form's input and
  `storage::LoadedAccount` (both have a redacting `Debug`).
- Every remote-controlled string (display names, URIs, SIP reasons, device names, core messages) passes through
  `presentation::text::sanitize` before it reaches a screen or notification.

## How the later crates plug in

**`crates/dringg-app-engine`** (adapter, depends on `dringg` from `bindings/rust` and on this crate):
implements `EngineClient` over `dringg::Engine`, maps the binding's error to `EngineError { kind, status, message }` and
its events to `domain::Event` (including the new `Event::AudioState` for `DG_EVENT_AUDIO_STATE`), calls
`store.apply_event(&event)` from the binding's event thread, creates the engine with `EngineConfiguration` (TLS with system
trust, database path from `AppIdentity::database_path`), and reports creation failure with `Store::fail_start`.
It also decides `PersistenceStatus` / `TlsStatus` as the Swift `EngineSetup` does.

**`crates/dringg-app-ui`** (GPUI): owns the executor and the windows; implements the `platform` traits per OS
(Windows Credential Locker / libsecret, toasts / `org.freedesktop.Notifications`, WASAPI / PipeWire-ALSA hardware change,
`INetworkListManager` / NetworkManager path source, registry/config-file `Preferences`, OS RNG `IdGenerator`, tray);
generates its theme from `design::color`, `space`, `radius`, `typography`; renders `presentation::*` models;
runs `Store` intents on a worker; feeds `NetworkCoordinator`/`CallNotifier`/`AudioDeviceModel` from the OS callbacks and
`Store::subscribe`; implements shortcuts (`Mod+1/2/3`, `Mod+,`, `Mod+L`) and reduced motion (`design::motion::effective_ms`).

## Application id: dev builds never touch production data

`platform::AppIdentity` derives every name that must differ between copies of the app from ONE application id:

| Derived | Production (`org.dringg.phone.desktop`) | Dev (`org.dringg.phone.desktop.dev`) |
|---|---|---|
| data folder | `DringgPhone` | `DringgPhone.dev` |
| database | `<data>/DringgPhone/dringg.sqlite` | `<data>/DringgPhone.dev/dringg.sqlite` |
| credential service | `org.dringg.phone.desktop.sip` | `org.dringg.phone.desktop.dev.sip` |
| preference key | `org.dringg.phone.desktop.pref.<name>` | `org.dringg.phone.desktop.dev.pref.<name>` |

A missing/blank id is `…desktop.unbundled` (never production); ids are sanitised to `[A-Za-z0-9._-]` (max 120). The
production id deliberately differs from the macOS Swift app's `org.dringg.phone`. A dev build must pass its own id; the
`Store`, `AudioPreference`, `AppPreferences` and the password hints all use `AppIdentity` for their keys.

## Behaviour decisions made while porting

- **Audio state** (`DG_EVENT_AUDIO_STATE`, new; the Swift app ignores it): `AppState::audio` is `Idle` (never reported or
  CLOSED), `Opening`, `Open`, `Failed { reason }`; `NONE`/unknown values change nothing. `presentation::audio_notice` shows
  "Connecting audio…" while opening and "Audio could not be started: <reason>" (sanitised) on failure, **only while a call
  is live**, so a stale failure never lingers; a failure never ends or alters a call and the text says the call continues.
- **Transfer outcome unknown**: when a call ends while the transfer is `Requested`/`Accepted`/`Progress` (no final state:
  the core's "outcome unknown" case) the reducer sets `TransferPhase::OutcomeUnknown` (final). It is shown as the neutral
  "Transfer outcome unknown" (never "failed", never "Transferring…"), is dismissible and keeps the ended card until
  dismissed. A reported `Failed` (the core's FAILED-before-ENDED) stays a failure; `Succeeded` shows "Transferred".
- **Password required**: the core has no has-password field, so a hint `hasPassword.<uuid>` is kept in `Preferences`:
  secret present = use it; secret missing + hint = "password required"; missing without hint = account without password;
  secret unreadable = "password required" + visible error.
- **Database unavailable** (no legacy file exists here to fall back to): accounts work for the session only and a
  `DatabaseUnavailable` storage issue is shown; nothing is written.
- Text sanitising approximates the Unicode categories the Swift code uses (see `presentation::text` docs).

## Parity table (macOS feature → here → status)

| macOS feature (Swift) | Where the logic lives here | Status |
|---|---|---|
| Models, `AppState`, focus derivation | `domain`, `state` | ported |
| Reducer (events before ids, duplicates, after-ended, tombstones, missed calls, transfer, revisions) | `reducer` | ported + audio state + outcome unknown |
| `EngineClient`, `FakeEngine` | `engine` | ported (events are pushed to `Store::apply_event` instead of an `AsyncStream`) |
| `AppStore` intents (answer/hang up/hold/switch/mute/DTMF/transfer/dismiss/network) | `intents::Store` | ported (blocking fns, no actors) |
| Account save/edit/delete/enable, rollback, restore on launch | `intents::Store`, `storage` | ported |
| Legacy `accounts.json` migration, `LegacyAccounts`, `legacyReadOnly` mode | – | not applicable (no legacy data on desktop) |
| Registration pill + notice (offline, rejected, will retry) | `presentation::registration` | ported |
| Call state table, call card, security lock, ended collapse | `presentation::{state_view, call_card}` | ported (+ unknown-outcome note) |
| Calls list rows/actions/hints/expanded call | `presentation::call_list` | ported |
| Dial input, paste sanitising, pad, DialPadModel | `presentation::dial`, `intents::DialPadModel` | ported (long-press zero timer is the GUI's) |
| History rows (labels, notes, time text) | `presentation::history_row` | ported (locale-independent time format, injected now/offset instead of `DateFormatter`) |
| HistoryModel paging/reload/delete/clear/call back | `intents::HistoryModel` | ported (sync, caller serialises; no in-flight generation counter needed) |
| Transfer presentation + sheet | `presentation::transfer`, `intents::TransferSheetModel` | ported |
| Account form validation, TLS availability, SRTP opt-in, signalling security | `presentation::account_form` | ported + core field limits |
| Notification text sanitising | `presentation::text` | ported (approximated categories) |
| CallNotifier decisions, presentation decision | `presentation::notifications` | ported (commands + `execute`, no tasks) |
| `UNUserNotificationCenter` / `NSUserNotification` code, delegate | `platform::Notifier` trait only | OS adapter deferred to `dringg-app-ui` |
| Menu-bar state, menu model, quit policy, dock badge | `presentation::menu_bar` | ported as tray state/menu/badge label |
| `MenuBarController`, status item, dock | – | deferred (GUI crate: tray per OS) |
| NetworkPath classifier + monitor coalescing | `intents::{PathChangePolicy, NetworkCoordinator}` | ported (poll-based, injected time) |
| `NWPathMonitor`, wake notification sources | `platform::{NetworkPathSource, WakeSource}` traits | OS adapter deferred (PI-5 open: NetworkManager vs netlink) |
| Audio preference, resolver, choices, notices, AudioDeviceModel | `presentation::audio`, `intents::AudioDeviceModel` | ported |
| CoreAudio hardware monitor (+ debounce) | `platform::AudioHardwareSource` trait | OS adapter deferred |
| Microphone permission (`MicrophoneAccess`, notice, pre-call prompt, CORE-038 workaround) | – | deferred: Windows/Linux privacy-setting probes need a `MicrophoneAccess` trait once the OS adapters exist; macOS prompt itself not applicable |
| Settings panes, navigation tabs, shortcuts | `presentation::settings` | ported (Amendment 2026-11-14) |
| Appearance System/Light/Dark, `AppPreferences` | `presentation::settings` | ported (applying it to windows is the GUI's) |
| `AppIdentity` | `platform::AppIdentity` | ported; production id `org.dringg.phone.desktop` |
| Design tokens + colours + contrast tests | `design` | ported |
| `DesignGallery`, SwiftUI components/views | – | not applicable (GPUI crate) |
| `LevelMeter` maths | `design::level` | ported (no UI consumer yet) |
| `EngineSetup` (TLS system trust, fallback without TLS, database path) | – | deferred to `dringg-app-engine` (needs the binding); `AppIdentity::database_path` is here |
| Persistence/TLS status types | `domain::{PersistenceStatus, TlsStatus}` | ported |
| `CoreDatabaseTests`, `LiveTests` | – | not applicable here (need the real core / server; belong to the adapter crate) |
