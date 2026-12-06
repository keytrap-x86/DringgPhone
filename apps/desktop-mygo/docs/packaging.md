# Packaging MyGo builds

Separate production and development profiles. macOS production and the Windows standalone
release use `org.dringg.phone.mygo`; Dev platform packages retain their separate identity. The fully static Windows
EXE supersedes the DLL-bearing ZIP for requested release delivery; that ZIP remains a supported Dev artifact. Output goes to
`build/desktop-mygo/dist/` at the repository root (git-ignored through the root `/build/` rule; `git check-ignore` confirms
it). Run everything from `apps/desktop-mygo`. `DRINGG_DIST_SUBDIR=<name>` sends every output (stage, layouts, archives) to
`dist/<name>/` instead, for a verification build next to an existing package (`DRINGG_DIST_SUBDIR=verify make package-macos
package-check`).

The development packaging scripts never launch/install the app, register a URL handler/default, use distribution
signing identities or notarize. The root Dev build adds signing/notarization through `release-macos.sh`; the separate
`package-macos-release.sh` / `finalize-macos-release.sh` workflow builds the actual macOS production profile.
Go builds use the module cache with `GOPROXY=off` (`scripts/env.sh` / `env.ps1`) unless `DRINGG_GO_ONLINE=1` opts in.
Native Windows dependency preparation can download checksum-pinned prerequisites; authorized Apple delivery contacts
the notary service. No workflow launches, installs, publishes or deploys the app. Deletions are
confined to the output folder (`safe_rm` in `scripts/package-lib.sh`: no `..`, no symbolic link, the resolved path must lie
strictly inside the resolved output folder). `mygo.json`'s `version` must match `^[0-9A-Za-z.+-]+$` before it is used in a path.

## All desktop targets in one command (macOS)

`pnpm release:desktop [darwin/arm64] [darwin/amd64] [windows/amd64]` (`scripts/release-desktop.sh`, Apple Silicon Mac only;
default: all three) chains the workflows below without changing them: for each macOS architecture `build-core.sh`,
`package-macos-release`, `finalize-macos-release` (polled until Apple's verdict) and `update-files-macos-release`; for Windows,
`pnpm release:desktop:mygo` of the same commit in the local Windows VM through `~/bin/winbuild` (root `AGENTS.md`), run in the
background while the macOS targets build. Output: `dist/production-<version>-<date>/`, with the Windows executable, installer,
update archive, manifest and deltas in `windows-amd64/` and the VM's log in `windows-build.log`. Defaults: the Developer ID
identity and notary profile of the standing signing instruction, and the update key in the user configuration folder
(`DRINGG_UPDATE_KEY_FILE` overrides it; the VM has its own copy). Uncommitted tracked changes are refused unless
`DRINGG_RELEASE_ALLOW_DIRTY=1`. Nothing is launched, uploaded or published; a failed target makes the command exit 1 after
the others finish. Executed on 2026-12-02 for 0.5.0 (`script-test-0.5.0-20261202`, not published).

## Fully static Windows release

From the repository root:

```sh
pnpm release:desktop:mygo
pnpm release:collect --kind desktop-mygo-release
```

The native Windows x64 command builds `dist/dringgphone-<version>-windows-amd64.exe` and its companion
`dringgphone-<version>-windows-amd64.verification.json`. Collection checks the release profile, required build tags,
static-link/no-extraction receipt and exact EXE SHA256 before staging
`releases/DringgPhone-MyGo-<version>-windows-x64.exe`. `DRINGG_DIST_SUBDIR=<name>` selects an isolated output folder
for both building and collection. A missing or mismatched receipt fails; a Dev ZIP or shared-core EXE is not substituted.

`mygo.release.json` contains the release display name `Dringg Phone` and identifier `org.dringg.phone.mygo`. The build
copies it into a generated project instead of replacing the tracked `mygo.json`. Its data folder, credential service
and preference namespace stay separate from MyGo Dev, the other Dringg Phone apps. The release tags are
`release,mygo_static,mygo_noinspector,mygo_nodownload`; the SDK builds a stripped, optimized, trimpath GUI executable.
`DRINGG_CORE_LIB` is disabled in this profile, and static loading rejects any image other than the running EXE.
The merged runtime also pins the release identity and ignores `DRINGG_APP_ID`; canonical production helpers and
`MyGoRelease*` compatibility aliases refer to the same namespace. Existing dated artifact receipts keep their source pins.

The pinned dependencies are rebuilt with `/MT` through `scripts/build-deps-windows.ps1 -Runtime Static` into
`third_party/install/windows-x64-static` and `.deps/build-windows-static`. The existing `/MD` prefix and builds are
preserved. The core compiles in a separate MyGo static CMake directory. Go 1.27.4's external linker uses an
MSVC-compatible LLVM 21.1.8 compiler; `scripts/ensure-llvm-windows.ps1` verifies the official archive digest and
extracts the portable tools into `.deps/` using 7-Zip, with no system-wide installation. Visual Studio x64 C++, the
Windows SDK and CMake/Ninja are still required. Go module downloads retain the explicit `DRINGG_GO_ONLINE=1` opt-in.

The final EXE includes the SIP core, PJSIP, OpenSSL, Opus, SQLite and C/C++ runtimes. Icon, ringtone and font resources
are already embedded. The existing purego function table binds all 39 `dg_*` exports from the process image through
`GetModuleHandleEx`; it loads no `dringg.dll`, ships no runtime DLLs and unpacks no native libraries or resources.
The release gate checks x64 GUI PE metadata, all bound exports and an import table containing Windows system
libraries only, including rejection of dynamic Visual C++/UCRT dependencies. Headless linked-core lifetime/callback
checks are not a statement about GUI, provider or hardware behavior.

The Windows release is unsigned. This workflow creates no installer, launches no app and publishes nothing.
GUI, provider calls, physical media and operating-system behavior remain separate validation gates.

## Root development build and release collection

Run `pnpm build:desktop:mygo [--platform os/arch]` for the Dev package from the repository root. The default is the host platform;
`os` is `windows`, `darwin` or `linux` and `arch` is `amd64` or `arm64`. Native Windows currently supports only
`windows/amd64`, with no Bash/WSL or Make requirement. macOS packages require a Mac. Existing Windows/Linux cross-package
scripts still require the corresponding DLL/`.so` inputs. The nested native automation module is built explicitly.

On native Windows, `scripts/build-windows.ps1` uses the pinned Go environment from `env.ps1`, prepares the existing
MSVC x64 dependencies, builds the shared core in an isolated MyGo CMake directory and validates the x64 GUI executable,
core DLL exports and transitive runtime dependencies. It copies only the required non-system DLLs from the supplied
dependency folder or Visual Studio redistributable directory. The complete layout is
`dist/windows-amd64/DringgPhoneDev/`; the ZIP is `dist/dringgphone-dev-<version>-windows-amd64.zip`.
Custom inputs are `DRINGG_CORE_DLL_AMD64` / `DRINGG_CORE_DLL` and `DRINGG_CORE_DEPS_DIR_AMD64` / `DRINGG_CORE_DEPS_DIR`.

On macOS, the root task invokes `release-macos.sh`: existing raw packaging, nested-code-first signing with
`Developer ID Application: Eugene BALL (5547MCNU8G)`, hardened runtime/secure timestamps, the main app's audio-input
entitlement, `dringg-notary` submission, stapling, then strict signature/ticket/Gatekeeper checks of the extracted final ZIP.
Its standard archive is `dist/dringgphone-dev-<version>-macos-<arch>.zip`. It keeps the Dev identity and requires
the matching macOS core input described below. This root wrapper's macOS execution is not inferred from Windows checks.

After successful packaging, the root task stages the complete archive as
`releases/DringgPhone-MyGo-<version>-windows-x64.zip`, `...-macos-arm64.zip` or the corresponding target name.
Linux retains its `.tar.gz` extension; Go's `amd64` is labeled `x64` in root releases.
`pnpm release:collect --kind desktop-mygo --platform windows/amd64` collects the exact existing package;
`pnpm release:collect` also includes standard MyGo packages and verified standalone releases. `DRINGG_DIST_SUBDIR=<name>` applies to building and collection.
A missing explicit package fails; a bare executable is never substituted. No app launch or runtime verification follows from collecting a package.

| Target | Script | Produces | Scope |
|---|---|---|---|
| `make package-macos` | `scripts/package-macos.sh [arm64\|amd64]` | `dist/macos-<arch>/Dringg Phone Dev.app` | ARM64 and Intel packages built/checked; app GUI **never launched**; final authorized signing below |
| `make package-windows` | `scripts/package-windows.sh [amd64\|arm64 ...]` | exe in `dist/.stage`, then `dist/windows-<arch>/DringgPhoneDev/` + zip | exe **compiled, not executed**; layout needs the DLL (input) |
| `make package-linux` | `scripts/package-linux.sh [amd64\|arm64 ...]` | executable in `dist/.stage`, then `dist/linux-<arch>/dringgphone-dev-<v>-linux-<arch>/` + tar.gz | executable **compiled, not executed**; layout needs the `.so` (input) |
| `make package-check` | `scripts/package-check.sh` | nothing (read-only static verification) | macOS bundle verified; Windows/Linux executables inspected statically |
| `pnpm release:desktop:mygo` | `scripts/release-windows.ps1` | standalone Windows x64 EXE + matching receipt | native Windows build/static-core headless checks passed; application GUI unexecuted |

`make package-macos ARCH=amd64`, `make package-windows WINARCH=amd64` and `make package-linux LINUXARCH=arm64` select one
architecture; without them macOS builds arm64, Windows and Linux both. The Windows and Linux scripts exit with status 3 when
the core library input is missing (make shows `Error 3`, exit status 2).

**Re-running replaces the bundle.** `package-macos` deletes and recreates `dist/macos-<arch>` (the Windows/Linux scripts do
the same for their layout, even when the input is missing, so no old layout survives a failed run). It refuses to do so while
that bundle's program is running (`ps` on the exact executable path; exit status 4 with a message): quit the app first, or
build elsewhere with `DRINGG_DIST_SUBDIR`.

## Production macOS profile

`mygo.release.json` defines the production profile: `org.dringg.phone.mygo`, `Dringg Phone.app`, both bundle names
`Dringg Phone`, macOS 14+, production microphone text and `sip`/`sips`/`tel` declarations. Dev `mygo.json` remains
`org.dringg.phone.mygo.dev`; the identifiers `org.dringg.phone` and `org.dringg.phone.desktop` are protected.
Release builds ignore `DRINGG_APP_ID`, use `DringgPhoneDesktop.org.dringg.phone.mygo` for data/cache/logs and
`org.dringg.phone.mygo.sip` for credentials. No automatic Dev/legacy import or data read is implemented.

`make package-macos-release ARCH=arm64` (or `ARCH=amd64`) requires the explicitly configured
`DRINGG_MACOS_SIGN_IDENTITY`, `DRINGG_NOTARY_PROFILE` and a fresh `DRINGG_RELEASE_SUBDIR`; the core inputs are
`DRINGG_CORE_LIB` / `DRINGG_CORE_LIB_AMD64`. The script builds a frozen private project copy under the output folder,
replacing only that copy's config/locales with `mygo.release.json` and `packaging/macos/release-locales`. It invokes
the real release CLI profile with `release,mygo_nodownload,mygo_noinspector`, CGO off and production SDK metadata;
it is not a renamed Dev binary. Nested code is signed before the main app and submitted for notarization.

`make finalize-macos-release ARCH=arm64` (or `amd64`) uses the same output subdirectory and notary profile. A pending
verdict exits 75 for a later retry. Accepted builds are stapled, strictly verified and assessed by Gatekeeper,
then archived/extracted for byte/mode/ticket/signature checks. No app launch, installation, default handler assignment
or publication is performed. URL schemes are declared in production metadata; actual OS dispatch is unexecuted.
Independent relinking proves all 13 file-backed executable sections per CPU match the expected production SDK metadata;
BuildInfo confirms tags/CGO rather than exposing linker flags. The ordinary Dev packaging/checker stays separate.

## Development identity and names (`mygo.json`)

* Bundle / app id `org.dringg.phone.mygo.dev` (`platform.MyGoDevAppID`; a test pins it to `mygo.json` `identifier`). Never
  `org.dringg.phone` (native macOS app) or `org.dringg.phone.desktop` (old desktop app). `package-check` fails on either.
* Display name "Dringg Phone Dev": macOS `CFBundleDisplayName`, Windows `windows.displayName`, Linux `.desktop` `Name=`. The macOS
  `CFBundleName` is the shorter "Dringg Dev" (10 characters; the menu bar truncates a bundle name beyond 15; MyGo's
  `macos.infoPlist` lets the two differ). The `mygo.json` `name` stays `DringgPhone` (executable and slug). MyGo's `App.Name()`:
  macOS reads `CFBundleDisplayName`, then `CFBundleName` (MyGo `internal/darwin/app.go`), i.e. "Dringg Phone Dev"; Windows and
  Linux use the `name` linked in by `mygo build` (`packageName`), i.e. "DringgPhone". The window title and the app's own
  texts use `kit.DefaultAppName` ("Dringg Phone"), so they do not say "Dev". The macOS bundle is renamed to
  `Dringg Phone Dev.app` when copied out of the MyGo staging folder.
* No URL scheme: `mygo.json` has no `urlSchemes` (macOS `CFBundleURLTypes`, Linux `MimeType`) and the Linux `.desktop` has no
  `MimeType`. `package-check` fails if `urlSchemes` appears in `mygo.json` or `CFBundleURLTypes` in the bundle.
* Data (read from `internal/app/storage.go`, `AppIdentity.DataFolderName`, `paths_test.go`, `hardening_test.go`; not run), folder
  `F` = `DringgPhoneDesktop.org.dringg.phone.mygo.dev`: macOS `~/Library/Application Support/F`, `~/Library/Caches/F`,
  `~/Library/Logs/F`; credential service `org.dringg.phone.mygo.dev.sip`; the code refuses the production folders.
  `DRINGG_DATA_DIR` redirects them (the folders then live below it, in `F`).

## Shared-core run-time library lookup (`internal/dgcore`, `DefaultPath`)

The development and shared-core platform packages load the core without cgo through purego (ADR 0016).
The `mygo_static` Windows release bypasses this lookup entirely and binds only the running EXE. Shared-build resolution order:

1. **`DRINGG_CORE_LIB` is a development-only override.** In a development build it must be an absolute path of an existing regular
   file; a relative, missing or non-file value is an error (no silent fallback to a search from the working directory). A release
   build (build tag `release`, the same tag as `platform.ReleaseBuild`, via `internal/dgcore/release_{on,off}.go`) ignores it.
   `scripts/env.sh` exports it (the host core of `make core`) for `go test`; the app, once packaged, does not need it.
2. Otherwise the executable path is resolved through symbolic links, and the first existing file of:

| OS | Candidates (relative to the real executable's folder) |
|---|---|
| macOS | `../Frameworks/libdringg.dylib` only when the folder is `.../Contents/MacOS`; then `libdringg.dylib` beside the executable |
| Linux | `lib/libdringg.so`; `../lib/libdringg.so` only when the folder is named `bin`; then `libdringg.so` beside it |
| Windows | `dringg.dll` beside the executable |

When none exists the first candidate is the one `Load` reports. Tests: `internal/dgcore/path_test.go` (pure; a symlinked executable
finds the real installation's library, a bare binary ignores a sibling `Frameworks`), run with and without `-tags release`.

Dependencies of the core library: macOS `@rpath` names inside `Contents/Frameworks` (the script gives the library the rpath
`@loader_path` and removes the build-tree rpath); Linux `RUNPATH $ORIGIN` of the `.so`; **Windows: the core is loaded with
`LoadLibraryEx(absolute path, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR | LOAD_LIBRARY_SEARCH_SYSTEM32)`**, so its dependent DLLs resolve
only from the DLL's own folder and System32, never the current directory or `PATH`. Every dependent that is not an OS DLL must
therefore sit beside `dringg.dll`, including the Visual C++ runtime (`vcruntime140.dll`, `vcruntime140_1.dll`, `msvcp140.dll`,
and any other `*140*.dll` that `dumpbin /dependents` lists). (Windows loader: compiled for amd64/arm64 and vetted only.)

## Signing delivered macOS artifacts

The standing user instruction requires Apple artifacts delivered for requested builds to use the configured
Developer ID identity and accepted notarization/stapling. The raw scripts described below retain ad hoc defaults
for local packaging/smoke work; the root task's `release-macos.sh` performs the explicit authorized post-packaging step
with the fixed identity and profile, never an automatic identity pick.
This instruction does not authorize publication or deployment.
`package-check.sh` intentionally validates the raw ad hoc output; the final Developer ID copies use the separate
strict signature, entitlement, notarization, stapler and Gatekeeper checks of the release scripts.

## macOS Dev package

Input: `build/desktop-mygo/core-macos-aarch64/libdringg.dylib` (or `DRINGG_CORE_LIB`), built by `make core`
(`scripts/build-core.sh`, which needs the pinned PJSIP/OpenSSL/Opus install under `third_party/install/macos-arm64`). `amd64`
expects `build/desktop-mygo/core-macos-x86_64/libdringg.dylib` (or `DRINGG_CORE_LIB_AMD64`), built by `scripts/build-core.sh x86_64`
(cross-built on the arm64 Mac with x86_64/macOS 14 CMake settings and the pinned PJSIP/OpenSSL/Opus of `third_party/install/macos-x86_64`).
An absent default/override reports "core library missing" (status 3).
The script validates the library before using it: Mach-O `MH_DYLIB`,
the architecture, and that it exports every `dg_*` function `internal/dgcore` binds (the list is read from the registration
table in `lib.go`, 39 today, `dg_abi_version` included).

```sh
cd apps/desktop-mygo
make core              # only when libdringg.dylib is missing
make package-macos     # arm64
make package-check     # static verification, exit 0 expected

# Intel raw ad hoc package into a separate scratch folder; delivery also needs signing/notarization above.
DRINGG_DIST_SUBDIR=verify-intel \
DRINGG_CORE_LIB_AMD64=/path/to/x86_64/libdringg.dylib \
make package-macos ARCH=amd64
```

`package-macos.sh`: `mygo build -platform darwin/<arch> -sign - -skip-dmg -skip-notarize` (cgo off, ad hoc) into `dist/.stage`;
copies the bundle to `dist/macos-<arch>/Dringg Phone Dev.app`; copies the core into `Contents/Frameworks` with install name
`@rpath/libdringg.dylib`, deletes absolute rpaths, adds `@loader_path`, and would copy and rewrite any non-system dependency (the
current core has none: PJSIP, OpenSSL and Opus are linked statically); signs the library then the bundle ad hoc
(`codesign --sign - --force`, no hardened runtime, **no entitlements**: a non-sandboxed, non-hardened app needs none to ask for the
microphone, only the `NSMicrophoneUsageDescription` text); verifies with `codesign --verify --deep --strict`; writes a build stamp
(`dist/macos-<arch>/.stamp`: version, commit, state of `apps/desktop-mygo`).

Info.plist (from `mygo.json` `macos.infoPlist` plus MyGo's own keys): `CFBundleIdentifier`, `CFBundleName`, `CFBundleDisplayName`,
`LSMinimumSystemVersion` 14.0, `NSMicrophoneUsageDescription`, `CFBundleDevelopmentRegion` en, `CFBundleLocalizations` en/fr.
`resources/darwin/{en,fr}.lproj/InfoPlist.strings` (copied by MyGo into `Contents/Resources`) hold the English and French
microphone text and names.

The owner launches it (the scripts never do):

```sh
open "build/desktop-mygo/dist/macos-arm64/Dringg Phone Dev.app"
```

A first launch of an ad hoc signed app from the Mac that built it is normally not blocked; if Gatekeeper blocks it, right-click,
Open, once. Checklist, six things to look at:

1. The microphone prompt (first call or audio test) shows the text "Dringg Phone Dev uses the microphone ..." (French when the
   system language is French).
2. The menu bar and Dock: "Dringg Dev" or "Dringg Phone Dev" (the bundle names; which one MyGo's menu uses is unconfirmed), never
   "Dringg Phone" alone; the window title is `kit.DefaultAppName` and says "Dringg Phone".
3. Data appears in `~/Library/Application Support/DringgPhoneDesktop.org.dringg.phone.mygo.dev` (and the matching Caches and Logs
   folders); a keychain entry, if any, is named `org.dringg.phone.mygo.dev.sip` (from the code, not verified).
4. Nothing changes in `~/Library/Application Support/DringgPhone*` other than that folder, nor in the production apps' keychain items.
5. `codesign -dv "<bundle>"` reports `Signature=adhoc`; no `sip:`/`tel:` handler appears (System Settings).
6. Quitting leaves no process behind (Activity Monitor).

## Windows cross-packaging

For native x64 Windows packaging use the root pnpm task above. The following Bash workflow remains available for
cross-packaging with supplied DLLs. Its DLL validators are separate from the native PowerShell wrapper's checks.

```sh
DRINGG_CORE_DLL_AMD64=/path/to/amd64/dringg.dll \
DRINGG_CORE_DLL_ARM64=/path/to/arm64/dringg.dll \
DRINGG_CORE_DEPS_DIR_AMD64=/path/to/folder/with/dependent/dlls \   # every non-OS dependent, vcruntime140*.dll, msvcp140*.dll
  make package-windows
```

`mygo build -platform windows/<arch>` (cgo off) produces `DringgPhone.exe` with the GUI subsystem (`-H=windowsgui`: no console
window; verified in the PE header) and the icon, version info and manifest embedded by MyGo from `mygo.json`; MyGo writes
`mygo_windows_<arch>.syso` into the module folder while it builds (git-ignored). The script then validates the DLL: PE machine
type, `IMAGE_FILE_DLL` set (an EXE is refused), every `dg_*` function in the export table, and each dependent DLL is a Windows
system DLL or sits in the deps folder (otherwise status 3 naming it). The layout:

```
dist/windows-<arch>/DringgPhoneDev/{DringgPhone.exe, dringg.dll, <dependent *.dll>, icon.png, sounds/, .mygo-files, DEV-PACKAGE.txt}
dist/dringgphone-dev-<version>-windows-<arch>.zip      (zip -y: links stay links)
```

Without the DLL the executable is still built (`dist/.stage/windows-<arch>/windows-<arch>/DringgPhone.exe`) and the script exits 3
with "core library missing: dringg.dll ...". No installer, no Authenticode signature (SmartScreen warns). The DLL validation
refuses an EXE as DLL, a wrong machine type and a DLL without exports; its positive path (export parsing of a real DLL and the
dependents list) is unexecuted.

### Building the DLL on the Windows PC (ADR 0016, "Windows checklist")

The repository already scripts the x64 dependencies and presets (`scripts/build-deps-windows.ps1`: OpenSSL, Opus, SQLite, PJSIP as
static libraries with `/MD` into `third_party\install\windows-x64`, perl and NASM fetched portably; `CMakePresets.json`
`windows-release`). Requirements: Visual Studio 2022 or Build Tools 2022 ("Desktop development with C++", MSVC v143, a Windows
10/11 SDK), **CMake 3.25 or newer** (the root `CMakeLists.txt` requires 3.25; the export list needs `$<LINK_LIBRARY:WHOLE_ARCHIVE,...>`,
CMake 3.24+; Visual Studio's bundled CMake is new enough), Ninja. `pnpm build:desktop:mygo` imports the x64 developer
environment automatically and builds in a separate MyGo directory. For manual x64 core work, open the
**x64 Native Tools Command Prompt for VS 2022**:

```bat
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-deps-windows.ps1
cmake --preset windows-release -DDRINGG_BUILD_DESKTOP_SHARED=ON
cmake --build --preset windows-release --target dringg_desktop_shared
dumpbin /exports   build\windows-release\core\dringg.dll
dumpbin /dependents build\windows-release\core\dringg.dll
```

The root Windows CMake build, dependency script and presets currently support x64 (`windows-x64`). An arm64 port needs
compatible CMake support plus OpenSSL/Opus/SQLite/PJSIP built for arm64 and
`OPENSSL_ROOT_DIR` / `OPUS_ROOT_DIR` (environment, read by `core/CMakeLists.txt`) and `DRINGG_PJSIP_PREFIX` pointing at that arm64
prefix: this is **not scripted** and unverified. `scripts/build-core.sh` is macOS only. Copy every DLL `dumpbin /dependents` lists
that is not an OS DLL (with `/MD`: `vcruntime140.dll`, `vcruntime140_1.dll`, `msvcp140.dll`; the Universal CRT is part of Windows 10+
but older systems need the redistributable) into the deps folder. Then run the ADR 0016 checklist on the PC, with
`DRINGG_REQUIRE_CORE=1` and `DRINGG_CORE_LIB=<absolute path of dringg.dll>`:

```bat
set CGO_ENABLED=0
go test -count=1 ./internal/dgcore ./internal/engine        REM checklist 3 (and 5: run again from another folder)
REM checklist 4: the 100-cycle create/destroy test is part of the dgcore run above (about 100 s); watch handles and threads in Process Explorer meanwhile
```

Checklist items 1, 2 (`dumpbin`, on a machine without dev tools), 6 to 11 (exit with and without `Destroy`, a real window, trust
bundle from the store, a root disabled for server authentication, DNS servers, SRV lookup) are interactive or need the app and are
listed with their expected results in ADR 0016. Nothing of the checklist is executed yet.

## Linux (compiles only)

```sh
DRINGG_CORE_SO_AMD64=/path/to/amd64/libdringg.so \
DRINGG_CORE_SO_ARM64=/path/to/arm64/libdringg.so \
DRINGG_CORE_DEPS_DIR_AMD64=/path/to/folder/with/dependent/so/files \   # optional
  make package-linux
```

The library is validated: ELF `ET_DYN`, machine type, every `dg_*` function in the dynamic symbol table, NEEDED and RUNPATH are
reported, and an absolute RUNPATH/RPATH (a build tree) is a failure; the layout
(`dist/linux-<arch>/dringgphone-dev-<version>-linux-<arch>/`, plus `dist/dringgphone-dev-<version>-linux-<arch>.tar.gz`):

```
dringgphone                                   executable (Go, cgo off; only libc, libdl, libpthread are NEEDED)
lib/libdringg.so (+ dependent *.so*)          found first by internal/dgcore
share/applications/org.dringg.phone.mygo.dev.desktop     from packaging/linux/*.desktop.in, no MimeType
share/icons/hicolor/{256x256,512x512}/apps/org.dringg.phone.mygo.dev.png     (the sizes MyGo's staging renders)
icon.png, sounds/, DEV-PACKAGE.txt
```

The `.desktop` file carries the development id (`X-Dringg-AppId`, the key `internal/platform/desktopfile` uses to own its entries)
and `StartupWMClass=dringgphone`: MyGo's GTK window class and Wayland app id are the executable's base name (MyGo's own entry
writer; confirmed by review from MyGo's sources). It is not installed by anything: replace `Exec=dringgphone` by the absolute path
(double-quoted when it contains a space or another reserved character, as the template's comment says) and copy the file and
icons into `~/.local/share` yourself. `lib/libdringg.so` needs `RUNPATH $ORIGIN` if it has dependencies in `lib/`
(`readelf -d`; `patchelf --set-rpath '$ORIGIN'`). The Linux `.so` target is not built yet (ADR 0016: PJSIP must be built `-fPIC`;
`build-core.sh` refuses Linux). mygo also writes a tar.gz, deb, rpm and PKGBUILD into `dist/.stage/linux-<arch>/`; they are not
part of this package and are unsigned.

Deviations from `desktopfile.HandlerEntry`: `Name=Dringg Phone Dev` (it writes `Dringg Phone (<id>)`), no `MimeType`, `Exec` without
`--open-link %u`. `HandlerEntry` writes `StartupWMClass=<executable base name>`, because MyGo's GTK window class is the executable's
name; the difference is intentional.

## What `make package-check` verifies (read-only; `DRINGG_CHECK_APP=<bundle>` checks one bundle elsewhere)

macOS bundle: valid `Info.plist`; `CFBundleIdentifier` is the dev id and neither production id; `CFBundleDisplayName`,
`CFBundleName` (at most 15 characters); `NSMicrophoneUsageDescription` non-empty and containing the display name (also in the EN/FR
strings); `LSMinimumSystemVersion`; no `CFBundleURLTypes`; `codesign -dv`: `Signature=adhoc`, identifier = dev id, no Authority/Team;
`codesign --verify --deep --strict`; for the app and every Mach-O file: **no hardened-runtime flag and no entitlements** (especially
`disable-library-validation`); for **every Mach-O file in the bundle**: each dependency and rpath resolved (`@rpath`,
`@loader_path`, `@executable_path`), no `..`, no absolute path, existing and inside `Contents/Frameworks`, no web view framework,
and `minos` not above `LSMinimumSystemVersion`; no `/Users/x`, `/home/x`, `C:\Users\` path or PEM private key / cloud key in any file,
binaries included (`grep -a`); the quarantine attribute warns. Windows and Linux (executables in `.stage`, or layouts): machine
type, GUI subsystem, imported/NEEDED libraries, the core library beside the executable, desktop entry and icons; a missing file is
a FAILED line and later checks still run. Build stamps (version, commit, state of the folder) written at build time warn when a
bundle or staged executable is older than the tree. Always: `scripts/check-no-web.sh`.

The binary linkage check is weak evidence on its own: these are no-cgo (purego) binaries, so they import almost nothing. MyGo loads
WebKitGTK (Linux, `internal/linux/ffi.go` `webKit()`, "the first time a window shows a web page") and WebView2 lazily by name, and the
binaries contain those names as strings (compiled-in framework code, unused by this app; the WebView2 loading code was not read in
detail). The real guards are `scripts/check-no-web.sh` and `internal/noweb`, which `package-check` and `make check` run.

## Owner decision: paths inside the core library

`package-check` passes with 1 warning and fails with `DRINGG_CHECK_STRICT_PATHS=1`: the embedded `libdringg.dylib` holds strings with
the builder's home directory (4 source-file paths from `__FILE__`, and 8 OpenSSL strings: `OPENSSLDIR`, `ENGINESDIR`, `MODULESDIR`
and the derived `ssl/certs`, `ssl/cert.pem` paths). They are not secrets. The OpenSSL ones are harmless today (the core builds with
no module/DSO loading and those directories do not exist), but a distribution build should (outside this lot, e.g.
`scripts/build-deps-apple.sh`) configure OpenSSL with a neutral `--prefix` / `--openssldir` and `no-autoload-config`, and compile the
core with `-ffile-prefix-map=<repo>=.` for the four `__FILE__` strings.

## Self-update releases (latest: v0.4.0, macOS and Windows; 2026-12-01)

The app side is described in `conventions.md`, "Updates". The feed is configured in `mygo.release.json` (never in `mygo.json`:
the Dev profile stays without updates):

```json
"updates": { "publicKey": "<the owner's mygo-update.pub>", "github": "keytrap-x86/DringgPhone" }
```

- The key pair is the owner's (`go tool mygo keygen`, 2026-11-30), kept in `mygo/update-keys` of the user configuration
  folder, outside the repository. Only the public key is in the profile. The secret key (`mygo-update.key`) signs every update:
  it stays out of the repository, the logs, the receipts and the release folders, and needs a backup (a password manager):
  copies built with this public key accept no update signed with another key. Never add `updates.privateKey`.
- The feed repository is `keytrap-x86/DringgPhone`, made public by the owner on 2026-11-30. Installed copies fetch the manifest
  and the archive without credentials, and the feed is linked into every shipped executable, so the repository must stay
  public and keep its name.
- The first production build with this profile is 0.2.0 (2026-11-30, `build/desktop-mygo/dist/production-0.2.0-20261130`,
  macOS arm64 and Intel, with update files), published on the owner's instruction as the GitHub release `v0.2.0`, the
  repository's latest release. The 0.1.0 packages predate the profile and never update.
- 0.3.0 (2026-12-01, `production-0.3.0-20261201` for macOS arm64 and Intel, `release-0.3.0-20261201` on the Windows PC) was
  published on the owner's instruction as the GitHub release `v0.3.0`: created as a draft, archives first, the three manifests
  last, then published as latest; each `latest/download/update-<target>.json` was then read back (0.3.0, archive reachable).
  It is the first release that 0.2.0 copies can update to; no update of an installed copy has been observed.
- 0.3.1 (2026-12-01, `production-0.3.1-20261201` for macOS arm64 and Intel, `release-0.3.1-20261201` on the Windows PC,
  both from commit `75f76c4`) was published the same way as the GitHub release `v0.3.1`, the repository's latest, and each
  `latest/download/update-<target>.json` was read back (0.3.1, archive and both Windows deltas reachable with the listed
  sizes). The core was unchanged since 0.3.0, so both macOS core libraries were reused. The Windows build ran with
  `DRINGG_GO_ONLINE=1` because 0.3.1 adds the `go-mp3` module, and wrote two deltas (from 0.3.0 and from 0.2.0), both
  uploaded. No update of an installed copy has been observed.
- 0.4.0 (2026-12-01, `production-0.4.0-20261201` for macOS arm64 and Intel, `release-0.4.0-20261201` on the Windows PC,
  both from commit `e97e3ae` on the branch `feat/move-to-device-and-pickup`, before that branch was merged) was published the
  same way as the GitHub release `v0.4.0`, the repository's latest, and each `latest/download/update-<target>.json` was read
  back (0.4.0, archive and the three Windows deltas reachable with the listed sizes). The core changed (contact presence
  states), so both macOS core libraries and the Windows core were rebuilt. The Windows build wrote three deltas (from 0.3.1,
  0.3.0 and 0.2.0), all uploaded. No update of an installed copy has been observed.
- 0.5.0 (2026-12-02, `production-0.5.0-20261202` for macOS arm64 and Intel, `release-0.5.0-20261202` on the Windows PC,
  both from commit `49983fe` on the branch `feat/move-to-device-and-pickup`, before that branch was merged) was published the
  same way as the GitHub release `v0.5.0`, the repository's latest, and each `latest/download/update-<target>.json` was read
  back (0.5.0, archive and the three Windows deltas reachable with the listed sizes). The core was unchanged since 0.4.0, so
  both macOS core libraries were reused. The Windows build wrote three deltas (from 0.4.0, 0.3.1 and 0.3.0; none from 0.2.0
  any more, those copies download the whole archive), all uploaded; the archive and the deltas were also verified on the Mac
  against the profile's public key. The Windows manifest carries no release notes (`release-windows.ps1` reads no changelog).
  It is the first release that updates at launch. No update of an installed copy has been observed.
- 0.6.0 (2026-12-04, `production-0.6.0-20261204` for the three targets, built by `pnpm release:desktop` from commit
  `4ea7783` on the branch `feat/key-tones`, before that branch was merged; the Windows files in the local VM, not on the
  Windows PC) was published the same way as the GitHub release `v0.6.0`, the repository's latest, and each
  `latest/download/update-<target>.json` was read back (0.6.0, archive and the three Windows deltas reachable with the listed
  sizes; the two macOS manifests identical to the local files). Both notary verdicts Accepted; signature, stapled ticket and
  Gatekeeper checked on the extracted archives. The Windows build wrote three deltas (from 0.5.0, 0.4.0 and 0.3.1). The macOS
  manifests carry release notes (`DRINGG_UPDATE_CHANGELOG` needs a `## <version>` section, or the update-files step fails
  after the apps are notarized; rerun that step alone); the Windows one carries none. No build was launched before the
  publication and no update of an installed copy has been observed.
- 0.6.1 (2026-12-04, `production-0.6.1-20261204` for the three targets, built by `pnpm release:desktop` from commit
  `b948ed8` on the branch `release/0.6.1`, the Windows files in the local VM) was published on 2026-12-05 as the GitHub
  release `v0.6.1`, the repository's latest: created as a draft with the archives, the manifests added last, then published.
  Each `latest/download/update-<target>.json` was read back identical to the local file, and every archive and Windows delta
  (from 0.6.0, 0.5.0 and 0.4.0) it lists answered with the listed size. Both notary verdicts Accepted; signature, stapled
  ticket and Gatekeeper checked on the extracted archives. No build was launched before the publication and no update of an
  installed copy has been observed.
- 0.7.0 (2026-12-06, `production-0.7.0-20261206` for the three targets, built from commit `8313b65` on the branch
  `release/0.7.0`; macOS via `pnpm release:desktop`, Windows in the local VM `winbuild-arm`) was published on 2026-12-06 as
  the GitHub release `v0.7.0`, the repository's latest: created as a draft with the archives/installers/deltas, the three
  manifests added last, then published. Each `latest/download/update-<target>.json` was read back identical to the local
  file, and every archive and Windows delta (from 0.6.1, 0.6.0 and 0.5.0) it lists answered HTTP 200 with the listed size.
  Both macOS notary verdicts Accepted; signature, stapled ticket and Gatekeeper checked on the extracted archives; all three
  targets verified locally against `mygo.release.json`'s public key. No build was launched before the publication and no
  update of an installed copy has been observed.
- The Windows manifest of a second and later version lists a delta (`deltas[].url`,
  `dringgphone-mygo-<from>-to-<version>-windows-amd64.delta`). `release-windows.ps1` does not copy that file to the
  distribution folder yet: for 0.3.0 and 0.3.1 it was taken from MyGo's `release-work/<id>/output/windows-amd64/` and uploaded with the
  archives. MyGo downloads the whole archive when a delta fails. The delta has only MyGo's own checks behind it.
- The Intel core of 0.3.0 was built with `build-core.sh`'s arguments for the `macos-x86_64` slice
  (`-DCMAKE_OSX_ARCHITECTURES=x86_64`) into `build/desktop-mygo/core-macos-x86_64`, the default `package-macos-release` reads.

Owner decision (2026-11-30): plain `v` tags, no `tagPrefix`. The app's releases are tagged `v<version>` and copies read
`https://github.com/keytrap-x86/DringgPhone/releases/latest/download/update-darwin-<arch>.json`. Consequence to respect: the
repository's LATEST release must always be a Go/MyGo desktop release carrying every target's manifest. A release of another
app of this repository (Android, the native macOS app) must be published as a prerelease or with `--latest=false`, or every
installed copy's update check fails until the next desktop release. Never add `updates.privateKey`.

**How a macOS release gets its update files.** `mygo build` would archive the bundle it built itself (ad hoc, no core
library, no ticket), so it is never given the signing key:

1. `make package-macos-release` (unchanged steps). It now runs `mygo build` with `MYGO_UPDATER_PRIVATE_KEY` removed from the
   environment, refuses a profile with `updates.privateKey`, and refuses a stage in which `mygo build` wrote update files.
2. `make finalize-macos-release` (unchanged steps). `verify-production-metadata.py` now includes the feed and public key of
   a profile with `updates` in the relink it compares with the delivered executable: the proof establishes which feed and key
   that executable trusts.
3. `make update-files-macos-release` (`scripts/update-files-macos-release.sh`, same `DRINGG_RELEASE_SUBDIR`, the key in
   `MYGO_UPDATER_PRIVATE_KEY` or the file `DRINGG_UPDATE_KEY_FILE` names, optional `DRINGG_UPDATE_CHANGELOG`). It requires the
   finalize receipt, the proof of this profile's key and an unchanged, stapled bundle; `cmd/updatefiles` then writes
   `updates-<arch>/dringgphone-mygo-<version>-darwin-<arch>.tar.gz` and `update-darwin-<arch>.json`. The archive is verified
   with the public key alone, extracted, compared with the delivered bundle (bytes, modes, links) and the extracted copy passes
   `codesign`, `stapler validate` and Gatekeeper; `UPDATE-VALIDATION-<arch>.json` records it. Existing files are never replaced.
4. Publishing is a separate, separately authorized step: a release tagged `v<version>` in the feed repository with the
   archive, then the manifest LAST (a manifest whose archive is missing breaks every check). Nothing here uploads.

**Format and its guard.** `internal/updatefiles` writes MyGo v0.10.0's format (gzip tar of the single `.app`, Ed25519
signature of the archive's SHA-256, six-field JSON manifest), read from `cmd/mygo/updates.go` and `internal/update`.
`make check-update-files` (part of `make check`) gives its output to an unchanged copy of the pinned MyGo reader source in a
throwaway module (the package cannot be imported, and Go refuses a test overlay inside the module cache): manifest decoding,
key, signature, extraction, modes and links. Re-run it after every MyGo upgrade.

**What a release must respect.**
- Installed 0.1.0 copies have no feed linked in: they never update. The first build made with `updates` is installed by hand;
  only a LATER release with a higher version reaches it.
- Each release carries the archive and the manifest of every shipped target (`darwin-arm64`, `darwin-amd64` and, since
  the Windows files joined `v0.2.0` on 2026-12-01, `windows-amd64`): a copy reads
  only its own `update-<target>.json` from the latest release, and a missing one fails that platform's checks.
- A copy can update only where it can write next to its bundle (`/Applications` for an administrator, `~/Applications`). The
  production entitlements (`packaging/macos/DringgPhone.entitlements`: audio input only, no App Sandbox) do not prevent it.
- Observed on 2026-11-30 in the agent's environment: the relink of `verify-production-metadata.py` (`GOSUMDB=off`) was refused
  while the installed Go was 1.26.4 and 1.27.4 came from the module cache ("checksum database disabled"). It passed with the
  cached 1.27.4 toolchain's `bin` first on `PATH`; the 0.2.0 finalize runs on this Mac were made that way.

**Windows (2026-12-01; built once on the owner's PC, exit 0, with `makensis` v3.11; the installer and an update have NOT been run).** Owner decisions: the updatable Windows form is MyGo's
per-user installer, and the update files are signed on the Windows PC. `release-windows.ps1` (`pnpm release:desktop:mygo`) now:

- requires the key: `DRINGG_UPDATE_KEY_FILE` (the path of a copy of `mygo-update.key`) or `MYGO_UPDATER_PRIVATE_KEY`. The key
  is put in the environment for the one `mygo build` command and appears in no receipt. Copying the key to the PC is the
  owner's action; it then lives on two machines.
- builds WITH the installer and the update files. On Windows nothing modifies the executable after `mygo build`, so MyGo's own
  files describe the delivered one. NSIS: an installed `makensis`, else `mygo build` downloads the official NSIS 3.13 once
  (checked against its SHA-256, kept in `%LOCALAPPDATA%\mygo`).
- writes the project profile WITHOUT `urlSchemes` (and with `updates`). MyGo's installer would otherwise write
  `HKCU\Software\Classes\sip`, `sips` and `tel` at install and delete them at uninstall, whatever another softphone had put
  there; the app registers call links only on the user's action, under its own ProgID, and reads links from its own command
  line on Windows.
- verifies before anything is copied out: the manifest names this version and the `v<version>` archive URL; `cmd/updatefiles
  -verify` checks the signature with the PUBLIC key; the extracted archive holds exactly the entries of `.mygo-files` plus the
  list, each file byte for byte the built one, and the executable is the one whose imports, exports and metadata were checked.
- copies to the distribution folder, beside the portable `dringgphone-<version>-windows-amd64.exe` as before:
  `dringgphone-mygo-setup-<version>-amd64.exe` (the installer: `%LOCALAPPDATA%\Programs`, no administrator rights, Start menu
  shortcut, uninstaller), `dringgphone-mygo-<version>-windows-amd64.tar.gz` and `update-windows-amd64.json`. The release on
  GitHub then needs the archive and the manifest too (manifest last); the installer and the portable EXE are for people.

Which copy updates: only the INSTALLED one. `updates.go` (`installedCopy`) lets a Windows copy update only when its own file
name is in the `.mygo-files` list beside it, which the installer writes. The portable EXE has the feed linked in (it is the
same executable) but says "This copy of the app does not update itself": MyGo's Windows updater replaces the files of the
executable's folder and restarts the same file name, which for a portable EXE in Downloads would add a second executable and
keep restarting the old one.

Executed for Windows, all on macOS: the pure rule's test; a cross-build (`mygo build -platform windows/amd64`, cgo off, a
throwaway key, no installer) whose archive holds `DringgPhone.exe`, `icon.png`, `sounds/` and `.mygo-files` and whose manifest
`cmd/updatefiles -verify` accepts; the script's profile snippet and archive-check block run alone with PowerShell 7 against that
stage (accepts it, refuses a changed file and an extra file). NOT executed: the script on Windows, NSIS and the installer (the
Mac's Homebrew `makensis` 3.12 aborts with `std::bad_alloc` even on a three-line script, so the tool is broken here, which says
nothing about MyGo's installer script), an install, an uninstall, an update of an installed copy. The uninstaller
does not remove the call-link ProgID the app may have registered on the user's request.

What the installer creates (read from MyGo's `cmd/mygo/nsis.go`, not observed): the folder `%LOCALAPPDATA%\Programs\DringgPhone`
with the app's files, `.mygo-files` and `Uninstall.exe`; the uninstall entry `HKCU\...\Uninstall\org.dringg.phone.mygo`; a Start
menu shortcut and, if the user keeps the box ticked, a desktop shortcut, both named `Dringg Phone.lnk`. The folder and the
registry key are this app's own. The shortcut NAME is also what the Tauri Windows installer uses (`productName` "Dringg
Phone"): on a PC with both installed, one installer replaces the other's shortcut and one uninstaller removes it. Not changed
here (it would rename the production app on Windows); an owner decision if both are ever installed side by side.

**Limits.** No delta updates for macOS (every update downloads the whole archive, about 13.6 MB for arm64). Windows deltas
are MyGo's own and start with the second published Windows version. Linux has no update files step.

## Remaining platform release work

The macOS production identity/profile and Developer ID/notarization workflow are implemented above; release identity
no longer blocks startup. The standalone Windows release also has its own verified production profile and static
delivery path. Dev configuration is preserved; `release-macos.sh` signs the Dev app and does not replace the separate
production macOS targets. Linux production metadata/packages/signatures, core prefix-mapped build paths and actual
platform GUI/provider/hardware verification remain separate work. Windows Authenticode remains open; no installer
was requested for the portable EXE. 

## Unverified

* The macOS app GUI was **never launched** by this lot: microphone/TCC behavior, menu-bar/Dock names, ordinary application
  library lookup and data/keychain paths remain unobserved. Gatekeeper assessment/tickets passed on the build Mac;
  opening a quarantined copy on another Mac remains a separate check.
* `App.Name()` from `CFBundleDisplayName` is read in MyGo's source, not observed; which of `CFBundleName` / `CFBundleDisplayName`
  MyGo's menu bar shows is unconfirmed; the French `InfoPlist.strings` override by system language is unconfirmed.
* x86_64 macOS: core/app were cross-built on Apple Silicon and seven exact signed-core headless tests passed under Rosetta.
  No physical Intel Mac or hardened GUI/microphone run was executed. ARM64 and Intel notarization/Gatekeeper checks are
  recorded above; acceptance on the build Mac is separate from opening a quarantined copy on another Mac.
* Windows/Linux executables cross-compiled on a Mac were only inspected; the Bash DLL/`.so`
  validators have had no real core-library input. 
  Neither cross-compilation nor package inspection proves Windows/Linux GUI, provider, audio or native loader runtime behavior.
* `shellcheck` is not installed here: the scripts are `bash -n` clean and `set -euo pipefail` (the checker turns `-e` off on purpose
  to report every failure), not shellcheck-verified.
