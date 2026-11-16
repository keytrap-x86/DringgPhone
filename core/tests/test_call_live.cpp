// Live call tests against the Asterisk test server (infrastructure/sip-test-server,
// dialplan in asterisk/extensions.conf). They run only when DRINGG_IT_SERVER is
// set and DRINGG_IT_PASSWORD_1001 holds extension 1001's password.
//
// All cases use extension 1001 over UDP and register it first; run them with
// `ctest -j1` (one registration at a time: 603's call-back rings every contact
// registered for 1001).
//
// With null_audio = 1 both directions carry silence; the tests assert RTP
// packet counters (VAD is off, see engine.cpp), never audio content.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include <chrono>
#include <cstdlib>
#include <functional>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;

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

struct LiveCalls {
    dgtest::TransferLog log;  // records transfer_state too (CORE-030)
    dg_engine* h = nullptr;
    dg_account_id acc = 0;

    explicit LiveCalls(const Live& l) {
        dg_engine_config c = dgtest::base_config(&dgtest::TransferLog::callback, &log);
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        dg_account_config a = dgtest::account_config("1001", l.server.c_str());
        a.password = l.password.c_str();
        a.transport = DG_TRANSPORT_UDP;
        a.register_on_add = 1;
        REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
        REQUIRE(log.wait_reg(acc, DG_REG_REGISTERED));
    }
    ~LiveCalls() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    dg_call_id call(const char* dest) {
        dg_call_id id = 0;
        REQUIRE(dg_call_make(h, acc, dest, &id) == DG_OK);
        REQUIRE(id > 0);
        return id;
    }

    dg_call_stats stats(dg_call_id id) {
        dg_call_stats s{};
        s.struct_size = sizeof(s);
        REQUIRE(dg_call_get_stats(h, id, &s) == DG_OK);
        return s;
    }

    // Polls the RTP counters (they are not events) until `pred` holds or the deadline passes.
    bool wait_stats(dg_call_id id, const std::function<bool(const dg_call_stats&)>& pred,
                    std::chrono::milliseconds timeout = 8s) {
        const auto deadline = std::chrono::steady_clock::now() + timeout;
        for (;;) {
            if (pred(stats(id))) return true;
            if (std::chrono::steady_clock::now() >= deadline) return false;
            std::this_thread::sleep_for(100ms);
        }
    }

    // Waits for media ACTIVE with a codec; returns the event.
    dgtest::AnyEvent media_active(dg_call_id id, size_t from = 0) {
        dgtest::AnyEvent ev;
        REQUIRE(log.wait_media(id, DG_MEDIA_ACTIVE, from, &ev));
        CHECK(!ev.codec.empty());
        MESSAGE("call " << id << " media ACTIVE, codec " << ev.codec << ", srtp " << ev.srtp_active);
        return ev;
    }

    dgtest::AnyEvent ended(dg_call_id id, std::chrono::milliseconds timeout = 15s) {
        dgtest::AnyEvent ev;
        REQUIRE(log.wait_call_state(id, DG_CALL_ENDED, &ev, timeout));
        MESSAGE("call " << id << " ENDED " << ev.sip_status << " " << ev.reason);
        return ev;
    }

    // Next incoming call (any id) after event index `from`.
    dgtest::AnyEvent incoming(size_t from, std::chrono::milliseconds timeout = 15s) {
        dgtest::AnyEvent ev;
        REQUIRE(log.wait_for(
            [](const dgtest::AnyEvent& e) {
                return e.type == DG_EVENT_CALL_STATE && e.call_state == DG_CALL_INCOMING;
            },
            &ev, from, timeout));
        return ev;
    }
};

// Full ordered state sequence: starts with `first`, strictly increasing
// (DIALING < RINGING < CONNECTING < ACTIVE < ENDED and INCOMING < CONNECTING ...),
// ENDED exactly once and last; ACTIVE present when `answered`.
void check_states(const std::vector<dgtest::AnyEvent>& evs, dg_call_state first, bool answered) {
    const auto states = dgtest::call_states(evs);
    std::string seq;
    for (auto s : states) seq += std::to_string(static_cast<int>(s)) + " ";
    CAPTURE(seq);
    REQUIRE(states.size() >= 2);
    CHECK(states.front() == first);
    CHECK(states.back() == DG_CALL_ENDED);
    for (size_t i = 1; i < states.size(); ++i) CHECK(states[i - 1] < states[i]);
    bool active = false;
    for (auto s : states) active = active || s == DG_CALL_ACTIVE;
    CHECK(active == answered);
    // Nothing after ENDED (media/DTMF included).
    CHECK(evs.back().type == DG_EVENT_CALL_STATE);
    CHECK(evs.back().call_state == DG_CALL_ENDED);
}

bool has_media_event(const std::vector<dgtest::AnyEvent>& evs, dg_media_state st) {
    for (const auto& e : evs) {
        if (e.type == DG_EVENT_CALL_MEDIA && e.media_state == st) return true;
    }
    return false;
}

} // namespace

TEST_CASE("live call: echo (600) with bidirectional RTP") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("600");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    CHECK(e.wait_stats(id, [](const dg_call_stats& s) { return s.tx_packets > 50 && s.rx_packets > 50; }));
    const dg_call_stats s = e.stats(id);
    MESSAGE("600: tx " << s.tx_packets << " rx " << s.rx_packets << " lost " << s.rx_lost << " jitter "
                       << s.rx_jitter_usec << "us rtt " << s.rtt_usec << "us duration " << s.duration_ms << "ms");
    CHECK(s.duration_ms > 0);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    const auto end = e.ended(id);
    CHECK(end.sip_status == 200);
    e.destroy();
    const auto evs = e.log.for_call(id);
    check_states(evs, DG_CALL_DIALING, true);
    CHECK(has_media_event(evs, DG_MEDIA_ACTIVE));
}

TEST_CASE("live call: server hangs up (602)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("602");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.ended(id);  // no dg_call_hangup from our side
    CHECK(dg_call_hangup(e.h, id, 0) == DG_ERR_NOT_FOUND);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, true);
}

TEST_CASE("live call: busy (604) ends with 486") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("604");
    const auto end = e.ended(id);
    CHECK(end.sip_status == 486);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, false);
}

TEST_CASE("live call: cancel a ringing call (605)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("605");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_RINGING));
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);  // CANCEL
    const auto end = e.ended(id);
    // PJSUA reports the code it used for the local hangup: 487 Request Terminated.
    CHECK(end.sip_status == 487);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, false);
}

TEST_CASE("live call: call me back (603) -> incoming call answered") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id out = e.call("603");
    e.ended(out);
    const size_t mark = e.log.size();
    const auto in = e.incoming(mark);
    const dg_call_id id = in.call_id;
    CHECK(id > out);
    CHECK(in.direction == DG_DIR_INCOMING);
    CHECK(in.account_id == e.acc);
    CHECK(in.remote_uri.find("603") != std::string::npos);
    MESSAGE("incoming from " << in.remote_uri);
    REQUIRE(dg_call_answer(e.h, id) == DG_OK);
    CHECK(dg_call_answer(e.h, id) == DG_ERR_INVALID_STATE);  // already answered
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    CHECK(e.wait_stats(id, [](const dg_call_stats& s) { return s.tx_packets > 0 && s.rx_packets > 0; }));
    const dg_call_stats s = e.stats(id);
    MESSAGE("603 call-back: tx " << s.tx_packets << " rx " << s.rx_packets);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    e.ended(id);
    e.destroy();
    check_states(e.log.for_call(out), DG_CALL_DIALING, true);
    const auto evs = e.log.for_call(id);
    check_states(evs, DG_CALL_INCOMING, true);
    for (const auto& ev : evs) {
        if (ev.type == DG_EVENT_CALL_STATE) CHECK(ev.direction == DG_DIR_INCOMING);
    }
}

TEST_CASE("live call: hold and resume (600)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("600");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    CHECK(e.wait_stats(id, [](const dg_call_stats& s) { return s.rx_packets > 20; }));

    size_t mark = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, id, 1) == DG_OK);
    REQUIRE(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(dg_call_send_dtmf(e.h, id, "1") == DG_ERR_INVALID_STATE);  // media not active while held

    mark = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, id, 0) == DG_OK);
    e.media_active(id, mark);
    const uint64_t rx_at_resume = e.stats(id).rx_packets;
    CHECK(e.wait_stats(id, [&](const dg_call_stats& s) { return s.rx_packets > rx_at_resume + 20; }));
    MESSAGE("rx at resume " << rx_at_resume << ", later " << e.stats(id).rx_packets);

    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    e.ended(id);
    e.destroy();
    const auto evs = e.log.for_call(id);
    check_states(evs, DG_CALL_DIALING, true);
    // Media sequence: ACTIVE ... LOCAL_HOLD ... ACTIVE.
    std::vector<dg_media_state> media;
    for (const auto& ev : evs) {
        if (ev.type == DG_EVENT_CALL_MEDIA) media.push_back(ev.media_state);
    }
    REQUIRE(media.size() >= 3);
    CHECK(media.front() == DG_MEDIA_ACTIVE);
    CHECK(media.back() == DG_MEDIA_ACTIVE);
    CHECK(has_media_event(evs, DG_MEDIA_LOCAL_HOLD));
}

TEST_CASE("live call: two calls to 600 -> the first is held automatically, the focused call keeps RTP (CORE-032)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id a = e.call("600");
    REQUIRE(e.log.wait_call_state(a, DG_CALL_ACTIVE));
    e.media_active(a);

    const size_t mark = e.log.size();
    const dg_call_id b = e.call("600");
    CHECK(b != a);
    REQUIRE(e.log.wait_call_state(b, DG_CALL_ACTIVE));
    e.media_active(b, mark);
    CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(dgtest::call_states(e.log.for_call(a)).back() == DG_CALL_ACTIVE);  // held, not ended

    // The focused call's RTP keeps flowing in both directions.
    const dg_call_stats s0 = e.stats(b);
    CHECK(e.wait_stats(b, [&](const dg_call_stats& s) {
        return s.rx_packets > s0.rx_packets + 50 && s.tx_packets > s0.tx_packets + 50;
    }));
    MESSAGE("focused call: rx " << s0.rx_packets << " -> " << e.stats(b).rx_packets);

    CHECK(dg_call_hangup(e.h, b, 0) == DG_OK);
    e.ended(b);
    CHECK(dg_call_hangup(e.h, a, 0) == DG_OK);
    e.ended(a);
    e.destroy();
    check_states(e.log.for_call(a), DG_CALL_DIALING, true);
    check_states(e.log.for_call(b), DG_CALL_DIALING, true);
}

TEST_CASE("live call: incoming RFC 4733 DTMF (606), then send DTMF") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("606");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    const auto digits_of = [&] {
        std::string d;
        for (const auto& ev : e.log.for_call(id)) {
            if (ev.type == DG_EVENT_DTMF) d += ev.dtmf_digit;
        }
        return d;
    };
    CHECK(e.log.wait_for(
        [&](const dgtest::AnyEvent&) {
            size_t n = 0;  // called under the log mutex: count directly
            for (const auto& ev : e.log.events) n += (ev.type == DG_EVENT_DTMF && ev.call_id == id) ? 1 : 0;
            return n >= 5;
        },
        nullptr, 0, 15s));
    CHECK(digits_of() == "1234#");
    CHECK(dg_call_send_dtmf(e.h, id, "42") == DG_OK);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    e.ended(id);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, true);
}

TEST_CASE("live call: mute and unmute (600)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("600");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    CHECK(dg_call_set_mute(e.h, id, 1) == DG_OK);
    CHECK(dg_call_set_mute(e.h, id, 1) == DG_OK);  // idempotent
    const uint64_t tx = e.stats(id).tx_packets;
    // Muting only disconnects capture -> call; the stream keeps sending (silence).
    CHECK(e.wait_stats(id, [&](const dg_call_stats& s) { return s.tx_packets > tx + 10; }));
    CHECK(dg_call_set_mute(e.h, id, 0) == DG_OK);
    CHECK(e.stats(id).rx_packets > 0);
    const auto states = dgtest::call_states(e.log.for_call(id));
    CHECK(states.back() == DG_CALL_ACTIVE);  // still up
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    e.ended(id);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, true);
}

TEST_CASE("live call: reject an incoming call (603 call-back)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id out = e.call("603");
    e.ended(out);
    const auto in = e.incoming(e.log.size());
    const dg_call_id id = in.call_id;
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);  // 603 Decline
    const auto end = e.ended(id);
    CHECK(end.sip_status == 603);
    check_states(e.log.for_call(id), DG_CALL_INCOMING, false);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_INCOMING, false);
}

TEST_CASE("live call: blind transfer of the echo call (600) to 602 -> Asterisk accepts, then reports 400") {
    // Observed Asterisk behaviour (res_pjsip_refer): REFER -> 202 Accepted, NOTIFY "100 Trying", then
    // NOTIFY "400 Bad Request" (terminated): our channel sits in the Echo() application, not in a
    // bridge, so Asterisk has no transferee to move. The call must survive the failed transfer.
    // The successful path (bridged call 1002 -> 1003, transfer to 600) is tests/integration/test_transfer.py.
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("600");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    REQUIRE(dg_call_transfer(e.h, id, "602") == DG_OK);
    dgtest::TransferEvent accepted;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_ACCEPTED, &accepted));
    CHECK(accepted.sip_status == 202);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed, 0, 15s));
    for (const auto& t : e.log.transfers_of(id)) {
        MESSAGE("transfer state " << t.transfer_state << " sip " << t.sip_status << " reason '" << t.reason << "'");
    }
    CHECK(failed.sip_status == 400);
    CHECK(e.log.transfer_states(id) ==
          std::vector<int32_t>{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_FAILED});

    // FAILED leaves the call as it was: still up, echoing, DTMF and hold work.
    std::this_thread::sleep_for(500ms);
    CHECK_FALSE(e.log.wait_call_state(id, DG_CALL_ENDED, nullptr, 10ms));
    const uint64_t rx = e.stats(id).rx_packets;
    CHECK(e.wait_stats(id, [rx](const dg_call_stats& s) { return s.rx_packets > rx + 25; }));
    CHECK(dg_call_send_dtmf(e.h, id, "5") == DG_OK);
    const size_t mark = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, id, 1) == DG_OK);
    CHECK(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    e.ended(id);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, true);
}

TEST_CASE("live call: network change during an echo call (600) keeps it ACTIVE, RTP keeps flowing (CORE-036)") {
    Live l = live_env();
    if (!l.enabled) return;
    LiveCalls e(l);
    const dg_call_id id = e.call("600");
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    e.media_active(id);
    REQUIRE(e.wait_stats(id, [](const dg_call_stats& s) { return s.rx_packets > 100; }));
    const size_t mark = e.log.size();
    const uint64_t rx_before = e.stats(id).rx_packets;
    REQUIRE(dg_engine_handle_network_change(e.h) == DG_OK);
    // Re-registration over the restarted UDP transport, then the recovery
    // re-INVITE (PJSUA_CALL_REINIT_MEDIA: a new media transport and stream).
    REQUIRE(e.log.wait_for(
        [&](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_REG_STATE && ev.account_id == e.acc && ev.reg_state == DG_REG_REGISTERED;
        },
        nullptr, mark, 5s));
    // While the re-INVITE re-creates the media, dg_call_get_stats reports
    // DG_ERR_INVALID_STATE (no media); the new stream's counters start at 0.
    uint64_t lowest = rx_before;
    int unavailable = 0;
    const auto deadline = std::chrono::steady_clock::now() + 4s;
    while (std::chrono::steady_clock::now() < deadline) {
        dg_call_stats s{};
        s.struct_size = sizeof(s);
        if (dg_call_get_stats(e.h, id, &s) == DG_OK) {
            if (s.rx_packets < lowest) lowest = s.rx_packets;
        } else {
            ++unavailable;
        }
        std::this_thread::sleep_for(20ms);
    }
    const uint64_t rx_later = e.stats(id).rx_packets;
    MESSAGE("rx before " << rx_before << ", lowest after the change " << lowest << " (" << unavailable
                         << " samples without media), 4 s later " << rx_later);
    CHECK(lowest < rx_before);  // the counters restarted with the re-created stream ...
    CHECK(e.wait_stats(id, [&](const dg_call_stats& s) { return s.rx_packets > rx_later + 20; }));  // ... and grow
    const auto states = dgtest::call_states(e.log.for_call(id));
    CHECK(states.back() == DG_CALL_ACTIVE);  // never ended
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    const auto end = e.ended(id);
    CHECK(end.sip_status == 200);
    e.destroy();
    check_states(e.log.for_call(id), DG_CALL_DIALING, true);
}

TEST_CASE("live call: own availability including DND preserves active media and outgoing calls") {
    const auto live = live_env();
    if (!live.enabled) return;
    LiveCalls e(live);
    const auto call = e.call("600");
    REQUIRE(e.log.wait_call_state(call, DG_CALL_ACTIVE));
    e.media_active(call);
    for (const auto status : {DG_AVAILABILITY_BUSY, DG_AVAILABILITY_AWAY, DG_AVAILABILITY_DO_NOT_DISTURB, DG_AVAILABILITY_AVAILABLE}) {
        const auto before = e.stats(call);
        REQUIRE(dg_engine_set_availability(e.h, status) == DG_OK);
        CHECK(e.wait_stats(call, [&](const auto& stats) { return stats.tx_packets > before.tx_packets + 3 && stats.rx_packets > before.rx_packets + 3; }));
        CHECK(dgtest::call_states(e.log.for_call(call)).back() == DG_CALL_ACTIVE);
    }
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    e.ended(call);
    REQUIRE(dg_engine_set_availability(e.h, DG_AVAILABILITY_DO_NOT_DISTURB) == DG_OK);
    const auto outgoing = e.call("600");
    REQUIRE(e.log.wait_call_state(outgoing, DG_CALL_ACTIVE));
    CHECK(dg_call_hangup(e.h, outgoing, 0) == DG_OK);
}
