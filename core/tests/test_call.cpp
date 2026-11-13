// Call C ABI without a SIP server: validation, dead ids, failing and
// abandoned calls, limits, shutdown and account removal.
//
// "Black hole" calls go to UDP 127.0.0.1:1: nothing answers and macOS/Linux
// do not report ICMP errors on PJSIP's unconnected UDP socket, so the INVITE
// stays in DIALING (Timer B, 32 s) until we end it. TCP to the same port is
// refused at once, which makes a fast-failing call.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include <chrono>
#include <cstring>
#include <string>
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
        "100", "alice.smith", "+1(555)123-4567", "a;b=c", "x!~*'&=$,?/_", max_len,
        "sip:bob@example.com", "SIPS:bob@example.com;transport=tls", "sip:600@127.0.0.1:5060",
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
