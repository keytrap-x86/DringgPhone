// The engine: owns the engine thread (command queue + PJSUA2 Endpoint poll
// loop) and the event dispatcher. See docs/architecture/threading-model.md.
#pragma once

#include "blocking_queue.hpp"
#include "dns_config.hpp"
#include "event_dispatcher.hpp"
#include "poll_waker.hpp"

#include <dringg/dringg.h>

#include <chrono>
#include <cstdint>
#include <deque>
#include <functional>
#include <future>
#include <memory>
#include <optional>
#include <string>
#include <thread>
#include <vector>

namespace pj {
class Endpoint;
}

namespace dringg {

namespace sysdns {
class Backend;
class SipResolver;
}

class AccountManager;
class AudioDevices;
class CallManager;
class Persistence;
class PresenceManager;

// Validated, owned copy of dg_engine_config.
struct EngineConfig {
    std::string user_agent;
    dg_event_cb on_event = nullptr;
    void* event_user_data = nullptr;
    dg_log_level log_level = DG_LOG_INFO;
    uint16_t udp_port = 0;
    uint16_t tcp_port = 0;
    uint16_t tls_port = 0;
    bool enable_tls = false;
    // Trust anchors as one PEM bundle (system store and/or tls_ca_file), built
    // at dg_engine_create (api_engine.cpp); empty when TLS is off, verification
    // is disabled, or a native OS verifier (iOS SecTrust) is used without an
    // extra tls_ca_file. Handed to PJSIP as TlsConfig::CaBuf.
    dg_tls_trust tls_trust_mode = DG_TLS_TRUST_SYSTEM;
    std::string tls_ca_pem;
    size_t tls_ca_count = 0;
    std::string tls_ca_source;
    std::optional<std::string> stun_server;
    bool null_audio = false;
    // dg_engine_config.audio_session_mode == DG_AUDIO_SESSION_APP_CONTROLLED (CORE-039):
    // the sound device is only opened while dg_audio_session_set_active(1) holds.
    bool app_controlled_audio = false;
    bool tls_insecure_skip_verify = false;
    // Explicit DNS servers (dg_engine_config.dns_servers); nullopt => discover
    // the system resolvers at start and on every network change.
    std::optional<std::vector<dns::Server>> dns_servers;
    // SQLite path (dg_engine_config.db_path); empty => persistence disabled.
    std::string db_path;
};

class Engine {
public:
    using Task = std::function<dg_status()>;

    explicit Engine(EngineConfig config);
    ~Engine();  // stop()
    Engine(const Engine&) = delete;
    Engine& operator=(const Engine&) = delete;

    // Starts the event and engine threads and initialises PJSUA2 on the engine
    // thread. On failure everything is stopped again and the calling thread's
    // last error is set.
    dg_status start();

    // Documented shutdown order; joins both threads. Idempotent.
    // Must not be called from the engine or event thread.
    // Returns true if PJSIP was cleanly released; false if a blocked sound
    // device open forced PJSIP to be left alive for the process lifetime.
    bool stop();

    // Runs `task` on the engine thread and returns its status. Posts and waits
    // from any other thread; runs inline on the engine thread. Exceptions are
    // mapped (see map_exception) and logged. Error detail ends up in the
    // CALLING thread's last error. DG_ERR_INVALID_STATE once stop() has begun.
    dg_status run_on_engine(const Task& task);

    // Fire-and-forget: queues `task` for the engine thread and returns at
    // once. Callable from any thread, including PJSIP media threads
    // (threading-model.md rule 8). Exceptions are logged. Returns false (and
    // drops the task) once stop() has begun.
    bool post_task(std::function<void()> task);

    // Queues an event for the event thread. Thread-safe; normally called from
    // engine-thread code (account/call managers).
    bool post_event(Event event);

    // Engine-thread only (asserted).
    pj::Endpoint& endpoint();
    const EngineConfig& config() const { return config_; }
    // Engine-thread only (asserted). Valid from start() until shutdown.
    AccountManager& accounts();
    // Engine-thread only (asserted). nullptr before start / during shutdown.
    CallManager* calls();
    PresenceManager* presence();

    // Engine-thread only (asserted). nullptr before start / during shutdown.
    AudioDevices* audio_devices();

    // Engine-thread only (asserted). SQLite-backed saved accounts and call
    // history (ADR 0004); nullptr when dg_engine_config.db_path was not set.
    Persistence* persistence();

    // ---- Transports and address families (CORE-041) ----
    // IPv4 / IPv6 flags.
    struct IpFamilies {
        bool v4 = true;
        bool v6 = true;
    };
    // PJSUA transport id of `dg_transport` (DG_TRANSPORT_*) in one family, -1
    // if that transport could not be created (no IPv6 / no IPv4 on this host)
    // or is not enabled (TLS). Engine-thread only.
    int transport_id(int32_t dg_transport, bool v6) const;
    // Families in which the device has a route towards the Internet (a UDP
    // connect() to a public address of the family, no packet is sent; see
    // pj_getdefaultipinterface), re-evaluated on every call. Engine thread.
    IpFamilies network_families() const;
    // True while host names are resolved through the system resolver (Apple
    // platforms without dg_engine_config.dns_servers; sysdns::SipResolver).
    bool system_dns() const { return resolver_ != nullptr; }
    // libHandleEvents plus delivery of finished system-resolver lookups (any
    // loop that pumps PJSIP outside the poll loop must use this). Engine thread.
    void handle_events(unsigned ms);
    // TEST HOOKS (read when the engine starts / on every call):
    //  - transport families that may be created; a family left out behaves as
    //    if binding its sockets failed (no IPv6 / no IPv4 on this host);
    //  - what network_families() reports (e.g. {v4 = false}: an IPv6-only,
    //    NAT64 network);
    //  - a fake system-resolver backend: the engine then resolves through
    //    sysdns::SipResolver on every platform.
    static void set_transport_families_for_testing(std::optional<IpFamilies> families);
    static void set_network_families_for_testing(std::optional<IpFamilies> families);
    static void set_system_resolver_for_testing(std::shared_ptr<sysdns::Backend> backend);
    static void set_skip_system_dns_discovery_for_testing(bool skip);

    // Engine-thread only. Replaces the engine's explicit DNS server list,
    // creating PJSIP's resolver if missing and clearing stale cache entries
    // when the list changes. Returns DG_ERR_INVALID_STATE in system DNS mode.
    dg_status set_dns_servers(std::vector<dns::Server> servers);

    // Engine-thread only. With explicit DNS servers: ensures they are installed
    // and refreshes hosts entries. With discovered DNS servers: re-reads the
    // system resolvers and installs them in PJSIP's resolver (creating it if
    // none existed). Called on dg_engine_handle_network_change.
    void refresh_dns();

    // Name servers PJSIP's resolver currently uses (empty: blocking fallback).
    // Engine-thread only.
    const std::vector<dns::Server>& active_dns_servers() const { return dns_active_; }

    // ---- Network change (CORE-036, sip-engine.md section 8) ----
    // dg_engine_handle_network_change. Engine-thread only. Debounced: the first
    // request opens a window of RecoveryTimings::debounce; requests inside it
    // are merged; at its end ONE recovery runs (refresh DNS, back-off reset,
    // handleIpChange, re-registration, re-INVITE of the calls, media guard).
    void request_network_change();
    // Recoveries started so far (tests / diagnostics). Engine-thread only.
    unsigned network_recoveries() const { return network_recoveries_; }

    // Transport-state hook: a TCP/TLS transport was disconnected. Engine thread.
    void on_transport_disconnected(const void* transport);

    // Named timings of the network-change recovery (engine.cpp has the values).
    struct RecoveryTimings {
        std::chrono::milliseconds debounce;       // burst window, kNetworkChangeDebounce
        std::chrono::milliseconds settle;         // handleIpChange -> finish, kIpChangeSettle
        std::chrono::milliseconds media_timeout;  // re-INVITE -> no RTP -> call ended, kRecoveryMediaTimeout
    };
    static RecoveryTimings default_recovery_timings();
    // TEST HOOK: shorter timings (nullopt restores the defaults). Read when a
    // recovery is scheduled; set it before dg_engine_handle_network_change.
    static void set_recovery_timings_for_testing(std::optional<RecoveryTimings> timings);

    // The engine whose engine thread is the calling thread, else nullptr.
    static Engine* current();

private:
    struct Command {
        const Task* task = nullptr;          // synchronous command (caller waits on `done`)
        std::function<void()> async_task;    // post_task(): heap-owned, deleted after running
        dg_status status = DG_OK;
        std::string error;
        std::promise<void> done;
    };
    struct InitResult {
        dg_status status = DG_OK;
        std::string error;
    };

    void thread_main(std::promise<InitResult>& init);
    void init_endpoint();
    void poll_loop();
    void shutdown_endpoint() noexcept;
    void fail_pending_commands();
    dg_status execute(const Task& task, std::string& error) noexcept;
    bool run_commands();
    void after_poll_slice() noexcept;
    void create_transports(std::string& listening);
    void install_dns(const std::vector<dns::Server>& servers);
    void install_hosts();
    void observe_event(Event event);  // call history recorder hook (post_event): queues
    void drain_history() noexcept;    // feeds the recorder outside PJSIP callbacks (S9)
    // Network change: phase 1 (handleIpChange), phase 2 (accounts PJSUA did
    // not re-register), call re-INVITEs per account, media guard.
    void run_network_change();
    void finish_network_change();
    void recover_calls(int pjsua_account_id);
    void send_recovery_reinvite(int slot, const std::string& sip_call_id, unsigned attempt,
                                std::chrono::steady_clock::time_point now);
    void retry_reinvites(std::chrono::steady_clock::time_point now);
    void check_media_watch(std::chrono::steady_clock::time_point now);
    bool network_poll(std::chrono::steady_clock::time_point now);
    // PJSIP globals the engine changes; restored at shutdown so the next
    // engine in the process starts from the same values (REVIEW-001).
    struct SavedPjsipGlobals {
        int keep_inv_after_tsx_timeout = 0;
        long tcp_keep_alive_interval = 0;
        long tls_keep_alive_interval = 0;
    };
    void restore_pjsip_globals() noexcept;

    const EngineConfig config_;
    EventDispatcher events_;
    BlockingQueue<Command*> commands_;
    PollWaker waker_;
    std::thread thread_;

    // Engine-thread confined.
    std::unique_ptr<pj::Endpoint> endpoint_;
    std::unique_ptr<AccountManager> accounts_;
    std::unique_ptr<CallManager> calls_;  // destroyed before accounts_
    std::unique_ptr<PresenceManager> presence_;  // buddies must die before their accounts
    std::unique_ptr<AudioDevices> audio_devices_;  // after libStart, before libDestroy (owns the sound worker)
    std::unique_ptr<Persistence> persistence_;     // opened first, closed last (after the calls ended)
    bool stop_requested_ = false;
    bool audio_quiet_ = true;
    // PJSUA transport ids [udp, tcp, tls][v4, v6]; -1 = none.
    int transport_ids_[3][2] = {{-1, -1}, {-1, -1}, {-1, -1}};
    std::unique_ptr<sysdns::SipResolver> resolver_;  // system DNS mode only
    std::optional<std::vector<dns::Server>> explicit_dns_servers_;
    std::vector<dns::Server> dns_active_;
    std::chrono::steady_clock::time_point hosts_refresh_at_{};
    dns::HostsStamp hosts_stamp_{};
    std::vector<dns::HostEntry> hosts_cache_;
    std::string hosts_source_;
    std::optional<SavedPjsipGlobals> saved_globals_;
    // Network change state (engine thread).
    std::optional<std::chrono::steady_clock::time_point> network_change_due_;  // debounce window end
    std::optional<std::chrono::steady_clock::time_point> network_settle_due_;  // phase 2
    unsigned network_recoveries_ = 0;
    RecoveryTimings recovery_timings_{};  // of the running / last recovery
    // Calls whose media flowed when they were re-INVITEd after a network
    // change: neither RTP nor RTCP within media_timeout ends the call (never
    // in normal operation, never for held calls).
    struct MediaWatch {
        int slot = -1;              // PJSUA call id
        std::string sip_call_id;    // guards against slot reuse
        uint64_t last_rx = 0;       // RTP packets received at the last look
        uint64_t last_rtcp = 0;     // RTCP reports received at the last look
        std::chrono::steady_clock::time_point deadline;
    };
    std::vector<MediaWatch> media_watch_;
    std::chrono::steady_clock::time_point media_watch_next_{};
    // Recovery re-INVITEs refused while another offer/answer was pending (S5).
    struct ReinviteRetry {
        int slot = -1;
        std::string sip_call_id;
        unsigned attempt = 0;       // the attempt number this retry will be
        std::chrono::steady_clock::time_point due;
    };
    std::vector<ReinviteRetry> reinvite_retry_;
    // Call events for the history recorder, in order (S9); engine thread.
    std::deque<Event> history_events_;
    std::chrono::steady_clock::time_point history_retry_at_{};
    std::optional<std::chrono::steady_clock::time_point> history_checkpoint_at_;
};

namespace detail {
[[noreturn]] void engine_thread_violation(const char* file, int line);
}

} // namespace dringg

// Guards engine-thread-confined code (threading-model.md rule 1). Debug only.
#ifndef NDEBUG
#define DG_ASSERT_ENGINE_THREAD()                                                                  \
    ((::dringg::Engine::current() != nullptr)                                                      \
         ? static_cast<void>(0)                                                                    \
         : ::dringg::detail::engine_thread_violation(__FILE__, __LINE__))
#else
#define DG_ASSERT_ENGINE_THREAD() static_cast<void>(0)
#endif

// The opaque handle behind the C ABI.
struct dg_engine {
    explicit dg_engine(dringg::EngineConfig config) : impl(std::move(config)) {}
    dringg::Engine impl;
};
