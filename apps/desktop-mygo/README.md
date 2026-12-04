# DringgPhone desktop (MyGo)

The desktop DringgPhone SIP softphone, written in Go with the [MyGo](https://github.com/egoist/mygo) native UI
framework: GPU rendering, no webview, no JavaScript. `internal/dgcore` binds the shared C++ SIP core through its C ABI
with purego, without cgo.

| Platform | State |
|---|---|
| macOS arm64 and Intel (macOS 14+) | built, signed, notarized and released |
| Windows x64 | built and released (portable EXE and per-user installer) |
| Linux amd64/arm64, Windows arm64 | compiles only; never run |

The app is at version 0.6.1 (`mygo.json`, `mygo.release.json`). Development packages load the core as a library
(`libdringg.dylib`, `dringg.dll`, `libdringg.so`); the Windows release links the core into its EXE.

## Layout

| Path | Content |
|---|---|
| `main.go`, `view.go`, `paths.go`, `updates.go`, `incoming_window.go` | entry point, root view, data folders, self-update, incoming-call window |
| `internal/app` | application wiring: boot, intents, core adapter, incoming-call UI |
| `internal/core`, `internal/dgcore`, `internal/engine`, `internal/realtime`, `internal/coretest` | core bridge and GUI-independent logic |
| `internal/kit`, `internal/tokens`, `internal/theme`, `internal/i18n` | component library, design tokens, theme, translation mechanism |
| `internal/ui` | screens: dial, calls, history, contacts, settings, shell |
| `internal/platform`, `internal/shell` | tray, notifications, autostart, call links, single instance |
| `internal/automation`, `internal/nativeautomationbridge` | native widget autopilot (nested Go module) |
| `internal/updatefiles`, `cmd/updatefiles` | writer and verifier of the signed self-update files |
| `internal/noweb` | guard that keeps web technology out of the module |
| `design/`, `resources/`, `packaging/` | design source of the tokens, embedded resources, per-platform packaging inputs |
| `scripts/` | environment, core build, packaging, release and check scripts |
| `docs/` | `conventions.md`, `ui-spec.md`, `packaging.md` |

## Prerequisites

- Go 1.27.4 (`scripts/env.sh` selects it through `GOTOOLCHAIN`). Builds use the module cache offline;
  `DRINGG_GO_ONLINE=1` opts in to downloads, `make tidy` is the online target.
- The core library. On macOS arm64, `make core` builds `libdringg.dylib` into `../../build/desktop-mygo/` from the
  pinned PJSIP, OpenSSL and Opus installs (`scripts/build-deps-apple.sh`, `scripts/build-pjsip-apple.sh`).
  `DRINGG_CORE_LIB` overrides the path. `make test` and `make check` fail when the library is missing.
- Windows packaging: Visual Studio 2022 or Build Tools with x64 C++, Windows SDK, CMake and Ninja
  (see `docs/packaging.md`).

## Everyday commands

Run from `apps/desktop-mygo`. Every target goes through `scripts/env.sh` and none opens a window.

| Command | What it does |
|---|---|
| `make core` | build the shared core library (macOS arm64) |
| `make build` / `make vet` | `go build` and `go vet` of the module and the nested automation module |
| `make test` | all tests with `CGO_ENABLED=0`; `make test-short` skips the slow engine create/destroy test |
| `make check` | check-core, build, vet, modcheck, check-no-web, check-update-files, test, cross |
| `make check-no-web` | no webview, JS or CSS anywhere in the module |
| `make generate` | regenerate `internal/tokens/tokens_gen.go` from `design/` |
| `make cross` | compile-only checks for Windows and Linux, amd64 and arm64 |
| `make package-check` | read-only verification of a Dev package |

Snapshots are PNG renders for looking at, not for comparing. Set `DRINGGPHONE_SNAPSHOTS` to a folder and run the
snapshot tests, for example:

```sh
DRINGGPHONE_SNAPSHOTS=$PWD/.local/snapshots ./scripts/env.sh go test -count=1 -run TestGallerySnapshots ./internal/kit/
```

## Agents and automation never launch the GUI

No `go tool mygo dev`, no `go run .`, no built binary, no `.app`. Tests are headless; visuals are checked by the owner
or through PNG snapshots. Never touch real production data or credential stores, never sign, notarize, publish or push
without explicit authorization, and write no secrets to logs, snapshots or preference files. `main.go` redirects user
data to the selected build's own folders before anything runs; see `docs/conventions.md`.

## Release in brief

Details, inputs and checks are in `docs/packaging.md`.

- macOS: `make package-macos-release` then `make finalize-macos-release` (Developer ID signature, notarization,
  stapling), then `make update-files-macos-release` (signed update archive and manifest). `ARCH=arm64` or `ARCH=amd64`
  selects the CPU. The first two need `DRINGG_MACOS_SIGN_IDENTITY`, `DRINGG_NOTARY_PROFILE` and a fresh
  `DRINGG_RELEASE_SUBDIR`.
- Windows: `pnpm release:desktop:mygo` from the repository root, on a Windows PC that has the update key. It builds the
  portable EXE, the installer and the signed update files.
- Development packages: `make package-macos`, `make package-windows`, `make package-linux`; ad hoc or unsigned.

Output goes to `build/desktop-mygo/dist/` at the repository root (git-ignored).

## Self-update

Installed copies check the GitHub releases of `keytrap-x86/DringgPhone`. Releases are tagged `v<version>` and carry an
archive and an `update-<target>.json` manifest per platform, signed with an Ed25519 key that is kept outside the
repository; only the public key is in `mygo.release.json`. On Windows only the installed copy updates, not the portable
EXE. The latest release of the repository must therefore always be a desktop release.

## Further reading

- `docs/conventions.md`: commands, package layout, rules, tests, the "Updates" section.
- `docs/ui-spec.md`: screen and behavior specification.
- `docs/packaging.md`: build, package, sign and release procedures, core-library lookup, self-update releases.
