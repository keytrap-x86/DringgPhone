// Trust anchors for TLS server verification (CORE-013, ADR 0006).
//
// PJSIP's OpenSSL backend loads NO trust anchors on its own (it never calls
// SSL_CTX_set_default_verify_paths), and of its CA inputs only one can take
// effect per transport (a CA file/path wins over a CA buffer). The engine
// therefore builds ONE in-memory PEM bundle (system anchors and/or the app's
// tls_ca_file), normalised through OpenSSL so a single malformed entry cannot
// make PJSIP's all-or-nothing PEM parser drop every anchor, and hands it to
// PJSIP as TlsConfig::CaBuf. Nothing is written to disk.
#pragma once

#include <cstddef>
#include <string>
#include <string_view>
#include <unordered_set>
#include <vector>

namespace dringg::trust {

// A PEM bundle of trust anchors ("-----BEGIN CERTIFICATE-----" blocks only).
struct Bundle {
    std::string pem;
    size_t count = 0;       // certificates in `pem`
    std::string source;     // human-readable origin, for logs
    std::unordered_set<std::string> seen_der;  // de-duplication (DER of every cert in `pem`)
};

// Parses every "-----BEGIN CERTIFICATE-----" block in `text` and appends each
// one that OpenSSL can decode to `out` as PEM (duplicates are skipped and not
// counted). Malformed blocks and every other PEM type are skipped, including
// "TRUSTED CERTIFICATE" (its auxiliary trust may restrict a root's purposes;
// re-encoding it as a plain certificate would widen trust). Returns the
// number appended.
size_t append_pem_certs(std::string_view text, Bundle& out);

// Appends one DER-encoded certificate as PEM. False if it does not decode or
// is already in `out`.
bool append_der_cert(const unsigned char* der, size_t len, Bundle& out);

// Reads a PEM file and appends its certificates. Returns the number appended
// (0 if unreadable / no certificates).
size_t append_pem_file(const std::string& path, Bundle& out);

// Appends the certificates of every regular file (symlinks followed) directly
// inside `dir` (an OpenSSL hashed directory or a plain directory of PEM files).
size_t append_pem_dir(const std::string& dir, Bundle& out);

// Linux-style discovery, injectable for tests:
//  1. $SSL_CERT_FILE (env_file) if set; 2. every directory in $SSL_CERT_DIR
//     (env_dir, ':'-separated) if set; the first of 1./2. that yields
//     certificates wins;
//  3. else the first entry of `files` that yields certificates;
//  4. else the first entry of `dirs` that yields certificates.
// Returns an empty bundle (count 0) when nothing is found.
struct SearchPaths {
    std::vector<std::string> files;
    std::vector<std::string> dirs;
};
SearchPaths default_linux_search_paths();
Bundle discover_posix(const char* env_file, const char* env_dir, const SearchPaths& paths);

// The operating system's trust anchors.
enum class SystemStatus {
    ok,           // bundle.count > 0
    native,       // platform TLS backend verifies against the OS trust store directly (iOS SecTrust); bundle is empty
    empty,        // supported platform, but no anchors could be loaded
    unsupported,  // no implementation on this platform (Windows, Android)
};
struct SystemResult {
    SystemStatus status = SystemStatus::unsupported;
    Bundle bundle;
    std::string detail;  // why empty/unsupported, or what was loaded
};
// macOS: trust_store_apple.cpp (Keychain export). iOS: trust_store_apple.cpp (native SecTrust).
// Linux: discover_posix(getenv(...), default paths). Everything else: unsupported.
SystemResult load_system_anchors();

#if defined(__APPLE__)
// macOS (trust_store_apple.cpp): the pure evaluation of ONE certificate's
// Trust Settings array (a CFArrayRef of CFDictionaryRef, passed as const void*
// so this header needs no CoreFoundation) for TLS server trust, exposed for
// tests. Only entries that apply to the SSL policy count. `deny`: an applicable
// Deny (honoured even when constrained); `trust`: an applicable, UNconstrained
// TrustRoot / TrustAsRoot; `unspecified`: nothing usable. Constrained -- and
// therefore never trusted, because OpenSSL cannot enforce the condition -- is
// an entry restricted to an application (kSecTrustSettingsApplication), a host
// name (kSecTrustSettingsPolicyString), a key usage (kSecTrustSettingsKeyUsage)
// or carrying an allowed error (kSecTrustSettingsAllowedError). An empty array
// is the Keychain's unconditional "Always Trust" (trust).
enum class SettingsDecision { unspecified, trust, deny };
SettingsDecision evaluate_ssl_trust_settings(const void* settings_cfarray);
#endif

} // namespace dringg::trust
