#include "engine.hpp"

#include "account_manager.hpp"
#include "audio_devices.hpp"
#include "call_manager.hpp"
#include "error.hpp"
#include "log.hpp"
#include "storage/persistence.hpp"

#include <pjsua2.hpp>

#include <chrono>
#include <cstdio>
#include <cstdlib>
#include <cstring>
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
pjsip_tp_state_callback g_next_tp_state_cb = nullptr;

void guarded_tp_state_cb(pjsip_transport* tp, pjsip_transport_state state, const pjsip_transport_state_info* info) {
    if (!g_next_tp_state_cb) return;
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

std::string describe(pj::Endpoint& ep, pj::TransportId id, const char* kind) {
    pj::TransportInfo info = ep.transportGetInfo(id);
    return std::string(kind) + " " + info.localName;
}

} // namespace

namespace detail {
void engine_thread_violation(const char* file, int line) {
    std::fprintf(stderr, "dringg: DG_ASSERT_ENGINE_THREAD failed at %s:%d\n", file, line);
    std::abort();
}
} // namespace detail

Engine::Engine(EngineConfig config)
    : config_(std::move(config)), events_(config_.on_event, config_.event_user_data) {}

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

// Call history is derived from the event stream (call_history.hpp). Events are
// posted on the engine thread; if one ever is not, the recorder runs there anyway.
void Engine::observe_event(Event event) {
    if (current() == this) {
        if (persistence_) persistence_->recorder().on_event(event);
    } else {
        post_task([this, ev = std::move(event)] {
            if (persistence_) persistence_->recorder().on_event(ev);
        });
    }
}

bool Engine::post_event(Event event) {
    // The recorder sees call events right after they are queued, so the
    // DG_EVENT_HISTORY_CHANGED it raises follows the ENDED event that caused it.
    std::optional<Event> observed;
    if (!config_.db_path.empty() && (event.type == DG_EVENT_CALL_STATE || event.type == DG_EVENT_CALL_MEDIA)) {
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

void Engine::stop() {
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
        status = map_exception(std::current_exception(), error);
        log::error("engine command failed: " + error);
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
    std::string dns_source = "dns_servers";
    std::vector<dns::Server> dns = config_.dns_servers ? *config_.dns_servers : dns::discover_system(dns_source);
    for (const auto& s : dns) ep_cfg.uaConfig.nameserver.push_back(s.ip);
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
    if (!dns.empty()) {
        install_dns(dns);
        log::info("DNS: asynchronous resolver with " + dns::describe(dns) + " (from " + dns_source + ")");
    } else {
        log::warn("DNS: no name server known (" + dns_source +
                  "); host names are resolved with a BLOCKING getaddrinfo on the engine thread and SRV is "
                  "not used. Pass dg_engine_config.dns_servers.");
    }

    if (config_.null_audio) endpoint_->audDevManager().setNullDev();

    pj::TransportConfig udp;
    udp.port = config_.udp_port;
    pj::TransportId udp_id = endpoint_->transportCreate(PJSIP_TRANSPORT_UDP, udp);
    pj::TransportConfig tcp;
    tcp.port = config_.tcp_port;
    pj::TransportId tcp_id = endpoint_->transportCreate(PJSIP_TRANSPORT_TCP, tcp);
    tcp_transport_id_ = tcp_id;
    std::string listening = describe(*endpoint_, udp_id, "udp") + ", " + describe(*endpoint_, tcp_id, "tcp");
    if (config_.enable_tls) {
        pj::TransportConfig tls;
        tls.port = config_.tls_port;
        // Trust anchors (CORE-013): one in-memory PEM bundle. Only one of PJSIP's
        // CA inputs takes effect per transport, so the bundle already combines
        // the system store and tls_ca_file (see trust_store.hpp).
        if (!config_.tls_ca_pem.empty()) {
            tls.tlsConfig.CaBuf = config_.tls_ca_pem;
            log::info("TLS: " + std::to_string(config_.tls_ca_count) + " trust anchors (" + config_.tls_ca_source + ")");
        }
        // Chain verification (OpenSSL) and host-name matching (PJSIP compares the
        // URI host against the certificate SAN/CN) both take effect through this flag.
        tls.tlsConfig.verifyServer = !config_.tls_insecure_skip_verify;
        // TLS 1.2 and 1.3 only; PJSIP's default would also allow 1.0/1.1.
        tls.tlsConfig.proto = PJ_SSL_SOCK_PROTO_TLS1_2 | PJ_SSL_SOCK_PROTO_TLS1_3;
        if (config_.tls_insecure_skip_verify) {
            log::warn("TLS server certificate verification is DISABLED (tls_insecure_skip_verify)");
        }
        pj::TransportId tls_id = endpoint_->transportCreate(PJSIP_TRANSPORT_TLS, tls);
        tls_transport_id_ = tls_id;
        listening += ", " + describe(*endpoint_, tls_id, "tls");
        install_tp_state_guard();  // after the last transportCreate
    }

    endpoint_->libStart();
    accounts_ = std::make_unique<AccountManager>(*this);
    calls_ = std::make_unique<CallManager>(*this);
    audio_devices_ = std::make_unique<AudioDevices>(*this);
    log::info("engine started (" + listening + ")");
}

void Engine::install_dns(const std::vector<dns::Server>& servers) {
    DG_ASSERT_ENGINE_THREAD();
    pjsip_endpoint* endpt = pjsua_get_pjsip_endpt();
    pj_dns_resolver* resolver = pjsip_endpt_get_resolver(endpt);
    if (!resolver) {
        // No resolver yet (none was known at start): create one; the SIP
        // endpoint owns and destroys it.
        pj_status_t st = pjsip_endpt_create_resolver(endpt, &resolver);
        if (st == PJ_SUCCESS) st = pjsip_endpt_set_resolver(endpt, resolver);
        if (st != PJ_SUCCESS) throw std::runtime_error("cannot create the DNS resolver (" + std::to_string(st) + ")");
    }
    std::vector<pj_str_t> names;
    std::vector<pj_uint16_t> ports;
    for (const auto& s : servers) {
        names.push_back(pj_str(const_cast<char*>(s.ip.c_str())));  // copied into socket addresses
        ports.push_back(s.port);
    }
    const pj_status_t st =
        pj_dns_resolver_set_ns(resolver, static_cast<unsigned>(names.size()), names.data(), ports.data());
    if (st != PJ_SUCCESS) throw std::runtime_error("cannot set the DNS servers (" + std::to_string(st) + ")");
    dns_active_ = servers;
    install_hosts();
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
    std::string source;
    const std::vector<dns::HostEntry> hosts = dns::load_hosts(source);
    for (const auto& h : hosts) {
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
            } else if (h.v4.empty()) {
                // IPv6 addresses only for names without IPv4 ones: the engine's
                // transports are IPv4 only (sip-engine.md S-1), and PJSIP would
                // fail over from a refused IPv4 address (e.g. a TLS verification
                // failure) to "::1" and report "unsuitable transport" instead.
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
    log::debug("DNS: " + std::to_string(hosts.size()) + " host names from " + source);
}

void Engine::refresh_dns() {
    DG_ASSERT_ENGINE_THREAD();
    if (config_.dns_servers) {  // explicit list: kept as configured
        install_hosts();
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
        run_commands();
        after_poll_slice();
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
        try {
            endpoint_->libHandleEvents(kPollSliceMs);
        } catch (...) {
            std::string message;
            map_exception(std::current_exception(), message);
            log::error("exception escaped a PJSUA2 callback: " + message);
        }
        after_poll_slice();
    }
}

void Engine::run_commands() {
    for (Command* cmd : commands_.take_all()) {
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
}

// Runs on the engine thread outside every PJSUA2 callback: the safe point
// where ended pj::Call objects are deleted (see call_manager.hpp).
void Engine::after_poll_slice() noexcept {
    if (calls_) calls_->reap();
}

void Engine::shutdown_endpoint() noexcept {
    if (!endpoint_) return;
    try {
        if (pjsua_get_state() == PJSUA_STATE_RUNNING) {
            if (calls_) calls_->hangup_all();  // queues DG_CALL_ENDED for every core call
            endpoint_->hangupAllCalls();       // anything PJSUA still holds (e.g. unanswered rejects)
            const auto deadline = std::chrono::steady_clock::now() + kShutdownCallWait;
            while (pjsua_call_get_count() > 0 && std::chrono::steady_clock::now() < deadline) {
                endpoint_->libHandleEvents(kPollSliceMs);
            }
        }
        if (accounts_) accounts_->unregister_all(kShutdownCallWait);
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::error("error while hanging up calls / unregistering during shutdown: " + message);
    }
    if (calls_) {
        calls_->destroy_all();  // pj::Call objects go before their accounts and before libDestroy
        calls_.reset();
    }
    if (accounts_) {
        accounts_->destroy_all();  // before libDestroy: PJSUA2 accounts must not outlive the library
        accounts_.reset();
    }
    audio_devices_.reset();
    waker_.close();
    try {
        endpoint_->libDestroy();
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::error("libDestroy failed: " + message);
    }
    endpoint_.reset();
    persistence_.reset();  // after the last call ended (history rows) and PJSIP is gone
    g_next_tp_state_cb = nullptr;  // the transport manager is gone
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
