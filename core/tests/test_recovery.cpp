// CORE-036 / CORE-011: registration retry policy, transport loss and
// network-change recovery against local SIPp registrars and UASs on
// 127.0.0.1 (core/tests/sipp/registrar_*.xml, uas_*reinvite.xml).
//
// Timings are shortened through the internal test hooks
// (retry::set_params_for_testing, Engine::set_recovery_timings_for_testing)
// and, where a REGISTER must time out, PJSIP's transaction timers. Every
// SIPp test skips (doctest MESSAGE) when `sipp` is not on PATH.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "engine.hpp"
#include "retry_policy.hpp"
#include "system_resolver.hpp"

#include <pjsua2.hpp>

#include <atomic>
#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <functional>
#include <mutex>
#include <optional>
#include <sstream>
#include <string>
#include <thread>
#include <vector>


namespace {

using namespace std::chrono_literals;
using Clock = std::chrono::steady_clock;
using Keys = std::vector<std::pair<std::string, std::string>>;

using dgtest::sipp_available;

std::string scenario(const char* name) { return std::string(DRINGG_SIPP_SCENARIO_DIR) + "/" + name; }

// A port that was free a moment ago.
uint16_t free_port(int type) {
    uint16_t port = 0;
    const dgtest::socket_t s = dgtest::bind_loopback(type, port);
    REQUIRE(s != dgtest::kInvalidSocket);
    dgtest::close_socket(s);
    return port;
}

// One SIPp server process (UAS / registrar). Restartable on the same port.
class Sipp {
public:
    struct Options {
        std::string scenario_file;
        uint16_t port = 0;
        bool tcp = false;
        Keys keys;
        std::vector<std::string> extra;
    };

    Sipp(std::string scenario_file, uint16_t port, bool tcp = false, Keys keys = {},
         std::vector<std::string> extra = {})
        : o_{std::move(scenario_file), port, tcp, std::move(keys), std::move(extra)} {
        dir_ = dgtest::make_temp_dir("dringg-rec-");
        REQUIRE(!dir_.empty());
        start();
    }
    ~Sipp() {
        stop();
        std::error_code ec;
        std::filesystem::remove_all(dgtest::path_from_utf8(dir_), ec);
    }
    Sipp(const Sipp&) = delete;
    Sipp& operator=(const Sipp&) = delete;

    void start() {
        REQUIRE(!process_.running());
        ++run_;
        const std::string err = dir_ + "/errors" + std::to_string(run_) + ".log";
        const std::string msg = dir_ + "/messages" + std::to_string(run_) + ".log";
        message_files_.push_back(msg);
        error_files_.push_back(err);
        // A UAS scenario runs one call (SIPp exits with its verdict); a registrar serves many.
        const std::string calls = o_.scenario_file.find("/uas_") != std::string::npos ? "1" : "1000";
        std::vector<std::string> args = {"sipp", "-sf", o_.scenario_file, "-i", "127.0.0.1",
                                         "-p", std::to_string(o_.port), "-t", o_.tcp ? "t1" : "u1",
                                         "-m", calls, "-deadcall_wait", "0", "-nostdin", "-timeout", "60", "-trace_err",
                                         "-error_file", err, "-trace_msg", "-message_file", msg};
        for (const auto& [k, v] : o_.keys) {
            args.push_back("-key");
            args.push_back(k);
            args.push_back(v);
        }
        args.insert(args.end(), o_.extra.begin(), o_.extra.end());
        REQUIRE(process_.start(std::move(args)));
        std::this_thread::sleep_for(300ms);  // bind before the core sends
    }

    // SIGKILL / TerminateProcess: no more answers; a TCP connection is closed by the kernel.
    void stop() { process_.kill(); }

    // Exit status of a scenario run with -m 1 (0: passed), -1 on timeout.
    int wait(std::chrono::seconds timeout = 15s) { return process_.wait(timeout); }

    // Requests of `method` SIPp received so far (all runs).
    int received(const std::string& method) const {
        int n = 0;
        for (const auto& f : message_files_) {
            std::ifstream in(dgtest::path_from_utf8(f));
            std::string line;
            while (std::getline(in, line)) {
                if (line.rfind(method + " sip:", 0) == 0) ++n;
            }
        }
        return n;
    }

    std::string report() const {
        std::string out;
        for (size_t i = 0; i < message_files_.size(); ++i) {
            out += "--- sipp run " + std::to_string(i + 1) + " errors ---\n" + slurp(error_files_[i]);
            out += "--- sipp run " + std::to_string(i + 1) + " messages ---\n" + slurp(message_files_[i]);
        }
        return out;
    }

private:
    static std::string slurp(const std::string& path) {
        std::ifstream in(path);
        std::stringstream ss;
        ss << in.rdbuf();
        return ss.str();
    }

    Options o_;
    dgtest::ChildProcess process_;
    int run_ = 0;
    std::string dir_;
    std::vector<std::string> message_files_;
    std::vector<std::string> error_files_;
};

// ---- test hooks (RAII, restored for the next test in the same process) ----

struct RetryParams {
    explicit RetryParams(dringg::retry::Params p) { dringg::retry::set_params_for_testing(p); }
    ~RetryParams() { dringg::retry::set_params_for_testing(std::nullopt); }
};

struct RecoveryTimings {
    explicit RecoveryTimings(std::chrono::milliseconds media_timeout) {
        auto t = dringg::Engine::default_recovery_timings();
        t.media_timeout = media_timeout;
        dringg::Engine::set_recovery_timings_for_testing(t);
    }
    ~RecoveryTimings() { dringg::Engine::set_recovery_timings_for_testing(std::nullopt); }
};

// PJSIP transaction timers (read when the engine starts): a REGISTER without
// answer times out after `timeout` instead of 32 s.
struct TsxTimers {
    unsigned t1, td;
    TsxTimers(unsigned new_t1, unsigned new_td) : t1(pjsip_cfg()->tsx.t1), td(pjsip_cfg()->tsx.td) {
        pjsip_cfg()->tsx.t1 = new_t1;
        pjsip_cfg()->tsx.td = new_td;
    }
    ~TsxTimers() {
        pjsip_cfg()->tsx.t1 = t1;
        pjsip_cfg()->tsx.td = td;
    }
};

// Every event with its arrival time.
struct Recorder {
    dgtest::EventLog log;
    std::mutex mutex;
    std::vector<Clock::time_point> times;

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<Recorder*>(user_data);
        {
            std::lock_guard<std::mutex> lock(self->mutex);
            self->times.push_back(Clock::now());
        }
        dgtest::EventLog::callback(ev, &self->log);
    }

    struct Reg {
        dg_reg_state state;
        int32_t sip_status;
        std::string reason;
        Clock::time_point at;
    };
    std::vector<Reg> reg(dg_account_id id) {
        const auto evs = log.snapshot();
        std::lock_guard<std::mutex> lock(mutex);
        std::vector<Reg> out;
        for (size_t i = 0; i < evs.size() && i < times.size(); ++i) {
            if (evs[i].type == DG_EVENT_REG_STATE && evs[i].account_id == id) {
                out.push_back({evs[i].reg_state, evs[i].sip_status, evs[i].reason, times[i]});
            }
        }
        return out;
    }
    // Waits for a REG_STATE `state` of `id` at reg-event index >= from; returns its index or -1.
    int wait_reg(dg_account_id id, dg_reg_state state, size_t from, std::chrono::milliseconds timeout) {
        const auto deadline = Clock::now() + timeout;
        for (;;) {
            const auto evs = reg(id);
            for (size_t i = from; i < evs.size(); ++i) {
                if (evs[i].state == state) return static_cast<int>(i);
            }
            if (Clock::now() >= deadline) return -1;
            std::this_thread::sleep_for(20ms);
        }
    }
};

const char* state_name(dg_reg_state s) {
    switch (s) {
        case DG_REG_NONE: return "NONE";
        case DG_REG_IN_PROGRESS: return "IN_PROGRESS";
        case DG_REG_REGISTERED: return "REGISTERED";
        case DG_REG_FAILED: return "FAILED";
    }
    return "?";
}

std::string describe(const std::vector<Recorder::Reg>& evs) {
    std::string out;
    const Clock::time_point t0 = evs.empty() ? Clock::now() : evs.front().at;
    for (const auto& e : evs) {
        out += "  +" + std::to_string(std::chrono::duration_cast<std::chrono::milliseconds>(e.at - t0).count()) +
               "ms " + state_name(e.state) + " " + std::to_string(e.sip_status) + " " + e.reason + "\n";
    }
    return out;
}

// No two consecutive identical states.
void check_no_repeats(const std::vector<Recorder::Reg>& evs) {
    for (size_t i = 1; i < evs.size(); ++i) {
        CAPTURE(i);
        CHECK(evs[i].state != evs[i - 1].state);
    }
}

struct TestEngine {
    Recorder rec;
    dgtest::LogCapture logs;
    dg_engine* h = nullptr;

    TestEngine() {
        dg_engine_config c = dgtest::base_config(&Recorder::callback, &rec);
        c.on_log = &dgtest::LogCapture::callback;
        c.log_user_data = &logs;
        c.log_level = DG_LOG_DEBUG;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    ~TestEngine() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    dg_account_id account(uint16_t registrar_port, dg_transport t, bool reg, const char* password = nullptr) {
        const std::string domain = "127.0.0.1:" + std::to_string(registrar_port);
        dg_account_config a = dgtest::account_config("tester", domain.c_str());
        a.transport = t;
        a.password = password;
        a.register_on_add = reg ? 1 : 0;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }

    dg_call_id call(dg_account_id acc, uint16_t uas_port) {
        const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(uas_port);
        dg_call_id id = 0;
        REQUIRE(dg_call_make(h, acc, dest.c_str(), &id) == DG_OK);
        return id;
    }

    uint64_t rx(dg_call_id id) {
        dg_call_stats s{};
        s.struct_size = sizeof(s);
        if (dg_call_get_stats(h, id, &s) != DG_OK) return 0;
        return s.rx_packets;
    }

    bool wait_rx_above(dg_call_id id, uint64_t value, std::chrono::milliseconds timeout) {
        const auto deadline = Clock::now() + timeout;
        while (Clock::now() < deadline) {
            if (rx(id) > value) return true;
            std::this_thread::sleep_for(50ms);
        }
        return false;
    }

    int count_log(const std::string& needle) {
        int n = 0;
        for (const auto& l : logs.snapshot()) n += l.find(needle) != std::string::npos ? 1 : 0;
        return n;
    }

    unsigned recoveries() {
        unsigned n = 0;
        REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
            n = h->impl.network_recoveries();
            return DG_OK;
        }) == DG_OK);
        return n;
    }

    bool ended(dg_call_id id) {
        for (const auto& e : rec.log.for_call(id)) {
            if (e.type == DG_EVENT_CALL_STATE && e.call_state == DG_CALL_ENDED) return true;
        }
        return false;
    }
};

// Fast policy for the tests: 300 ms, x2, cap 2 s, +/-20 %.
constexpr dringg::retry::Params kFast{300ms, 2, 2000ms, 0.2};

} // namespace

// ---- retry policy against a registrar -------------------------------------------

TEST_CASE("recovery: 503 three times then 200 -> retries spaced per policy, REGISTERED without user action") {
    if (!sipp_available()) return;
    RetryParams fast(kFast);
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_503x3.xml"), port);
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 10s) >= 0);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    MESSAGE(describe(evs));
    REQUIRE(evs.size() == 8);
    for (size_t k = 0; k < 3; ++k) {
        CAPTURE(k);
        CHECK(evs[2 * k].state == DG_REG_IN_PROGRESS);
        CHECK(evs[2 * k + 1].state == DG_REG_FAILED);
        CHECK(evs[2 * k + 1].sip_status == 503);
        // FAILED -> next IN_PROGRESS: the policy's k-th delay (300, 600, 1200 ms) +/-20 %,
        // plus a little scheduling/event latency.
        const auto gap = std::chrono::duration_cast<std::chrono::milliseconds>(evs[2 * k + 2].at - evs[2 * k + 1].at);
        const auto base = dringg::retry::base_delay(kFast, static_cast<unsigned>(k));
        CAPTURE(gap.count());
        CHECK(gap.count() >= base.count() * 8 / 10 - 30);
        CHECK(gap.count() <= base.count() * 12 / 10 + 250);
    }
    CHECK(evs[6].state == DG_REG_IN_PROGRESS);
    CHECK(evs[7].state == DG_REG_REGISTERED);
    CHECK(evs[7].sip_status == 200);
    check_no_repeats(evs);
    CHECK(registrar.received("REGISTER") == 4);
}

TEST_CASE("recovery: 403 -> FAILED and no automatic retry") {
    if (!sipp_available()) return;
    RetryParams fast(kFast);
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_403.xml"), port);
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_FAILED, 0, 5s) >= 0);
    std::this_thread::sleep_for(3s);  // ten times the first back-off step
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    REQUIRE(evs.size() == 2);
    CHECK(evs[0].state == DG_REG_IN_PROGRESS);
    CHECK(evs[1].state == DG_REG_FAILED);
    CHECK(evs[1].sip_status == 403);
    CHECK(registrar.received("REGISTER") == 1);
    // The user (or a network change) may try again: exactly one more attempt.
    CHECK(dg_account_set_registered(e.h, acc, 1) == DG_OK);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_FAILED, 2, 5s) >= 0);
    std::this_thread::sleep_for(1s);
    CHECK(registrar.received("REGISTER") == 2);
}

TEST_CASE("recovery: 401 loop with a wrong password is not hammered") {
    if (!sipp_available()) return;
    RetryParams fast(kFast);
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_401.xml"), port);
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true, "the-wrong-password");
    const int failed = e.rec.wait_reg(acc, DG_REG_FAILED, 0, 5s);
    if (failed < 0) MESSAGE(registrar.report() << describe(e.rec.reg(acc)));
    REQUIRE(failed >= 0);
    std::this_thread::sleep_for(3s);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    REQUIRE(evs.size() == 2);
    CHECK(evs[1].state == DG_REG_FAILED);
    CHECK(evs[1].sip_status == 401);
    // One PJSIP attempt: the challenge-less REGISTER plus at most
    // PJSIP_MAX_STALE_COUNT (3) re-sent credentials; no retry after it.
    const int sent = registrar.received("REGISTER");
    CHECK(sent >= 2);
    CHECK(sent <= 1 + PJSIP_MAX_STALE_COUNT);
    std::this_thread::sleep_for(2s);
    CHECK(registrar.received("REGISTER") == sent);
}

TEST_CASE("recovery: registrar stops answering -> FAILED, retries - back -> REGISTERED without user action") {
    if (!sipp_available()) return;
    RetryParams fast(kFast);
    TsxTimers timers(100, 1500);  // an unanswered REGISTER fails after 1.5 s
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_ok.xml"), port, false, {{"expires", "7"}});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    registrar.stop();  // the refresh (expires 7 s - 5 s) goes unanswered
    const size_t n = e.rec.reg(acc).size();
    const int failed = e.rec.wait_reg(acc, DG_REG_FAILED, n, 8s);
    REQUIRE(failed >= 0);
    CHECK(e.rec.reg(acc)[static_cast<size_t>(failed)].sip_status == 408);
    // The policy retries on its own (and fails again while nobody answers).
    REQUIRE(e.rec.wait_reg(acc, DG_REG_IN_PROGRESS, static_cast<size_t>(failed) + 1, 3s) >= 0);
    registrar.start();
    const int back = e.rec.wait_reg(acc, DG_REG_REGISTERED, n, 10s);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    REQUIRE(back >= 0);
    check_no_repeats(evs);
}

TEST_CASE("recovery: TCP registrar closes the connection -> leaves REGISTERED at once, recovers when it listens again") {
    if (!sipp_available()) return;
    RetryParams fast(kFast);
    const uint16_t port = free_port(SOCK_STREAM);
    Sipp registrar(scenario("registrar_ok.xml"), port, true, {{"expires", "300"}});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_TCP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    const size_t n = e.rec.reg(acc).size();
    const auto t0 = Clock::now();
    registrar.stop();  // kernel closes the connection
    const int failed = e.rec.wait_reg(acc, DG_REG_FAILED, n, 3s);
    REQUIRE(failed >= 0);
    const auto lost = e.rec.reg(acc)[static_cast<size_t>(failed)];
    CHECK(lost.at - t0 < 1s);  // promptly, not at the next refresh (300 s)
    CHECK(lost.sip_status == 0);
    CHECK(lost.reason == "connection to the registrar lost");
    std::this_thread::sleep_for(1s);  // a retry or two hit a closed port
    registrar.start();
    const int back = e.rec.wait_reg(acc, DG_REG_REGISTERED, n, 8s);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    REQUIRE(back >= 0);
    check_no_repeats(evs);
}

// ---- network change ----------------------------------------------------------------

namespace {
// UDP: PJSUA re-creates the UDP socket and re-registers. TCP: PJSUA closes
// the connection (shutdownTransport) and re-registers over a new one.
void reregisters_after_network_change(bool tcp) {
    const uint16_t port = free_port(tcp ? SOCK_STREAM : SOCK_DGRAM);
    Sipp registrar(scenario("registrar_ok.xml"), port, tcp, {{"expires", "300"}});
    TestEngine e;
    const dg_account_id acc = e.account(port, tcp ? DG_TRANSPORT_TCP : DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    const int before = registrar.received("REGISTER");
    const size_t n = e.rec.reg(acc).size();
    const auto t0 = Clock::now();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    const int progress = e.rec.wait_reg(acc, DG_REG_IN_PROGRESS, n, 3s);
    const int back = e.rec.wait_reg(acc, DG_REG_REGISTERED, n, 3s);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    REQUIRE(progress >= 0);
    REQUIRE(back > progress);
    CHECK(evs[static_cast<size_t>(progress)].reason == "re-registering after network change");
    CHECK(evs[static_cast<size_t>(back)].at - t0 < 2s);  // debounce 500 ms + one REGISTER round trip
    std::this_thread::sleep_for(500ms);
    CHECK(registrar.received("REGISTER") == before + 1);
    check_no_repeats(evs);
}
} // namespace

TEST_CASE("network change: registered UDP account sends a new REGISTER promptly and is REGISTERED again") {
    if (!sipp_available()) return;
    reregisters_after_network_change(false);
}

TEST_CASE("network change: registered TCP account reconnects, re-registers and is REGISTERED again") {
    if (!sipp_available()) return;
    reregisters_after_network_change(true);
}

TEST_CASE("network change: 10 rapid calls run exactly one recovery") {
    if (!sipp_available()) return;
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_ok.xml"), port, false, {{"expires", "300"}});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    const int before = registrar.received("REGISTER");
    const size_t n = e.rec.reg(acc).size();
    for (int i = 0; i < 10; ++i) CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, n, 3s) >= 0);
    std::this_thread::sleep_for(1500ms);  // anything else would have happened by now
    CHECK(e.recoveries() == 1);
    CHECK(registrar.received("REGISTER") == before + 1);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    CHECK(evs.size() == n + 2);  // IN_PROGRESS, REGISTERED once
}

TEST_CASE("network change: an account the user unregistered stays unregistered") {
    if (!sipp_available()) return;
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_ok.xml"), port, false, {{"expires", "300"}});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    CHECK(dg_account_set_registered(e.h, acc, 0) == DG_OK);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_NONE, 0, 5s) >= 0);
    const size_t n = e.rec.reg(acc).size();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    std::this_thread::sleep_for(2s);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    CHECK(evs.size() == n);  // no event: still NONE
}

namespace {

// Account (registered at a SIPp registrar when `registrar_port` != 0, else
// without registration) calling a SIPp UAS that echoes RTP and expects the
// recovery re-INVITE.
void active_call_survives(bool registered) {
    RecoveryTimings timings(3000ms);  // the media guard would end a call without RTP after 3 s
    const uint16_t reg_port = free_port(SOCK_DGRAM);
    const uint16_t uas_port = free_port(SOCK_DGRAM);
    const uint16_t media_port = free_port(SOCK_DGRAM);
    std::optional<Sipp> registrar;
    if (registered) registrar.emplace(scenario("registrar_ok.xml"), reg_port, false, Keys{{"expires", "300"}});
    Sipp uas(scenario("uas_reinvite.xml"), uas_port, false, {},
              {"-mi", "127.0.0.1", "-mp", std::to_string(media_port), "-rtp_echo"});
    TestEngine e;
    const dg_account_id acc = e.account(registered ? reg_port : uas_port, DG_TRANSPORT_UDP, registered);
    if (registered) REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    const dg_call_id call = e.call(acc, uas_port);
    const bool active = e.rec.log.wait_call_state(call, DG_CALL_ACTIVE);
    if (!active) MESSAGE(uas.report());
    REQUIRE(active);
    REQUIRE(e.wait_rx_above(call, 20, 5s));  // the echo flows
    const uint64_t rx_before = e.rx(call);
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    // Past the debounce, the re-INVITE and the 3 s media guard.
    std::this_thread::sleep_for(4500ms);
    CHECK_FALSE(e.ended(call));
    const uint64_t rx_mid = e.rx(call);
    MESSAGE("rx before change " << rx_before << ", 4.5 s after " << rx_mid);
    CHECK(e.wait_rx_above(call, rx_mid, 2s));  // RTP still arrives (over the re-created media transport)
    CHECK(e.count_log("re-INVITE sent for PJSUA call") == 1);
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ENDED));
    const int status = uas.wait();
    if (status != 0) MESSAGE(uas.report());
    CHECK(status == 0);  // the UAS saw the re-INVITE with Contact and a sendrecv offer
}

} // namespace

TEST_CASE("network change: active call (registered account) is re-INVITEd, stays ACTIVE, RTP flows") {
    if (!sipp_available()) return;
    active_call_survives(true);
}

TEST_CASE("network change: active call on an account without registration is re-INVITEd too") {
    if (!sipp_available()) return;
    active_call_survives(false);
}

TEST_CASE("network change: a held call keeps its hold and is not ended for its silence") {
    if (!sipp_available()) return;
    RecoveryTimings timings(1000ms);
    const uint16_t uas_port = free_port(SOCK_DGRAM);
    Sipp uas(scenario("uas_hold_reinvite.xml"), uas_port);
    TestEngine e;
    const dg_account_id acc = e.account(uas_port, DG_TRANSPORT_UDP, false);
    const dg_call_id call = e.call(acc, uas_port);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ACTIVE));
    CHECK(dg_call_set_hold(e.h, call, 1) == DG_OK);
    REQUIRE(e.rec.log.wait_media(call, DG_MEDIA_LOCAL_HOLD));
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    std::this_thread::sleep_for(3s);  // three media-guard timeouts
    CHECK_FALSE(e.ended(call));
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ENDED));
    const int status = uas.wait();
    if (status != 0) MESSAGE(uas.report());
    CHECK(status == 0);  // the recovery re-INVITE carried a=sendonly
}

TEST_CASE("network change: a call whose media does not come back ends with a clear reason") {
    if (!sipp_available()) return;
    RecoveryTimings timings(1500ms);
    const uint16_t uas_port = free_port(SOCK_DGRAM);
    Sipp uas(scenario("uas_answer.xml"), uas_port);
    TestEngine e;
    const dg_account_id acc = e.account(uas_port, DG_TRANSPORT_UDP, false);
    const dg_call_id call = e.call(acc, uas_port);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ACTIVE));
    REQUIRE(e.rec.log.wait_media(call, DG_MEDIA_ACTIVE));
    uas.stop();  // the peer is gone: the re-INVITE goes unanswered, no RTP
    const auto t0 = Clock::now();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    dgtest::AnyEvent end;
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ENDED, &end, 6s));
    CHECK(Clock::now() - t0 < 4s);  // debounce + settle + guard 1.5 s
    CHECK(end.sip_status == 408);
    CHECK(end.reason == "no media after network change");
}

// ---- REVIEW-002 S4: RTCP counts as liveness; S5: recovery re-INVITE retried ------------

namespace {

// The peer's media end, played by the test: receives the core's RTP on a
// loopback port and, in `rtcp_only` mode, answers with RTCP receiver reports
// (one report block about the core's stream) to the RTCP port of the address
// the newest RTP came from (RTP port + 1, PJMEDIA's default) every 200 ms. It
// never sends RTP: a peer using silence suppression.
class MediaPeer {
public:
    MediaPeer(uint16_t port, bool rtcp_only) : rtcp_only_(rtcp_only) {
        fd_ = dgtest::bind_loopback(SOCK_DGRAM, port);
        REQUIRE(fd_ != dgtest::kInvalidSocket);
        thread_ = std::thread([this] { run(); });
    }
    ~MediaPeer() {
        stop_ = true;
        thread_.join();
        dgtest::close_socket(fd_);
    }
    MediaPeer(const MediaPeer&) = delete;
    MediaPeer& operator=(const MediaPeer&) = delete;

    unsigned rtp_received() const { return rtp_.load(); }
    unsigned rtcp_sent() const { return rtcp_.load(); }
    unsigned sources() const { return sources_.load(); }  // distinct RTP source addresses seen

private:
    void run() {
        sockaddr_in src{};
        bool have_src = false;
        uint32_t ssrc = 0;
        uint16_t seq = 0;
        auto next_report = Clock::now();
        while (!stop_) {
            if (dgtest::wait_readable(fd_, 20)) {
                unsigned char buf[2048];
                sockaddr_in from{};
                dgtest::sock_len_t len = sizeof(from);
                const long n = dgtest::recv_from(fd_, buf, sizeof(buf), reinterpret_cast<sockaddr*>(&from), &len);
                if (n >= 12 && (buf[0] >> 6) == 2) {
                    ++rtp_;
                    if (!have_src || from.sin_port != src.sin_port) ++sources_;
                    src = from;
                    have_src = true;
                    seq = static_cast<uint16_t>((buf[2] << 8) | buf[3]);
                    std::memcpy(&ssrc, buf + 8, 4);  // network order, copied as is
                }
            }
            if (!rtcp_only_ || !have_src || Clock::now() < next_report) continue;
            next_report = Clock::now() + 200ms;
            // RTCP RR (RFC 3550 6.4.2): V=2, RC=1, PT=201, length 7, one report block.
            unsigned char rr[32] = {0x81, 201, 0, 7, 0x12, 0x34, 0x56, 0x78};
            std::memcpy(rr + 8, &ssrc, 4);  // SSRC of the source reported on: the core's stream
            rr[18] = static_cast<unsigned char>(seq >> 8);  // extended highest sequence number
            rr[19] = static_cast<unsigned char>(seq & 0xFF);
            sockaddr_in to = src;
            to.sin_port = htons(static_cast<uint16_t>(ntohs(src.sin_port) + 1));
            if (dgtest::send_to(fd_, rr, sizeof(rr), reinterpret_cast<sockaddr*>(&to), sizeof(to)) == static_cast<long>(sizeof(rr))) ++rtcp_;
        }
    }

    const bool rtcp_only_;
    dgtest::socket_t fd_ = dgtest::kInvalidSocket;
    std::atomic<bool> stop_{false};
    std::atomic<unsigned> rtp_{0};
    std::atomic<unsigned> rtcp_{0};
    std::atomic<unsigned> sources_{0};
    std::thread thread_;
};

// A call to a UAS whose media is the test's MediaPeer; network change; the
// media guard (1.5 s) has expired three times over after the re-INVITE.
void peer_media_after_network_change(bool rtcp_only) {
    RecoveryTimings timings(1500ms);
    const uint16_t uas_port = dgtest::reserve_udp_port();
    const uint16_t media_port = dgtest::reserve_udp_port();
    MediaPeer peer(media_port, rtcp_only);
    dgtest::Sipp uas(scenario("uas_reinvite_peer_media.xml"), uas_port, {{"peer_rtp", std::to_string(media_port)}});
    TestEngine e;
    const dg_account_id acc = e.account(uas_port, DG_TRANSPORT_UDP, false);
    const dg_call_id call = e.call(acc, uas_port);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ACTIVE));
    REQUIRE(e.rec.log.wait_media(call, DG_MEDIA_ACTIVE));
    std::this_thread::sleep_for(500ms);
    REQUIRE(peer.rtp_received() > 0);  // the core sends RTP to the peer's media port
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    const auto t0 = Clock::now();
    if (rtcp_only) {
        // About 5 s of RTCP-only "silence" after the re-INVITE (debounce 0.5 s,
        // settle 0.2 s, then more than three media-guard periods).
        std::this_thread::sleep_for(5500ms);
        MESSAGE("RTP from the core: " << peer.rtp_received() << " packets from " << peer.sources()
                                      << " source address(es); RTCP RR sent: " << peer.rtcp_sent());
        CHECK(peer.sources() >= 2);  // the re-INVITE moved the core's media to a new socket
        CHECK_FALSE(e.ended(call));
        CHECK(e.count_log("RTCP from the peer of PJSUA call") == 1);
        CHECK(e.count_log("neither RTP nor RTCP") == 0);
        CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
        REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ENDED));
    } else {
        dgtest::AnyEvent end;
        REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ENDED, &end, 8s));
        CHECK(Clock::now() - t0 < 4s);  // debounce + settle + guard 1.5 s
        CHECK(end.sip_status == 408);
        CHECK(end.reason == "no media after network change");
        CHECK(e.count_log("neither RTP nor RTCP") == 1);
    }
    const int status = uas.wait();
    if (status != 0) MESSAGE(uas.report());
    CHECK(status == 0);  // the UAS saw the recovery re-INVITE, then the BYE
}

} // namespace

TEST_CASE("network change S4: the peer sends RTCP but no RTP after the re-INVITE -> the call stays ACTIVE") {
    if (!sipp_available()) return;
    peer_media_after_network_change(true);
}

TEST_CASE("network change S4: the peer answers the re-INVITE but sends neither RTP nor RTCP -> ENDED 408") {
    if (!sipp_available()) return;
    peer_media_after_network_change(false);
}

TEST_CASE("network change S5: a hold re-INVITE still pending at the recovery -> the recovery re-INVITE follows and the call survives") {
    if (!sipp_available()) return;
    RecoveryTimings timings(1500ms);
    const uint16_t uas_port = dgtest::reserve_udp_port();
    dgtest::Sipp uas(scenario("uas_hold_pending_reinvite.xml"), uas_port, {});
    TestEngine e;
    const dg_account_id acc = e.account(uas_port, DG_TRANSPORT_UDP, false);
    const dg_call_id call = e.call(acc, uas_port);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ACTIVE));
    REQUIRE(e.rec.log.wait_media(call, DG_MEDIA_ACTIVE));
    REQUIRE(dg_call_set_hold(e.h, call, 1) == DG_OK);  // the UAS answers it after 2 s
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);  // recovery after ~0.7 s: hold still pending
    REQUIRE(e.rec.log.wait_media(call, DG_MEDIA_LOCAL_HOLD, 0, nullptr, 5s));
    // Retries every 500 ms: the re-INVITE goes out right after the hold completed.
    const auto deadline = Clock::now() + 4s;
    while (e.count_log("re-INVITE sent for PJSUA call") == 0 && Clock::now() < deadline) {
        std::this_thread::sleep_for(50ms);
    }
    CHECK(e.count_log("deferred, another offer/answer is pending") >= 1);
    CHECK(e.count_log("re-INVITE sent for PJSUA call") == 1);
    std::this_thread::sleep_for(2s);  // more than the media guard: a held call is not judged
    CHECK_FALSE(e.ended(call));
    CHECK(dg_call_hangup(e.h, call, 0) == DG_OK);
    REQUIRE(e.rec.log.wait_call_state(call, DG_CALL_ENDED));
    const int status = uas.wait();
    if (status != 0) MESSAGE(uas.report());
    CHECK(status == 0);  // hold answered late, recovery re-INVITE with Contact and a=sendonly, BYE
}

TEST_CASE("network change: engine destroyed 1 s after it -> the next engine sees keep_inv_after_tsx_timeout unchanged") {
    const pj_bool_t initial = pjsip_cfg()->endpt.keep_inv_after_tsx_timeout;
    {
        TestEngine e;
        CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
        // Debounce (500 ms), then handleIpChange sets the flag for ~32 s.
        bool set = false;
        for (int i = 0; i < 40 && !set; ++i) {
            std::this_thread::sleep_for(50ms);
            REQUIRE(e.h->impl.run_on_engine([&]() -> dg_status {
                set = pjsip_cfg()->endpt.keep_inv_after_tsx_timeout != initial;
                return DG_OK;
            }) == DG_OK);
        }
        CHECK(set);
        std::this_thread::sleep_for(1s);
        e.destroy();
    }
    CHECK(pjsip_cfg()->endpt.keep_inv_after_tsx_timeout == initial);
    TestEngine next;
    pj_bool_t seen = !initial;
    REQUIRE(next.h->impl.run_on_engine([&]() -> dg_status {
        seen = pjsip_cfg()->endpt.keep_inv_after_tsx_timeout;
        return DG_OK;
    }) == DG_OK);
    CHECK(seen == initial);
}

TEST_CASE("keep-alive: TCP/TLS interval is set while the engine runs and restored afterwards") {
    const long tcp = pjsip_cfg()->tcp.keep_alive_interval;
    const long tls = pjsip_cfg()->tls.keep_alive_interval;
    {
        TestEngine e;
        long seen_tcp = 0, seen_tls = 0;
        REQUIRE(e.h->impl.run_on_engine([&]() -> dg_status {
            seen_tcp = pjsip_cfg()->tcp.keep_alive_interval;
            seen_tls = pjsip_cfg()->tls.keep_alive_interval;
            return DG_OK;
        }) == DG_OK);
        CHECK(seen_tcp == 30);
        CHECK(seen_tls == 30);
    }
    CHECK(pjsip_cfg()->tcp.keep_alive_interval == tcp);
    CHECK(pjsip_cfg()->tls.keep_alive_interval == tls);
}


// ---- CORE-041: network change while a REGISTER transaction is pending ---------------
//
// Field log (iPhone): a network change ~1 s after dg_account_add, while the
// first REGISTER was unanswered; PJSUA's IP-change re-registration then hit
// "Object is busy (PJSIP_EBUSY)" and the account stayed IN_PROGRESS until the
// 32 s transaction timeout (408). The registrar here answers each REGISTER
// only after 1.5 s, so the change always lands inside a pending transaction.

namespace {

struct FastDebounce {
    FastDebounce() {
        auto t = dringg::Engine::default_recovery_timings();
        t.debounce = 100ms;
        dringg::Engine::set_recovery_timings_for_testing(t);
    }
    ~FastDebounce() { dringg::Engine::set_recovery_timings_for_testing(std::nullopt); }
};

// No FAILED and no REGISTERED-then-nothing: REGISTERED within `limit` of `t0`.
void check_registered_promptly(TestEngine& e, dg_account_id acc, Clock::time_point t0, size_t from,
                               std::chrono::milliseconds limit) {
    const int back = e.rec.wait_reg(acc, DG_REG_REGISTERED, from, 40s);
    const auto evs = e.rec.reg(acc);
    CAPTURE(describe(evs));
    REQUIRE(back >= 0);
    const auto took = std::chrono::duration_cast<std::chrono::milliseconds>(evs[static_cast<size_t>(back)].at - t0);
    MESSAGE("REGISTERED " << took.count() << " ms after the network change");
    int busy = 0;
    for (const auto& l : e.logs.snapshot()) busy += l.find("PJSIP_EBUSY") != std::string::npos ? 1 : 0;
    MESSAGE("PJSIP_EBUSY log lines: " << busy);
    CHECK(took < limit);
    for (const auto& ev : evs) CHECK(ev.state != DG_REG_FAILED);
    check_no_repeats(evs);
}

} // namespace

TEST_CASE("network change during the first REGISTER: registered promptly, not after the 32 s timeout") {
    if (!sipp_available()) return;
    FastDebounce debounce;
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_slow.xml"), port, false, {{"expires", "300"}}, {"-d", "1500"});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    std::this_thread::sleep_for(200ms);  // the first REGISTER is on the wire, its answer 1.3 s away
    const auto t0 = Clock::now();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    check_registered_promptly(e, acc, t0, 0, 6s);
}

TEST_CASE("network change during the first REGISTER over TCP: registered promptly") {
    if (!sipp_available()) return;
    FastDebounce debounce;
    const uint16_t port = free_port(SOCK_STREAM);
    Sipp registrar(scenario("registrar_slow.xml"), port, true, {{"expires", "300"}}, {"-d", "1500"});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_TCP, true);
    std::this_thread::sleep_for(200ms);
    const auto t0 = Clock::now();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    check_registered_promptly(e, acc, t0, 0, 6s);
}

TEST_CASE("network change during a refresh REGISTER of a registered account: registered again promptly") {
    if (!sipp_available()) return;
    FastDebounce debounce;
    const uint16_t port = free_port(SOCK_DGRAM);
    // expires 7: PJSUA refreshes 5 s before expiry, i.e. 2 s after the 200.
    Sipp registrar(scenario("registrar_slow.xml"), port, false, {{"expires", "7"}}, {"-d", "1500"});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 5s) >= 0);
    const size_t n = e.rec.reg(acc).size();
    std::this_thread::sleep_for(2500ms);  // the refresh went out ~0.5 s ago; its answer is ~1 s away
    const auto t0 = Clock::now();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    check_registered_promptly(e, acc, t0, n, 6s);
}

TEST_CASE("two network changes in quick succession during the first REGISTER: registered promptly") {
    if (!sipp_available()) return;
    FastDebounce debounce;
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_slow.xml"), port, false, {{"expires", "300"}}, {"-d", "1500"});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    std::this_thread::sleep_for(200ms);
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    std::this_thread::sleep_for(400ms);  // the first recovery ran (100 ms debounce); its REGISTER is pending
    const auto t0 = Clock::now();
    CHECK(dg_engine_handle_network_change(e.h) == DG_OK);
    check_registered_promptly(e, acc, t0, 0, 6s);
    CHECK(e.recoveries() == 2);
}

// ---- Lot 1 regressions: refresh fallback zombie & forced refresh REGISTER ----

namespace {

class RecoveryFakeDns final : public dringg::sysdns::Backend {
public:
    std::vector<dringg::sysdns::Address> addrs;

    dringg::sysdns::Answer lookup(const dringg::sysdns::Query& q) override {
        dringg::sysdns::Answer a;
        a.outcome = dringg::sysdns::Outcome::ok;
        a.addrs = addrs;
        for (auto& x : a.addrs) x.name = q.host;
        return a;
    }
};

struct RecoveryResolverGuard {
    std::shared_ptr<RecoveryFakeDns> backend = std::make_shared<RecoveryFakeDns>();
    RecoveryResolverGuard() { dringg::Engine::set_system_resolver_for_testing(backend); }
    ~RecoveryResolverGuard() { dringg::Engine::set_system_resolver_for_testing(nullptr); }
};

} // namespace

TEST_CASE("recovery: refresh timeout on dual-stack hostname account leaves REGISTERED, fails, and recovers") {
    if (!sipp_available()) return;
    RetryParams fast(kFast);
    TsxTimers timers(100, 1500);
    RecoveryResolverGuard dns;
    dringg::sysdns::Address ipv4;
    ipv4.ip = {127, 0, 0, 1};
    dringg::sysdns::Address ipv6;
    ipv6.v6 = true;
    ipv6.ip[15] = 1;
    dns.backend->addrs = {ipv4, ipv6};

    const uint16_t port = free_port(SOCK_DGRAM);
    // expires=7: PJSUA refreshes 5 s before expiry (~2 s after 200 OK).
    Sipp registrar(scenario("registrar_ok.xml"), port, false, {{"expires", "7"}});
    TestEngine e;
    const std::string domain = "dualstack-refresh.test:" + std::to_string(port);
    dg_account_config cfg = dgtest::account_config("tester", domain.c_str());
    cfg.transport = DG_TRANSPORT_UDP;
    cfg.register_on_add = 1;
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(e.h, &cfg, &acc) == DG_OK);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 10s) >= 0);

    // Kill the registrar before the periodic refresh fires. On a dual-stack host
    // with a hostname domain, onRegState hits the !rdata fallback branch while
    // last_state_ is still DG_REG_REGISTERED: it must leave REGISTERED, execute
    // fall_back(), fail, and schedule automatic retries.
    const size_t after_first = e.rec.reg(acc).size();
    registrar.stop();
    const int failed = e.rec.wait_reg(acc, DG_REG_FAILED, after_first, 15s);
    const auto evs_after_fail = e.rec.reg(acc);
    CAPTURE(describe(evs_after_fail));
    REQUIRE(failed >= 0);

    // Bring the registrar back: the scheduled retry must re-register automatically.
    registrar.start();
    const int back = e.rec.wait_reg(acc, DG_REG_REGISTERED, static_cast<size_t>(failed) + 1, 15s);
    CAPTURE(describe(e.rec.reg(acc)));
    REQUIRE(back >= 0);
}

TEST_CASE("recovery: dg_account_set_registered(1) on an already REGISTERED account sends a fresh REGISTER") {
    if (!sipp_available()) return;
    const uint16_t port = free_port(SOCK_DGRAM);
    Sipp registrar(scenario("registrar_ok.xml"), port, false, {{"expires", "300"}});
    TestEngine e;
    const dg_account_id acc = e.account(port, DG_TRANSPORT_UDP, true);
    REQUIRE(e.rec.wait_reg(acc, DG_REG_REGISTERED, 0, 10s) >= 0);

    const int before = registrar.received("REGISTER");
    REQUIRE(before >= 1);
    REQUIRE(dg_account_set_registered(e.h, acc, 1) == DG_OK);

    const auto deadline = Clock::now() + 5s;
    while (registrar.received("REGISTER") <= before && Clock::now() < deadline) {
        std::this_thread::sleep_for(50ms);
    }
    CHECK(registrar.received("REGISTER") > before);
    for (const auto& ev : e.rec.reg(acc)) {
        CHECK(ev.state != DG_REG_FAILED);
    }
}
