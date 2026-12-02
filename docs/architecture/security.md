# Security design

Design document. No control below is claimed as implemented or verified. Basis: ADR 0004 (secrets), 0006
(OpenSSL 3, verification on), 0008 (sanitizers), `dringg.h`, `native-interop.md`.

## 1. Threat model

| Actor | Capability | Assets at risk | Primary controls |
|---|---|---|---|
| Network attacker (on-path or off-path) | Observe, inject, replay, drop SIP/RTP; spoof DNS | Credentials (digest), call content, call metadata, registration | TLS with verification, SRTP, digest auth, no plaintext secrets in logs |
| Malicious SIP peer | Sends malformed or hostile SIP/SDP, abusive INVITEs, spoofed display names, huge headers | Core stability (crash/DoS), UI trust (spoofed caller identity), media sinks | Parser hardening via PJSIP, fuzzing, input validation, length limits, safe rendering |
| Local attacker (other app/user on device) | Read files, logs, process memory of the same user; observe IPC | Stored passwords, history DB, logs, keys | Platform secure storage, no secrets on disk, redaction, app sandbox, file permissions |
| Malicious or compromised PBX/registrar | Valid TLS identity but hostile content; steals digest challenges; downgrades SRTP; forwards calls | Call content, identity, credentials used on that realm | Per-account credential scope, SRTP mandatory option, UI flags for unprotected calls, treat all SIP strings as untrusted |

Out of scope for this design: compromised OS/kernel, physical device compromise, a malicious user of the app
against themselves. Voicemail/PBX server hardening belongs to the operator.

## 2. TLS policy

| Rule | Detail |
|---|---|
| Verification default | On (chain and host name). `dg_engine_config.tls_insecure_skip_verify` is 0 unless an app sets it (ADR 0006) |
| Opt-out | `tls_insecure_skip_verify = 1`, engine-wide: PJSIP verifies per TLS transport, so there is no per-account switch. Requires explicit user action in the app settings; the core logs a WARN when it is on |
| UI flag | While the opt-out is on, the app flags it prominently wherever TLS accounts appear (account list, registration status, call screen) |
| Trust store | Platform default or `tls_ca_file` PEM (ADR 0006); Apple trust-store handling unresolved (see Open questions) |
| Name check | Certificate must match the registrar/proxy host (or SRV target per RFC 5922 rules; exact matching rule open) |
| Protocol floor | The TLS transport enables TLS 1.2 and TLS 1.3 only (`tlsConfig.proto`); TLS 1.0/1.1 are never offered. Cipher list left to OpenSSL secure defaults (exact pin open) |
| Failure | Verification failure yields `DG_REG_FAILED` with `reason`; no silent fallback to UDP/TCP |
| Downgrade | Account on TLS never falls back to non-TLS transport: TLS (and TCP) accounts are bound to their transport, so even a full `sip:` destination without `;transport=` is sent over that transport, and a destination demanding another transport is refused. UDP accounts stay unbound (RFC 3261 UDP-to-TCP switch for large requests) |

## 3. SRTP policy

| Mode | Policy |
|---|---|
| `DG_SRTP_MANDATORY` | Calls without SRTP are rejected/ended; recommended for TLS accounts |
| `DG_SRTP_OPTIONAL` | Opportunistic; `srtp_active` in `DG_EVENT_CALL_MEDIA` must drive a visible indicator |
| `DG_SRTP_DISABLED` | Allowed; UI must show calls as unencrypted |
| SDES over TLS signalling | `transport = TLS` accounts always require secure signalling (`srtpSecureSignaling = 1`) |
| SDES over non-TLS signalling | Keys would travel in the SDP in clear. A UDP/TCP account with `srtp != DISABLED` is refused (`dg_account_add` returns `DG_ERR_INVALID_ARG`) unless the app sets `srtp_allow_insecure_signaling = 1` after explicit user acceptance; the core then logs a WARN. A caller using an older, smaller `dg_account_config` gets 0 (refused) |
| DTLS-SRTP | Subject to validation (`media-engine.md`) |

Default `srtp` mode for new accounts is not decided (SEC-1).

## 4. Credential handling (ADR 0004)

| Rule | Detail |
|---|---|
| Storage | Passwords only in platform secure store: Keychain (Apple), Windows Credential Locker, Android Keystore-backed storage, libsecret (Linux) |
| Hand-off | App supplies `dg_account_config.password` per launch; the core never reads the secure store |
| Core memory | Copied; zeroed on `dg_account_remove` and on engine destroy; not persisted; not logged |
| SQLite | Contains no passwords, tokens or `Authorization` values (non-secret settings and history only) |
| Core dumps / swap | Mitigations (memory locking, zeroing helper that survives optimisation) are design intent; platform-specific limits acknowledged |
| Push tokens | Treated as sensitive identifiers: redacted in logs; storage location open (SEC-2) |
| Linux without a secret service | Behaviour (refuse vs prompt per launch) not decided (SEC-3) |

## 5. Log redaction

| Item | Rule |
|---|---|
| Never logged | Passwords, `Authorization`, `Proxy-Authorization`, digest `response`/`nonce`/`cnonce`, SRTP keys (`a=crypto`), TURN credentials, push tokens |
| Mechanism | One redaction point in the core Log module before `on_log`; PJSIP log output passes through it |
| SIP message dumps | Only at DEBUG/TRACE; redacted headers; default log level INFO (`dringg.h`) |
| Personal data | Phone numbers/URIs: whether to mask at INFO is open (SEC-4) |
| App logs | Apps must not log `dg_account_config` structs or password variables |
| Redaction tests | Unit tests with seeded secrets must assert absence in sink output (planned, ADR 0008 harness) |

## 6. Input validation

| Boundary | Validation |
|---|---|
| C ABI | NULL checks; `struct_size` bounds; enum range; `abi_version`; max string lengths; UTF-8 validity; all failures `DG_ERR_INVALID_ARG` with `dg_last_error_message` |
| `destination` | Accept SIP URI or bare user/number; reject control characters, whitespace tricks, embedded CR/LF, `;`/`?`/`&` header injection in user part; bare input completed with account domain only after validation |
| `username`, `domain`, proxy | Host syntax (hostname, IPv4, bracketed IPv6) with optional port 1-65535; unspecified addresses (`0.0.0.0`, `0.x.x.x`, `[::]`) and zero shorthands (`0`, `0x0`, `0.1`) are rejected (PJSIP aborts on a TLS connect to `0.0.0.0`). `username` additionally rejects `:`, `\`, `@`, `;`, `?`, `/`, `#`; `auth_username` rejects `\` |
| DTMF digits | Exactly `[0-9*#A-D]+`; length cap |
| SIP-derived strings shown in UI (display name, remote URI, `reason`) | Treated untrusted: length-limited by core before event delivery; control chars and bidi override characters stripped or escaped; apps render as plain text, never as markup/HTML/URL-auto-link |
| Caller identity | UI shows the URI user@host beside any display name; display name is never authoritative |
| Resource limits | Max accounts/calls (`DG_ERR_LIMIT`); max header/body sizes from PJSIP compile-time limits (values open) |

## 7. Memory safety and testing

| Practice | Detail |
|---|---|
| Sanitizers | ASan+UBSan and TSan CMake presets (ADR 0008), run locally (no hosted CI since 2026-12-02) |
| Fuzzing targets | URI parser, dial-string/destination normaliser, host:port parser, DTMF digit validator, display-string sanitiser (libFuzzer targets with corpus); SDP/SIP parsing is PJSIP's, fuzzed through a harness feeding raw messages (scope open, SEC-5) |
| Language practice | C++20 core with RAII; no raw owning pointers; bounds-checked containers at boundaries; exceptions never cross the ABI |
| Compiler hardening | Stack protector, `_FORTIFY_SOURCE`, PIE/ASLR, CFG on Windows, RELRO (flags to be fixed in CMake presets) |
| Negative SIP scenarios | SIPp scripts (ADR 0008) |
| Mocked SIP | Not evidence of security properties |

## 8. Dependency and vulnerability monitoring

| Dependency | Pin source | Monitoring design |
|---|---|---|
| PJSIP 2.17 | `third_party/pjsip.version` + sha256 | Track Teluu security advisories/release notes; upgrade by pin change plus interop suite |
| OpenSSL 3 | build pin | Track OpenSSL advisories; rebuild all platforms |
| libsrtp, Opus, SQLite | build pins | Track upstream advisories |
| Platform deps (Qt, .NET, Compose) | package managers | Dependabot-style alerts (tooling choice open, SEC-6; no GitHub Actions) |
| SBOM | Generated at release time (format open, SEC-6) | |
| Reporting | `SECURITY.md` with private disclosure channel (contents open) | |

## 9. Secure defaults

| Setting | Default | Source |
|---|---|---|
| `tls_insecure_skip_verify` | 0 (verification on) | ADR 0006, `dringg.h` |
| TLS opt-out | engine-wide, flagged | this doc |
| `srtp_allow_insecure_signaling` | 0 (SDES only over TLS) | this doc |
| Log level | INFO | `dringg.h` |
| Passwords on disk | never | ADR 0004 |
| Passwords in logs | never | `dringg.h` |
| Fallback from TLS | none | this doc |
| SRTP default for new account | undecided | SEC-1 |
| Remote content rendering | plain text only | this doc |

## Open questions

| ID | Question |
|---|---|
| SEC-1 | Default `srtp` mode for new accounts. |
| SEC-2 | Where push tokens are stored. |
| SEC-3 | Linux behaviour when no secret service is available. |
| SEC-4 | Masking of numbers/URIs in INFO logs. |
| SEC-5 | Scope of SIP/SDP fuzzing against PJSIP. |
| SEC-6 | Vulnerability monitoring tooling, SBOM format, security contact. |
| SEC-7 | Apple trust store handling (ADR 0006 unresolved item) and TLS name-matching and cipher pinning details. |
