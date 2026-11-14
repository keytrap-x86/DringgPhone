// CORE-041: failure reasons, address families of accounts, the system
// resolver seam and IPv6 over loopback (the Via/Contact source address and
// the REGISTER diagnostics: test_source_addr.cpp).
//
// Field report: an iPhone with a Tailscale-style VPN (utun, 100.64/10 address)
// published the VPN address for UDP and TCP and its REGISTERs to a registrar
// outside the VPN got no answer (408). The tests below make the published
// address differ from the route source (the published one is whatever
// pj_gethostip picked: a LAN or VPN address of the test host; with the
// injected route lookup an address that is not on the host at all) and check
// what goes on the wire.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "account_manager.hpp"
#include "engine.hpp"
#include "system_resolver.hpp"
#include "validate.hpp"

#include <pjsua2.hpp>

#include <chrono>
#include <cstring>
#include <fstream>
#include <map>
#include <sstream>
#include <memory>
#include <mutex>
#include <optional>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;

struct TestEngine {
    dgtest::EventLog log;
    dgtest::LogCapture logs;
    dg_engine* h = nullptr;
    explicit TestEngine(bool tls = false, uint16_t udp_port = 0) {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &logs;
        c.udp_port = udp_port;
        if (tls) dgtest::enable_tls(c);
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~TestEngine() {
        if (h) CHECK(dg_engine_destroy(h) == DG_OK);
    }
    dg_account_id account(const std::string& domain, dg_transport t, bool reg = true) {
        dg_account_config a = dgtest::account_config("alice", domain.c_str());
        a.transport = t;
        a.register_on_add = reg ? 1 : 0;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }
    std::string published_udp() {
        std::string out;
        REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
            pjsua_transport_info info;
            if (pjsua_transport_get_info(h->impl.transport_id(DG_TRANSPORT_UDP, false), &info) == PJ_SUCCESS) {
                out.assign(info.local_name.host.ptr, static_cast<size_t>(info.local_name.host.slen));
            }
            return DG_OK;
        }) == DG_OK);
        return out;
    }
    std::optional<dringg::AccountBinding> binding(dg_account_id id) {
        std::optional<dringg::AccountBinding> b;
        REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
            b = h->impl.accounts().binding(id);
            return DG_OK;
        }) == DG_OK);
        return b;
    }
    bool logged(const std::string& needle) {
        for (const auto& l : logs.snapshot()) {
            if (l.find(needle) != std::string::npos) return true;
        }
        return false;
    }
};

} // namespace

TEST_CASE("diagnostics: a REGISTER without answer is reported as no response from the IPv4 address") {
    struct Timers {
        unsigned t1 = pjsip_cfg()->tsx.t1, td = pjsip_cfg()->tsx.td;
        Timers() { pjsip_cfg()->tsx.t1 = 100, pjsip_cfg()->tsx.td = 1500; }
        ~Timers() { pjsip_cfg()->tsx.t1 = t1, pjsip_cfg()->tsx.td = td; }
    } timers;
    dgtest::UdpSink silent;  // receives, never answers
    TestEngine e;
    const dg_account_id acc = e.account("127.0.0.1:" + std::to_string(silent.port), DG_TRANSPORT_UDP);
    dgtest::AnyEvent failed;
    REQUIRE(e.log.wait_for(
        [&](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_REG_STATE && ev.account_id == acc && ev.reg_state == DG_REG_FAILED;
        },
        &failed, 0, 20s));
    CHECK(failed.sip_status == 408);
    CHECK(failed.reason.rfind("no answer from the server (nothing received over IPv4; 408", 0) == 0);
}

// ---- system resolver seam (fake backend) ------------------------------------------------

namespace {

using dringg::sysdns::Address;
using dringg::sysdns::Answer;
using dringg::sysdns::Outcome;

Address v4(uint8_t a, uint8_t b, uint8_t c, uint8_t d, uint16_t port = 0) {
    Address x;
    x.ip = {a, b, c, d};
    x.port = port;
    return x;
}
Address v6_loopback(uint16_t port = 0) {
    Address x;
    x.v6 = true;
    x.ip[15] = 1;
    x.port = port;
    return x;
}

class FakeBackend final : public dringg::sysdns::Backend {
public:
    std::map<std::string, Answer> answers;  // by host; written before the engine starts
    std::chrono::milliseconds delay{0};
    std::mutex mutex;
    std::vector<dringg::sysdns::Query> seen;

    Answer lookup(const dringg::sysdns::Query& q) override {
        {
            std::lock_guard<std::mutex> lock(mutex);
            seen.push_back(q);
        }
        std::this_thread::sleep_for(delay);
        auto it = answers.find(q.host);
        if (it == answers.end()) {
            Answer a;
            a.outcome = Outcome::nxdomain;
            return a;
        }
        Answer a = it->second;
        for (auto& x : a.addrs) x.name = q.host;
        return a;
    }
};

struct FakeResolver {
    std::shared_ptr<FakeBackend> backend = std::make_shared<FakeBackend>();
    FakeResolver() { dringg::Engine::set_system_resolver_for_testing(backend); }
    ~FakeResolver() { dringg::Engine::set_system_resolver_for_testing(nullptr); }
    void set(const std::string& host, std::vector<Address> addrs) {
        Answer a;
        a.outcome = Outcome::ok;
        a.addrs = std::move(addrs);
        backend->answers[host] = std::move(a);
    }
};

dgtest::AnyEvent wait_failed(TestEngine& e, dg_account_id acc, std::chrono::milliseconds timeout = 20s) {
    dgtest::AnyEvent failed;
    REQUIRE(e.log.wait_for(
        [&](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_REG_STATE && ev.account_id == acc && ev.reg_state == DG_REG_FAILED;
        },
        &failed, 0, timeout));
    return failed;
}

} // namespace

TEST_CASE("system resolver: address selection policy table") {
    using dringg::sysdns::select_addresses;
    using dringg::sysdns::Selection;
    std::vector<Address> both = {v4(192, 0, 2, 1), v6_loopback()};
    Selection udp;  // unbound UDP, dual stack, IPv4 preferred
    auto r = select_addresses(both, udp);
    REQUIRE(r.size() == 2);
    CHECK_FALSE(r[0].v6);
    udp.prefer_v6 = true;  // IPv6-only network
    r = select_addresses(both, udp);
    REQUIRE(r.size() == 2);
    CHECK(r[0].v6);
    Selection tcp4;
    tcp4.v4_only = true;  // TCP/TLS account bound to the IPv4 listener
    r = select_addresses(both, tcp4);
    REQUIRE(r.size() == 1);
    CHECK_FALSE(r[0].v6);
    Selection six;
    six.v6_only = true;  // bound to an IPv6 transport (NAT64: synthesised addresses)
    r = select_addresses({v4(192, 0, 2, 1)}, six);
    CHECK(r.empty());
    Selection no6;
    no6.have_v6 = false;  // no UDP6 transport (no IPv6 on this host)
    r = select_addresses(both, no6);
    REQUIRE(r.size() == 1);
    CHECK_FALSE(r[0].v6);
    // SRV priority first, then weight; within a priority the preferred family.
    Address p10 = v4(192, 0, 2, 10);
    p10.priority = 10;
    Address p5 = v6_loopback();
    p5.priority = 5;
    Address p5b = v4(192, 0, 2, 5);
    p5b.priority = 5;
    r = select_addresses({p10, p5, p5b}, Selection{});
    REQUIRE(r.size() == 3);
    CHECK(r[0].priority == 5);
    CHECK_FALSE(r[0].v6);
    CHECK(r[1].v6);
    CHECK(r[2].priority == 10);
}

TEST_CASE("system resolver (fake): A only and A+AAAA reach the IPv4 registrar, the URI keeps the host name") {
    FakeResolver fake;
    dgtest::UdpSink reg4;
    REQUIRE(reg4.valid());
    fake.set("a-only.test", {v4(127, 0, 0, 1)});
    fake.set("both.test", {v6_loopback(), v4(127, 0, 0, 1)});
    TestEngine e;
    CHECK(e.logged("DNS: system resolver (test backend"));
    e.account("a-only.test:" + std::to_string(reg4.port), DG_TRANSPORT_UDP);
    std::string msg;
    REQUIRE(reg4.wait_datagram(5s, &msg));
    CHECK(msg.rfind("REGISTER sip:a-only.test", 0) == 0);
    // Both families, IPv4 preferred on a network with IPv4: the IPv4 address
    // is used first although the backend listed the IPv6 one first.
    e.account("both.test:" + std::to_string(reg4.port), DG_TRANSPORT_UDP);
    REQUIRE(reg4.wait_datagram(5s, &msg));
    CHECK(msg.rfind("REGISTER sip:both.test", 0) == 0);
}

TEST_CASE("system resolver (fake): NXDOMAIN, timeout and no usable address have specific reasons, never a bare 408") {
    FakeResolver fake;
    fake.set("v6only.test", {v6_loopback()});
    SUBCASE("NXDOMAIN") {
        TestEngine e;
        const auto failed = wait_failed(e, e.account("missing.test:5060", DG_TRANSPORT_TCP));
        CHECK_MESSAGE(failed.reason.find("DNS: host name not found") != std::string::npos, failed.sip_status << " " << failed.reason);
        CHECK(failed.sip_status != 408);
    }
    SUBCASE("timeout (bounded at 10 s, below the 32 s transaction timeout)") {
        fake.backend->delay = 12s;
        TestEngine e;
        const auto t0 = std::chrono::steady_clock::now();
        const auto failed = wait_failed(e, e.account("slow.test:5060", DG_TRANSPORT_TCP), 30s);
        const auto took = std::chrono::steady_clock::now() - t0;
        CHECK(failed.reason.find("DNS lookup timed out") != std::string::npos);
        CHECK(took < 25s);
        CHECK(failed.sip_status != 408);
    }
    SUBCASE("only an IPv6 address, no IPv6 transport on this host") {
        dringg::Engine::set_transport_families_for_testing(dringg::Engine::IpFamilies{true, false});
        TestEngine e;
        const auto failed = wait_failed(e, e.account("v6only.test:5060", DG_TRANSPORT_TCP));
        dringg::Engine::set_transport_families_for_testing(std::nullopt);
        CHECK(failed.reason.find("no usable address for this network") != std::string::npos);
    }
}

TEST_CASE("system resolver (real): a name that does not exist fails fast with the NXDOMAIN reason") {
#if !defined(__APPLE__)
    MESSAGE("the system resolver is the default on Apple platforms only");
#else
    TestEngine e;
    const auto t0 = std::chrono::steady_clock::now();
    const auto failed = wait_failed(e, e.account("dringg-no-such-host.invalid:5060", DG_TRANSPORT_UDP));
    CHECK(std::chrono::steady_clock::now() - t0 < 5s);
    CHECK(failed.reason.find("DNS: host name not found") != std::string::npos);
#endif
}

TEST_CASE("system resolver (real): localhost from the hosts file reaches a loopback registrar") {
#if !defined(__APPLE__)
    MESSAGE("the system resolver is the default on Apple platforms only");
#else
    dgtest::UdpSink registrar;
    TestEngine e;
    CHECK(e.logged("DNS: system resolver (getaddrinfo + DNS-SD"));
    e.account("localhost:" + std::to_string(registrar.port), DG_TRANSPORT_UDP);
    std::string msg;
    REQUIRE(registrar.wait_datagram(5s, &msg));
    CHECK(msg.rfind("REGISTER sip:localhost", 0) == 0);
#endif
}

#if !defined(_WIN32)
TEST_CASE("system resolver (fake): TLS verifies the certificate against the host name, not the resolved literal") {
    // The certificate names DNS:localhost and IP:127.0.0.1. "other.test"
    // resolves to 127.0.0.1 too: verified against the literal it would pass;
    // it must be refused because the name does not match.
    const std::string openssl = dgtest::find_openssl();
    dgtest::TempDir dir;
    if (openssl.empty() || dir.path.empty()) {
        MESSAGE("no OpenSSL 3 command line tool: skipped");
        return;
    }
    const std::string o = "'" + openssl + "'", d = dir.path;
    REQUIRE(std::system((o + " req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1"
                             " -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 -keyout '" +
                         d + "/k.pem' -out '" + d + "/c.pem' >/dev/null 2>&1")
                            .c_str()) == 0);
    auto start_server = [&](uint16_t& port, const std::string& log) {
        {
            dgtest::TcpListener probe;
            port = probe.port;
        }
        const std::string run = "sleep 20 | " + o + " s_server -naccept 1 -accept 127.0.0.1:" + std::to_string(port) +
                                " -cert '" + d + "/c.pem' -key '" + d + "/k.pem' >'" + log + "' 2>&1 &";
        REQUIRE(std::system(run.c_str()) == 0);
        std::this_thread::sleep_for(700ms);
    };
    FakeResolver fake;
    fake.set("other.test", {v4(127, 0, 0, 1)});
    fake.set("localhost", {v4(127, 0, 0, 1)});
    dgtest::EventLog log;
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
    c.enable_tls = 1;
    const std::string ca = d + "/c.pem";
    c.tls_ca_file = ca.c_str();
    c.tls_trust_mode = DG_TLS_TRUST_FILE_ONLY;
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    auto add = [&](const std::string& domain) {
        dg_account_config a = dgtest::account_config("alice", domain.c_str());
        a.transport = DG_TRANSPORT_TLS;
        a.register_on_add = 1;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    };
    uint16_t bad_port = 0, good_port = 0;
    start_server(bad_port, d + "/bad.log");
    const dg_account_id bad = add("other.test:" + std::to_string(bad_port));
    dgtest::AnyEvent failed;
    REQUIRE(log.wait_for(
        [&](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_REG_STATE && ev.account_id == bad && ev.reg_state == DG_REG_FAILED;
        },
        &failed, 0, 15s));
    std::string reason = failed.reason;
    for (auto& ch : reason) ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
    CHECK_MESSAGE(reason.find("verif") != std::string::npos, "reason: " << failed.reason);
    start_server(good_port, d + "/good.log");
    add("localhost:" + std::to_string(good_port));
    std::this_thread::sleep_for(2s);
    CHECK(dg_engine_destroy(h) == DG_OK);
    std::this_thread::sleep_for(300ms);
    std::ifstream good(d + "/good.log");
    std::stringstream ss;
    ss << good.rdbuf();
    CHECK_MESSAGE(ss.str().find("REGISTER sip:localhost") != std::string::npos, "server log: " << ss.str());
}
#endif

// ---- IPv6 over loopback (SIPp on [::1]) ------------------------------------------------

namespace {

// A socket of `type` bound to [::1]:port (0: ephemeral).
dgtest::socket_t bind_v6_loopback(int type, uint16_t& port) {
    dgtest::ensure_sockets();
    dgtest::socket_t s = ::socket(AF_INET6, type, 0);
    if (s == dgtest::kInvalidSocket) return s;
    sockaddr_in6 a{};
    a.sin6_family = AF_INET6;
    a.sin6_addr = in6addr_loopback;
    a.sin6_port = htons(port);
    dgtest::sock_len_t len = sizeof(a);
    if (::bind(s, reinterpret_cast<sockaddr*>(&a), len) != 0 ||
        ::getsockname(s, reinterpret_cast<sockaddr*>(&a), &len) != 0) {
        dgtest::close_socket(s);
        return dgtest::kInvalidSocket;
    }
    port = ntohs(a.sin6_port);
    return s;
}

// [::1] usable here? (Docker's default bridge network has no IPv6.)
bool ipv6_loopback() {
    uint16_t port = 0;
    const dgtest::socket_t s = bind_v6_loopback(SOCK_DGRAM, port);
    if (s == dgtest::kInvalidSocket) {
        MESSAGE("SKIPPED: no IPv6 loopback ([::1]) on this host");
        return false;
    }
    dgtest::close_socket(s);
    return true;
}

struct UdpSink6 {
    dgtest::socket_t fd = dgtest::kInvalidSocket;
    uint16_t port = 0;
    UdpSink6() { fd = bind_v6_loopback(SOCK_DGRAM, port); }
    ~UdpSink6() {
        if (fd != dgtest::kInvalidSocket) dgtest::close_socket(fd);
    }
    UdpSink6(const UdpSink6&) = delete;
    UdpSink6& operator=(const UdpSink6&) = delete;
    bool wait_datagram(std::chrono::milliseconds timeout) {
        if (!dgtest::wait_readable(fd, static_cast<int>(timeout.count()))) return false;
        char buf[4096];
        return dgtest::recv_some(fd, buf, sizeof(buf)) >= 0;
    }
};

struct TransportFamilies {
    explicit TransportFamilies(dringg::Engine::IpFamilies f) { dringg::Engine::set_transport_families_for_testing(f); }
    ~TransportFamilies() { dringg::Engine::set_transport_families_for_testing(std::nullopt); }
};
struct NetworkFamilies {
    explicit NetworkFamilies(dringg::Engine::IpFamilies f) { dringg::Engine::set_network_families_for_testing(f); }
    ~NetworkFamilies() { dringg::Engine::set_network_families_for_testing(std::nullopt); }
};

// A registrar serves every REGISTER (PJSUA re-registers once when the
// registrar's view of our address differs from its Contact).
const std::vector<std::string> kMany = {"-m", "1000", "-deadcall_wait", "0"};

// SIPp options for a peer on [::1] (later options override the harness's -i/-t).
std::vector<std::string> v6_sipp(bool tcp, std::vector<std::string> extra = {}) {
    std::vector<std::string> args = {"-i", "::1", "-t", tcp ? "t1" : "u1"};
    args.insert(args.end(), extra.begin(), extra.end());
    return args;
}

int udp6_id(TestEngine& e) {
    int id = -1;
    REQUIRE(e.h->impl.run_on_engine([&]() -> dg_status {
        id = e.h->impl.transport_id(DG_TRANSPORT_UDP, true);
        return DG_OK;
    }) == DG_OK);
    return id;
}

bool no_failed(TestEngine& e, dg_account_id acc) {
    for (const auto& ev : e.log.snapshot()) {
        if (ev.type == DG_EVENT_REG_STATE && ev.account_id == acc && ev.reg_state == DG_REG_FAILED) return false;
    }
    return true;
}

long long ms_since(std::chrono::steady_clock::time_point t0) {
    return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now() - t0).count();
}

} // namespace

TEST_CASE("ipv6: UDP and TCP registration to an IPv6 literal registrar [::1] (SIPp)") {
    if (!dgtest::sipp_available() || !ipv6_loopback()) return;
    for (const bool tcp : {false, true}) {
        CAPTURE(tcp);
        const uint16_t port = dgtest::reserve_udp_port();
        dgtest::Sipp registrar(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, v6_sipp(tcp, kMany));
        TestEngine e;
        const dg_account_id acc = e.account("[::1]:" + std::to_string(port), tcp ? DG_TRANSPORT_TCP : DG_TRANSPORT_UDP);
        const bool ok = e.log.wait_reg(acc, DG_REG_REGISTERED);
        if (!ok) {
            MESSAGE(registrar.report());
            for (const auto& l : e.logs.snapshot()) MESSAGE(l);
        }
        CHECK(ok);
        const auto b = e.binding(acc);
        REQUIRE(b.has_value());
        CHECK(b->v6);
        CHECK(b->transport_id >= 0);
        CHECK(e.logged("REGISTER sent to [::1]:" + std::to_string(port)));
    }
}

TEST_CASE("ipv6: registration to a host name with only an AAAA record (system resolver seam), UDP and TCP") {
    if (!dgtest::sipp_available() || !ipv6_loopback()) return;
    FakeResolver fake;
    fake.set("v6.test", {v6_loopback()});
    for (const bool tcp : {false, true}) {
        CAPTURE(tcp);
        const uint16_t port = dgtest::reserve_udp_port();
        dgtest::Sipp registrar(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, v6_sipp(tcp, kMany));
        TestEngine e;
        const auto t0 = std::chrono::steady_clock::now();
        const dg_account_id acc = e.account("v6.test:" + std::to_string(port), tcp ? DG_TRANSPORT_TCP : DG_TRANSPORT_UDP);
        const bool ok = e.log.wait_reg(acc, DG_REG_REGISTERED);
        if (!ok) MESSAGE(registrar.report());
        CHECK(ok);
        MESSAGE((tcp ? "TCP" : "UDP") << ": REGISTERED after " << ms_since(t0) << " ms");
        // TCP: the IPv4 listener cannot use an IPv6 address -> "no usable
        // address" -> fallback to IPv6 within the same attempt, no FAILED.
        CHECK(no_failed(e, acc));
    }
}

TEST_CASE("dual stack: A and AAAA, the server listens on IPv6 only -> registered over IPv6 within one attempt") {
    if (!dgtest::sipp_available() || !ipv6_loopback()) return;
    FakeResolver fake;
    fake.set("dual.test", {v4(127, 0, 0, 1), v6_loopback()});
    SUBCASE("TCP: IPv4 connection refused, IPv6 at once") {
        const uint16_t port = dgtest::reserve_udp_port();
        dgtest::Sipp registrar(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, v6_sipp(true, kMany));
        TestEngine e;
        const auto t0 = std::chrono::steady_clock::now();
        const dg_account_id acc = e.account("dual.test:" + std::to_string(port), DG_TRANSPORT_TCP);
        REQUIRE(e.log.wait_reg(acc, DG_REG_REGISTERED));
        const long long ms = ms_since(t0);
        MESSAGE("TCP dual stack: REGISTERED after " << ms << " ms");
        CHECK(ms < 3000);
        CHECK(e.binding(acc)->v6);
        CHECK(no_failed(e, acc));
    }
    SUBCASE("UDP: IPv4 unanswered until the transaction timeout (shortened to 1.5 s), then IPv6") {
        struct Timers {
            unsigned t1 = pjsip_cfg()->tsx.t1, td = pjsip_cfg()->tsx.td;
            Timers() { pjsip_cfg()->tsx.t1 = 100, pjsip_cfg()->tsx.td = 1500; }
            ~Timers() { pjsip_cfg()->tsx.t1 = t1, pjsip_cfg()->tsx.td = td; }
        } timers;
        const uint16_t port = dgtest::reserve_udp_port();
        dgtest::Sipp registrar(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, v6_sipp(false, kMany));
        TestEngine e;
        const auto t0 = std::chrono::steady_clock::now();
        const dg_account_id acc = e.account("dual.test:" + std::to_string(port), DG_TRANSPORT_UDP);
        REQUIRE(e.log.wait_reg(acc, DG_REG_REGISTERED, 15s));
        const long long ms = ms_since(t0);
        MESSAGE("UDP dual stack: REGISTERED after " << ms << " ms (one timer F + one round trip)");
        CHECK(ms < 6000);
        CHECK(e.binding(acc)->v6);
        CHECK(no_failed(e, acc));
    }
}

TEST_CASE("ipv6: outgoing call with RTP both ways, hold and resume (SIPp rtp_echo on [::1])") {
    if (!dgtest::sipp_available() || !ipv6_loopback()) return;
    const uint16_t uas_port = dgtest::reserve_udp_port();
    const uint16_t media_port = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_echo_v6.xml"), uas_port, {}, {},
                     v6_sipp(false, {"-mi", "::1", "-mp", std::to_string(media_port), "-rtp_echo"}));
    TestEngine e;
    const dg_account_id acc = e.account("[::1]:" + std::to_string(uas_port), DG_TRANSPORT_UDP, false);
    dg_call_id call = 0;
    const std::string dest = "sip:uas@[::1]:" + std::to_string(uas_port);
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &call) == DG_OK);
    const bool active = e.log.wait_call_state(call, DG_CALL_ACTIVE);
    if (!active) MESSAGE(uas.report());
    REQUIRE(active);
    auto rx = [&]() -> uint64_t {
        dg_call_stats s{};
        s.struct_size = sizeof(s);
        return dg_call_get_stats(e.h, call, &s) == DG_OK ? s.rx_packets : 0;
    };
    const auto deadline = std::chrono::steady_clock::now() + 5s;
    while (rx() < 20 && std::chrono::steady_clock::now() < deadline) std::this_thread::sleep_for(50ms);
    CHECK(rx() >= 20);  // our RTP went to [::1] and came back
    REQUIRE(dg_call_set_hold(e.h, call, 1) == DG_OK);
    CHECK(e.log.wait_media(call, DG_MEDIA_LOCAL_HOLD));
    const size_t n = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, call, 0) == DG_OK);
    CHECK(e.log.wait_media(call, DG_MEDIA_ACTIVE, n));
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    REQUIRE(e.log.wait_call_state(call, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
}

TEST_CASE("ipv6: incoming call over IPv6 is offered and answered") {
    if (!dgtest::sipp_available() || !ipv6_loopback()) return;
    const uint16_t engine_port = dgtest::reserve_udp_port();
    TestEngine e(false, engine_port);
    (void)e.account("[::1]:5060", DG_TRANSPORT_UDP, false);
    const std::string target = "sip:alice@[::1]:" + std::to_string(engine_port);
    dgtest::Sipp uac(dgtest::scenario("uac_call_v6.xml"), dgtest::reserve_udp_port(), {{"target", target}},
                     "[::1]:" + std::to_string(engine_port), v6_sipp(false, {"-mi", "::1"}));
    dgtest::AnyEvent incoming;
    const bool got = e.log.wait_for(
        [](const dgtest::AnyEvent& ev) { return ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_INCOMING; },
        &incoming);
    if (!got) MESSAGE(uac.report());
    REQUIRE(got);
    REQUIRE(dg_call_answer(e.h, incoming.call_id) == DG_OK);
    REQUIRE(e.log.wait_call_state(incoming.call_id, DG_CALL_ACTIVE));
    std::this_thread::sleep_for(500ms);
    CHECK(dg_call_hangup(e.h, incoming.call_id, 0) == DG_OK);
    REQUIRE(e.log.wait_call_state(incoming.call_id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uac);
}

TEST_CASE("ipv6: TCP and TLS accounts never send over UDP, also towards IPv6 addresses (R3 extended)") {
    if (!ipv6_loopback()) return;
    UdpSink6 udp;
    REQUIRE(udp.fd != dgtest::kInvalidSocket);
    TestEngine e(true);
    const std::string no_transport = "sip:x@[::1]:" + std::to_string(udp.port);
    for (const dg_transport t : {DG_TRANSPORT_TCP, DG_TRANSPORT_TLS}) {
        CAPTURE(t);
        for (const char* domain : {"127.0.0.1:1", "[::1]:1"}) {
            const dg_account_id acc = e.account(domain, t, false);
            for (const std::string& uri : {no_transport, no_transport + ";transport=udp"}) {
                dg_call_id call = 0;
                (void)dg_call_make(e.h, acc, uri.c_str(), &call);
            }
        }
    }
    CHECK_FALSE(udp.wait_datagram(1500ms));
}

TEST_CASE("transports: engine starts without IPv6 and without IPv4 (simulated bind failure)") {
    SUBCASE("no IPv6: one log line, IPv4 transports only") {
        TransportFamilies only4(dringg::Engine::IpFamilies{true, false});
        TestEngine e;
        CHECK(e.logged("IPv6 transports unavailable, continuing IPv4-only"));
        CHECK(udp6_id(e) < 0);
    }
    SUBCASE("no IPv4: IPv6 transports only, an IPv6 registrar works") {
        TransportFamilies only6(dringg::Engine::IpFamilies{false, true});
        if (!dgtest::sipp_available() || !ipv6_loopback()) return;
        const uint16_t port = dgtest::reserve_udp_port();
        dgtest::Sipp registrar(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, v6_sipp(false, kMany));
        TestEngine e;
        CHECK(e.logged("IPv4 transports unavailable, continuing IPv6-only"));
        const dg_account_id acc = e.account("[::1]:" + std::to_string(port), DG_TRANSPORT_UDP);
        CHECK(e.log.wait_reg(acc, DG_REG_REGISTERED));
    }
}

TEST_CASE("validation: bracketed IPv6 literals in domain and outbound proxy") {
    using dringg::validation::valid_account_host_port;
    for (const char* ok : {"[2001:db8::1]", "[2001:db8::1]:5060", "[::1]:5061", "[2001:DB8:0:0:0:0:0:1]",
                           "[64:ff9b::192.0.2.1]", "[fd7a:115c:a1e0::53]:53", "[::ffff:192.0.2.1]"}) {
        CAPTURE(ok);
        CHECK(valid_account_host_port(ok));
    }
    for (const char* bad : {"[abc]", "[1:2]", "[2001:db8::1", "[2001:db8::1]5060", "[2001:db8::1]:0",
                            "[2001:db8::1]:65536", "[fe80::1]", "[fe80::1%en0]", "[FE80::1]:5060", "[ff02::1]",
                            "[2001:db8:::1]", "[1:2:3:4:5:6:7:8:9]", "[::]", "[2001:db8::1:]", "[:2001:db8::1]",
                            "[12345::1]", "[::1.2.3]", "2001:db8::1"}) {
        CAPTURE(bad);
        CHECK_FALSE(valid_account_host_port(bad));
    }
    // End to end through dg_account_add and the call destination.
    TestEngine e;
    dg_account_config a = dgtest::account_config("alice", "[fe80::1%en0]:5060");
    dg_account_id id = 0;
    CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
    const dg_account_id ok = e.account("[::1]:5060", DG_TRANSPORT_UDP, false);
    bool have_udp6 = false;
    REQUIRE(e.h->impl.run_on_engine([&]() -> dg_status {
        have_udp6 = e.h->impl.transport_id(DG_TRANSPORT_UDP, true) >= 0;
        return DG_OK;
    }) == DG_OK);
    if (!have_udp6) {
        MESSAGE("SKIPPED (calls part): no IPv6 transport on this host");
        return;
    }
    dg_call_id call = 0;
    CHECK(dg_call_make(e.h, ok, "sip:bob@[::1]:5062", &call) == DG_OK);
    CHECK(dg_call_make(e.h, ok, "1001", &call) == DG_OK);  // completed to sip:1001@[::1]:5060
    CHECK(e.log.wait_for([&](const dgtest::AnyEvent& ev) {
        return ev.type == DG_EVENT_CALL_STATE && ev.remote_uri == "sip:1001@[::1]:5060";
    }));
}

TEST_CASE("address family decisions (pure)") {
    using namespace dringg::addrsel;
    CHECK(host_kind("[2001:db8::1]:5060") == HostKind::v6);
    CHECK(host_kind("192.0.2.1:5060") == HostKind::v4);
    CHECK(host_kind("192.0.2.1") == HostKind::v4);
    CHECK(host_kind("sip.example.com") == HostKind::name);
    Inputs dual;  // dual-stack network, both transports
    CHECK_FALSE(initial_v6(dual));
    CHECK(can_fall_back(dual, false));
    CHECK(can_fall_back(dual, true));
    Inputs v6only = dual;  // IPv6-only (NAT64) network
    v6only.net4 = false;
    CHECK(initial_v6(v6only));
    v6only.kind = HostKind::v4;  // IPv4 literal: NAT64 synthesis
    CHECK(initial_v6(v6only));
    Inputs lit4 = dual;
    lit4.kind = HostKind::v4;
    CHECK_FALSE(initial_v6(lit4));
    CHECK_FALSE(can_fall_back(lit4, false));
    Inputs lit6 = dual;
    lit6.kind = HostKind::v6;
    CHECK(initial_v6(lit6));
    CHECK_FALSE(can_fall_back(lit6, true));
    Inputs no6 = dual;
    no6.have6 = false;
    CHECK_FALSE(initial_v6(no6));
    CHECK_FALSE(can_fall_back(no6, false));
    Inputs no4 = dual;
    no4.have4 = false;
    CHECK(initial_v6(no4));
}

TEST_CASE("nat64: on a network without IPv4 the account signals over IPv6 in PJSIP's NAT64 mode") {
    // The end-to-end NAT64 path cannot be reproduced on loopback (it needs a
    // NAT64 prefix and the system resolver's synthesis); checked here is the
    // decision: an IPv4-literal registrar on an IPv6-only network puts the
    // account on UDP6 with nat64Opt.
    if (!ipv6_loopback()) return;
    NetworkFamilies v6_only_net(dringg::Engine::IpFamilies{false, true});
    TestEngine e;
    const dg_account_id acc = e.account("192.0.2.1:5060", DG_TRANSPORT_UDP, false);
    const auto b = e.binding(acc);
    REQUIRE(b.has_value());
    CHECK(b->v6);
    CHECK(b->nat64);
    CHECK(b->transport_id == udp6_id(e));
    CHECK(e.logged("over IPv6, NAT64"));
}

TEST_CASE("network change: Wi-Fi (IPv4) -> IPv6-only network re-binds the account and registers over IPv6") {
    if (!dgtest::sipp_available() || !ipv6_loopback()) return;
    FakeResolver fake;
    fake.set("dual.test", {v4(127, 0, 0, 1), v6_loopback()});
    struct Debounce {
        Debounce() {
            auto t = dringg::Engine::default_recovery_timings();
            t.debounce = 100ms;
            dringg::Engine::set_recovery_timings_for_testing(t);
        }
        ~Debounce() { dringg::Engine::set_recovery_timings_for_testing(std::nullopt); }
    } debounce;
    const uint16_t port = dgtest::reserve_udp_port();
    // One registrar per family, on the same port number.
    dgtest::Sipp reg4(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, kMany);
    dgtest::Sipp reg6(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}}, {}, v6_sipp(false, kMany));
    std::optional<NetworkFamilies> net;
    net.emplace(dringg::Engine::IpFamilies{true, true});
    TestEngine e;
    const dg_account_id acc = e.account("dual.test:" + std::to_string(port), DG_TRANSPORT_UDP);
    REQUIRE(e.log.wait_reg(acc, DG_REG_REGISTERED));
    CHECK_FALSE(e.binding(acc)->v6);
    const size_t n = e.log.size();
    net.reset();
    net.emplace(dringg::Engine::IpFamilies{false, true});  // the IPv4 route is gone
    REQUIRE(dg_engine_handle_network_change(e.h) == DG_OK);
    REQUIRE(e.log.wait_for(
        [&](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_REG_STATE && ev.account_id == acc && ev.reg_state == DG_REG_REGISTERED;
        },
        nullptr, n, 5s));
    const auto b = e.binding(acc);
    CHECK(b->v6);
    CHECK(b->nat64);
    CHECK(e.logged("REGISTER sent to [::1]:" + std::to_string(port)));
}
