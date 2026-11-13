// CORE-013: trust anchors for TLS server verification.
#include <doctest/doctest.h>

#include "test_support.hpp"
#include "trust_store.hpp"

#include <openssl/bio.h>
#include <openssl/err.h>
#include <openssl/pem.h>
#include <openssl/x509.h>

#include <cctype>
#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <fstream>
#include <iterator>
#include <string>
#include <thread>

#if !defined(_WIN32)

namespace {

using dringg::trust::Bundle;

bool write_file(const std::string& path, const std::string& text) {
    std::ofstream out(path, std::ios::binary);
    out << text;
    return static_cast<bool>(out);
}

std::string read_file(const std::string& path) {
    std::ifstream in(path, std::ios::binary);
    return std::string((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
}

bool run(const std::string& cmd) { return std::system((cmd + " >/dev/null 2>&1").c_str()) == 0; }

// Number of certificates OpenSSL decodes from a PEM text, block by block; -1
// if any "BEGIN CERTIFICATE" block fails to decode.
int count_parseable(const std::string& pem) {
    BIO* bio = BIO_new_mem_buf(pem.data(), static_cast<int>(pem.size()));
    int n = 0;
    while (X509* x = PEM_read_bio_X509(bio, nullptr, nullptr, nullptr)) {
        X509_free(x);
        ++n;
    }
    BIO_free(bio);
    ERR_clear_error();
    size_t blocks = 0;
    for (size_t pos = 0; (pos = pem.find("-----BEGIN CERTIFICATE-----", pos)) != std::string::npos; ++pos) ++blocks;
    return static_cast<size_t>(n) == blocks ? n : -1;
}

// A throwaway CA and a leaf certificate for localhost / 127.0.0.1 issued by it.
struct TestPki {
    dgtest::TempDir dir;
    std::string openssl;
    bool ok = false;

    std::string path(const char* name) const { return dir.path + "/" + name; }

    // Creates `<prefix>ca.pem/.key` (CA) and, if `leaf`, `<prefix>leaf.pem/.key`.
    bool make_ca(const std::string& prefix, bool leaf) {
        const std::string o = "'" + openssl + "'";
        const std::string ca = path((prefix + "ca.pem").c_str()), cakey = path((prefix + "ca.key").c_str());
        if (!run(o + " req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2"
                     " -subj '/CN=Dringg Throwaway Test CA " + prefix + "'"
                     " -addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign,cRLSign"
                     " -keyout '" + cakey + "' -out '" + ca + "'")) {
            return false;
        }
        if (!leaf) return true;
        const std::string ext = path("leaf.ext");
        if (!write_file(ext, "basicConstraints=CA:FALSE\nkeyUsage=critical,digitalSignature\n"
                             "extendedKeyUsage=serverAuth\nsubjectAltName=DNS:localhost,IP:127.0.0.1\n")) {
            return false;
        }
        const std::string key = path((prefix + "leaf.key").c_str()), csr = path("leaf.csr"),
                          crt = path((prefix + "leaf.pem").c_str());
        return run(o + " req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=localhost -keyout '" +
                   key + "' -out '" + csr + "'") &&
               run(o + " x509 -req -in '" + csr + "' -CA '" + ca + "' -CAkey '" + cakey +
                   "' -CAcreateserial -days 1 -extfile '" + ext + "' -out '" + crt + "'");
    }

    TestPki() {
        openssl = dgtest::find_openssl();
        ok = !openssl.empty() && !dir.path.empty() && make_ca("", true);
    }
};

// `openssl s_server` presenting the throwaway leaf certificate (any TLS version
// the client allows). -naccept 1: exits after the first connection, which
// flushes its log.
struct LeafServer {
    const TestPki& pki;
    uint16_t port = 0;
    std::string pid;

    explicit LeafServer(const TestPki& p) : pki(p) {}

    std::string log() const { return read_file(pki.path("server.log")); }

    bool start() {
        {
            dgtest::TcpListener probe;
            port = probe.port;
        }
        const std::string cmd = "sleep 60 | '" + pki.openssl + "' s_server -accept 127.0.0.1:" + std::to_string(port) +
                                " -cert '" + pki.path("leaf.pem") + "' -key '" + pki.path("leaf.key") +
                                "' -naccept 1 >'" + pki.path("server.log") + "' 2>&1 & echo $! >'" +
                                pki.path("pid") + "'";
        if (std::system(cmd.c_str()) != 0) return false;
        std::this_thread::sleep_for(std::chrono::milliseconds(700));
        pid = read_file(pki.path("pid"));
        while (!pid.empty() && (pid.back() == '\n' || pid.back() == '\r')) pid.pop_back();
        return !pid.empty() && std::system(("kill -0 " + pid + " 2>/dev/null").c_str()) == 0;
    }

    bool wait_log(const char* needle, std::chrono::milliseconds timeout) const {
        const auto deadline = std::chrono::steady_clock::now() + timeout;
        while (std::chrono::steady_clock::now() < deadline) {
            if (log().find(needle) != std::string::npos) return true;
            std::this_thread::sleep_for(std::chrono::milliseconds(50));
        }
        return false;
    }

    ~LeafServer() {
        if (!pid.empty() && std::system(("kill " + pid + " 2>/dev/null").c_str()) != 0) {
            // already gone
        }
    }
};

struct TlsEngine {
    dgtest::RegRecorder rec;
    dgtest::LogCapture log;
    dg_engine* h = nullptr;
    dg_status status = DG_ERR_INTERNAL;
    std::string error;

    TlsEngine(int32_t trust_mode, const char* ca_file) {
        dg_engine_config c = dgtest::base_config(&dgtest::RegRecorder::callback, &rec);
        c.enable_tls = 1;
        c.tls_trust_mode = trust_mode;
        c.tls_ca_file = ca_file;
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &log;
        status = dg_engine_create(&c, &h);
        error = dg_last_error_message();
    }
    ~TlsEngine() {
        if (h) CHECK(dg_engine_destroy(h) == DG_OK);
    }
    dg_account_id add_tls_account(const std::string& domain) {
        dg_account_config a = dgtest::account_config("bob", domain.c_str());
        a.transport = DG_TRANSPORT_TLS;
        a.register_on_add = 1;
        dg_account_id id = 0;
        const dg_status st = dg_account_add(h, &a, &id);
        REQUIRE_MESSAGE(st == DG_OK, dg_last_error_message());
        return id;
    }
    bool logged(const std::string& needle) {
        for (const auto& l : log.snapshot()) {
            if (l.find(needle) != std::string::npos) return true;
        }
        return false;
    }
};

} // namespace

TEST_CASE("PEM normalisation keeps decodable certificates only") {
    TestPki pki;
    if (!pki.ok) {
        MESSAGE("no OpenSSL 3 command line tool found (set DRINGG_OPENSSL): skipped");
        return;
    }
    REQUIRE(pki.make_ca("b-", false));
    const std::string a = read_file(pki.path("ca.pem"));
    const std::string b = read_file(pki.path("b-ca.pem"));

    SUBCASE("two certificates, a duplicate, a corrupt block and other PEM types") {
        std::string corrupt = b;
        {  // drop the second base64 line: still valid base64, but truncated DER
            const size_t l1 = corrupt.find('\n') + 1;
            const size_t l2 = corrupt.find('\n', l1) + 1;
            const size_t l3 = corrupt.find('\n', l2) + 1;
            corrupt.erase(l2, l3 - l2);
        }
        std::string trusted = a;  // an OpenSSL TRUSTED CERTIFICATE block is never re-encoded as plain
        trusted.replace(trusted.find("BEGIN CERTIFICATE"), 17, "BEGIN TRUSTED CERTIFICATE");
        trusted.replace(trusted.find("END CERTIFICATE"), 15, "END TRUSTED CERTIFICATE");
        const std::string key = read_file(pki.path("ca.key"));
        const std::string text = "junk\n" + a + key + corrupt + trusted + a + b + "-----BEGIN CERTIFICATE-----\nAAAA";
        Bundle out;
        CHECK(dringg::trust::append_pem_certs(text, out) == 2);
        CHECK(out.count == 2);
        CHECK(count_parseable(out.pem) == 2);
        CHECK(out.pem.find("PRIVATE KEY") == std::string::npos);
        CHECK(out.pem.find("TRUSTED") == std::string::npos);
    }
    SUBCASE("DER input") {
        BIO* bio = BIO_new_mem_buf(a.data(), static_cast<int>(a.size()));
        X509* x = PEM_read_bio_X509(bio, nullptr, nullptr, nullptr);
        BIO_free(bio);
        REQUIRE(x != nullptr);
        unsigned char* der = nullptr;
        const int len = i2d_X509(x, &der);
        X509_free(x);
        REQUIRE(len > 0);
        Bundle out;
        CHECK(dringg::trust::append_der_cert(der, static_cast<size_t>(len), out));
        CHECK_FALSE(dringg::trust::append_der_cert(der, static_cast<size_t>(len) / 2, out));
        OPENSSL_free(der);
        CHECK(out.count == 1);
        CHECK(count_parseable(out.pem) == 1);
    }
}

TEST_CASE("Linux-style trust store discovery order") {
    TestPki pki;
    if (!pki.ok) {
        MESSAGE("no OpenSSL 3 command line tool found (set DRINGG_OPENSSL): skipped");
        return;
    }
    REQUIRE(pki.make_ca("b-", false));
    REQUIRE(pki.make_ca("c-", false));
    const std::string d = pki.dir.path;
    REQUIRE(run("mkdir '" + d + "/envdir' '" + d + "/hashdir' '" + d + "/emptydir'"));
    REQUIRE(write_file(d + "/empty.crt", ""));
    REQUIRE(write_file(d + "/junk.crt", "not a certificate\n"));
    REQUIRE(run("cp '" + d + "/ca.pem' '" + d + "/bundle.crt'"));
    REQUIRE(run("cp '" + d + "/b-ca.pem' '" + d + "/envdir/one.pem'"));
    REQUIRE(run("cp '" + d + "/c-ca.pem' '" + d + "/envdir/two.pem'"));
    REQUIRE(run("cp '" + d + "/c-ca.pem' '" + d + "/hashdir/c.pem' && ln -s c.pem '" + d + "/hashdir/abcdef12.0'"));

    dringg::trust::SearchPaths paths;
    paths.files = {d + "/missing.crt", d + "/empty.crt", d + "/junk.crt", d + "/bundle.crt"};
    paths.dirs = {d + "/emptydir", d + "/hashdir"};

    SUBCASE("first usable well-known file wins over directories") {
        Bundle b = dringg::trust::discover_posix(nullptr, nullptr, paths);
        CHECK(b.count == 1);
        CHECK(b.source == d + "/bundle.crt");
    }
    SUBCASE("SSL_CERT_FILE overrides the well-known locations") {
        const std::string env = d + "/b-ca.pem";
        Bundle b = dringg::trust::discover_posix(env.c_str(), nullptr, paths);
        CHECK(b.count == 1);
        CHECK(b.source == "SSL_CERT_FILE=" + env);
    }
    SUBCASE("SSL_CERT_DIR (colon-separated) is read, together with SSL_CERT_FILE") {
        const std::string env_dir = d + "/emptydir:" + d + "/envdir";
        Bundle only_dir = dringg::trust::discover_posix(nullptr, env_dir.c_str(), paths);
        CHECK(only_dir.count == 2);
        const std::string env_file = d + "/ca.pem";
        Bundle both = dringg::trust::discover_posix(env_file.c_str(), env_dir.c_str(), paths);
        CHECK(both.count == 3);
        CHECK(both.source.find("SSL_CERT_FILE") != std::string::npos);
        CHECK(both.source.find("SSL_CERT_DIR") != std::string::npos);
    }
    SUBCASE("unusable environment values fall back to the well-known locations") {
        const std::string bad = d + "/junk.crt";
        const std::string bad_dir = d + "/emptydir";
        Bundle b = dringg::trust::discover_posix(bad.c_str(), bad_dir.c_str(), paths);
        CHECK(b.source == d + "/bundle.crt");
    }
    SUBCASE("directory fallback de-duplicates symlinked hash names") {
        dringg::trust::SearchPaths dirs_only;
        dirs_only.files = {d + "/missing.crt"};
        dirs_only.dirs = paths.dirs;
        Bundle b = dringg::trust::discover_posix(nullptr, nullptr, dirs_only);
        CHECK(b.count == 1);
        CHECK(b.source == d + "/hashdir");
    }
    SUBCASE("nothing usable: empty") {
        dringg::trust::SearchPaths none;
        none.files = {d + "/missing.crt", d + "/junk.crt"};
        none.dirs = {d + "/emptydir"};
        CHECK(dringg::trust::discover_posix("", "", none).count == 0);
    }
}

TEST_CASE("system trust anchors load on macOS and Linux") {
    dringg::trust::SystemResult r = dringg::trust::load_system_anchors();
    MESSAGE(r.detail);
#if defined(__APPLE__) || (defined(__linux__) && !defined(__ANDROID__))
    REQUIRE(r.status == dringg::trust::SystemStatus::ok);
    CHECK(r.bundle.count >= 50);  // every desktop OS ships well over 100 public roots
    CHECK(count_parseable(r.bundle.pem) == static_cast<int>(r.bundle.count));
#else
    CHECK(r.status == dringg::trust::SystemStatus::unsupported);
#endif
}

TEST_CASE("TLS trust configuration is validated at engine creation") {
    SUBCASE("FILE_ONLY without tls_ca_file is INVALID_ARG") {
        TlsEngine e(DG_TLS_TRUST_FILE_ONLY, nullptr);
        CHECK(e.status == DG_ERR_INVALID_ARG);
        CHECK(e.error.find("tls_ca_file") != std::string::npos);
    }
    SUBCASE("FILE_ONLY without tls_ca_file is INVALID_ARG even without TLS") {
        dg_engine_config c = dgtest::base_config();
        c.tls_trust_mode = DG_TLS_TRUST_FILE_ONLY;
        dg_engine* h = nullptr;
        CHECK(dg_engine_create(&c, &h) == DG_ERR_INVALID_ARG);
        CHECK(h == nullptr);
    }
    SUBCASE("unknown trust mode is INVALID_ARG") {
        TlsEngine e(7, nullptr);
        CHECK(e.status == DG_ERR_INVALID_ARG);
        TlsEngine n(-1, nullptr);
        CHECK(n.status == DG_ERR_INVALID_ARG);
    }
    SUBCASE("tls_ca_file that is missing, empty or not PEM is INVALID_ARG in both modes") {
        dgtest::TempDir dir;
        const std::string junk = dir.path + "/junk.pem";
        REQUIRE(write_file(junk, "-----BEGIN CERTIFICATE-----\nnope\n-----END CERTIFICATE-----\n"));
        for (int32_t mode : {DG_TLS_TRUST_SYSTEM, DG_TLS_TRUST_FILE_ONLY}) {
            CAPTURE(mode);
            TlsEngine missing(mode, "/nonexistent/dringg-ca.pem");
            CHECK(missing.status == DG_ERR_INVALID_ARG);
            TlsEngine empty(mode, "");
            CHECK(empty.status == DG_ERR_INVALID_ARG);
            TlsEngine bad(mode, junk.c_str());
            CHECK(bad.status == DG_ERR_INVALID_ARG);
        }
    }
#if defined(__APPLE__) || (defined(__linux__) && !defined(__ANDROID__))
    SUBCASE("SYSTEM mode (zero-initialised config) loads the system store") {
        TlsEngine e(DG_TLS_TRUST_SYSTEM, nullptr);
        REQUIRE(e.status == DG_OK);
        CHECK(e.logged("trust anchors"));
    }
#endif
}

TEST_CASE("TLS verification against a throwaway CA per trust mode") {
    TestPki pki;
    if (!pki.ok) {
        MESSAGE("no OpenSSL 3 command line tool found (set DRINGG_OPENSSL): TLS trust test skipped");
        return;
    }
    const std::string ca = pki.path("ca.pem");

    SUBCASE("SYSTEM + tls_ca_file: the throwaway CA is an additional anchor, REGISTER arrives") {
        LeafServer server(pki);
        REQUIRE(server.start());
        {
            TlsEngine e(DG_TLS_TRUST_SYSTEM, ca.c_str());
            REQUIRE(e.status == DG_OK);
            const dg_account_id id = e.add_tls_account("localhost:" + std::to_string(server.port));
            std::this_thread::sleep_for(std::chrono::seconds(2));
            CHECK(e.rec.for_account(id).back().state == DG_REG_IN_PROGRESS);  // not failed at TLS
        }
        CHECK(server.wait_log("REGISTER sip:", std::chrono::seconds(10)));
    }
#if defined(__APPLE__) || (defined(__linux__) && !defined(__ANDROID__))
    SUBCASE("SYSTEM without tls_ca_file: the throwaway CA is NOT trusted") {
        LeafServer server(pki);
        REQUIRE(server.start());
        {
            TlsEngine e(DG_TLS_TRUST_SYSTEM, nullptr);
            REQUIRE(e.status == DG_OK);
            const dg_account_id id = e.add_tls_account("localhost:" + std::to_string(server.port));
            const int first_failure = e.rec.wait_for(id, DG_REG_FAILED);
            REQUIRE(first_failure >= 0);
            const auto evs = e.rec.for_account(id);
            // The first failure is the handshake's (later retries may hit the
            // already-exited s_server with other reasons).
            std::string reason = evs[static_cast<size_t>(first_failure)].reason;
            for (auto& ch : reason) ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
            CHECK_MESSAGE(reason.find("verif") != std::string::npos, "reason: " << reason);
            for (const auto& ev : evs) CHECK(ev.state != DG_REG_REGISTERED);
        }
        CHECK(server.wait_log("ACCEPT", std::chrono::seconds(10)));
        CHECK(server.log().find("REGISTER sip:") == std::string::npos);
    }
#endif
    SUBCASE("FILE_ONLY + tls_ca_file: accepted, REGISTER arrives") {
        LeafServer server(pki);
        REQUIRE(server.start());
        {
            TlsEngine e(DG_TLS_TRUST_FILE_ONLY, ca.c_str());
            REQUIRE(e.status == DG_OK);
            CHECK(e.logged("TLS: 1 trust anchors"));
            const dg_account_id id = e.add_tls_account("localhost:" + std::to_string(server.port));
            std::this_thread::sleep_for(std::chrono::seconds(2));
            CHECK(e.rec.for_account(id).back().state == DG_REG_IN_PROGRESS);
        }
        CHECK(server.wait_log("REGISTER sip:", std::chrono::seconds(10)));
    }
    SUBCASE("FILE_ONLY with an unrelated CA: rejected") {
        REQUIRE(pki.make_ca("other-", false));
        const std::string other = pki.path("other-ca.pem");
        LeafServer server(pki);
        REQUIRE(server.start());
        {
            TlsEngine e(DG_TLS_TRUST_FILE_ONLY, other.c_str());
            REQUIRE(e.status == DG_OK);
            const dg_account_id id = e.add_tls_account("localhost:" + std::to_string(server.port));
            REQUIRE(e.rec.wait_for(id, DG_REG_FAILED) >= 0);
        }
        CHECK(server.wait_log("ACCEPT", std::chrono::seconds(10)));
        CHECK(server.log().find("REGISTER sip:") == std::string::npos);
    }
}

// Needs the internet: DRINGG_NET_TESTS=1.
//
// Technique: there is no reliably reachable public SIP-over-TLS registrar, so
// the TLS account points at a well-known public HTTPS host on port 443 purely
// to exercise certificate verification in SYSTEM mode. The handshake (chain to
// a system root + host-name match) either succeeds - PJSIP logs "TLS transport
// ... is connected to ..." only after the handshake, verification included,
// and the registration later fails for SIP reasons (the HTTP server does not
// speak SIP, typically "End of file") - or it fails with a verification error.
// The test asserts the former: the connected line was logged and the failure
// reason is not a certificate-verification error. (A "TX REGISTER" log line
// is NOT proof: PJSIP logs it before the transport connects.) A negative control against a host whose
// certificate is self-signed shows the same check does detect verification
// failures.
TEST_CASE("SYSTEM trust verifies a publicly trusted server (DRINGG_NET_TESTS=1)") {
    const char* net = std::getenv("DRINGG_NET_TESTS");
    if (!net || std::string(net) != "1") {
        MESSAGE("DRINGG_NET_TESTS != 1: public trust test skipped");
        return;
    }
    auto lower = [](std::string s) {
        for (auto& ch : s) ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
        return s;
    };
    auto run_against = [&](const std::string& domain, bool& handshake_ok, std::string& reason) {
        dgtest::RegRecorder rec;
        dgtest::LogCapture log;
        dg_engine_config c = dgtest::base_config(&dgtest::RegRecorder::callback, &rec);
        c.enable_tls = 1;
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &log;
        c.log_level = DG_LOG_DEBUG;  // SIP message logging (TX lines)
        dg_engine* h = nullptr;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        dg_account_config a = dgtest::account_config("bob", domain.c_str());
        a.transport = DG_TRANSPORT_TLS;
        a.register_on_add = 1;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        rec.wait_for(id, DG_REG_FAILED, 0, std::chrono::seconds(40));
        const auto evs = rec.for_account(id);
        reason = evs.empty() ? "" : evs.back().reason;
        handshake_ok = false;
        for (const auto& l : log.snapshot()) {
            const std::string ll = lower(l);
            if (ll.find("tls") != std::string::npos && ll.find("verif") == std::string::npos &&
                (ll.find("state changed to connected") != std::string::npos || ll.find("is connected") != std::string::npos)) {
                handshake_ok = true;  // handshake (incl. verification) completed
            }
        }
        CHECK(dg_engine_destroy(h) == DG_OK);
    };

    bool sent = false;
    std::string reason;
    run_against("www.google.com:443", sent, reason);
    MESSAGE("public host: handshake_ok=" << sent << " reason=" << reason);
    CHECK(sent);
    CHECK(lower(reason).find("verif") == std::string::npos);
    CHECK(lower(reason).find("certificate") == std::string::npos);

    bool control_ok = true;
    std::string control_reason;
    run_against("self-signed.badssl.com:443", control_ok, control_reason);
    MESSAGE("negative control: handshake_ok=" << control_ok << " reason=" << control_reason);
    CHECK_FALSE(control_ok);
    CHECK(lower(control_reason).find("verif") != std::string::npos);
}

#endif // !_WIN32
