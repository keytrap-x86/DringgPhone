// FIX-004 (REVIEW-002 S1, S2, S3, BYE after 202, S11 transfer test gaps):
// blind transfer we initiate, against local SIPp scenarios
// (core/tests/sipp/uas_xfer_*.xml) on 127.0.0.1, no registrar, accounts with
// register_on_add = 0. Every test skips (doctest MESSAGE) when `sipp` is not on
// PATH. POSIX only. Each scenario encodes the expected SIP messages (a SIPp exit
// status other than 0 is a failure of the core's behaviour).
//
// The SIPp process runner and a few call helpers are duplicated from the
// file-local ones in test_call_sipp.cpp (kept minimal; that file is not shared).
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_manager.hpp"
#include "engine.hpp"

#if !defined(_WIN32)

#include <arpa/inet.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <signal.h>
#include <spawn.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <unistd.h>

#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <optional>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

extern char** environ;

namespace {

using namespace std::chrono_literals;
using States = std::vector<int32_t>;

// ---- duplicated from test_call_sipp.cpp -------------------------------------------

bool sipp_on_path() {
    const char* path = std::getenv("PATH");
    if (!path) return false;
    std::stringstream ss(path);
    std::string dir;
    while (std::getline(ss, dir, ':')) {
        if (!dir.empty() && ::access((dir + "/sipp").c_str(), X_OK) == 0) return true;
    }
    return false;
}

bool sipp_available() {
    static const bool available = sipp_on_path();
    if (!available) MESSAGE("sipp is not on PATH: SIPp test skipped");
    return available;
}

std::string scenario(const char* name) { return std::string(DRINGG_SIPP_SCENARIO_DIR) + "/" + name; }

uint16_t free_udp_port() {
    const int fd = ::socket(AF_INET, SOCK_DGRAM, 0);
    REQUIRE(fd >= 0);
    sockaddr_in addr{};
    addr.sin_family = AF_INET;
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    REQUIRE(::bind(fd, reinterpret_cast<sockaddr*>(&addr), sizeof(addr)) == 0);
    socklen_t len = sizeof(addr);
    REQUIRE(::getsockname(fd, reinterpret_cast<sockaddr*>(&addr), &len) == 0);
    ::close(fd);
    return ntohs(addr.sin_port);
}

// One SIPp UAS process running one call of a scenario.
class Sipp {
public:
    Sipp(const std::string& scenario_file, uint16_t port) {
        const std::string tmpl = (std::filesystem::temp_directory_path() / "dringg-sipp-XXXXXX").string();
        std::vector<char> dir_template(tmpl.begin(), tmpl.end());
        dir_template.push_back('\0');
        const char* dir = ::mkdtemp(dir_template.data());
        REQUIRE(dir != nullptr);
        dir_ = dir;
        error_file_ = dir_ + "/errors.log";
        message_file_ = dir_ + "/messages.log";
        std::vector<std::string> args = {"sipp", "-sf", scenario_file, "-i", "127.0.0.1", "-p", std::to_string(port),
                                         "-t", "u1", "-m", "1", "-nostdin", "-timeout", "30", "-timeout_error",
                                         "-recv_timeout", "10000", "-trace_err", "-error_file", error_file_,
                                         "-trace_msg", "-message_file", message_file_};
        std::vector<char*> argv;
        for (auto& a : args) argv.push_back(a.data());
        argv.push_back(nullptr);
        posix_spawn_file_actions_t actions;
        posix_spawn_file_actions_init(&actions);
        posix_spawn_file_actions_addopen(&actions, STDIN_FILENO, "/dev/null", O_RDONLY, 0);
        posix_spawn_file_actions_addopen(&actions, STDOUT_FILENO, "/dev/null", O_WRONLY, 0);
        posix_spawn_file_actions_addopen(&actions, STDERR_FILENO, "/dev/null", O_WRONLY, 0);
        const int rc = ::posix_spawnp(&pid_, "sipp", &actions, nullptr, argv.data(), environ);
        posix_spawn_file_actions_destroy(&actions);
        REQUIRE(rc == 0);
        std::this_thread::sleep_for(300ms);  // let SIPp bind its port
    }
    ~Sipp() {
        if (pid_ > 0) {
            ::kill(pid_, SIGKILL);
            int status = 0;
            ::waitpid(pid_, &status, 0);
        }
        std::remove(error_file_.c_str());
        std::remove(message_file_.c_str());
        ::rmdir(dir_.c_str());
    }
    Sipp(const Sipp&) = delete;
    Sipp& operator=(const Sipp&) = delete;

    // SIPp's exit status (0: the scenario passed), -1 on timeout.
    int wait(std::chrono::seconds timeout = 20s) {
        const auto deadline = std::chrono::steady_clock::now() + timeout;
        while (pid_ > 0) {
            int status = 0;
            if (::waitpid(pid_, &status, WNOHANG) == pid_) {
                pid_ = -1;
                return WIFEXITED(status) ? WEXITSTATUS(status) : 128 + WTERMSIG(status);
            }
            if (std::chrono::steady_clock::now() > deadline) break;
            std::this_thread::sleep_for(50ms);
        }
        return -1;
    }
    std::string report() const {
        return "--- sipp errors ---\n" + slurp(error_file_) + "--- sipp messages ---\n" + slurp(message_file_);
    }

private:
    static std::string slurp(const std::string& path) {
        std::ifstream in(path);
        std::stringstream ss;
        ss << in.rdbuf();
        return ss.str();
    }
    pid_t pid_ = -1;
    std::string dir_, error_file_, message_file_;
};

#define CHECK_SIPP_PASSED(sipp)                          \
    do {                                                 \
        const int sipp_status_ = (sipp).wait();          \
        if (sipp_status_ != 0) MESSAGE((sipp).report()); \
        CHECK(sipp_status_ == 0);                        \
    } while (false)

struct SippEngine {
    dgtest::TransferLog log;
    dg_engine* h = nullptr;
    uint16_t port = 0;

    SippEngine() {
        port = free_udp_port();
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

// ---- S1: REFER challenged with 401/407 ---------------------------------------------

TEST_CASE("sipp transfer fix S1: REFER 407, authenticated REFER 202, NOTIFY 100 + 200 -> SUCCEEDED, never FAILED") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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
    const uint16_t peer = free_udp_port();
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

#endif // !_WIN32
