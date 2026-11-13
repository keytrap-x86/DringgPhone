# ADR 0006 — OpenSSL 3 for TLS and SRTP key exchange on all platforms (first release)
Status: accepted (2026-11-13); revisit in M11

**Decision.** Use OpenSSL 3 as PJSIP's TLS backend everywhere for uniform cipher/verification behaviour and one test matrix. Server certificate verification is on by default (a zero-initialised `dg_engine_config` verifies; the only opt-out is the engine-wide `tls_insecure_skip_verify`, because PJSIP verifies per transport, not per account); the trust store is the platform default or an app-provided PEM bundle.

**Consequences.** OpenSSL must be built for Android, iOS and Windows (backlog `BUILD-*`). On Apple platforms the system trust store is not an OpenSSL directory; the app exports roots to a PEM bundle or we switch to PJSIP's Apple Network.framework backend — evaluated in M11 and recorded as an unresolved item, not assumed.
