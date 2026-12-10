// CORE-014: asynchronous DNS (PJSIP resolver with SRV), REVIEW-001 R7.
#include <doctest/doctest.h>

#include "dns_config.hpp"
#include "engine.hpp"
#include "system_resolver.hpp"
#include "test_support.hpp"

#include <algorithm>
#include <array>
#include <atomic>
#include <cctype>
#include <chrono>
#include <cstdint>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iterator>
#include <map>
#include <memory>
#include <mutex>
#include <string>
#include <thread>
#include <utility>
#include <vector>

TEST_CASE("dns_servers parser") {
    using dringg::dns::Server;
    std::vector<Server> out;
    std::string err;
    SUBCASE("accepted forms") {
        CHECK(dringg::dns::parse_servers("1.1.1.1", out, err));
        CHECK(out == std::vector<Server>{{"1.1.1.1", 53}});
        CHECK(dringg::dns::parse_servers("127.0.0.1:5353,[2606:4700:4700::1111]:53,[::1],::1", out, err));
        CHECK(out == std::vector<Server>{{"127.0.0.1", 5353}, {"2606:4700:4700::1111", 53}, {"::1", 53}, {"::1", 53}});
        CHECK(dringg::dns::describe(out) == "127.0.0.1:5353, [2606:4700:4700::1111]:53, [::1]:53, [::1]:53");
    }
}

TEST_CASE("resolv.conf parsing") {
    const char* text =
        "# comment nameserver 9.9.9.9\n"
        "domain example.org\n"
        "search a.example b.example\n"
        "nameserver 192.0.2.1\n"
        "  nameserver\t2001:db8::53   # trailing comment\n"
        "nameserver fe80::1%en0\n"          // scoped link-local: PJSIP cannot address it
        "nameserver dns.example\n"          // not an IP literal
        "nameserver 0.0.0.0\n"
        "nameservers 192.0.2.99\n"
        "nameserver 192.0.2.1\n"            // duplicate
        "options ndots:2\r\n"
        "nameserver 192.0.2.2\r\n"
        "nameserver 192.0.2.3\n"
        "nameserver 192.0.2.4\n";          // fifth usable entry: over the limit
    const auto s = dringg::dns::parse_resolv_conf(text);
    REQUIRE(s.size() == 4);
    CHECK(s[0].ip == "192.0.2.1");
    CHECK(s[1].ip == "2001:db8::53");
    CHECK(s[2].ip == "192.0.2.2");
    CHECK(s[3].ip == "192.0.2.3");
    for (const auto& x : s) CHECK(x.port == 53);
    CHECK(dringg::dns::parse_resolv_conf("").empty());
}

TEST_CASE("dg_engine_config.dns_servers validation table") {
    const std::vector<const char*> bad = {
        "", " 1.1.1.1", "1.1.1.1 ", "1.1.1.1, 8.8.8.8", "1.1.1.1,", ",1.1.1.1", "1.1.1.1,,8.8.8.8",
        "dns.google", "localhost", "0.0.0.0", "0.0.0.0:53", "[::]", "::", "[::]:53",
        "1.1.1.1:0", "1.1.1.1:65536", "1.1.1.1:", "1.1.1.1:abc", "1.1.1.1:+53", "1.1.1.1:53:53",
        "[::1", "[::1]x", "[::1]:", "[1.2.3.4]", "1.2.3", "1.2.3.4.5", "256.1.1.1", "fe80::1%en0",
        "[fe80::1%en0]", "1.1.1.1\n", "1.1.1.1\r\nVia: x", "1.1.1.1;8.8.8.8",
        "1.1.1.1,1.1.1.2,1.1.1.3,1.1.1.4,1.1.1.5",
    };
    for (const char* v : bad) {
        CAPTURE(v);
        dg_engine_config c = dgtest::base_config();
        c.dns_servers = v;
        dg_engine* h = nullptr;
        CHECK(dg_engine_create(&c, &h) == DG_ERR_INVALID_ARG);
        CHECK(h == nullptr);
        if (h) dg_engine_destroy(h);  // keep the one-engine slot free for the next entry
        CHECK(std::string(dg_last_error_message()).find("dns_servers") != std::string::npos);
    }
    const std::vector<const char*> good = {
        "1.1.1.1", "127.0.0.1:5353", "[::1]", "[::1]:53", "::1", "2001:db8::1",
        "1.1.1.1,8.8.8.8,9.9.9.9,[2606:4700:4700::1111]:53",
    };
    for (const char* v : good) {
        CAPTURE(v);
        dgtest::LogCapture log;
        dg_engine_config c = dgtest::base_config();
        c.dns_servers = v;
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &log;
        dg_engine* h = nullptr;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        bool logged = false;
        for (const auto& l : log.snapshot()) logged |= l.find("DNS: asynchronous resolver with") != std::string::npos;
        CHECK(logged);
        CHECK(dg_engine_destroy(h) == DG_OK);
    }
}

TEST_CASE("dns_servers = NULL discovers the system resolvers (macOS/Linux)") {
    dgtest::LogCapture log;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &log;
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    CHECK(dg_engine_handle_network_change(h) == DG_OK);  // re-reads the system resolvers
    CHECK(dg_engine_destroy(h) == DG_OK);
    std::string source;
    const auto system = dringg::dns::discover_system(source);
    MESSAGE("system resolvers: " << dringg::dns::describe(system) << " (" << source << ")");
    bool async = false, warned = false;
    for (const auto& l : log.snapshot()) {
        async |= l.find("DNS: asynchronous resolver with") != std::string::npos;
        warned |= l.find("BLOCKING getaddrinfo") != std::string::npos;
    }
#if defined(__APPLE__)
    // CORE-041: Apple platforms resolve through the system resolver
    // (getaddrinfo + DNS-SD); the discovered servers are not used.
    bool sys = false;
    for (const auto& l : log.snapshot()) sys |= l.find("DNS: system resolver (getaddrinfo + DNS-SD") != std::string::npos;
    CHECK(sys);
    CHECK_FALSE(async);
    CHECK_FALSE(warned);
#else
    CHECK(async == !system.empty());
    CHECK(warned == system.empty());
#endif
}

TEST_CASE("res_getservers results -> servers (IPv4/IPv6, ports, scoped and unspecified skipped)") {
    using dringg::dns::Server;
    const auto v4 = [](const char* ip, uint16_t port) {
        sockaddr_in a{};
        a.sin_family = AF_INET;
        a.sin_port = htons(port);
        REQUIRE(inet_pton(AF_INET, ip, &a.sin_addr) == 1);
        return a;
    };
    const auto v6 = [](const char* ip, uint16_t port, uint32_t scope) {
        sockaddr_in6 a{};
        a.sin6_family = AF_INET6;
        a.sin6_port = htons(port);
        a.sin6_scope_id = scope;
        REQUIRE(inet_pton(AF_INET6, ip, &a.sin6_addr) == 1);
        return a;
    };
    sockaddr_in a1 = v4("192.0.2.53", 53);
    sockaddr_in a2 = v4("198.51.100.1", 0);       // port 0 => 53
    sockaddr_in6 a3 = v6("2001:db8::53", 5353, 0);
    sockaddr_in6 a4 = v6("fe80::1", 53, 4);       // link-local with scope: skipped
    sockaddr_in6 a5 = v6("fe80::2", 53, 0);       // link-local without scope: still unaddressable
    sockaddr_in6 a6 = v6("2001:db8::99", 53, 7);  // any scope id: skipped
    sockaddr_in a7 = v4("0.0.0.0", 53);           // unspecified
    sockaddr_in6 a8 = v6("::", 53, 0);
    sockaddr_in a9 = v4("192.0.2.53", 53);        // duplicate
    sockaddr other{};
    other.sa_family = AF_UNIX;
    const sockaddr* list[] = {reinterpret_cast<sockaddr*>(&a1), reinterpret_cast<sockaddr*>(&a2),
                              reinterpret_cast<sockaddr*>(&a3), reinterpret_cast<sockaddr*>(&a4),
                              reinterpret_cast<sockaddr*>(&a5), reinterpret_cast<sockaddr*>(&a6),
                              reinterpret_cast<sockaddr*>(&a7), reinterpret_cast<sockaddr*>(&a8),
                              reinterpret_cast<sockaddr*>(&a9), &other, nullptr};
    const auto got = dringg::dns::servers_from_sockaddrs(list, sizeof(list) / sizeof(list[0]));
    CHECK(got == std::vector<Server>{{"192.0.2.53", 53}, {"198.51.100.1", 53}, {"2001:db8::53", 5353}});
    CHECK(dringg::dns::describe(got) == "192.0.2.53:53, 198.51.100.1:53, [2001:db8::53]:5353");

    // At most kMaxServers, in order.
    sockaddr_in many[6];
    const sockaddr* ptrs[6];
    for (int i = 0; i < 6; ++i) {
        const std::string ip = "192.0.2." + std::to_string(i + 1);
        many[i] = v4(ip.c_str(), 53);
        ptrs[i] = reinterpret_cast<sockaddr*>(&many[i]);
    }
    const auto capped = dringg::dns::servers_from_sockaddrs(ptrs, 6);
    REQUIRE(capped.size() == dringg::dns::kMaxServers);
    CHECK(capped.front().ip == "192.0.2.1");
    CHECK(capped.back().ip == "192.0.2.4");
    CHECK(dringg::dns::servers_from_sockaddrs(nullptr, 3).empty());
}

#if defined(__APPLE__)
TEST_CASE("Apple system resolver discovery uses libresolv (and on macOS agrees with /etc/resolv.conf)") {
    std::string source;
    const auto system = dringg::dns::discover_system(source);
    MESSAGE("libresolv: " << dringg::dns::describe(system) << " (" << source << ")");
    std::ifstream in("/etc/resolv.conf");
    if (!in) return;  // no file: nothing to compare with
    const std::string text((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
    const auto file = dringg::dns::parse_resolv_conf(text);
    MESSAGE("/etc/resolv.conf: " << dringg::dns::describe(file));
    if (!system.empty()) {
        CHECK(source.find("libresolv") == 0);
        CHECK(system == file);  // configd writes the same default resolver to the file
    } else {
        CHECK(file.empty());
    }
}
#endif

namespace {

// A tiny authoritative DNS server on 127.0.0.1:<ephemeral> (UDP), enough for
// PJSIP's resolver: SRV, A, AAAA; unknown names get NXDOMAIN, known names
// without a record of the asked type an empty NOERROR. `silent` answers
// nothing (a blackholed resolver).
class DnsResponder {
public:
    struct Rr {
        uint16_t type;
        std::string rdata;
    };

    explicit DnsResponder(bool silent) : silent_(silent) {}
    ~DnsResponder() { stop(); }
    DnsResponder(const DnsResponder&) = delete;
    DnsResponder& operator=(const DnsResponder&) = delete;

    uint16_t port() const { return sock_.port; }

    void add_a(const std::string& name, uint8_t a, uint8_t b, uint8_t c, uint8_t d) {
        names_[name].push_back({1, std::string{static_cast<char>(a), static_cast<char>(b), static_cast<char>(c),
                                               static_cast<char>(d)}});
    }
    void add_srv(const std::string& name, uint16_t port, const std::string& target) {
        std::string rd;
        put16(rd, 0);  // priority
        put16(rd, 0);  // weight
        put16(rd, port);
        rd += encode_name(target);
        names_[name].push_back({33, rd});
    }
    void add_name(const std::string& name) { names_[name]; }

    void start() {
        thread_ = std::thread([this] { loop(); });
    }
    void stop() {
        stop_ = true;
        if (thread_.joinable()) thread_.join();
    }

    std::vector<std::pair<std::string, uint16_t>> queries() {
        std::lock_guard<std::mutex> lock(mutex_);
        return queries_;
    }
    bool queried(const std::string& name, uint16_t type) {
        for (const auto& q : queries()) {
            if (q.first == name && q.second == type) return true;
        }
        return false;
    }

private:
    static void put16(std::string& s, uint16_t v) {
        s += static_cast<char>(v >> 8);
        s += static_cast<char>(v & 0xff);
    }
    static std::string encode_name(const std::string& name) {
        std::string out;
        size_t start = 0;
        while (start < name.size()) {
            size_t dot = name.find('.', start);
            if (dot == std::string::npos) dot = name.size();
            out += static_cast<char>(dot - start);
            out += name.substr(start, dot - start);
            start = dot + 1;
        }
        out += '\0';
        return out;
    }

    void loop() {
        while (!stop_) {
            if (!dgtest::wait_readable(sock_.fd, 20)) continue;
            unsigned char buf[1500];
            sockaddr_storage from{};
            dgtest::sock_len_t from_len = sizeof(from);
            const long n = dgtest::recv_from(sock_.fd, buf, sizeof(buf), reinterpret_cast<sockaddr*>(&from), &from_len);
            if (n < 12) continue;
            std::string reply;
            if (!answer(buf, static_cast<size_t>(n), reply) || silent_) continue;
            (void)dgtest::send_to(sock_.fd, reply.data(), reply.size(), reinterpret_cast<sockaddr*>(&from), from_len);
        }
    }

    bool answer(const unsigned char* q, size_t n, std::string& out) {
        // Question: labels from offset 12.
        size_t pos = 12;
        std::string name;
        while (pos < n && q[pos] != 0) {
            const size_t len = q[pos];
            if (len > 63 || pos + 1 + len > n) return false;
            if (!name.empty()) name += '.';
            for (size_t i = 0; i < len; ++i) name += static_cast<char>(std::tolower(q[pos + 1 + i]));
            pos += 1 + len;
        }
        if (pos + 5 > n) return false;
        const size_t qend = pos + 5;
        const uint16_t qtype = static_cast<uint16_t>((q[pos + 1] << 8) | q[pos + 2]);
        {
            std::lock_guard<std::mutex> lock(mutex_);
            queries_.emplace_back(name, qtype);
        }
        auto it = names_.find(name);
        std::vector<const Rr*> answers;
        if (it != names_.end()) {
            for (const auto& rr : it->second) {
                if (rr.type == qtype) answers.push_back(&rr);
            }
        }
        const uint16_t rcode = it == names_.end() ? 3 : 0;  // NXDOMAIN / NOERROR
        out.assign(reinterpret_cast<const char*>(q), 2);    // id
        put16(out, static_cast<uint16_t>(0x8400 | (q[2] & 0x01) << 8 | 0x0080 | rcode));  // QR, AA, RD echoed, RA
        put16(out, 1);
        put16(out, static_cast<uint16_t>(answers.size()));
        put16(out, 0);
        put16(out, 0);
        out.append(reinterpret_cast<const char*>(q) + 12, qend - 12);
        for (const Rr* rr : answers) {
            put16(out, 0xC00C);  // name: pointer to the question
            put16(out, rr->type);
            put16(out, 1);       // IN
            put16(out, 0);
            put16(out, 60);      // TTL
            put16(out, static_cast<uint16_t>(rr->rdata.size()));
            out += rr->rdata;
        }
        return true;
    }

    dgtest::UdpSink sock_;
    bool silent_;
    std::atomic<bool> stop_{false};
    std::thread thread_;
    std::map<std::string, std::vector<Rr>> names_;  // written before start()
    std::mutex mutex_;
    std::vector<std::pair<std::string, uint16_t>> queries_;
};

constexpr uint16_t kTypeA = 1;
constexpr uint16_t kTypeSrv = 33;

std::string loopback(uint16_t port) { return "127.0.0.1:" + std::to_string(port); }

} // namespace

TEST_CASE("SRV lookup through the asynchronous resolver routes the REGISTER") {
    dgtest::UdpSink registrar;  // the SRV target: a REGISTER datagram must land here
    REQUIRE(registrar.valid());
    DnsResponder dns(false);
    REQUIRE(dns.port() != 0);
    // No A record for example.test itself: the REGISTER can only reach the
    // registrar's ephemeral port through the SRV record.
    dns.add_name("example.test");
    dns.add_srv("_sip._udp.example.test", registrar.port, "sip1.example.test");
    dns.add_a("sip1.example.test", 127, 0, 0, 1);
    dns.start();

    dgtest::EventLog events;
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &events);
    const std::string servers = loopback(dns.port());
    c.dns_servers = servers.c_str();
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    dg_account_config a = dgtest::account_config("alice", "example.test");
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(h, &a, &id) == DG_OK);

    std::string datagram;
    const bool arrived = registrar.wait_datagram(std::chrono::seconds(10), &datagram);
    CHECK(dg_engine_destroy(h) == DG_OK);
    dns.stop();
    REQUIRE(arrived);
    CHECK(datagram.rfind("REGISTER sip:example.test", 0) == 0);
    CHECK(dns.queried("_sip._udp.example.test", kTypeSrv));
    CHECK(dns.queried("sip1.example.test", kTypeA));
}

TEST_CASE("a blackholed resolver never blocks the engine thread (R7)") {
    DnsResponder dns(true);  // bound, reads queries, never answers
    REQUIRE(dns.port() != 0);
    dns.start();

    dgtest::EventLog events;
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &events);
    const std::string servers = loopback(dns.port());
    c.dns_servers = servers.c_str();
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);

    using clock = std::chrono::steady_clock;
    dg_account_config a = dgtest::account_config("alice", "blackhole.test");
    a.register_on_add = 1;
    dg_account_id id = 0;
    const auto t0 = clock::now();
    REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
    const auto add_ms = std::chrono::duration_cast<std::chrono::milliseconds>(clock::now() - t0).count();
    MESSAGE("dg_account_add with register_on_add returned after " << add_ms << " ms");
    CHECK(add_ms < 100);

    // While the lookup is outstanding, other commands keep completing promptly.
    long long worst_ms = 0;
    for (int i = 0; i < 20; ++i) {
        dg_account_config other = dgtest::account_config("bob", "127.0.0.1:1");
        dg_account_id other_id = 0;
        const auto t1 = clock::now();
        CHECK(dg_account_add(h, &other, &other_id) == DG_OK);
        CHECK(dg_account_remove(h, other_id) == DG_OK);
        const auto ms = std::chrono::duration_cast<std::chrono::milliseconds>(clock::now() - t1).count();
        worst_ms = std::max<long long>(worst_ms, ms);
        std::this_thread::sleep_for(std::chrono::milliseconds(50));
    }
    MESSAGE("slowest concurrent add+remove: " << worst_ms << " ms");
    CHECK(worst_ms < 100);
    CHECK(dns.queried("_sip._udp.blackhole.test", kTypeSrv));  // the query did go to the blackhole

    // PJSIP's resolver gives up (retransmissions exhausted) and the
    // registration fails with an event - well after the add returned.
    REQUIRE(events.wait_reg(id, DG_REG_FAILED, std::chrono::seconds(60)));
    const auto fail_ms = std::chrono::duration_cast<std::chrono::milliseconds>(clock::now() - t0).count();
    MESSAGE("REG_FAILED after " << fail_ms << " ms");
    CHECK(fail_ms > 1000);
    for (const auto& e : events.snapshot()) {
        if (e.type == DG_EVENT_REG_STATE && e.account_id == id) CHECK(e.reg_state != DG_REG_REGISTERED);
    }
    CHECK(dg_engine_destroy(h) == DG_OK);
}

// REVIEW-001 residual: account validation rejects a literal 0.0.0.0, but a
// host name can still resolve to it. Before the transport-state guard in
// engine.cpp the TLS case aborted the process (PJSUA2 TlsInfo::fromPj ->
// pj_sockaddr_get_addr assertion on the failed connection's unset address).
TEST_CASE("a host name resolving to 0.0.0.0 fails the registration instead of aborting") {
    DnsResponder dns(false);
    dns.add_a("zero.test", 0, 0, 0, 0);
    dns.start();
    // The abort needs a TLS server that completes the handshake with a
    // certificate that fails verification (connecting to 0.0.0.0 reaches the
    // local host): `openssl s_server` with a self-signed certificate.
    uint16_t port = 0;
    {
        dgtest::TcpListener probe;
        port = probe.port;
    }
#if defined(_WIN32)
    // The TLS server is driven through a POSIX shell pipeline (below); on Windows
    // only the connection-refused variant runs.
    MESSAGE("Windows: no openssl s_server harness: only the connection-refused variant is exercised");
#else
    dgtest::TempDir dir;
    const std::string openssl = dgtest::find_openssl();
    std::string pid;
    if (!openssl.empty() && !dir.path.empty()) {
        const std::string o = "'" + openssl + "'", d = dir.path;
        const std::string gen = o + " req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1"
                                    " -subj /CN=localhost -keyout '" + d + "/k.pem' -out '" + d + "/c.pem' >/dev/null 2>&1";
        const std::string run = "sleep 30 | " + o + " s_server -accept 127.0.0.1:" + std::to_string(port) + " -cert '" +
                                d + "/c.pem' -key '" + d + "/k.pem' >/dev/null 2>&1 & echo $! >'" + d + "/pid'";
        if (std::system(gen.c_str()) == 0 && std::system(run.c_str()) == 0) {
            std::this_thread::sleep_for(std::chrono::milliseconds(700));
            std::ifstream f(d + "/pid");
            std::getline(f, pid);
        }
    }
    if (pid.empty()) MESSAGE("no OpenSSL 3 command line tool: only the connection-refused variant is exercised");
    struct Kill {
        std::string& pid;
        ~Kill() {
            if (!pid.empty() && std::system(("kill " + pid + " 2>/dev/null").c_str()) != 0) {
                // already gone
            }
        }
    } kill_server{pid};

#endif

    dgtest::EventLog events;
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &events);
    const std::string servers = loopback(dns.port());
    c.dns_servers = servers.c_str();
    dgtest::enable_tls(c);
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    const std::string domain = "zero.test:" + std::to_string(port);
    for (dg_transport t : {DG_TRANSPORT_UDP, DG_TRANSPORT_TCP, DG_TRANSPORT_TLS}) {
        CAPTURE(t);
        dg_account_config a = dgtest::account_config("alice", domain.c_str());
        a.transport = t;
        a.register_on_add = 1;
        if (t == DG_TRANSPORT_UDP) a.reg_expiry_sec = 60;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        if (t != DG_TRANSPORT_UDP) CHECK(events.wait_reg(id, DG_REG_FAILED, std::chrono::seconds(20)));
    }
    std::this_thread::sleep_for(std::chrono::milliseconds(500));
    CHECK(dns.queried("zero.test", kTypeA));
    CHECK(dg_engine_destroy(h) == DG_OK);  // still alive
}

TEST_CASE("hosts entries and localhost bypass the DNS server") {
    const auto hosts = dringg::dns::parse_hosts(
        "# comment\n"
        "127.0.0.1\tlocalhost\n"
        "::1 localhost ip6-localhost\n"
        "192.0.2.10  PBX.Example.Test pbx  # office PBX\n"
        "192.0.2.11 pbx.example.test.\n"
        "0.0.0.0 blocked.example\n"              // unspecified: ignored
        "fe80::1%lo0 scoped.example\n"           // scoped: ignored
        "2001:db8::5 v6only.example\n"
        "not-an-ip name.example\n"
        "192.0.2.12 bad/name.example\n");
    auto find = [&](const std::string& n) -> const dringg::dns::HostEntry* {
        for (const auto& h : hosts) {
            if (h.name == n) return &h;
        }
        return nullptr;
    };
    REQUIRE(find("localhost"));
    CHECK(find("localhost")->v4.size() == 1);
    CHECK(find("localhost")->v6.size() == 1);
    REQUIRE(find("pbx.example.test"));
    CHECK(find("pbx.example.test")->v4.size() == 2);
    CHECK(find("pbx"));
    CHECK(find("ip6-localhost"));
    CHECK(find("v6only.example"));
    CHECK_FALSE(find("blocked.example"));
    CHECK_FALSE(find("scoped.example"));
    CHECK_FALSE(find("name.example"));
    CHECK_FALSE(find("bad/name.example"));
    const auto empty = dringg::dns::parse_hosts("");
    REQUIRE(empty.size() == 1);  // localhost is always there
    CHECK(empty[0].v4 == std::vector<std::array<unsigned char, 4>>{{127, 0, 0, 1}});

    // End to end: "localhost" reaches a loopback registrar while the only DNS
    // server is the test responder, which never sees a query for it.
    dgtest::UdpSink registrar;
    DnsResponder dns(false);
    dns.start();
    dg_engine_config c = dgtest::base_config();
    const std::string servers = loopback(dns.port());
    c.dns_servers = servers.c_str();
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    const std::string domain = "localhost:" + std::to_string(registrar.port);
    dg_account_config a = dgtest::account_config("alice", domain.c_str());
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
    std::string datagram;
    CHECK(registrar.wait_datagram(std::chrono::seconds(5), &datagram));
    CHECK(datagram.rfind("REGISTER sip:localhost", 0) == 0);
    CHECK(dg_engine_destroy(h) == DG_OK);
    for (const auto& q : dns.queries()) CHECK(q.first != "localhost");
}

TEST_CASE("hosts file metadata caching detects changes, replacement and recovery") {
    namespace fs = std::filesystem;
    const auto nonce = std::chrono::steady_clock::now().time_since_epoch().count();
    const fs::path dir = fs::temp_directory_path() / ("dringg-hosts-test-" + std::to_string(nonce));
    fs::create_directories(dir);
    struct Cleanup {
        fs::path p;
        ~Cleanup() {
            std::error_code ec;
            fs::remove_all(p, ec);
        }
    } cleanup{dir};

    const fs::path hosts_path = dir / "hosts";
    const std::string path_str = hosts_path.string();
    auto write_file = [](const fs::path& p, std::string_view content) {
        std::ofstream out(p, std::ios::binary | std::ios::trunc);
        REQUIRE(out.good());
        out.write(content.data(), static_cast<std::streamsize>(content.size()));
        out.close();
        REQUIRE(out.good());
    };
    auto find = [](const std::vector<dringg::dns::HostEntry>& entries,
                   const std::string& name) -> const dringg::dns::HostEntry* {
        for (const auto& e : entries) {
            if (e.name == name) return &e;
        }
        return nullptr;
    };

    dringg::dns::HostsStamp stamp;
    std::vector<dringg::dns::HostEntry> entries;
    std::string source;

    // 1. Missing on first load: falls back to built-in localhost, then caches the missing state.
    REQUIRE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(stamp.initialized);
    CHECK_FALSE(stamp.exists);
    CHECK(source == path_str + " (unreadable)");
    REQUIRE(entries.size() == 1);
    CHECK(entries[0].name == "localhost");
    CHECK_FALSE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));

    // 2. File appears: initial load parses entries.
    write_file(hosts_path, "192.0.2.10 alpha.example\n");
    REQUIRE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(stamp.initialized);
    CHECK(stamp.exists);
    CHECK(source == path_str);
    REQUIRE(find(entries, "alpha.example") != nullptr);
    CHECK(find(entries, "alpha.example")->v4 == std::vector<std::array<unsigned char, 4>>{{192, 0, 2, 10}});
    CHECK(find(entries, "localhost") != nullptr);

    // 3. Unchanged file: cache hit returns false without altering entries or source.
    const auto stamp_before = stamp;
    CHECK_FALSE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(stamp == stamp_before);
    CHECK(source == path_str);
    CHECK(find(entries, "alpha.example") != nullptr);

    // 4. In-place modification (different size and content): triggers reload.
    write_file(hosts_path, "192.0.2.20 beta.example.test\n");
    REQUIRE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(find(entries, "alpha.example") == nullptr);
    REQUIRE(find(entries, "beta.example.test") != nullptr);
    CHECK(find(entries, "beta.example.test")->v4 == std::vector<std::array<unsigned char, 4>>{{192, 0, 2, 20}});
    CHECK_FALSE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));

    // 5. Atomic replacement via temp file + rename (same byte length, bumped mtime for cross-FS safety,
    //    and new inode on POSIX): triggers reload.
    const fs::path tmp_path = dir / "hosts.tmp";
    const std::string same_len = "192.0.2.30 gamm.example.test\n";
    REQUIRE(same_len.size() == std::string("192.0.2.20 beta.example.test\n").size());
    write_file(tmp_path, same_len);
#if defined(_WIN32)
    // On Windows GetFileAttributesExW fast-path checks size + 100-ns mtime; advance mtime to avoid coarse tick ties.
    fs::last_write_time(tmp_path, fs::last_write_time(hosts_path) + std::chrono::seconds(2));
    std::error_code rm_ec;
    fs::remove(hosts_path, rm_ec);
#else
    // Keep the exact same mtime on POSIX to prove inode/file_id catches same-size same-mtime atomic replacement.
    fs::last_write_time(tmp_path, fs::last_write_time(hosts_path));
#endif
    fs::rename(tmp_path, hosts_path);
    REQUIRE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(find(entries, "beta.example.test") == nullptr);
    REQUIRE(find(entries, "gamm.example.test") != nullptr);
    CHECK(find(entries, "gamm.example.test")->v4 == std::vector<std::array<unsigned char, 4>>{{192, 0, 2, 30}});
    CHECK_FALSE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));

    // 6. Disappearance: falls back to built-in localhost, then stays cached while missing.
    REQUIRE(fs::remove(hosts_path));
    REQUIRE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(stamp.initialized);
    CHECK_FALSE(stamp.exists);
    CHECK(source == path_str + " (unreadable)");
    REQUIRE(entries.size() == 1);
    CHECK(entries[0].name == "localhost");
    CHECK_FALSE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));

    // 7. Recovery: file reappears with new content.
    write_file(hosts_path, "2001:db8::42 recovered.example\n");
    REQUIRE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
    CHECK(stamp.initialized);
    CHECK(stamp.exists);
    CHECK(source == path_str);
    REQUIRE(find(entries, "recovered.example") != nullptr);
    CHECK(find(entries, "recovered.example")->v6.size() == 1);
    CHECK_FALSE(dringg::dns::reload_hosts_if_changed(path_str, stamp, entries, source));
}


// CORE-041 field question: what does the core report for an unanswered DNS
// query with PJSIP's resolver (explicit dns_servers; before CORE-041 also the
// Apple default with the discovered servers)? Measured with 1, 2 and 4
// blackholed servers: PJSIP sends each query to all selected servers at once
// and retransmits every 2 s, 5 transmissions; then SRV falls back to A/AAAA.
TEST_CASE("unanswered DNS with 1, 2 and 4 blackholed servers: status, reason and time") {
    for (const size_t n : {size_t{1}, size_t{2}, size_t{4}}) {
        CAPTURE(n);
        std::vector<std::unique_ptr<DnsResponder>> servers;
        std::string list;
        for (size_t i = 0; i < n; ++i) {
            servers.push_back(std::make_unique<DnsResponder>(true));
            servers.back()->start();
            list += (list.empty() ? "" : ",") + loopback(servers.back()->port());
        }
        dgtest::EventLog events;
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &events);
        c.dns_servers = list.c_str();
        dg_engine* h = nullptr;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        dg_account_config a = dgtest::account_config("alice", "blackhole.test");
        a.register_on_add = 1;
        dg_account_id id = 0;
        const auto t0 = std::chrono::steady_clock::now();
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        dgtest::AnyEvent failed;
        REQUIRE(events.wait_for(
            [&](const dgtest::AnyEvent& ev) {
                return ev.type == DG_EVENT_REG_STATE && ev.account_id == id && ev.reg_state == DG_REG_FAILED;
            },
            &failed, 0, std::chrono::seconds(60)));
        const auto ms =
            std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now() - t0).count();
        MESSAGE(n << " blackholed server(s): FAILED after " << ms << " ms, sip_status " << failed.sip_status
                  << ", reason \"" << failed.reason << "\"");
        CHECK(failed.sip_status != 408);  // DNS gives up before timer F (32 s)
        CHECK(ms < 32000);
        CHECK(dg_engine_destroy(h) == DG_OK);
        for (auto& s : servers) s->stop();
    }
}

TEST_CASE("dg_engine_set_dns_servers validation errors") {
    CHECK(dg_engine_set_dns_servers(nullptr, "1.1.1.1") == DG_ERR_INVALID_ARG);

    dg_engine_config c = dgtest::base_config();
    c.dns_servers = "1.1.1.1";
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);

    CHECK(dg_engine_set_dns_servers(h, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(std::string(dg_last_error_message()).find("dns_servers") != std::string::npos);

    const std::vector<const char*> bad = {
        "", " 1.1.1.1", "1.1.1.1 ", "1.1.1.1, 8.8.8.8", "dns.google", "0.0.0.0",
        "[::]", "1.1.1.1:0", "1.1.1.1:65536", "fe80::1%en0",
        "1.1.1.1,1.1.1.2,1.1.1.3,1.1.1.4,1.1.1.5",
    };
    for (const char* v : bad) {
        CAPTURE(v);
        CHECK(dg_engine_set_dns_servers(h, v) == DG_ERR_INVALID_ARG);
        CHECK(std::string(dg_last_error_message()).find("dns_servers") != std::string::npos);
    }

    CHECK(dg_engine_destroy(h) == DG_OK);
}

TEST_CASE("dg_engine_set_dns_servers replaces active nameservers and clears stale cache") {
    dgtest::UdpSink registrar1;
    dgtest::UdpSink registrar2;
    REQUIRE(registrar1.valid());
    REQUIRE(registrar2.valid());

    DnsResponder dns1(false);
    REQUIRE(dns1.port() != 0);
    dns1.add_name("switch.test");
    dns1.add_srv("_sip._udp.switch.test", registrar1.port, "sip1.switch.test");
    dns1.add_a("sip1.switch.test", 127, 0, 0, 1);
    dns1.start();

    DnsResponder dns2(false);
    REQUIRE(dns2.port() != 0);
    dns2.add_name("switch.test");
    dns2.add_srv("_sip._udp.switch.test", registrar2.port, "sip2.switch.test");
    dns2.add_a("sip2.switch.test", 127, 0, 0, 1);
    dns2.start();

    struct ResetTimings {
        ~ResetTimings() { dringg::Engine::set_recovery_timings_for_testing(std::nullopt); }
    } reset_timings;
    dringg::Engine::set_recovery_timings_for_testing(dringg::Engine::RecoveryTimings{
        std::chrono::milliseconds(50), std::chrono::milliseconds(50), std::chrono::milliseconds(5000)});

    dgtest::LogCapture log;
    dg_engine_config c = dgtest::base_config();
    const std::string initial_servers = loopback(dns1.port());
    c.dns_servers = initial_servers.c_str();
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &log;
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);

    dg_account_config a = dgtest::account_config("alice", "switch.test");
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(h, &a, &id) == DG_OK);

    std::string datagram1;
    REQUIRE(registrar1.wait_datagram(std::chrono::seconds(10), &datagram1));
    CHECK(datagram1.rfind("REGISTER sip:switch.test", 0) == 0);
    CHECK(dns1.queried("_sip._udp.switch.test", kTypeSrv));

    // Switch DNS servers at runtime (stale 60s TTL cache from dns1 must be cleared).
    const std::string updated_servers = loopback(dns2.port());
    REQUIRE(dg_engine_set_dns_servers(h, updated_servers.c_str()) == DG_OK);
    REQUIRE(dg_engine_handle_network_change(h) == DG_OK);

    std::string datagram2;
    const bool arrived2 = registrar2.wait_datagram(std::chrono::seconds(10), &datagram2);
    CHECK(dg_engine_destroy(h) == DG_OK);
    dns1.stop();
    dns2.stop();

    REQUIRE(arrived2);
    CHECK(datagram2.rfind("REGISTER sip:switch.test", 0) == 0);
    CHECK(dns2.queried("_sip._udp.switch.test", kTypeSrv));
    CHECK(dns2.queried("sip2.switch.test", kTypeA));

    bool logged_update = false;
    for (const auto& l : log.snapshot()) {
        logged_update |= l.find("DNS: name servers now") != std::string::npos;
    }
    CHECK(logged_update);
}

TEST_CASE("dg_engine_set_dns_servers creates resolver dynamically after offline start") {
    dgtest::UdpSink registrar;
    REQUIRE(registrar.valid());
    DnsResponder dns(false);
    REQUIRE(dns.port() != 0);
    dns.add_name("offline-start.test");
    dns.add_srv("_sip._udp.offline-start.test", registrar.port, "sip.offline-start.test");
    dns.add_a("sip.offline-start.test", 127, 0, 0, 1);
    dns.start();

    struct ResetDiscovery {
        ~ResetDiscovery() { dringg::Engine::set_skip_system_dns_discovery_for_testing(false); }
    } reset_discovery;
    dringg::Engine::set_skip_system_dns_discovery_for_testing(true);

    dgtest::LogCapture log;
    dg_engine_config c = dgtest::base_config();
    c.dns_servers = nullptr;
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &log;
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);

#if !defined(__APPLE__)
    bool warned_blocking = false;
    for (const auto& l : log.snapshot()) {
        warned_blocking |= l.find("BLOCKING getaddrinfo") != std::string::npos;
    }
    CHECK(warned_blocking);

    const std::string servers = loopback(dns.port());
    REQUIRE(dg_engine_set_dns_servers(h, servers.c_str()) == DG_OK);

    dg_account_config a = dgtest::account_config("alice", "offline-start.test");
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(h, &a, &id) == DG_OK);

    std::string datagram;
    const bool arrived = registrar.wait_datagram(std::chrono::seconds(10), &datagram);
    CHECK(dg_engine_destroy(h) == DG_OK);
    dns.stop();

    REQUIRE(arrived);
    CHECK(datagram.rfind("REGISTER sip:offline-start.test", 0) == 0);
    CHECK(dns.queried("_sip._udp.offline-start.test", kTypeSrv));
    CHECK(dns.queried("sip.offline-start.test", kTypeA));
#else
    CHECK(dg_engine_set_dns_servers(h, "1.1.1.1") == DG_ERR_INVALID_STATE);
    CHECK(dg_engine_destroy(h) == DG_OK);
    dns.stop();
#endif
}

TEST_CASE("dg_engine_set_dns_servers rejects update when sysdns::SipResolver is active") {
    class DummyBackend final : public dringg::sysdns::Backend {
    public:
        dringg::sysdns::Answer lookup(const dringg::sysdns::Query&) override { return {}; }
    };
    struct ResetResolver {
        ~ResetResolver() { dringg::Engine::set_system_resolver_for_testing(nullptr); }
    } reset_resolver;
    dringg::Engine::set_system_resolver_for_testing(std::make_shared<DummyBackend>());

    dg_engine_config c = dgtest::base_config();
    c.dns_servers = nullptr;
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);

    CHECK(dg_engine_set_dns_servers(h, "1.1.1.1") == DG_ERR_INVALID_STATE);
    CHECK(std::string(dg_last_error_message()).find("system resolver") != std::string::npos);
    // Validation errors still report DG_ERR_INVALID_ARG.
    CHECK(dg_engine_set_dns_servers(h, "not-an-ip") == DG_ERR_INVALID_ARG);
    CHECK(dg_engine_set_dns_servers(h, nullptr) == DG_ERR_INVALID_ARG);

    CHECK(dg_engine_destroy(h) == DG_OK);
}
