// Call layer against local SIPp scenarios (core/tests/sipp/*.xml) on
// 127.0.0.1: no registrar, accounts with register_on_add = 0, calls to
// sip:uas@127.0.0.1:<sipp port>. Every test skips (doctest MESSAGE) when
// `sipp` is not on PATH. POSIX only (process spawning, UDP sockets).
//
// REVIEW-001: R1 (in-dialog REFER), R2 (INVITE with Replaces), R13 (rejected
// hold re-INVITE). CORE-030 ("sipp transfer:"): blind transfer we initiate
// (REFER, NOTIFY sipfrag progress, automatic hangup, failure paths). CORE-032 ("sipp focus:"): audio focus, automatic hold,
// call waiting, call limit; the sound-device links are read from the
// conference bridge through CallManager::device_link(). Each SIPp scenario
// encodes the expected SIP messages, so a SIPp exit status other than 0 is a
// failure of the core's behaviour.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_manager.hpp"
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
#include <memory>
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
    // `extra`: further SIPp options (e.g. {"-d", "1500"} for <pause/>).
    Sipp(const std::string& scenario_file, uint16_t port, const Keys& keys, const std::string& remote = {},
         const std::vector<std::string>& extra = {}) {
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
        args.insert(args.end(), extra.begin(), extra.end());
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
    dgtest::TransferLog log;  // an EventLog that also records transfer_state (CORE-030)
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

// ---- CORE-032: audio focus, automatic hold, call waiting ---------------------------

namespace {

using Link = dringg::CallManager::DeviceLink;

// Conference-bridge links of a live call right now (nullopt: unknown call or
// no conference port).
std::optional<Link> device_link(dg_engine* h, dg_call_id id) {
    Link link;
    bool found = false;
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        found = h->impl.calls()->device_link(id, link);
        return DG_OK;
    }) == DG_OK);
    if (!found) return std::nullopt;
    return link;
}

dg_call_id focused_call(dg_engine* h) {
    dg_call_id id = DG_INVALID_ID;
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        id = h->impl.calls()->focused();
        return DG_OK;
    }) == DG_OK);
    return id;
}

// Polls until the call's links to the sound device are as expected (the
// bridge applies them on its next clock tick). A call without a conference
// port counts as linked to nothing.
bool wait_link(dg_engine* h, dg_call_id id, bool speaker, bool mic, std::chrono::milliseconds timeout = 3000ms) {
    const auto deadline = std::chrono::steady_clock::now() + timeout;
    for (;;) {
        const std::optional<Link> l = device_link(h, id);
        const bool spk = l && l->to_speaker;
        const bool mc = l && l->from_mic;
        if (spk == speaker && mc == mic) return true;
        if (std::chrono::steady_clock::now() >= deadline) {
            MESSAGE("call " << id << ": speaker " << spk << " mic " << mc << ", expected " << speaker << "/" << mic);
            return false;
        }
        std::this_thread::sleep_for(20ms);
    }
}

bool linked(dg_engine* h, dg_call_id id) { return wait_link(h, id, true, true); }
bool unlinked(dg_engine* h, dg_call_id id) { return wait_link(h, id, false, false); }

// The media state the call reported last.
dg_media_state last_media(dgtest::EventLog& log, dg_call_id id) {
    dg_media_state st = DG_MEDIA_NONE;
    for (const auto& ev : log.for_call(id)) {
        if (ev.type == DG_EVENT_CALL_MEDIA) st = ev.media_state;
    }
    return st;
}

bool media_seen_since(dgtest::EventLog& log, dg_call_id id, dg_media_state st, size_t from) {
    return log.wait_media(id, st, from, nullptr, 10ms);
}

// Next INCOMING call (any id) at event index >= `from`.
dg_call_id wait_incoming(dgtest::EventLog& log, size_t from) {
    dgtest::AnyEvent ev;
    REQUIRE(log.wait_for(
        [](const dgtest::AnyEvent& e) { return e.type == DG_EVENT_CALL_STATE && e.call_state == DG_CALL_INCOMING; },
        &ev, from));
    return ev.call_id;
}

// dg_call_set_hold, retried while PJSUA still finishes a previous re-INVITE.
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

std::string engine_target(const SippEngine& e) { return "sip:tester@127.0.0.1:" + std::to_string(e.port); }
std::string engine_addr(const SippEngine& e) { return "127.0.0.1:" + std::to_string(e.port); }

} // namespace

TEST_CASE("sipp focus: second call active -> first auto-held; resume swaps; ending the focused call resumes nothing") {
    if (!sipp_available()) return;
    const uint16_t pa = free_udp_port();
    const uint16_t pb = free_udp_port();
    Sipp uas_a(scenario("uas_focus.xml"), pa, {});
    Sipp uas_b(scenario("uas_focus.xml"), pb, {});
    SippEngine e;
    const dg_account_id acc = e.account(pa);

    const dg_call_id a = e.call_uas(acc, pa);
    REQUIRE(e.log.wait_call_state(a, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(a, DG_MEDIA_ACTIVE));
    CHECK(focused_call(e.h) == a);
    CHECK(linked(e.h, a));

    // B answered: A gets a hold re-INVITE (sendonly) and reports LOCAL_HOLD.
    size_t mark = e.log.size();
    const dg_call_id b = e.call_uas(acc, pb);
    REQUIRE(e.log.wait_call_state(b, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(b, DG_MEDIA_ACTIVE));
    CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(focused_call(e.h) == b);
    CHECK(linked(e.h, b));
    CHECK(unlinked(e.h, a));
    CHECK(e.count_ended(a) == 0);

    // Mute is per call and survives focus changes; DTMF follows the id.
    CHECK(dg_call_set_mute(e.h, b, 1) == DG_OK);
    CHECK(wait_link(e.h, b, true, false));
    CHECK(dg_call_send_dtmf(e.h, a, "1") == DG_ERR_INVALID_STATE);  // held: media not active
    CHECK(dg_call_send_dtmf(e.h, b, "1") == DG_OK);

    // Resume A: B is held, A takes the device.
    mark = e.log.size();
    REQUIRE(set_hold_retry(e.h, a, 0) == DG_OK);
    CHECK(e.log.wait_media(a, DG_MEDIA_ACTIVE, mark));
    CHECK(e.log.wait_media(b, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(focused_call(e.h) == a);
    CHECK(linked(e.h, a));
    CHECK(unlinked(e.h, b));

    // Back to B: still muted (mic not linked), A held again.
    mark = e.log.size();
    REQUIRE(set_hold_retry(e.h, b, 0) == DG_OK);
    CHECK(e.log.wait_media(b, DG_MEDIA_ACTIVE, mark));
    CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(wait_link(e.h, b, true, false));
    CHECK(dg_call_set_mute(e.h, b, 0) == DG_OK);
    CHECK(linked(e.h, b));

    // Ending the focused call resumes nothing ...
    mark = e.log.size();
    hang_up(e, b);
    std::this_thread::sleep_for(1000ms);
    CHECK_FALSE(media_seen_since(e.log, a, DG_MEDIA_ACTIVE, mark));
    CHECK(last_media(e.log, a) == DG_MEDIA_LOCAL_HOLD);
    CHECK(focused_call(e.h) == DG_INVALID_ID);
    CHECK(unlinked(e.h, a));
    // ... until the user resumes it.
    mark = e.log.size();
    REQUIRE(set_hold_retry(e.h, a, 0) == DG_OK);
    CHECK(e.log.wait_media(a, DG_MEDIA_ACTIVE, mark));
    CHECK(linked(e.h, a));

    hang_up(e, a);
    CHECK_SIPP_PASSED(uas_a);
    CHECK_SIPP_PASSED(uas_b);
    e.destroy();
    CHECK(e.count_ended(a) == 1);
    CHECK(e.count_ended(b) == 1);
}

TEST_CASE("sipp focus: rejected automatic hold (488/491) -> old call off the device, state truthful, set_hold works") {
    if (!sipp_available()) return;
    for (const std::string file : {"uas_hold_488.xml", "uas_hold_491.xml"}) {
        CAPTURE(file);
        const uint16_t pa = free_udp_port();
        const uint16_t pb = free_udp_port();
        Sipp uas_a(scenario(file.c_str()), pa, {});
        Sipp uas_b(scenario("uas_focus.xml"), pb, {});
        SippEngine e;
        const dg_account_id acc = e.account(pa);

        const dg_call_id a = e.call_uas(acc, pa);
        REQUIRE(e.log.wait_call_state(a, DG_CALL_ACTIVE));
        REQUIRE(e.log.wait_media(a, DG_MEDIA_ACTIVE));
        CHECK(linked(e.h, a));

        size_t mark = e.log.size();
        const dg_call_id b = e.call_uas(acc, pb);
        REQUIRE(e.log.wait_call_state(b, DG_CALL_ACTIVE));
        REQUIRE(e.log.wait_media(b, DG_MEDIA_ACTIVE));
        std::this_thread::sleep_for(1000ms);  // A's hold re-INVITE is rejected meanwhile
        // No audio leak: A is off the device although its hold failed ...
        CHECK(unlinked(e.h, a));
        CHECK(linked(e.h, b));
        CHECK(focused_call(e.h) == b);
        // ... and reports what is negotiated: still ACTIVE, not LOCAL_HOLD.
        CHECK_FALSE(media_seen_since(e.log, a, DG_MEDIA_LOCAL_HOLD, mark));
        CHECK(last_media(e.log, a) == DG_MEDIA_ACTIVE);
        CHECK(e.count_ended(a) == 0);

        // Resume A: no re-INVITE for A (not on hold); B is held, A linked.
        mark = e.log.size();
        REQUIRE(set_hold_retry(e.h, a, 0) == DG_OK);
        CHECK(e.log.wait_media(b, DG_MEDIA_LOCAL_HOLD, mark));
        CHECK(focused_call(e.h) == a);
        CHECK(linked(e.h, a));
        CHECK(unlinked(e.h, b));

        // Hold A explicitly: the second hold re-INVITE goes out and is accepted.
        mark = e.log.size();
        REQUIRE(set_hold_retry(e.h, a, 1) == DG_OK);
        CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
        CHECK(unlinked(e.h, a));

        hang_up(e, a);
        hang_up(e, b);
        CHECK_SIPP_PASSED(uas_a);  // rejected the first re-INVITE, accepted the second, BYE
        CHECK_SIPP_PASSED(uas_b);
        e.destroy();
    }
}

TEST_CASE("sipp focus: call waiting -> incoming presented, active call undisturbed until the answer") {
    if (!sipp_available()) return;
    const uint16_t pa = free_udp_port();
    Sipp uas_a(scenario("uas_focus.xml"), pa, {});
    SippEngine e;
    const dg_account_id acc = e.account(pa);
    const dg_call_id a = e.call_uas(acc, pa);
    REQUIRE(e.log.wait_call_state(a, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(a, DG_MEDIA_ACTIVE));

    size_t mark = e.log.size();
    Sipp uac(scenario("uac_call.xml"), free_udp_port(), {{"target", engine_target(e)}}, engine_addr(e));
    const dg_call_id c = wait_incoming(e.log, mark);
    CHECK(c != a);
    // Ringing only: no focus change, A still linked and not held.
    std::this_thread::sleep_for(800ms);
    CHECK(focused_call(e.h) == a);
    CHECK(linked(e.h, a));
    CHECK_FALSE(media_seen_since(e.log, a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(unlinked(e.h, c));

    // Answering the waiting call holds the active one.
    mark = e.log.size();
    REQUIRE(dg_call_answer(e.h, c) == DG_OK);
    REQUIRE(e.log.wait_call_state(c, DG_CALL_ACTIVE));
    CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(focused_call(e.h) == c);
    CHECK(linked(e.h, c));
    CHECK(unlinked(e.h, a));

    hang_up(e, c);
    CHECK(last_media(e.log, a) == DG_MEDIA_LOCAL_HOLD);  // not resumed
    hang_up(e, a);
    CHECK_SIPP_PASSED(uac);
    CHECK_SIPP_PASSED(uas_a);
    e.destroy();
}

TEST_CASE("sipp focus: an answered call that loses the focus before its ACK is held once confirmed") {
    if (!sipp_available()) return;
    SippEngine e;
    e.account(free_udp_port());

    size_t mark = e.log.size();
    Sipp uac_c(scenario("uac_call.xml"), free_udp_port(), {{"target", engine_target(e)}}, engine_addr(e),
               {"-d", "1500"});  // ACK 1.5 s after the 200
    const dg_call_id c = wait_incoming(e.log, mark);
    mark = e.log.size();
    Sipp uac_d(scenario("uac_call.xml"), free_udp_port(), {{"target", engine_target(e)}}, engine_addr(e));
    const dg_call_id d = wait_incoming(e.log, mark);
    REQUIRE(c != d);

    mark = e.log.size();
    REQUIRE(dg_call_answer(e.h, c) == DG_OK);
    REQUIRE(dg_call_answer(e.h, d) == DG_OK);  // before C's ACK
    REQUIRE(e.log.wait_call_state(d, DG_CALL_ACTIVE));
    CHECK(focused_call(e.h) == d);
    REQUIRE(e.log.wait_call_state(c, DG_CALL_ACTIVE));
    CHECK(e.log.wait_media(c, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK_FALSE(media_seen_since(e.log, d, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(linked(e.h, d));
    CHECK(unlinked(e.h, c));

    hang_up(e, c);
    hang_up(e, d);
    CHECK_SIPP_PASSED(uac_c);
    CHECK_SIPP_PASSED(uac_d);
    e.destroy();
}

TEST_CASE("sipp focus: early media of a new outgoing call takes the focus; its answer takes it back") {
    if (!sipp_available()) return;
    const uint16_t pa = free_udp_port();
    const uint16_t pb = free_udp_port();
    Sipp uas_a(scenario("uas_focus.xml"), pa, {});
    Sipp uas_b(scenario("uas_early_media.xml"), pb, {});  // 183 + SDP, 200 after 3 s
    SippEngine e;
    const dg_account_id acc = e.account(pa);
    const dg_call_id a = e.call_uas(acc, pa);
    REQUIRE(e.log.wait_call_state(a, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(a, DG_MEDIA_ACTIVE));

    // Early media of B takes the focus (dialling alone would not).
    size_t mark = e.log.size();
    const dg_call_id b = e.call_uas(acc, pb);
    REQUIRE(e.log.wait_call_state(b, DG_CALL_RINGING));
    REQUIRE(e.log.wait_media(b, DG_MEDIA_ACTIVE, mark));
    CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(focused_call(e.h) == b);
    CHECK(linked(e.h, b));
    CHECK(unlinked(e.h, a));
    CHECK_FALSE(e.log.wait_call_state(b, DG_CALL_ACTIVE, nullptr, 10ms));

    // Back to A while B still rings: B (early, cannot be held) leaves the device.
    mark = e.log.size();
    REQUIRE(set_hold_retry(e.h, a, 0) == DG_OK);
    CHECK(e.log.wait_media(a, DG_MEDIA_ACTIVE, mark));
    CHECK(focused_call(e.h) == a);
    CHECK(linked(e.h, a));
    CHECK(unlinked(e.h, b));

    // B answered: an outgoing call being answered takes the focus again.
    mark = e.log.size();
    REQUIRE(e.log.wait_call_state(b, DG_CALL_ACTIVE));
    CHECK(e.log.wait_media(a, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(focused_call(e.h) == b);
    CHECK(linked(e.h, b));
    CHECK(unlinked(e.h, a));

    hang_up(e, a);
    hang_up(e, b);
    CHECK_SIPP_PASSED(uas_a);
    CHECK_SIPP_PASSED(uas_b);
    e.destroy();
}

TEST_CASE("sipp focus: call limit -> 5th dg_call_make is DG_ERR_LIMIT, 5th incoming gets 486") {
    if (!sipp_available()) return;
    std::vector<std::unique_ptr<Sipp>> peers;
    std::vector<uint16_t> ports;
    for (int i = 0; i < 4; ++i) {
        ports.push_back(free_udp_port());
        peers.push_back(std::make_unique<Sipp>(scenario("uas_focus.xml"), ports.back(), Keys{}));
    }
    SippEngine e;
    const dg_account_id acc = e.account(ports[0]);
    std::vector<dg_call_id> ids;
    for (uint16_t p : ports) {
        ids.push_back(e.call_uas(acc, p));
        REQUIRE(e.log.wait_call_state(ids.back(), DG_CALL_ACTIVE));
    }
    CHECK(focused_call(e.h) == ids.back());
    for (size_t i = 0; i + 1 < ids.size(); ++i) CHECK(e.log.wait_media(ids[i], DG_MEDIA_LOCAL_HOLD));

    dg_call_id extra = 9;
    const std::string fifth = "sip:uas@127.0.0.1:" + std::to_string(free_udp_port());
    CHECK(dg_call_make(e.h, acc, fifth.c_str(), &extra) == DG_ERR_LIMIT);
    CHECK(extra == DG_INVALID_ID);

    const size_t mark = e.log.size();
    Sipp busy(scenario("uac_busy.xml"), free_udp_port(), {{"target", engine_target(e)}}, engine_addr(e));
    CHECK_SIPP_PASSED(busy);  // 486 Busy Here
    CHECK_FALSE(e.log.wait_for(
        [](const dgtest::AnyEvent& ev) { return ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_INCOMING; },
        nullptr, mark, 10ms));
    CHECK(focused_call(e.h) == ids.back());  // the focused call was not disturbed
    CHECK(linked(e.h, ids.back()));

    for (dg_call_id id : ids) hang_up(e, id);
    for (auto& p : peers) CHECK_SIPP_PASSED(*p);
    e.destroy();
}

// ---- CORE-030: blind transfer, transferor role -------------------------------------
//
// Every scenario answers our call and expects the REFER's Refer-To to be
// <sip:target@127.0.0.1:port> (the bare destination "target" completed with
// the account domain). A REFER or any other request a scenario does not list
// fails SIPp, so "SIPp passed" also proves nothing else was sent.

namespace {

void set_transfer_timing(dg_engine* h, std::chrono::milliseconds timeout, std::chrono::milliseconds grace) {
    REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
        h->impl.calls()->set_transfer_timing({timeout, grace});
        return DG_OK;
    }) == DG_OK);
}

// Index (in the event log) of the call's ENDED event, or SIZE_MAX.
size_t ended_index(dgtest::TransferLog& log, dg_call_id id) {
    const auto all = log.snapshot();
    for (size_t i = 0; i < all.size(); ++i) {
        if (all[i].type == DG_EVENT_CALL_STATE && all[i].call_id == id && all[i].call_state == DG_CALL_ENDED) return i;
    }
    return SIZE_MAX;
}

std::vector<int32_t> transfer_codes(dgtest::TransferLog& log, dg_call_id id) {
    std::vector<int32_t> out;
    for (const auto& t : log.transfers_of(id)) out.push_back(t.sip_status);
    return out;
}

using States = std::vector<int32_t>;

// The call survived a failed transfer: still not ENDED, DTMF and hold work.
void check_call_usable(SippEngine& e, dg_call_id id) {
    CHECK(e.count_ended(id) == 0);
    CHECK(dg_call_send_dtmf(e.h, id, "1") == DG_OK);
    const size_t mark = e.log.size();
    CHECK(set_hold_retry(e.h, id, 1) == DG_OK);
    CHECK(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark));
}

} // namespace

TEST_CASE("sipp transfer: success, then the peer hangs up -> REQUESTED, ACCEPTED, PROGRESS, SUCCEEDED, ENDED once") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_bye.xml"), peer, {});
    SippEngine e;
    // Long grace: the peer's BYE (200 ms after the final NOTIFY) must win.
    set_transfer_timing(e.h, std::chrono::seconds(30), std::chrono::seconds(5));
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    CHECK(dg_call_transfer(e.h, id, "target") == DG_ERR_INVALID_STATE);  // one at a time
    dgtest::TransferEvent ok;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_SUCCEEDED, &ok));
    CHECK(ok.sip_status == 200);
    CHECK(ok.reason == "OK");
    CHECK(ok.account_id == acc);
    CHECK(dg_call_transfer(e.h, id, "target") == DG_ERR_INVALID_STATE);  // transferred already
    dgtest::AnyEvent ended;
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED, &ended, 3000ms));  // well before our 5 s grace
    CHECK_SIPP_PASSED(uas);  // our 200 to its BYE; no BYE of ours crossed it
    e.destroy();

    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_SUCCEEDED});
    CHECK(transfer_codes(e.log, id) == std::vector<int32_t>{0, 202, 100, 200});
    CHECK(ended_index(e.log, id) > e.log.transfers_of(id).back().index);
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

TEST_CASE("sipp transfer: success, the peer stays -> the core hangs up after the grace; stray NOTIFY gets 481") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_stay.xml"), peer, {});
    SippEngine e;
    set_transfer_timing(e.h, std::chrono::seconds(30), 600ms);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_SUCCEEDED));
    const auto succeeded_at = std::chrono::steady_clock::now();
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK(std::chrono::steady_clock::now() - succeeded_at >= 400ms);  // waited for the peer first
    CHECK_SIPP_PASSED(uas);  // NOTIFY after the end of the subscription: 481; then our BYE
    e.destroy();

    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_SUCCEEDED});
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

TEST_CASE("sipp transfer: a held call can be transferred (no automatic resume, no extra re-INVITE)") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_stay.xml"), peer, {});
    SippEngine e;
    set_transfer_timing(e.h, std::chrono::seconds(30), 300ms);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));
    REQUIRE(set_hold_retry(e.h, id, 1) == DG_OK);
    REQUIRE(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD));

    const size_t mark = e.log.size();
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_SUCCEEDED));
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_FALSE(media_seen_since(e.log, id, DG_MEDIA_ACTIVE, mark));
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_SUCCEEDED});
    CHECK(e.count_ended(id) == 1);
}

TEST_CASE("sipp transfer: the peer hangs up before a final NOTIFY -> FAILED right before ENDED, nothing after") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_bye_early.xml"), peer, {});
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
    const auto t = e.log.transfers_of(id);
    REQUIRE(!t.empty());
    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_FAILED});
    CHECK(t.back().sip_status == 0);
    CHECK(t.back().reason == "call ended before the transfer completed");
    // FAILED immediately precedes ENDED; ENDED is the call's last event.
    CHECK(ended_index(e.log, id) == t.back().index + 1);
    const auto evs = e.log.for_call(id);
    CHECK(evs.back().type == DG_EVENT_CALL_STATE);
    CHECK(evs.back().call_state == DG_CALL_ENDED);
    CHECK(e.count_ended(id) == 1);
}

TEST_CASE("sipp transfer: REFER declined (603) -> FAILED, the call stays active and usable") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_603.xml"), peer, {});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed));
    CHECK(failed.sip_status == 603);
    CHECK(focused_call(e.h) == id);  // nothing changed
    CHECK(linked(e.h, id));
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_FAILED});
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

TEST_CASE("sipp transfer: NOTIFY 486 -> FAILED with 486, the call stays active and usable") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_486.xml"), peer, {});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed));
    CHECK(failed.sip_status == 486);
    CHECK(failed.reason == "Busy Here");
    std::this_thread::sleep_for(300ms);  // nothing else follows (no auto hangup)
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(e.log.transfer_states(id) ==
          States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS, DG_TRANSFER_FAILED});
    CHECK(transfer_codes(e.log, id) == std::vector<int32_t>{0, 202, 100, 486});
    CHECK(e.count_ended(id) == 1);
}

TEST_CASE("sipp transfer: no NOTIFY at all -> FAILED after the (shortened) timeout; retry allowed; call usable") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_silent.xml"), peer, {});
    SippEngine e;
    set_transfer_timing(e.h, 1500ms, 300ms);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    const auto start = std::chrono::steady_clock::now();
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_ACCEPTED));
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed, 0, 5000ms));
    const auto waited = std::chrono::steady_clock::now() - start;
    CHECK(waited >= 1400ms);
    CHECK(waited < 4000ms);
    CHECK(failed.sip_status == 0);
    CHECK(failed.reason.find("no final transfer status") != std::string::npos);
    // Allowed again after FAILED: a new REFER (the scenario declines it).
    const size_t mark = e.log.size();
    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent declined;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &declined, mark));
    CHECK(declined.sip_status == 603);
    check_call_usable(e, id);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);  // no refresh of the dropped subscription; 2nd REFER, re-INVITE, BYE
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_FAILED,
                                              DG_TRANSFER_REQUESTED, DG_TRANSFER_FAILED});
    CHECK(e.count_ended(id) == 1);
}

TEST_CASE("sipp transfer: malformed NOTIFY bodies are answered 200 and ignored; a valid final one completes it") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_malformed.xml"), peer, {});
    SippEngine e;
    // Short grace: a SUCCEEDED from an ignored NOTIFY (e.g. "SIP/2.0 200 OK"
    // as text/plain) would make our BYE overtake the remaining NOTIFYs.
    set_transfer_timing(e.h, std::chrono::seconds(30), 150ms);
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_SUCCEEDED));
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);  // every malformed NOTIFY got 200
    e.destroy();
    // Ignored, not FAILED: no PROGRESS/FAILED from the bad bodies.
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_SUCCEEDED});
    CHECK(e.count_ended(id) == 1);
}

TEST_CASE("sipp transfer: a NOTIFY for a refer subscription we never created is rejected, no event") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_stray_notify.xml"), peer, {});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    std::this_thread::sleep_for(1000ms);  // the NOTIFY comes 300 ms after the ACK
    CHECK(e.count_ended(id) == 0);
    CHECK(e.log.transfers_of(id).empty());
    hang_up(e, id);
    // Rejected with 500 (no subscription usage in this dialog, PJSIP's dialog
    // layer); after a subscription existed PJSIP answers 481 (uas_xfer_stay.xml).
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(e.log.transfers.empty());
    e.check_single_call(id);
}

TEST_CASE("sipp transfer: hostile destinations on an active call are refused, no REFER is sent") {
    if (!sipp_available()) return;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_focus.xml"), peer, {});  // any REFER would be an unexpected message
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));

    const std::vector<std::string> hostile = {
        "",
        " ",
        "100 ",
        "a b",
        "100\r\nVia: SIP/2.0/UDP evil",
        "100\nX: y",
        "<sip:bob@127.0.0.1:1>",
        "sip:bob@127.0.0.1:1>",
        "\"bob\"",
        "tel:+15551234567",
        "bob@example.com",
        "%41",
        "sip:",
        "sip:bob@",
        std::string(256, '1'),
        "sip:bob@127.0.0.1:1?Replaces=abc%3Bto-tag%3D1%3Bfrom-tag%3D2",
        "sip:bob@127.0.0.1:1?Route=%3Csip:a%3E",
        "sips:bob@127.0.0.1:1;transport=tls?Route=%3Csip:a%3E",
        "sip:bob@127.0.0.1:1?",
        "sip:bob?Route=x@127.0.0.1:1",
        "100;maddr=127.0.0.1",
        "100?Route=%3Csip:a%3E",
        "x/y",
    };
    for (const auto& d : hostile) {
        CAPTURE(d);
        CHECK(dg_call_transfer(e.h, id, d.c_str()) == DG_ERR_INVALID_ARG);
    }
    CHECK(dg_call_transfer(e.h, id, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_call_transfer(e.h, id + 100, "target") == DG_ERR_NOT_FOUND);
    std::this_thread::sleep_for(300ms);
    CHECK(e.log.transfers_of(id).empty());
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);
    e.destroy();
}

TEST_CASE("sipp transfer: the incoming-REFER defence still holds while no transfer of ours runs (R1 regression)") {
    // The R1/R2 tests above use the same SippEngine (now with a transfer-aware
    // log) unchanged; this one additionally checks that the peer's REFER does
    // not surface as a transfer event of ours.
    if (!sipp_available()) return;
    UdpTrap victim;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_refer.xml"), peer, {{"victim_port", std::to_string(victim.port())}});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    CHECK_FALSE(victim.receive(1500ms).has_value());
    CHECK(e.log.transfers_of(id).empty());
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    e.check_single_call(id);
}

TEST_CASE("sipp transfer: the peer's own REFER during our transfer is still declined, nothing is dialled") {
    // The peer's REFER carries "Event: refer", so PJSIP's subscription layer
    // matches it against OUR refer subscription and ends that subscription when
    // the 603 goes out: our transfer reports FAILED (a peer can always fail our
    // transfer, e.g. with NOTIFY 4xx) and the call stays up. The invariant is
    // the 603 and that nothing is dialled.
    if (!sipp_available()) return;
    UdpTrap victim;
    const uint16_t peer = free_udp_port();
    Sipp uas(scenario("uas_xfer_refer_back.xml"), peer, {{"victim_port", std::to_string(victim.port())}});
    SippEngine e;
    const dg_account_id acc = e.account(peer);
    const dg_call_id id = e.call_uas(acc, peer);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));

    REQUIRE(dg_call_transfer(e.h, id, "target") == DG_OK);
    dgtest::TransferEvent failed;
    REQUIRE(e.log.wait_transfer(id, DG_TRANSFER_FAILED, &failed));
    CHECK(failed.sip_status == 0);
    const auto leaked = victim.receive(1500ms);
    CHECK_FALSE(leaked.has_value());
    if (leaked) MESSAGE("request sent to the Refer-To target:\n" << *leaked);
    CHECK(e.count_ended(id) == 0);
    CHECK(dg_call_send_dtmf(e.h, id, "1") == DG_OK);
    hang_up(e, id);
    CHECK_SIPP_PASSED(uas);  // 603 to its REFER, 481 to the NOTIFY of the ended subscription, our BYE
    e.destroy();
    CHECK(e.log.transfer_states(id) == States{DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_FAILED});
    CHECK(e.count_ended(id) == 1);
    e.check_single_call(id);
}

#endif // !_WIN32
