#include <doctest/doctest.h>
#include "test_support.hpp"
#include "account_manager.hpp"
#include "engine.hpp"
#include "presence_manager.hpp"
#include <pjsua2.hpp>
#include <stdexcept>

namespace {
struct PresenceEvent { dg_presence_id id; dg_account_id account; int state; int status; std::string uri; };
struct Recorder {
    std::mutex mutex;
    std::condition_variable cv;
    std::vector<PresenceEvent> events;
    static void DG_CALL callback(const dg_event* event, void* data) {
        if (event->type != DG_EVENT_PRESENCE) return;
        auto& self = *static_cast<Recorder*>(data);
        std::lock_guard<std::mutex> lock(self.mutex);
        self.events.push_back({event->presence_id, event->account_id, event->presence_state,
                               event->sip_status, event->remote_uri ? event->remote_uri : ""});
        self.cv.notify_all();
    }
    bool wait(dg_presence_id id, int state, size_t from = 0) {
        std::unique_lock<std::mutex> lock(mutex);
        return cv.wait_for(lock, std::chrono::seconds(5), [&] {
            for (size_t i = from; i < events.size(); ++i) if (events[i].id == id && events[i].state == state) return true;
            return false;
        });
    }
    size_t count() { std::lock_guard<std::mutex> lock(mutex); return events.size(); }
};
struct Fixture {
    Recorder recorder;
    dg_engine* engine = nullptr;
    uint16_t port = dgtest::reserve_udp_port();
    std::string domain = "127.0.0.1:" + std::to_string(port);
    Fixture() {
        auto config = dgtest::base_config(&Recorder::callback, &recorder);
        config.udp_port = port;
        REQUIRE(dg_engine_create(&config, &engine) == DG_OK);
    }
    ~Fixture() { if (engine) CHECK(dg_engine_destroy(engine) == DG_OK); }
    dg_account_id account(const char* username, const char* server = nullptr) {
        dg_account_config config{}; config.struct_size = sizeof(config);
        config.username = username; config.domain = server ? server : domain.c_str(); config.register_on_add = 0;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(engine, &config, &id) == DG_OK);
        return id;
    }
    void status(dg_account_id id, bool online, pjrpid_activity activity = PJRPID_ACTIVITY_UNKNOWN) {
        REQUIRE(engine->impl.run_on_engine([&] {
            pj::PresenceStatus status;
            status.status = online ? PJSUA_BUDDY_STATUS_ONLINE : PJSUA_BUDDY_STATUS_OFFLINE;
            status.activity = activity;
            status.note = "server supplied";
            engine->impl.accounts().find(id)->setOnlineStatus(status);
            return DG_OK;
        }) == DG_OK);
    }
    void block_cleanup(bool blocked) {
        REQUIRE(engine->impl.run_on_engine([&] {
            engine->impl.presence()->set_before_unsubscribe_for_testing(blocked
                ? std::function<void()>([] { throw std::runtime_error("injected unsubscribe failure"); })
                : std::function<void()>{});
            engine->impl.presence()->reap(true);
            return DG_OK;
        }) == DG_OK);
    }
};
}

TEST_CASE("presence mapping requires active NOTIFY and distinguishes RPID from failures") {
    pj::BuddyInfo info;
    info.subState = PJSIP_EVSUB_STATE_ACTIVE;
    info.presStatus.status = PJSUA_BUDDY_STATUS_ONLINE;
    CHECK(dringg::map_presence(info, false) == DG_PRESENCE_UNKNOWN);
    CHECK(dringg::map_presence(info, true) == DG_PRESENCE_AVAILABLE);
    info.presStatus.activity = PJRPID_ACTIVITY_BUSY;
    CHECK(dringg::map_presence(info, true) == DG_PRESENCE_BUSY);
    info.presStatus.activity = PJRPID_ACTIVITY_AWAY;
    CHECK(dringg::map_presence(info, true) == DG_PRESENCE_AWAY);
    info.presStatus.status = PJSUA_BUDDY_STATUS_OFFLINE;
    CHECK(dringg::map_presence(info, true) == DG_PRESENCE_OFFLINE);
    for (auto sub : {PJSIP_EVSUB_STATE_NULL, PJSIP_EVSUB_STATE_SENT, PJSIP_EVSUB_STATE_PENDING, PJSIP_EVSUB_STATE_TERMINATED}) {
        info.subState = sub;
        CHECK(dringg::map_presence(info, true) == DG_PRESENCE_UNKNOWN);
    }
}

TEST_CASE("presence subscriptions validate input cap resources and die with their account") {
    Fixture f;
    dgtest::UdpSink sink;
    const auto domain = "127.0.0.1:" + std::to_string(sink.port);
    const auto account = f.account("observer", domain.c_str());
    dg_presence_id first = 999;
    CHECK(dg_presence_subscribe(f.engine, account, "bad\r\nHeader", &first) == DG_ERR_INVALID_ARG);
    CHECK(first == DG_INVALID_ID);
    CHECK(dg_presence_subscribe(f.engine, account, "sip:a@b?Route=x", &first) == DG_ERR_INVALID_ARG);
    CHECK(dg_presence_subscribe(f.engine, account, "600", nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_presence_subscribe(f.engine, 999999, "600", &first) == DG_ERR_NOT_FOUND);
    REQUIRE(dg_presence_subscribe(f.engine, account, "600", &first) == DG_OK);
    REQUIRE(f.recorder.wait(first, DG_PRESENCE_UNKNOWN));
    dg_presence_id duplicate = 999;
    CHECK(dg_presence_subscribe(f.engine, account, "600", &duplicate) == DG_ERR_ALREADY_EXISTS);
    CHECK(duplicate == DG_INVALID_ID);
    for (int i = 1; i < DG_MAX_PRESENCE_SUBSCRIPTIONS; ++i) {
        dg_presence_id id = 0;
        REQUIRE(dg_presence_subscribe(f.engine, account, std::to_string(600 + i).c_str(), &id) == DG_OK);
        CHECK(id > first);
    }
    dg_presence_id overflow = 999;
    CHECK(dg_presence_subscribe(f.engine, account, "999", &overflow) == DG_ERR_LIMIT);
    CHECK(overflow == DG_INVALID_ID);
    f.block_cleanup(true);
    REQUIRE(dg_presence_unsubscribe(f.engine, first) == DG_OK);
    CHECK(dg_presence_unsubscribe(f.engine, first) == DG_ERR_NOT_FOUND);
    // Retired native resources count against the cap until deletion succeeds, even though
    // the public ID is already gone. A poll retry frees that capacity without app bookkeeping.
    CHECK(dg_presence_subscribe(f.engine, account, "600", &duplicate) == DG_ERR_LIMIT);
    f.block_cleanup(false);
    REQUIRE(dg_presence_subscribe(f.engine, account, "600", &duplicate) == DG_OK);
    CHECK(duplicate > first);
    REQUIRE(dg_account_remove(f.engine, account) == DG_OK);
    CHECK(dg_presence_unsubscribe(f.engine, duplicate) == DG_ERR_NOT_FOUND);
}

TEST_CASE("presence failed unsubscribe retires all account watches and ignores late NOTIFY") {
    Fixture f;
    const auto observer = f.account("observer");
    const auto peer = f.account("peer");
    f.status(peer, true);
    dg_presence_id first = 0, second = 0;
    REQUIRE(dg_presence_subscribe(f.engine, observer, "peer", &first) == DG_OK);
    REQUIRE(dg_presence_subscribe(f.engine, observer, "other", &second) == DG_OK);
    REQUIRE(f.recorder.wait(first, DG_PRESENCE_AVAILABLE));
    f.block_cleanup(true);
    const auto after = f.recorder.count();
    // Failure on one watch must not leave its sibling active or delete their owning account.
    REQUIRE(dg_account_remove(f.engine, observer) == DG_ERR_SIP);
    REQUIRE(f.recorder.wait(first, DG_PRESENCE_UNKNOWN, after));
    REQUIRE(f.recorder.wait(second, DG_PRESENCE_UNKNOWN, after));
    CHECK(dg_presence_unsubscribe(f.engine, first) == DG_ERR_NOT_FOUND);
    const auto retired = f.recorder.count();
    f.status(peer, true, PJRPID_ACTIVITY_BUSY);
    std::this_thread::sleep_for(std::chrono::milliseconds(100));
    CHECK(f.recorder.count() == retired);
    // A retired destination does not block a new subscription under the still-live account.
    dg_presence_id replacement = 0;
    REQUIRE(dg_presence_subscribe(f.engine, observer, "peer", &replacement) == DG_OK);
    CHECK(replacement != first);
    f.block_cleanup(false);
    REQUIRE(dg_account_remove(f.engine, observer) == DG_OK);
    CHECK(dg_presence_unsubscribe(f.engine, replacement) == DG_ERR_NOT_FOUND);
}

TEST_CASE("presence shutdown detaches callbacks even while wire unsubscribe keeps failing") {
    Fixture f;
    const auto account = f.account("observer");
    dg_presence_id id = 0;
    REQUIRE(dg_presence_subscribe(f.engine, account, "peer", &id) == DG_OK);
    f.block_cleanup(true);
    REQUIRE(dg_presence_unsubscribe(f.engine, id) == DG_OK);
    REQUIRE(dg_engine_destroy(f.engine) == DG_OK);
    f.engine = nullptr;
    const auto stopped = f.recorder.count();
    std::this_thread::sleep_for(std::chrono::milliseconds(100));
    CHECK(f.recorder.count() == stopped);
}

TEST_CASE("presence uses configured account and actual loopback PIDF NOTIFY with RPID") {
    Fixture f;
    const auto observer = f.account("observer");
    const auto peer = f.account("peer");
    f.status(peer, true);
    dg_presence_id id = 0;
    REQUIRE(dg_presence_subscribe(f.engine, observer, "peer", &id) == DG_OK);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_AVAILABLE));
    auto after = f.recorder.count();
    f.status(peer, true, PJRPID_ACTIVITY_BUSY);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_BUSY, after));
    after = f.recorder.count();
    f.status(peer, true, PJRPID_ACTIVITY_AWAY);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_AWAY, after));
    after = f.recorder.count();
    f.status(peer, false);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_OFFLINE, after));
    after = f.recorder.count();
    REQUIRE(dg_engine_handle_network_change(f.engine) == DG_OK);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_UNKNOWN, after));
    after = f.recorder.count();
    f.status(peer, true);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_AVAILABLE, after));
    after = f.recorder.count();
    REQUIRE(dg_presence_unsubscribe(f.engine, id) == DG_OK);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_UNKNOWN, after));
    const auto stopped = f.recorder.count();
    f.status(peer, true);
    std::this_thread::sleep_for(std::chrono::milliseconds(100));
    CHECK(f.recorder.count() == stopped);
}
