#include <doctest/doctest.h>

#include "test_support.hpp"

#include <chrono>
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
        c.enable_tls = tls ? 1 : 0;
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
    dg_account_config longuser = dgtest::account_config(max255.c_str(), "example.com");
    dg_account_id id3 = 0;
    CHECK(dg_account_add(e.h, &longuser, &id3) == DG_OK);
    CHECK(e.rec.events.empty());  // nothing registered, nothing emitted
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
