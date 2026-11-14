// Portable part of the trust store (PEM normalisation, file/directory loading)
// and the Linux system-store discovery. See trust_store.hpp.
#include "trust_store.hpp"

#include <openssl/bio.h>
#include <openssl/err.h>
#include <openssl/pem.h>
#include <openssl/x509.h>

#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iterator>
#include <memory>
#include <system_error>

namespace dringg::trust {

namespace {

constexpr std::uintmax_t kMaxFileBytes = 16u * 1024u * 1024u;  // no sane bundle is larger
constexpr std::string_view kBegin = "-----BEGIN CERTIFICATE-----";
constexpr std::string_view kEnd = "-----END CERTIFICATE-----";

struct BioFree {
    void operator()(BIO* b) const { BIO_free(b); }
};
struct X509Free {
    void operator()(X509* x) const { X509_free(x); }
};
using BioPtr = std::unique_ptr<BIO, BioFree>;
using X509Ptr = std::unique_ptr<X509, X509Free>;

// Appends `cert` as PEM; false if it cannot be encoded or an identical
// certificate is already in `out`.
bool append_x509(X509* cert, Bundle& out) {
    unsigned char* der = nullptr;
    const int der_len = i2d_X509(cert, &der);
    if (der_len <= 0) return false;
    std::string key(reinterpret_cast<const char*>(der), static_cast<size_t>(der_len));
    OPENSSL_free(der);
    if (!out.seen_der.insert(std::move(key)).second) return false;  // duplicate: already in the bundle
    BioPtr mem(BIO_new(BIO_s_mem()));
    if (!mem || PEM_write_bio_X509(mem.get(), cert) != 1) return false;
    char* data = nullptr;
    const long len = BIO_get_mem_data(mem.get(), &data);
    if (len <= 0 || !data) return false;
    out.pem.append(data, static_cast<size_t>(len));
    ++out.count;
    return true;
}

// File names cross the C ABI as UTF-8. On Windows a std::string path would be
// read in the ANSI code page, so it is converted explicitly there.
std::filesystem::path fs_path(const std::string& utf8) {
#if defined(_WIN32)
    return std::filesystem::path(std::u8string(utf8.begin(), utf8.end()));
#else
    return std::filesystem::path(utf8);
#endif
}

std::string utf8_name(const std::filesystem::path& p) {
#if defined(_WIN32)
    const std::u8string u8 = p.u8string();
    return std::string(u8.begin(), u8.end());
#else
    return p.string();
#endif
}

bool read_file(const std::string& path, std::string& data) {
    std::error_code ec;
    const auto size = std::filesystem::file_size(fs_path(path), ec);
    if (ec || size > kMaxFileBytes) return false;
    std::ifstream in(fs_path(path), std::ios::binary);
    if (!in) return false;
    data.assign(std::istreambuf_iterator<char>(in), std::istreambuf_iterator<char>());
    return !in.bad();
}

} // namespace

size_t append_pem_certs(std::string_view text, Bundle& out) {
    // Each "CERTIFICATE" block is decoded on its own: one malformed block is
    // skipped instead of failing the whole bundle. "TRUSTED CERTIFICATE"
    // blocks (OpenSSL auxiliary trust, which may RESTRICT a root's purposes)
    // are skipped deliberately: re-encoding them as plain certificates would
    // widen their trust.
    size_t added = 0;
    size_t pos = 0;
    while ((pos = text.find(kBegin, pos)) != std::string_view::npos) {
        const size_t end = text.find(kEnd, pos);
        if (end == std::string_view::npos) break;
        const std::string_view block = text.substr(pos, end + kEnd.size() - pos);
        pos = end + kEnd.size();
        BioPtr bio(BIO_new_mem_buf(block.data(), static_cast<int>(block.size())));
        if (!bio) continue;
        X509Ptr cert(PEM_read_bio_X509(bio.get(), nullptr, nullptr, nullptr));
        if (cert && append_x509(cert.get(), out)) ++added;
    }
    // Leave no stale OpenSSL errors on this thread: PJSIP reports the first
    // queued error as the reason of its own next failure.
    ERR_clear_error();
    return added;
}

bool append_der_cert(const unsigned char* der, size_t len, Bundle& out) {
    const unsigned char* p = der;
    X509Ptr cert(d2i_X509(nullptr, &p, static_cast<long>(len)));
    const bool ok = cert && append_x509(cert.get(), out);
    ERR_clear_error();
    return ok;
}

size_t append_pem_file(const std::string& path, Bundle& out) {
    std::string data;
    if (!read_file(path, data)) return 0;
    return append_pem_certs(data, out);
}

size_t append_pem_dir(const std::string& dir, Bundle& out) {
    size_t added = 0;
    std::error_code ec;
    std::filesystem::directory_iterator it(fs_path(dir), ec);
    if (ec) return 0;
    for (const auto& entry : it) {
        std::error_code fec;
        if (!entry.is_regular_file(fec) || fec) continue;  // follows symlinks
        added += append_pem_file(utf8_name(entry.path()), out);
    }
    return added;
}

SearchPaths default_linux_search_paths() {
    SearchPaths p;
    p.files = {
        "/etc/ssl/certs/ca-certificates.crt",                 // Debian, Ubuntu, Arch, Gentoo, Alpine
        "/etc/pki/tls/certs/ca-bundle.crt",                   // Fedora, RHEL, CentOS
        "/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",  // Fedora/RHEL (ca-trust extract)
        "/etc/ssl/ca-bundle.pem",                             // openSUSE
        "/etc/ssl/cert.pem",                                  // Alpine, BSD-style
    };
    p.dirs = {"/etc/ssl/certs", "/etc/pki/tls/certs"};
    return p;
}

Bundle discover_posix(const char* env_file, const char* env_dir, const SearchPaths& paths) {
    Bundle b;
    if (env_file && *env_file && append_pem_file(env_file, b) > 0) {
        b.source = std::string("SSL_CERT_FILE=") + env_file;
    }
    if (env_dir && *env_dir) {
        std::string_view dirs(env_dir);
        size_t start = 0;
        size_t added = 0;
        while (start <= dirs.size()) {
            size_t colon = dirs.find(':', start);
            if (colon == std::string_view::npos) colon = dirs.size();
            const std::string one(dirs.substr(start, colon - start));
            if (!one.empty()) added += append_pem_dir(one, b);
            start = colon + 1;
        }
        if (added > 0) b.source += (b.source.empty() ? "" : " + ") + std::string("SSL_CERT_DIR=") + env_dir;
    }
    if (b.count > 0) return b;
    for (const auto& f : paths.files) {
        if (append_pem_file(f, b) > 0) {
            b.source = f;
            return b;
        }
    }
    for (const auto& d : paths.dirs) {
        if (append_pem_dir(d, b) > 0) {
            b.source = d;
            return b;
        }
    }
    return b;
}

#if !defined(__APPLE__)
SystemResult load_system_anchors() {
    SystemResult r;
#if defined(__linux__) && !defined(__ANDROID__)
    r.bundle = discover_posix(std::getenv("SSL_CERT_FILE"), std::getenv("SSL_CERT_DIR"),
                              default_linux_search_paths());
    if (r.bundle.count > 0) {
        r.status = SystemStatus::ok;
        r.detail = std::to_string(r.bundle.count) + " system trust anchors from " + r.bundle.source;
    } else {
        r.status = SystemStatus::empty;
        r.detail = "no CA certificates found (SSL_CERT_FILE, SSL_CERT_DIR, /etc/ssl/certs/ca-certificates.crt, "
                   "/etc/pki/tls/certs/ca-bundle.crt, ... ; install the ca-certificates package)";
    }
#else
    r.status = SystemStatus::unsupported;
    r.detail = "loading the operating system trust store is not implemented on this platform; "
               "pass tls_ca_file with tls_trust_mode = DG_TLS_TRUST_FILE_ONLY";
#endif
    return r;
}
#endif

} // namespace dringg::trust
