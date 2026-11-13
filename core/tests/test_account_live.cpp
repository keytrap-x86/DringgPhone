// Live registration tests against the Asterisk test server
// (infrastructure/sip-test-server). They run only when DRINGG_IT_SERVER is set
// (host or host:port) and DRINGG_IT_PASSWORD_1001 holds extension 1001's password.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include <chrono>
#include <cstdlib>
#include <string>
#include <thread>

namespace {

struct Live {
    std::string server;
    std::string password;
    bool enabled = false;
};

Live live_env() {
    Live l;
    const char* server = std::getenv("DRINGG_IT_SERVER");
    const char* password = std::getenv("DRINGG_IT_PASSWORD_1001");
    if (!server || !*server) {
        MESSAGE("DRINGG_IT_SERVER not set: live test skipped");
        return l;
    }
    if (!password || !*password) {
        MESSAGE("DRINGG_IT_PASSWORD_1001 not set: live test skipped");
        return l;
    }
    l.server = server;
    l.password = password;
    l.enabled = true;
    return l;
}

struct LiveEngine {
    dgtest::RegRecorder rec;
    dg_engine* h = nullptr;
    LiveEngine() {
        dg_engine_config c = dgtest::base_config(&dgtest::RegRecorder::callback, &rec);
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~LiveEngine() { CHECK(dg_engine_destroy(h) == DG_OK); }
};

dg_account_config live_account(const Live& l, dg_transport t) {
    dg_account_config a = dgtest::account_config("1001", l.server.c_str());
    a.password = l.password.c_str();
    a.transport = t;
    a.register_on_add = 1;
    return a;
}

void expect_registered(LiveEngine& e, dg_account_id id, size_t from = 0) {
    int idx = e.rec.wait_for(id, DG_REG_REGISTERED, from, std::chrono::seconds(10));
    REQUIRE(idx >= 0);
    CHECK(e.rec.for_account(id)[static_cast<size_t>(idx)].sip_status == 200);
}

} // namespace

TEST_CASE("live: register over UDP") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveEngine e;
    dg_account_config a = live_account(l, DG_TRANSPORT_UDP);
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    auto evs = e.rec.for_account(id);
    expect_registered(e, id);
    evs = e.rec.for_account(id);
    CHECK(evs.front().state == DG_REG_IN_PROGRESS);
    // Optional pause so an operator can run `asterisk -rx "pjsip show contacts"` meanwhile.
    if (const char* hold = std::getenv("DRINGG_IT_HOLD_MS")) {
        std::this_thread::sleep_for(std::chrono::milliseconds(std::atoi(hold)));
    }
    CHECK(dg_account_remove(e.h, id) == DG_OK);
}

TEST_CASE("live: register over TCP") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveEngine e;
    dg_account_config a = live_account(l, DG_TRANSPORT_TCP);
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    expect_registered(e, id);
    CHECK(dg_account_remove(e.h, id) == DG_OK);
}

TEST_CASE("live: wrong password fails with 401 or 403") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveEngine e;
    dg_account_config a = live_account(l, DG_TRANSPORT_UDP);
    a.password = "definitely-the-wrong-password";
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    int idx = e.rec.wait_for(id, DG_REG_FAILED);
    REQUIRE(idx >= 0);
    const int status = e.rec.for_account(id)[static_cast<size_t>(idx)].sip_status;
    CHECK((status == 401 || status == 403));
    CHECK(dg_account_remove(e.h, id) == DG_OK);
}

TEST_CASE("live: unregister and register again") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveEngine e;
    dg_account_config a = live_account(l, DG_TRANSPORT_UDP);
    dg_account_id id = 0;
    REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
    expect_registered(e, id);
    // The Asterisk side check (docker exec ... "pjsip show contacts") is done by the
    // test runner script; here the client-side state machine is verified.
    size_t n = e.rec.for_account(id).size();
    CHECK(dg_account_set_registered(e.h, id, 0) == DG_OK);
    int none = e.rec.wait_for(id, DG_REG_NONE, n);
    REQUIRE(none >= 0);
    n = e.rec.for_account(id).size();
    CHECK(dg_account_set_registered(e.h, id, 1) == DG_OK);
    int inprog = e.rec.wait_for(id, DG_REG_IN_PROGRESS, n);
    REQUIRE(inprog >= 0);
    expect_registered(e, id, n);
    CHECK(dg_account_remove(e.h, id) == DG_OK);
    // Final state after removal is NONE.
    CHECK(e.rec.wait_for(id, DG_REG_NONE, e.rec.for_account(id).size() - 1) >= 0);
}

TEST_CASE("live: set_registered(1) right after set_registered(0) ends REGISTERED (R8)") {
    Live l = live_env();
    if (!l.enabled) return;
    for (dg_transport t : {DG_TRANSPORT_UDP, DG_TRANSPORT_TCP}) {
        CAPTURE(t);
        LiveEngine e;
        dg_account_config a = live_account(l, t);
        dg_account_id id = 0;
        REQUIRE(dg_account_add(e.h, &a, &id) == DG_OK);
        expect_registered(e, id);
        const size_t n = e.rec.for_account(id).size();
        // Back to back: the unregistration is still in flight when the second call arrives.
        CHECK(dg_account_set_registered(e.h, id, 0) == DG_OK);
        CHECK(dg_account_set_registered(e.h, id, 1) == DG_OK);
        // Settle: whatever the interleaving, the account must end up registered.
        std::this_thread::sleep_for(std::chrono::seconds(2));
        const auto evs = e.rec.for_account(id);
        REQUIRE(evs.size() >= n);
        CHECK(evs.back().state == DG_REG_REGISTERED);
        CHECK(e.rec.wait_for(id, DG_REG_REGISTERED, n) >= 0);  // a fresh registration, not the old one
        CHECK(dg_account_remove(e.h, id) == DG_OK);
    }
}
