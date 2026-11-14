// CORE-041 (VPN field report): Via sent-by / Contact carry the source address
// of the route towards each destination, never the address PJSIP published
// once at transport creation; INFO diagnostics per REGISTER attempt.
//
// Field report: an iPhone with a Tailscale-style VPN (utun, 100.64/10 address)
// published the VPN address for UDP and TCP (pj_gethostip) and its REGISTERs to
// a registrar outside the VPN got no answer (408); with the VPN off it
// registered. The tests make the published address differ from the route
// source (the published one is what pj_gethostip picked on the test host: a
// LAN or VPN address; with the injected route lookup an address on no
// interface at all) and check what goes on the wire. Before the fix the
// headers carried the published address (verified by running these tests with
// the module not installed).
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "engine.hpp"
#include "source_addr.hpp"

#include <pjsua2.hpp>

#include <chrono>
#include <optional>
#include <string>

namespace {

using namespace std::chrono_literals;

// The value of the first header `name` ("Via: ", "Contact: ") in a SIP message.
std::string header(const std::string& msg, const std::string& name) {
    const size_t at = msg.find("\r\n" + name);
    if (at == std::string::npos) return "";
    const size_t start = at + 2 + name.size();
    return msg.substr(start, msg.find("\r\n", start) - start);
}

// Host of a Via value "SIP/2.0/UDP host:port;branch=...".
std::string via_host(const std::string& via) {
    const size_t sp = via.find(' ', via.find("SIP/2.0/"));
    if (sp == std::string::npos) return "";
    std::string rest = via.substr(sp + 1);
    if (!rest.empty() && rest[0] == '[') return rest.substr(1, rest.find(']') - 1);
    return rest.substr(0, rest.find_first_of(":;"));
}

// Host of a Contact value "<sip:user@host:port;...>".
std::string contact_host(const std::string& contact) {
    const size_t at = contact.find('@');
    if (at == std::string::npos) return "";
    std::string rest = contact.substr(at + 1);
    if (!rest.empty() && rest[0] == '[') return rest.substr(1, rest.find(']') - 1);
    return rest.substr(0, rest.find_first_of(":;>"));
}

struct RouteHook {
    explicit RouteHook(const char* ip) {
        dringg::source::set_route_lookup_for_testing([addr = std::string(ip)](const pj_sockaddr& dst) {
            pj_sockaddr out;
            pj_str_t s = pj_str(const_cast<char*>(addr.c_str()));
            pj_sockaddr_init(dst.addr.sa_family, &out, &s, 0);
            return std::optional<pj_sockaddr>(out);
        });
    }
    ~RouteHook() { dringg::source::set_route_lookup_for_testing(nullptr); }
};

struct TestEngine {
    dgtest::EventLog log;
    dgtest::LogCapture logs;
    dg_engine* h = nullptr;
    TestEngine() {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &logs;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~TestEngine() {
        if (h) CHECK(dg_engine_destroy(h) == DG_OK);
    }
    dg_account_id account(const std::string& domain, dg_transport t) {
        dg_account_config a = dgtest::account_config("alice", domain.c_str());
        a.transport = t;
        a.register_on_add = 1;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }
    // The UDP transport's published host (what pj_gethostip chose at start).
    std::string published_udp() {
        std::string out;
        REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
            pjsua_transport_id ids[8];
            unsigned n = 8;
            if (pjsua_enum_transports(ids, &n) != PJ_SUCCESS) return DG_OK;
            for (unsigned i = 0; i < n; ++i) {
                pjsua_transport_info info;
                if (pjsua_transport_get_info(ids[i], &info) == PJ_SUCCESS && info.type == PJSIP_TRANSPORT_UDP) {
                    out.assign(info.local_name.host.ptr, static_cast<size_t>(info.local_name.host.slen));
                    break;
                }
            }
            return DG_OK;
        }) == DG_OK);
        return out;
    }
    bool logged(const std::string& needle) {
        for (const auto& l : logs.snapshot()) {
            if (l.find(needle) != std::string::npos) return true;
        }
        return false;
    }
};

} // namespace

TEST_CASE("source address: choose_host replaces only the published address") {
    using dringg::source::choose_host;
    CHECK(choose_host("100.100.200.10", "100.100.200.10", "192.168.1.20") == "192.168.1.20");
    CHECK(choose_host("203.0.113.7", "100.100.200.10", "192.168.1.20") == "203.0.113.7");  // received/rport rewrite
    CHECK(choose_host("100.100.200.10", "100.100.200.10", "") == "100.100.200.10");       // no route
    CHECK(choose_host("100.100.200.10", "100.100.200.10", "0.0.0.0") == "100.100.200.10");
    CHECK(choose_host("100.100.200.10", "", "192.168.1.20") == "100.100.200.10");
}

TEST_CASE("source address: the kernel route source towards loopback is loopback") {
    REQUIRE(pj_init() == PJ_SUCCESS);  // PJLIB for pj_sock_*; balanced below
    pj_sockaddr dst;
    pj_str_t lo = pj_str(const_cast<char*>("127.0.0.1"));
    REQUIRE(pj_sockaddr_init(pj_AF_INET(), &dst, &lo, 5060) == PJ_SUCCESS);
    const auto src = dringg::source::route_source(dst);
    REQUIRE(src.has_value());
    char buf[64];
    CHECK(std::string(pj_sockaddr_print(&*src, buf, sizeof(buf), 0)) == "127.0.0.1");
    pj_shutdown();
}

TEST_CASE("source address: UDP REGISTER to a host name carries the route source in Via and Contact (injected route)") {
    // 192.0.2.77 is on no interface: before the fix the headers carried the
    // published address (pj_gethostip) instead.
    RouteHook route("192.0.2.77");
    dgtest::UdpSink registrar;
    REQUIRE(registrar.valid());
    TestEngine e;
    MESSAGE("published UDP address (pj_gethostip): " << e.published_udp());
    e.account("localhost:" + std::to_string(registrar.port), DG_TRANSPORT_UDP);
    std::string msg;
    REQUIRE(registrar.wait_datagram(5s, &msg));
    CHECK(msg.rfind("REGISTER sip:localhost", 0) == 0);
    CHECK(via_host(header(msg, "Via: ")) == "192.0.2.77");
    CHECK(contact_host(header(msg, "Contact: ")) == "192.0.2.77");
    CHECK(e.logged("REGISTER sent to 127.0.0.1:" + std::to_string(registrar.port) + " over UDP from 192.0.2.77:"));
}

TEST_CASE("source address: UDP REGISTER over loopback never carries the published host address") {
    dgtest::UdpSink registrar;
    REQUIRE(registrar.valid());
    TestEngine e;
    const std::string published = e.published_udp();
    MESSAGE("published UDP address (pj_gethostip): " << published);
    if (published == "127.0.0.1") {
        MESSAGE("this host publishes loopback: nothing to distinguish");
        return;
    }
    e.account("localhost:" + std::to_string(registrar.port), DG_TRANSPORT_UDP);
    std::string msg;
    REQUIRE(registrar.wait_datagram(5s, &msg));
    CHECK(via_host(header(msg, "Via: ")) == "127.0.0.1");
    CHECK(contact_host(header(msg, "Contact: ")) == "127.0.0.1");
}

TEST_CASE("source address: TCP REGISTER Via and Contact are the connection's local address") {
    dgtest::TcpListener registrar;
    REQUIRE(registrar.valid());
    TestEngine e;
    e.account("localhost:" + std::to_string(registrar.port), DG_TRANSPORT_TCP);
    std::string msg;
    REQUIRE(registrar.wait_first_bytes(5s, msg));
    CHECK(msg.rfind("REGISTER sip:localhost", 0) == 0);
    CHECK(via_host(header(msg, "Via: ")) == "127.0.0.1");
    CHECK(contact_host(header(msg, "Contact: ")) == "127.0.0.1");
}

TEST_CASE("diagnostics: each REGISTER and its answer are logged at INFO with addresses") {
    if (!dgtest::sipp_available()) return;
    const uint16_t port = dgtest::reserve_udp_port();
    dgtest::Sipp registrar(dgtest::scenario("registrar_ok.xml"), port, {{"expires", "300"}});
    TestEngine e;
    const dg_account_id acc = e.account("127.0.0.1:" + std::to_string(port), DG_TRANSPORT_UDP);
    REQUIRE(e.log.wait_reg(acc, DG_REG_REGISTERED));
    CHECK(e.logged("REGISTER sent to 127.0.0.1:" + std::to_string(port) + " over UDP from 127.0.0.1:"));
    CHECK(e.logged("REGISTER answered 200 OK by 127.0.0.1:" + std::to_string(port)));
}

TEST_CASE("diagnostics: a REGISTER without answer logs the attempt and no answer line") {
    struct Timers {
        unsigned t1 = pjsip_cfg()->tsx.t1, td = pjsip_cfg()->tsx.td;
        Timers() { pjsip_cfg()->tsx.t1 = 100, pjsip_cfg()->tsx.td = 1500; }
        ~Timers() { pjsip_cfg()->tsx.t1 = t1, pjsip_cfg()->tsx.td = td; }
    } timers;
    dgtest::UdpSink silent;  // receives, never answers
    TestEngine e;
    const dg_account_id acc = e.account("127.0.0.1:" + std::to_string(silent.port), DG_TRANSPORT_UDP);
    REQUIRE(e.log.wait_reg(acc, DG_REG_FAILED, 20s));
    CHECK(e.logged("REGISTER sent to 127.0.0.1:" + std::to_string(silent.port) + " over UDP from 127.0.0.1:"));
    CHECK_FALSE(e.logged("REGISTER answered"));
}
