# ADR 0011 — Windows/Linux desktop UI: evaluation of Native Shell (NSH) against WinUI 3 + Qt 6
Status: **DECIDED BY THE OWNER, 2026-11-14 — adopt Rust + GPUI for the Windows and Linux apps, conditionally.**
Both trials (SPIKE-001 Native Shell, SPIKE-002 GPUI, see the addendum) recommended staying with WinUI 3 + Qt 6;
the owner chose GPUI ("GPUI, test gates on PC") knowing that. Native Shell is not pursued. The choice becomes
final only when the Windows gates pass on the owner's Windows PC: **GPUI-002** (it builds and runs, including
over Remote Desktop and without a hardware GPU) and **GPUI-003** (screen readers, high contrast, text scaling).
Until then the WIN-*/LNX-* backlog (WinUI 3, Qt 6) is on hold, not deleted; if a gate fails the decision returns
to the owner. Windows is the next platform; Linux follows.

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

---

## Addendum 2026-11-14 — Rust + GPUI evaluation (SPIKE-002)

Status: **PROPOSED** (2026-11-14, SPIKE-002). The owner decides. The NSH part above is unchanged.

The owner asked the same question for a second candidate: ONE Rust app for Windows + Linux on
[GPUI](https://www.gpui.rs) (the GPU-rendered UI framework of the Zed editor, `zed-industries/zed`, Apache-2.0) with
Longbridge's component library [gpui-component](https://github.com/longbridge/gpui-component) (now the repository
`longbridge/gpui-kit`, packaged as **GPUI Kit**: `gpui-kit` = `gpui-base` (unstyled behaviour) + `gpui-component`
(styled, "75+ components") + `gpui-kit-assets` (Lucide icons)). GPUI draws every pixel itself: Metal on macOS,
**DirectX 11 + DirectWrite on Windows**, **wgpu (Vulkan, with a GL fallback) + cosmic-text on Linux** (Wayland and X11).
The spike is `apps/gpui-spike` (README there). Same rule as above: **built/measured** vs **read**.

### How GPUI is distributed (facts, 2026-11-14)

| Fact | Evidence |
|---|---|
| Zed does **not** publish GPUI for third parties any more: crate `gpui` on crates.io is **0.2.2 of 2025-10-22**; GPUI lives in the Zed monorepo (`crates/gpui`, `gpui_platform`, `gpui_windows`, `gpui_linux`, `gpui_macos`, `gpui_wgpu`), 290 commits to `crates/gpui` in the last 6 months. Its README: "still pre-1.0. There will often be breaking changes between versions". Zed pins Rust 1.98.1 (`rust-toolchain.toml`). | crates.io API; `zed@f0fa51b` `crates/gpui/README.md`, `rust-toolchain.toml` |
| What apps actually use: **`gpui-pre`** (+ `-platform`, `-windows`, `-linux`, `-wgpu`, `-macos`, `-macros`, `-sum-tree` …), weekly crates.io **snapshots of Zed's crates republished by a Longbridge maintainer** (huacnlee); 0.3.12 of 2026-11-09 = `zed@d2a4fb6`. Alternatives: `gpui-fast` (Longbridge fork with a reworked layout engine, 0.1.15) and `gpui-ce` (community fork, 0.3.0). | crates.io metadata (`published_by`, `package.metadata.gpui-pre.zed-rev`) |
| GPUI Kit pins the snapshot **exactly** (`gpui-pre = "=0.3.12"`) because "any snapshot may change GPUI's API" and a caret requirement broke applications (#3156). Releases weekly: 0.7.0 (09-28) … 0.9.1 (11-09); 0.8.0 and 0.9.0 declare breaking changes (crate rename `gpui-wry`→`gpui-webview`; all theme structs `#[non_exhaustive]`). | `gpui-kit@v0.9.1` `Cargo.toml` comment; release notes |
| A standalone app outside the Zed workspace builds cleanly with stock cargo and the stable toolchain (1.100.0; GPUI Kit asks for ≥ 1.92). No toolchain file, no git dependency, no patch. | **Built** (below) |
| Licences: gpui / gpui-pre-* Apache-2.0; gpui-kit crates Apache-2.0 (docs prose additionally CC BY 4.0); icons Lucide (ISC, part Feather MIT). **No fonts are bundled** (system fonts; "Fonts opened from disk must travel with it, with their licenses"). The 853-package graph is MIT/Apache/BSD/ISC/Zlib/Unicode-3.0/CC0 plus MPL-2.0 (`dwrote` on Windows, `option-ext`) and one `Apache-2.0 OR GPL-2.0-only` (`self_cell`): all usable in a GPL-3.0-or-later distribution (MPL-2.0 file-level copyleft, keep notices). | `cargo metadata` over `apps/gpui-spike/Cargo.lock`; `gpui-kit-assets/LICENSE-LUCIDE` |
| Maintainers: GPUI = Zed Industries staff (last 6 months on `crates/gpui`: 6 people ≥ 7 commits; `gpui_windows`: mostly 1–2 people). GPUI Kit: two main authors (347 and 154 commits in 6 months, then ≤ 26). gpui-kit 20.6 k stars, 122 open issues; Zed 95 k stars. | `gh api …/commits` |
| Shipping GPUI apps: Zed (macOS, Linux, Windows — stable on Windows, winget, Inno Setup installer); Longbridge Pro (trading desktop app, "built with GPUI Component from day one"); many small crates.io apps. | Zed docs `windows.md`, `installation.md`; gpui-kit README |

### What was built and measured

| Item | Result |
|---|---|
| `apps/gpui-spike` (GPUI Kit **0.9.1** → gpui-component 0.9.1 + `gpui-pre` **0.3.12**) | One window: account status, gpui-component `Input` (destination), two gpui-component `Button`s (Call primary, Hang up danger, disabled from the model), call-state line, media line; System/Light/Dark appearance. `bindings/rust/dringg` as path dependency, unchanged. `model.rs` copied from the NSH spike. What the components gave: a styled, focusable button with disabled state, AccessKit Button role + name from its label, test-support registration; a complete single-line editor (caret, selection, clipboard, IME hooks, `aria_label`, value exposed to AccessKit) — the most expensive widget to write by hand. |
| Threading | Core event thread → `futures` unbounded channel → foreground task from `cx.spawn` (GPUI main thread) → `WeakEntity::update` → `cx.notify()`. Documented pattern (GPUI Kit `website/docs/task.md`; gpui `app/context.rs`). No conflict with the core's threads; nothing else crosses threads. |
| Live autopilot, macOS, under the shared lock (`SPIKE_AUTOPILOT=600`, click mode) | Registered 1002 → **clicks dispatched through GPUI's `Window::dispatch_event` at the laid-out centre of the real Call button** (hit testing → Button → `on_click` → handler) → Dialing → Connecting → media ACTIVE `opus/48000` (before CALL_STATE ACTIVE again; the copied model keeps it) → "Active, media flowing (opus/48000)" 53 ms after the click; after 1.6 s rx/tx = **81/81**, 0 lost → click Hang up → Ended 200 OK → `engine.shutdown()` Ok → exit 0. |
| Finding: **a click hits the last painted frame** | First live run: the autopilot clicked 1 ms after the Registered event and hit the still-*disabled* Call button (GPUI had not drawn since `notify`). Second run: no frame came at all, because the window was **hidden** (`Window::is_visible() == false`: display asleep/occluded on this unattended machine) — GPUI correctly stops producing frames for hidden windows (macOS display link stopped on occlusion), so hitboxes were stale. The autopilot now waits for a frame showing the enabled button and, if the window is hidden, draws one unpresented frame (`window.draw`) before dispatching. A real user cannot click a hidden window, so this is a test-driver issue, not a product bug — but any GPUI UI automation must account for it. |
| Headless UI tests (`tests/ui.rs`, `#[gpui_kit::test]` + `TestAppContext` + GPUI Kit `test-support`) | **4/4 pass on macOS and in the Linux container (no display)**: (1) clicking the disabled Call does nothing; Registered event through the real channel/`cx.spawn` path; **`window.click("call")` reaches the fake phone with "600"**; media-before-active sequence → "Active, media flowing (opus/48000)"; `window.click("hang-up")`; Ended; (2) click into the Input, 3× Backspace, type `sip:601@127.0.0.1`, AccessKit label/value/focus asserted, click Call → dialled the typed URI; (3) AccessKit `Role::Status` and button names; layout order; (4) run-time Dark → Light → System. Plus the 4 copied model tests. **Simulating a click on the Call button in a test is possible** and uses real hit testing; it is not an OS-level event and does not prove pixels or screen-reader output. |
| Measurements (macOS arm64, release, window **hidden** in every run, see above) | Core created 0.05–0.11 s, window opened 0.19–0.73 s, first render 0.20–0.78 s after process start. RSS 96–110 MB, physical footprint 34–39 MB (`top`), peak footprint 113 MB (`time -l`). **Idle**: 2 renders in 12 s (GPUI redraws only on change); 0.2–1.2 % of one core over 4–10 s windows, of which the core alone (`examples/core_idle.rs`) is ~0.3 %; idle wake-ups indistinguishable from the core-only baseline. Visible-window idle **not measured** (would have needed to bring a window to the front on the owner's screen). Binary 31.6 MB (24.6 MB stripped), core included. |
| Build (macOS) | `cargo generate-lockfile`: 852 packages (all targets); per-target graph: macOS 412, Windows x64 398, Windows arm64 395, Linux x64 527 crates. Download: 328 new `.crate` files, ≈ 111 MB, all crates.io, into `~/.cargo/registry`. Clean release build (deps + spike, release dir deleted first): **58 s wall** (467 s CPU) on this Mac; `build/gpui-spike/target` = 5.2 GB after debug + release + tests. |
| Linux (throwaway `ubuntu:24.04`-based container, aarch64) | Binding + spike compile with stock cargo (850 crates, 156 MB fetched into `build/gpui-spike/cargo-home-linux`; release build 1 min 41 s); `cargo test`: 8/8 pass headless (debug links with full debuginfo were OOM-killed in the Docker VM; passed with `CARGO_PROFILE_DEV_DEBUG=0 -j 2`). **The release binary was then RUN under Xvfb (X11, no compositor) with Mesa llvmpipe as the only Vulkan device** (= a machine without GPU): GPUI listed llvmpipe/Vulkan and llvmpipe/GL, selected llvmpipe (Vulkan), window visible, first render 0.31 s, 2 renders in 4 s, clean exit 0. **Live autopilot from the container** (Xvfb + llvmpipe, window *visible*, so no forced frame) against the host's Asterisk via `host.docker.internal`, under the lock: registered → GPUI-dispatched click on Call → media ACTIVE `opus/48000` → Active 105 ms after the click → tx 77 packets but **rx 0** (Asterisk's RTP does not come back through Docker Desktop's NAT to the container's private address: a test-network limitation, not UI; the autopilot correctly reported failure, exit 1) → click Hang up → Ended 200 OK → shutdown. Idle with a visible window on llvmpipe: 2 renders in 10 s, 1.5 % of one core (15 ticks/10 s), RSS 177 MB, 92 threads (llvmpipe workers). |

**Not built or not seen:** anything on Windows (cannot be built here; cross-compiling GPUI's Windows backend from
macOS/Linux is not supported: `gpui-pre-windows/build.rs` needs `fxc.exe`, gpui-kit #3902); anything visual on
macOS (no Screen Recording; window hidden anyway); Wayland; a screen reader on any OS; tray, notifications, credential
store, URL handlers, packaging, signing.

### Capability table (Windows / Linux) — same rows as NSH, plus GPUI-specific rows

RUN = exercised in this trial; READ = documented and present in source (`gpui-pre*` 0.3.12, `gpui-component`
0.9.1, Zed docs at `f0fa51b`); UNKNOWN = no evidence either way.

| Capability | Windows | Linux | Evidence | Gap / workaround for a softphone |
|---|---|---|---|---|
| **Accessibility (screen readers)** | READ: AccessKit → UI Automation (`accesskit_windows` 0.34) since GPUI PR #56065 (merged 2026-05-27). Nodes only for elements with id + role; gpui-component controls set roles/names/states/actions. **Zed itself ships with it switched off** (`Application::new_inaccessible` unless `ZED_EXPERIMENTAL_A11Y=1`, added after the a11y merge caused panics in nightly, PR #57954). Open: Windows focus reporting (PR #66631), cached views drop their a11y nodes (#66690); Zed's "Windows: screen reader accessibility missing completely" (#41138) still open. | READ: AccessKit → AT-SPI (`accesskit_unix` 0.22) on X11 and Wayland; open: X11 screen coordinates wrong (#66729). | `gpui-pre/src/_accessibility.rs`; GPUI Kit `docs/accessibility.md`; Zed `crates/zed/src/main.rs` `build_application`; RUN: headless AccessKit tree assertions only | **Partial and unproven.** The tree exists and can be tested headless (RUN), but no one — not Zed, not us — has shipped it to screen-reader users; GPUI Kit's own doc says a passing tree "cannot prove what a screen reader announces". Live announcements (incoming call, assertive) are not covered by a role alone. **No high-contrast mode support and no OS text-scale support in GPUI** (no code for either; only reduce-motion is honoured). Consequence: a WCAG/EN 301 549/Section 508 statement for the Windows app **cannot be made** until we have run NVDA, JAWS and Narrator ourselves and fixed what we find — possibly in GPUI. |
| Keyboard, focus | READ+RUN(headless): Tab stops via `FocusHandle::tab_stop`, Enter/Space activate focused Button, focus ring style per component | same | GPUI Kit `docs/focus.md`, `accessibility.md`; test (2) focus assertion | Focus visuals are the theme's; must be checked against `stroke-focus`/3:1. |
| Tray icon + menu | **None in GPUI/GPUI Kit** (gpui-kit #3843, open feature request). Crates: `tray-icon` 0.26 (MIT/Apache, Tauri; Win32 hidden window on the creating thread — GPUI's main thread runs a Win32 message loop) | `tray-icon` with `ksni` backend (StatusNotifierItem over D-Bus, no GTK) or `ksni` 0.3 (Unlicense); GNOME needs AppIndicator extension | gpui-kit #3843 reports a shipping app (Ropy) using `tray-icon 0.26.1`+ksni with gpui-kit 0.9.0 via a channel into the GPUI executor; `gpui-tray` 0.3 crate exists | UNKNOWN for us (not run). Menu is a second, native menu model mapped to GPUI actions by hand. |
| Second top-level window (Settings) | READ: multiple windows, shared entities (`docs/multi-window.md`) | same | GPUI Kit docs | OK. |
| Close-to-tray / start hidden | READ: `QuitMode::Explicit`, `on_window_should_close`, `WindowOptions::show` | same | `gpui-pre/src/app.rs` | OK. Note Windows vsync thread (below). |
| App menu / context menus | No native menu bar on Windows/Linux (`set_menus` only stores; Zed draws its own). gpui-component **`NativeMenu`** = Win32 `TrackPopupMenuEx` context menus; GPUI-drawn `PopupMenu`/`ContextMenu` | GPUI-drawn menus (NativeMenu falls back) | `gpui-pre-windows/src/platform.rs:943`; `gpui-component/src/native_menu/` | Acceptable; drawn menus are not Fluent/GNOME menus. |
| Text input, IME, clipboard, DnD | RUN(headless): typing, Backspace, focus. READ: IME via IMM32 messages (`WM_IME_COMPOSITION`); open Zed issues on candidate-window placement (#64850) and TSF rectangles (#59636); clipboard, file drop | READ: Wayland `text-input-v3`, X11 XIM (`zed-xim`) → IBus/Fcitx through those protocols; 5 open Linux IME issues | `gpui-pre-windows/src/events.rs`; `gpui-pre-linux/src/linux/x11/xim_handler.rs` | Good enough for a dial field; CJK IME untested by us. |
| Theming: OS light/dark live; System/Light/Dark | RUN: Light/Dark/System switch at run time (test 4); System = `observe_window_appearance` + `Theme::sync_system_appearance` (the app wires it; gpui-component starts Light) | same (XDG portal appearance) | `gpui-component/src/theme/mod.rs` | Matches the 2026-11-14 amendment; set before first window. |
| High DPI / per-monitor | READ: Per-Monitor-V2 manifest (`windows-manifest` feature), `WM_DPICHANGED`; open: blurry text at odd client heights (#65664), 7 open multi-monitor issues | READ: RandR / `Xft.dpi` / `GPUI_X11_SCALE_FACTOR`; Wayland fractional scale | Zed `docs/src/linux.md`; issues | Better tested than NSH (shipped Zed on Windows for a year), not verified by us. |
| Look vs Fluent / GNOME | Custom-drawn; gpui-component themes are shadcn-style ("controls inspired by macOS and Windows"), 21 bundled colour themes; **Mica/MicaAlt backdrop** available; client-side title bar component (`TitleBar`) or system frame | Custom-drawn; client- or server-side decorations | `gpui-pre/src/platform.rs` `WindowBackgroundAppearance`; gpui-kit `themes/` | Our tokens map onto `Theme`/`SemanticThemeTokens` (colours, radii, spacing, typography exist as tokens). But it violates `ui-design-system.md` principle 1 "Native first" exactly like NSH: it will look like *our* app, never like WinUI or libadwaita. |
| Credential store | **Built into GPUI**: `cx.write_credentials/read_credentials` → Windows Credential Manager (`CredWriteW`) | Secret Service via `oo7` | `gpui-pre-windows/src/platform.rs:1037`; `gpui-pre-linux/src/linux/platform.rs:1082` | Usable for the SIP password; `keyring` 4.2 is the alternative. Not run. |
| Notifications with Answer/Decline | READ: `SystemNotification { tag, title, body, actions }` → WinRT toast with buttons; activation reaches the app **only while the process runs** (in-process `Activated` handler, no COM activator → no launch-on-click after exit, no `scenario="incomingCall"`, audio forced silent); unpackaged apps get an AUMID under HKCU | READ: freedesktop notifications with actions (`notify-rust`); no replace-by-tag on Linux | `gpui-pre-windows/src/system_notifications.rs`; `gpui-pre-linux/src/linux/system_notifications.rs`; GPUI Kit `docs/system-notification.md` | Better than NSH (buttons exist). For a ringing call while the app runs: OK. Incoming-call toast scenario/ringtone and activation after close: own WinRT code (`windows` / `tauri-winrt-notification`). |
| Autostart | None in GPUI | None | — | Own code (HKCU Run / XDG autostart) or `auto-launch` 0.6 (MIT). |
| URL handlers `sip:`, `tel:` | `register_url_scheme` **unimplemented** on Windows; `on_open_urls` exists | unimplemented; `.desktop` handler is ours | `gpui-pre-windows/src/platform.rs:1130`, linux `:1156` | Own registry / `.desktop` code + single-instance forwarding. |
| Single instance | None (Zed implements its own) | None | — | Own named mutex + pipe / D-Bus. |
| Global hotkeys | None | None | — | Own code, as with Qt/WinUI. |
| Platform-specific Rust | Yes, `#[cfg]` + `windows` crate (already in the graph, 0.58 and 0.62) | yes | — | Same amount of platform code as NSH. |
| Packaging | **Nothing provided**: GPUI Kit `docs/packaging.md` describes ZIP + Inno Setup `.exe`; Zed itself ships an **Inno Setup** per-user installer (`MinVersion=10.0.16299`, x64 only in the `.iss`), signed with **Azure Trusted Signing**, plus a sparse AppX only for the Explorer context menu. No MSIX. | Docs: tarball, `.deb`. Zed: tarball + install script (Flatpak by the community) | `script/bundle-windows.ps1`, `crates/zed/resources/windows/zed.iss` | MSIX (PI-3), AppImage/Flatpak (PI-4), signing: ours, as for NSH. `cargo-packager` 0.11 (MIT/Apache) can make NSIS/WiX/deb/AppImage. |
| Threading | RUN (macOS + Linux): channel + `cx.spawn` | same | above | OK. |
| Toolchain (Windows) | MSVC Build Tools + Windows SDK (incl. **`fxc.exe`**, found by `gpui-pre-windows/build.rs` or `GPUI_FXC_PATH`), CMake; stable Rust msvc | Ubuntu 24.04: `libxkbcommon-x11-dev libwayland-dev libx11-xcb-dev libvulkan-dev libfontconfig-dev libzstd-dev` (+ the core's `libssl libopus libasound2 uuid sqlite3`) | GPUI Kit `docs/installation.md`; RUN in container | Build on Windows only. |
| **GPU requirement** (GPUI-specific) | Zed: "A GPU that supports DirectX 11", **"not the Microsoft Basic Display Adapter"**; feature level 11_1/11_0/10_1. GPUI enumerates *all* DXGI adapters (the WARP "Basic Render Driver" is one), so a WARP fallback may work in VMs/RDP, but it is officially unsupported and UNKNOWN to us. 2 open Zed Windows issues mention RDP. | Zed: Vulkan 1.3 driver. GPUI's wgpu tries Vulkan then **GL**, discrete > integrated > virtual > CPU; **software adapters are accepted at start (RUN: llvmpipe under Xvfb works)** and rejected only after a device loss. | Zed `installation.md`, `windows.md`; `gpui-pre-windows/src/directx_devices.rs`; `gpui-pre-wgpu/src/wgpu_context.rs` | Thin clients / Citrix / RDP on Windows are the risk: must be tested (GPUI-002). |
| **Idle cost** (GPUI-specific) | READ: a `VSyncProvider` thread wakes on every `DwmFlush` (each vsync) **while any window exists**, even hidden; it only requests frames for visible, non-minimised windows | READ: frame callbacks only while visible | `gpui-pre-windows/src/platform.rs` `begin_vsync_thread` | For "minimised to tray all day", close the window (GPUI detaches the GPU when no window is open) rather than hide it. Measure on Windows (GPUI-002). |
| **Headless UI tests** (GPUI-specific) | RUN: `TestAppContext` + GPUI Kit `test-support`: click by id, type, press keys, AccessKit snapshot, layout; runs without display on macOS and Linux; offscreen pixel renderer exists | same | `tests/ui.rs` | The strongest point of GPUI for this team: the whole Windows/Linux UI logic is testable from this Mac and in Linux CI. |

### Comparison (three options)

| Criterion | WinUI 3 (C#) + Qt 6 (C++) — planned | Native Shell (NSH) | Rust + GPUI (+ gpui-component) |
|---|---|---|---|
| Native look | Fluent controls (Win), Qt widgets/QML close to platform (Linux) | Own design on Win32/D2D and GTK 4 | Own design, custom-drawn everywhere; Mica possible |
| Accessibility | UIA built into WinUI (Narrator/NVDA/JAWS field-proven); Qt → AT-SPI mature | Providers exist (UIA, GTK), untested | AccessKit, ~6 months old, **disabled in Zed**, no high contrast/text scale; untested with AT |
| Softphone integrations (tray, actionable notif., credentials, URL) | All first-class APIs (Windows App SDK `AppNotification` with COM activation, `PasswordVault`, `NotifyIcon` via interop; Qt `QSystemTrayIcon`, D-Bus) | Tray yes; notifications without actions; no credentials; `tel:` refused | No tray; actions while running only; credentials built in; URL registration ours |
| Packaging/signing | MSIX native to WinUI; Qt: deb/AppImage/Flatpak tooling | Inno + tarball, no MSIX | Nothing; Zed uses Inno + Azure Trusted Signing |
| Stability / API churn | Stable, versioned SDKs | Breaking every minor (weekly), Rust API outside promise | Upstream "pre-1.0, often breaking"; third-party supply = weekly exact-pinned snapshots republished by Longbridge; GPUI Kit breaking in 2 of the last 5 releases |
| Maturity on Windows | High | Weeks old, #1747 regression | Medium: Zed on Windows shipped for ~1 year (108 open Windows issues); GPUI Kit tests on `windows-latest` in CI |
| Maturity on Linux | High (Qt 6) | Weeks old, GTK ≥ 4.14 only | Medium: Zed on Linux since 2024; Vulkan/GL; glibc ≥ 2.31 (x64) — wider distro reach than NSH (GTK 4.14) |
| Hardware (GPU) | None special (WinUI uses D3D but runs on WARP/RDP routinely) | None special (GDI/D2D, GTK) | **DX11 GPU officially required** on Windows; Vulkan 1.3 or GL on Linux (llvmpipe works) |
| One vs two codebases | Two UIs, two bindings (C#, C++/Qt) | One | One |
| Reuse of `bindings/rust` | No | Yes | **Yes (RUN)** |
| Contributor familiarity | C#/XAML and C++/Qt: large pools | Rust + new framework | Rust + GPUI (entity/context model, sparse docs outside GPUI Kit) |
| Licence fit (GPL-3.0-or-later) | Windows App SDK MIT; Qt LGPL-3/GPL-3 OK | Apache-2.0 OK | Apache-2.0 + permissive/MPL graph OK |
| Develop/test from this Mac | WinUI: no; Qt: partly | Partly | **Headless UI tests of the real view on macOS and Linux (RUN)**; Windows build still needs Windows |
| Idle resource use | Event-driven | Not measured | Redraw-only-on-change (RUN); vsync thread on Windows while a window exists (READ) |

### Risks

| Risk | Rating | Note |
|---|---|---|
| Accessibility | **High** | The single most important gap for business procurement. The API exists; production use does not — not even in Zed. High contrast and text scaling absent. Fixing it may mean patching GPUI. |
| Supply chain / governance | High | Zed does not publish GPUI; we would depend on a second vendor's weekly republication (`gpui-pre`) of a first vendor's internal library, pinned exactly, ~400–530 crates per target. If Longbridge stops, we either vendor Zed's crates by git rev ourselves or move to a fork (`gpui-ce`). |
| API churn | High | Every snapshot may break; GPUI Kit breaks every few releases. Needs an upgrade playbook (as SHELL-016). |
| GPU / remote desktops | Medium–High (Windows) | Officially needs a real DX11 driver; WARP/RDP/Citrix behaviour unknown. Linux software rendering works (RUN). |
| Windows-specific integrations | Medium | Tray, toast COM activation, URL handlers, single instance, autostart, MSIX: our Rust code. |
| Look and feel | Medium | Not Fluent, not libadwaita; contradicts design-system principle 1 (as NSH). |
| Contributors | Medium | Rust + GPUI is a small pool; one codebase offsets part of it. |
| Windows quality | Medium, unverified | Zed is real-world proof for DirectX/IME/DPI basics, but we ran nothing on Windows. |

### Migration outline (if adopted)

| ID | Task |
|---|---|
| GPUI-001 | Owner approves the crates.io supply chain (`gpui-kit`/`gpui-pre` exact pins), `cargo deny`/`cargo vet`, vendored lockfile; decide `gpui-pre` vs Zed git rev vs `gpui-ce`. |
| GPUI-002 | Windows feasibility gate: core with MSVC + `dringg` + spike on Windows 11 x64 and ARM64; live autopilot; idle CPU/GPU with a visible and a hidden window; run under RDP, Hyper-V without GPU (WARP) and one VDI. |
| GPUI-003 | **Accessibility gate**: spike + a call card with NVDA, JAWS, Narrator (Windows) and Orca (GNOME): names, roles, focus order, incoming-call assertive announcement, high contrast, 200 % text; written findings; upstream fixes or STOP. |
| GPUI-004 | Linux gate: Ubuntu 22.04/24.04, Debian 12, RHEL 9 on GNOME (Wayland, X11) and KDE, with and without GPU; IBus/Fcitx; Orca. |
| GPUI-005 | Port `bindings/rust` to the full ABI (as SHELL-005). |
| GPUI-006 | App skeleton: main window (Dial, Calls), Settings window, theme System/Light/Dark before first window. |
| GPUI-007 | Map `ui-design-system.md` tokens onto a GPUI Kit `Theme` (light/dark), focus ring, control sizes; review against Fluent/GNOME expectations. |
| GPUI-008 | Credentials via `cx.write_credentials` (Credential Manager / Secret Service) behind a trait; tests per OS. |
| GPUI-009 | Incoming call: GPUI `SystemNotification` with Answer/Decline while running; own WinRT toast with `incomingCall` scenario + COM activation; freedesktop actions on Linux. |
| GPUI-010 | Tray (`tray-icon`/`ksni`) with status + menu, close-to-tray (close the window, not hide, see vsync), launch at login. |
| GPUI-011 | `sip:`/`sips:`/`tel:` registration (HKCU Classes, `.desktop`), single instance with argument forwarding, confirm-before-dial. |
| GPUI-012 | Network change + Windows DNS servers (as SHELL-012); audio device UI (as SHELL-013). |
| GPUI-013 | Headless UI test suite (`TestAppContext` + `test-support`) in CI on Linux; Windows runner for build, binding and live tests. |
| GPUI-014 | Packaging: Inno Setup or MSIX + Authenticode/Trusted Signing; AppImage/Flatpak/deb; decide PI-3/PI-4. |
| GPUI-015 | Upgrade playbook: one owner, snapshot-by-snapshot bumps, release-note review, full UI test + AT smoke before each bump. |
| GPUI-016 | Docs: overview/components/native-interop/platform-integrations; supersede WIN-*/LNX-* only after GPUI-002/003/004 pass. |

### Recommendation for the Windows app: **STAY WITH WinUI 3** (+ Qt 6 for Linux)

GPUI is clearly the more serious of the two Rust candidates: it is the engine of a shipping cross-platform editor,
it built cleanly from crates.io, it took the existing binding and the core's threading without friction, its
software-rendering path works on Linux, and its headless UI tests (real clicks, typing, AccessKit assertions, no
display) are better than what WinUI or Qt give us on this Mac. It does not win the Windows decision, because:

1. **Accessibility is partial, young and switched off by its own flagship.** AccessKit support landed in GPUI in
   May 2026; Zed ships with it disabled (`new_inaccessible` unless `ZED_EXPERIMENTAL_A11Y=1`), Zed's "screen reader
   accessibility missing completely" issue is still open, and GPUI has no high-contrast or text-scaling support at
   all. A business softphone must pass Narrator/NVDA/JAWS and high-contrast checks for procurement; with GPUI
   today we could not claim that, and closing the gap may mean fixing the framework ourselves. WinUI 3 gives it by
   default.
2. **There is no supported GPUI for third parties.** Zed's own crate is a year old; apps build on weekly,
   exactly-pinned snapshots republished by another company, and the component layer breaks every few releases. That
   is a dependency on two vendors' internal cadence for the product's entire UI.
3. **The Windows-specific softphone parts and the runtime environment are still ours or unknown.** Tray, toast
   activation after exit, URL handlers, single instance, autostart and MSIX are not in GPUI; and Zed's documented
   requirement of a real DirectX 11 driver ("not the Microsoft Basic Display Adapter") is a risk for RDP/VDI thin
   clients that WinUI does not carry. None of this was run on Windows.

Cost of this recommendation, stated plainly: two UI codebases and two bindings, and losing the excellent headless
test story. If the owner prefers one Rust codebase anyway, the alternative is **ADOPT WITH CONDITIONS** with these
hard gates before any WIN/LNX work is cancelled: GPUI-001 approved; **GPUI-003 passes** (screen readers, high
contrast, text scaling on Windows); GPUI-002 passes including RDP and a GPU-less VM; and the team accepts GPUI-015
as a standing cost. Between the two Rust options, GPUI is preferable to NSH on maturity, testing and Linux
coverage; NSH is preferable only on "renders through native toolkits". Re-evaluate when Zed enables accessibility
by default or publishes GPUI itself; `bindings/rust` and `apps/gpui-spike` are cheap to keep.

### Appendix — what was downloaded and pinned (SPIKE-002)

- crates.io only, no git sources: `gpui-kit =0.9.1` (→ `gpui-component`, `gpui-base`, `gpui-kit-assets` 0.9.1,
  `gpui-pre* =0.3.12` = `zed@d2a4fb6ded7c470be25d1541281da3882495b65b`); lock 852 packages. macOS host: 328 new
  `.crate` files ≈ 111 MB into `~/.cargo/registry`. Linux container: 850 crates, 156 MB into
  `build/gpui-spike/cargo-home-linux`. Toolchain: existing stable 1.100.0 (no new toolchain installed).
- Throwaway image `spike002-gpui-linux:throwaway` = `FROM dringg-linux-build:ubuntu24.04` + 74 Ubuntu packages
  (`libxkbcommon-dev libxkbcommon-x11-dev libwayland-dev libx11-xcb-dev libxcb1-dev libvulkan-dev libfontconfig-dev
  libfreetype-dev libzstd-dev libglib2.0-dev libssl-dev libasound2-dev pkg-config clang rustup`) + `rustup default
  stable` (1.100.0, static.rust-lang.org); run containers additionally installed `xvfb mesa-vulkan-drivers libvulkan1
  libegl1 libgl1 libegl-mesa0 libwayland-client0 fontconfig fonts-dejavu-core` (47 packages, inside the container
  only). Image and containers removed afterwards.
- Runtime libraries the Linux binary needs: linked `libxcb libxkbcommon libxkbcommon-x11 libfreetype libfontconfig`
  (+ the core's `libssl3 libopus libasound2 libuuid libsqlite3 libstdc++`); loaded at run time: `libvulkan.so.1` + a
  Vulkan or GL/EGL driver (Mesa), `libwayland-client` on Wayland. Satisfied by Ubuntu 22.04/24.04, Debian 12/13,
  Fedora 40+, RHEL/Rocky 9 (Vulkan via Mesa; glibc ≥ 2.31 for Zed's x64 builds) — **by package availability, not run**
  except Ubuntu 24.04.
