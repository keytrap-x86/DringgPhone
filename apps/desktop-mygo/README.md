# DringgPhone desktop (MyGo)

The desktop DringgPhone SIP softphone written in Go with the [MyGo](https://github.com/egoist/mygo) native UI
framework (GPU rendering, no webview, no JavaScript). `internal/dgcore` binds the SIP C ABI through purego.
Development/platform packages load a C++ shared library (`libdringg.dylib` / `libdringg.so` / `dringg.dll`);
the Windows single-file release links the core and C/C++ runtimes into its EXE. The native macOS app
(`apps/macos`) remains the functional reference; this app does not replace any existing application.

Status (2026-11-27): core wiring, five main destinations, platform integrations, incoming panel and inline call audio are implemented. `make check` passes on macOS arm64. Native Windows x64 build/package and eight static-core headless tests passed; Windows ARM64 and Linux amd64/arm64 remain compile-only. Intel Mac packaging and seven signed-core lifecycle tests under Rosetta are recorded below. No application GUI, physical Intel, Windows hardware/media or provider execution is claimed by these checkpoints. The generated [parity table](docs/parity.md) and [gaps/decisions](docs/parity-gaps.md) remain the source of truth for row states and pending decisions.

- Production MyGo identifier: `org.dringg.phone.mygo`; development identifier: `org.dringg.phone.mygo.dev`.
  Neither uses native `org.dringg.phone` or Rust `org.dringg.phone.desktop`; their data/Keychain items stay protected.
- `mygo.release.json` supplies plain release names. Release identity is pinned and ignores `DRINGG_APP_ID`;
  storage, preferences and credential services remain separate from Dev and legacy applications.
- Visual language: the one of the Dringg design system (`design/theme.css` copied unchanged); name, handset icon and
  strings are DringgPhone's own.

Direct SIP peer-withdrawal recovery uses a negotiated account-scoped server signal and guarded one-shot REGISTER in
Go/MyGo and Android. The updated coordination service is deployed on the French backend (2026-11-27); public HTTPS
health passed. Real WeAccess recovery/calls remain unverified, and the backend's public SIP 5061 check has a separate
unresolved reachability limit. Ordinary direct recovery uses HTTPS coordination. See
[ADR 0018](../../docs/architecture/decisions/0018-direct-sip-registration-recovery.md) and the [test report](../../docs/TEST_REPORT.md).
The [backend deployment receipt](../../build/releases/direct-recovery-gateway-20261127.json) separates successful
cutover/HTTPS coordination from the unresolved public gateway SIP 5061 check.

## Current production MyGo macOS release (2026-11-27)

Current production ZIPs, both macOS 14+: [ARM64](../../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-arm64-release.zip), **13,221,030 bytes**, SHA256 `bf7f275d626376c94a1dd31abf8d2eb2c7ef8be6a2904df98085c740c54d9a11`; [Intel x86_64](../../build/desktop-mygo/dist/production-0.1.0-20261127/dringgphone-mygo-0.1.0-macos-x86_64-release.zip), **13,941,976 bytes**, SHA256 `aa0967c34ff06b136ec67cc2d079a2fa4d0690d5e30b647ee634683580dbe72c`. Developer ID signature, accepted notarization/stapled ticket, strict codesign and Gatekeeper assessment pass for the canonical and extracted apps; extracted bytes/modes match. [Production release report](../../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-REPORT.json).

Seven mandatory headless tests per CPU passed with the exact production cores: **14 total, no skips**. These harness executables were built **without the release tag**, using null audio, TLS disabled, temporary persistence/in-memory credentials and refused loopback only; Intel ran under Rosetta on Apple Silicon. They do not execute the production app, normal production trust, real stores, GUI or physical Intel hardware. [ARM64 core fixture receipt](../../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-arm64/PACKAGED-CORE-VALIDATION.json), [Intel core fixture receipt](../../build/desktop-mygo/dist/production-0.1.0-20261127/headless-validation-amd64/PACKAGED-CORE-VALIDATION.json).

Production 0.1.0 is `Dringg Phone.app`, identifier `org.dringg.phone.mygo`, macOS 14+ for separate ARM64 and Intel builds.
Release builds ignore `DRINGG_APP_ID` and keep their own `DringgPhoneDesktop.org.dringg.phone.mygo` data/cache/log folders
and `org.dringg.phone.mygo.sip` credential service. Dev and legacy native/Rust accounts are not automatically imported
or read. Keep the existing apps/data intact; the production MyGo app starts in its own namespace.

`mygo.release.json`, `packaging/macos/release-locales` and the production packaging/finalization targets build a frozen
private source copy with actual release tags and production SDK metadata. They preserve `mygo.json` and the Dev locales.
Identity/storage/release fake tests, race, release vet/no-web and independent SDK-section matching passed. No GUI,
real stores, provider or physical Intel execution is claimed. See [packaging](docs/packaging.md) and the
[root validation report](../../docs/TEST_REPORT.md). Android production 0.1.7 and backend scope remain unchanged.

## Historical signed Dev macOS field packages (2026-11-27)

Both packages require macOS 14+, keep the Dev identity `org.dringg.phone.mygo.dev`, and include direct recovery plus the startup/Dock/incoming-window fixes. Choose the architecture for the Mac and keep only one active Dev copy.

| Architecture | ZIP | Bytes | SHA256 |
| --- | --- | ---: | --- |
| Intel x86_64 | [Notarized Intel ZIP](../../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-intel-notarized.zip) | 13,942,112 | `729d06b56fe32b16fcb192b58d4a9753de66c36c79ff13791691bcfd4e6aa169` |
| Apple Silicon arm64 | [Notarized ARM64 ZIP](../../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2322Z-macos-arm64-notarized.zip) | 13,221,155 | `0d7a2c39ccab4c9ff1ac66d0e0656dcdca3b2d43b3379a331b02497a777748f0` |

Explicitly authorized Developer ID signing uses team `5547MCNU8G`, hardened runtime, secure timestamps and the main-app audio-input entitlement only; the core has no entitlements. Both notarizations were accepted and tickets stapled. Strict codesign, ticket and Gatekeeper assessment pass on the build Mac and extracted archives. [Intel receipt](../../build/desktop-mygo/dist/direct-recovery-window-intel-developerid-20261126T2322Z/BUILD-REPORT.json), [ARM64 receipt](../../build/desktop-mygo/dist/direct-recovery-window-arm64-developerid-20261126T2322Z/BUILD-REPORT.json).

Seven tests using the exact signed Intel core passed under Rosetta on Apple Silicon without skips; ARM64 retains prior tested code/payload after signing, without a new post-signing test run. Neither app GUI nor physical Intel hardware, microphone/TCC or real WeAccess recovery was exercised. The [field guide](../../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt) and [aggregate receipt](../../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) retain installation/data-preservation instructions. Android and backend scope are unchanged.

Historical ad hoc Apple Silicon field-test package:
`build/desktop-mygo/dist/direct-recovery-window-20261126T2306Z/dringgphone-mygo-dev-0.1.0-direct-recovery-window-20261126T2306Z-macos-arm64.zip`
(SHA256 `3f49e0bf253848b0c9b4b234ff06baf5d95caa37734d87706d614001488643fa`). It requires macOS 14+ and uses
`org.dringg.phone.mygo.dev` with local ad hoc signing. Besides direct SIP recovery, it includes explicit first-window
showing, Dock/Finder activation reopening and main-window presentation once per new ringing call, with stale-call and
shutdown guards. Headless tests and static package/core checks passed; the packaged native window behavior and real
WeAccess calls still need user execution. The [field-test guide](../../build/field-tests/2026-11-26-direct-recovery/TEST-MAC-ANDROID.txt)
and [artifact receipt](../../build/field-tests/2026-11-26-direct-recovery/FIELD-TEST-RECEIPT.json) record setup and exact limits.

## Layout

| Path | Content |
| --- | --- |
| `main.go`, `view.go`, `incoming_window.go` | composition root, main shell and inactive incoming panel/native creation boundary |
| `mygo.json` | MyGo app configuration (name, slug, identifier, icon, out dir `build/out`); no signing, no updates |
| `mygo.release.json` | Release identity/branding profile, copied into an isolated build project; the Dev config is preserved |
| `design/` | token inputs, handset mark, Geist and Geist Mono fonts with their licences |
| `internal/tokens`, `theme`, `kit`, `kit/kittest` | tokens (generated + spec), theme, components, test helpers |
| `internal/i18n`, `prefs`, `async`, `shell` | mechanisms (no strings, no storage location) |
| `internal/core/**`, `internal/dgcore`, `internal/coretest` | core bridge and GUI-independent logic |
| `internal/app`, `internal/ui/**` | lifecycle, independent slow/call lanes, snapshots; Dial, Calls, History, Contacts, Settings and popup |
| `internal/engine`, `internal/realtime`, `internal/platform/**` | core adapter, realtime client and OS integration seams |
| `scripts/` | `env.sh` / `env.ps1`, core/build/package helpers, `build-windows.ps1`, `release-windows.ps1`, `release-macos.sh`, `check-no-web.sh` |
| `docs/` | `conventions.md` (read it), parity, UI spec, MyGo digest |

## Windows single-file release

```sh
pnpm release:desktop:mygo
pnpm release:collect --kind desktop-mygo-release
```

The native Windows x64 release is `releases/DringgPhone-MyGo-<version>-windows-x64.exe`. The SIP core, OpenSSL, Opus,
PJSIP, SQLite and C/C++ runtimes are linked statically, with the icon, ringtone and fonts already embedded. No DLLs
or resources are unpacked at runtime. The `mygo_static` binding resolves the 38 C ABI functions from the running
EXE itself; `release` disables `DRINGG_CORE_LIB`, and the build forces `mygo_noinspector` and `mygo_nodownload`.

The merged release wiring pins `org.dringg.phone.mygo` and ignores `DRINGG_APP_ID`. Canonical
`MyGoProductionAppID`/`MyGoProductionIdentity` and compatibility `MyGoReleaseAppID`/`MyGoReleaseIdentity` name that
same namespace. The dated artifact receipts retain their original source/test scope; this merge does not rebuild them.

The release script rebuilds native dependencies under `third_party/install/windows-x64-static` with `/MT`, leaving
the development `/MD` prefix intact. It uses Go 1.27.4, Visual Studio 2022/Build Tools with x64 C++, Windows SDK,
CMake/Ninja, 7-Zip and the checksum-pinned LLVM 21.1.8 compiler cached in `.deps/`. Go's cgo-enabled external linker
joins the native archives to the Go executable; API calls still use the existing purego table.
The resulting GUI PE must export all bound core functions and import only Windows system libraries before collection.
The companion verification JSON binds that result to the EXE's SHA256; the standalone file is the delivered artifact.
`DRINGG_DIST_SUBDIR=<name>` isolates its build outputs and collection source.

The executable is unsigned. Build, headless native checks and GUI/provider/hardware validation retain separate
scopes in [`TEST_REPORT.md`](../../docs/TEST_REPORT.md); the build command never launches the app.

## Development build from the repository root

```sh
pnpm build:desktop:mygo                         # host platform; native Windows currently supports x64
pnpm build:desktop:mygo --platform windows/amd64 # matching DLL input required when cross-building from macOS/Linux
pnpm release:collect --kind desktop-mygo --platform windows/amd64
```

This Dev package remains available separately from the single-file release and `pnpm build:desktop`, which builds GPUI.
The command builds the nested native automation
module too and never launches the app. Native Windows packaging uses `scripts/build-windows.ps1` and `env.ps1`,
without WSL or Make: Go 1.27.4, Visual Studio 2022/Build Tools with x64 C++, Windows SDK, CMake and Ninja are required.
It reuses the pinned dependency build, compiles `dringg.dll` in an isolated MyGo CMake directory, validates exports
and the transitive DLL dependencies, and copies the required Visual C++ runtime files beside the app.
`DRINGG_CORE_DLL_AMD64` / `DRINGG_CORE_DLL` and the corresponding `DRINGG_CORE_DEPS_DIR` can supply a custom core.

Complete packages are written under `build/desktop-mygo/dist/` (`DRINGG_DIST_SUBDIR=<name>` selects a sibling
verification folder) and collected in root `releases/`, including `DringgPhone-MyGo-<version>-windows-x64.zip`.
The ZIP includes the executable, core DLL, runtime files and resources; the executable alone is not collected.
`--platform` accepts `windows`, `darwin` or `linux` with `amd64` or `arm64`. Native Windows currently accepts only
`windows/amd64`; other Windows/Linux targets use the existing cross-packaging scripts and matching supplied core
libraries. macOS requires a Mac and a matching core, then `release-macos.sh` signs with the standing Developer ID
identity, notarizes with `dringg-notary`, staples and verifies the extracted ZIP before collection.
That wrapper retains the Dev identity. Actual production Mac builds use the separate
`package-macos-release` / `finalize-macos-release` targets documented above.
Go builds use the offline module cache by default. For first-time toolchain/module downloads, opt in with
`DRINGG_GO_ONLINE=1` (PowerShell: `$env:DRINGG_GO_ONLINE = '1'`) before building; clear it afterward to return to offline builds.
Executed build results are recorded in
[`TEST_REPORT.md`](../../docs/TEST_REPORT.md); package creation does not establish GUI, SIP-provider or hardware parity.

## Build the core

```sh
make core        # scripts/build-core.sh: libdringg.dylib into ../../build/desktop-mygo/core-macos-aarch64/
```

`make core` / `scripts/build-core.sh` still build macOS arm64 only, using the pinned dependencies installed by
`scripts/build-deps-apple.sh` and `scripts/build-pjsip-apple.sh`. The Intel core was separately built with explicit
x86_64 CMake/dependency inputs: [core build receipt](../../build/desktop-mygo/core-macos-x86_64-direct-recovery-20261126T2322Z/BUILD-RECEIPT.json).
Pass its absolute path through `DRINGG_CORE_LIB_AMD64` to `make package-macos ARCH=amd64`; see
[packaging](docs/packaging.md). Linux and Windows core libraries are not built by this shell wrapper (ADR 0016);
the root pnpm task now has a separate native Windows x64 DLL build.
`internal/dgcore` uses its development override or the platform's packaged-library lookup.

## Check

```sh
make check        # check-core, build, vet, modcheck, check-no-web, test, cross
make test-short   # skips the slow engine create/destroy test
make generate     # regenerate internal/tokens/tokens_gen.go from design/
make check-no-web
```

Unix commands go through `./scripts/env.sh`; native Windows packaging mirrors its Go 1.27.4, app-local temp and offline
module-cache settings through `scripts/env.ps1`. `make tidy` is the explicitly online module target.
Tests are headless. In a filesystem sandbox, use a writable `GOCACHE` such as `$PWD/.local/go-build`; native core tests may require execution outside the sandbox because PJSIP still initializes the audio subsystem with null audio. Visual review: run the snapshot test (see `docs/conventions.md`, "Tests") and open the PNGs in
`.local/snapshots/`.

## Local builds (not distribution)

```sh
scripts/build-macos.sh      # raw ad hoc app in dist/macos-arm64, core in Contents/Frameworks
scripts/build-windows.sh    # Bash cross-package; matching dringg.dll must be supplied
scripts/build-linux.sh      # Bash cross-package; matching libdringg.so must be supplied
```

These scripts make unsigned (ad hoc) local artifacts only: no distribution signing, no notarization, no DMG or
installer, no store package, no upload. Distribution is a separate, explicitly authorised step.

The user's standing instruction requires Apple artifacts delivered for requested builds to use the configured
Developer ID identity (team `5547MCNU8G`) and accepted notarization/stapling. Raw packaging/smoke scripts retain
their ad hoc defaults; delivery requires the signing/notarization step. Never automatically choose another
identity. This instruction does not authorize publishing or deployment.

## What an agent must never do here

- Run the app: no `go tool mygo dev`, no `go run .`, no executing the built binary or the `.app` (it opens a window).
  The user checks the visuals.
- Touch real production data/credential stores, including MyGo `org.dringg.phone.mygo` and legacy apps
  `org.dringg.phone`, `org.dringg.phone.desktop`.
  MyGo's default user-data folder is `~/Library/Application Support/DringgPhone` (the name in `mygo.json`), which is the
  production folder of the native macOS app: `main.go` redirects user data, cache and logs to
  the selected build's `DringgPhoneDesktop.org.dringg.phone.mygo[.dev]` folders (`paths.go`) before anything runs. Never use a window
  `StateKey` or `App.SetLocale` before that call (a test enforces it), and never pick a data folder with
  `os.UserConfigDir` yourself.
- Use distribution signing identities, notarize, publish, upload, deploy or push without explicit authorisation.
- Write secrets to logs, snapshots, preference files or web storage.
- Run git commands that change state in a tree with other people's uncommitted work.
- Add a webview, a web page, a web package or a different component library (`make check-no-web` guards it, including
  aliased imports, `WindowOptions.URL`/`.Page` and windows without `Content`: `internal/noweb`).

## Native widget autopilot (development)

`--autopilot <destination>` now drives the real account form, SRTP options, dial/call/hang-up and account-delete widgets. It needs an inspector-enabled development build, `DRINGG_IT_SERVER`, `DRINGG_AUTOPILOT_PASSWORD` (legacy `EXT1003_PASSWORD` also accepted), and an isolated disposable `DRINGG_DATA_DIR`; `DRINGG_AUTOPILOT_USER` optionally overrides the test username. Configure credentials in the local environment; the driver never logs field values.

Build with `./scripts/env.sh go build -o .local/dringgphone-autopilot .`. For an owner-run live check, invoke that binary through `./scripts/env.sh` so the development core-library path is set. Agents must keep using memory-surface/fake-engine tests and must not launch it. Stripped `mygo_noinspector` builds reject this development tool explicitly.

The native-only adapter in `internal/automation` uses a locally authored compatibility module in `internal/nativeautomationbridge`, pinned to existing MyGo v0.10.0 internals (ADR 0017). It opens no listener, records geometry/IDs only and validates focus before text input. Startup/cleanup fences and strict queued account ownership preserve pre-existing data. `make check` includes the nested module; `make bridge-test` and `make bridge-race` run its tests directly. Real desktop/provider verification is distinct from the executed native-windowHost memory proofs.
