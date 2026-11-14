# ADR 0011 — Windows/Linux desktop UI: evaluation of Native Shell (NSH) against WinUI 3 + Qt 6
Status: **PROPOSED** (2026-11-14, SPIKE-001). The owner decides.

## Context

The plan is one native app per platform behind the C ABI (`overview.md`): SwiftUI on macOS/iOS (macOS exists and
works), Compose on Android, **C#/WinUI 3 on Windows** (`bindings/csharp`, `apps/windows`, WIN-001–014) and
**C++/Qt 6 on Linux** (`bindings/qt`, `apps/linux`, LNX-001–013). The owner asked whether ONE app on
[Native Shell](https://nsh.dev) (Rust, Apache-2.0, `github.com/longbridge/nsh`, created 2026-10-14, v0.5.0 of
2026-11-11) could replace both. NSH renders with each platform's own stack (Win32 + Direct2D/DirectWrite, GTK 4 +
Pango, AppKit) from Rust and/or TSX components, with an unstyled control layer (`nsh/base`) that the app styles.

This record separates what was **built and measured** in a time-boxed trial from what was only **read**
(docs at nsh.dev / `website/docs`, source at `longbridge/nsh` commit `f864983`, 2026-11-14).

## What was built and measured

| Item | Result |
|---|---|
| `bindings/rust/dringg-sys` | Hand-written FFI (no bindgen/libclang); `build.rs` compiles a C probe against the real `dringg.h` and a test compares `sizeof`/`offsetof` of all 4 mirrored structs (59 values) — passes on macOS arm64 and Linux aarch64. |
| `bindings/rust/dringg` | Safe wrapper (lifetime and Send/Sync model in the crate docs, mirrors `Engine.swift`): struct_size-checked event reads, strings copied in the callback, user_data freed after destroy, no destroy on core threads, shutdown releases its lock before destroy (handler calls get `InvalidState`, not a deadlock), panics caught at the FFI edge. Std-only, no crates.io dependency. |
| `cargo test` (stock cargo 1.100.0, `--offline`) | macOS: 17 ok (5 unit, 10 engine incl. 10× create/shutdown, unreachable registrar IN_PROGRESS→FAILED, second engine refused, shutdown-from-handler refused, log sink, drop-then-recreate; 2 sys). Without `DRINGG_IT_SERVER` the live test is one of the 17 and only returns early (a skip). Linux (ubuntu:24.04 aarch64 container, Release core built there, appendix): the same 16 real passes + live skipped. |
| Live test, macOS, under the shared lock | 1002 registered (2.6 ms on loopback), call 600 → ACTIVE + media ACTIVE `opus/48000`, after 1.5 s rx/tx = 75/75 packets, 0 lost, hang-up → ENDED. |
| `apps/shell-spike` (NSH **0.4.0** crates, AppKit backend) | Builds with stock cargo offline (349 crates, all already in the machine's cargo cache from 2026-11-09). Runs; events → `tokio` channel → `spawn`ed task on NSH's engine thread → signals → NSH commit (trace: one `commit … mount items` line per event batch, < 1 ms after the event). Live autopilot through the app's own `Ui::call`/`Ui::hang_up` (the buttons' handlers): registered, Active with media (opus/48000), rx/tx 78/78 after 1.5 s, Ended 200 OK, clean shutdown, exit 0. |
| Measurements (macOS arm64, release) | First frame 185 ms after process start (core creation 58 ms of it); max RSS 110 MB, peak footprint 26 MB; binary 51.6 MB (39.3 MB stripped, core included); clean release build 68 s wall; `build/shell-spike` grew to 3.9 GB for one debug + one release build. |
| Model bug found by the live run | The core reports CALL_MEDIA ACTIVE **before** CALL_STATE ACTIVE; the spike's first model overwrote the media line. Fixed and unit-tested (`media_before_active_is_kept`). Every UI on every platform must handle this order. |

**Not built or not seen:** anything on Windows; the NSH UI on Linux (its crates are not in the cache, see
"Stopped for the owner"); anything visual (no Screen Recording permission: the macOS window was never seen);
a synthesised click (the autopilot calls the handlers; NSH's headless driver `nsh-testing` was not available);
NSH 0.5.0's Rust APIs (tray, windows, quit, login item, global shortcuts exist only from 0.5.0 — the 0.4.0
`element::desktop` module lacks all of them: 58 new public function names there in a week); `nsh run` / `nsh package` for a
Rust app (both build against the CLI-version crates, 0.5.0, i.e. a download).

### Stopped for the owner (not downloaded)

- **nsh 0.5.0 Rust crates and their dependency tree from crates.io** (`nsh-core/-base/-engine/-macros`
  0.5.0, `nsh-platform-linux` 413 KB, `nsh-platform-windows` 572 KB, `nsh-testing` 398 KB, `nsh-platform-tui`,
  plus roughly 350–670 transitive crates: gtk4-rs/glib/gio, `windows`, tokio, taffy, image codecs …; the 0.4.0
  macOS lock alone is 349 crates). Building ANY Rust NSH app for Windows or Linux, any app on 0.5.0, and the
  headless UI tests need this. It is the normal Rust supply chain (crates.io), not the longbridge release.
- **huacnlee/cargo** (a Cargo fork from `huacnlee.github.io/cargo/install.sh`). NOT required: the docs only
  "recommend" it to cap disk use (`installation.md`); NSH's own CI installs it on every job
  (`.github/actions/cargo/action.yml`). Stock cargo built and ran everything above. Its value is real (3.9 GB for
  one app here) but it replaces `~/.cargo/bin/cargo` with a fork from one maintainer.
- `nsh check` downloads TypeScript 7 from npm; the `tui`/`gpui`/`web` components come from the GitHub release.
  Neither was needed for a Rust app and neither was fetched.

## Capability table (Windows / Linux)

Evidence paths are in `longbridge/nsh` at `f864983` (`docs:` = `website/docs/`, `mod:` = `website/modules/`,
`src:` = `crates/`). "Read" = documented and present in source, not run by us.

| Capability | Windows | Linux | Evidence | Gap / workaround for a softphone |
|---|---|---|---|---|
| Tray icon + menu | Read: notification-area icon, menu, click | Read: StatusNotifierItem + dbusmenu over GIO; GNOME needs the AppIndicator extension | mod:nsh-desktop.md#tray; src:nsh-platform-linux/src/tray.rs, nsh-platform-windows/src/tray.rs | Rust API only since 0.5.0 (absent in 0.4.0); one tray per app; no badge on the icon itself. GNOME gap is the same for Qt. |
| Second top-level window (Settings) | Read: `window()` / `<Window>` kinds normal/dialog/panel/popup, one engine shares signals | Read: same; or several `AppView`s with an `Arc` store | mod:nsh-desktop.md#windows; docs:linux.md "Several windows sharing data" | Rust API 0.5.0+. "Closing the main window closes them and ends the app" unless the app keeps it hidden. |
| Close-to-tray / start hidden | Read: `defaultVisible: false`, close request handling, `keep_alive_on_close` | Read: same | mod:nsh-desktop.md "The main window", "Closing" | — |
| App menu / context menus | Read: menu bar, `popup_menu`, edit menu on inputs | Read: same (GTK popovers) | mod:nsh-desktop.md#menu; docs:windows.md | Menus are NSH's own rendering on Win32, not WinUI flyouts. |
| Keyboard: tab order, focus, shortcuts | Read: Tab across focus stops incl. pressables (source), app `keymap`; Alt+F4, F11, Ctrl+Q not bindable | Read: Tab in GTK focus chain, `keymap` window-wide | src:nsh-platform-windows/src/keyboard.rs; docs:windows.md#keyboard (says "text fields" only — docs lag source) | Focus rings are the app's (`focus:` styles): we must design and test them. |
| Global hotkeys | Read: `RegisterHotKey`-style, refused if taken | Read: XDG GlobalShortcuts portal (user may rebind/refuse) | mod:nsh-desktop.md#globalshortcut | Same platform limits as Qt. |
| Accessibility | Read: UI Automation provider tree (control types, Invoke/Toggle/Value/Scroll…); alerts/toasts not exposed, headings level 1 | Read: GTK accessible roles → AT-SPI; no `accessible` grouping, no custom actions, live regions emulated by announcements | src:nsh-platform-windows/src/access.rs (+ access/uia.rs, 2.6 k lines); src:nsh-platform-linux/src/access.rs (2.7 k lines); docs:windows.md, linux.md | **Never tested with Narrator/NVDA/Orca** by us. An incoming-call alert must be announced explicitly. |
| IME / international input | Read: windowless RichEdit with in-place IME and TSF (dictation, emoji panel) | Read: GtkIMContext preedit | src:nsh-platform-windows/src/text_input.rs; src:nsh-platform-linux/src/text_input.rs | **Open 0.5.0 regression #1747: Windows text inputs draw text at 1/scale and shifted on displays > 100 %** (most laptops) — a dial field would be blank. |
| Theming: follow OS dark mode live; System/Light/Dark at run time | Read: follows Settings > Colors live; `set_color_scheme(System/Light/Dark)` at once | Read: XDG settings portal, live; same API | docs:windows.md, linux.md; mod:nsh.md#setcolorscheme | Matches the 2026-11-14 amendment; token theme (shadcn-style) maps to our tokens. |
| High DPI / per-monitor | Read: Per-Monitor-V2, `WM_DPICHANGED` | GTK scale | src:nsh-platform-windows/src/app.rs:698, app_window.rs:777 | See #1747. |
| Look vs WinUI/Fluent, GNOME/libadwaita | App-drawn controls (Direct2D); no Fluent, no Mica, no WinUI controls | GTK 4 widgets as views, no libadwaita | docs:goals.md; nsh-base is "unstyled" | We would design and build every control's look (buttons, fields, switch, select, list rows, settings form) from `ui-design-system.md` tokens. It will look like *our* app, not like Windows 11 or GNOME. |
| Credential store | None in NSH (issue #1061 open, mobile-only) | None | gh issue 1061 | Own Rust: `windows` crate (PasswordVault/DPAPI) and Secret Service (D-Bus) — written and tested per OS by us. |
| Notifications with Answer/Decline | No actions: `Notification {id,title,body,silent}`, press reports id only | Same | src:nsh-core/src/notifications.rs | **Incoming-call toast with buttons must bypass NSH**: WinRT `ToastNotification` with actions + AUMID/COM activation (Windows), `org.freedesktop.Notifications` actions via D-Bus (Linux). |
| Autostart | Read: HKCU Run value (`set_launch_at_login`) | Read: XDG autostart file; not in Flatpak/Snap | mod:nsh-desktop.md "Opening at login" | OK. |
| URL handlers `sip:`, `tel:` | `schemes` written to HKCU Classes at start; **`tel` is refused** | `.desktop` `x-scheme-handler`; **`tel` refused** | src:nsh-core/src/url_scheme.rs (`RESERVED_SCHEMES` contains `tel`) | `sip:`/`sips:` work through NSH; `tel:` (PI-1) needs our own registration and arrives via `secondInstance` args. |
| Single instance | Read: named mutex + `WM_COPYDATA` | Read: GApplication uniqueness | mod:nsh-desktop.md "Single instance" | OK. |
| Platform-specific Rust | Yes: plain `#[cfg(target_os)]` code; `nsh_platform_windows` re-exports `windows`; `run_on_main_thread`, native components/modules | Yes: `nsh_platform_linux::gtk4` | docs:rust.md, native-components.md | Works, but every OS integration above is ours to write — the same amount of platform code as with WinUI/Qt, in Rust instead of C#/C++. |
| Packaging | `nsh package`: folder + `.zip` + Inno Setup script/`-setup.exe` (per-user). **No MSIX. Unsigned** ("sign with signtool") | folder + `.tar.gz` + `.desktop`. **No AppImage, deb, rpm or Flatpak** | docs:windows.md#packaging, linux.md#packaging, packaging.md | MSIX (PI-3) and Linux formats (PI-4) are ours to script. Must package on the target OS. |
| Threading / background work | Engine thread + UI thread; `spawn` (engine thread), `background`/`blocking` (tokio) | same | docs:architecture.md, rust.md; src:nsh-core/src/element/ambient.rs | **Verified on macOS**: core thread → channel → `spawn` task → signals. No conflict with the core's own threads. |
| Toolchain | MSVC Build Tools + Windows SDK; LLVM only for QuickJS/runtime builds | GTK ≥ 4.14 dev + clang | docs:installation.md | Stock cargo works (verified on macOS); the fork is optional. |

GTK 4.14+ (and glibc 2.39 for the prebuilt runtime) means: Ubuntu 24.04+ (4.14.5 verified in the container),
Debian 13, Fedora 40+, current Arch/openSUSE Tumbleweed. **Not** Ubuntu 22.04 LTS (4.6), Debian 12 (4.8),
RHEL/Rocky/Alma 9 (4.4-era) — many corporate Linux desktops. Qt 6 is available on all of them.

## Project health (2026-11-14)

- Age 1 month; releases 0.1.0 (10-17), 0.1.1, 0.2.0, 0.3.0, 0.4.0, **0.5.0 (11-11)**: weekly.
- **Every minor release so far declares breaking API changes** (0.3.0, 0.4.0, 0.5.0 notes). 0.5.0: "No version is
  recorded in nsh-compat yet". The compatibility promise (docs:compatibility.md, `longbridge/nsh-compat`) covers
  what *built TSX bundles* touch (exports, props, Tailwind, `nsh:rt`, formats) — **not the Rust crate API**, and a
  Rust app must use the crates of exactly the CLI's version.
- Bus factor: 3 people author most commits (519 / 366 / 144 of the top contributors' commits; next is 68);
  one company (Longbridge) owns it; FUNDING names two of them.
- CI: Windows (`windows-latest`) and Linux (`ubuntu-24.04`) workflows run the backends' tests on every PR touching
  them; release builds for both. 81 open issues of 307; 21 open mention Windows, 18 Linux, 6 accessibility.
- License Apache-2.0: compatible with our GPL-3.0-or-later.

## Windows build: what it will need (unverified)

1. Rust `x86_64-pc-windows-msvc` (and `aarch64-pc-windows-msvc` for ARM laptops); Visual Studio Build Tools with
   "Desktop development with C++" + Windows SDK. LLVM only if building NSH's runtime/QuickJS from source.
2. The core with MSVC: PJSIP 2.17 built with its Visual Studio projects or a CMake port (it produces no
   `libpjproject.pc`, which `CMakeLists.txt` requires today → a Windows path in our CMake), OpenSSL 3 and Opus
   (vcpkg or pinned source builds), SQLite (amalgamation), one CRT choice (`/MD`, Rust's default) for all of them.
   The Win32 libs in `dringg-sys/build.rs` (ws2_32, iphlpapi, ole32, winmm, crypt32, bcrypt, …) are a guess.
3. Core gaps that are Windows-specific regardless of UI: `DG_TLS_TRUST_SYSTEM` not implemented on Windows; the core
   does not read Windows DNS servers (the app must pass `dns_servers`, from `GetAdaptersAddresses`).
4. A Windows machine or CI runner; nothing of the above can be built or run on this Mac.

## Risks

| Risk | Rating | Note |
|---|---|---|
| Maturity / API churn | High | 4 weeks old, breaking every minor, no recorded compatible release, Rust API outside the promise. Expect to rewrite parts of the app per release, and to pin and lag. |
| Windows quality | High, unverified | We saw nothing on Windows. 0.5.0 replaced the Windows text input and shipped #1747 (invisible text at > 100 % scale). |
| Single vendor / bus factor | High | One company, three main authors; a pivot or slowdown leaves us maintaining a UI framework. Mitigation: Apache-2.0, could be forked — at a cost we cannot carry. |
| Accessibility | Medium–High | Providers exist (UIA, AT-SPI) but untested by anyone on our side; WinUI/Qt are field-proven with Narrator/NVDA/Orca. |
| Look and feel | Medium | Not Fluent, not libadwaita: an own design system must be built and kept credible on both. Acceptable if the owner wants one brand look; a cost if users expect platform look. |
| Softphone integrations | Medium | Actionable call notifications, `tel:`, secret store, MSIX are outside NSH: platform code in Rust either way. |
| Toolchain fork | Low | Optional; stock cargo works. Disk use is the price. |
| Supply chain | Medium | ~350–670 crates per app vs. the .NET SDK + Windows App SDK / Qt. Needs `cargo vet`/`deny` policy. |
| Contributors | Medium | Rust UI + FFI is a smaller hiring pool than C#/WinUI or C++/Qt; on the other hand ONE codebase instead of two. |
| Distro coverage | Medium | GTK 4.14+ excludes Ubuntu 22.04, Debian 12, RHEL 9. |

## Impact on the architecture if adopted

- `bindings/rust` replaces `bindings/csharp` and `bindings/qt`; `apps/shell` replaces `apps/windows` and
  `apps/linux`; WIN-001–014 and LNX-001–013 are superseded by SHELL tasks. macOS (SwiftUI), iOS and Android stay
  as they are unless the owner decides otherwise (NSH could also host them; not evaluated).
- The brief's principle "native UI on every platform, no shared UI framework" is **knowingly relaxed** for
  Windows and Linux: one Rust UI renders through Win32/GTK but with our own control design.
- `overview.md`, `components.md`, `native-interop.md` (binding table: Rust row, marshalling via channel + `spawn`),
  `platform-integrations.md` (rows for notifications/URL/secrets now name the Rust crates), `ui-design-system.md`
  (one desktop look for Windows+Linux), testing strategy (headless `nsh-testing` + Windows/Linux CI runners).

## Migration outline (if adopted)

| ID | Task |
|---|---|
| SHELL-001 | Owner approves the crates.io supply chain (nsh 0.5.x + deps), adds `cargo deny`/`cargo vet` policy and a vendored or pinned lockfile. |
| SHELL-002 | Windows feasibility gate: build core (MSVC PJSIP/OpenSSL/Opus/SQLite) + `dringg` on a Windows runner; run the binding tests incl. live. |
| SHELL-003 | Windows UI gate: run the spike on Windows 11 at 100/125/150 % scale (incl. #1747), with Narrator and NVDA, IME (Japanese), dark mode; screenshots in the review. |
| SHELL-004 | Linux UI gate: same on Ubuntu 24.04 GNOME (Wayland + X11) and KDE, with Orca, IBus; tray under GNOME + AppIndicator and KDE. |
| SHELL-005 | Port `bindings/rust` to the full ABI (saved accounts, history, audio devices, TLS options); layout probe for every struct. |
| SHELL-006 | `apps/shell` skeleton on nsh 0.5.x: main window (Dial, Calls), Settings window (General/Accounts/Audio), theme System/Light/Dark before first window. |
| SHELL-007 | Desktop design system in Rust from `ui-design-system.md` tokens: button, field, switch, select, list row, call card, focus ring. |
| SHELL-008 | Secret store: PasswordVault/DPAPI (Windows) and Secret Service (Linux) behind one Rust trait; tests per OS. |
| SHELL-009 | Incoming call: actionable toast (WinRT, AUMID/COM activation) and freedesktop notification with actions; ringing; missed-call notification. |
| SHELL-010 | Tray with status + menu, close-to-tray, start hidden, launch at login. |
| SHELL-011 | `sip:`/`sips:` via NSH schemes; `tel:` own registration (HKCU Classes / `x-scheme-handler/tel`); confirm-before-dial UI. |
| SHELL-012 | Network change detection (Windows `INetworkListManager`, Linux NetworkManager D-Bus or netlink) → `handle_network_change`; DNS servers on Windows. |
| SHELL-013 | Audio device list/selection UI and OS hot-plug notifications → `refresh_audio_devices`. |
| SHELL-014 | Headless UI tests with `nsh-testing` (press by testID) in CI on Linux; Windows/Linux CI runners for build + binding tests. |
| SHELL-015 | Packaging: MSIX (or signed Inno installer) + Authenticode signing; AppImage and/or Flatpak (+ deb); decide PI-3/PI-4. |
| SHELL-016 | NSH upgrade playbook: pin exact version, one owner per upgrade, release-notes review, regression run before bumping. |
| SHELL-017 | Docs: update overview/components/native-interop/platform-integrations; supersede WIN-* and LNX-* tasks. |

## Recommendation: **STAY WITH WinUI 3 + Qt 6** (for now)

The trial shows the *integration* is easy: a std-only Rust binding passed every lifetime/ABI test on macOS and
Linux, and the core's event thread fits NSH's signal model with ten lines of glue. That is not what decides it.
The deciding facts:

1. **No stability contract yet, and none planned for the Rust API.** Every minor release (0.3, 0.4, 0.5 — one per
   week or two) broke APIs; nothing is recorded in `nsh-compat`; the promise, when it starts, covers TSX bundles,
   while our app would be Rust pinned to the exact CLI version. The Rust desktop API a softphone needs (tray,
   windows, quit, login item) appeared only in 0.5.0, three days ago.
2. **Windows — the main desktop market for a softphone — is unverified and currently regressed.** We could not run
   a single line on Windows; the release we would start on has an open bug that renders text inputs invisible or
   shifted at > 100 % display scaling (#1747). Accessibility with Narrator/NVDA/Orca is untested by anyone here.
3. **The softphone-specific integrations are outside NSH anyway.** Answer/Decline notifications, `tel:`,
   credential storage, MSIX and signing all need our own per-OS code, so the "one codebase" saving is mostly the
   widget layer — while we would also have to design every control's look ourselves (no Fluent, no libadwaita) and
   drop GTK < 4.14 distributions (Ubuntu 22.04, Debian 12, RHEL 9).

Cost of this recommendation, stated plainly: two UI codebases (C#, C++) and two bindings instead of one Rust app
and one binding. If the owner values one codebase above those risks, the alternative is **ADOPT WITH CONDITIONS**,
with these conditions as hard gates before any WIN/LNX work is cancelled: SHELL-001 approved; SHELL-002/003/004
pass (Windows and Linux, incl. #1747 fixed and a screen-reader walkthrough); NSH has recorded its first compatible
release; and the team accepts SHELL-016 as a standing cost. Re-evaluate either way when those facts change;
`bindings/rust` is cheap to keep.

## Appendix — Linux check as run (throwaway image `spike001-nsh-linux:throwaway`, removed afterwards)

Image: `FROM dringg-linux-build:ubuntu24.04` + `apt-get install libgtk-4-dev clang rustup` (242 Ubuntu packages;
GTK 4.14.5, clang 18, glibc 2.39) + `rustup default stable` (Rust 1.100.0 from static.rust-lang.org). Run with the
repository mounted at `/src` (no build volumes), as root in a disposable container:

```sh
B=/src/build/rust-spike/linux-core; OUT=/src/build/rust-spike/core-linux-$(uname -m)
cmake -S /src -B "$B" -G Ninja -DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF
cmake --build "$B" --target dringg_core
{ echo "CREATE $OUT/libDringgCore.a"; echo "ADDLIB $B/core/libdringg_core.a"
  for f in /src/third_party/install/linux-$(uname -m)/lib/lib*.a; do echo "ADDLIB $f"; done; echo SAVE; echo END; } | ar -M
cd /src/bindings/rust && CARGO_TARGET_DIR=/src/build/rust-spike/target-linux cargo test --offline
```

Core build 5 s, whole run 27 s; `libDringgCore.a` 7.5 MB. The NSH spike app was not built in the container: it
needs `nsh-platform-linux` and its GTK crates from crates.io (stopped for the owner, above).
