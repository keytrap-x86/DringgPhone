# Dringg Phone · Tauri v2

A compact Svelte 5 desktop frontend over the repository's real SIP engine. The existing native applications are retained. This app has an isolated development identity and does not automatically modify or import their data. General Settings provides explicit copy import from the native macOS app into an empty Tauri profile; it preserves the source and restarts after validated migration. Legacy JSON-only profiles must first be upgraded by opening the native app. Current behavior and remaining verification are recorded in [the parity matrix](../../docs/FEATURE_PARITY.md) and [test report](../../docs/TEST_REPORT.md).

The default window is 320×560 logical pixels (minimum 320×480). Forms scroll while their actions stay visible. The footer offers Available, Busy, Away and Do Not Disturb separately from connection status. DND rejects new incoming calls locally; sharing availability and receiving contact presence require support from the SIP provider.

## Prerequisites

Node 22.12+ and pnpm, Rust stable, and the [Tauri host requirements](https://v2.tauri.app/start/prerequisites/). macOS needs Xcode; Windows needs MSVC Build Tools + WebView2; Linux needs WebKitGTK, GTK3, AppIndicator and Secret Service development/runtime packages. Build the existing combined SIP archive first: `pnpm build:core:apps` on macOS or `pnpm build:core:windows` on Windows. A missing library fails explicitly; no fake engine is substituted.

From the repository root:

```sh
pnpm --dir apps/tauri install --frozen-lockfile
pnpm dev:tauri
pnpm check:tauri
pnpm test:tauri
pnpm test:tauri:native
pnpm test:tauri:e2e
pnpm build:tauri --bundles app
```

The root task runner prepares Homebrew's keg-only Rust toolchain/Xcode on macOS and the MSVC environment on Windows. Native Cargo output is under `build/tauri`; the Rust binding finds the archive under `build/desktop/core-<os>-<arch>` (Windows x64 uses `core-windows-x64`). Set `DRINGG_CORE_LIB_DIR` to select an already-built combined archive explicitly.

`pnpm --dir apps/tauri dev` opens the browser UI only. It clearly reports the missing desktop runtime and cannot place real calls. Browser tests inject fixtures only inside the test runner. The component showcase appears in development builds.

For headless engine verification use `DRINGG_NULL_AUDIO=1`. This disables physical sound devices; it does not verify microphone, speaker or ringtone behavior. The desktop app normally uses real devices and native microphone authorization.

## Data and security

The development bundle is `org.dringg.phone.tauri.dev`; passwords use the native credential store, nonsecret accounts/history use core SQLite, and preferences/contacts use private atomic files. This identity is deliberately separate from the existing Swift and GPUI apps. Automatic hosted presence uses native HTTPS; SIP and gateway secrets stay in the operating system credential store.

Unsigned local builds are available. Distribution signing/notarization and real hardware/platform checks remain separate. See the repository QA report for actual executed evidence.

Browser tests use installed Chrome on macOS when available, otherwise Playwright’s managed Chromium. Run `pnpm --dir apps/tauri exec playwright install chromium` if needed, or set `PLAYWRIGHT_CHROME_PATH` to a browser executable.

## Single-file Windows x64 release

The portable release is `build/releases/windows-x64/DringgPhone-0.1.0.exe`. The current call-window and transfer source was rebuilt for Windows x64 on 2026-11-17. It embeds the SIP engine, OpenSSL, Opus, SQLite and C/C++ runtimes; its verified import table contains only Windows system DLLs. Installed WebView2 is required. An unsigned installer is also staged as `build/releases/windows-x64/DringgPhone-Tauri-0.1.0-x64-setup.exe`; it obtains WebView2's bootstrapper if needed. Windows execution has not been tested on this host.

The macOS cross-build uses LLVM/LLD, NSIS, Rust's `x86_64-pc-windows-msvc` target and `cargo-xwin==0.23.1` installed in `build/windows-tools/venv`. Native sources are the checksum-pinned archives in `.deps`; SDK/CRT files are cached under `build/windows-tools/xwin`. These are build inputs and are not shipped alongside the executable.

From the repository root, after provisioning those tools and archives:

```sh
export PATH="$PWD/build/windows-tools/venv/bin:/opt/homebrew/opt/llvm/bin:/opt/homebrew/opt/lld/bin:/opt/homebrew/opt/rustup/bin:$PATH"
export XWIN_CACHE_DIR="$PWD/build/windows-tools/xwin"
export XWIN_ARCH=x86_64
cargo-xwin cache xwin
cargo-xwin env --target x86_64-pc-windows-msvc > build/windows-tools/xwin-env.txt
export DRINGG_WINDOWS_CRT=static
python3 scripts/build-openssl-windows-cross.py
python3 scripts/build-media-windows-cross.py
python3 scripts/build-core-windows-cross.py
export DRINGG_CORE_LIB_DIR="$PWD/build/windows-cross/native-static"
export RUSTFLAGS="-C target-feature=+crt-static"
pnpm --dir apps/tauri tauri build --runner cargo-xwin --target x86_64-pc-windows-msvc --config src-tauri/tauri.windows.conf.json --no-bundle
python3 scripts/verify-windows-standalone.py
pnpm --dir apps/tauri tauri bundle --target x86_64-pc-windows-msvc --config src-tauri/tauri.windows.conf.json --ci --no-sign --no-binary-patching
```

The verifier rejects Visual C++ runtime, UCRT and other non-system DLL imports, checks x64/GUI headers, then stages the single EXE and its checksum/verification report. Use the static native prefix for this release; all three cross-build helpers default to static CRT. The Tauri build script preserves fully static UCRT linking instead of Tauri's usual hybrid runtime override.

The current portable EXE is 26,468,864 bytes; the installer is 8,229,873 bytes. Installer extraction verified a byte-identical application payload and no application DLLs. `verification.json`, `tauri-installer-verification.json` and `SHA256SUMS.txt` record the checks beside the staged artifacts. See `../../docs/TEST_REPORT.md` for exact commands, hashes and the separate Windows runtime gates. The NSIS launcher itself is 32-bit and carries the x64 application; it does not change the application's target architecture.

## Automatic connected devices

Saved SIP accounts automatically enroll this device with a native P256 identity and join only accounts with the
same credential proof. Connected devices shows the authoritative master. An online registered computer takes
priority; expired/disconnected observations show an unknown master. There is no code entry or phone association step.

The shared `dringg-app-realtime` worker also powers GPUI. Direct accounts keep native provider routing. When a matching
account already uses hosted calling, the desktop obtains its own generated TLS/SRTP route automatically and preserves
the original provider settings/password. It reserves the profile durably, stores credentials in the OS credential
store, and changes native routing only through an atomic idle-account command on the serial intent queue. Fresh
master status suppresses competing incoming branches with SIP486. Existing calls continue. Credential edits invalidate
old observations and routes; paused hosted routes remain protected. No secret enters browser storage.

Schema7 is deployed on `phone.dringg.com`. The gateway passed 190 local tests, candidate-image validation, 15 live
synthetic automatic-routing checks and eight held relay polls. See `../../docs/TEST_REPORT.md` and
`../../build/releases/gateway-automatic-devices-20261117.json` for the exact scope. Physical-device SIP/media and
Windows runtime remain field checks. Windows release builds export native Windows trust roots into a bounded PEM
bundle for the SIP core; verification stays enabled. This bridge is cross-compiled, with Windows execution unverified.
