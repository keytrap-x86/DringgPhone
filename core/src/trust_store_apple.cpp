// Apple trust store export (CORE-013). See trust_store.hpp.
//
// macOS: the system root store (SecTrustCopyAnchorCertificates) combined with
// the Trust Settings of the user, admin and system domains, evaluated for the
// SSL policy the way the Keychain records them:
//  - precedence user > admin > system, per certificate;
//  - an applicable Deny removes a system root (and a Deny is honoured even when
//    it is constrained to a host name or key usage: refusing more is safe);
//  - an applicable TrustRoot / TrustAsRoot adds a user- or admin-trusted
//    certificate (e.g. an enterprise root) as an anchor; trust settings that are
//    constrained -- to an application (kSecTrustSettingsApplication, e.g. "trust
//    for one app only"), a host name (kSecTrustSettingsPolicyString), a key
//    usage, or with an allowed error (kSecTrustSettingsAllowedError) -- are NOT
//    applied (OpenSSL cannot express them; the certificate is not trusted,
//    REVIEW-002 S7);
//  - a system root whose system-domain settings do not grant SSL trust (e.g.
//    S/MIME-only) is left out.
// Not honoured (OpenSSL verifies, not Security.framework): Apple's additional
// per-root policies outside Trust Settings (e.g. date-constrained distrust,
// Certificate Transparency requirements), configuration-profile anchors that are
// not exposed through Trust Settings, and revocation (no OCSP/CRL checking is done at all).
//
// iOS and the other Apple platforms: SecTrustCopyAnchorCertificates is not
// available; reported as unsupported.
#include "trust_store.hpp"

#include <TargetConditionals.h>

#if TARGET_OS_OSX
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>

#include <map>
#endif

#include <string>

namespace dringg::trust {

#if TARGET_OS_OSX
namespace {

template <class T>
struct CfRef {
    T ref = nullptr;
    CfRef() = default;
    explicit CfRef(T r) : ref(r) {}
    ~CfRef() {
        if (ref) CFRelease(ref);
    }
    CfRef(const CfRef&) = delete;
    CfRef& operator=(const CfRef&) = delete;
};

using Decision = SettingsDecision;

std::string der_of(SecCertificateRef cert) {
    CfRef<CFDataRef> data(SecCertificateCopyData(cert));
    if (!data.ref) return {};
    return std::string(reinterpret_cast<const char*>(CFDataGetBytePtr(data.ref)),
                       static_cast<size_t>(CFDataGetLength(data.ref)));
}

bool applies_to_ssl(CFDictionaryRef dict) {
    const void* policy = CFDictionaryGetValue(dict, kSecTrustSettingsPolicy);
    if (!policy) return true;  // no policy constraint: applies to every policy
    if (CFGetTypeID(policy) != SecPolicyGetTypeID()) return false;
    CfRef<CFDictionaryRef> props(SecPolicyCopyProperties(static_cast<SecPolicyRef>(const_cast<void*>(policy))));
    if (!props.ref) return false;
    const void* oid = CFDictionaryGetValue(props.ref, kSecPolicyOid);
    return oid && CFEqual(oid, kSecPolicyAppleSSL);
}

// A grant restricted in a way OpenSSL cannot enforce: never added as an anchor.
bool constrained(CFDictionaryRef dict) {
    return CFDictionaryContainsKey(dict, kSecTrustSettingsApplication) ||
           CFDictionaryContainsKey(dict, kSecTrustSettingsPolicyString) ||
           CFDictionaryContainsKey(dict, kSecTrustSettingsKeyUsage) ||
           CFDictionaryContainsKey(dict, kSecTrustSettingsAllowedError);
}

} // namespace

// One certificate's trust settings array, for TLS server trust (trust_store.hpp).
SettingsDecision evaluate_ssl_trust_settings(const void* settings_cfarray) {
    if (!settings_cfarray || CFGetTypeID(settings_cfarray) != CFArrayGetTypeID()) return Decision::unspecified;
    const auto settings = static_cast<CFArrayRef>(settings_cfarray);
    const CFIndex n = CFArrayGetCount(settings);
    if (n == 0) return Decision::trust;  // empty array: "always trust" (as root)
    for (CFIndex i = 0; i < n; ++i) {
        const void* item = CFArrayGetValueAtIndex(settings, i);
        if (!item || CFGetTypeID(item) != CFDictionaryGetTypeID()) continue;
        auto dict = static_cast<CFDictionaryRef>(item);
        if (!applies_to_ssl(dict)) continue;
        SInt32 result = kSecTrustSettingsResultTrustRoot;  // documented default
        if (const void* v = CFDictionaryGetValue(dict, kSecTrustSettingsResult)) {
            if (CFGetTypeID(v) != CFNumberGetTypeID() ||
                !CFNumberGetValue(static_cast<CFNumberRef>(v), kCFNumberSInt32Type, &result)) {
                continue;
            }
        }
        // A Deny is honoured even when constrained: refusing more is safe.
        if (result == kSecTrustSettingsResultDeny) return Decision::deny;
        if ((result == kSecTrustSettingsResultTrustRoot || result == kSecTrustSettingsResultTrustAsRoot) &&
            !constrained(dict)) {
            return Decision::trust;
        }
        // Unspecified, or a constrained grant we cannot enforce: keep looking.
    }
    return Decision::unspecified;
}

namespace {

struct DomainEntry {
    Decision decision = Decision::unspecified;
    CfRef<SecCertificateRef> cert;
};

// DER -> decision for every certificate with trust settings in `domain`.
void collect_domain(SecTrustSettingsDomain domain, std::map<std::string, DomainEntry>& out) {
    CFArrayRef raw = nullptr;
    if (SecTrustSettingsCopyCertificates(domain, &raw) != errSecSuccess || !raw) return;
    CfRef<CFArrayRef> certs(raw);
    for (CFIndex i = 0; i < CFArrayGetCount(certs.ref); ++i) {
        auto cert = static_cast<SecCertificateRef>(const_cast<void*>(CFArrayGetValueAtIndex(certs.ref, i)));
        CFArrayRef settings_raw = nullptr;
        if (SecTrustSettingsCopyTrustSettings(cert, domain, &settings_raw) != errSecSuccess || !settings_raw) continue;
        CfRef<CFArrayRef> settings(settings_raw);
        std::string der = der_of(cert);
        if (der.empty()) continue;
        DomainEntry& e = out[der];
        e.decision = evaluate_ssl_trust_settings(settings.ref);
        CFRetain(cert);
        e.cert.ref = cert;
    }
}

} // namespace

SystemResult load_system_anchors() {
    SystemResult r;
    std::map<std::string, DomainEntry> user, admin, system;
    collect_domain(kSecTrustSettingsDomainUser, user);
    collect_domain(kSecTrustSettingsDomainAdmin, admin);
    collect_domain(kSecTrustSettingsDomainSystem, system);

    // Effective decision for one certificate; `fallback` when no domain decides.
    auto decide = [&](const std::string& der, Decision fallback) {
        for (auto* domain : {&user, &admin, &system}) {
            auto it = domain->find(der);
            if (it != domain->end()) {
                // A system-domain entry that does not grant SSL trust excludes the root.
                if (domain == &system) return it->second.decision == Decision::trust ? Decision::trust : Decision::deny;
                if (it->second.decision != Decision::unspecified) return it->second.decision;
            }
        }
        return fallback;
    };

    size_t system_roots = 0, excluded = 0, added = 0;
    CFArrayRef raw = nullptr;
    if (SecTrustCopyAnchorCertificates(&raw) == errSecSuccess && raw) {
        CfRef<CFArrayRef> anchors(raw);
        for (CFIndex i = 0; i < CFArrayGetCount(anchors.ref); ++i) {
            auto cert = static_cast<SecCertificateRef>(const_cast<void*>(CFArrayGetValueAtIndex(anchors.ref, i)));
            const std::string der = der_of(cert);
            if (der.empty()) continue;
            ++system_roots;
            if (decide(der, Decision::trust) != Decision::trust) {
                ++excluded;
                continue;
            }
            append_der_cert(reinterpret_cast<const unsigned char*>(der.data()), der.size(), r.bundle);
        }
    }
    // User- and admin-trusted certificates that are not system roots.
    for (auto* domain : {&user, &admin}) {
        for (const auto& [der, entry] : *domain) {
            if (r.bundle.seen_der.count(der)) continue;
            if (decide(der, Decision::unspecified) != Decision::trust) continue;
            if (append_der_cert(reinterpret_cast<const unsigned char*>(der.data()), der.size(), r.bundle)) ++added;
        }
    }
    r.bundle.source = "macOS Keychain trust store";
    r.detail = std::to_string(r.bundle.count) + " trust anchors from the macOS trust store (" +
               std::to_string(system_roots) + " system roots, " + std::to_string(excluded) +
               " excluded by trust settings, " + std::to_string(added) + " added by user/admin trust settings)";
    r.status = r.bundle.count > 0 ? SystemStatus::ok : SystemStatus::empty;
    return r;
}

#else

SettingsDecision evaluate_ssl_trust_settings(const void*) { return SettingsDecision::unspecified; }

SystemResult load_system_anchors() {
    SystemResult r;
    r.status = SystemStatus::unsupported;
#if TARGET_OS_IPHONE
    // iOS has no API to enumerate the system roots (no SecTrustCopyAnchorCertificates,
    // no SecTrustSettings*). Verifying with SecTrust itself is CORE-040.
    r.detail = "system trust store is not available on iOS; use DG_TLS_TRUST_FILE_ONLY with a CA bundle "
               "(tls_ca_file)";
#else
    r.detail = "system trust store is not available on this Apple platform; use DG_TLS_TRUST_FILE_ONLY "
               "with a CA bundle (tls_ca_file)";
#endif
    return r;
}

#endif

} // namespace dringg::trust
