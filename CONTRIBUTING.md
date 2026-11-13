# Contributing

- Read `docs/architecture/overview.md`, `native-interop.md` and `threading-model.md` first.
- The C ABI (`core/include/dringg/dringg.h`) evolves append-only; breaking changes need an ADR.
- Business logic lives in the core only. Bindings are mechanical; apps own UI and OS integration.
- Every change ships with tests. Core changes must pass the `dev` and `asan` presets.
- Never log credentials; never weaken TLS verification defaults; no new dependencies without an ADR.
- Do not describe a platform or SIP server as supported without the evidence required by
  `docs/planning/testing-strategy.md`.
- Contributions are accepted under GPL-3.0-or-later.
