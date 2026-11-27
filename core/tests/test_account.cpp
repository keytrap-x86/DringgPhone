#include <doctest/doctest.h>

#include "test_support.hpp"

#include "engine.hpp"

#include <chrono>
#include <cstddef>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <functional>
#include <string>
#include <thread>
#include <vector>

namespace {

constexpr const char* kPassword = "S3cr3t-Pa55-XYZ-7781";
// Loopback TCP port 1: connection refused immediately, deterministic.
constexpr const char* kClosedDomain = "127.0.0.1:1";

struct Engine {
    dgtest::RegRecorder rec;
    dgtest::LogCapture log;
    dg_engine* h = nullptr;

    explicit Engine(bool tls = false, dg_log_level level = DG_LOG_INFO) {
        dg_engine_config c = dgtest::base_config(&dgtest::RegRecorder::callback, &rec);
        if (tls) dgtest::enable_tls(c);
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &log;
        c.log_level = level;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~Engine() { CHECK(dg_engine_destroy(h) == DG_OK); }
    Engine(const Engine&) = delete;
    Engine& operator=(const Engine&) = delete;
};

struct Case {
    const char* name;
    std::function<void(dg_account_config&, std::string& scratch)> mutate;
};

} // namespace

TEST_CASE("account validation rejects hostile and malformed input") {
    Engine e;
    const std::string long256(256, 'a');
    const std::vector<Case> table = {
        {"username NULL", [](auto& a, auto&) { a.username = nullptr; }},
        {"username empty", [](auto& a, auto&) { a.username = ""; }},
        {"domain NULL", [](auto& a, auto&) { a.domain = nullptr; }},
        {"domain empty", [](auto& a, auto&) { a.domain = ""; }},
        {"username CRLF", [](auto& a, auto&) { a.username = "bob\r\nVia: evil"; }},
        {"username LF", [](auto& a, auto&) { a.username = "bob\n"; }},
        {"username CR", [](auto& a, auto&) { a.username = "bob\r"; }},
        {"username space", [](auto& a, auto&) { a.username = "b ob"; }},
        {"username <", [](auto& a, auto&) { a.username = "b<ob"; }},
        {"username >", [](auto& a, auto&) { a.username = "b>ob"; }},
        {"username quote", [](auto& a, auto&) { a.username = "b\"ob"; }},
        {"username control", [](auto& a, auto&) { a.username = "b\x01ob"; }},
        {"username DEL", [](auto& a, auto&) { a.username = "b\x7f"; }},
        {"username @", [](auto& a, auto&) { a.username = "bob@evil.example"; }},
        {"username ;", [](auto& a, auto&) { a.username = "bob;transport=tcp"; }},
        {"username :", [](auto& a, auto&) { a.username = "bob:secret"; }},
        {"username backslash", [](auto& a, auto&) { a.username = "bob\\x"; }},
        {"auth_username backslash", [](auto& a, auto&) { a.auth_username = "DOM\\bob"; }},
        {"domain 0.0.0.0", [](auto& a, auto&) { a.domain = "0.0.0.0"; }},
        {"domain 0.0.0.0:5061", [](auto& a, auto&) { a.domain = "0.0.0.0:5061"; }},
        {"domain 0.1.2.3", [](auto& a, auto&) { a.domain = "0.1.2.3:5060"; }},
        {"domain [::]", [](auto& a, auto&) { a.domain = "[::]:5061"; }},
        {"domain [::] no port", [](auto& a, auto&) { a.domain = "[::]"; }},
        {"domain [0:0:0:0:0:0:0:0]", [](auto& a, auto&) { a.domain = "[0:0:0:0:0:0:0:0]:5061"; }},
        {"domain [::0.0.0.0]", [](auto& a, auto&) { a.domain = "[::0.0.0.0]"; }},
        {"domain [::ffff:0.0.0.0]", [](auto& a, auto&) { a.domain = "[::ffff:0.0.0.0]"; }},
        {"domain numeric shorthand 0", [](auto& a, auto&) { a.domain = "0:5061"; }},
        {"domain hex shorthand", [](auto& a, auto&) { a.domain = "0x0:5061"; }},
        {"domain zero shorthand 0.1", [](auto& a, auto&) { a.domain = "0.1"; }},
        {"domain zero shorthand 00", [](auto& a, auto&) { a.domain = "00:5061"; }},
        {"proxy 0.0.0.0", [](auto& a, auto&) { a.outbound_proxy = "0.0.0.0:5061"; }},
        {"proxy [::]", [](auto& a, auto&) { a.outbound_proxy = "[::]"; }},
        {"srtp optional over UDP without opt-in", [](auto& a, auto&) { a.srtp = DG_SRTP_OPTIONAL; }},
        {"srtp mandatory over UDP without opt-in", [](auto& a, auto&) { a.srtp = DG_SRTP_MANDATORY; }},
        {"srtp mandatory over TCP without opt-in",
         [](auto& a, auto&) { a.srtp = DG_SRTP_MANDATORY; a.transport = DG_TRANSPORT_TCP; }},
        {"domain CRLF", [](auto& a, auto&) { a.domain = "example.com\r\nRoute: <sip:evil>"; }},
        {"domain space", [](auto& a, auto&) { a.domain = "exa mple.com"; }},
        {"domain <>", [](auto& a, auto&) { a.domain = "<example.com>"; }},
        {"domain quote", [](auto& a, auto&) { a.domain = "ex\"ample.com"; }},
        {"domain uri-params", [](auto& a, auto&) { a.domain = "example.com;transport=udp"; }},
        {"domain userinfo", [](auto& a, auto&) { a.domain = "evil@example.com"; }},
        {"domain bad port", [](auto& a, auto&) { a.domain = "example.com:99999"; }},
        {"domain port zero", [](auto& a, auto&) { a.domain = "example.com:0"; }},
        {"domain empty port", [](auto& a, auto&) { a.domain = "example.com:"; }},
        {"domain two colons", [](auto& a, auto&) { a.domain = "example.com:1:2"; }},
        {"domain unclosed v6", [](auto& a, auto&) { a.domain = "[::1"; }},
        {"auth_username CRLF", [](auto& a, auto&) { a.auth_username = "u\r\nX: y"; }},
        {"auth_username space", [](auto& a, auto&) { a.auth_username = "u v"; }},
        {"auth_username quote", [](auto& a, auto&) { a.auth_username = "u\"v"; }},
        {"proxy CRLF", [](auto& a, auto&) { a.outbound_proxy = "p.example.com\r\nX: y"; }},
        {"proxy <", [](auto& a, auto&) { a.outbound_proxy = "p<.example.com"; }},
        {"proxy space", [](auto& a, auto&) { a.outbound_proxy = "p .example.com"; }},
        {"display CRLF", [](auto& a, auto&) { a.display_name = "Bob\r\nVia: evil"; }},
        {"display control", [](auto& a, auto&) { a.display_name = "Bob\x01"; }},
        {"username too long", [&](auto& a, auto& s) { s = long256; a.username = s.c_str(); }},
        {"domain too long", [&](auto& a, auto& s) { s = long256; a.domain = s.c_str(); }},
        {"auth_username too long", [&](auto& a, auto& s) { s = long256; a.auth_username = s.c_str(); }},
        {"proxy too long", [&](auto& a, auto& s) { s = long256; a.outbound_proxy = s.c_str(); }},
        {"display too long", [&](auto& a, auto& s) { s = long256; a.display_name = s.c_str(); }},
        {"password too long", [&](auto& a, auto& s) { s = long256; a.password = s.c_str(); }},
        {"transport 3", [](auto& a, auto&) { std::int32_t v = 3; std::memcpy(&a.transport, &v, 4); }},
        {"transport -1", [](auto& a, auto&) { std::int32_t v = -1; std::memcpy(&a.transport, &v, 4); }},
        {"transport huge", [](auto& a, auto&) { std::int32_t v = 0x7fffffff; std::memcpy(&a.transport, &v, 4); }},
        {"srtp 3", [](auto& a, auto&) { std::int32_t v = 3; std::memcpy(&a.srtp, &v, 4); }},
        {"srtp -7", [](auto& a, auto&) { std::int32_t v = -7; std::memcpy(&a.srtp, &v, 4); }},
        {"reg_expiry absurd", [](auto& a, auto&) { a.reg_expiry_sec = 0xffffffffu; }},
    };
    for (const Case& c : table) {
        CAPTURE(c.name);
        dg_account_config a = dgtest::account_config("bob", "example.com");
        std::string scratch;
        c.mutate(a, scratch);
        dg_account_id id = 77;
        CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
        CHECK(id == DG_INVALID_ID);
        CHECK(std::strlen(dg_last_error_message()) > 0);
    }
    // NULL arguments.
    dg_account_config ok = dgtest::account_config("bob", "example.com");
    dg_account_id id = 0;
    CHECK(dg_account_add(e.h, nullptr, &id) == DG_ERR_INVALID_ARG);
    CHECK(dg_account_add(e.h, &ok, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_account_add(nullptr, &ok, &id) == DG_ERR_INVALID_ARG);
    CHECK(dg_account_remove(nullptr, 1) == DG_ERR_INVALID_ARG);
    CHECK(dg_account_set_registered(nullptr, 1, 1) == DG_ERR_INVALID_ARG);
    // A truncated struct (struct_size too small to contain username) is invalid.
    dg_account_config tiny{};
    tiny.struct_size = sizeof(uint32_t);
    CHECK(dg_account_add(e.h, &tiny, &id) == DG_ERR_INVALID_ARG);
    // Rejected input must not burn ids or leave accounts behind.
    CHECK(dg_account_add(e.h, &ok, &id) == DG_OK);
    CHECK(id == 1);
    // Boundary values that must be accepted.
    const std::string max255(255, 'a');
    dg_account_config edge = dgtest::account_config("bob", "[::1]:5060");
    edge.display_name = "Bob \"The\" \\ Builder \xc3\xa9";  // quotes/backslash/UTF-8 are escaped, not rejected
    edge.auth_username = "bob@example.com";                 // digest names often look like AORs
    dg_account_id id2 = 0;
    CHECK(dg_account_add(e.h, &edge, &id2) == DG_OK);
    dg_account_config shorthand = dgtest::account_config("bob", "127.1:5061");  // legitimate: 127.0.0.1
    dg_account_id id4 = 0;
    CHECK(dg_account_add(e.h, &shorthand, &id4) == DG_OK);
    dg_account_config longuser = dgtest::account_config(max255.c_str(), "example.com");
    dg_account_id id3 = 0;
    CHECK(dg_account_add(e.h, &longuser, &id3) == DG_OK);
    CHECK(e.rec.events.empty());  // nothing registered, nothing emitted
}

TEST_CASE("automatic account removal refuses a live call without ending it") {
    Engine e;
    dgtest::UdpSink sink;
    REQUIRE(sink.valid());
    const std::string domain = "127.0.0.1:" + std::to_string(sink.port);
    dg_account_config config = dgtest::account_config("idle-guard", domain.c_str());
    config.register_on_add = 0;
    dg_account_id account = 0;
    REQUIRE(dg_account_add(e.h, &config, &account) == DG_OK);
    dg_call_id call = 0;
    REQUIRE(dg_call_make(e.h, account, ("sip:callee@" + domain).c_str(), &call) == DG_OK);
    REQUIRE(sink.wait_datagram(std::chrono::seconds(3)));
    CHECK(dg_account_remove_if_idle(e.h, account) == DG_ERR_INVALID_STATE);
    CHECK(dg_account_set_registered(e.h, account, 0) == DG_OK);
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    dg_status removed = DG_ERR_INVALID_STATE;
    const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(3);
    do {
        removed = dg_account_remove_if_idle(e.h, account);
        if (removed == DG_ERR_INVALID_STATE) std::this_thread::sleep_for(std::chrono::milliseconds(10));
    } while (removed == DG_ERR_INVALID_STATE && std::chrono::steady_clock::now() < deadline);
    CHECK(removed == DG_OK);
    CHECK(dg_account_remove_if_idle(e.h, account) == DG_ERR_NOT_FOUND);
}

TEST_CASE("account ids start at 1, are never reused, unknown ids are NOT_FOUND") {
    Engine e;
    dg_account_config a = dgtest::account_config("bob", "example.com");
    dg_account_id id1 = 0, id2 = 0, id3 = 0, id4 = 0;
    REQUIRE(dg_account_add(e.h, &a, &id1) == DG_OK);
    REQUIRE(dg_account_add(e.h, &a, &id2) == DG_OK);
    REQUIRE(dg_account_add(e.h, &a, &id3) == DG_OK);
    CHECK(id1 == 1);
    CHECK(id2 == 2);
    CHECK(id3 == 3);
    CHECK(dg_account_remove(e.h, id2) == DG_OK);
    CHECK(dg_account_remove(e.h, id2) == DG_ERR_NOT_FOUND);
    CHECK(dg_account_set_registered(e.h, id2, 1) == DG_ERR_NOT_FOUND);
    CHECK(dg_account_set_registered(e.h, id2, 0) == DG_ERR_NOT_FOUND);
    REQUIRE(dg_account_add(e.h, &a, &id4) == DG_OK);
    CHECK(id4 == 4);  // 2 is not reused
    for (dg_account_id bad : {0, -1, 999, 2147483647}) {
        CAPTURE(bad);
        CHECK(dg_account_remove(e.h, bad) == DG_ERR_NOT_FOUND);
        CHECK(dg_account_set_registered(e.h, bad, 1) == DG_ERR_NOT_FOUND);
        CHECK(std::strlen(dg_last_error_message()) > 0);
    }
    CHECK(dg_account_remove(e.h, id1) == DG_OK);
    CHECK(dg_account_remove(e.h, id3) == DG_OK);
    CHECK(dg_account_remove(e.h, id4) == DG_OK);
    // Unregistered accounts produce no events at all.
    CHECK(e.rec.events.empty());
}

TEST_CASE("account limit is enforced and frees up on removal") {
    Engine e;
    dg_account_config a = dgtest::account_config("bob", "example.com");
    std::vector<dg_account_id> ids;
    dg_status s = DG_OK;
    for (int i = 0; i < 40 && s == DG_OK; ++i) {
        dg_account_id id = 0;
        s = dg_account_add(e.h, &a, &id);
        if (s == DG_OK) ids.push_back(id);
    }
    CHECK(s == DG_ERR_LIMIT);
    CHECK(std::strlen(dg_last_error_message()) > 0);
    CHECK(ids.size() >= 8);
    CHECK(ids.size() <= 16);
    dg_account_id id = 0;
    CHECK(dg_account_remove(e.h, ids.back()) == DG_OK);
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
    CHECK(id == ids.back() + 1);
    CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_LIMIT);
}

TEST_CASE("TLS account requires an engine with enable_tls") {
    dg_account_config a = dgtest::account_config("bob", "example.com");
    a.transport = DG_TRANSPORT_TLS;
    {
        Engine e(false);
        dg_account_id id = 0;
        CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_STATE);
        CHECK(id == DG_INVALID_ID);
        CHECK(std::strlen(dg_last_error_message()) > 0);
    }
    {
        Engine e(true);
        dg_account_id id = 0;
        CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
        CHECK(id == 1);
    }
}

TEST_CASE("registration against an unreachable registrar yields IN_PROGRESS then FAILED") {
    Engine e;
    dg_account_config a = dgtest::account_config("bob", kClosedDomain);
    a.password = kPassword;
    a.transport = DG_TRANSPORT_TCP;
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    REQUIRE(e.rec.wait_for(id, DG_REG_FAILED) >= 0);
    auto evs = e.rec.for_account(id);
    REQUIRE(evs.size() >= 2);
    CHECK(evs[0].state == DG_REG_IN_PROGRESS);
    CHECK(evs[1].state == DG_REG_FAILED);
    CHECK(evs[1].sip_status >= 300);
    CHECK(!evs[1].reason.empty());
    // No duplicate identical consecutive states.
    for (size_t i = 1; i < evs.size(); ++i) {
        bool same = evs[i].state == evs[i - 1].state && evs[i].sip_status == evs[i - 1].sip_status &&
                    evs[i].reason == evs[i - 1].reason;
        CHECK_FALSE(same);
    }
    // Retry on demand: IN_PROGRESS again, then FAILED again.
    const size_t before = e.rec.for_account(id).size();
    CHECK(dg_account_set_registered(e.h, id, 1) == DG_OK);
    CHECK(e.rec.wait_for(id, DG_REG_IN_PROGRESS, before) >= 0);
    CHECK(e.rec.wait_for(id, DG_REG_FAILED, before + 1) >= 0);
    // Giving up yields NONE.
    CHECK(dg_account_set_registered(e.h, id, 0) == DG_OK);
    CHECK(e.rec.wait_for(id, DG_REG_NONE) >= 0);
    CHECK(e.rec.for_account(id).back().state == DG_REG_NONE);
}

TEST_CASE("removing an account emits a final NONE and then nothing more") {
    Engine e;
    dg_account_config a = dgtest::account_config("bob", kClosedDomain);
    a.transport = DG_TRANSPORT_TCP;
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    REQUIRE(e.rec.wait_for(id, DG_REG_FAILED) >= 0);
    CHECK(dg_account_remove(e.h, id) == DG_OK);
    REQUIRE(e.rec.wait_for(id, DG_REG_NONE) >= 0);
    const size_t n = e.rec.for_account(id).size();
    std::this_thread::sleep_for(std::chrono::milliseconds(400));
    CHECK(e.rec.for_account(id).size() == n);
    CHECK(e.rec.for_account(id).back().state == DG_REG_NONE);
    CHECK(dg_account_set_registered(e.h, id, 1) == DG_ERR_NOT_FOUND);
}

TEST_CASE("removing while registration is in flight leaves no late events") {
    Engine e;
    dg_account_config a = dgtest::account_config("bob", "127.0.0.1:9");  // UDP: no answer, stays IN_PROGRESS
    a.register_on_add = 1;
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    REQUIRE(e.rec.wait_for(id, DG_REG_IN_PROGRESS) >= 0);
    CHECK(dg_account_remove(e.h, id) == DG_OK);
    REQUIRE(e.rec.wait_for(id, DG_REG_NONE) >= 0);
    const size_t n = e.rec.for_account(id).size();
    std::this_thread::sleep_for(std::chrono::milliseconds(300));
    CHECK(e.rec.for_account(id).size() == n);
}

TEST_CASE("engine destroy with registering accounts is prompt and clean") {
    const auto t0 = std::chrono::steady_clock::now();
    {
        Engine e;
        dg_account_config a = dgtest::account_config("bob", "127.0.0.1:9");
        a.register_on_add = 1;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
        REQUIRE(e.rec.wait_for(id, DG_REG_IN_PROGRESS) >= 0);
    }
    CHECK(std::chrono::steady_clock::now() - t0 < std::chrono::seconds(6));
}

TEST_CASE("the password never appears in logs at TRACE level") {
    Engine e(false, DG_LOG_TRACE);
    dg_account_config a = dgtest::account_config("bob", kClosedDomain);
    a.password = kPassword;
    a.auth_username = "bob-auth";
    a.display_name = "A\"B\\C";
    a.transport = DG_TRANSPORT_TCP;
    a.register_on_add = 1;
    dg_account_config u = a;  // UDP variant: the REGISTER actually leaves the process and is logged
    u.domain = "127.0.0.1:9";
    u.transport = DG_TRANSPORT_UDP;

    dg_account_id tcp_id = 0, udp_id = 0;
    REQUIRE(dg_account_add(e.h, &a, &tcp_id) == DG_OK);
    REQUIRE(dg_account_add(e.h, &u, &udp_id) == DG_OK);
    REQUIRE(e.rec.wait_for(tcp_id, DG_REG_FAILED) >= 0);
    REQUIRE(e.rec.wait_for(udp_id, DG_REG_IN_PROGRESS) >= 0);
    CHECK(dg_account_set_registered(e.h, tcp_id, 0) == DG_OK);
    CHECK(dg_account_remove(e.h, tcp_id) == DG_OK);
    CHECK(dg_account_remove(e.h, udp_id) == DG_OK);

    bool saw_register = false, saw_quoted_display = false;
    const auto lines = e.log.snapshot();
    CHECK(lines.size() > 20);  // TRACE really was on
    for (const auto& line : lines) {
        CHECK(line.find(kPassword) == std::string::npos);
        if (line.find("REGISTER sip:") != std::string::npos) saw_register = true;
        if (line.find("\"A\\\"B\\\\C\" <sip:bob@127.0.0.1:9>") != std::string::npos) saw_quoted_display = true;
    }
    CHECK(saw_register);
    CHECK(saw_quoted_display);  // display name was escaped, From header is well-formed
    CHECK(std::string(dg_last_error_message()).find(kPassword) == std::string::npos);
}

TEST_CASE("SRTP over non-TLS signalling needs the explicit opt-in (R6)") {
    Engine e(true);
    dg_account_config a = dgtest::account_config("bob", "example.com");
    dg_account_id id = 0;

    // Refused without opt-in: UDP and TCP, optional and mandatory; the detail says why.
    for (dg_transport t : {DG_TRANSPORT_UDP, DG_TRANSPORT_TCP}) {
        for (dg_srtp_mode m : {DG_SRTP_OPTIONAL, DG_SRTP_MANDATORY}) {
            a.transport = t;
            a.srtp = m;
            CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
            CHECK(id == DG_INVALID_ID);
            const std::string msg = dg_last_error_message();
            CHECK(msg.find("TLS") != std::string::npos);
            CHECK(msg.find("srtp_allow_insecure_signaling") != std::string::npos);
        }
    }
    // A caller built against the older, smaller struct gets the secure default.
    a.transport = DG_TRANSPORT_UDP;
    a.srtp = DG_SRTP_OPTIONAL;
    a.struct_size = static_cast<uint32_t>(offsetof(dg_account_config, srtp_allow_insecure_signaling));
    a.srtp_allow_insecure_signaling = 1;  // beyond struct_size: must be ignored
    CHECK(dg_account_add(e.h, &a, &id) == DG_ERR_INVALID_ARG);
    a.struct_size = sizeof(a);

    // Allowed without SRTP, with TLS, and with the opt-in (which logs a WARN).
    a.srtp = DG_SRTP_DISABLED;
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
    a.srtp = DG_SRTP_MANDATORY;
    a.transport = DG_TRANSPORT_TLS;
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
    a.transport = DG_TRANSPORT_TCP;
    a.srtp_allow_insecure_signaling = 1;
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
    a.transport = DG_TRANSPORT_UDP;
    CHECK(dg_account_add(e.h, &a, &id) == DG_OK);
    int warnings = 0;
    for (const auto& line : e.log.snapshot()) {
        if (line.find("SRTP keys will be exchanged over unencrypted") != std::string::npos) ++warnings;
    }
    CHECK(warnings == 2);
}

namespace {

constexpr auto kQuiet = std::chrono::milliseconds(1500);

// Starts a call to `uri` from a fresh account of `transport`. Registration is
// off: only the INVITE leaves the engine.
dg_status call_from(Engine& e, dg_transport transport, const std::string& uri) {
    dg_account_config a = dgtest::account_config("bob", "127.0.0.1:1");
    a.transport = transport;
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(e.h, &a, &acc) == DG_OK);
    dg_call_id call = 0;
    return dg_call_make(e.h, acc, uri.c_str(), &call);
}

} // namespace

TEST_CASE("TCP and TLS accounts never send a full sip: URI over UDP (R3)") {
    dgtest::UdpSink udp;
    REQUIRE(udp.valid());
    const std::string no_transport = "sip:x@127.0.0.1:" + std::to_string(udp.port);

    SUBCASE("control: an unbound UDP account does send the INVITE as a datagram") {
        Engine e(true);
        CHECK(call_from(e, DG_TRANSPORT_UDP, no_transport) == DG_OK);
        std::string data;
        REQUIRE(udp.wait_datagram(std::chrono::seconds(5), &data));
        CHECK(data.rfind("INVITE sip:x@127.0.0.1", 0) == 0);
    }
    SUBCASE("TCP account: connects over TCP, no datagram on the UDP port") {
        Engine e(true);
        dgtest::TcpListener tcp;
        REQUIRE(tcp.valid());
        CHECK(call_from(e, DG_TRANSPORT_TCP, "sip:x@127.0.0.1:" + std::to_string(tcp.port)) == DG_OK);
        std::string data;
        REQUIRE(tcp.wait_first_bytes(std::chrono::seconds(5), data));
        CHECK(data.rfind("INVITE sip:x@127.0.0.1", 0) == 0);
        CHECK(data.find("SIP/2.0/TCP") != std::string::npos);
        CHECK(call_from(e, DG_TRANSPORT_TCP, no_transport) == DG_OK);  // nobody listens on TCP there
        CHECK_FALSE(udp.wait_datagram(kQuiet));
    }
    SUBCASE("TLS account: starts a TLS handshake, no datagram on the UDP port") {
        Engine e(true);
        dgtest::TcpListener tcp;
        REQUIRE(tcp.valid());
        CHECK(call_from(e, DG_TRANSPORT_TLS, "sip:x@127.0.0.1:" + std::to_string(tcp.port)) == DG_OK);
        std::string data;
        REQUIRE(tcp.wait_first_bytes(std::chrono::seconds(5), data));
        CHECK(static_cast<unsigned char>(data[0]) == 0x16);  // TLS handshake record (ClientHello)
        CHECK(call_from(e, DG_TRANSPORT_TLS, no_transport) == DG_OK);
        CHECK_FALSE(udp.wait_datagram(kQuiet));
    }
    SUBCASE("an explicit conflicting ;transport= is refused, not sent in clear") {
        Engine e(true);
        const std::string udp_uri = no_transport + ";transport=udp";
        (void)call_from(e, DG_TRANSPORT_TLS, udp_uri);
        (void)call_from(e, DG_TRANSPORT_TCP, udp_uri);
        CHECK_FALSE(udp.wait_datagram(kQuiet));
    }
}

TEST_CASE("a failing REGISTER start emits no events for the unreturned account id (R9)") {
    // No IPv6 transport exists (test hook, CORE-041): starting the REGISTER
    // to an IPv6 literal fails synchronously.
    struct V4Only {
        V4Only() { dringg::Engine::set_transport_families_for_testing(dringg::Engine::IpFamilies{true, false}); }
        ~V4Only() { dringg::Engine::set_transport_families_for_testing(std::nullopt); }
    } v4_only;
    Engine e;
    dg_account_config a = dgtest::account_config("bob", "[::1]:5060");
    a.register_on_add = 1;
    dg_account_id id = 0;
    CHECK(dg_account_add(e.h, &a, &id) != DG_OK);
    CHECK(id == DG_INVALID_ID);
    CHECK(std::strlen(dg_last_error_message()) > 0);
    std::this_thread::sleep_for(std::chrono::milliseconds(500));
    {
        std::lock_guard<std::mutex> lock(e.rec.mutex);
        CHECK(e.rec.events.empty());
    }
    // Nothing is left behind: the next account gets a fresh id and works.
    dg_account_config ok = dgtest::account_config("bob", kClosedDomain);
    ok.transport = DG_TRANSPORT_TCP;
    ok.register_on_add = 1;
    dg_account_id id2 = 0;
    REQUIRE(dg_account_add(e.h, &ok, &id2) == DG_OK);
    REQUIRE(e.rec.wait_for(id2, DG_REG_FAILED) >= 0);
    {
        std::lock_guard<std::mutex> lock(e.rec.mutex);
        for (const auto& ev : e.rec.events) CHECK(ev.id == id2);
    }
}

#if !defined(_WIN32)
namespace {

// `openssl s_server` restricted to one protocol, on a throwaway certificate.
struct TlsServer {
    dgtest::TempDir dir;
    std::string openssl;
    uint16_t port = 0;
    std::string pid;

    std::string path(const char* name) const { return dir.path + "/" + name; }

    std::string log() const {
        std::string out;
        if (std::FILE* f = std::fopen(path("server.log").c_str(), "r")) {
            char buf[4096];
            size_t n;
            while ((n = std::fread(buf, 1, sizeof(buf), f)) > 0) out.append(buf, n);
            std::fclose(f);
        }
        return out;
    }

    // -naccept 1: s_server exits when its first connection ends, which flushes
    // its (otherwise block-buffered) log: read log() after the client is gone.
    // False if the server could not be started (no openssl, protocol unsupported).
    bool start(const std::string& protocol_flags, const std::string& extra) {
        openssl = dgtest::find_openssl();
        if (openssl.empty() || dir.path.empty()) return false;
        {
            dgtest::TcpListener probe;  // find a free port, then hand it to s_server
            port = probe.port;
        }
        const std::string cert = path("cert.pem"), key = path("key.pem");
        const std::string gen = "'" + openssl +
                                "' req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1"
                                " -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 -keyout '" +
                                key + "' -out '" + cert + "' >/dev/null 2>&1";
        if (std::system(gen.c_str()) != 0) return false;
        // stdin is a pipe that stays open for 60 s: s_server ends the connection on stdin EOF.
        const std::string run = "sleep 60 | '" + openssl + "' s_server -accept 127.0.0.1:" + std::to_string(port) + " -cert '" +
                                cert + "' -key '" + key + "' -naccept 1 " + protocol_flags + " " + extra + " >'" +
                                path("server.log") + "' 2>&1 & echo $! >'" + path("pid") + "'";
        if (std::system(run.c_str()) != 0) return false;
        std::this_thread::sleep_for(std::chrono::milliseconds(700));
        if (std::FILE* f = std::fopen(path("pid").c_str(), "r")) {
            char buf[32] = {};
            if (std::fgets(buf, sizeof(buf), f)) pid = buf;
            std::fclose(f);
        }
        while (!pid.empty() && (pid.back() == '\n' || pid.back() == '\r')) pid.pop_back();
        return !pid.empty() && std::system(("kill -0 " + pid + " 2>/dev/null").c_str()) == 0;
    }

    ~TlsServer() {
        if (!pid.empty() && std::system(("kill " + pid + " 2>/dev/null").c_str()) != 0) {
            // already gone
        }
    }
};

// An engine with a TLS account that registers (default verification; the
// server's certificate is the trust anchor) against `server`.
struct TlsClient {
    dgtest::RegRecorder rec;
    dg_engine* h = nullptr;
    dg_account_id id = 0;

    explicit TlsClient(const TlsServer& server) {
        dg_engine_config c = dgtest::base_config(&dgtest::RegRecorder::callback, &rec);
        c.enable_tls = 1;
        const std::string ca = server.path("cert.pem");
        c.tls_ca_file = ca.c_str();
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        const std::string domain = "localhost:" + std::to_string(server.port);
        dg_account_config a = dgtest::account_config("bob", domain.c_str());
        a.transport = DG_TRANSPORT_TLS;
        a.register_on_add = 1;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
    }
    ~TlsClient() { CHECK(dg_engine_destroy(h) == DG_OK); }
};

bool wait_log(const TlsServer& s, const char* needle, std::chrono::milliseconds timeout) {
    const auto deadline = std::chrono::steady_clock::now() + timeout;
    while (std::chrono::steady_clock::now() < deadline) {
        if (s.log().find(needle) != std::string::npos) return true;
        std::this_thread::sleep_for(std::chrono::milliseconds(50));
    }
    return false;
}

} // namespace
#endif

TEST_CASE("TLS transport negotiates 1.3 and refuses 1.1 (R11)") {
    DG_SKIP_ON_WINDOWS("the openssl s_server harness is driven through POSIX shell pipelines");
#if !defined(_WIN32)
    if (dgtest::find_openssl().empty()) {
        MESSAGE("no OpenSSL 3 command line tool found (set DRINGG_OPENSSL): TLS protocol test skipped");
        return;
    }
    SUBCASE("a TLS 1.3-only server is reached: the SIP REGISTER arrives") {
        TlsServer server;
        REQUIRE(server.start("-tls1_3", ""));
        {
            TlsClient client(server);
            std::this_thread::sleep_for(std::chrono::seconds(2));  // handshake + REGISTER written
            CHECK(client.rec.for_account(client.id).back().state == DG_REG_IN_PROGRESS);  // not failed at TLS
        }
        CHECK(wait_log(server, "REGISTER sip:", std::chrono::seconds(10)));
        CHECK(server.log().find("CIPHER is TLS_AES") != std::string::npos);  // a TLS 1.3 cipher suite
    }
    SUBCASE("a TLS 1.2-only server is reached too") {
        TlsServer server;
        REQUIRE(server.start("-tls1_2", ""));
        {
            TlsClient client(server);
            std::this_thread::sleep_for(std::chrono::seconds(2));
        }
        CHECK(wait_log(server, "REGISTER sip:", std::chrono::seconds(10)));
    }
    SUBCASE("a TLS 1.1-only server is refused at the TLS layer") {
        TlsServer server;
        if (!server.start("-tls1_1", "-cipher ALL:@SECLEVEL=0")) {
            MESSAGE("this OpenSSL build cannot serve TLS 1.1: negative TLS protocol test skipped");
            return;
        }
        {
            TlsClient client(server);
            REQUIRE(client.rec.wait_for(client.id, DG_REG_FAILED) >= 0);
        }
        CHECK(wait_log(server, "ACCEPT", std::chrono::seconds(10)));  // server saw (and ended) the connection
        CHECK(server.log().find("REGISTER sip:") == std::string::npos);
    }
#endif
}
