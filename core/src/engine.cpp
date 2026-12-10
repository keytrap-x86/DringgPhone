#include "engine.hpp"

#include "account_manager.hpp"
#include "audio_devices.hpp"
#include "call_manager.hpp"
#include "presence_manager.hpp"
#include "error.hpp"
#include "log.hpp"
#include "storage/persistence.hpp"
#include "source_addr.hpp"
#include "system_resolver.hpp"

#include <pjsua2.hpp>

#if defined(PJ_SSL_SOCK_IMP) && (PJ_SSL_SOCK_IMP == PJ_SSL_SOCK_IMP_APPLE)
extern "C" void pj_ssl_apple_set_anchor_certs_only(pj_bool_t only);
#endif

#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <mutex>
#include <stdexcept>

namespace dringg {

namespace {

constexpr unsigned kPollSliceMs = 10;                         // threading-model.md
constexpr auto kShutdownCallWait = std::chrono::seconds(2);   // bounded wait, rule 5
constexpr unsigned kPjLogDecor = PJ_LOG_HAS_SENDER | PJ_LOG_HAS_SPACE;
// Voice activity detection / silence suppression OFF: RTP flows continuously
// (also during silence and with the null audio device), so RTCP statistics
// and NAT bindings stay meaningful. The single switch for this behaviour.
constexpr bool kDisableVad = true;
// Hosts-file entries in the DNS resolver cache (Engine::install_hosts).
constexpr unsigned kHostsTtlSec = 300;
constexpr auto kHostsRefresh = std::chrono::seconds(60);

// Keep-alive on connection-oriented transports (sip-engine.md S-3,
// FR-NET-012): PJSIP sends CRLFCRLF on every idle TCP/TLS connection at this
// interval (pjsip_cfg()->tcp/tls.keep_alive_interval; PJSIP's default is 90).
// UDP: per account, kUdpKeepAliveSec (account_manager.hpp).
constexpr long kTcpKeepAliveSec = 30;
constexpr long kTlsKeepAliveSec = 30;

// Network change (sip-engine.md section 8). A burst of
// dg_engine_handle_network_change calls (interfaces flapping, several OS
// notifications per change) within this window yields ONE recovery.
constexpr auto kNetworkChangeDebounce = std::chrono::milliseconds(500);
// handleIpChange -> registration of the accounts PJSUA did not re-register.
// Covers PJSUA's delayed listener restart (PJSUA_TRANSPORT_RESTART_DELAY_TIME,
// 10 ms), after which PJSUA re-registers asynchronously.
constexpr auto kIpChangeSettle = std::chrono::milliseconds(200);
// Media guard: a call whose media flowed before the network change and that
// receives neither an RTP packet nor an RTCP report within this time after its
// recovery re-INVITE is ended (DG_CALL_ENDED 408, kMediaLostReason). RTCP
// counts because a peer with silence suppression legitimately sends no RTP
// while silent (REVIEW-002 S4). Only after a network change and never for held
// calls (they legitimately receive no RTP).
constexpr auto kRecoveryMediaTimeout = std::chrono::seconds(15);
// A recovery re-INVITE refused because another offer/answer is pending (an
// automatic hold, the peer's own re-INVITE) is retried this often, at most
// kReinviteMaxAttempts attempts in all (REVIEW-002 S5).
constexpr auto kReinviteRetryDelay = std::chrono::milliseconds(500);
constexpr unsigned kReinviteMaxAttempts = 8;
// Call history rows kept because the database was locked are retried this often (S9).
constexpr auto kHistoryRetryInterval = std::chrono::seconds(1);
// Burst deletes/clears coalesce into one non-blocking WAL truncation after this delay.
constexpr auto kHistoryCheckpointDebounce = std::chrono::milliseconds(250);
constexpr auto kMediaWatchPoll = std::chrono::milliseconds(250);
constexpr const char* kMediaLostReason = "no media after network change";
// Recovery re-INVITE: new media transport (new local address), new Contact
// and Via (S-7: no ICE restart, ICE is not enabled; see sip-engine.md).
constexpr unsigned kRecoveryReinviteFlags = PJSUA_CALL_REINIT_MEDIA | PJSUA_CALL_UPDATE_CONTACT | PJSUA_CALL_UPDATE_VIA;

std::mutex g_timings_mutex;
std::optional<Engine::RecoveryTimings> g_test_timings;  // guarded by g_timings_mutex
// CORE-041 test hooks, guarded by g_timings_mutex as well.
std::optional<Engine::IpFamilies> g_test_transport_families;
std::optional<Engine::IpFamilies> g_test_network_families;
std::shared_ptr<sysdns::Backend> g_test_backend;
bool g_test_skip_system_dns_discovery = false;

// Platforms whose host-name resolution goes through the system resolver
// (sysdns::SipResolver) unless dg_engine_config.dns_servers is set.
#if defined(__APPLE__)
constexpr bool kSystemDnsByDefault = true;
#else
constexpr bool kSystemDnsByDefault = false;
#endif

// A configured port already taken: the engine must fail (as before CORE-041);
// any other bind failure means "this family is not available here".
bool address_in_use(pj_status_t st) {
#if defined(_WIN32)
    return st == PJ_STATUS_FROM_OS(WSAEADDRINUSE);
#else
    return st == PJ_STATUS_FROM_OS(EADDRINUSE);
#endif
}

thread_local Engine* t_current_engine = nullptr;

// Guard for REVIEW-001's "0.0.0.0" residual (CORE-014). A host name that
// resolves to an unspecified address (or a TLS connect that fails before the
// socket has addresses) reaches PJSUA2's Endpoint::on_transport_state with a
// pj_ssl_sock_info whose local/remote address has no address family;
// TlsInfo::fromPj prints it and pj_sockaddr_get_addr asserts (abort). This
// callback sits in front of PJSUA's and hands it a copy with such addresses
// replaced by 0.0.0.0:0. It must be installed after the last
// pjsua_transport_create (which re-wraps the callback; transports are only
// created in init_endpoint). Engine thread only; one engine per process.
// It is installed for every engine (not only with TLS): it also reports TCP/TLS
// disconnects to the account manager (CORE-036).
pjsip_tp_state_callback g_next_tp_state_cb = nullptr;

void guarded_tp_state_cb(pjsip_transport* tp, pjsip_transport_state state, const pjsip_transport_state_info* info) {
    if (!g_next_tp_state_cb) return;
    // CORE-036: a registration over a TCP/TLS connection is gone with it.
    // Noted before PJSUA releases the transport from the registration.
    if (tp && state == PJSIP_TP_STATE_DISCONNECTED && (tp->flag & PJSIP_TRANSPORT_DATAGRAM) == 0) {
        if (Engine* engine = Engine::current()) engine->on_transport_disconnected(tp);
    }
    if (tp && info && info->ext_info && pj_ansi_stricmp(tp->type_name, "tls") == 0) {
        const auto* tls = static_cast<const pjsip_tls_state_info*>(info->ext_info);
        if (tls->ssl_sock_info) {
            pj_ssl_sock_info ssl = *tls->ssl_sock_info;
            bool fixed = false;
            for (pj_sockaddr* a : {&ssl.local_addr, &ssl.remote_addr}) {
                if (a->addr.sa_family != pj_AF_INET() && a->addr.sa_family != pj_AF_INET6()) {
                    pj_sockaddr_init(pj_AF_INET(), a, nullptr, 0);
                    fixed = true;
                }
            }
            if (fixed) {
                pjsip_tls_state_info tls_copy = *tls;
                tls_copy.ssl_sock_info = &ssl;
                pjsip_transport_state_info info_copy = *info;
                info_copy.ext_info = &tls_copy;
                log::debug("TLS transport state with an unset socket address (connect failed early); sanitised");
                g_next_tp_state_cb(tp, state, &info_copy);
                return;
            }
        }
    }
    g_next_tp_state_cb(tp, state, info);
}

void install_tp_state_guard() {
    pjsip_tpmgr* tpmgr = pjsip_endpt_get_tpmgr(pjsua_get_pjsip_endpt());
    pjsip_tp_state_callback current = pjsip_tpmgr_get_state_cb(tpmgr);
    if (current == &guarded_tp_state_cb || current == nullptr) return;
    g_next_tp_state_cb = current;
    pjsip_tpmgr_set_state_cb(tpmgr, &guarded_tp_state_cb);
}

// The current exception's text for a log line in a catch handler of a
// noexcept function; "" if even that fails (REVIEW-001 R20 residual).
std::string exception_text() noexcept {
    try {
        std::string message;
        map_exception(std::current_exception(), message);
        return message;
    } catch (...) {
        return std::string();
    }
}

std::string describe(pj::Endpoint& ep, pj::TransportId id, const char* kind) {
    pj::TransportInfo info = ep.transportGetInfo(id);
    return std::string(kind) + " " + info.localName;
}

int proto_index(int32_t t) {
    switch (t) {
        case DG_TRANSPORT_TCP: return 1;
        case DG_TRANSPORT_TLS: return 2;
        default: return 0;
    }
}

} // namespace

namespace detail {
void engine_thread_violation(const char* file, int line) {
    std::fprintf(stderr, "dringg: DG_ASSERT_ENGINE_THREAD failed at %s:%d\n", file, line);
    std::abort();
}
} // namespace detail

Engine::Engine(EngineConfig config)
    : config_(std::move(config)),
      events_(config_.on_event, config_.event_user_data),
      explicit_dns_servers_(config_.dns_servers) {}

Engine::~Engine() { stop(); }

Engine* Engine::current() { return t_current_engine; }

AccountManager& Engine::accounts() {
    DG_ASSERT_ENGINE_THREAD();
    return *accounts_;
}

CallManager* Engine::calls() {
    DG_ASSERT_ENGINE_THREAD();
    return calls_.get();
}

PresenceManager* Engine::presence() {
    DG_ASSERT_ENGINE_THREAD();
    return presence_.get();
}

AudioDevices* Engine::audio_devices() {
    DG_ASSERT_ENGINE_THREAD();
    return audio_devices_.get();
}

pj::Endpoint& Engine::endpoint() {
    DG_ASSERT_ENGINE_THREAD();
    return *endpoint_;
}

Persistence* Engine::persistence() {
    DG_ASSERT_ENGINE_THREAD();
    return persistence_.get();
}

// Call history is derived from the event stream (call_history.hpp). Events
// are posted from PJSIP callbacks (PJSUA and dialog locks held), so the
// recorder never runs here: the event is queued and drain_history() feeds it
// from the poll loop, outside every callback -- no SQLite I/O with PJSIP locks
// held, and a locked database never stalls SIP processing (REVIEW-002 S9).
// The queue keeps the events' order. An event posted from another thread is
// queued through post_task.
void Engine::observe_event(Event event) {
    if (current() == this) {
        history_events_.push_back(std::move(event));
    } else {
        post_task([this, ev = std::move(event)]() mutable { history_events_.push_back(std::move(ev)); });
    }
}

void Engine::drain_history() noexcept {
    if (!persistence_) {
        history_events_.clear();
        history_checkpoint_at_.reset();
        return;
    }
    CallHistoryRecorder& recorder = persistence_->recorder();
    while (!history_events_.empty()) {
        recorder.on_event(history_events_.front());  // never throws
        history_events_.pop_front();
    }
    if (recorder.pending_rows() > 0) {
        const auto now = std::chrono::steady_clock::now();
        if (now >= history_retry_at_) {
            history_retry_at_ = now + kHistoryRetryInterval;
            recorder.retry_pending();
        }
    }
    HistoryStore& history = persistence_->history();
    if (history.checkpoint_pending()) {
        const auto now = std::chrono::steady_clock::now();
        if (!history_checkpoint_at_) {
            history_checkpoint_at_ = now + kHistoryCheckpointDebounce;
        } else if (now >= *history_checkpoint_at_) {
            if (history.retry_checkpoint()) {
                history_checkpoint_at_.reset();
            } else {
                history_checkpoint_at_ = now + kHistoryRetryInterval;
            }
        }
    } else {
        history_checkpoint_at_.reset();
    }
}

bool Engine::post_event(Event event) {
    // The recorder sees call events right after they are queued, so the
    // DG_EVENT_HISTORY_CHANGED it raises follows the ENDED event that caused it.
    std::optional<Event> observed;
    if (!config_.db_path.empty() &&
        (event.type == DG_EVENT_CALL_STATE || event.type == DG_EVENT_CALL_MEDIA ||
         event.type == DG_EVENT_CALL_RECORDING)) {
        observed = event;
    }
    const bool posted = events_.post(std::move(event));
    if (observed) observe_event(std::move(*observed));
    if (posted) return true;
    log::debug("event dropped: event thread already stopped");
    return false;
}

dg_status Engine::start() {
    events_.start();
    std::promise<InitResult> init;
    std::future<InitResult> ready = init.get_future();
    try {
        thread_ = std::thread([this, p = std::move(init)]() mutable { thread_main(p); });
    } catch (...) {
        events_.stop();
        throw;
    }
    InitResult result = ready.get();
    if (result.status != DG_OK) {
        thread_.join();
        events_.stop();
        return fail(result.status, result.error);
    }
    return DG_OK;
}

bool Engine::stop() {
    if (thread_.joinable()) {
        // Rule 5: reject new commands; everything queued before still runs.
        Task stop_task = [this] {
            stop_requested_ = true;
            return DG_OK;
        };
        Command stop_cmd;
        stop_cmd.task = &stop_task;
        if (commands_.close_and_push(&stop_cmd)) waker_.wake();
        thread_.join();  // engine thread hangs up, destroys PJSUA2, exits
    }
    events_.stop();      // drain remaining events, then join
    return audio_quiet_;
}

dg_status Engine::run_on_engine(const Task& task) {
    std::string error;
    dg_status status;
    if (current() == this) {
        status = execute(task, error);
    } else {
        Command cmd;
        cmd.task = &task;
        std::future<void> done = cmd.done.get_future();
        if (!commands_.push(&cmd)) return fail(DG_ERR_INVALID_STATE, "engine is shutting down");
        waker_.wake();
        done.wait();
        status = cmd.status;
        error = std::move(cmd.error);
    }
    set_last_error(error);
    return status;
}

bool Engine::post_task(std::function<void()> task) {
    auto cmd = std::make_unique<Command>();
    cmd->async_task = std::move(task);
    if (!commands_.push(cmd.get())) return false;
    cmd.release();  // owned by the queue; deleted by run_commands / fail_pending_commands
    waker_.wake();
    return true;
}

dg_status Engine::execute(const Task& task, std::string& error) noexcept {
    clear_last_error();
    dg_status status;
    try {
        status = task();
        if (status == DG_OK) {
            error.clear();
        } else {
            error = last_error().empty() ? std::string(dg_status_string(status)) : last_error();
        }
    } catch (...) {
        // noexcept: building the detail text may itself fail (R20 residual).
        try {
            status = map_exception(std::current_exception(), error);
        } catch (...) {
            status = DG_ERR_INTERNAL;
        }
        log::safe::error({"engine command failed: ", error});
    }
    return status;
}

void Engine::thread_main(std::promise<InitResult>& init) {
    t_current_engine = this;
    InitResult result;
    try {
        init_endpoint();
    } catch (const storage::Error& e) {
        result.status = DG_ERR_STORAGE;
        result.error = e.what();
    } catch (...) {
        result.status = map_exception(std::current_exception(), result.error);
    }
    if (result.status != DG_OK) {
        log::error("engine start failed: " + result.error);
        shutdown_endpoint();
        fail_pending_commands();
        t_current_engine = nullptr;
        init.set_value(std::move(result));
        return;
    }
    init.set_value(std::move(result));

    poll_loop();

    shutdown_endpoint();
    fail_pending_commands();
    t_current_engine = nullptr;
}

void Engine::init_endpoint() {
    DG_ASSERT_ENGINE_THREAD();
    const int pj_level = log::to_pj_level(config_.log_level);

    // Persistence (ADR 0004) first: a bad database file fails the start before
    // PJSIP exists. SQLite is used on this thread only.
    if (!config_.db_path.empty()) {
        persistence_ = std::make_unique<Persistence>(
            config_.db_path,
            [this](dg_account_id id) -> std::optional<AccountIdentity> {
                const AccountIdentity* identity = accounts_ ? accounts_->identity(id) : nullptr;
                return identity ? std::optional<AccountIdentity>(*identity) : std::nullopt;
            },
            [this] {
                Event changed;
                changed.type = DG_EVENT_HISTORY_CHANGED;
                post_event(std::move(changed));
            });
    }

    // Route PJLIB's own logging (before libInit installs PJSUA's writer) to
    // our sink; nothing ever goes to the console.
    pj_log_set_decor(kPjLogDecor);
    pj_log_set_level(pj_level);
    pj_log_set_log_func(&log::pj_log_func);

    // PJSIP process globals this engine changes (keep-alive below; PJSUA's
    // handleIpChange sets keep_inv_after_tsx_timeout for ~32 s): restored by
    // shutdown_endpoint.
    SavedPjsipGlobals saved;
    saved.keep_inv_after_tsx_timeout = pjsip_cfg()->endpt.keep_inv_after_tsx_timeout;
    saved.tcp_keep_alive_interval = pjsip_cfg()->tcp.keep_alive_interval;
    saved.tls_keep_alive_interval = pjsip_cfg()->tls.keep_alive_interval;
    saved_globals_ = saved;
    pjsip_cfg()->tcp.keep_alive_interval = kTcpKeepAliveSec;  // read by every TCP/TLS keep-alive timer
    pjsip_cfg()->tls.keep_alive_interval = kTlsKeepAliveSec;

    endpoint_ = std::make_unique<pj::Endpoint>();
    endpoint_->libCreate();  // pj_init registers this thread as PJLIB's main thread

    pj::EpConfig ep_cfg;
    ep_cfg.uaConfig.threadCnt = 0;
    ep_cfg.uaConfig.mainThreadOnly = false;
    // PJSUA slots: more than the core's own limit (kMaxCalls) so an incoming
    // INVITE beyond the limit still gets a slot to be answered 486, and slots
    // still finishing a CANCEL/BYE do not block new calls.
    ep_cfg.uaConfig.maxCalls = PJSUA_MAX_CALLS;
    ep_cfg.medConfig.noVad = kDisableVad;
    ep_cfg.uaConfig.userAgent = config_.user_agent;
    if (config_.stun_server) ep_cfg.uaConfig.stunServer.push_back(*config_.stun_server);
    // DNS (CORE-014): with name servers PJSUA creates PJSIP's asynchronous
    // resolver (SRV + A/AAAA on the ioqueue polled by this thread). PJSUA only
    // knows port 53; the real ports are applied right after libInit.
    // CORE-041: on Apple platforms (and with a test backend) host names go
    // through the SYSTEM resolver instead (getaddrinfo + DNS-SD on helper
    // threads, sysdns::SipResolver): PJSIP's resolver would query the
    // discovered servers from the app's own sockets, which iOS Local Network
    // privacy, NAT64 and VPN/split-DNS setups break. Explicit dns_servers keep
    // PJSIP's resolver on every platform.
    std::shared_ptr<sysdns::Backend> test_backend;
    bool skip_discovery = false;
    {
        std::lock_guard<std::mutex> lock(g_timings_mutex);
        test_backend = g_test_backend;
        skip_discovery = g_test_skip_system_dns_discovery;
    }
    const bool system_dns = test_backend || (kSystemDnsByDefault && !explicit_dns_servers_);
    std::string dns_source = "dns_servers";
    std::vector<dns::Server> dns;
    if (!system_dns) {
        if (explicit_dns_servers_) {
            dns = *explicit_dns_servers_;
        } else if (skip_discovery) {
            dns_source = "skipped (test)";
        } else {
            dns = dns::discover_system(dns_source);
        }
    }
    // PJSIP's resolver is created and owned through pjsip_endpt_set_resolver()
    // in install_dns() below (not ep_cfg.uaConfig.nameserver) so it can be
    // cleanly replaced on runtime DNS updates without leaving pjsua_var.resolver
    // dangling.
    ep_cfg.logConfig.level = static_cast<unsigned>(pj_level);
    // PJSUA forwards to the writer only up to consoleLevel; with a writer set
    // nothing is printed to stdout.
    ep_cfg.logConfig.consoleLevel = static_cast<unsigned>(pj_level);
    ep_cfg.logConfig.decor = kPjLogDecor;
    ep_cfg.logConfig.msgLogging = true;  // SIP messages are redacted by the sink
    ep_cfg.logConfig.writer = log::new_pj_writer();  // owned by the Endpoint
    endpoint_->libInit(ep_cfg);
    // libIsThreadRegistered needs the descriptor mutex created by libInit.
    if (!endpoint_->libIsThreadRegistered()) endpoint_->libRegisterThread("dg-engine");
    waker_.open();
    // Via / Contact from the route to each destination, not from the address
    // PJSIP published at transport creation (CORE-041, source_addr.hpp).
    source::install(pjsua_get_pjsip_endpt(), !config_.stun_server);
    if (system_dns) {
        resolver_ = std::make_unique<sysdns::SipResolver>(
            test_backend ? test_backend : sysdns::platform_backend(), [this] { waker_.wake(); },
            [this](bool target_v6, bool reliable) {
                sysdns::Selection sel;
                const IpFamilies net = network_families();
                sel.v6_only = target_v6;
                sel.v4_only = !target_v6 && reliable;
                sel.have_v4 = reliable || transport_id(DG_TRANSPORT_UDP, false) >= 0;
                sel.have_v6 = reliable || transport_id(DG_TRANSPORT_UDP, true) >= 0;
                sel.prefer_v6 = !net.v4 && net.v6;
                return sel;
            });
        resolver_->install(pjsua_get_pjsip_endpt());
        log::info(std::string("DNS: system resolver (") + (test_backend ? "test backend" : "getaddrinfo + DNS-SD") +
                  ", lookups bounded to " +
                  std::to_string(std::chrono::duration_cast<std::chrono::seconds>(sysdns::kLookupTimeout).count()) +
                  " s)");
    } else if (!dns.empty()) {
        install_dns(dns);
        log::info("DNS: asynchronous resolver with " + dns::describe(dns) + " (from " + dns_source + ")");
    } else {
        log::warn("DNS: no name server known (" + dns_source +
                  "); host names are resolved with a BLOCKING getaddrinfo on the engine thread and SRV is "
                  "not used. Pass dg_engine_config.dns_servers.");
    }

    // PJSUA only ever gets the null device (a clock for the conference
    // bridge), also with a real sound device: PJSUA would open a real one on
    // this thread with PJSUA_LOCK held, inside pjsua_call_make_call() /
    // pjsua_conf_connect(), and stall the engine thread for as long as the OS
    // takes (e.g. the microphone permission prompt). The real device is opened
    // by AudioDevices' SoundDevice on its own thread (CORE-038, audio_open.hpp).
    endpoint_->audDevManager().setNullDev();

    std::string listening;
    create_transports(listening);
    install_tp_state_guard();  // after the last transportCreate

    endpoint_->libStart();
    accounts_ = std::make_unique<AccountManager>(*this);
    // An account's network-change registration has an outcome: re-INVITE its
    // calls from the command loop (never inside the PJSUA callback that
    // reported it, as PJSUA itself defers this).
    accounts_->set_recovery_handler([this](int pjsua_account_id) {
        post_task([this, pjsua_account_id] { recover_calls(pjsua_account_id); });
    });
    calls_ = std::make_unique<CallManager>(*this);
    presence_ = std::make_unique<PresenceManager>(*this);
    audio_devices_ = std::make_unique<AudioDevices>(*this);
    log::info("engine started (" + listening + ")");
}

// IPv4 and IPv6 transports (CORE-041, sip-engine.md section 2). Each
// protocol gets a socket per family; the IPv6 one binds the same configured
// port number (IPV6_V6ONLY, so both coexist; port 0 gives each its own
// ephemeral port). A family whose sockets cannot be created (no IPv6 in the
// kernel / container, no IPv4) is skipped with one log line; a protocol with
// neither family, or a configured port already in use, fails the start.
// TLS6 uses the very same TlsConfig (trust anchors, verification, versions).
void Engine::create_transports(std::string& listening) {
    IpFamilies allowed;
    {
        std::lock_guard<std::mutex> lock(g_timings_mutex);
        if (g_test_transport_families) allowed = *g_test_transport_families;
    }
    pj::TransportConfig tls;
    if (config_.enable_tls) {
        tls.port = config_.tls_port;
#if defined(PJ_SSL_SOCK_IMP) && (PJ_SSL_SOCK_IMP == PJ_SSL_SOCK_IMP_APPLE)
        // iOS Apple SSL backend (CORE-040): DG_TLS_TRUST_SYSTEM augments system roots
        // with optional tls_ca_file (SecTrustSetAnchorCertificatesOnly(trust, false));
        // DG_TLS_TRUST_FILE_ONLY restricts trust to tls_ca_file (..., true).
        pj_ssl_apple_set_anchor_certs_only(config_.tls_trust_mode == DG_TLS_TRUST_FILE_ONLY ? PJ_TRUE : PJ_FALSE);
#endif
        // Trust anchors (CORE-013): one in-memory PEM bundle. Only one of PJSIP's
        // CA inputs takes effect per transport, so the bundle already combines
        // the system store and tls_ca_file (see trust_store.hpp).
        if (!config_.tls_ca_pem.empty()) {
            tls.tlsConfig.CaBuf = config_.tls_ca_pem;
            log::info("TLS: " + std::to_string(config_.tls_ca_count) + " trust anchors (" + config_.tls_ca_source + ")");
        } else if (!config_.tls_insecure_skip_verify && !config_.tls_ca_source.empty()) {
            log::info("TLS: " + config_.tls_ca_source);
        }
        // Chain verification (OpenSSL or Apple SecTrust) and host-name matching
        // both take effect through this flag.
        tls.tlsConfig.verifyServer = !config_.tls_insecure_skip_verify;
        // TLS 1.2 and 1.3 only; PJSIP's default would also allow 1.0/1.1.
        tls.tlsConfig.proto = PJ_SSL_SOCK_PROTO_TLS1_2 | PJ_SSL_SOCK_PROTO_TLS1_3;
        if (config_.tls_insecure_skip_verify) {
            log::warn("TLS server certificate verification is DISABLED (tls_insecure_skip_verify)");
        }
    }
    struct Spec {
        int32_t dg;
        const char* name;
        pjsip_transport_type_e type4;
        pjsip_transport_type_e type6;
        uint16_t port;
    };
    std::vector<Spec> specs = {{DG_TRANSPORT_UDP, "udp", PJSIP_TRANSPORT_UDP, PJSIP_TRANSPORT_UDP6, config_.udp_port},
                               {DG_TRANSPORT_TCP, "tcp", PJSIP_TRANSPORT_TCP, PJSIP_TRANSPORT_TCP6, config_.tcp_port}};
    if (config_.enable_tls) {
        specs.push_back({DG_TRANSPORT_TLS, "tls", PJSIP_TRANSPORT_TLS, PJSIP_TRANSPORT_TLS6, config_.tls_port});
    }
    std::string missing[2];
    for (const Spec& sp : specs) {
        for (const bool v6 : {false, true}) {
            pj::TransportConfig cfg = sp.dg == DG_TRANSPORT_TLS ? tls : pj::TransportConfig();
            cfg.port = sp.port;  // the same number for both families
            const std::string label = std::string(sp.name) + (v6 ? "6" : "");
            std::string& miss = missing[v6 ? 1 : 0];
            if (v6 ? !allowed.v6 : !allowed.v4) {
                miss += (miss.empty() ? "" : ", ") + label + " (disabled by test hook)";
                continue;
            }
            try {
                const pj::TransportId id = endpoint_->transportCreate(v6 ? sp.type6 : sp.type4, cfg);
                transport_ids_[proto_index(sp.dg)][v6 ? 1 : 0] = id;
                listening += (listening.empty() ? "" : ", ") + describe(*endpoint_, id, label.c_str());
            } catch (const pj::Error& e) {
                if (sp.port != 0 && address_in_use(e.status)) throw;  // configured port taken: fail as before
                miss += (miss.empty() ? "" : ", ") + label + " (" + e.reason + ")";
            }
        }
        if (transport_ids_[proto_index(sp.dg)][0] < 0 && transport_ids_[proto_index(sp.dg)][1] < 0) {
            throw std::runtime_error(std::string("no ") + sp.name +
                                     " transport could be created (neither IPv4 nor IPv6)");
        }
    }
    if (!missing[1].empty()) log::warn("IPv6 transports unavailable, continuing IPv4-only: " + missing[1]);
    if (!missing[0].empty()) log::warn("IPv4 transports unavailable, continuing IPv6-only: " + missing[0]);
}

int Engine::transport_id(int32_t dg_transport, bool v6) const {
    return transport_ids_[proto_index(dg_transport)][v6 ? 1 : 0];
}

Engine::IpFamilies Engine::network_families() const {
    {
        std::lock_guard<std::mutex> lock(g_timings_mutex);
        if (g_test_network_families) return *g_test_network_families;
    }
    IpFamilies f;
    pj_sockaddr addr;
    f.v4 = pj_getdefaultipinterface(pj_AF_INET(), &addr) == PJ_SUCCESS;
    f.v6 = pj_getdefaultipinterface(pj_AF_INET6(), &addr) == PJ_SUCCESS;
    return f;
}

void Engine::set_transport_families_for_testing(std::optional<IpFamilies> families) {
    std::lock_guard<std::mutex> lock(g_timings_mutex);
    g_test_transport_families = families;
}

void Engine::set_network_families_for_testing(std::optional<IpFamilies> families) {
    std::lock_guard<std::mutex> lock(g_timings_mutex);
    g_test_network_families = families;
}

void Engine::set_system_resolver_for_testing(std::shared_ptr<sysdns::Backend> backend) {
    std::lock_guard<std::mutex> lock(g_timings_mutex);
    g_test_backend = std::move(backend);
}

void Engine::set_skip_system_dns_discovery_for_testing(bool skip) {
    std::lock_guard<std::mutex> lock(g_timings_mutex);
    g_test_skip_system_dns_discovery = skip;
}

void Engine::handle_events(unsigned ms) {
    DG_ASSERT_ENGINE_THREAD();
    endpoint_->libHandleEvents(ms);
    if (resolver_) resolver_->poll();
}

void Engine::install_dns(const std::vector<dns::Server>& servers) {
    DG_ASSERT_ENGINE_THREAD();
    pjsip_endpoint* endpt = pjsua_get_pjsip_endpt();
    pj_dns_resolver* old_resolver = pjsip_endpt_get_resolver(endpt);
    // Recreating the resolver when the server list changes clears PJSIP's
    // response cache (hrescache) and cancels pending queries to old servers.
    const bool replace_resolver = old_resolver == nullptr || servers != dns_active_;
    std::vector<pj_str_t> names;
    std::vector<pj_uint16_t> ports;
    names.reserve(servers.size());
    ports.reserve(servers.size());
    for (const auto& s : servers) {
        names.push_back(pj_str(const_cast<char*>(s.ip.c_str())));  // copied into socket addresses
        ports.push_back(s.port);
    }
    if (replace_resolver) {
        pj_dns_resolver* resolver = nullptr;
        pj_status_t st = pjsip_endpt_create_resolver(endpt, &resolver);
        if (st != PJ_SUCCESS) {
            throw std::runtime_error("cannot create the DNS resolver (" + std::to_string(st) + ")");
        }
        st = pj_dns_resolver_set_ns(resolver, static_cast<unsigned>(names.size()), names.data(), ports.data());
        if (st != PJ_SUCCESS) {
            pj_dns_resolver_destroy(resolver, PJ_FALSE);
            throw std::runtime_error("cannot set the DNS servers (" + std::to_string(st) + ")");
        }
        st = pjsip_endpt_set_resolver(endpt, resolver);
        if (st != PJ_SUCCESS) {
            pj_dns_resolver_destroy(resolver, PJ_FALSE);
            throw std::runtime_error("cannot install the DNS resolver (" + std::to_string(st) + ")");
        }
        if (old_resolver) {
            pj_dns_resolver_destroy(old_resolver, PJ_TRUE);
        }
    } else {
        const pj_status_t st =
            pj_dns_resolver_set_ns(old_resolver, static_cast<unsigned>(names.size()), names.data(), ports.data());
        if (st != PJ_SUCCESS) {
            throw std::runtime_error("cannot set the DNS servers (" + std::to_string(st) + ")");
        }
    }
    dns_active_ = servers;
    install_hosts();
}

dg_status Engine::set_dns_servers(std::vector<dns::Server> servers) {
    DG_ASSERT_ENGINE_THREAD();
    if (resolver_) {
        return fail(DG_ERR_INVALID_STATE, "cannot set DNS servers while the system resolver is active");
    }
    const bool had_resolver = pjsip_endpt_get_resolver(pjsua_get_pjsip_endpt()) != nullptr;
    install_dns(servers);
    explicit_dns_servers_ = std::move(servers);
    if (!had_resolver) {
        log::info("DNS: asynchronous resolver with " + dns::describe(dns_active_) + " (updated at runtime)");
    } else {
        log::info("DNS: name servers now " + dns::describe(dns_active_) + " (updated at runtime)");
    }
    return DG_OK;
}

// Hosts-file entries (and RFC 6761 localhost) as resolver cache entries, since
// PJSIP's resolver only speaks DNS. A name with addresses of one family only
// gets an empty answer for the other, so it is not asked of the DNS server
// either (as getaddrinfo's "files" source would stop there). PJSIP caps cache
// lifetimes at 5 minutes; the poll loop re-installs them every minute.
void Engine::install_hosts() {
    DG_ASSERT_ENGINE_THREAD();
    pj_dns_resolver* resolver = pjsip_endpt_get_resolver(pjsua_get_pjsip_endpt());
    if (!resolver) return;
    const bool reloaded = dns::reload_hosts_if_changed(hosts_stamp_, hosts_cache_, hosts_source_);
    const bool ipv4_usable = network_families().v4;
    for (const auto& h : hosts_cache_) {
        pj_str_t name = pj_str(const_cast<char*>(h.name.c_str()));  // copied into the cache
        for (const int type : {PJ_DNS_TYPE_A, PJ_DNS_TYPE_AAAA}) {
            pj_dns_parsed_packet pkt;
            pj_bzero(&pkt, sizeof(pkt));
            pkt.hdr.flags = PJ_DNS_SET_QR(1);
            std::vector<pj_dns_parsed_rr> answers;
            if (type == PJ_DNS_TYPE_A) {
                for (const auto& a : h.v4) {
                    pj_in_addr addr;
                    std::memcpy(&addr, a.data(), a.size());
                    answers.emplace_back();
                    pj_dns_init_a_rr(&answers.back(), &name, PJ_DNS_CLASS_IN, kHostsTtlSec, &addr);
                }
            } else if (h.v4.empty() || !ipv4_usable) {
                // A name with entries of both families gets its IPv6 ones only
                // when this network has no usable IPv4 (CORE-041): PJSIP's
                // resolver asks A and AAAA for an account bound to an IPv4
                // transport and would fail over from a refused IPv4 address
                // (e.g. a TLS verification failure) to "::1" and report
                // "unsuitable transport" instead of the real reason.
                for (const auto& a : h.v6) {
                    pj_in6_addr addr;
                    std::memcpy(&addr, a.data(), a.size());
                    answers.emplace_back();
                    pj_dns_init_aaaa_rr(&answers.back(), &name, PJ_DNS_CLASS_IN, kHostsTtlSec, &addr);
                }
            }
            // The question section is required (PJSIP's answer parser reads the
            // name from it); no answers means "no such record", from the cache.
            pj_dns_parsed_query query;
            pj_bzero(&query, sizeof(query));
            query.name = name;
            query.type = static_cast<pj_uint16_t>(type);
            query.dnsclass = PJ_DNS_CLASS_IN;
            pkt.hdr.qdcount = 1;
            pkt.q = &query;
            pkt.hdr.anscount = static_cast<pj_uint16_t>(answers.size());
            pkt.ans = answers.empty() ? nullptr : answers.data();
            pj_dns_resolver_add_entry(resolver, &pkt, PJ_FALSE);
        }
    }
    hosts_refresh_at_ = std::chrono::steady_clock::now() + kHostsRefresh;
    log::debug("DNS: " + std::to_string(hosts_cache_.size()) + " host names from " + hosts_source_ +
               (reloaded ? "" : " (cached)"));
}

void Engine::refresh_dns() {
    DG_ASSERT_ENGINE_THREAD();
    if (resolver_) return;  // the system resolver follows the network by itself
    if (explicit_dns_servers_) {  // explicit list: keep latest configured servers and refresh hosts
        if (*explicit_dns_servers_ != dns_active_ || pjsip_endpt_get_resolver(pjsua_get_pjsip_endpt()) == nullptr) {
            install_dns(*explicit_dns_servers_);
        } else {
            install_hosts();
        }
        return;
    }
    std::string source;
    std::vector<dns::Server> found = dns::discover_system(source);
    if (found.empty()) {
        log::warn("DNS: no name server found in " + source + " after the network change; keeping " +
                  (dns_active_.empty() ? std::string("the blocking fallback") : dns::describe(dns_active_)));
        return;
    }
    if (found == dns_active_) {
        install_hosts();
        return;
    }
    install_dns(found);
    log::info("DNS: name servers now " + dns::describe(found) + " (from " + source + ")");
}

void Engine::poll_loop() {
    DG_ASSERT_ENGINE_THREAD();
    while (!stop_requested_) {
        waker_.clear_pending();
        if (run_commands()) after_poll_slice();
        if (presence_) presence_->reap();
        if (!dns_active_.empty() && std::chrono::steady_clock::now() >= hosts_refresh_at_) {
            try {
                install_hosts();
            } catch (...) {
                std::string message;
                map_exception(std::current_exception(), message);
                log::error("DNS: refreshing hosts entries failed: " + message);
                hosts_refresh_at_ = std::chrono::steady_clock::now() + kHostsRefresh;
            }
        }
        if (stop_requested_) break;
        if (network_poll(std::chrono::steady_clock::now())) after_poll_slice();
        try {
            handle_events(kPollSliceMs);
        } catch (...) {
            std::string message;
            map_exception(std::current_exception(), message);
            log::error("exception escaped a PJSUA2 callback: " + message);
        }
        after_poll_slice();
    }
}

// ---- Network change (CORE-036) ------------------------------------------------
//
// Sequence (sip-engine.md section 8):
//  0. dg_engine_handle_network_change -> request_network_change(): opens a
//     kNetworkChangeDebounce window (further requests are merged into it).
//  1. run_network_change(): refresh DNS servers; every account cancels its
//     pending retry and resets its back-off; Endpoint::handleIpChange with
//     restartListener (UDP socket re-created, bound address re-published),
//     shutdownTransport (every TCP/TLS connection closed) -- PJSUA then
//     re-registers the accounts it considers registered or temporarily failed
//     (IN_PROGRESS "re-registering after network change").
//  2. finish_network_change() kIpChangeSettle later: every account that wants
//     registration and that PJSUA skipped (permanent failure, never
//     registered) registers now.
//  3. Once an account's registration has an outcome (or at once when it does
//     not register), recover_calls(): every CONFIRMED call of it gets a
//     re-INVITE (kRecoveryReinviteFlags; a held call keeps its hold SDP). One
//     refused because another offer/answer is pending is retried
//     (send_recovery_reinvite / retry_reinvites, bounded).
//  4. Media guard (check_media_watch), armed once the re-INVITE was sent (or
//     its retries are exhausted): a call whose media flowed and that receives
//     neither RTP nor RTCP within kRecoveryMediaTimeout is ended.

Engine::RecoveryTimings Engine::default_recovery_timings() {
    return RecoveryTimings{kNetworkChangeDebounce, kIpChangeSettle,
                           std::chrono::duration_cast<std::chrono::milliseconds>(kRecoveryMediaTimeout)};
}

void Engine::set_recovery_timings_for_testing(std::optional<RecoveryTimings> timings) {
    std::lock_guard<std::mutex> lock(g_timings_mutex);
    g_test_timings = timings;
}

void Engine::request_network_change() {
    DG_ASSERT_ENGINE_THREAD();
    if (presence_) presence_->invalidate_network();
    if (network_change_due_) {
        log::debug("network change: merged into the pending recovery");
        return;
    }
    {
        std::lock_guard<std::mutex> lock(g_timings_mutex);
        recovery_timings_ = g_test_timings.value_or(default_recovery_timings());
    }
    network_change_due_ = std::chrono::steady_clock::now() + recovery_timings_.debounce;
    log::info("network change: recovery in " + std::to_string(recovery_timings_.debounce.count()) + " ms");
}

void Engine::on_transport_disconnected(const void* transport) {
    DG_ASSERT_ENGINE_THREAD();
    if (accounts_) accounts_->on_transport_disconnected(transport);
}

bool Engine::network_poll(std::chrono::steady_clock::time_point now) {
    bool active = false;
    try {
        if (network_settle_due_ && now >= *network_settle_due_) {
            active = true;
            finish_network_change();
        }
        if (network_change_due_ && now >= *network_change_due_) {
            active = true;
            network_change_due_.reset();
            run_network_change();
        }
        if (!reinvite_retry_.empty()) {
            active = true;
            retry_reinvites(now);
        }
        if (!media_watch_.empty() && now >= media_watch_next_) {
            active = true;
            check_media_watch(now);
        }
    } catch (...) {
        active = true;
        std::string message;
        map_exception(std::current_exception(), message);
        log::error("network change recovery failed: " + message);
    }
    return active;
}

void Engine::run_network_change() {
    DG_ASSERT_ENGINE_THREAD();
    if (network_settle_due_) finish_network_change();  // the previous one, first
    ++network_recoveries_;
    log::info("network change: refreshing DNS, restarting transports, re-registering");
    try {
        refresh_dns();  // before re-registering, so the new registrations use the new resolvers
    } catch (const std::exception& ex) {
        log::error(std::string("network change: DNS refresh failed: ") + ex.what());
    }
    if (calls_) calls_->end_unanswered_incoming_for_network_change();
    accounts_->begin_network_change();
    pj::IpChangeParam param;
    param.restartListener = true;                            // re-create the UDP socket, re-publish its address
    param.restartLisDelay = PJSUA_TRANSPORT_RESTART_DELAY_TIME;  // one retry of a failed listener restart
    param.shutdownTransport = true;                          // close every TCP/TLS connection
    try {
        endpoint_->handleIpChange(param);
    } catch (const pj::Error& e) {
        log::error("network change: handleIpChange failed: " + e.reason);
    }
    network_settle_due_ = std::chrono::steady_clock::now() + recovery_timings_.settle;
}

void Engine::finish_network_change() {
    DG_ASSERT_ENGINE_THREAD();
    network_settle_due_.reset();
    accounts_->finish_network_change();
}

namespace {
int audio_index(const pjsua_call_info& ci) {
    for (unsigned i = 0; i < ci.media_cnt; ++i) {
        if (ci.media[i].type == PJMEDIA_TYPE_AUDIO) return static_cast<int>(i);
    }
    return -1;
}

// Packets of the call's audio stream received so far (S4): RTP packets, and
// RTCP reports (SR/RR) about our stream -- PJMEDIA counts every received report
// block in rtcp.tx.update_cnt. A peer with silence suppression (VAD, comfort
// noise) may send no RTP for long, but keeps sending RTCP (RFC 3550 6.2).
struct MediaCounters {
    uint64_t rtp = 0;
    uint64_t rtcp = 0;
};

bool media_received(int slot, int med_idx, MediaCounters& out) {
    pjsua_stream_stat stat;
    if (med_idx < 0 || pjsua_call_get_stream_stat(slot, static_cast<unsigned>(med_idx), &stat) != PJ_SUCCESS) {
        return false;
    }
    out.rtp = stat.rtcp.rx.pkt;
    out.rtcp = stat.rtcp.tx.update_cnt;
    return true;
}

std::string sip_call_id_of(const pjsua_call_info& ci) {
    return std::string(ci.call_id.ptr, static_cast<std::size_t>(ci.call_id.slen));
}

// pjsua_call_reinvite2 statuses that mean "another offer/answer is in
// progress" (S5): a pending re-INVITE or UPDATE (ours, e.g. an automatic hold,
// or the peer's), media being updated, or the SDP negotiator not idle.
bool reinvite_busy(pj_status_t st) {
    return st == PJ_EINVALIDOP || st == PJ_EBUSY || st == PJ_EPENDING || st == PJMEDIA_SDPNEG_EINSTATE;
}
} // namespace

void Engine::recover_calls(int pjsua_account_id) {
    DG_ASSERT_ENGINE_THREAD();
    if (!calls_ || pjsua_get_state() != PJSUA_STATE_RUNNING) return;
    pjsua_call_id ids[PJSUA_MAX_CALLS];
    unsigned count = PJSUA_MAX_CALLS;
    if (pjsua_enum_calls(ids, &count) != PJ_SUCCESS) return;
    const auto now = std::chrono::steady_clock::now();
    for (unsigned i = 0; i < count; ++i) {
        pjsua_call_info ci;
        if (pjsua_call_get_info(ids[i], &ci) != PJ_SUCCESS) continue;
        // Calls still being set up are left to their own transactions.
        if (ci.acc_id != pjsua_account_id || ci.state != PJSIP_INV_STATE_CONFIRMED) continue;
        // A newer recovery replaces whatever an older one left for this call.
        std::erase_if(reinvite_retry_, [&](const ReinviteRetry& r) { return r.slot == ids[i]; });
        std::erase_if(media_watch_, [&](const MediaWatch& m) { return m.slot == ids[i]; });
        send_recovery_reinvite(ids[i], sip_call_id_of(ci), 1, now);
    }
}

// One recovery re-INVITE attempt (`attempt` counts from 1). Sent: the media
// guard is armed if the call's media flows. Refused because another
// offer/answer is pending: retried kReinviteRetryDelay later, at most
// kReinviteMaxAttempts attempts. Retries exhausted, or refused for another
// reason: the guard is armed anyway (if media flowed), so a call that could
// not be moved to the new address and receives nothing ends with 408 instead
// of staying silent; one whose media still arrives keeps going.
void Engine::send_recovery_reinvite(int slot, const std::string& sip_call_id, unsigned attempt,
                                    std::chrono::steady_clock::time_point now) {
    DG_ASSERT_ENGINE_THREAD();
    pjsua_call_info ci;
    if (!pjsua_call_is_active(slot) || pjsua_call_get_info(slot, &ci) != PJ_SUCCESS ||
        sip_call_id_of(ci) != sip_call_id || ci.state != PJSIP_INV_STATE_CONFIRMED) {
        return;  // ended meanwhile (or the slot belongs to another call now)
    }
    const int med = audio_index(ci);
    MediaCounters counters;
    media_received(slot, med, counters);
    pjsua_call_setting opt = ci.setting;
    opt.flag = kRecoveryReinviteFlags;
    const pj_status_t st = pjsua_call_reinvite2(slot, &opt, nullptr);
    if (st == PJ_SUCCESS) {
        log::info("network change: re-INVITE sent for PJSUA call " + std::to_string(slot) +
                  (attempt > 1 ? " (attempt " + std::to_string(attempt) + ")" : std::string()));
    } else if (reinvite_busy(st) && attempt < kReinviteMaxAttempts) {
        log::info("network change: re-INVITE for PJSUA call " + std::to_string(slot) +
                  " deferred, another offer/answer is pending (pj_status " + std::to_string(st) + "); retry " +
                  std::to_string(attempt + 1) + " of " + std::to_string(kReinviteMaxAttempts) + " in " +
                  std::to_string(kReinviteRetryDelay.count()) + " ms");
        reinvite_retry_.push_back(ReinviteRetry{slot, sip_call_id, attempt + 1, now + kReinviteRetryDelay});
        return;  // no media guard before the re-INVITE has gone out
    } else {
        log::warn("network change: re-INVITE for PJSUA call " + std::to_string(slot) + " not sent (pj_status " +
                  std::to_string(st) + ", attempt " + std::to_string(attempt) +
                  "); the media guard decides whether the call survives");
    }
    // Held or without media: nothing to expect. The call's state after the
    // attempt (a pending hold may have completed meanwhile) decides.
    const bool flowing = med >= 0 && ci.media[med].status == PJSUA_CALL_MEDIA_ACTIVE;
    if (!flowing) return;
    MediaWatch w;
    w.slot = slot;
    w.sip_call_id = sip_call_id;
    w.last_rx = counters.rtp;
    w.last_rtcp = counters.rtcp;
    w.deadline = now + recovery_timings_.media_timeout;
    std::erase_if(media_watch_, [&](const MediaWatch& m) { return m.slot == w.slot; });
    media_watch_.push_back(std::move(w));
    media_watch_next_ = now + kMediaWatchPoll;
}

void Engine::retry_reinvites(std::chrono::steady_clock::time_point now) {
    DG_ASSERT_ENGINE_THREAD();
    std::vector<ReinviteRetry> due;
    for (auto it = reinvite_retry_.begin(); it != reinvite_retry_.end();) {
        if (now >= it->due) {
            due.push_back(std::move(*it));
            it = reinvite_retry_.erase(it);
        } else {
            ++it;
        }
    }
    for (const ReinviteRetry& r : due) send_recovery_reinvite(r.slot, r.sip_call_id, r.attempt, now);
}

void Engine::check_media_watch(std::chrono::steady_clock::time_point now) {
    DG_ASSERT_ENGINE_THREAD();
    media_watch_next_ = now + kMediaWatchPoll;
    std::vector<MediaWatch> keep;
    for (MediaWatch& w : media_watch_) {
        pjsua_call_info ci;
        if (!pjsua_call_is_active(w.slot) || pjsua_call_get_info(w.slot, &ci) != PJ_SUCCESS ||
            std::string(ci.call_id.ptr, static_cast<std::size_t>(ci.call_id.slen)) != w.sip_call_id ||
            ci.state != PJSIP_INV_STATE_CONFIRMED) {
            continue;  // ended (or no longer ours to judge)
        }
        const int med = audio_index(ci);
        if (med >= 0 && (ci.media[med].status == PJSUA_CALL_MEDIA_LOCAL_HOLD ||
                         ci.media[med].status == PJSUA_CALL_MEDIA_REMOTE_HOLD)) {
            continue;  // held meanwhile: silence is legitimate
        }
        MediaCounters counters;
        if (media_received(w.slot, med, counters)) {
            if (counters.rtp > w.last_rx) {
                log::info("network change: media of PJSUA call " + std::to_string(w.slot) + " flows again");
                continue;
            }
            if (counters.rtcp > w.last_rtcp) {
                // S4: the peer is alive and reports on our stream but sends no
                // RTP (silence suppression): not a lost call.
                log::info("network change: RTCP from the peer of PJSUA call " + std::to_string(w.slot) +
                          " (no RTP: silence suppression?); the call is kept");
                continue;
            }
            // Lower: the stream was re-created by the re-INVITE.
            w.last_rx = counters.rtp;
            w.last_rtcp = counters.rtcp;
        }
        if (now < w.deadline) {
            keep.push_back(std::move(w));
            continue;
        }
        log::warn("network change: neither RTP nor RTCP on PJSUA call " + std::to_string(w.slot) + " within " +
                  std::to_string(recovery_timings_.media_timeout.count()) + " ms of its re-INVITE; ending it");
        if (!calls_ || !calls_->end_with_reason(w.slot, PJSIP_SC_REQUEST_TIMEOUT, kMediaLostReason)) {
            pjsua_call_hangup(w.slot, 0, nullptr, nullptr);
        }
    }
    media_watch_ = std::move(keep);
}

bool Engine::run_commands() {
    auto batch = commands_.take_all();
    for (Command* cmd : batch) {
        if (!cmd->task) {
            std::unique_ptr<Command> owned(cmd);
            try {
                owned->async_task();
            } catch (...) {
                std::string message;
                map_exception(std::current_exception(), message);
                log::error("posted engine task failed: " + message);
            }
            continue;
        }
        cmd->status = execute(*cmd->task, cmd->error);
        cmd->done.set_value();  // cmd may be destroyed from here on
    }
    return !batch.empty();
}

// Runs on the engine thread outside every PJSUA2 callback: the safe point
// where ended pj::Call objects are deleted (see call_manager.hpp).
void Engine::after_poll_slice() noexcept {
    if (calls_) calls_->reap();
    if (accounts_) accounts_->reap_rejections();
    drain_history();
}

void Engine::restore_pjsip_globals() noexcept {
    if (!saved_globals_) return;
    pjsip_cfg()->endpt.keep_inv_after_tsx_timeout = saved_globals_->keep_inv_after_tsx_timeout;
    pjsip_cfg()->tcp.keep_alive_interval = saved_globals_->tcp_keep_alive_interval;
    pjsip_cfg()->tls.keep_alive_interval = saved_globals_->tls_keep_alive_interval;
    saved_globals_.reset();
}

void Engine::shutdown_endpoint() noexcept {
    if (presence_) { presence_->destroy_all(); presence_.reset(); }
    network_change_due_.reset();
    network_settle_due_.reset();
    media_watch_.clear();
    reinvite_retry_.clear();
    if (!endpoint_) {
        restore_pjsip_globals();
        return;
    }
    try {
        if (pjsua_get_state() == PJSUA_STATE_RUNNING) {
            if (calls_) calls_->hangup_all();  // queues DG_CALL_ENDED for every core call
            endpoint_->hangupAllCalls();       // anything PJSUA still holds (e.g. unanswered rejects)
            const auto deadline = std::chrono::steady_clock::now() + kShutdownCallWait;
            while (pjsua_call_get_count() > 0 && std::chrono::steady_clock::now() < deadline) {
                handle_events(kPollSliceMs);
            }
        }
        if (accounts_) accounts_->unregister_all(kShutdownCallWait);
    } catch (...) {
        const std::string message = exception_text();
        log::safe::error({"error while hanging up calls / unregistering during shutdown: ", message});
    }
    if (calls_) {
        calls_->destroy_all();  // pj::Call objects go before their accounts and before libDestroy
        calls_.reset();
    }
    if (accounts_) {
        accounts_->destroy_all();  // before libDestroy: PJSUA2 accounts must not outlive the library
        accounts_.reset();
    }
    // Lookups still running on helper threads are abandoned; PJSIP gets
    // PJ_ECANCELLED for them while it still exists (CORE-041).
    if (resolver_) {
        resolver_->close();
        resolver_.reset();
    }
    // CORE-038: the sound device worker must be gone before PJMEDIA is. If an
    // open is still blocked in the OS after SoundDevice::kShutdownWait, the
    // library is left alive (leaked) for the worker to finish on; see dringg.h.
    audio_quiet_ = true;
    if (audio_devices_) {
        audio_quiet_ = audio_devices_->shutdown();
        audio_devices_.reset();
    }
    waker_.close();
    if (audio_quiet_) {
        try {
            source::uninstall(pjsua_get_pjsip_endpt());
            endpoint_->libDestroy();
        } catch (...) {
            const std::string message = exception_text();
            log::safe::error({"libDestroy failed: ", message});
        }
        endpoint_.reset();
    } else {
        pjsua_set_no_snd_dev();  // stop the bridge clock; nothing is left to clock
        log::error("engine stopped WITHOUT releasing PJSIP: a sound device open is still blocked; "
                   "no new engine can be created in this process");
        (void)endpoint_.release();  // intentionally leaked, see above
    }
    // The last call events (hang-ups above) become history rows; rows kept
    // for a locked database get one last, longer attempt, and any pending
    // WAL truncation after deletes is flushed before closing the database.
    drain_history();
    if (persistence_) {
        persistence_->recorder().flush_at_shutdown();
        persistence_->history().flush_checkpoint_at_shutdown();
    }
    history_checkpoint_at_.reset();
    history_events_.clear();
    persistence_.reset();  // after the last call ended (history rows) and PJSIP is gone
    g_next_tp_state_cb = nullptr;  // the transport manager is gone
    // REVIEW-001: PJSUA's handleIpChange sets keep_inv_after_tsx_timeout and
    // only resets it from a timer ~32 s later; that timer died with
    // libDestroy. Without this the next engine would keep calls whose
    // requests time out.
    restore_pjsip_globals();
    // PJSUA's writer is gone; keep PJLIB away from the console until the next start.
    pj_log_set_log_func(&log::pj_log_func);
    pj_log_set_level(0);
    log::debug("engine stopped");
}

void Engine::fail_pending_commands() {
    for (Command* cmd : commands_.close_and_take_all()) {
        if (!cmd->task) {
            delete cmd;  // post_task() after shutdown began: dropped
            continue;
        }
        cmd->status = DG_ERR_INVALID_STATE;
        cmd->error = "engine stopped";
        cmd->done.set_value();
    }
}

} // namespace dringg
