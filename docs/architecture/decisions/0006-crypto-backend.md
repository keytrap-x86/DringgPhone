# ADR 0006 — OpenSSL 3 for TLS and SRTP key exchange on all platforms (first release)
Status: accepted (2026-11-13); trust anchors amended by CORE-013 (2026-11-13); revisit in M11

**Decision.** Use OpenSSL 3 as PJSIP's TLS backend everywhere for uniform cipher/verification behaviour and one test matrix. Server certificate verification is on by default (a zero-initialised `dg_engine_config` verifies; the only opt-out is the engine-wide `tls_insecure_skip_verify`, because PJSIP verifies per transport, not per account).

**Trust anchors (CORE-013).** PJSIP 2.17's OpenSSL backend loads no anchors by itself (it never calls `SSL_CTX_set_default_verify_paths`), and of its CA inputs only one takes effect per TLS transport (a CA file/path wins over `CaBuf`; a CA buffer load replaces a file load). The core therefore builds ONE in-memory PEM bundle at `dg_engine_create` and hands it to PJSIP as `TlsConfig::CaBuf`; nothing is written to disk. Each certificate is decoded and re-encoded through OpenSSL, so one malformed entry cannot make PJSIP's all-or-nothing PEM parser drop every anchor; `TRUSTED CERTIFICATE` blocks are skipped (re-encoding them would discard purpose restrictions). `dg_engine_config.tls_trust_mode` selects the sources:

| Mode | Anchors |
|---|---|
| `DG_TLS_TRUST_SYSTEM` (0, default) | Operating-system trust store plus the certificates of `tls_ca_file` if given |
| `DG_TLS_TRUST_FILE_ONLY` (1) | Only `tls_ca_file` (required, else `DG_ERR_INVALID_ARG`) |

| Platform | System trust store in `DG_TLS_TRUST_SYSTEM` |
|---|---|
| macOS | `SecTrustCopyAnchorCertificates` (system roots) combined with the Keychain Trust Settings of the user, admin and system domains for the SSL policy: precedence user > admin > system; an applicable Deny removes a root (honoured even when constrained); a user/admin TrustRoot/TrustAsRoot adds a certificate (e.g. an enterprise root) unless it is constrained to a host name or key usage, which OpenSSL cannot enforce, so it is then not trusted; a system root whose system-domain settings do not grant SSL trust is left out. |
| Linux | `$SSL_CERT_FILE` and `$SSL_CERT_DIR` (`:`-separated) if they yield certificates, else the first usable of `/etc/ssl/certs/ca-certificates.crt`, `/etc/pki/tls/certs/ca-bundle.crt`, `/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem`, `/etc/ssl/ca-bundle.pem`, `/etc/ssl/cert.pem`, else the directories `/etc/ssl/certs`, `/etc/pki/tls/certs`. |
| Windows, Android, iOS | Not implemented: `dg_engine_create` with `enable_tls = 1` returns `DG_ERR_INVALID_STATE`; apps use `DG_TLS_TRUST_FILE_ONLY` with a bundle. |

If no system anchor can be loaded and no `tls_ca_file` is given, `dg_engine_create` with TLS fails (`DG_ERR_INVALID_STATE`) instead of creating a transport that can never verify. A `tls_ca_file` that is unreadable or contains no certificate is `DG_ERR_INVALID_ARG` in both modes. With `tls_insecure_skip_verify = 1` no anchors are loaded.

**Consequences.** OpenSSL must be built for Android, iOS and Windows (backlog `BUILD-*`). The core links the OpenSSL that PJSIP links (headers next to its `libcrypto`) and, on Apple, `Security.framework` and `CoreFoundation`. The anchor set is a snapshot taken at engine creation: trust-store changes need a new engine. OpenSSL, not the platform verifier, decides, so the following are NOT honoured: revocation (no OCSP/CRL in any mode); on macOS Apple-specific root policies outside Trust Settings (date-constrained distrust, Certificate Transparency requirements), anchors a configuration profile installs without Trust Settings, and `kSecTrustSettingsAllowedError`; on Linux distribution distrust expressed only in `TRUSTED CERTIFICATE` (OpenSSL aux) form outside the files listed above. The engine copy of the bundle (~200 KB for ~150 roots) is parsed by PJSIP once per TLS connection.

**Open.** Windows (`CertOpenSystemStore` export or the Schannel backend), Android (`KeyStore` `AndroidCAStore` export via the app, or a platform verifier callback) and iOS (no API exposes the root certificates: needs Network.framework/`SecTrustEvaluate` as the verifier, i.e. PJSIP's Apple SSL backend) — evaluated in M11. Using the platform verifier instead of exported anchors on macOS would also bring revocation and Apple's additional policies; not assumed.
