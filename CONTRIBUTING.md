# Contributing

Layout: the shared C++ core (`core/`) and three apps on top of it: desktop (`apps/desktop-mygo`, Go/MyGo),
iOS (`apps/ios`, with `apps/apple-shared`) and Android (`apps/android`).

- Read `docs/architecture/overview.md`, `native-interop.md` and `threading-model.md` first.
- The C ABI (`core/include/dringg/dringg.h`) evolves append-only; breaking changes need an ADR.
- Business logic lives in the core only. Bindings are mechanical; apps own UI and OS integration.
- Every change ships with tests. Core changes must pass the `dev` and `asan` presets.
- Never log credentials; never weaken TLS verification defaults; no new dependencies without an ADR.
- Do not describe a platform or SIP server as supported without executed test evidence (see ADR 0008).
- Contributions are accepted under GPL-3.0-or-later.
