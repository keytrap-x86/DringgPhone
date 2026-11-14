# First Windows session — checklist (GPUI-002 / GPUI-003 gates + GPUI-006d OS integrations)

Nothing of the desktop app has ever been built or run on Windows. The Windows code of `dringg-app-platform` was only
TYPE-CHECKED (`cargo check`/`clippy --target x86_64-pc-windows-msvc`) from macOS. The UI crate (GPUI) could NOT be
type-checked for Windows from macOS (GPUI's build script needs `llvm-rc`/the Windows SDK), so its two `cfg(windows)`
lines in `src/os/mod.rs` (`set_app_identity`, choosing the GPUI notifier) are compiled for the first time here.

Work top to bottom. For every step: copy the command output (or a short note) into the report; "expected" is what the
code should do — anything else is a finding, not a failure of the checklist. Use a dev identity everywhere
(`DRINGG_APP_ID=org.dringg.phone.desktop.dev`) so the production names stay untouched.

## 0. Machine facts (report them)

```powershell
winver; [Environment]::OSVersion; $env:PROCESSOR_ARCHITECTURE
Get-CimInstance Win32_VideoController | Select Name, DriverVersion
```

## 1. Toolchain

1. Visual Studio 2022 Build Tools: "Desktop development with C++" (MSVC v143, **Windows 11 SDK** — includes `fxc.exe`
   and `rc.exe`), plus CMake and Ninja (VS installer component or `winget install Kitware.CMake Ninja-build.Ninja`).
2. Rust: `winget install Rustlang.Rustup`, then `rustup default stable-x86_64-pc-windows-msvc`. Report `rustc --version`.
3. Open an **x64 Native Tools Command Prompt for VS 2022** (so `cl.exe`, `fxc.exe`, `rc.exe` are on `PATH`) for all
   following steps. If GPUI's build cannot find fxc: `set GPUI_FXC_PATH=<SDK>\bin\<version>\x64\fxc.exe`.

## 2. Core library with MSVC

Follow `bindings/rust/README.md` → "UNVERIFIED on Windows" (static `DringgCore.lib` with dringg_core + PJSIP + codecs,
SQLite/OpenSSL/opus, `/MD` vs `/MT`, the Win32 system libraries). Report every step that differed. Then:

```bat
set DRINGG_CORE_LIB_DIR=<folder with DringgCore.lib>
cd bindings\rust && cargo test        & rem binding + layout probe (needs cl.exe)
```

Expected: binding tests pass. Missing libraries: add with `DRINGG_CORE_EXTRA_LIBS`, report which.

## 3. Build and test the app

```bat
cd apps\desktop
cargo build --locked                         & rem report time and errors verbatim
cargo test --locked --workspace -j 1         & rem expected: all pass (core, engine, platform, UI headless)
cargo clippy --locked --workspace --all-targets -- -D warnings
cargo build --locked --release
```

Report: the test summary lines; `dringg-desktop.exe` size. The two-process single-instance test
(`tests/instance_processes.rs`) is Unix-only; Windows single instance is checked by hand in step 6.

## 4. Gate GPUI-002 — it runs

Use a throwaway data folder: `set DRINGG_APP_ID=org.dringg.phone.desktop.dev` and `set DRINGG_DATA_DIR=%TEMP%\dringg-dev`.

1. `target\release\dringg-desktop.exe --null-audio --no-os-integration --exit-after 10 --trace` — expected: the window
   "Dringg Phone" opens, renders, exits 0 after 10 s. Report the log lines and whether the window looked right.
2. Idle cost: start without `--exit-after`, leave it 2 minutes; report CPU % (Task Manager) with the window visible,
   minimised, and — after step 7 — closed to the tray.
3. Live autopilot (shared test server reachable from the PC, as `README.md` "Live checks"):
   `dringg-desktop.exe --autopilot 600 --trace` — expected exit 0. Note: TLS with system trust fails on Windows (core
   gap) → the app runs without TLS and says so; the autopilot uses UDP.
4. **Remote Desktop**: repeat 4.1 inside an RDP session. Report: window shown? rendering correct? errors?
5. **No hardware GPU**: repeat 4.1 in a Hyper-V VM without GPU partitioning (WARP) — or with the display adapter
   disabled. Report the same.

## 5. Gate GPUI-003 — accessibility

With the main window, the settings window and an incoming call (autopilot or a second phone):

1. **Narrator** (Ctrl+Win+Enter) and **NVDA** (latest): Tab through Dial, Calls, History, Settings ▸ General/Accounts/
   Audio. Report per control: announced name, role, state (selected tab, checked switch). Does the incoming-call banner
   get announced (role Alert)?
2. **High contrast** (Settings ▸ Accessibility ▸ Contrast themes ▸ Aquatic): report what is unreadable. (GPUI has no
   high-contrast support: expected to NOT follow the theme.)
3. **Text size** 150 % and 200 % (Settings ▸ Accessibility ▸ Text size) and display scaling 125/150 %: report clipping.

## 6. Single instance + call links (GPUI-011)

Without `--no-os-integration` from here on.

1. Start `dringg-desktop.exe --null-audio`. In a second prompt: `dringg-desktop.exe --null-audio "tel:+1 555 0100"`.
   Expected: the second process prints "another instance is running: launch forwarded to it; exiting" and exits 0 at
   once; the FIRST window comes to the front, shows the Dial tab with `+15550100` in the field, focus in the field,
   **nothing dialled**. Report whether the window really came to the foreground (AllowSetForegroundWindow path).
2. Hostile link: `dringg-desktop.exe "sip:alice@example.com%0D%0AVia:x"` — expected: window to front, field unchanged.
3. Settings ▸ General ▸ Call links: status "Dringg Phone does not open call links yet." → press **Make Dringg Phone the
   handler for call links**. Expected registry (report `reg query` output):
   ```bat
   reg query HKCU\Software\Classes\DringgPhoneDesktop.dev.CallLink /s
   reg query HKCU\Software\Classes\tel /s
   reg query HKCU\Software\DringgPhoneDesktop.dev\Capabilities /s
   reg query HKCU\Software\RegisteredApplications
   ```
   Command values: `"<path>\dringg-desktop.exe" "%1"`. Then: status text, and whether "Open Default apps…" appears; if
   so, pick Dringg Phone for SIP/TEL there. Press Win+R → `tel:600` and `sip:600@example.com` → expected: pre-filled,
   not dialled. Also click a `tel:` link in Edge.
4. Undo afterwards (the app has no "remove"): `reg delete HKCU\Software\Classes\DringgPhoneDesktop.dev.CallLink /f`,
   the same for `sip`, `sips`, `tel` (only if they point to our exe), `HKCU\Software\DringgPhoneDesktop.dev`, and the
   `RegisteredApplications` value.

## 7. Tray + close to tray (GPUI-010)

1. After start: a status dot in the notification area (grey ring = no accounts). Hover: tooltip "Dringg Phone: no
   accounts". Left click: window to front. Right click: menu Accounts…, Show Dringg Phone, Settings…, Quit Dringg Phone.
2. Close the window (X). Expected: the app keeps running (tray stays; Task Manager shows the process); the window is
   CLOSED, not hidden. Left click on the icon reopens it. Report idle CPU while closed (vs 4.2).
3. Settings ▸ General: switch "Keep running in the tray…" off → closing quits. "Show tray icon" off → icon disappears.
4. With an account and a live call: icon becomes the blue in-call glyph; menu shows "Hang Up: <name>" → hangs up.
   Quit from the tray during a call → the main window asks "Quit Dringg Phone? 1 call will be ended." (Cancel / End
   calls and quit).

## 8. Start at login

Settings ▸ General ▸ "Start Dringg Phone when you sign in" on. Expected:
`reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v "Dringg Phone (org.dringg.phone.desktop.dev)"` →
`"<path>\dringg-desktop.exe" "--start-in-tray"`. Task Manager ▸ Startup apps lists it; disable it there → the switch shows
off with "Turned off in Task Manager ▸ Startup apps…". Sign out/in: the app starts with the tray icon only, no window.
Note: `DRINGG_APP_ID`/`DRINGG_DATA_DIR` are NOT in the Run value, so the autostarted process uses the release build's
identity — for this test use the release build and remove the value afterwards (switch off).

## 9. Notifications (GPUI-009, GPUI's toast path)

1. Register an account; call it from another phone while the window is in the background or closed to the tray.
   Expected: a toast "<caller>" / "Incoming call on <account>" with **Answer** and **Decline**; silent (GPUI forces
   `silent="true"`, no incoming-call scenario). Answer → the call is answered; the toast disappears when the call stops
   ringing (answered elsewhere, cancelled). With the main window focused: no toast (the banner shows the call).
2. Let a call ring out: "Missed call" toast.
3. Report: `reg query HKCU\Software\Classes\AppUserModelId\org.dringg.phone.desktop.dev` (GPUI writes it at the first
   toast, DisplayName "Dringg Phone"). Do toasts appear at all for this unpackaged exe? If not, the packaging must
   provide a Start-menu shortcut carrying the AppUserModelID `org.dringg.phone.desktop` (or MSIX package identity) —
   report.
4. Quit the app, then click an old toast: expected NOTHING happens (no COM activator; activation only while running).
5. Focus Assist / notifications off for the app: Settings ▸ General still says "On" (GPUI cannot read the toast
   setting) — expected limitation, report.

## 10. Network change, wake, DNS (GPUI-012)

1. Start with `--trace`. Settings ▸ General has no DNS row; check the engine start log for the DNS servers used
   (`ipconfig /all` for comparison). Expected: up to 4 servers of the active adapters (no `fec0::` defaults).
   A SIP domain that needs SRV records should now register.
2. Toggle Wi-Fi off/on, plug/unplug Ethernet, connect a VPN. Expected: within ~2 s the account re-registers (registration
   pill goes Registering → Registered); offline shows "No network". Report timings.
3. Change DNS servers (e.g. VPN): expected stderr line "the system's DNS servers changed since start; the engine keeps
   the previous ones until the app restarts" (known core gap).
4. Sleep the machine 1 min, wake: expected one re-registration shortly after resume.

## 11. Audio

1. Settings ▸ Audio open: plug/unplug a USB headset. Expected: the lists update within ~3 s (polling while the pane is
   open or a call is live). Same during a call.
2. Windows Settings ▸ Privacy ▸ Microphone: turn "Let desktop apps access your microphone" off. Reopen Settings ▸ Audio:
   expected notice "Microphone access is off in Windows settings. …" and a button that opens the privacy page.

## Report back

One section per step number: commands, output excerpts, screenshots where visual, and a list of findings with the
file/line if obvious. Also: total time spent, and anything in this checklist that was wrong.
