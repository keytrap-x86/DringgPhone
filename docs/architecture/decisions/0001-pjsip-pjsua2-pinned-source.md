# ADR 0001 — PJSIP 2.17 through PJSUA2, pinned source build, static link
Status: accepted (2026-11-13)

**Context.** The brief mandates PJSIP/PJSUA2. PJSIP has no reliable binary packages for all five targets and its behaviour depends on compile-time `config_site.h`.

**Decision.** Pin a release tarball (`third_party/pjsip.version` + `pjsip.sha256`), build it per target with one shared `third_party/config_site.h`, install to `third_party/install/<triple>`, and link it statically into `dringg_core`. The core uses the PJSUA2 C++ API internally; nothing PJSIP-typed appears in `dringg.h`. Video and unused codecs (Speex, iLBC, GSM, L16, G.722.1) are compiled out.

**Consequences.** Reproducible behaviour across platforms; upgrades are a one-line pin change plus the interop suite. Each platform needs a build script (host and Apple scripts exist, Windows below; Android is a backlog task). PJSUA2's exception-based API must be fully contained in the core.

**Windows, as implemented (BUILD-020, 2026-11-14).** `scripts/build-deps-windows.ps1` (Windows PowerShell 5.1, MSVC v143 x64 from VS 2022 or the Build Tools, entered through `vswhere` + `VsDevCmd.bat`) builds every dependency from a checksum-verified pinned source into `third_party/install/windows-x64`, all as static libraries with the DLL CRT (`/MD`, the CRT of Rust's `x86_64-pc-windows-msvc`), without separate PDBs:
* OpenSSL 3.6.5 with a `--config` target `VC-WIN64A-dringg` (VC-WIN64A with library flags `/Zl` + `-MD`; `no-shared no-module no-legacy no-dso`, NASM assembly; OPENSSLDIR left at the administrator-only Windows default). Build tools fetched as pinned portable archives into `.deps/tools`: Strawberry Perl, NASM.
* Opus 1.6.1 with its CMake (Ninja, `CMAKE_MSVC_RUNTIME_LIBRARY=MultiThreadedDLL`).
* SQLite from the pinned amalgamation (`third_party/sqlite.version` + `.sha256`; Windows has no system SQLite; the Unix builds keep using theirs, ADR 0004), `SQLITE_OMIT_LOAD_EXTENSION`.
* PJSIP through its own Visual Studio solution (`pjproject-vs14.sln`, target `libpjproject`, configuration `Release-Dynamic|x64`, `/p:UseEnv=true` for the OpenSSL/Opus headers; 2.17's CMake is marked experimental and tested on Linux/macOS only). `config_site.h` gains a `_WIN32` block: `PJ_HAS_SSL_SOCK` (OpenSSL), WMME audio (`PJMEDIA_AUDIO_DEV_HAS_WMME`; 2.17's WASAPI backend is UWP-only C++/CX and is not built for desktop). Two build-time adjustments, both checked exactly: the six `#pragma comment(lib, …)` auto-link lines naming OpenSSL/Opus are commented out (inside a merged archive they make every consumer's link fail with LNK1104), and the projects compile without `/Zi`.

The core builds with CMake + Ninja (`windows-dev` / `windows-release` presets, no pkg-config: the libraries are listed explicitly in `CMakeLists.txt`), and `scripts/build-core-windows.ps1` merges dringg_core + PJSIP + OpenSSL + Opus + SQLite with `lib.exe` into one `build/desktop/core-windows-x64/DringgCore.lib` for the Rust binding. `pnpm build:core:windows` runs all of it.
