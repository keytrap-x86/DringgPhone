# Dringg desktop softphone (Windows + Linux, Rust + GPUI)

The one Rust desktop app decided in `docs/architecture/decisions/0011-desktop-ui-native-shell-evaluation.md`:
`dringg-app-core` (state, logic, presentation; no GUI), `dringg-app-engine` (the core engine behind the core crate's
`EngineClient`) and `dringg-app-ui` (GPUI + gpui-component views and the `dringg-desktop` binary). Patterns for later
tasks: [`crates/dringg-app-ui/ARCHITECTURE.md`](crates/dringg-app-ui/ARCHITECTURE.md).

## Crate map

```
apps/desktop/
  crates/dringg-app-core/     GUI-independent library, #![forbid(unsafe_code)], std only
  crates/dringg-app-engine/   adapter: EngineClient over `dringg` (bindings/rust), engine setup, event thread
                              (Windows DNS servers from dringg-app-platform)
  crates/dringg-app-platform/ OS integrations WITHOUT GPUI (type-checkable for every target from any host): single
                              instance, call links, autostart, URL handlers, tray, notifications, network/wake
                              sources, Windows DNS discovery, audio polling, microphone probe; third-party: windows-sys,
                              tray-icon (Windows/macOS), ksni + notify-rust (Linux)
  crates/dringg-app-ui/       GPUI views (main, call and settings windows), theme from design tokens, `os` (wires the
                              platform crate in), binary `dringg-desktop`; third-party: GPUI Kit 0.9.1, futures, chrono
```

| Crate | Modules |
|---|---|
| `dringg-app-engine` | `map` (binding <-> domain types, every event), `CoreEngine` (`EngineClient`), `create_engine` (TLS + system trust, fallback WITHOUT TLS with the reason, never skip-verify; database at `AppIdentity::database_path`, fallback without database; DNS: none on macOS/Linux, Windows = documented UNVERIFIED stub returning none), `EventPump` (dedicated thread -> `Store::apply_event`), `DeferredEngine` (window first, engine later) |
| `dringg-app-platform` | `links` (call-link parsing), `instance` (protocol + Unix socket / Windows mutex+pipe), `desktop_entry` + `registry_model` (pure content generators), `autostart`, `url_handler`, `tray` (model, `icons`, tray-icon / ksni backends), `notify` (worker, gate, freedesktop, channel notifier for GPUI), `network` (classifier glue, Linux sysfs/procfs polling, macOS coarse probe, Windows iphlpapi), `wake`, `dns`, `audio` (polling hot-plug, microphone probe), `fsutil`, `win` (Windows helpers) |
| `dringg-app-ui` | `app` (bootstrap, `DringgApp` global, actions/shortcuts, windows, `intents` = serial job queue, `model::AppModel` = store snapshot on the UI thread, `identity`, `startup`), `os` (`OsIntegration`), `theme`, `main_window`, `dial`, `calls`, `history`, `transfer`, `settings/{general,accounts,audio}`, `widgets`, `platform/{prefs_file,secret_store,ids,dirs,clock}`, `autopilot` |

## Build, test, run

Output goes to the git-ignored `build/desktop/` (`.cargo/config.toml`). **Always `--offline`.**

```sh
export PATH=/opt/homebrew/opt/rustup/bin:$PATH
cd apps/desktop
cargo test --offline                                   # core + adapter + headless GPUI UI tests (no network, no window)
cargo clippy --offline --all-targets -- -D warnings
cargo build --offline --release                        # build/desktop/release/dringg-desktop
```

From the repository root, `pnpm build:desktop` runs the offline release build. On Windows it first runs
`build:core:windows` incrementally, refreshing the default native archive after C/C++ or C ABI changes.
Unchanged input libraries and packaging recipe preserve the desktop and binding archive timestamps.
If you set `DRINGG_CORE_LIB_DIR` or `DRINGG_CORE_LIB_ROOT`, keep the selected custom archive current yourself.

**Core library.** `dringg` links one archive (`libDringgCore.a`; `DringgCore.lib` with MSVC). `.cargo/config.toml` sets
`DRINGG_CORE_LIB_ROOT=build/desktop`, and the binding's build script takes `core-<os>-<arch>` below it for the target
being built: `core-macos-aarch64`, `core-linux-x86_64` / `core-linux-aarch64`, `core-windows-x64` (an already set
`DRINGG_CORE_LIB_DIR` or `DRINGG_CORE_LIB_ROOT` wins). **Windows**: `pnpm build:core:windows` (see "Windows" below). On macOS it was built like
`scripts/build-core-apple.sh` but only into `build/desktop/`: `cmake -S . -B build/desktop/core-build
-DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF -DCMAKE_OSX_ARCHITECTURES=arm64 -DCMAKE_OSX_DEPLOYMENT_TARGET=14.0`,
`cmake --build build/desktop/core-build --target dringg_core`, then `libtool -static` of `libdringg_core.a`,
`third_party/install/darwin-arm64/lib/lib*.a`, Homebrew `libssl.a libcrypto.a libopus.a` into
`build/desktop/core-macos-aarch64/libDringgCore.a`. **Linux**: see "Linux" below (verified in a container).

**Run.** `build/desktop/release/dringg-desktop [--null-audio] [--no-os-integration] [--start-in-tray] [--trace]
[--exit-after <s>] [--watchdog <s>] [sip:…|sips:…|tel:…]`. `--no-os-integration` (implied by `--autopilot`) turns off
everything with an effect outside the process: no tray icon, notifications, single-instance socket/pipe, network/wake/
audio sources; Settings ▸ General says so. **Development runs on the owner's Mac must use it** (otherwise a tray icon
appears in the menu bar).

**App icon.** The Windows executable embeds the shared icon from `assets/icons/`. On Linux, a normal launch
installs the icon and launcher in the current user's XDG data directory. Both windows use the app identity as
their Wayland app id / X11 WM_CLASS, matching the launcher and icon names so the desktop can show the app icon.
This does not change the default call-link handlers. `--no-os-integration` skips the Linux installation.

**Cross type-check** (no SDK needed; installs only the rustup targets):

```sh
rustup target add x86_64-pc-windows-msvc x86_64-unknown-linux-gnu aarch64-unknown-linux-gnu
for t in x86_64-pc-windows-msvc x86_64-unknown-linux-gnu aarch64-unknown-linux-gnu; do
  cargo clippy --offline -p dringg-app-platform --all-targets --target $t -- -D warnings
  DRINGG_SYS_NO_LINK=1 DRINGG_SYS_ALLOW_NO_LAYOUT=1 cargo check --offline -p dringg-app-engine --all-targets --target $t
done
```

The GPUI UI requires platform build tools beyond the portable checks above: Windows resources and a genuine HLSL
shader compiler for Windows, and a target C compiler plus Wayland development inputs for Linux. The baseline native
Windows build is BUILD-020 (see "Windows"); Linux builds use the documented container. Current Windows cross-build
provenance and executable evidence are tracked in the later release section and `../../docs/TEST_REPORT.md`.

| Setting | Effect |
|---|---|
| application id | debug build: `org.dringg.phone.desktop.dev`; release: `org.dringg.phone.desktop`; `DRINGG_APP_ID` overrides (blank = `…unbundled`, never production) |
| data + preferences | Linux `$XDG_DATA_HOME`/`$XDG_CONFIG_HOME` (or `~/.local/share`, `~/.config`), Windows `%LOCALAPPDATA%`/`%APPDATA%`, **macOS (dev only) `~/Library/Application Support/DringgDesktop/`**, each + the identity's folder (`DringgPhoneDesktop`, `DringgPhoneDesktop.dev`); `DRINGG_DATA_DIR` overrides the base |
| preferences | `<identity folder>/preferences.txt`: versioned `key=value` text file (std only), atomic replace, mode 0600 |
| passwords | GPUI's credential API (Keychain / Credential Manager / Secret Service), item `<app id>.sip/<account uuid>` |
| `--null-audio` / `DRINGG_NULL_AUDIO=1` | the core never opens a sound device or the microphone (no OS permission prompt) |
| `--lang <code>` / `DRINGG_LANG=fr` | user interface language. Default: the OS preferred UI languages (`sys-locale`), first supported one by primary subtag (`fr-CA` → fr), else English. Texts: `dringg-app-core/src/i18n/` (`en.rs`, `fr.rs`; a new language = one file + its name in the `languages!` line of `mod.rs`) |

**Live checks** (shared Asterisk, account 1003, under the shared lock, null audio, dev id):

```sh
set -a; . infrastructure/sip-test-server/test-accounts.env; set +a
DRINGG_IT_SERVER=127.0.0.1:5060 lockf <lock> cargo test --offline -p dringg-app-engine --test live -- --nocapture
DRINGG_IT_SERVER=127.0.0.1:5060 DRINGG_APP_ID=org.dringg.phone.desktop.dev DRINGG_DATA_DIR=$PWD/build/desktop/autopilot-data \
  lockf <lock> build/desktop/release/dringg-desktop --autopilot 600 --trace     # exits 0/1, 15 s watchdog
```

The autopilot clicks the real controls through GPUI (`Window::dispatch_event` at their painted bounds), types into the
real inputs, adds 1003 (SRTP mandatory + opt-in), waits Registered, dials 600, requires Active + media + SRTP + RTP in
both directions, hangs up, deletes the account in Settings (database row + credential item) and quits.

## What works (this slice)

Main window (360x600, min 320x480, "Dringg Phone"): account status (pill + registration notice with Edit…/Try again),
global error banner, incoming-call banner (Answer/Decline, focus on the banner), tabs Dial / Calls / History / Contacts + Settings
button, status bar (engine state, storage issue). Dial: field (Enter calls, paste sanitising), 12-key pad with letters, account
selector with several registered accounts, Call with its visible disabled reason, DTMF mode "Send tones / Dial a new
call", empty state "Add account…" -> Settings ▸ Accounts with the empty form already open. Calls: audio notice at the top of the
tab ("Connecting audio…" / "Audio could not be started: …", role Status, only while a call is live), focused card (state
badge, duration ticking once a second only while needed, SRTP lock/"Not encrypted" only when active, codec,
Mute/Hold/Transfer…/Keypad/Hang up, blind-transfer progress), other calls as rows (Switch/Hold/Transfer…/Hang up/Answer/
Decline), "not on speaker" hint, ended reason then 3 s dismissal (failures and unread transfer messages stay).
**Blind transfer**: Transfer… (active calls only, the core's action lists) opens a sheet replacing the content area:
destination field with the dial field's input rules, Transfer / Cancel / Escape, the core's validation error inline (the
sheet stays open); on success it closes and the card/row shows "Transfer requested… / accepted… / Transferring… /
Transferred", "Transfer failed (400 Bad Request)" (dismissible, retry possible) or, when the call ended after the peer
accepted, the neutral "Transfer outcome unknown"; Transfer… is disabled while a transfer is in progress. The later
desktop call-window extension below adds supervised transfer and contact selection. **History** (Mod+3): newest first, 50 per page (more on scroll near the end, when focus reaches the last rows,
or "Show older calls"), reload on the core's history-changed event; rows: direction/missed icon + word, sanitised name and
address, account, "Today at 14:32", talk time, SRTP lock; double-click or Enter = call back (the entry's own account; an
unregistered one shows the inline error), buttons Call back / Copy number / Delete, "Clear history…" with confirmation,
empty state, "Calls are not recorded" with the reason when there is no database. Rows are Tab stops; Up/Down/Home/End move
between rows. Settings window (one instance, Mod+,): General (System/Light/Dark, live), Accounts (list, enable switch, add/edit
form with the core rules, delete with confirmation, Escape closes), Audio (microphone/speaker from the engine list,
"System default", saved by name). Shortcuts Mod+1/Mod+2/Mod+3/Mod+,/Mod+L/Mod+Q, Escape closes sheets/confirmations; digits/*/# outside text fields -> tones
(or the dial field). AccessKit enabled; roles/names on every control and status.

## Contacts

Contacts show live availability with an English/French text label and a colored indicator: Available, Busy, Away,
Offline, or Unknown. The app subscribes to SIP presence through the selected registered account (the same fallback
as calling). Only a server notification can mark a contact Available or Offline; unsupported or unavailable presence
stays Unknown. Presence does not disable calling and is never saved or included in CSV. While Contacts is open,
the first 64 filtered matches are monitored; use search for other contacts. Leaving Contacts, deleting or changing
a contact, changing accounts, losing registration or going offline removes obsolete subscriptions and clears status.
SIP presence/PIDF and RPID are implemented; dialog-event BLF and compatibility with a particular user's PBX have not
been validated. The server must allow presence subscriptions for the configured account.

Availability validation on Windows (2026-11-16): 400 desktop tests pass (one hardware-dependent test ignored),
with Clippy warnings denied. Native tests exercise real loopback SUBSCRIBE/NOTIFY, network invalidation, bounded
subscriptions and failure during cleanup. The broader native Debug/Release suite reports two UDP source-address
failures also reproduced in the pre-presence binary, plus a CLI test failure decoding localized Windows error text
as UTF-8. ASan/UBSan were not run on this MSVC host. Android and Apple validation limits are recorded in their READMEs.

You can manage contacts (`Ctrl+4`, `Cmd+4` for macOS development) without a SIP account. Create or edit a contact's name,
phone/SIP address, email and multiline notes; search any field, copy an address, or delete after confirmation.
**Call** immediately calls the contact using the selected registered account, or the first registered account when
the selection is unavailable, and opens Calls after success. The current dial draft and account choice are preserved.
Missing accounts, the call limit and engine failures appear inline in Contacts. Typing in Contacts never sends DTMF.

**Import CSV** and **Export CSV** use native file dialogs. Files are UTF-8 with a header:

```csv
name,address,email,notes
Alice,1001,alice@example.com,Support
Bob,sip:bob@example.com,,Office
```

`name` and `address` are required; `phone`, `number`, `phone number`, `sip` and `sip address` are accepted aliases for
`address`. Email and notes columns are optional. Quoted commas, escaped quotes and multiline notes are supported,
as are UTF-8 BOMs and LF/CRLF line endings. Imports validate the whole file before saving. Existing destinations
win; duplicates in the file or address book are skipped and counted. Formatting is removed from phone numbers;
SIP user names remain case-sensitive. Limits: 5 MiB per interchange file and 10,000 contacts. CSV is portable to the
iOS and Android implementations; fixtures live in `tests/fixtures/contacts/`.

The local book is `<identity data folder>/contacts.csv`, a versioned private format with stable IDs. File operations
run on the serial intent queue. Saves use a flushed temporary sibling and atomic replacement; failures retain the
previous book and show an error. An unreadable or invalid book disables changes until a successful retry, and export
cannot overwrite a recognized private book. Dev and production data remain separate. No OS address-book permission
or cloud service is required.

Implementation: `dringg-app-core/src/contacts.rs`, `dringg-app-ui/src/contacts.rs` and
`dringg-app-ui/src/platform/contacts_file.rs`. Core tests cover CSV/validation/rollback, file tests cover restart and
corruption, and headless UI tests cover CRUD, search, confirmations, direct calling with account selection and failure
handling, preservation of dial drafts, DTMF isolation and import/export.

## OS integrations (GPUI-006d)

Incoming calls loop the bundled `assets/audio/ringtone.wav` (the owner-supplied MP3, decoded to PCM).
Windows plays it through WinMM; Linux needs `pw-play`, `paplay`, or `aplay` installed. Playback uses the
system default output, independently of the SIP speaker choice, and continues when the app is focused
or in the tray. One loop covers all unanswered incoming calls; answering, declining, remote cancellation,
engine stop, and quit stop it when no unanswered calls remain. Incoming banners are silent to avoid a
second notification sound. `--null-audio`, `--no-os-integration`, and headless tests stay silent.
Native macOS and iOS use their own platform ringtone integrations; the GPUI macOS development app stays silent.
See [ADR 0015](../../docs/architecture/decisions/0015-bundled-incoming-ringtone.md).

Status legend: **RUN-macOS** executed on the macOS dev machine; **RUN-container** executed in the Ubuntu 24.04
container (no desktop; fake D-Bus services where noted); **TYPE-CHECKED** `cargo check` + `clippy -D warnings` for that
target passed; **BUILT-Windows** compiled, clippy-clean and unit-tested natively on Windows 11 (BUILD-020, over SSH:
no interactive desktop, so nothing visible ran); **UNVERIFIED** never executed there. The Windows checklist for the first real session is
[`WINDOWS-CHECKLIST.md`](WINDOWS-CHECKLIST.md).

| Feature | What | Windows | Linux | macOS (dev) |
|---|---|---|---|---|
| Single instance | Win: named mutex + pipe, `AllowSetForegroundWindow`; Linux/macOS: Unix socket 0600 (`$XDG_RUNTIME_DIR`, else data dir), stale-socket takeover; protocol bounded + strict | BUILT-Windows, UNVERIFIED at run time | RUN-container (tests incl. two processes; the real binary twice) | RUN-macOS (tests incl. two processes) |
| Call links `sip:`/`sips:`/`tel:` | parsed (hostile table), PRE-FILL the dial field, focus; never dial | parsing RUN (pure); arrival UNVERIFIED | RUN-container (real binary: forwarded `tel:` link) | RUN-macOS (headless UI tests) |
| Call-link registration | only from Settings ▸ General; Win: HKCU Classes ProgID + scheme keys + Capabilities/RegisteredApplications, status from `UserChoice`; Linux: `.desktop` `MimeType` + `mimeapps.list` defaults | content RUN (unit, also on Windows), writes UNVERIFIED | RUN-container (temp XDG dirs) | not offered |
| Start at login | Win: HKCU `Run` value (+ Task Manager flag read); Linux: XDG autostart file; `--start-in-tray` | content RUN (also on Windows), writes UNVERIFIED | RUN-container (temp XDG dirs) | not offered |
| Tray + close-to-tray | tray-icon (Win/macOS), ksni (Linux); status glyphs drawn in code; menu from `presentation::menu_bar`; close = window CLOSED, reopen from tray; Quit with live calls asks | BUILT-Windows, UNVERIFIED at run time | RUN-container against a fake StatusNotifierWatcher (register, ToolTip, Activate, dbusmenu layout, NeedsAttention); no-host → disabled row with reason | TYPE-CHECKED; NOT RUN (would show an item in the owner's menu bar); UI logic RUN-macOS with a fake tray |
| Notifications | core `CallNotifier` on a worker thread, suppressed while the main window is focused; Linux notify-rust with Answer/Decline/default + close; Windows GPUI `SystemNotification` (toast, running process only) | BUILT-Windows (GPUI toast path compiles); UNVERIFIED at run time | RUN-container against a fake `org.freedesktop.Notifications` | none (owner's notification centre untouched); routing RUN-macOS with a recorder |
| Network change | Win: `NotifyIpInterfaceChange`/`NotifyUnicastIpAddressChange` + `GetAdaptersAddresses`; Linux: sysfs/procfs polling 3 s; macOS: coarse route probe 5 s → core `NetworkCoordinator` | BUILT-Windows, UNVERIFIED at run time | RUN-container (dummy interface up/down) | probe RUN-macOS (unit) |
| Wake from sleep | Win: `PowerRegisterSuspendResumeNotification`; Linux/macOS: wall-clock vs monotonic jump | BUILT-Windows, UNVERIFIED at run time | decision RUN; real suspend UNVERIFIED | decision RUN; real sleep UNVERIFIED |
| DNS servers (engine) | Win: adapters' DNS servers, ≤4, filtered (no `fec0::/10`, link-local, unspecified); NOT refreshed at runtime (core gap, logged) | BUILT-Windows, UNVERIFIED at run time | n/a (core reads resolv.conf) | n/a |
| Audio hot-plug | polling `refresh_audio_devices` every 3 s ONLY while the Audio pane is open or a call is live (no `IMMNotificationClient` COM object) | BUILT-Windows, UNVERIFIED at run time | RUN (unit) | RUN (unit) |
| Microphone access | Win: ConsentStore registry (HKLM + HKCU + NonPackaged) → notice + `ms-settings:privacy-microphone`; Linux: nothing to probe | decision RUN, read UNVERIFIED | n/a | n/a |

### Dependencies added (owner-approved, GPUI-006d)

`cargo fetch` added exactly these crates to `Cargo.lock` (8, all permissive; licences from each crate's metadata):

| Crate | Version | Licence | Pulled in by | Targets |
|---|---|---|---|---|
| `tray-icon` | 0.26.1 | MIT OR Apache-2.0 | dringg-app-platform | Windows, macOS (`default-features = false`: no libappindicator/GTK) |
| `muda` | 0.21.2 | Apache-2.0 OR MIT | tray-icon | Windows, macOS |
| `crossbeam-channel` | 0.5.17 | MIT OR Apache-2.0 | tray-icon, muda | Windows, macOS |
| `dpi` | 0.1.2 | Apache-2.0 AND MIT | muda | Windows, macOS |
| `keyboard-types` | 0.8.3 | MIT OR Apache-2.0 | muda | Windows, macOS |
| `ksni` | 0.3.7 | Unlicense | dringg-app-platform | Linux (`async-io` + `blocking`, no tokio) |
| `pastey` | 0.2.3 | MIT OR Apache-2.0 | ksni | Linux |
| `task-local` | 0.1.1 | MIT OR Apache-2.0 | ksni (`async-io`) | Linux |

Already in the lock and now used directly: `windows-sys` 0.61.2 (MIT OR Apache-2.0; Windows only), `notify-rust` 4.19.0
(MIT OR Apache-2.0; Linux only, the features GPUI already enables). Everything else they need (zbus 5, objc2, async-io,
windows-sys, png …) was already in the lock. **`auto-launch` was not added**: autostart is one registry value / one
file, written directly (`autostart.rs`). **Not used**: `zbus` directly (logind `PrepareForSleep`) — in the lock but not
approved as a direct dependency; `libc` (rtnetlink) — same; Linux uses sysfs/procfs polling and a clock-jump wake
detector instead.

### Packaging requirements found (Windows)

- Toasts (GPUI path): an unpackaged exe gets an AppUserModelID written by GPUI at the first toast
  (`HKCU\Software\Classes\AppUserModelId\<app id>`, DisplayName). Reliable toasts need the installer to create a
  Start-menu shortcut with `System.AppUserModel.ID = org.dringg.phone.desktop` (or MSIX identity). No activation after
  the process exited (no COM activator), no `incomingCall` scenario, silent.
- Call links: Windows 8+ honours the user's `UserChoice`; the installer can only register (as the app does) — the user
  confirms in Settings ▸ Default apps.
- The autostart value carries `--start-in-tray`; it does not carry `DRINGG_APP_ID` (release identity).

## Deferred (later tasks; nothing of it is shown in the UI)

Toasts with COM activation / `incomingCall` scenario (own WinRT code), removing the call-link registration from the UI,
logind sleep signal, rtnetlink, `IMMNotificationClient`, packaging/signing, long-press 0 for "+" on the pad (type "+" instead), window size/position memory,
focus trapping for the transfer sheet (it replaces the content area instead; GPUI 0.3.12 has no modal host),
history search/filter, multi-select delete, a context menu on history rows (buttons are used), live-region announcements
(GPUI 0.3.12 has no live-region API: alerts are `Role::Alert` only).

## Linux

**VERIFIED in a container (GPUI-006c, Ubuntu 24.04 aarch64 from `dringg-linux-build:ubuntu24.04` + packages below, stable
Rust 1.100 from rustup, repository mounted read-only, private `CARGO_HOME`/`CARGO_TARGET_DIR`, crates from crates.io with
`--locked`, no display, no D-Bus):**

```sh
# 1. the core archive (as bindings/rust/README.md and ADR 0011 describe; 5 s)
cmake -S /src -B $B -G Ninja -DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF && cmake --build $B --target dringg_core
{ echo "CREATE $OUT/libDringgCore.a"; echo "ADDLIB $B/core/libdringg_core.a"
  for f in /src/third_party/install/linux-$(uname -m)/lib/lib*.a; do echo "ADDLIB $f"; done; echo SAVE; echo END; } | ar -M
# 2. the app
cd apps/desktop && export DRINGG_CORE_LIB_DIR=$OUT
cargo build --locked            # 1 min 37 s cold (about 400 crates, 15 cores); the binding's link list needed NO change
cargo test --locked --workspace -j 1   # core 236, adapter 11 + live (skips without DRINGG_IT_SERVER), UI lib 8, headless GPUI 29: all pass
cargo build --locked --release  # 1 min 40 s; dringg-desktop 59 MB (40 MB stripped), libDringgCore.a 7.3 MB
```

- Packages (all installed in the throwaway image, sufficient; the minimal subset was NOT bisected): the base image's
  `cmake ninja-build g++ pkg-config libssl-dev libopus-dev libasound2-dev uuid-dev libsqlite3-dev` plus `rustup clang
  libclang-dev libxkbcommon-x11-dev libxkbcommon-dev libwayland-dev libx11-xcb-dev libxcb1-dev libvulkan-dev
  libfontconfig-dev libzstd-dev`. Runtime shared libraries of the binary: libasound, libxcb(-xkb), libxkbcommon(-x11),
  libfreetype, libssl/libcrypto, libopus, libsqlite3, libuuid, libstdc++ (Vulkan, Wayland and fontconfig are loaded at run
  time).
- The headless GPUI tests (`gpui_kit::test`, the test platform) need no display, no X server, no Vulkan and no D-Bus.
- Linking the test binaries needs memory: three debug test binaries linked in parallel were OOM-killed in a 7 GB Docker VM;
  `cargo test -j 1` (or less debug info) fixes it.
- With no display the release binary still starts (GPUI falls back to a headless platform): `--null-audio --exit-after 2`
  opened the window object, started the engine, and exited 0 with a clean engine shutdown.
- The preferences tests write below `build/desktop/test-tmp` (inside the repository): a read-only mount needs a writable
  mount there.
- Data paths follow `$XDG_DATA_HOME` / `$XDG_CONFIG_HOME` (fallbacks `~/.local/share`, `~/.config`) +
  `DringgPhoneDesktop[.dev]`; `cfg(unix)` covers the 0600 preference file mode.

**GPUI-006d container run (same image; script `crates/dringg-app-platform/tests/linux_container.sh`, `--locked`,
private `CARGO_HOME`/target under `build/desktop/linux-d`, deleted afterwards, `--cap-add NET_ADMIN` for the container's own
network namespace only):** build 2 min 41 s; `clippy --workspace --all-targets -D warnings` clean; `cargo test --workspace`
all pass (core 236, engine 11 + live 2 skipped-by-env, platform 50 + 2 two-process + 4 D-Bus no-ops, UI lib 8, headless
GPUI 38). Linking needs memory: `CARGO_PROFILE_DEV_DEBUG=line-tables-only` and `-j 1` for the tests (a parallel test
build was SIGKILLed in the 7.7 GB Docker VM). Exercised for real:

- XDG writers with `XDG_CONFIG_HOME`/`XDG_DATA_HOME` set to a temp dir: autostart file written / removed; handler
  `.desktop` + `mimeapps.list` defaults written, status read back `Registered` (exact files in the log).
- Network: `/sys` + `/proc` probe; a `dummy0` interface brought up and down → the polling source reported
  `{eth0}` → `{dummy0, eth0}` → `{eth0}`, `PathChangePolicy` = trigger, trigger.
- D-Bus (`dbus-run-session` + `tests/fake_dbus_services.py`): ksni registered with the fake StatusNotifierWatcher,
  `ToolTip`, `Activate` → `ShowWindow`, dbusmenu layout, `Status=NeedsAttention` after an update; notify-rust `Notify`
  with actions answer/decline/default, urgency 2, `ActionInvoked answer` → `Answer(7)`, `CloseNotification`, `default` →
  `Open`. Without the services: tray `NoHost` (ServiceUnknown), notifications `Unavailable`.
- The real `dringg-desktop` (headless GPUI, fake services): first launch registered its tray with the fake watcher and
  created `$XDG_RUNTIME_DIR/<id>.instance.sock` (mode `srw-------`, removed again at quit); a second launch with `tel:+1 555 0100` printed
  "launch forwarded" and exited 0 in 6 ms; the first logged "tel link received: the dial field is pre-filled" and quit 0.

**UNVERIFIED on a real Linux desktop**: a real tray host (KDE, GNOME + AppIndicator), a real notification daemon,
`xdg-open` of a `tel:` link, autostart at a real login, suspend/resume, a window on X11 and on Wayland, input/IME, theming and scaling, the Secret Service
credential path (`CredentialSecretStore` compiles against GPUI's credential API on Linux, but nothing was stored or read:
needs a running secret service such as gnome-keyring or KWallet), real audio (ALSA through the core), the live autopilot,
packaging.


## Windows

**VERIFIED-built (BUILD-020, Windows 11 x64 26100, VS 2022 17.14 / MSVC 14.44, Rust 1.100, over SSH):**

```bat
pnpm build:core:windows     & rem pinned deps + core -> build\desktop\core-windows-x64\DringgCore.lib
pnpm build:desktop          & rem cargo build --release: build\desktop\release\dringg-desktop.exe (~36 MB)
pnpm test:desktop           & rem cargo test --workspace (incl. the headless GPUI UI tests) + clippy -D warnings
pnpm dev:desktop            & rem debug build + run, development app id
```

The tasks enter the Visual Studio x64 environment themselves (vswhere + `VsDevCmd.bat`, this process only), which also
puts `fxc.exe` (GPUI's release shader compiler) on `PATH`; no Developer prompt and no `GPUI_FXC_PATH` are needed.

| What | Status on Windows |
|---|---|
| Core, dependencies, `DringgCore.lib`, Rust binding | VERIFIED: built; core unit tests 231/231 ctest tests, binding tests pass (null audio) |
| App release build, workspace tests (core 236, engine 11 + 2, platform 38, UI 8 + 37 headless GPUI tests), clippy | VERIFIED |
| Starting the app | Over SSH the window station is not interactive: GPUI starts headless and `dringg-desktop.exe --null-audio --no-os-integration --exit-after 5` exits 1 with "the main window could not be opened: cannot open windows while headless". UNVERIFIED on a real desktop (`WINDOWS-CHECKLIST.md` step 4) |
| Rendering, Remote Desktop, no-GPU (WARP), accessibility (Narrator/NVDA), high contrast, text scaling | UNVERIFIED (checklist steps 4-5) |
| Single instance (named mutex + pipe), call links, URL-handler registration, autostart, tray, toasts | built; UNVERIFIED at run time (checklist steps 6-9) |
| Network change / wake / adapter DNS servers | built; UNVERIFIED at run time (checklist step 10) |
| Audio | PJSIP's WMME backend (2.17's WASAPI backend is UWP-only); device list, hot-plug polling and microphone-privacy probe UNVERIFIED at run time (checklist step 11) |

- **DNS servers**: the core does not discover them on Windows (by design); `dringg_app_engine::dns` passes the adapters'
  servers (`dringg_app_platform::dns`, `GetAdaptersAddresses`). Known gap: an explicit list is never refreshed by the
  core; a change is logged and needs a restart.
- **TLS**: the desktop adapter exports native Windows trust roots to a bounded PEM file in its own data directory and
  passes it to the SIP core with `FileOnly`. Verification remains enabled. This bridge is cross-compiled; current
  Windows runtime trust-store and SIP behavior remain unverified.
- **Database**: one engine per database file is enforced with `LockFileEx`; the file inherits the ACL of
  `%LOCALAPPDATA%\<identity folder>` (no mode bits on Windows). Single instance additionally prevents a second process per
  identity and user session.
- Data under `%LOCALAPPDATA%`, preferences under `%APPDATA%`, credentials in Credential Manager.

## Direct third-party crates (all approved)

| Crate | Licence | Purpose |
|---|---|---|
| `gpui-kit` =0.9.1 (+ its pinned GPUI stack) | Apache-2.0 | UI |
| `futures` 0.3 | MIT OR Apache-2.0 | channels/tasks between threads and the UI thread |
| `chrono` 0.4 (`clock`) | MIT OR Apache-2.0 | local UTC offset for history times |
| `windows-sys` 0.61, `tray-icon` 0.26, `ksni` 0.3, `notify-rust` 4.19 | see "Dependencies added" | OS integrations (`dringg-app-platform`) |

## app-core / binding friction

- Resolved in GPUI-006c: the engine status line, per-profile account status, incoming banner, "Calls (n)" and the
  duration-ticker predicate moved into `presentation::app_status` (with tests; the UI crate's `view_model.rs` is gone);
  `intents::account_title_in` is exported (the duplicate is removed); `remote_name` of `CallCardPresentation` /
  `CallRowPresentation` is sanitised in the core; `SettingsModel::show_adding` / `take_add_account_request` start the add
  form from the Dial empty state.
- The GUI still namespaces the macOS development base (`DringgDesktop/`) although `AppIdentity::data_folder_name` is
  `DringgPhoneDesktop[.suffix]`, which no longer collides with the Swift app's folders.
- `DialPadModel` keeps `placing`/`error` private and blocks inside `call`/`press` (needs a worker + snapshot); a
  split "decide" / "apply result" API would remove the mutex. Same for `HistoryModel` and `TransferSheetModel`: they
  block on the engine, so the views keep them behind a mutex only intent jobs touch and render snapshots.
- `Clock::utc_offset_minutes` of `SystemClock` is 0: the UI crate supplies `LocalClock` (chrono).
- Binding: fine as is; `Engine::with_channel` + a thread was all that was needed.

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

## How the crates plug in (as designed for the core crate)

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
| data folder | `DringgPhoneDesktop` | `DringgPhoneDesktop.dev` |
| database | `<data>/DringgPhoneDesktop/dringg.sqlite` | `<data>/DringgPhoneDesktop.dev/dringg.sqlite` |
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
| `UNUserNotificationCenter` / `NSUserNotification` code, delegate | `dringg-app-platform::notify` (worker, gate, freedesktop) + `dringg-app-ui::os` (GPUI toast path) | GPUI-006d: Linux RUN-container (fake service), Windows UNVERIFIED |
| Menu-bar state, menu model, quit policy, dock badge | `presentation::menu_bar` | ported as tray state/menu/badge label |
| `MenuBarController`, status item, dock | `dringg-app-platform::tray` + `dringg-app-ui::os` | GPUI-006d tray (no dock/taskbar badge) |
| NetworkPath classifier + monitor coalescing | `intents::{PathChangePolicy, NetworkCoordinator}` | ported (poll-based, injected time) |
| `NWPathMonitor`, wake notification sources | `dringg-app-platform::{network, wake}` | GPUI-006d: Windows iphlpapi + power notification; Linux sysfs/procfs polling (PI-5: neither NetworkManager nor netlink yet) |
| Audio preference, resolver, choices, notices, AudioDeviceModel | `presentation::audio`, `intents::AudioDeviceModel` | ported |
| CoreAudio hardware monitor (+ debounce) | `dringg-app-platform::audio::PollingAudioHardwareSource` | GPUI-006d: polling while the Audio pane is open or a call is live |
| Microphone permission (`MicrophoneAccess`, notice, pre-call prompt, CORE-038 workaround) | `dringg-app-platform::audio::microphone_access` | GPUI-006d: Windows ConsentStore probe + notice (UNVERIFIED); Linux nothing to probe; no pre-call prompt |
| Settings panes, navigation tabs, shortcuts | `presentation::settings` | ported (Amendment 2026-11-14) |
| Appearance System/Light/Dark, `AppPreferences` | `presentation::settings` | ported (applying it to windows is the GUI's) |
| `AppIdentity` | `platform::AppIdentity` | ported; production id `org.dringg.phone.desktop` |
| Design tokens + colours + contrast tests | `design` | ported |
| `DesignGallery`, SwiftUI components/views | – | not applicable (GPUI crate) |
| `LevelMeter` maths | `design::level` | ported (no UI consumer yet) |
| `EngineSetup` (TLS system trust, fallback without TLS, database path) | `dringg-app-engine::create_engine` | ported (GPUI-006b) |
| Persistence/TLS status types | `domain::{PersistenceStatus, TlsStatus}` | ported |
| `CoreDatabaseTests`, `LiveTests` | `dringg-app-engine/tests/live.rs` | live store + core tests (account 1003, SRTP, hold, DTMF, history, saved account; blind transfer to 602 fails with "Transfer failed (400 Bad Request)", call stays active, History model shows the row) |
| `HistoryView`, `HistoryRowView`, `TransferSheet`, `CallCardView` transfer parts | `dringg-app-ui` `history.rs`, `transfer.rs`, `calls.rs` | ported (GPUI-006c) |


## Dedicated call window and supervised transfer (2026-11-17)

The GPUI application now opens a separate 380×660 call window (320×480 minimum) for each new live incoming or
outgoing call without replacing the main workspace. Calls navigation reopens it; closing the call window leaves
the underlying calls running. Incoming OS attention targets this surface, and notification suppression tracks
both main and call-window foreground state.

The window keeps incoming answer/decline, hangup, mute, hold/resume/switch, call-specific keypad, audio choices and
call metadata together. Transfer provides blind/supervised choices, local-contact search and an editable typed
number/SIP address. Supervision holds the original, dials on its account, enables Complete transfer after answer,
and offers Return to caller. Its panel remains visible when consultation becomes the expanded call. Failed and
unknown outcomes preserve recoverable calls; stale keypad and conflicting source actions are refused.

`dringg-app-core::intents::SupervisedTransferModel` and `presentation::call_window::CallWindowPolicy` contain the
GUI-independent rules. The existing serial intent queue performs engine/contact work; GPUI renders snapshots and
keeps keypad input separate from editing and popup focus. The SIP core's attended API supplies genuine REFER/Replaces.

See `../../docs/TEST_REPORT.md` for executed tests and artifact paths. The macOS development build is the executable
`build/desktop/release/dringg-desktop`; it is not a native macOS `.app` distribution. Source/build checks on macOS do
not verify current Windows/Linux runtime, physical audio or real-provider transfer/media.


Current local receipt: `pnpm build:desktop` passed and produced the optimized arm64 executable above
(36,567,088 bytes); `codesign --verify --strict` passed with a linker ad hoc signature and no TeamIdentifier.
`cargo test -p dringg-app-core --lib --quiet` passed 282/282 and `cargo test -p dringg-app-ui --test ui --quiet`
passed 65/65. The final shifted-`#` KeyDownEvent regression passed separately after the full suite; strict core/UI
all-target Clippy passed again. These test-platform fixtures did not launch the normal app, read saved accounts or
exercise Windows/Linux desktop or real-provider media behavior.

## Windows x64 call-control release build (2026-11-17)

The current portable release is `build/releases/windows-x64/gpui/DringgPhone-GPUI-0.1.0-x64.exe`
(38,641,152 bytes). It includes the dedicated call window and blind/supervised transfers to contacts or typed
numbers. The executable is unsigned and embeds the SIP/media/storage libraries, C/C++ runtimes and all sixteen
genuine FXC shader blobs. Its PE import table contains only 30 Windows system DLLs; no application or Visual C++
runtime DLLs must be copied beside it.

Modern Windows OS components remain required, including Direct3D, DirectWrite, GDI+, UI Automation and ICU
(`icuuc.dll`). [Microsoft supplies ICU beginning with Windows 10 Creators Update 1703](https://learn.microsoft.com/en-us/windows/win32/intl/international-components-for-unicode--icu-);
that is an OS-dependency fact, not a tested minimum-version or graphics-driver compatibility result.

With the cached SDK/CRT, LLVM/LLD, Rust Windows target, `cargo-xwin` and Docker available, run from the repository root:

```sh
python3 scripts/build-core-windows-cross.py
python3 scripts/build-gpui-windows-shaders.py
python3 scripts/build-gpui-windows-cross.py
```

The shader helper uses pinned Microsoft FXC and its native compiler DLL in isolated Wine to compile the exact
pinned GPUI HLSL sources; it never substitutes shader placeholders. The application helper validates crate/source
checksums and every DXBC stage/profile, snapshots the current desktop/binding/header sources, then applies only a
build-script override in an ignored private workspace. The installed Cargo cache and repository lockfile are
preserved; no dependency version changes are needed. `verification.json`, `SHA256SUMS.txt` and `pe-inspection.txt`
are staged beside the EXE; source/compiler/shader provenance is under `build/windows-cross`.

See `../../docs/TEST_REPORT.md` for exact build/hash evidence. These are cross-builds from macOS. No Windows
application execution, provider transfer/media, physical audio, accessibility or Authenticode signing is claimed.
The native Windows BUILD-020 receipt above remains a separate historical checkpoint.

## Automatic account coordination (2026-11-17)

`dringg-app-realtime` is shared with Tauri and owns native P256 enrollment, protected session credentials, account-scoped
credential proofs, bounded HTTPS long polls and generated gateway routing. Same-account devices connect automatically;
Settings → Accounts shows the current master and connection state. A registered desktop takes priority. Direct-only
accounts retain their provider route; a desktop matching an enabled hosted account automatically adopts its own gateway
TLS/SRTP route while preserving original settings/passwords. Account handoff uses `dg_account_remove_if_idle`, so a
newly arrived call cannot be ended by a routing update. Authoritative fresh master status declines competing new forks
with SIP486. Profile edits invalidate old observations immediately. No code association UI is used.

The current Windows GPUI executable is 42,241,024 bytes, SHA256
`b6e8ec20f7ac37faba350b98e91cae0530d3847e23fb540ec3110b6f32640cc3`. It is cross-built with genuine FXC shaders
and static application/native runtimes; the import verifier passes. Current Windows execution remains unverified.
The macOS GPUI release executable is under `build/releases/macos-arm64`; native Swift macOS remains the functional
reference. See `docs/TEST_REPORT.md` for current build receipts and retained physical-device/media gates.

**Transfer contact picker (2026-11-25).** The transfer sheet lists saved contacts as people: address-book entries with
the same name (ignoring case and surrounding spaces) are one row ("Alice · 2 numbers"), and picking such a person shows
a Number radio group; Transfer / Call to consult is disabled with "Choose which number to use." until one is chosen.
This works for blind and supervised transfer, and typing a number or SIP address still works (editing the field ends
the contact selection). The rule is `TransferContact` / `TransferSheetModel` in `dringg-app-core`, the same as the
native macOS app; the address-book format is unchanged (one number per entry). Core and headless UI tests cover it;
the binary was not launched, so layout and real transfers are unverified.
