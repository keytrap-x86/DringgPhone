# DringgPhone

An open-source, native, cross-platform SIP softphone: one shared C++20 core (PJSIP/PJSUA2 behind a
stable C ABI) and a native app per platform (WinUI 3, SwiftUI, Jetpack Compose, Qt 6). Works with
standard SIP servers and providers; no proprietary cloud, no mandatory account.

**Status: early development.** No platform is supported yet. See `docs/planning/milestones.md` and
`.agent/project-state.json` for what is actually built and tested.

## Layout

| Path | Contents |
|---|---|
| `core/` | Shared native core; public interface is `core/include/dringg/dringg.h` |
| `bindings/` | Thin language bindings (C#, Swift, Kotlin/JNI, Qt) |
| `apps/` | Native applications |
| `tools/` | `dringg-cli`, a headless harness over the C ABI |
| `tests/`, `infrastructure/` | Integration/interop tests and the containerized SIP servers they run against |
| `third_party/` | Dependency pins and PJSIP build configuration |
| `docs/` | Architecture, specifications, planning |

## Build the core (macOS / Linux)

Prerequisites: CMake ≥ 3.25, Ninja, a C++20 compiler, OpenSSL 3, Opus, pkg-config
(macOS: `brew install cmake ninja pkg-config openssl@3 opus`).

```sh
./scripts/build-pjsip.sh          # builds the pinned PJSIP into third_party/install/<triple>
cmake --preset dev && cmake --build --preset dev && ctest --preset dev
```
### Linux (container)

Needs only Docker. Builds the pinned PJSIP for Linux and runs the `dev` and `asan`
presets (the latter with LeakSanitizer) inside an Ubuntu 24.04 container:

```sh
./scripts/linux-container-build.sh            # or: ./scripts/linux-container-build.sh dev
```

The container's `build/` and `.deps/` are Docker volumes, so host build dirs stay untouched.

## Everyday commands (pnpm)

`package.json` is only a task runner (no JavaScript dependencies); each script calls `scripts/run.mjs`,
a Node script that works on macOS, Linux and Windows. Tasks that do not exist on a host say why.

| Command | What it does | Hosts |
|---|---|---|
| `pnpm dev:desktop` | Build and run the Rust + GPUI desktop app (debug, development app id). Extra flags after `--`, e.g. `pnpm dev:desktop -- --null-audio` | all |
| `pnpm build:desktop` / `pnpm start:desktop` | Release build of the desktop app / run it | all |
| `pnpm test:desktop`, `pnpm test:rust` | Desktop workspace tests + lint; Rust binding tests | all |
| `pnpm dev:macos` | Build and open a development copy of the macOS app (own bundle id and data) | macOS |
| `pnpm test:macos` | Unit tests of the shared Apple logic (`apps/apple-shared`) and of the macOS app (`apps/macos`), both | macOS |
| `pnpm build:macos` / `pnpm open:macos` | Bundle the macOS app into `build/macos-app` / open it | macOS |
| `pnpm build:core`, `pnpm test:core`, `pnpm test:core:all` | Core build; unit + live tests (dev, or dev/asan/tsan) | macOS, Linux |
| `pnpm build:deps:apple [--clean] [slice]` | Build pinned OpenSSL, Opus and PJSIP as static libs for macOS 14, iOS 16 device and iOS simulator (`third_party/install/<slice>/`) | macOS |
| `pnpm build:core:apps` | Repackage the core after core changes: one `DringgCore.xcframework` (macOS, iOS device, iOS simulator) for the Apple apps, plus the macOS static lib for the desktop app; builds the deps first if needed | macOS |
| `pnpm test:swift:ios` | DringgKit XCTest suite on the iOS simulator (`DRINGG_IT_PASSWORD_1002` set: live echo-call tests too) | macOS |
| `pnpm test:integration`, `pnpm test:linux` | End-to-end suite against the SIP test server; Linux container build | macOS, Linux |
| `pnpm server:up` / `pnpm server:down` | Start / stop the Asterisk test server (Docker) | macOS, Linux |
| `pnpm deps` | Build the pinned PJSIP | macOS, Linux |
| `pnpm build`, `pnpm test` | Everything the current host can build / test | all |

On Windows the desktop tasks need the core built with MSVC first: see `apps/desktop/WINDOWS-CHECKLIST.md`
(not yet verified on a Windows machine).

## License

GPL-3.0-or-later. See `LICENSE` and `docs/architecture/decisions/0005-license.md`.
