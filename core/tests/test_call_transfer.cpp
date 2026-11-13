// CORE-030 without a SIP peer: the defensive message/sipfrag parser, the
// content-type check, the dg_event layout (transfer_state appended) and
// dg_call_transfer argument / state errors. The SIP flows (REFER, NOTIFY, BYE)
// are in test_call_sipp.cpp ("sipp transfer:") and test_call_live.cpp.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_transfer.hpp"
#include "engine.hpp"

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

TEST_CASE("transfer: dg_event grew by transfer_state at the end; the core reports its own struct_size") {
    // Appended after the last pointer: every older field keeps its offset.
    CHECK(offsetof(dg_event, transfer_state) > offsetof(dg_event, codec));
    CHECK(offsetof(dg_event, transfer_state) + sizeof(int32_t) <= sizeof(dg_event));
    CHECK(sizeof(dg_event) - offsetof(dg_event, transfer_state) < sizeof(void*) + sizeof(int32_t));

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
