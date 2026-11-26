# Packaging the development build

Status: 2026-11-26. One code base, one script per OS, DEVELOPMENT packages only. Output goes to
`build/desktop-mygo/dist/` at the repository root (git-ignored through the root `/build/` rule; `git check-ignore` confirms
it). Run everything from `apps/desktop-mygo`.

What these scripts never do: launch the app, install into `/Applications`, `~/Applications` or a LaunchAgent, register a URL
handler (`lsregister`, `xdg-mime`, registry), use a Developer ID or any distribution identity, notarize, sign an installer,
upload, or reach the network (the Go toolchain works from its module cache, `GOPROXY=off`). Deletions are confined to
`build/desktop-mygo/dist` (`safe_rm` in `scripts/package-lib.sh`).

| Target | Script | Produces | Status on this Mac (2026-11-26) |
|---|---|---|---|
| `make package-macos` | `scripts/package-macos.sh [arm64\|amd64]` | `dist/macos-arm64/Dringg Phone Dev.app` | built, signature and linkage verified, **never launched** |
| `make package-windows` | `scripts/package-windows.sh [amd64\|arm64 ...]` | exe in `dist/.stage`, then `dist/windows-<arch>/DringgPhoneDev/` + zip | exe **compiled, not executed**; layout needs the DLL (input) |
| `make package-linux` | `scripts/package-linux.sh [amd64\|arm64 ...]` | executable in `dist/.stage`, then `dist/linux-<arch>/dringgphone-dev-<v>-linux-<arch>/` + tar.gz | executable **compiled, not executed**; layout needs the `.so` (input) |
| `make package-check` | `scripts/package-check.sh` | nothing (static verification) | macOS bundle verified; Windows/Linux executables inspected statically |

The Windows and Linux scripts exit with status 3 when the core library input is missing (make shows it as `Error 3`, exit status 2).

`make package-macos ARCH=amd64`, `make package-windows WINARCH=amd64` and `make package-linux LINUXARCH=arm64` select one
architecture; without them macOS builds arm64, Windows and Linux both architectures.

## Identity and names (one source: `mygo.json`)

* Bundle / app id `org.dringg.phone.mygo.dev` (`platform.MyGoDevAppID`; a test pins it to `mygo.json` `identifier`). Never
  `org.dringg.phone` (native macOS app) or `org.dringg.phone.desktop` (old desktop app). `package-check` fails on either.
* Display name "Dringg Phone Dev" (macOS `CFBundleName`/`CFBundleDisplayName` through `macos.infoPlist`, Windows
  `windows.displayName`, Linux `.desktop` `Name=`). The `mygo.json` `name` stays `DringgPhone` (it is the executable and
  slug). MyGo's `App.Name()`: on macOS it reads the bundle's `CFBundleDisplayName`, then `CFBundleName` (MyGo
  `internal/darwin/app.go`), i.e. "Dringg Phone Dev"; on Windows and Linux it is the `name` linked in by `mygo build`
  (`packageName`), i.e. "DringgPhone", so a string that comes from `App.Name()` says "DringgPhone" there (the window
  title and the app's own texts use the `appName` constant; the Windows version info and the `.desktop` file use the
  display name). The data folders are pinned by `paths.go` regardless. The macOS bundle is renamed to
  `Dringg Phone Dev.app` when it is copied out of the MyGo staging folder. The older
  `scripts/build-{macos,windows,linux}.sh` are now thin wrappers around the `package-*.sh` scripts.
* No URL scheme: `mygo.json` has no `urlSchemes` (macOS `CFBundleURLTypes`, Linux `MimeType`) and the Linux `.desktop`
  has no `MimeType`. A release build adds `urlSchemes` (`sip`, `sips`, `tel` as decided) and the release identity.
  `package-check` fails if `urlSchemes` appears in `mygo.json` or `CFBundleURLTypes` in the bundle.
* Data (read from `internal/app/storage.go` and `AppIdentity.DataFolderName`, not run): macOS
  `~/Library/Application Support/DringgPhoneDesktop.mygo.dev`, `~/Library/Caches/DringgPhoneDesktop.mygo.dev`,
  `~/Library/Logs/DringgPhoneDesktop.mygo.dev`; credential service `org.dringg.phone.mygo.dev.sip`; never the production
  folders (the code refuses them). `DRINGG_DATA_DIR` redirects them.

## Run-time library lookup (`internal/dgcore`, `DefaultPath`)

The core is loaded without cgo through purego (ADR 0016). `DRINGG_CORE_LIB` wins when set; otherwise the first existing file of:

| OS | Candidates (relative to the executable's folder) |
|---|---|
| macOS | `../Frameworks/libdringg.dylib` (inside the `.app`), then `libdringg.dylib` beside the executable |
| Linux | `lib/libdringg.so`, `../lib/libdringg.so` (executable in `bin/`), then `libdringg.so` beside it |
| Windows | `dringg.dll` beside the executable |

When none exists the first candidate is the one `Load` reports. Tests: `internal/dgcore/path_test.go` (pure, loads nothing).
Libraries the core itself needs are resolved by the OS loader from the library's own location: macOS `@rpath` names
inside `Contents/Frameworks` (the script gives the library the rpath `@loader_path` and removes the build-tree rpath),
Linux `RUNPATH` `$ORIGIN` of the `.so`, Windows the folder of the DLL (the standard DLL search starts at the application
folder, which is where `dringg.dll` and its DLLs sit).

## macOS (arm64 executed here; x86_64 not attempted)

Input: `build/desktop-mygo/core-macos-aarch64/libdringg.dylib` (or `DRINGG_CORE_LIB`), built by `make core`
(`scripts/build-core.sh`, which needs the pinned PJSIP/OpenSSL/Opus install under `third_party/install/macos-arm64`).
`amd64` expects `build/desktop-mygo/core-macos-x86_64/libdringg.dylib` (or `DRINGG_CORE_LIB_AMD64`); `build-core.sh` only
wires arm64, so that path stops with "core library missing" (status 3).

```sh
cd apps/desktop-mygo
make core              # only when libdringg.dylib is missing
make package-macos     # arm64
make package-check     # static verification, exit 0 expected
```

What `package-macos.sh` does: `mygo build -platform darwin/arm64 -sign - -skip-dmg -skip-notarize` (cgo off, ad hoc) into
`dist/.stage`; copies the bundle to `dist/macos-arm64/Dringg Phone Dev.app`; copies the core into `Contents/Frameworks` with
install name `@rpath/libdringg.dylib`, deletes absolute rpaths, adds `@loader_path`, and would copy and rewrite any
non-system dependency (the current core has none: `otool -L` lists only `/usr/lib` and `/System` libraries; OpenSSL, Opus and
PJSIP are linked statically); signs the library then the bundle ad hoc (`codesign --sign - --force`, no hardened runtime, no
entitlements: a non-sandboxed, non-hardened app needs none to ask for the microphone, only the
`NSMicrophoneUsageDescription` text below); verifies with `codesign --verify --deep --strict`.

Info.plist (from `mygo.json` `macos.infoPlist`, plus MyGo's own keys): `CFBundleIdentifier`, `CFBundleName`,
`CFBundleDisplayName`, `LSMinimumSystemVersion` 14.0, `NSMicrophoneUsageDescription`, `CFBundleDevelopmentRegion` en,
`CFBundleLocalizations` en/fr. `resources/darwin/{en,fr}.lproj/InfoPlist.strings` (copied by MyGo into
`Contents/Resources`) hold the English and French microphone text and display name.

The owner launches it (the scripts never do):

```sh
open "build/desktop-mygo/dist/macos-arm64/Dringg Phone Dev.app"
```

A first launch of an ad hoc signed app from the Mac that built it is normally not blocked; if Gatekeeper blocks it,
right-click, Open, once. Checklist, six things to look at:

1. The microphone prompt (first call or audio test) shows the text "Dringg Phone Dev uses the microphone ..." (French
   when the system language is French) and names "Dringg Phone Dev".
2. The menu bar and the Dock show "Dringg Phone Dev" (not "Dringg Phone" or "DringgPhone"); the window title is the app's
   own `appName` text and may not say "Dev".
3. Data appears in `~/Library/Application Support/DringgPhoneDesktop.mygo.dev` (and the matching Caches/Logs folders), and
   any keychain entry is named `org.dringg.phone.mygo.dev.sip` (expected from the code, not verified).
4. Nothing changes in `~/Library/Application Support/DringgPhone*` or in the production apps' keychain items.
5. `codesign -dv "<bundle>"` reports `Signature=adhoc`; `open` does not register `sip:`/`tel:` links (System Settings
   shows no new default handler).
6. Quitting leaves no process behind (Activity Monitor: no "DringgPhone").

## Windows (compiled, not executed)

```sh
DRINGG_CORE_DLL_AMD64=/path/to/amd64/dringg.dll \
DRINGG_CORE_DLL_ARM64=/path/to/arm64/dringg.dll \
DRINGG_CORE_DEPS_DIR_AMD64=/path/to/folder/with/dependent/dlls \   # optional
  make package-windows
```

`mygo build -platform windows/<arch>` (cgo off) produces `DringgPhone.exe` with the GUI subsystem (`-H=windowsgui`: no
console window; verified in the PE header by the script) and the icon, version info and manifest embedded by MyGo from
`mygo.json` (`icon`, `version`, `windows.displayName`); MyGo writes `mygo_windows_<arch>.syso` into the module
folder while it builds (git-ignored). Then the script checks that the DLL is a PE of the same machine type, and lays out:

```
dist/windows-<arch>/DringgPhoneDev/{DringgPhone.exe, dringg.dll, <dependent *.dll>, icon.png, sounds/, .mygo-files, DEV-PACKAGE.txt}
dist/dringgphone-dev-<version>-windows-<arch>.zip
```

Without the DLL the executable is still built (`dist/.stage/windows-<arch>/windows-<arch>/DringgPhone.exe`) and the script
exits 3 with "core library missing: dringg.dll ...". No installer (`-skip-installer`), no Authenticode signature: Windows
SmartScreen warns on the unsigned exe. This was tested here with deliberately fake DLL files (a wrong machine type and a
non-PE file are refused; a PE stub produced a layout and zip, which were then deleted): a stub is not a package.

Building the DLL on the Windows PC (ADR 0016, "Windows checklist"): from a clone of the repository, with Visual Studio
(MSVC), CMake and Ninja, and OpenSSL, Opus and PJSIP built for the same architecture with `/MD`:

```bat
cmake -S . -B build\core-win -G Ninja -DCMAKE_BUILD_TYPE=Release -DDRINGG_BUILD_TESTS=OFF ^
      -DDRINGG_BUILD_DESKTOP_SHARED=ON -DDRINGG_PJSIP_PREFIX=<pjsip prefix>
cmake --build build\core-win --target dringg_desktop_shared
dumpbin /exports build\core-win\core\dringg.dll      REM the 38 dg_* functions
dumpbin /dependents build\core-win\core\dringg.dll   REM every DLL must resolve on a clean machine
```

(`build-core.sh` does not build Windows; the OpenSSL/Opus/PJSIP Windows builds are not scripted in this repository. Copy
what `dumpbin /dependents` names that is not a system DLL into `DRINGG_CORE_DEPS_DIR_<ARCH>`.) Then copy the DLL to the Mac,
or build the package on the PC with Git Bash and Go. Nothing of the Windows checklist is executed yet.

## Linux (compiled, not executed)

```sh
DRINGG_CORE_SO_AMD64=/path/to/amd64/libdringg.so \
DRINGG_CORE_SO_ARM64=/path/to/arm64/libdringg.so \
DRINGG_CORE_DEPS_DIR_AMD64=/path/to/folder/with/dependent/so/files \   # optional
  make package-linux
```

Layout (`dist/linux-<arch>/dringgphone-dev-<version>-linux-<arch>/`, plus `dist/dringgphone-dev-<version>-linux-<arch>.tar.gz`):

```
dringgphone                                   executable (Go, cgo off; only libc, libdl, libpthread are NEEDED)
lib/libdringg.so (+ dependent *.so*)          found first by internal/dgcore
share/applications/org.dringg.phone.mygo.dev.desktop     from packaging/linux/*.desktop.in, no MimeType
share/icons/hicolor/1024x1024/apps/org.dringg.phone.mygo.dev.png
icon.png, sounds/, DEV-PACKAGE.txt
```

The `.desktop` file carries the development id (`X-Dringg-AppId`, the key `internal/platform/desktopfile` uses to own its
entries) and `StartupWMClass=dringgphone` (MyGo's GTK window class is the executable's file name, per MyGo's own entry
writer; `desktopfile.HandlerEntry` uses the app id there instead, a difference to settle on Linux). Other deviations from
`desktopfile.HandlerEntry`: `Name=Dringg Phone Dev` (it writes `Dringg Phone (<id>)`), no `MimeType`, `Exec` without `--open-link %u`. It is not installed by anything: edit `Exec=` to the absolute path and copy it, with the icon, into
`~/.local/share` yourself. `lib/libdringg.so` must carry `RUNPATH $ORIGIN` if it has dependencies in `lib/`
(`readelf -d`; `patchelf --set-rpath '$ORIGIN'`). The Linux `.so` target is not built yet (ADR 0016: PJSIP must be built
`-fPIC`; `build-core.sh` refuses Linux), so this input does not exist today. mygo also writes a tar.gz, deb, rpm and
PKGBUILD into `dist/.stage/linux-<arch>/`; they are not part of this package and are unsigned.

## What `make package-check` verifies

macOS bundle: valid `Info.plist`; `CFBundleIdentifier` is `org.dringg.phone.mygo.dev` and neither production id; display
name; `NSMicrophoneUsageDescription` and the EN/FR strings; `LSMinimumSystemVersion`; no `CFBundleURLTypes`; `codesign -dv`
shows `Signature=adhoc`, identifier = dev id, no Authority/Team; `codesign --verify --deep --strict`; `otool -L` and
`LC_RPATH` of the executable and every embedded library (system or `@rpath` names that exist in `Contents/Frameworks`;
no absolute, Homebrew or build-tree path; no web view framework); no home-directory path or key material in the bundle.
Windows and Linux (executables in `.stage`, or layouts): machine type, GUI subsystem, imported/NEEDED libraries (no
WebView2/WebKit), the core library beside the executable, desktop entry without `MimeType`. Always:
`scripts/check-no-web.sh` (sources and dependency graph).

The binary linkage check is weak evidence, stated plainly: these are no-cgo (purego) binaries, so they import almost nothing
(`kernel32.dll` on Windows; libc/libdl/libpthread on Linux; four system libraries on macOS) and an import table could not show a
web view anyway. MyGo loads WebKitGTK (Linux, `internal/linux/ffi.go` `webKit()`: "the first time a window shows a web page") and
WebView2 (`WebView2Loader.dll`, `internal/webview2`; not read in detail) lazily, by name, and the binaries contain those names as
strings (compiled-in framework code, unused by this app). The real guards are `scripts/check-no-web.sh` and `internal/noweb`
(no window without native `Content`, no web view API), which `package-check` and `make check` run.

Known warning: the core library embeds compile-time absolute paths of the build tree (source file names in assertions and
OpenSSL's `OPENSSLDIR`/`ENGINESDIR`/`MODULESDIR`, 12 strings containing the user's home directory). They are not secrets,
but they leak the builder's user name and OpenSSL would look for its configuration there. Fix in the core build (`-ffile-prefix-map`,
`--openssldir`), which is outside this lot; `DRINGG_CHECK_STRICT_PATHS=1 make package-check` turns the warning into a failure.

## Owner decision: user paths inside the core library

`package-check` passes with 1 warning and fails with `DRINGG_CHECK_STRICT_PATHS=1`: the embedded `libdringg.dylib` holds 12
strings with the builder's home directory (compile-time source paths and OpenSSL's built-in directories from the prebuilt
OpenSSL under `third_party/install`). Reaching zero needs a core/OpenSSL rebuild with path mapping, outside this lot and not done.

## What a release build would additionally need (not done; the release build refuses to start)

* The release identity decision (`platform.ReleaseBuild`, build tag `release`; a release build currently refuses to start and this lot does not change that).
* `mygo.json` for release: final `identifier` and `name`, `urlSchemes` (`sip`, `sips`, `tel`), no development display name.
* Distribution signing with the same identity for the app and the core library (hardened runtime, library validation,
  entitlements `com.apple.security.device.audio-input`), notarization and stapling, DMG; Windows Authenticode and an installer;
  Linux packages and signatures. None of these identities is used or available to these scripts.
* A core built with prefix-mapped paths, and for Windows/Linux the real DLL/`.so` with their dependency set.

## Unverified

* The macOS bundle was built and statically checked but **never launched**: the microphone prompt, the menu-bar name, the
  Dock name, first-launch Gatekeeper behaviour, that `dlopen` finds `Contents/Frameworks/libdringg.dylib` in the packaged
  layout, and the data/keychain folders are unconfirmed until the owner runs it.
* `App.Name()`/menu-bar title from `CFBundleDisplayName` is read in MyGo's source, not observed; whether the French
  `InfoPlist.strings` override is chosen by the system language is unconfirmed at run time.
* x86_64 macOS: no core library exists for it.
* Windows (amd64, arm64) and Linux (amd64, arm64): executables cross-compiled and inspected only; no DLL/`.so` exists,
  nothing executed; the embedded icon/version/manifest were not inspected on Windows; `StartupWMClass` and the tray/window
  class on Linux are unconfirmed.
* `shellcheck` is not installed here: the scripts are `bash -n` clean and `set -euo pipefail`, not shellcheck-verified.
