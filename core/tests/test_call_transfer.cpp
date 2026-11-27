// CORE-030 without a SIP peer: the defensive message/sipfrag parser, the
// content-type check, the dg_event layout (transfer_state appended) and
// dg_call_transfer argument / state errors. The SIP flows (REFER, NOTIFY, BYE)
// are in test_call_sipp.cpp ("sipp transfer:"), test_transfer_sipp.cpp (FIX-004)
// and test_call_live.cpp.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_transfer.hpp"
#include "engine.hpp"

#include <pjsip-simple/evsub.h>

#include <cstddef>
#include <cstring>
#include <random>
#include <string>
#include <vector>

using dringg::parse_sipfrag_status;

TEST_CASE("transfer: sipfrag status lines that parse") {
    struct Case {
        std::string body;
        int code;
        std::string reason;
    };
    const std::vector<Case> ok = {
        {"SIP/2.0 100 Trying", 100, "Trying"},
        {"SIP/2.0 100 Trying\r\n", 100, "Trying"},
        {"SIP/2.0 180 Ringing\r\nContact: <sip:x@y>\r\n\r\n", 180, "Ringing"},
        {"SIP/2.0 200 OK\n", 200, "OK"},
        {"sip/2.0 486 Busy Here", 486, "Busy Here"},
        {"SIP/2.0 603 Decline", 603, "Decline"},
        {"SIP/2.0 699 x", 699, "x"},
        {"SIP/2.0 200", 200, ""},
        {"SIP/2.0 200 ", 200, ""},
        {"SIP/2.0 503 Service \xc3\xa9 Unavailable", 503, "Service ?? Unavailable"},  // non-ASCII -> '?'
        {"SIP/2.0 200 " + std::string(500, 'A'), 200, std::string(dringg::kMaxSipfragReason, 'A')},
    };
    for (const auto& c : ok) {
        CAPTURE(c.body);
        const auto st = parse_sipfrag_status(c.body);
        REQUIRE(st.has_value());
        CHECK(st->code == c.code);
        CHECK(st->reason == c.reason);
        CHECK(st->reason.size() <= dringg::kMaxSipfragReason);
    }
}

TEST_CASE("transfer: malformed sipfrag bodies are rejected") {
    const std::vector<std::string> bad = {
        "",
        "\r\n",
        "HELLO WORLD",
        "200 OK",
        "SIP/2.0",
        "SIP/2.0 ",
        "SIP/2.0 20",
        "SIP/2.0 2000 OK",
        "SIP/2.0 200x OK",
        "SIP/2.0 099 Too Low",
        "SIP/2.0 700 Too High",
        "SIP/2.0 000 Zero",
        "SIP/2.0 -20 Neg",
        "SIP/2.0  200 OK",
        "SIP/2.0\t200 OK",
        "SIP/3.0 200 OK",
        "SIP/2.00 200 OK",
        "XSIP/2.0 200 OK",
        "\r\nSIP/2.0 200 OK",
        std::string("SIP/2.0 200 O\0K", 15),             // NUL in the status line
        std::string("SIP/2.0 2\0" "00 OK", 15),
        "SIP/2.0 200 O\x01K",
        "SIP/2.0 200 OK\x7f",
        "SIP/2.0 200 OK\tsmuggled",
        "SIP/2.0 200 " + std::string(dringg::kMaxSipfragBytes, 'A'),  // oversized body
        "INVITE sip:x@y SIP/2.0",
    };
    for (const auto& b : bad) {
        CAPTURE(b);
        CHECK_FALSE(parse_sipfrag_status(b).has_value());
    }
    // A body at the size limit still parses.
    const std::string at_limit = "SIP/2.0 180 R\r\n" + std::string(dringg::kMaxSipfragBytes - 15, 'x');
    REQUIRE(at_limit.size() == dringg::kMaxSipfragBytes);
    CHECK(parse_sipfrag_status(at_limit).has_value());
}

TEST_CASE("transfer: random bytes never crash the sipfrag parser and results stay in range") {
    std::mt19937 rng(20261113);
    std::uniform_int_distribution<int> len(0, 300);
    std::uniform_int_distribution<int> byte(0, 255);
    const std::string prefix = "SIP/2.0 ";
    for (int i = 0; i < 20000; ++i) {
        std::string s = (i % 2 == 0) ? prefix : std::string();
        const int n = len(rng);
        for (int k = 0; k < n; ++k) s.push_back(static_cast<char>(byte(rng)));
        const auto st = parse_sipfrag_status(s);
        if (st) {
            CHECK(st->code >= 100);
            CHECK(st->code <= 699);
            CHECK(st->reason.size() <= dringg::kMaxSipfragReason);
            for (unsigned char c : st->reason) CHECK((c >= 0x20 && c < 0x7f));
        }
    }
}

TEST_CASE("transfer: only message/sipfrag is accepted as NOTIFY body type") {
    CHECK(dringg::is_sipfrag_content_type("message", "sipfrag"));
    CHECK(dringg::is_sipfrag_content_type("Message", "SIPFRAG"));
    CHECK_FALSE(dringg::is_sipfrag_content_type("text", "plain"));
    CHECK_FALSE(dringg::is_sipfrag_content_type("message", "sip"));
    CHECK_FALSE(dringg::is_sipfrag_content_type("", ""));
    CHECK_FALSE(dringg::is_sipfrag_content_type("message", "sipfragx"));
}

TEST_CASE("transfer: dg_event grew by transfer_state at the end - the core reports its own struct_size") {
    // Appended after the last pointer: every older field keeps its offset.
    CHECK(offsetof(dg_event, transfer_state) > offsetof(dg_event, codec));
    CHECK(offsetof(dg_event, transfer_state) + sizeof(int32_t) <= sizeof(dg_event));
    // Later appends (audio_state, PUSH-002 push_token) follow it; nothing was inserted before it.
    CHECK(offsetof(dg_event, audio_state) == offsetof(dg_event, transfer_state) + sizeof(int32_t));

    dgtest::TransferLog log;
    dg_engine_config c = dgtest::base_config(&dgtest::TransferLog::callback, &log);
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        dringg::Event ev;
        ev.type = DG_EVENT_CALL_TRANSFER;
        ev.call_id = 7;
        ev.account_id = 3;
        ev.sip_status = 202;
        ev.transfer_state = DG_TRANSFER_ACCEPTED;
        h->impl.post_event(ev);
        dringg::Event other;
        other.type = DG_EVENT_DTMF;
        other.call_id = 7;
        other.dtmf_digit = '1';
        h->impl.post_event(other);
        return DG_OK;
    }) == DG_OK);
    REQUIRE(dg_engine_destroy(h) == DG_OK);
    const auto t = log.transfers_of(7);
    REQUIRE(t.size() == 1);
    CHECK(t[0].transfer_state == DG_TRANSFER_ACCEPTED);
    CHECK(t[0].sip_status == 202);
    CHECK(t[0].account_id == 3);
    CHECK(log.size() == 2);  // the DTMF event carries no transfer state (checked below)
}

namespace {

struct SizeProbe {
    std::vector<uint32_t> sizes;
    std::vector<int32_t> states;
    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<SizeProbe*>(user_data);
        self->sizes.push_back(ev->struct_size);
        self->states.push_back(ev->transfer_state);
    }
};

} // namespace

TEST_CASE("transfer: non-transfer events carry transfer_state NONE and the full struct_size") {
    SizeProbe probe;
    dg_engine_config c = dgtest::base_config(&SizeProbe::callback, &probe);
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        dringg::Event ev;
        ev.type = DG_EVENT_CALL_STATE;
        ev.call_id = 1;
        h->impl.post_event(ev);
        return DG_OK;
    }) == DG_OK);
    REQUIRE(dg_engine_destroy(h) == DG_OK);  // drains
    REQUIRE(probe.sizes.size() == 1);
    CHECK(probe.sizes[0] == sizeof(dg_event));
    CHECK(probe.states[0] == DG_TRANSFER_NONE);
}

TEST_CASE("transfer: dg_call_transfer argument and state errors without a peer") {
    dgtest::TransferLog log;
    dg_engine_config c = dgtest::base_config(&dgtest::TransferLog::callback, &log);
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);

    CHECK(dg_call_transfer(nullptr, 1, "100") == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer(h, 1, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer(h, 1, "") == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer(h, 1, "100?Route=x") == DG_ERR_INVALID_ARG);  // syntax is checked before the id
    for (dg_call_id id : {0, -1, 1, 12345}) {
        CAPTURE(id);
        CHECK(dg_call_transfer(h, id, "100") == DG_ERR_NOT_FOUND);
        CHECK(std::strlen(dg_last_error_message()) > 0);
    }

    // A call that is not ACTIVE (UDP black hole: DIALING until hung up).
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:1");
    a.transport = DG_TRANSPORT_UDP;
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(h, acc, "100", &id) == DG_OK);
    CHECK(dg_call_transfer(h, id, "200") == DG_ERR_INVALID_STATE);
    CHECK(dg_call_transfer(h, id, "sip:200@127.0.0.1:1") == DG_ERR_INVALID_STATE);
    CHECK(dg_call_transfer(h, id, "a b") == DG_ERR_INVALID_ARG);  // argument errors come first
    CHECK(dg_call_hangup(h, id, 0) == DG_OK);
    CHECK(dg_call_transfer(h, id, "200") == DG_ERR_NOT_FOUND);  // dead id
    REQUIRE(dg_engine_destroy(h) == DG_OK);
    CHECK(log.transfers.empty());
}

TEST_CASE("attended transfer: dialog identifiers are escaped and cannot inject URI headers") {
    using dringg::attended_transfer_uri;
    CHECK(attended_transfer_uri("sip:200@pbx.test;transport=tls", "call@host", "remote+tag", "local/tag") ==
          "sip:200@pbx.test;transport=tls?Require=replaces&Replaces=call%40host%3Bto-tag%3Dremote%2Btag%3Bfrom-tag%3Dlocal%2Ftag");
    for (const auto uri : {"sip:200@pbx.test?Route=evil", "sip:200@pbx.test\r\nRoute:evil", "tel:200", "<sip:200@pbx.test>"}) {
        CHECK_FALSE(attended_transfer_uri(uri, "call", "remote", "local"));
    }
    CHECK_FALSE(attended_transfer_uri("sip:200@pbx.test", "call;to-tag=other", "remote", "local"));
    CHECK_FALSE(attended_transfer_uri("sip:200@pbx.test", "call", "remote\r\n", "local"));
    CHECK_FALSE(attended_transfer_uri("sip:200@pbx.test", "call", "", "local"));
    CHECK_FALSE(attended_transfer_uri("sip:200@pbx.test", std::string(1025, 'x'), "remote", "local"));
}

TEST_CASE("attended transfer: distinct established calls are required") {
    dg_engine_config c = dgtest::base_config();
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    CHECK(dg_call_transfer_attended(nullptr, 1, 2) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer_attended(h, 1, 1) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer_attended(h, 1, 2) == DG_ERR_NOT_FOUND);
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:1");
    a.transport = DG_TRANSPORT_UDP;
    a.register_on_add = 0;
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
    dg_call_id source = 0, consultation = 0;
    REQUIRE(dg_call_make(h, acc, "100", &source) == DG_OK);
    REQUIRE(dg_call_make(h, acc, "200", &consultation) == DG_OK);
    CHECK(dg_call_transfer_attended(h, source, consultation) == DG_ERR_INVALID_STATE);
    a.username = "other";
    dg_account_id other_account = 0;
    dg_call_id other_call = 0;
    REQUIRE(dg_account_add(h, &a, &other_account) == DG_OK);
    REQUIRE(dg_call_make(h, other_account, "300", &other_call) == DG_OK);
    CHECK(dg_call_transfer_attended(h, source, other_call) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_hangup(h, other_call, 0) == DG_OK);
    CHECK(dg_call_hangup(h, consultation, 0) == DG_OK);
    CHECK(dg_call_transfer_attended(h, source, consultation) == DG_ERR_NOT_FOUND);
    REQUIRE(dg_engine_destroy(h) == DG_OK);
}

// ---- FIX-004 (REVIEW-002 S1, S3, BYE after 202): the record logic driven
// directly through CallTransfers' PJSIP callbacks on the engine thread. The
// subscriptions are opaque keys (never dereferenced); each test ends them with
// a TERMINATED state callback inside the same engine task, before tick() runs.

namespace {

using States = std::vector<int32_t>;

// Runs `fn(transfers)` on the engine thread of a fresh engine, destroys the
// engine (draining every event) and returns the log.
template <class Fn>
void with_transfers(dgtest::TransferLog& log, Fn&& fn) {
    dg_engine_config c = dgtest::base_config(&dgtest::TransferLog::callback, &log);
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        dringg::CallTransfers* t = dringg::CallTransfers::instance_for_test();
        if (!t) return DG_ERR_INTERNAL;
        fn(*t);
        return DG_OK;
    }) == DG_OK);
    REQUIRE(dg_engine_destroy(h) == DG_OK);
}

pjsip_evsub* fake_sub(int& anchor) { return reinterpret_cast<pjsip_evsub*>(&anchor); }

constexpr int kTerminated = PJSIP_EVSUB_STATE_TERMINATED;

size_t count_state(const std::vector<dgtest::TransferEvent>& t, int32_t state) {
    size_t n = 0;
    for (const auto& e : t) n += e.transfer_state == state ? 1 : 0;
    return n;
}

} // namespace

TEST_CASE("transfer S3: 10,000 identical NOTIFY 180 give one PROGRESS - changing codes stay under the cap") {
    dgtest::TransferLog log;
    int a = 0, b = 0;
    with_transfers(log, [&](dringg::CallTransfers& t) {
        t.insert_for_test(4242, 1, fake_sub(a));
        t.on_refer_final(fake_sub(a), 202, "Accepted");
        t.on_notify(fake_sub(a), 100, "Trying");
        for (int i = 0; i < 10000; ++i) t.on_notify(fake_sub(a), 180, "Ringing");
        t.on_notify(fake_sub(a), 486, "Busy Here");
        t.on_evsub_state(fake_sub(a), kTerminated, "");

        t.insert_for_test(4243, 1, fake_sub(b));
        t.on_refer_final(fake_sub(b), 202, "Accepted");
        for (int i = 0; i < 10000; ++i) t.on_notify(fake_sub(b), (i % 2) ? 180 : 183, "Ringing");
        t.on_notify(fake_sub(b), 603, "Decline");
        t.on_evsub_state(fake_sub(b), kTerminated, "");
    });
    CHECK(log.transfer_states(4242) ==
          States{DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_PROGRESS, DG_TRANSFER_FAILED});
    std::vector<int32_t> codes;
    for (const auto& e : log.transfers_of(4242)) codes.push_back(e.sip_status);
    CHECK(codes == std::vector<int32_t>{202, 100, 180, 486});

    const auto t2 = log.transfers_of(4243);
    CHECK(count_state(t2, DG_TRANSFER_PROGRESS) == dringg::kMaxProgressEvents);
    REQUIRE(!t2.empty());
    CHECK(t2.back().transfer_state == DG_TRANSFER_FAILED);
    CHECK(t2.back().sip_status == 603);
    CHECK(log.size() < 50);
}

TEST_CASE("transfer S1: 401/407 to the REFER is not an outcome - a definitive auth failure is exactly one FAILED") {
    dgtest::TransferLog log;
    int a = 0, b = 0, c = 0;
    with_transfers(log, [&](dringg::CallTransfers& t) {
        // Challenge, PJSIP re-sends with credentials, accepted, success.
        t.insert_for_test(10, 1, fake_sub(a));
        t.on_refer_final(fake_sub(a), 407, "Proxy Authentication Required");
        t.on_refer_final(fake_sub(a), 407, "Proxy Authentication Required");  // tsx TERMINATED repeat
        t.on_refer_final(fake_sub(a), 202, "Accepted");
        t.on_notify(fake_sub(a), 200, "OK");
        t.on_evsub_state(fake_sub(a), kTerminated, "");
        // Challenge, then PJSIP gives up (no / rejected credentials): subscription terminated.
        t.insert_for_test(11, 1, fake_sub(b));
        t.on_refer_final(fake_sub(b), 401, "Unauthorized");
        t.on_evsub_state(fake_sub(b), kTerminated, "Unauthorized");
        // Challenge, the authenticated REFER is declined.
        t.insert_for_test(12, 1, fake_sub(c));
        t.on_refer_final(fake_sub(c), 407, "Proxy Authentication Required");
        t.on_refer_final(fake_sub(c), 603, "Decline");
        t.on_evsub_state(fake_sub(c), kTerminated, "Decline");
    });
    CHECK(log.transfer_states(10) == States{DG_TRANSFER_ACCEPTED, DG_TRANSFER_SUCCEEDED});
    const auto t11 = log.transfers_of(11);
    REQUIRE(t11.size() == 1);
    CHECK(t11[0].transfer_state == DG_TRANSFER_FAILED);
    CHECK(t11[0].sip_status == 401);
    const auto t12 = log.transfers_of(12);
    REQUIRE(t12.size() == 1);
    CHECK(t12[0].transfer_state == DG_TRANSFER_FAILED);
    CHECK(t12[0].sip_status == 603);
}

TEST_CASE("transfer: call ending before the REFER is accepted -> FAILED - after it was accepted -> nothing (outcome unknown)") {
    dgtest::TransferLog log;
    int a = 0, b = 0, c = 0;
    with_transfers(log, [&](dringg::CallTransfers& t) {
        t.insert_for_test(20, 1, fake_sub(a));
        t.on_call_ended(20);
        t.on_evsub_state(fake_sub(a), kTerminated, "");

        t.insert_for_test(21, 1, fake_sub(b));
        t.on_refer_final(fake_sub(b), 202, "Accepted");
        t.on_notify(fake_sub(b), 100, "Trying");
        t.on_call_ended(21);
        t.on_notify(fake_sub(b), 200, "OK");  // after the end: never reported
        t.on_evsub_state(fake_sub(b), kTerminated, "");

        t.insert_for_test(22, 1, fake_sub(c));
        t.on_refer_final(fake_sub(c), 202, "Accepted");
        t.on_call_ended(22);
        t.on_evsub_state(fake_sub(c), kTerminated, "");
    });
    const auto t20 = log.transfers_of(20);
    REQUIRE(t20.size() == 1);
    CHECK(t20[0].transfer_state == DG_TRANSFER_FAILED);
    CHECK(t20[0].sip_status == 0);
    CHECK(log.transfer_states(21) == States{DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS});
    CHECK(log.transfer_states(22) == States{DG_TRANSFER_ACCEPTED});
}
