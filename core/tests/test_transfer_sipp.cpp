// FIX-004 (REVIEW-002 S1, S2, S3, BYE after 202, S11 transfer test gaps):
// blind transfer we initiate, against local SIPp scenarios
// (core/tests/sipp/uas_xfer_*.xml) on 127.0.0.1, no registrar, accounts with
// register_on_add = 0. Every test skips (doctest MESSAGE) when `sipp` is not on
// PATH. POSIX only. Each scenario encodes the expected SIP messages (a SIPp exit
// status other than 0 is a failure of the core's behaviour).
//
// SIPp processes and UDP ports come from the shared helpers in test_support.hpp
// (dgtest::Sipp; dgtest::reserve_udp_port, which has no "bind port 0, close,
// reuse" race between parallel test processes).
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_manager.hpp"
#include "engine.hpp"

#include <chrono>
#include <cstdint>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;
using States = std::vector<int32_t>;
using dgtest::scenario;
using dgtest::sipp_available;

// One SIPp UAS running one call of `scenario_file` on `port` (no -key options).
struct Sipp : dgtest::Sipp {
    Sipp(const std::string& scenario_file, uint16_t port) : dgtest::Sipp(scenario_file, port, {}) {}
};

struct SippEngine {
    dgtest::TransferLog log;
    dg_engine* h = nullptr;
    uint16_t port = 0;

    SippEngine() {
        port = dgtest::reserve_udp_port();
        dg_engine_config c = dgtest::base_config(&dgtest::TransferLog::callback, &log);
        c.udp_port = port;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~SippEngine() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }
    // Account towards the SIPp peer, no registration; `password` for digest challenges.
    dg_account_id account(uint16_t peer_port, const char* password = nullptr) {
        const std::string domain = "127.0.0.1:" + std::to_string(peer_port);
        dg_account_config a = dgtest::account_config("tester", domain.c_str());
        a.transport = DG_TRANSPORT_UDP;
        a.register_on_add = 0;
        a.password = password;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }
    dg_call_id call_uas(dg_account_id acc, uint16_t peer_port) {
        const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer_port);
        dg_call_id id = 0;
        REQUIRE(dg_call_make(h, acc, dest.c_str(), &id) == DG_OK);
        return id;
    }
    size_t count_ended(dg_call_id id) {
        size_t n = 0;
        for (const auto& ev : log.for_call(id)) {
            n += (ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_ENDED) ? 1 : 0;
        }
        return n;
    }
};

void set_transfer_timing(dg_engine* h, std::chrono::milliseconds timeout, std::chrono::milliseconds grace) {
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        h->impl.calls()->set_transfer_timing({timeout, grace});
        return DG_OK;
    }) == DG_OK);
}

dg_status set_hold_retry(dg_engine* h, dg_call_id id, int32_t hold) {
    dg_status st = DG_ERR_INVALID_STATE;
    for (int i = 0; i < 25; ++i) {
        st = dg_call_set_hold(h, id, hold);
        if (st == DG_OK) break;
        std::this_thread::sleep_for(200ms);
    }
    return st;
}

void hang_up(SippEngine& e, dg_call_id id) {
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
}

// The call survived the transfer: not ENDED, DTMF and hold work.
void check_call_usable(SippEngine& e, dg_call_id id) {
    CHECK(e.count_ended(id) == 0);
    CHECK(dg_call_send_dtmf(e.h, id, "1") == DG_OK);
    const size_t mark = e.log.size();
    CHECK(set_hold_retry(e.h, id, 1) == DG_OK);
    CHECK(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark));
}

// ---- FIX-004 helpers ------------------------------------------------------------

std::vector<int32_t> transfer_codes(dgtest::TransferLog& log, dg_call_id id) {
    std::vector<int32_t> out;
    for (const auto& t : log.transfers_of(id)) out.push_back(t.sip_status);
    return out;
}

size_t count_transfer_state(dgtest::TransferLog& log, dg_call_id id, int32_t state) {
    size_t n = 0;
    for (const auto& t : log.transfers_of(id)) n += t.transfer_state == state ? 1 : 0;
    return n;
}

// Exactly one ENDED, and it is the call's last event (nothing after ENDED).
void check_ended_last(SippEngine& e, dg_call_id id) {
    CHECK(e.count_ended(id) == 1);
    const auto evs = e.log.for_call(id);
    REQUIRE(!evs.empty());
    CHECK(evs.back().type == DG_EVENT_CALL_STATE);
    CHECK(evs.back().call_state == DG_CALL_ENDED);
}

} // namespace

TEST_CASE("sipp attended transfer: REFER carries Replaces and preserves the consultation until confirmed outcome") {
    if (!sipp_available()) return;
    for (const bool success : {false, true}) {
        CAPTURE(success);
        const uint16_t peer = dgtest::reserve_udp_port();
        const uint16_t target = dgtest::reserve_udp_port();
        dgtest::Sipp source(scenario("uas_xfer_attended.xml"), peer,
                           {{"final_status", success ? "200 OK" : "486 Busy Here"}});
        Sipp consultation(scenario("uas_focus.xml"), target);
        SippEngine e;
        set_transfer_timing(e.h, 10000ms, 500ms);
        const dg_account_id acc = e.account(peer);
        const dg_call_id call = e.call_uas(acc, peer);
        REQUIRE(e.log.wait_call_state(call, DG_CALL_ACTIVE));
        REQUIRE(e.log.wait_media(call, DG_MEDIA_ACTIVE));
        const dg_call_id consult = e.call_uas(acc, target);
        REQUIRE(e.log.wait_call_state(consult, DG_CALL_ACTIVE));
        REQUIRE(e.log.wait_media(consult, DG_MEDIA_ACTIVE));
        REQUIRE(e.log.wait_media(call, DG_MEDIA_LOCAL_HOLD));
        REQUIRE(dg_call_transfer_attended(e.h, call, consult) == DG_OK);
        REQUIRE(e.log.wait_transfer(call, success ? DG_TRANSFER_SUCCEEDED : DG_TRANSFER_FAILED));
        CHECK(e.count_ended(consult) == 0);
        if (success) REQUIRE(e.log.wait_call_state(call, DG_CALL_ENDED));
        else {
            CHECK(e.count_ended(call) == 0);
            hang_up(e, call);
        }
        hang_up(e, consult);
        CHECK_SIPP_PASSED(source);
        CHECK_SIPP_PASSED(consultation);
    }
}

// ---- S1: REFER challenged with 401/407 ---------------------------------------------

TEST_CASE("sipp transfer fix S1: REFER 407, authenticated REFER 202, NOTIFY 100 + 200 -> SUCCEEDED, never FAILED") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_auth.xml"), peer);
    SippEngine e;
    set_transfer_timing(e.h, std::chrono::seconds(30), 300ms);
    const dg_account_id acc = e.account(peer, "secret");
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent ok;
    CHECK(e.log.wait_transfer(id, DG_TRANSFER_SUCCEEDED, &ok, 0, 5000ms));
    CHECK(ok.sip_status == 200);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));  // our BYE after the grace
    CHECK_SIPP_PASSED(uas);  // both NOTIFYs answered 200, then our BYE
    e.destroy();
    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_SUCCEEDED});
    CHECK(transfer_codes(e.log, id) == std::vector<int32_t>{0, 202, 100, 200});
    CHECK(count_transfer_state(e.log, id, DG_TRANSFER_FAILED) == 0);
    check_ended_last(e, id);
}

TEST_CASE("sipp transfer fix S1: the authenticated REFER is challenged again -> exactly one FAILED 407 after it - call usable") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_auth_reject.xml"), peer);
    SippEngine e;
    const dg_account_id acc = e.account(peer, "wrong-password");
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    const auto start = std::chrono::steady_clock::now();
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed));
    // The second 407 comes 400 ms after the authenticated REFER: a FAILED
    // reported on the first challenge (while PJSIP retries) arrives earlier.
    CHECK(std::chrono::steady_clock::now() - start >= 300ms);
    CHECK(failed.sip_status == 407);
    std::this_thread::sleep_for(300ms);
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);  // no third REFER
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_FAILED});
    check_ended_last(e, id);
}

TEST_CASE("sipp transfer fix S1: REFER 407 and no credentials -> exactly one FAILED 407, no second REFER - call usable") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_auth_nocred.xml"), peer);
    SippEngine e;
    const dg_account_id acc = e.account(peer);  // no password
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed));
    CHECK(failed.sip_status == 407);
    std::this_thread::sleep_for(300ms);
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_FAILED});
    check_ended_last(e, id);
}

// ---- S2: a stale NOTIFY of an earlier REFER after a retry --------------------------

namespace {

void run_stale_notify(const char* scenario_name) {
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario(scenario_name), peer);
    SippEngine e;
    set_transfer_timing(e.h, 1500ms, 300ms);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent timed_out;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &timed_out, 0, 5000ms));
    CHECK(timed_out.sip_status == 0);
    const size_t mark = e.log.size();
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);  // REFER #2
    dgtest::TransferEvent failed;
    CHECK(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed, mark, 5000ms));
    CHECK(failed.sip_status == 486);
    CHECK(failed.reason == "Busy Here");
    std::this_thread::sleep_for(800ms);  // > grace: a SUCCEEDED would have hung up our leg by now
    CHECK(count_transfer_state(e.log, id, DG_TRANSFER_SUCCEEDED) == 0);
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);  // stale NOTIFY 481, genuine NOTIFY 200, our BYE
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS,
                                              DG_TRANSFER_FAILED, DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED,
                                              DG_TRANSFER_FAILED});
    check_ended_last(e, id);
}

} // namespace

TEST_CASE("sipp transfer fix S2: stale NOTIFY 200 of REFER #1 after a retry -> 481, REFER #2 ends FAILED 486, call stays") {
    if (!sipp_available()) return;
    run_stale_notify("uas_xfer_stale_notify.xml");
}

TEST_CASE("sipp transfer fix S2: id-less stale NOTIFY after a second REFER is never attributed to it") {
    if (!sipp_available()) return;
    run_stale_notify("uas_xfer_stale_idless.xml");
}

// ---- S3: a burst of identical NOTIFY 180 -------------------------------------------

TEST_CASE("sipp transfer fix S3: 200 identical NOTIFY 180 -> one PROGRESS 180, then FAILED 486") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_flood.xml"), peer);
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent failed;
    CHECK(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed, 0, 15000ms));
    CHECK(failed.sip_status == 486);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);  // every NOTIFY answered 200
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS,
                                              DG_TRANSFER_PROGRESS, DG_TRANSFER_FAILED});
    CHECK(transfer_codes(e.log, id) == std::vector<int32_t>{0, 202, 100, 180, 486});
    check_ended_last(e, id);
}

// ---- BYE right after 202 -----------------------------------------------------------

TEST_CASE("sipp transfer fix: the peer hangs up after accepting the REFER -> no FAILED (outcome unknown), ENDED once and last") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_bye_early.xml"), peer);
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK(dg_call_transfer(e.h, id, "target") == DG_ERR_NOT_FOUND);
    CHECK_SIPP_PASSED(uas);
    std::this_thread::sleep_for(300ms);  // the subscription is dropped by the next reap()
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS});
    check_ended_last(e, id);
}

// ---- S11 test gaps: lifecycle while a transfer subscription is alive ----------------

TEST_CASE("sipp transfer fix: engine destroy while a transfer subscription is alive -> ENDED once, nothing after") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_open.xml"), peer);
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_PROGRESS));
    e.destroy();  // hangs up (BYE), drops the subscription before libDestroy
    CHECK_SIPP_PASSED(uas);
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS});
    check_ended_last(e, id);
}

TEST_CASE("sipp transfer fix: dg_account_remove while a transfer is in progress -> ENDED once, nothing after") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_open.xml"), peer);
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_PROGRESS));
    REQUIRE(dg_account_remove(e.h, acc) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    std::this_thread::sleep_for(300ms);  // reap() drops the subscription
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS});
    check_ended_last(e, id);
}

TEST_CASE("sipp transfer fix: network change during a transfer -> no crash, transfer ends FAILED by timeout, call usable") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_open.xml"), peer);
    SippEngine e;
    set_transfer_timing(e.h, 2500ms, 300ms);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_PROGRESS));
    REQUIRE(dg_engine_handle_network_change(e.h) == DG_OK);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed, 0, 8000ms));
    CHECK(failed.sip_status == 0);
    CHECK(failed.reason.find("no final transfer status") != std::string::npos);
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);  // recovery re-INVITE, hold re-INVITE, our BYE
    e.destroy();
    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_FAILED});
    check_ended_last(e, id);
}

// ---- REVIEW-002 S10: transfer housekeeping never runs inside on_incoming_call ----------

TEST_CASE("sipp transfer fix S10: an INVITE arriving at the hang-up grace expiry -> one ENDED, new call INCOMING, no housekeeping in the callback") {
    if (!sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    Sipp uas(scenario("uas_xfer_stay.xml"), peer);  // never hangs up: the core does after the grace
    SippEngine e;
    constexpr auto kGrace = 1500ms;
    set_transfer_timing(e.h, std::chrono::seconds(30), kGrace);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_SUCCEEDED, nullptr, 0, 5000ms));
    const auto succeeded = std::chrono::steady_clock::now();
    // dgtest::Sipp waits 300 ms after spawning; the INVITE then leaves at once:
    // it reaches the engine about when the grace expires and our BYE is due.
    std::this_thread::sleep_until(succeeded + kGrace - 350ms);
    const size_t mark = e.log.size();
    dgtest::Sipp uac(scenario("uac_call.xml"), dgtest::reserve_udp_port(),
                     {{"target", "sip:tester@127.0.0.1:" + std::to_string(e.port)}},
                     "127.0.0.1:" + std::to_string(e.port));
    dgtest::AnyEvent incoming;
    REQUIRE(e.log.wait_for(
        [](const dgtest::AnyEvent& ev) { return ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_INCOMING; },
        &incoming, mark));
    CHECK(incoming.call_id != id);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED));  // our BYE after the grace
    std::this_thread::sleep_for(500ms);
    unsigned ticks_in_callback = 99;
    REQUIRE(e.h->impl.run_on_engine([&]() -> dg_status {
        ticks_in_callback = e.h->impl.calls()->transfer_ticks_in_callback();
        return DG_OK;
    }) == DG_OK);
    CHECK(ticks_in_callback == 0);
    CHECK(e.count_ended(incoming.call_id) == 0);  // the new call still rings
    hang_up(e, incoming.call_id);
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    check_ended_last(e, id);
    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_SUCCEEDED});
}

