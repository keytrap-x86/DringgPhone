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

## License

GPL-3.0-or-later. See `LICENSE` and `docs/architecture/decisions/0005-license.md`.
