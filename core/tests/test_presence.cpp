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
    std::atomic<unsigned> call_events{0};
    int incoming_id = 0;
    std::string incoming_uri;
    std::mutex mutex;
    std::condition_variable cv;
    std::vector<PresenceEvent> events;
    static void DG_CALL callback(const dg_event* event, void* data) {
        auto& self = *static_cast<Recorder*>(data);
        if (event->type == DG_EVENT_CALL_STATE) {
            ++self.call_events;
            if (event->call_state == DG_CALL_INCOMING) {
                std::lock_guard<std::mutex> lock(self.mutex);
                self.incoming_id = event->call_id;
                self.incoming_uri = event->remote_uri ? event->remote_uri : "";
                self.cv.notify_all();
            }
        }
        if (event->type != DG_EVENT_PRESENCE) return;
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
    int wait_incoming(const std::string& uri) {
        std::unique_lock<std::mutex> lock(mutex);
        if (!cv.wait_for(lock, std::chrono::seconds(3), [&] { return incoming_uri.find(uri) != std::string::npos; })) return 0;
        return incoming_id;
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

namespace {
// Verbatim NOTIFY bodies from the local Asterisk 20.6 test server (infrastructure/sip-test-server,
// hint PJSIP/1001), captured 2026-12-01 by a 1003 subscription to 1001.
#define AST_PIDF_HEAD R"(<?xml version="1.0" encoding="UTF-8"?>
<presence entity="sip:1001@127.0.0.1:5060" xmlns="urn:ietf:params:xml:ns:pidf" xmlns:dm="urn:ietf:params:xml:ns:pidf:data-model" xmlns:rpid="urn:ietf:params:xml:ns:pidf:rpid">
)"
#define AST_PIDF_TUPLE(basic) R"( <tuple id="1001">
  <status>
   <basic>)" basic R"(</basic>
  </status>
  <contact priority="1">sip:1003@127.0.0.1</contact>
 </tuple>
)"
#define AST_ON_THE_PHONE R"( <dm:person>
  <rpid:activities>
   <rpid:on-the-phone />
  </rpid:activities>
 </dm:person>
</presence>
)"
constexpr const char* kAsteriskIdle = AST_PIDF_HEAD " <note>Ready</note>\n" AST_PIDF_TUPLE("open") " <dm:person />\n</presence>\n";
constexpr const char* kAsteriskRinging = AST_PIDF_HEAD " <note>Ringing</note>\n" AST_PIDF_TUPLE("open") AST_ON_THE_PHONE;
constexpr const char* kAsteriskInCall = AST_PIDF_HEAD " <note>On the phone</note>\n" AST_PIDF_TUPLE("open") AST_ON_THE_PHONE;
constexpr const char* kAsteriskOnHold = AST_PIDF_HEAD " <note>On hold</note>\n" AST_PIDF_TUPLE("open") AST_ON_THE_PHONE;
constexpr const char* kAsteriskUnavailable = AST_PIDF_HEAD " <note>Unavailable</note>\n" AST_PIDF_TUPLE("closed") " <dm:person />\n</presence>\n";

// Runs read_pidf on the engine thread with a PJSUA pool (the production call uses the rdata pool).
std::vector<dringg::PidfFacts> read_all(const std::vector<std::string>& bodies) {
    Fixture f;
    std::vector<dringg::PidfFacts> out;
    REQUIRE(f.engine->impl.run_on_engine([&] {
        pj_pool_t* pool = pjsua_pool_create("pidf-test", 1024, 1024);
        if (!pool) return DG_ERR_INTERNAL;
        for (const auto& body : bodies) out.push_back(dringg::read_pidf(pool, body.data(), body.size()));
        pj_pool_release(pool);
        return DG_OK;
    }) == DG_OK);
    return out;
}
dg_presence_state classify(const dringg::PidfFacts& facts, pjsua_buddy_status status = PJSUA_BUDDY_STATUS_ONLINE) {
    pj::BuddyInfo info;
    info.subState = PJSIP_EVSUB_STATE_ACTIVE;
    info.presStatus.status = status;
    return dringg::map_presence(info, true, facts);
}
}

TEST_CASE("presence classifies captured Asterisk PIDF into ringing and in-call") {
    const auto facts = read_all({kAsteriskIdle, kAsteriskRinging, kAsteriskInCall, kAsteriskOnHold, kAsteriskUnavailable});
    REQUIRE(facts.size() == 5);
    for (const auto& f : facts) CHECK(f.parsed);
    CHECK(facts[0].note == "Ready");
    CHECK_FALSE(facts[0].on_the_phone);
    CHECK(classify(facts[0]) == DG_PRESENCE_AVAILABLE);
    CHECK(facts[1].note == "Ringing");
    CHECK(facts[1].on_the_phone);
    CHECK(classify(facts[1]) == DG_PRESENCE_RINGING);
    CHECK(facts[2].note == "On the phone");
    CHECK(classify(facts[2]) == DG_PRESENCE_IN_CALL);
    CHECK(facts[3].note == "On hold");
    CHECK(classify(facts[3]) == DG_PRESENCE_IN_CALL);
    // basic=closed is OFFLINE before any refinement; PJSIP reports it as such.
    CHECK(classify(facts[4], PJSUA_BUDDY_STATUS_OFFLINE) == DG_PRESENCE_OFFLINE);
    // Refinement never revives a subscription without a current NOTIFY or an unknown status.
    pj::BuddyInfo info;
    info.subState = PJSIP_EVSUB_STATE_ACTIVE;
    info.presStatus.status = PJSUA_BUDDY_STATUS_ONLINE;
    CHECK(dringg::map_presence(info, false, facts[1]) == DG_PRESENCE_UNKNOWN);
    info.subState = PJSIP_EVSUB_STATE_TERMINATED;
    CHECK(dringg::map_presence(info, true, facts[1]) == DG_PRESENCE_UNKNOWN);
    CHECK(classify(facts[1], PJSUA_BUDDY_STATUS_UNKNOWN) == DG_PRESENCE_UNKNOWN);
    // A busy/away RPID status with on-the-phone is still a call.
    CHECK(dringg::refine_presence(DG_PRESENCE_BUSY, facts[2]) == DG_PRESENCE_IN_CALL);
    CHECK(dringg::refine_presence(DG_PRESENCE_AWAY, facts[1]) == DG_PRESENCE_RINGING);
    CHECK(dringg::refine_presence(DG_PRESENCE_OFFLINE, facts[1]) == DG_PRESENCE_OFFLINE);
}

// Asterisk chan_sip (deprecated, removed in Asterisk 21; still common on hosted PBXs) nests a generic
// busy activity under <pp:person><status>. NOT a live capture: assembled from the PIDF format
// strings in the test container's chan_sip.so (Asterisk 20.6) and chan_sip.c's state table.
static std::string chan_sip_pidf(const char* activity, const char* note, const char* basic = "open") {
    std::string body = "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n"
        "<presence xmlns=\"urn:ietf:params:xml:ns:pidf\" \nxmlns:pp=\"urn:ietf:params:xml:ns:pidf:person\"\n"
        "xmlns:es=\"urn:ietf:params:xml:ns:pidf:rpid:status:rpid-status\"\n"
        "xmlns:ep=\"urn:ietf:params:xml:ns:pidf:rpid:rpid-person\"\nentity=\"sip:1001@pbx.example\">\n"
        "<pp:person><status>\n";
    if (activity) body += std::string("<ep:activities><ep:") + activity + "/></ep:activities>\n";
    body += std::string("</status></pp:person>\n<note>") + note + "</note>\n<tuple id=\"1001\">\n"
        "<contact priority=\"1\">sip:1001@pbx.example</contact>\n<status><basic>" + basic +
        "</basic></status>\n</tuple>\n</presence>\n";
    return body;
}

TEST_CASE("presence classifies the chan_sip PIDF layout only with Asterisk's exact notes") {
    const auto facts = read_all({chan_sip_pidf(nullptr, "Ready"), chan_sip_pidf("busy", "Ringing"),
                                 chan_sip_pidf("busy", "On the phone"), chan_sip_pidf("busy", "On hold"),
                                 chan_sip_pidf("busy", "In a meeting"), chan_sip_pidf("away", "Ringing")});
    REQUIRE(facts.size() == 6);
    for (const auto& f : facts) CHECK(f.parsed);
    CHECK(classify(facts[0]) == DG_PRESENCE_AVAILABLE);
    CHECK(facts[1].busy);
    CHECK_FALSE(facts[1].on_the_phone);
    CHECK(facts[1].note == "Ringing");
    // PJSIP does not see the nested activity (base AVAILABLE); a flat RPID busy would be BUSY.
    CHECK(classify(facts[1]) == DG_PRESENCE_RINGING);
    CHECK(dringg::refine_presence(DG_PRESENCE_BUSY, facts[1]) == DG_PRESENCE_RINGING);
    CHECK(classify(facts[2]) == DG_PRESENCE_IN_CALL);
    CHECK(classify(facts[3]) == DG_PRESENCE_IN_CALL);
    // Busy with any other text stays what it was; text without busy/on-the-phone never classifies.
    CHECK(classify(facts[4]) == DG_PRESENCE_AVAILABLE);
    CHECK(dringg::refine_presence(DG_PRESENCE_BUSY, facts[4]) == DG_PRESENCE_BUSY);
    CHECK(classify(facts[5]) == DG_PRESENCE_AVAILABLE);
    CHECK(dringg::is_in_call_note(" on the PHONE "));
    CHECK_FALSE(dringg::is_in_call_note("On the phone with Bob"));
}

TEST_CASE("presence ringing note match is narrow and unknown PIDF keeps the existing mapping") {
    CHECK(dringg::is_ringing_note("Ringing"));
    CHECK(dringg::is_ringing_note("  RINGING\n"));
    CHECK(dringg::is_ringing_note("ringing"));
    CHECK_FALSE(dringg::is_ringing_note("Ringing soon"));
    CHECK_FALSE(dringg::is_ringing_note("Not ringing"));
    CHECK_FALSE(dringg::is_ringing_note("On the phone"));
    CHECK_FALSE(dringg::is_ringing_note("Ring"));
    CHECK_FALSE(dringg::is_ringing_note(""));
    const auto facts = read_all({
        "",                                                         // no body
        "<presence><tuple><status><basic>open</basic>",              // truncated
        "not xml at all <rpid:on-the-phone/> Ringing",               // garbage containing the keywords
        // Note "Ringing" but no on-the-phone activity: text alone never classifies.
        AST_PIDF_HEAD " <note>Ringing</note>\n" AST_PIDF_TUPLE("open") " <dm:person />\n</presence>\n",
        // The activity name only inside a note or comment is not an activity.
        AST_PIDF_HEAD " <note>on-the-phone</note>\n" AST_PIDF_TUPLE("open")
            " <!-- <rpid:on-the-phone/> --><dm:person><rpid:activities><rpid:busy/></rpid:activities></dm:person>\n</presence>\n",
        // A different root element (e.g. dialog-info) is not PIDF.
        R"(<?xml version="1.0"?><dialog-info xmlns="urn:ietf:params:xml:ns:dialog-info"><note>Ringing</note></dialog-info>)",
        // Another server's prefix and a note on the activities: structured match, ringing note.
        R"(<?xml version="1.0"?><presence xmlns="urn:ietf:params:xml:ns:pidf" xmlns:r="urn:ietf:params:xml:ns:pidf:rpid"
           xmlns:p="urn:ietf:params:xml:ns:pidf:data-model"><tuple id="t"><status><basic>open</basic></status></tuple>
           <p:person><r:activities><r:note>Ringing</r:note><r:on-the-phone/></r:activities></p:person></presence>)",
        // on-the-phone with an unknown note: in a call, never ringing.
        R"(<presence xmlns="urn:ietf:params:xml:ns:pidf"><tuple id="t"><status><basic>open</basic></status>
           <note>Talking to Bob</note></tuple><person><activities><on-the-phone/></activities></person></presence>)",
    });
    REQUIRE(facts.size() == 8);
    CHECK_FALSE(facts[0].parsed);
    CHECK_FALSE(facts[1].parsed);
    CHECK_FALSE(facts[2].parsed);
    CHECK(classify(facts[0]) == DG_PRESENCE_AVAILABLE);
    CHECK(classify(facts[1]) == DG_PRESENCE_AVAILABLE);
    CHECK(classify(facts[2]) == DG_PRESENCE_AVAILABLE);
    CHECK(facts[3].parsed);
    CHECK_FALSE(facts[3].on_the_phone);
    CHECK(classify(facts[3]) == DG_PRESENCE_AVAILABLE);
    CHECK_FALSE(facts[4].on_the_phone); // parsed or not (comment support), never an activity
    CHECK(classify(facts[4]) == DG_PRESENCE_AVAILABLE);
    CHECK(dringg::refine_presence(DG_PRESENCE_BUSY, facts[4]) == DG_PRESENCE_BUSY);
    CHECK_FALSE(facts[5].parsed);
    CHECK(classify(facts[5]) == DG_PRESENCE_AVAILABLE);
    CHECK(facts[6].on_the_phone);
    CHECK(facts[6].note == "Ringing");
    CHECK(classify(facts[6]) == DG_PRESENCE_RINGING);
    CHECK(facts[7].on_the_phone);
    CHECK(facts[7].note == "Talking to Bob");
    CHECK(classify(facts[7]) == DG_PRESENCE_IN_CALL);
    CHECK(classify(dringg::PidfFacts{}) == DG_PRESENCE_AVAILABLE);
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

namespace {
struct OwnInfo { bool online; int activity; bool publish; };
OwnInfo own_info(Fixture& f, dg_account_id id) {
    OwnInfo out{};
    REQUIRE(f.engine->impl.run_on_engine([&] {
        const auto native = f.engine->impl.accounts().find(id)->getId();
        pjsua_acc_info info{};
        REQUIRE(pjsua_acc_get_info(native, &info) == PJ_SUCCESS);
        out.online = info.online_status;
        out.activity = info.rpid.activity;
        auto* pool = pjsua_pool_create("availability-test", 1024, 1024);
        REQUIRE(pool != nullptr);
        pjsua_acc_config config{};
        const auto result = pjsua_acc_get_config(native, pool, &config);
        out.publish = config.publish_enabled;
        pj_pool_secure_release(&pool);
        REQUIRE(result == PJ_SUCCESS);
        return DG_OK;
    }) == DG_OK);
    return out;
}
}

TEST_CASE("own availability is opt-in validates enums and rolls back all accounts on failure") {
    Fixture f;
    const auto first = f.account("first");
    const auto second = f.account("second");
    CHECK_FALSE(own_info(f, first).online);
    CHECK_FALSE(own_info(f, first).publish);
    CHECK(dg_engine_set_availability(nullptr, DG_AVAILABILITY_AVAILABLE) == DG_ERR_INVALID_ARG);
    // Invalid raw C enum inputs are exercised by the Rust FFI test: loading an invalid
    // C++ enum value in a C++ caller is itself undefined behaviour under UBSan.

    REQUIRE(f.engine->impl.run_on_engine([&] {
        f.engine->impl.accounts().set_before_availability_for_testing([second](dg_account_id id) {
            if (id == second) throw std::runtime_error("injected account presence failure");
        });
        return DG_OK;
    }) == DG_OK);
    CHECK(dg_engine_set_availability(f.engine, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_ERR_INTERNAL);
    CHECK_FALSE(own_info(f, first).online);
    CHECK_FALSE(own_info(f, first).publish);
    REQUIRE(f.engine->impl.run_on_engine([&] {
        CHECK_FALSE(f.engine->impl.accounts().availability_enabled());
        CHECK(f.engine->impl.accounts().availability() == DG_AVAILABILITY_AVAILABLE);
        f.engine->impl.accounts().set_before_availability_for_testing({});
        return DG_OK;
    }) == DG_OK);
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_AWAY) == DG_OK);
    REQUIRE(f.engine->impl.run_on_engine([&] {
        f.engine->impl.accounts().set_before_availability_for_testing([second](dg_account_id id) {
            if (id == second) throw std::runtime_error("injected account presence failure");
        });
        return DG_OK;
    }) == DG_OK);
    CHECK(dg_engine_set_availability(f.engine, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_ERR_INTERNAL);
    REQUIRE(f.engine->impl.run_on_engine([&] {
        CHECK(f.engine->impl.accounts().availability() == DG_AVAILABILITY_AWAY);
        f.engine->impl.accounts().set_before_availability_for_testing({});
        return DG_OK;
    }) == DG_OK);
    for (const auto id : {first, second}) {
        const auto status = own_info(f, id);
        CHECK(status.online);
        CHECK(status.activity == PJRPID_ACTIVITY_AWAY);
        CHECK(status.publish);
    }
}

TEST_CASE("own availability emits real PIDF RPID NOTIFY and applies to future accounts") {
    Fixture f;
    const auto observer = f.account("observer");
    f.account("peer");
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_AVAILABLE) == DG_OK);
    dg_presence_id id = 0;
    REQUIRE(dg_presence_subscribe(f.engine, observer, "peer", &id) == DG_OK);
    REQUIRE(f.recorder.wait(id, DG_PRESENCE_AVAILABLE));
    for (const auto status : {DG_AVAILABILITY_BUSY, DG_AVAILABILITY_AWAY, DG_AVAILABILITY_DO_NOT_DISTURB, DG_AVAILABILITY_AVAILABLE}) {
        const auto after = f.recorder.count();
        REQUIRE(dg_engine_set_availability(f.engine, status) == DG_OK);
        const auto expected = status == DG_AVAILABILITY_AWAY ? DG_PRESENCE_AWAY :
            status == DG_AVAILABILITY_AVAILABLE ? DG_PRESENCE_AVAILABLE : DG_PRESENCE_BUSY;
        REQUIRE(f.recorder.wait(id, expected, after));
    }
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_OK);
    const auto future = f.account("future");
    const auto status = own_info(f, future);
    CHECK(status.online);
    CHECK(status.activity == PJRPID_ACTIVITY_BUSY);
    CHECK(status.publish);
    dg_presence_id next = 0;
    REQUIRE(dg_presence_subscribe(f.engine, observer, "future", &next) == DG_OK);
    REQUIRE(f.recorder.wait(next, DG_PRESENCE_BUSY));
}

TEST_CASE("own availability DND rejects INVITE with 486 before incoming handler and allows outgoing") {
    Fixture f;
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_OK);
    const auto peer = f.account("peer");
    std::atomic<unsigned> offered{0};
    REQUIRE(f.engine->impl.run_on_engine([&] {
        f.engine->impl.accounts().set_incoming_call_handler([&](auto, auto, const auto&) { ++offered; });
        return DG_OK;
    }) == DG_OK);
    dgtest::UdpSink caller;
    REQUIRE(caller.valid());
    const auto from = "sip:caller@127.0.0.1:" + std::to_string(caller.port);
    const auto to = "sip:peer@" + f.domain;
    const auto invite = "INVITE " + to + " SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:" + std::to_string(caller.port) +
        ";branch=z9hG4bK-availability\r\nFrom: <" + from + ">;tag=availability\r\nTo: <" + to +
        ">\r\nCall-ID: availability-dnd@localhost\r\nCSeq: 1 INVITE\r\nContact: <" + from +
        ">\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n";
    sockaddr_in destination{}; destination.sin_family = AF_INET; destination.sin_port = htons(f.port);
    destination.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    REQUIRE(dgtest::send_to(caller.fd, invite.data(), invite.size(), reinterpret_cast<const sockaddr*>(&destination), sizeof(destination)) > 0);
    bool rejected = false;
    const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(3);
    while (std::chrono::steady_clock::now() < deadline) {
        std::string response;
        if (caller.wait_datagram(std::chrono::milliseconds(100), &response) && response.rfind("SIP/2.0 486", 0) == 0) { rejected = true; break; }
    }
    REQUIRE(rejected);
    CHECK(offered == 0);
    CHECK(f.recorder.call_events == 0);
    dg_call_id outgoing = 0;
    const auto target = "sip:other@127.0.0.1:" + std::to_string(caller.port);
    REQUIRE(dg_call_make(f.engine, peer, target.c_str(), &outgoing) == DG_OK);
    CHECK(outgoing > 0);
    CHECK(dg_call_hangup(f.engine, outgoing, 0) == DG_OK);
}

TEST_CASE("own availability enables real SIP PUBLISH only after explicit opt-in") {
    Fixture f;
    dgtest::UdpSink registrar;
    REQUIRE(registrar.valid());
    const auto server = "127.0.0.1:" + std::to_string(registrar.port);
    const auto account = f.account("publisher", server.c_str());
    sockaddr_in destination{}; destination.sin_family = AF_INET; destination.sin_port = htons(f.port);
    destination.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    const auto respond = [&](const std::string& request, bool publish) {
        const auto header = [&](const char* name) {
            const auto at = request.find(std::string("\r\n") + name);
            REQUIRE(at != std::string::npos);
            const auto end = request.find("\r\n", at + 2);
            return request.substr(at + 2, end - at - 2);
        };
        std::string response = "SIP/2.0 200 OK\r\n" + header("Via:") + "\r\n" + header("From:") + "\r\n" +
            header("To:") + ";tag=own-presence\r\n" + header("Call-ID:") + "\r\n" + header("CSeq:") + "\r\n";
        if (publish) response += "SIP-ETag: own-presence\r\n";
        else response += header("Contact:") + ";expires=300\r\n";
        response += "Expires: 300\r\nContent-Length: 0\r\n\r\n";
        REQUIRE(dgtest::send_to(registrar.fd, response.data(), response.size(), reinterpret_cast<const sockaddr*>(&destination), sizeof(destination)) > 0);
    };
    REQUIRE(dg_account_set_registered(f.engine, account, 1) == DG_OK);
    std::string initial;
    REQUIRE(registrar.wait_datagram(std::chrono::seconds(2), &initial));
    REQUIRE(initial.rfind("REGISTER ", 0) == 0);
    respond(initial, false);
    bool registered = false;
    const auto registered_deadline = std::chrono::steady_clock::now() + std::chrono::seconds(2);
    while (!registered && std::chrono::steady_clock::now() < registered_deadline) {
        REQUIRE(f.engine->impl.run_on_engine([&] { registered = f.engine->impl.accounts().find(account)->getInfo().regIsActive; return DG_OK; }) == DG_OK);
        if (!registered) std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    REQUIRE(registered);
    CHECK_FALSE(registrar.wait_datagram(std::chrono::milliseconds(100)));
    const auto publication = [&] {
        const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(3);
        while (std::chrono::steady_clock::now() < deadline) {
            std::string request;
            if (!registrar.wait_datagram(std::chrono::milliseconds(100), &request)) continue;
            if (request.rfind("REGISTER ", 0) == 0) respond(request, false);
            else if (request.rfind("PUBLISH ", 0) == 0) { respond(request, true); return request; }
        }
        return std::string{};
    };
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_AWAY) == DG_OK);
    const auto away = publication();
    REQUIRE(!away.empty());
    CHECK(away.find("application/pidf+xml") != std::string::npos);
    CHECK(away.find("<basic>open</basic>") != std::string::npos);
    CHECK(away.find(":away") != std::string::npos);
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_OK);
    const auto dnd = publication();
    REQUIRE(!dnd.empty());
    CHECK(dnd.find(":busy") != std::string::npos);
    CHECK(dnd.find("Do not disturb") != std::string::npos);
}

TEST_CASE("own availability CANCEL and reused slots do not reject the next ordinary call") {
    Fixture f;
    f.account("peer");
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_OK);
    dgtest::UdpSink caller;
    REQUIRE(caller.valid());
    sockaddr_in destination{}; destination.sin_family = AF_INET; destination.sin_port = htons(f.port);
    destination.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    const auto send = [&](const std::string& method, const std::string& label) {
        const auto from = "sip:" + label + "@127.0.0.1:" + std::to_string(caller.port);
        const auto to = "sip:peer@" + f.domain;
        const auto request = method + " " + to + " SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:" + std::to_string(caller.port) +
            ";branch=z9hG4bK-" + label + "\r\nFrom: <" + from + ">;tag=" + label + "\r\nTo: <" + to +
            ">\r\nCall-ID: " + label + "@localhost\r\nCSeq: 1 " + method + "\r\nContact: <" + from +
            ">\r\nMax-Forwards: 70\r\nContent-Length: 0\r\n\r\n";
        REQUIRE(dgtest::send_to(caller.fd, request.data(), request.size(), reinterpret_cast<const sockaddr*>(&destination), sizeof(destination)) > 0);
    };
    // More requests than native call slots, with CANCEL racing deferred486 and slot recycling.
    for (unsigned i = 0; i < 32; ++i) {
        const auto label = "cancelled-" + std::to_string(i);
        send("INVITE", label);
        send("CANCEL", label);
        std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    std::this_thread::sleep_for(std::chrono::milliseconds(250));
    CHECK(f.recorder.call_events == 0);
    REQUIRE(dg_engine_set_availability(f.engine, DG_AVAILABILITY_AVAILABLE) == DG_OK);
    send("INVITE", "normal-caller");
    const auto incoming = f.recorder.wait_incoming("normal-caller");
    REQUIRE(incoming > 0);
    std::this_thread::sleep_for(std::chrono::milliseconds(100));
    CHECK(dg_call_set_mute(f.engine, incoming, 1) == DG_OK);
    CHECK(dg_call_hangup(f.engine, incoming, 0) == DG_OK);
}

TEST_CASE("own availability first opt-in does not reregister an account being disabled") {
    Fixture f;
    dgtest::UdpSink registrar;
    REQUIRE(registrar.valid());
    const auto server = "127.0.0.1:" + std::to_string(registrar.port);
    const auto account = f.account("disabling", server.c_str());
    REQUIRE(dg_account_set_registered(f.engine, account, 1) == DG_OK);
    std::string registration;
    REQUIRE(registrar.wait_datagram(std::chrono::seconds(2), &registration));
    const auto header = [&](const char* name) {
        const auto at = registration.find(std::string("\r\n") + name);
        REQUIRE(at != std::string::npos);
        const auto end = registration.find("\r\n", at + 2);
        return registration.substr(at + 2, end - at - 2);
    };
    const auto response = "SIP/2.0 200 OK\r\n" + header("Via:") + "\r\n" + header("From:") + "\r\n" +
        header("To:") + ";tag=disabling\r\n" + header("Call-ID:") + "\r\n" + header("CSeq:") + "\r\n" +
        header("Contact:") + ";expires=300\r\nExpires: 300\r\nContent-Length: 0\r\n\r\n";
    sockaddr_in destination{}; destination.sin_family = AF_INET; destination.sin_port = htons(f.port);
    destination.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    REQUIRE(dgtest::send_to(registrar.fd, response.data(), response.size(), reinterpret_cast<const sockaddr*>(&destination), sizeof(destination)) > 0);
    bool registered = false;
    const auto deadline = std::chrono::steady_clock::now() + std::chrono::seconds(2);
    while (!registered && std::chrono::steady_clock::now() < deadline) {
        REQUIRE(f.engine->impl.run_on_engine([&] { registered = f.engine->impl.accounts().find(account)->getInfo().regIsActive; return DG_OK; }) == DG_OK);
        if (!registered) std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    REQUIRE(registered);
    REQUIRE(dg_account_set_registered(f.engine, account, 0) == DG_OK);
    std::string unregister;
    REQUIRE(registrar.wait_datagram(std::chrono::seconds(2), &unregister));
    CHECK(unregister.rfind("REGISTER ", 0) == 0);
    CHECK(unregister.find("Expires: 0") != std::string::npos);
    // Keep its response pending: the account still has last_state REGISTERED.
    CHECK(dg_engine_set_availability(f.engine, DG_AVAILABILITY_AWAY) == DG_OK);
    CHECK_FALSE(registrar.wait_datagram(std::chrono::milliseconds(100)));
}
