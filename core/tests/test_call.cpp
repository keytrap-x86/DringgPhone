// Call C ABI without a SIP server: validation, dead ids, failing and
// abandoned calls, limits, shutdown and account removal.
//
// "Black hole" calls go to UDP 127.0.0.1:1: nothing answers and macOS/Linux
// do not report ICMP errors on PJSIP's unconnected UDP socket, so the INVITE
// stays in DIALING (Timer B, 32 s) until we end it. TCP to the same port is
// refused at once, which makes a fast-failing call.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_manager.hpp"
#include "engine.hpp"

#include <pjsua-lib/pjsua.h>

#include <algorithm>
#include <chrono>
#include <cstring>
#include <string>
#include <thread>
#include <vector>

namespace {

struct CallEngine {
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    CallEngine() {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~CallEngine() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }
    dg_account_id add_account(dg_transport t, const char* domain = "127.0.0.1:1") {
        dg_account_config a = dgtest::account_config("tester", domain);
        a.transport = t;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }
};

dg_call_stats sized_stats() {
    dg_call_stats s{};
    s.struct_size = sizeof(s);
    return s;
}

// Every per-call function on `id` reports NOT_FOUND (with otherwise valid arguments).
void check_dead(dg_engine* h, dg_call_id id) {
    CAPTURE(id);
    CHECK(dg_call_answer(h, id) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_hangup(h, id, 0) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_set_hold(h, id, 1) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_set_mute(h, id, 1) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_send_dtmf(h, id, "1") == DG_ERR_NOT_FOUND);
    dg_call_stats s = sized_stats();
    CHECK(dg_call_get_stats(h, id, &s) == DG_ERR_NOT_FOUND);
    float level = 0.0f;
    CHECK(dg_call_get_audio_level(h, id, &level, nullptr) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_transfer(h, id, "100") == DG_ERR_NOT_FOUND);
}

size_t count_state(const std::vector<dgtest::AnyEvent>& evs, dg_call_state st) {
    size_t n = 0;
    for (const auto& e : evs) n += (e.type == DG_EVENT_CALL_STATE && e.call_state == st) ? 1 : 0;
    return n;
}

} // namespace

TEST_CASE("call: NULL engine / out pointers are rejected") {
    dg_call_id id = 77;
    CHECK(dg_call_make(nullptr, 1, "100", &id) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_answer(nullptr, 1) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_hangup(nullptr, 1, 0) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_set_hold(nullptr, 1, 1) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_set_mute(nullptr, 1, 1) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer(nullptr, 1, "100") == DG_ERR_INVALID_ARG);
    CHECK(dg_call_send_dtmf(nullptr, 1, "1") == DG_ERR_INVALID_ARG);
    dg_call_stats s = sized_stats();
    CHECK(dg_call_get_stats(nullptr, 1, &s) == DG_ERR_INVALID_ARG);

    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    CHECK(dg_call_make(e.h, acc, "100", nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_make(e.h, acc, nullptr, &id) == DG_ERR_INVALID_ARG);
    CHECK(id == DG_INVALID_ID);
    CHECK(dg_call_get_stats(e.h, 1, nullptr) == DG_ERR_INVALID_ARG);
    dg_call_stats tiny{};
    tiny.struct_size = 0;
    CHECK(dg_call_get_stats(e.h, 1, &tiny) == DG_ERR_INVALID_ARG);
}

TEST_CASE("call: audio level validation and quiet defaults") {
    float r = 0.5f, l = 0.5f;
    CHECK(dg_call_get_audio_level(nullptr, 1, &r, &l) == DG_ERR_INVALID_ARG);

    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    CHECK(dg_call_get_audio_level(e.h, 1, nullptr, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_get_audio_level(e.h, 999, &r, &l) == DG_ERR_NOT_FOUND);

    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "sip:100@127.0.0.1:1", &id) == DG_OK);
    CHECK(dg_call_get_audio_level(e.h, id, nullptr, nullptr) == DG_ERR_INVALID_ARG);
    // No media yet: DG_OK and silence, for either or both pointers.
    r = l = 0.5f;
    CHECK(dg_call_get_audio_level(e.h, id, &r, &l) == DG_OK);
    CHECK(r == 0.0f);
    CHECK(l == 0.0f);
    r = 0.5f;
    CHECK(dg_call_get_audio_level(e.h, id, &r, nullptr) == DG_OK);
    CHECK(r == 0.0f);
    l = 0.5f;
    CHECK(dg_call_get_audio_level(e.h, id, nullptr, &l) == DG_OK);
    CHECK(l == 0.0f);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
}

TEST_CASE("call: destination validation table") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    const std::string too_long(256, '1');
    const std::string max_len(255, '1');

    const std::vector<std::string> hostile = {
        "",
        " ",
        "100 ",
        "a b",
        "100\r\nVia: SIP/2.0/UDP evil",
        "100\nX: y",
        "10\t",
        "\x7f",
        "<sip:bob@example.com>",
        "sip:bob@example.com>",
        "\"bob\"",
        "tel:+15551234567",
        "http://example.com",
        "bob@example.com",
        "1001#",
        "%41",
        "caf\xc3\xa9",
        "a:b",
        "sip:",
        "sips:",
        "sip:bob@",
        too_long,
        // URI headers become SIP headers in PJSIP (REVIEW-001 R4). Hosts are
        // loopback black holes so a regression does not resolve real names.
        "sip:bob@127.0.0.1:1?Subject=x",
        "sip:bob@127.0.0.1:1?Route=%3Csip:a%3E",
        "sip:bob@127.0.0.1:1?Replaces=abc%3Bto-tag%3D1%3Bfrom-tag%3D2",
        "sips:bob@127.0.0.1:1;transport=tls?Route=%3Csip:a%3E",
        "sip:bob@127.0.0.1:1?",
        "sip:bob?Route=x@127.0.0.1:1",
        // Bare user parts: no URI-parameter / header / path delimiters.
        "a;b=c",
        "100;maddr=127.0.0.1",
        "100?Route=%3Csip:a%3E",
        "100?",
        "x/y",
        "100%3FRoute=x",
    };
    for (const auto& d : hostile) {
        CAPTURE(d);
        dg_call_id id = 55;
        CHECK(dg_call_make(e.h, acc, d.c_str(), &id) == DG_ERR_INVALID_ARG);
        CHECK(id == DG_INVALID_ID);
        CHECK(std::strlen(dg_last_error_message()) > 0);
    }

    // Syntactically fine: they get past validation and fail on the unknown account.
    const std::vector<std::string> fine = {
        "100", "alice.smith", "+1(555)123-4567", "x!~*'&=$,_", max_len,
        "sip:bob@example.com", "SIPS:bob@example.com;transport=tls", "sip:600@127.0.0.1:5060",
        "sip:bob@example.com;transport=tcp;user=phone",
    };
    for (const auto& d : fine) {
        CAPTURE(d);
        dg_call_id id = 55;
        CHECK(dg_call_make(e.h, 999, d.c_str(), &id) == DG_ERR_NOT_FOUND);
        CHECK(id == DG_INVALID_ID);
    }
    // No call was created by any of the above.
    e.destroy();
    for (const auto& ev : e.log.snapshot()) CHECK(ev.type != DG_EVENT_CALL_STATE);
}

TEST_CASE("call: unknown ids are NOT_FOUND on every function") {
    CallEngine e;
    for (dg_call_id id : {0, -1, 1, 12345}) check_dead(e.h, id);
}

TEST_CASE("call: hangup status validation") {
    CallEngine e;
    for (int32_t st : {-1, 1, 100, 180, 200, 299, 700, 1000}) {
        CAPTURE(st);
        CHECK(dg_call_hangup(e.h, 1, st) == DG_ERR_INVALID_ARG);
    }
    CHECK(dg_call_hangup(e.h, 1, 300) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_hangup(e.h, 1, 699) == DG_ERR_NOT_FOUND);
}

TEST_CASE("call: unreachable destination -> DIALING then ENDED exactly once, id dead") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_TCP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "x", &id) == DG_OK);
    CHECK(id == 1);  // core ids start at 1
    dgtest::AnyEvent ended;
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED, &ended));
    CHECK(ended.sip_status >= 400);
    CHECK(ended.account_id == acc);
    CHECK(ended.direction == DG_DIR_OUTGOING);
    CHECK(ended.remote_uri == "sip:x@127.0.0.1:1;transport=tcp");
    MESSAGE("unreachable TCP destination ended with " << ended.sip_status << " " << ended.reason);
    check_dead(e.h, id);
    e.destroy();  // drains every queued event
    const auto evs = e.log.for_call(id);
    REQUIRE(!evs.empty());
    CHECK(dgtest::call_states(evs).front() == DG_CALL_DIALING);
    CHECK(evs.back().type == DG_EVENT_CALL_STATE);
    CHECK(evs.back().call_state == DG_CALL_ENDED);
    CHECK(count_state(evs, DG_CALL_ENDED) == 1);
    CHECK(count_state(evs, DG_CALL_DIALING) == 1);
}

TEST_CASE("call: hangup immediately after make") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "100", &id) == DG_OK);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    check_dead(e.h, id);  // dead as soon as hangup returned (ENDED queued)
    dgtest::AnyEvent ended;
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED, &ended));
    MESSAGE("abandoned call ended with " << ended.sip_status << " " << ended.reason);
    e.destroy();
    const auto states = dgtest::call_states(e.log.for_call(id));
    CHECK(states == std::vector<dg_call_state>{DG_CALL_DIALING, DG_CALL_ENDED});
}

TEST_CASE("call: ids are never reused") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id prev = 0;
    for (int i = 0; i < 6; ++i) {
        dg_call_id id = 0;
        REQUIRE(dg_call_make(e.h, acc, "100", &id) == DG_OK);
        CHECK(id > prev);
        prev = id;
        CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    }
}

TEST_CASE("call: state checks on a call without media") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "sip:100@127.0.0.1:1", &id) == DG_OK);
    dg_call_stats s = sized_stats();
    CHECK(dg_call_get_stats(e.h, id, &s) == DG_ERR_INVALID_STATE);
    CHECK(dg_call_answer(e.h, id) == DG_ERR_INVALID_STATE);  // outgoing
    CHECK(dg_call_set_hold(e.h, id, 1) == DG_ERR_INVALID_STATE);
    CHECK(dg_call_set_hold(e.h, id, 0) == DG_ERR_INVALID_STATE);
    CHECK(dg_call_set_mute(e.h, id, 1) == DG_OK);  // remembered until media exists
    CHECK(dg_call_set_mute(e.h, id, 0) == DG_OK);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
}

TEST_CASE("call: DTMF digit validation") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "100", &id) == DG_OK);
    const std::string too_many(33, '1');
    for (const char* bad : {"", "12x", "1 2", "E", "#\n", "+", too_many.c_str()}) {
        CAPTURE(bad);
        CHECK(dg_call_send_dtmf(e.h, id, bad) == DG_ERR_INVALID_ARG);
    }
    CHECK(dg_call_send_dtmf(e.h, id, nullptr) == DG_ERR_INVALID_ARG);
    // Valid digits, but there is no media yet.
    const std::string max_digits(32, '#');
    for (const char* ok : {"0123456789*#ABCD", "abcd", max_digits.c_str()}) {
        CAPTURE(ok);
        CHECK(dg_call_send_dtmf(e.h, id, ok) == DG_ERR_INVALID_STATE);
    }
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
}

TEST_CASE("call: call limit, then engine destroy with calls in progress is clean and bounded") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    std::vector<dg_call_id> ids;
    for (int i = 0; i < 4; ++i) {
        dg_call_id id = 0;
        REQUIRE(dg_call_make(e.h, acc, "100", &id) == DG_OK);
        ids.push_back(id);
    }
    dg_call_id extra = 9;
    CHECK(dg_call_make(e.h, acc, "100", &extra) == DG_ERR_LIMIT);
    CHECK(extra == DG_INVALID_ID);
    for (dg_call_id id : ids) REQUIRE(e.log.wait_call_state(id, DG_CALL_DIALING));

    const auto start = std::chrono::steady_clock::now();
    e.destroy();
    const auto elapsed = std::chrono::steady_clock::now() - start;
    CHECK(elapsed < std::chrono::seconds(5));
    for (dg_call_id id : ids) {
        CAPTURE(id);
        const auto evs = e.log.for_call(id);
        REQUIRE(!evs.empty());
        CHECK(evs.back().call_state == DG_CALL_ENDED);
        CHECK(count_state(evs, DG_CALL_ENDED) == 1);
    }
}

TEST_CASE("call: removing an account ends its calls only") {
    CallEngine e;
    const dg_account_id acc1 = e.add_account(DG_TRANSPORT_UDP);
    const dg_account_id acc2 = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id c1 = 0, c2 = 0;
    REQUIRE(dg_call_make(e.h, acc1, "100", &c1) == DG_OK);
    REQUIRE(dg_call_make(e.h, acc2, "100", &c2) == DG_OK);
    REQUIRE(dg_account_remove(e.h, acc1) == DG_OK);
    check_dead(e.h, c1);  // ENDED was queued before dg_account_remove returned
    REQUIRE(e.log.wait_call_state(c1, DG_CALL_ENDED));
    CHECK(dg_call_set_mute(e.h, c2, 1) == DG_OK);  // the other account's call lives on
    CHECK(dg_call_make(e.h, acc1, "100", &c1) == DG_ERR_NOT_FOUND);
    CHECK(dg_call_hangup(e.h, c2, 0) == DG_OK);
    e.destroy();
    CHECK(dgtest::call_states(e.log.for_call(c2)).back() == DG_CALL_ENDED);
}

TEST_CASE("call: hangup of an outgoing call with an explicit status") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "100", &id) == DG_OK);
    CHECK(dg_call_hangup(e.h, id, 486) == DG_OK);  // not an incoming call: normal clearing
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    check_dead(e.h, id);
}

// ---- REVIEW-001 R1/R19: PJSUA call slots that no longer match the core's calls ----

namespace {

// Runs `fn` on the engine thread (PJSUA C API is engine-thread confined).
template <class Fn>
void on_engine(dg_engine* h, Fn&& fn) {
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        fn();
        return DG_OK;
    }) == DG_OK);
}

// The PJSUA slot of the only active PJSUA call.
int only_slot(dg_engine* h) {
    int slot = PJSUA_INVALID_ID;
    on_engine(h, [&] {
        pjsua_call_id ids[PJSUA_MAX_CALLS];
        unsigned count = PJSUA_MAX_CALLS;
        if (pjsua_enum_calls(ids, &count) == PJ_SUCCESS && count == 1) slot = ids[0];
    });
    return slot;
}

} // namespace

TEST_CASE("call: PJSUA ends a call without onCallState -> ENDED exactly once (R19 sweep)") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "sip:100@127.0.0.1:1", &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_DIALING));
    const int slot = only_slot(e.h);
    REQUIRE(slot != PJSUA_INVALID_ID);
    // What PJSUA's async media-init failure path does to the slot: the user
    // data is gone (reset_call) and the call is torn down, so PJSUA2 never
    // calls onCallState on our object.
    on_engine(e.h, [&] {
        pjsua_call_set_user_data(slot, nullptr);
        pjsua_call_hangup(slot, 0, nullptr, nullptr);
    });
    dgtest::AnyEvent ended;
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED, &ended, std::chrono::seconds(5)));
    check_dead(e.h, id);
    e.destroy();
    const auto evs = e.log.for_call(id);
    CHECK(count_state(evs, DG_CALL_ENDED) == 1);
    REQUIRE(!evs.empty());
    CHECK(evs.back().call_state == DG_CALL_ENDED);
}

TEST_CASE("call: a PJSUA call carrying an existing call's object is detached and hung up (R1 sweep)") {
    CallEngine e;
    const dg_account_id acc = e.add_account(DG_TRANSPORT_UDP);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, "sip:100@127.0.0.1:1", &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_DIALING));
    const int own = only_slot(e.h);
    REQUIRE(own != PJSUA_INVALID_ID);
    // Exactly what pjsua_call.c on_call_transferred() does for an accepted
    // REFER: dial a new call with the parent call's user data. PJSUA2's
    // Call::lookup() then rewrites the parent's call id to the new slot.
    int foreign = PJSUA_INVALID_ID;
    on_engine(e.h, [&] {
        pjsua_call_info info;
        REQUIRE(pjsua_call_get_info(own, &info) == PJ_SUCCESS);
        char dst_buf[] = "sip:evil@127.0.0.1:1";
        const pj_str_t dst = pj_str(dst_buf);
        REQUIRE(pjsua_call_make_call(info.acc_id, &dst, nullptr, pjsua_call_get_user_data(own), nullptr, &foreign) ==
                PJ_SUCCESS);
    });
    REQUIRE(foreign != PJSUA_INVALID_ID);
    REQUIRE(foreign != own);
    // The sweep runs after every poll slice.
    bool detached = false;
    for (int i = 0; i < 50 && !detached; ++i) {
        std::this_thread::sleep_for(std::chrono::milliseconds(100));
        on_engine(e.h, [&] {
            detached = pjsua_call_get_user_data(foreign) == nullptr && !pjsua_call_is_active(foreign);
        });
    }
    CHECK(detached);
    // The original call keeps working on its own slot.
    CHECK(dg_call_set_mute(e.h, id, 1) == DG_OK);
    CHECK(dgtest::call_states(e.log.for_call(id)).back() == DG_CALL_DIALING);
    REQUIRE(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    bool own_released = false;
    on_engine(e.h, [&] { own_released = !pjsua_call_is_active(own); });
    CHECK(own_released);  // hangup addressed the call's own slot
    e.destroy();
    CHECK(count_state(e.log.for_call(id), DG_CALL_ENDED) == 1);
}

// ---- REVIEW-001 R14/R15: received DTMF bounds ----------------------------------

TEST_CASE("call: DTMF limiter admits a burst, then the refill rate") {
    using Clock = dringg::DtmfLimiter::Clock;
    constexpr int kBurst = static_cast<int>(dringg::DtmfLimiter::kBurst);
    dringg::DtmfLimiter lim;
    const Clock::time_point t0 = Clock::now();
    int admitted = 0;
    for (int i = 0; i < 1000; ++i) admitted += lim.admit(t0) ? 1 : 0;
    CHECK(admitted == kBurst);
    CHECK(lim.dropped() == static_cast<uint64_t>(1000 - admitted));
    // One second later: kPerSecond more digits, never more than the burst.
    admitted = 0;
    for (int i = 0; i < 1000; ++i) admitted += lim.admit(t0 + std::chrono::seconds(1)) ? 1 : 0;
    CHECK(admitted == static_cast<int>(std::min(dringg::DtmfLimiter::kBurst, dringg::DtmfLimiter::kPerSecond)));
    // A normal dialling pace (one digit per 100 ms) is never limited.
    dringg::DtmfLimiter calm;
    for (int i = 0; i < 200; ++i) CHECK(calm.admit(t0 + std::chrono::milliseconds(100 * i)));
    CHECK(calm.dropped() == 0);
    // Time going backwards does not mint tokens.
    dringg::DtmfLimiter back;
    for (int i = 0; i < kBurst; ++i) CHECK(back.admit(t0 + std::chrono::seconds(10)));
    CHECK_FALSE(back.admit(t0));
    CHECK_FALSE(back.admit(t0 + std::chrono::seconds(10)));
}

TEST_CASE("call: received DTMF flood from media threads is bounded and logged once") {
    dgtest::EventLog log;
    dgtest::LogCapture logs;
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
    c.on_log = &dgtest::LogCapture::callback;
    c.log_user_data = &logs;
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:1");
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(h, acc, "sip:100@127.0.0.1:1", &id) == DG_OK);
    REQUIRE(log.wait_call_state(id, DG_CALL_DIALING));
    int slot = PJSUA_INVALID_ID;
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        slot = h->impl.calls()->own_slot(id);
        return DG_OK;
    }) == DG_OK);
    REQUIRE(slot != PJSUA_INVALID_ID);

    // Two stand-in media threads deliver 5000 digits each as fast as they can.
    const auto start = std::chrono::steady_clock::now();
    std::vector<std::thread> threads;
    for (int t = 0; t < 2; ++t) {
        threads.emplace_back([slot] {
            for (int i = 0; i < 5000; ++i) dringg::deliver_media_dtmf(slot, '5');
        });
    }
    for (auto& t : threads) t.join();
    // Out-of-range slots are ignored.
    for (int s : {-1, PJSUA_MAX_CALLS, PJSUA_MAX_CALLS + 7}) dringg::deliver_media_dtmf(s, '1');
    std::this_thread::sleep_for(std::chrono::milliseconds(300));
    REQUIRE(dg_call_hangup(h, id, 0) == DG_OK);
    REQUIRE(log.wait_call_state(id, DG_CALL_ENDED));
    const double elapsed = std::chrono::duration<double>(std::chrono::steady_clock::now() - start).count();
    dringg::deliver_media_dtmf(slot, '9');  // the slot has no call any more: nothing happens
    CHECK(dg_engine_destroy(h) == DG_OK);

    size_t digits = 0;
    bool after_end = false;
    bool ended = false;
    for (const auto& ev : log.for_call(id)) {
        if (ev.type == DG_EVENT_DTMF) {
            ++digits;
            CHECK(ev.dtmf_digit == '5');
            after_end = after_end || ended;
        }
        ended = ended || (ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_ENDED);
    }
    MESSAGE("DTMF flood: " << digits << " of 10000 digits delivered in " << elapsed << " s");
    CHECK(digits >= 1);
    CHECK(static_cast<double>(digits) <=
          dringg::DtmfLimiter::kBurst + dringg::DtmfLimiter::kPerSecond * elapsed + 1.0);
    CHECK_FALSE(after_end);
    size_t warnings = 0;
    for (const auto& line : logs.snapshot()) warnings += line.find("received DTMF flood") != std::string::npos ? 1 : 0;
    CHECK(warnings == 1);
}
