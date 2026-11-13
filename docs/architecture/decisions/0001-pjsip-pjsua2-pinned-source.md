# ADR 0001 — PJSIP 2.17 through PJSUA2, pinned source build, static link
Status: accepted (2026-11-13)

**Context.** The brief mandates PJSIP/PJSUA2. PJSIP has no reliable binary packages for all five targets and its behaviour depends on compile-time `config_site.h`.

**Decision.** Pin a release tarball (`third_party/pjsip.version` + `pjsip.sha256`), build it per target with one shared `third_party/config_site.h`, install to `third_party/install/<triple>`, and link it statically into `dringg_core`. The core uses the PJSUA2 C++ API internally; nothing PJSIP-typed appears in `dringg.h`. Video and unused codecs (Speex, iLBC, GSM, L16, G.722.1) are compiled out.

**Consequences.** Reproducible behaviour across platforms; upgrades are a one-line pin change plus the interop suite. Each platform needs a build script (host script exists; Android/iOS/Windows scripts are backlog tasks). PJSUA2's exception-based API must be fully contained in the core.
