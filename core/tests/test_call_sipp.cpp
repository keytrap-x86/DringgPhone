// Call layer against local SIPp scenarios (core/tests/sipp/*.xml) on
// 127.0.0.1: no registrar, accounts with register_on_add = 0, calls to
// sip:uas@127.0.0.1:<sipp port>. Every test skips (doctest MESSAGE) when
// `sipp` is not on PATH. POSIX only (process spawning, UDP sockets).
//
// REVIEW-001: R1 (in-dialog REFER), R2 (INVITE with Replaces), R13 (rejected
// hold re-INVITE). Each SIPp scenario encodes the expected SIP response, so
// a SIPp exit status other than 0 is a failure of the core's behaviour.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "engine.hpp"

#include <pjsua2.hpp>
// After pjsua2.hpp (needs pjsua.h): dialog Call-ID and tags for the Replaces test.
#include <pjsua-lib/pjsua_internal.h>

#if !defined(_WIN32)

#include <arpa/inet.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <poll.h>
#include <signal.h>
#include <spawn.h>
#include <sys/socket.h>
#include <sys/stat.h>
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
#include <utility>
#include <vector>

extern char** environ;

namespace {

using namespace std::chrono_literals;
using Keys = std::vector<std::pair<std::string, std::string>>;

std::optional<std::string> find_on_path(const std::string& exe) {
    const char* path = std::getenv("PATH");
    if (!path) return std::nullopt;
    std::stringstream ss(path);
    std::string dir;
    while (std::getline(ss, dir, ':')) {
        if (dir.empty()) continue;
        const std::string candidate = dir + "/" + exe;
        if (::access(candidate.c_str(), X_OK) == 0) return candidate;
    }
    return std::nullopt;
}

bool sipp_available() {
    static const bool available = find_on_path("sipp").has_value();
    if (!available) MESSAGE("sipp is not on PATH: SIPp test skipped");
    return available;
}

std::string scenario(const char* name) { return std::string(DRINGG_SIPP_SCENARIO_DIR) + "/" + name; }

// A UDP port that was free a moment ago (ephemeral range, unique per test).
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

// Bound UDP socket standing in for the REFER target: any datagram is a SIP
// request the core was tricked into sending.
class UdpTrap {
public:
    UdpTrap() {
        fd_ = ::socket(AF_INET, SOCK_DGRAM, 0);
        REQUIRE(fd_ >= 0);
        sockaddr_in addr{};
        addr.sin_family = AF_INET;
        addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        REQUIRE(::bind(fd_, reinterpret_cast<sockaddr*>(&addr), sizeof(addr)) == 0);
        socklen_t len = sizeof(addr);
        REQUIRE(::getsockname(fd_, reinterpret_cast<sockaddr*>(&addr), &len) == 0);
        port_ = ntohs(addr.sin_port);
    }
    ~UdpTrap() { ::close(fd_); }
    UdpTrap(const UdpTrap&) = delete;
    UdpTrap& operator=(const UdpTrap&) = delete;

    uint16_t port() const { return port_; }

    // The first datagram received within `timeout`, if any.
    std::optional<std::string> receive(std::chrono::milliseconds timeout) {
        pollfd p{fd_, POLLIN, 0};
        if (::poll(&p, 1, static_cast<int>(timeout.count())) <= 0) return std::nullopt;
        char buf[4096];
        const ssize_t n = ::recv(fd_, buf, sizeof(buf), 0);
        if (n <= 0) return std::nullopt;
        return std::string(buf, static_cast<std::size_t>(n));
    }

private:
    int fd_ = -1;
    uint16_t port_ = 0;
};

// One SIPp process running one call of a scenario.
class Sipp {
public:
    // `remote`: host:port for UAC scenarios, empty for UAS scenarios.
    Sipp(const std::string& scenario_file, uint16_t port, const Keys& keys, const std::string& remote = {}) {
        const std::string tmpl = (std::filesystem::temp_directory_path() / "dringg-sipp-XXXXXX").string();
        std::vector<char> dir_template(tmpl.begin(), tmpl.end());
        dir_template.push_back('\0');
        const char* dir = ::mkdtemp(dir_template.data());
        REQUIRE(dir != nullptr);
        dir_ = dir;
        error_file_ = dir_ + "/errors.log";
        message_file_ = dir_ + "/messages.log";
        std::vector<std::string> args = {"sipp",
                                         "-sf", scenario_file,
                                         "-i", "127.0.0.1",
                                         "-p", std::to_string(port),
                                         "-t", "u1",
                                         "-m", "1",
                                         "-nostdin",
                                         "-timeout", "30",
                                         "-timeout_error",
                                         "-recv_timeout", "10000",
                                         "-trace_err", "-error_file", error_file_,
                                         "-trace_msg", "-message_file", message_file_};
        for (const auto& [k, v] : keys) {
            args.push_back("-key");
            args.push_back(k);
            args.push_back(v);
        }
        if (!remote.empty()) args.push_back(remote);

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
        // Let SIPp bind its port before the core sends anything (UDP
        // retransmissions would cover a slow start, at the cost of time).
        std::this_thread::sleep_for(300ms);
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

    // SIPp's exit status (0: the scenario passed), -1 on timeout (killed).
    int wait(std::chrono::seconds timeout = 20s) {
        const auto deadline = std::chrono::steady_clock::now() + timeout;
        while (pid_ > 0) {
            int status = 0;
            const pid_t r = ::waitpid(pid_, &status, WNOHANG);
            if (r == pid_) {
                pid_ = -1;
                return WIFEXITED(status) ? WEXITSTATUS(status) : 128 + WTERMSIG(status);
            }
            if (std::chrono::steady_clock::now() > deadline) break;
            std::this_thread::sleep_for(50ms);
        }
        return -1;
    }

    // Diagnostics for a failed scenario.
    std::string report() const { return "--- sipp errors ---\n" + slurp(error_file_) + "--- sipp messages ---\n" + slurp(message_file_); }

private:
    static std::string slurp(const std::string& path) {
        std::ifstream in(path);
        std::stringstream ss;
        ss << in.rdbuf();
        return ss.str();
    }

    pid_t pid_ = -1;
    std::string dir_;
    std::string error_file_;
    std::string message_file_;
};

#define CHECK_SIPP_PASSED(sipp)                                  \
    do {                                                         \
        const int sipp_status_ = (sipp).wait();                  \
        if (sipp_status_ != 0) MESSAGE((sipp).report());         \
        CHECK(sipp_status_ == 0);                                \
    } while (false)

struct SippEngine {
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    uint16_t port = 0;

    SippEngine() {
        port = free_udp_port();
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.udp_port = port;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~SippEngine() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    // Account towards the SIPp peer, no registration.
    dg_account_id account(uint16_t peer_port) {
        const std::string domain = "127.0.0.1:" + std::to_string(peer_port);
        dg_account_config a = dgtest::account_config("tester", domain.c_str());
        a.transport = DG_TRANSPORT_UDP;
        a.register_on_add = 0;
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

    // Only the given call ever produced call events (no second call appeared).
    void check_single_call(dg_call_id id) {
        for (const auto& ev : log.snapshot()) {
            if (ev.type != DG_EVENT_REG_STATE) CHECK(ev.call_id == id);
        }
    }

    size_t count_ended(dg_call_id id) {
        size_t n = 0;
        for (const auto& ev : log.for_call(id)) {
            n += (ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_ENDED) ? 1 : 0;
        }
        return n;
    }
};

struct DialogIds {
    std::string call_id;
    std::string local_tag;
    std::string remote_tag;
};

// Call-ID and tags of the only PJSUA call (engine thread, PJSUA internals).
DialogIds only_dialog(dg_engine* h) {
    DialogIds ids;
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        pjsua_call_id slots[PJSUA_MAX_CALLS];
        unsigned count = PJSUA_MAX_CALLS;
        if (pjsua_enum_calls(slots, &count) != PJ_SUCCESS || count != 1) return DG_ERR_INVALID_STATE;
        const pjsua_call& call = pjsua_get_var()->calls[slots[0]];
        if (!call.inv || !call.inv->dlg) return DG_ERR_INVALID_STATE;
        const pjsip_dialog* dlg = call.inv->dlg;
        ids.call_id.assign(dlg->call_id->id.ptr, static_cast<std::size_t>(dlg->call_id->id.slen));
        ids.local_tag.assign(dlg->local.info->tag.ptr, static_cast<std::size_t>(dlg->local.info->tag.slen));
        ids.remote_tag.assign(dlg->remote.info->tag.ptr, static_cast<std::size_t>(dlg->remote.info->tag.slen));
        return DG_OK;
    }) == DG_OK);
    return ids;
}

} // namespace

TEST_CASE("sipp: in-dialog REFER is declined, nothing is dialled, the call lives on (R1)") {
    if (!sipp_available()) return;
    UdpTrap victim;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_refer.xml"), peer, {{"victim_port", std::to_string(victim.port())}});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    // The REFER follows 300 ms after the ACK; a dialled INVITE would reach
    // the trap within milliseconds after that.
    const auto leaked = victim.receive(2500ms);
    CHECK_FALSE(leaked.has_value());
    if (leaked) MESSAGE("request sent to the Refer-To target:\n" << *leaked);

    // The original call is untouched and still addressable by its id.
    CHECK(e.count_ended(id) == 0);
    CHECK(dg_call_set_mute(e.h, id, 1) == DG_OK);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);  // saw 603 to the REFER, then our BYE
    e.destroy();
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

TEST_CASE("sipp: REFER immediately followed by BYE: declined, call ends once, nothing dialled (R1)") {
    if (!sipp_available()) return;
    UdpTrap victim;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_refer_bye.xml"), peer, {{"victim_port", std::to_string(victim.port())}});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    const auto leaked = victim.receive(2000ms);
    CHECK_FALSE(leaked.has_value());
    if (leaked) MESSAGE("request sent to the Refer-To target:\n" << *leaked);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_ERR_NOT_FOUND);
    CHECK_SIPP_PASSED(uas);  // saw 603 to the REFER and 200 to the BYE
    e.destroy();
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

TEST_CASE("sipp: INVITE with Replaces for the active call is declined, the call lives on (R2)") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_answer.xml"), peer, {});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    const DialogIds dlg = only_dialog(e.h);
    REQUIRE(!dlg.call_id.empty());
    REQUIRE(!dlg.local_tag.empty());
    CHECK(dlg.remote_tag == "uas-tag-1");
    MESSAGE("Replaces: " << dlg.call_id << ";to-tag=" << dlg.local_tag << ";from-tag=" << dlg.remote_tag);

    const uint16_t attacker_port = free_udp_port();
    const std::string target = "sip:tester@127.0.0.1:" + std::to_string(e.port);
    Sipp uac(scenario("uac_replaces.xml"), attacker_port,
             {{"target", target},
              {"rep_call_id", dlg.call_id},
              {"rep_to_tag", dlg.local_tag},
              {"rep_from_tag", dlg.remote_tag}},
             "127.0.0.1:" + std::to_string(e.port));
    CHECK_SIPP_PASSED(uac);  // got 603, not 200

    // No new call surfaced and the replaced call is untouched.
    std::this_thread::sleep_for(300ms);
    CHECK(e.count_ended(id) == 0);
    CHECK(dg_call_set_mute(e.h, id, 1) == DG_OK);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);  // the original dialog ended with our BYE
    e.destroy();
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

TEST_CASE("sipp: a rejected hold re-INVITE does not make the next hold request a no-op (R13)") {
    if (!sipp_available()) return;
    for (const std::string file : {"uas_hold_491.xml", "uas_hold_488.xml"}) {
        CAPTURE(file);
        const uint16_t peer = free_udp_port();
        Sipp uas(scenario(file.c_str()), peer, {});
        SippEngine e;
        const dg_account_id acc = e.account(peer);
        const dg_call_id id = e.call_uas(acc, peer);
        REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
        REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

        const size_t mark = e.log.size();
        REQUIRE(dg_call_set_hold(e.h, id, 1) == DG_OK);
        // The rejection arrives over loopback at once; give PJSUA time to
        // finish the re-INVITE transaction.
        std::this_thread::sleep_for(1000ms);
        CHECK_FALSE(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark, nullptr, 10ms));
        dg_media_state reported = DG_MEDIA_NONE;
        for (const auto& ev : e.log.for_call(id)) {
            if (ev.type == DG_EVENT_CALL_MEDIA) reported = ev.media_state;
        }
        CHECK(reported == DG_MEDIA_ACTIVE);  // what is negotiated: the hold failed

        // Second request must really go out (PJSUA refuses while the first
        // re-INVITE transaction is still pending: retry briefly).
        dg_status st = DG_ERR_INVALID_STATE;
        for (int i = 0; i < 25; ++i) {
            st = dg_call_set_hold(e.h, id, 1);
            if (st == DG_OK) break;
            std::this_thread::sleep_for(200ms);
        }
        CHECK(st == DG_OK);
        CHECK(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark));
        // Now really on hold: a repeated request is a no-op.
        CHECK(dg_call_set_hold(e.h, id, 1) == DG_OK);

        CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
        CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
        CHECK_SIPP_PASSED(uas);  // second re-INVITE arrived, then BYE
        e.destroy();
        CHECK(e.count_ended(id) == 1);
    }
}

#endif // !_WIN32
