#include "account_manager.hpp"

#include "api.hpp"
#include "error.hpp"
#include "log.hpp"
#include "secure_zero.hpp"
#include "validate.hpp"

#include <pjsua2.hpp>

#include <algorithm>
#include <cctype>
#include <optional>
#include <string_view>
#include <vector>

namespace dringg {

namespace {

constexpr unsigned kDefaultRegExpirySec = 300;
constexpr unsigned kPollSliceMs = 10;
constexpr const char* kReasonRegistering = "registering";
constexpr const char* kReasonNetworkChange = "re-registering after network change";
constexpr const char* kReasonTransportLost = "connection to the registrar lost";

// RFC 3261 quoted-string: escape backslash and double quote.
std::string quote_display_name(std::string_view name) {
    std::string out = "\"";
    for (char c : name) {
        if (c == '"' || c == '\\') out += '\\';
        out += c;
    }
    out += '"';
    return out;
}

const char* transport_param(int32_t t) {
    switch (t) {
        case DG_TRANSPORT_TCP: return ";transport=tcp";
        case DG_TRANSPORT_TLS: return ";transport=tls";
        default: return "";
    }
}

const char* transport_name(int32_t t) {
    switch (t) {
        case DG_TRANSPORT_TCP: return "tcp";
        case DG_TRANSPORT_TLS: return "tls";
        default: return "udp";
    }
}

// Scrubs every credential copy inside a PJSUA2 config.
void wipe(pj::AccountConfig& cfg) noexcept {
    for (auto& cred : cfg.sipConfig.authCreds) secure_clear(cred.data);
}

struct ConfigWipeGuard {
    pj::AccountConfig& cfg;
    ~ConfigWipeGuard() { wipe(cfg); }
};

pj::AccountConfig build_pj_config(const dg_account_config& c, int transport_id) {
    const int32_t transport = abi_enum_value(c.transport);
    const std::string user = c.username;
    const std::string domain = c.domain;
    const std::string display = c.display_name ? c.display_name : "";

    pj::AccountConfig cfg;
    cfg.idUri = (display.empty() ? std::string("<") : quote_display_name(display) + " <") + "sip:" + user + "@" +
                domain + ">";
    cfg.regConfig.registrarUri = "sip:" + domain + transport_param(transport);
    cfg.regConfig.registerOnAdd = false;  // started explicitly so events are ordered
    cfg.regConfig.timeoutSec = c.reg_expiry_sec ? c.reg_expiry_sec : kDefaultRegExpirySec;
    // PJSUA's own automatic re-registration is OFF (retryIntervalSec 0 makes
    // schedule_reregistration() a no-op, both after a failed REGISTER and
    // after a transport disconnect): the core's retry policy (retry_policy.hpp)
    // is the only thing that retries, so the two can never double-fire.
    cfg.regConfig.retryIntervalSec = 0;
    cfg.regConfig.firstRetryIntervalSec = 0;
    cfg.regConfig.randomRetryIntervalSec = 0;

    if (c.password && *c.password) {
        pj::AuthCredInfo cred;
        cred.scheme = "digest";
        cred.realm = "*";
        cred.username = (c.auth_username && *c.auth_username) ? c.auth_username : c.username;
        cred.dataType = PJSIP_CRED_DATA_PLAIN_PASSWD;
        cred.data = c.password;
        cfg.sipConfig.authCreds.push_back(std::move(cred));
    }
    if (c.outbound_proxy && *c.outbound_proxy) {
        cfg.sipConfig.proxies.push_back(std::string("sip:") + c.outbound_proxy + transport_param(transport) + ";lr");
    }

    switch (abi_enum_value(c.srtp)) {
        case DG_SRTP_OPTIONAL: cfg.mediaConfig.srtpUse = PJMEDIA_SRTP_OPTIONAL; break;
        case DG_SRTP_MANDATORY: cfg.mediaConfig.srtpUse = PJMEDIA_SRTP_MANDATORY; break;
        default: cfg.mediaConfig.srtpUse = PJMEDIA_SRTP_DISABLED; break;
    }
    // SDES keys travel in the SDP: required over TLS for TLS accounts. Non-TLS
    // accounts only get here with srtp disabled or the explicit opt-in
    // (validate_account_config enforces that).
    cfg.mediaConfig.srtpSecureSignaling = transport == DG_TRANSPORT_TLS ? 1 : 0;
    // Bind TCP/TLS accounts to their transport: every request, including calls
    // to a full "sip:" URI without ;transport=, then goes over that transport
    // (PJSIP resolves the destination with the selector's transport type and
    // refuses an explicit conflicting ;transport=). UDP accounts stay unbound:
    // binding them would forbid PJSIP's RFC 3261 switch to TCP for requests
    // above the UDP MTU limit and ;transport=tcp/tls URIs, and cleartext UDP is
    // what a UDP account asked for anyway.
    if (transport != DG_TRANSPORT_UDP) cfg.sipConfig.transportId = transport_id;

    // NAT: honour rport / received, rewrite Contact and Via from the registrar's view.
    cfg.natConfig.contactRewriteUse = 1;
    cfg.natConfig.viaRewriteUse = 1;
    // Keep-alive (S-3): CRLF to the registrar every 15 s (randomised down to
    // -20 % by PJSUA) after a successful UDP registration. TCP/TLS keep-alive
    // is transport-wide (engine.cpp, kTcpKeepAliveSec).
    cfg.natConfig.udpKaIntervalSec = kUdpKeepAliveSec;

    // Network change (sip-engine.md section 8): PJSUA shuts down the account's
    // TCP/TLS registration transport and re-registers; calls are neither hung
    // up nor re-INVITEd by PJSUA -- the engine re-INVITEs them itself once the
    // account's registration outcome is known (Engine::recover_calls), so
    // accounts PJSUA skips (no registration, permanent failure) and failed
    // re-registrations are covered as well.
    cfg.ipChangeConfig.shutdownTp = true;
    cfg.ipChangeConfig.hangupCalls = false;
    cfg.ipChangeConfig.reinviteFlags = 0;
    return cfg;
}

} // namespace

// The checks themselves live in validate.hpp (shared with dg_saved_account_put).
dg_status validate_account_config(const dg_account_config& c) {
    validation::AccountFields f;
    f.username = c.username;
    f.domain = c.domain;
    f.auth_username = c.auth_username;
    f.outbound_proxy = c.outbound_proxy;
    f.display_name = c.display_name;
    f.password = c.password;
    f.transport = abi_enum_value(c.transport);
    f.srtp = abi_enum_value(c.srtp);
    f.srtp_allow_insecure_signaling = c.srtp_allow_insecure_signaling;
    f.reg_expiry_sec = c.reg_expiry_sec;
    if (dg_status s = validation::validate_account_fields(f); s != DG_OK) return s;
    std::string ignored;
    if (c.uuid && *c.uuid && !validation::normalize_uuid(c.uuid, ignored)) {
        return fail(DG_ERR_INVALID_ARG, "uuid must be 8-4-4-4-12 hexadecimal digits");
    }
    return DG_OK;
}

// ---- SipAccount -------------------------------------------------------------

class SipAccount final : public pj::Account {
public:
    SipAccount(Engine& engine, AccountManager& manager, dg_account_id id)
        : engine_(engine), manager_(manager), id_(id), backoff_(retry::active_params()) {
        pj_timer_entry_init(&retry_timer_, 0, this, &SipAccount::retry_timer_cb);
    }
    ~SipAccount() override {
        cancel_retry();
        shutdown();
    }

    dg_account_id id() const { return id_; }
    dg_reg_state state() const { return last_state_; }
    bool settled() const { return last_state_ != DG_REG_REGISTERED && last_state_ != DG_REG_IN_PROGRESS; }

    // Events are held back (not posted) between begin_buffering() and
    // commit_buffer()/discard_buffer(): dg_account_add must not emit events
    // for an id it ends up not returning.
    void begin_buffering() { buffering_ = true; }
    void commit_buffer() {
        buffering_ = false;
        for (Event& ev : buffered_) engine_.post_event(std::move(ev));
        buffered_.clear();
    }
    void discard_buffer() {
        buffering_ = false;
        buffered_.clear();
    }

    // The user wants to be registered. If an unregistration is still in
    // flight, the registration is re-issued once it completes.
    void want_registration() { want_registered_ = true; }

    // dg_account_add / dg_account_set_registered(1): a user request starts the
    // back-off from its first step again and replaces a pending retry.
    void user_register() {
        backoff_.reset();
        start_registration();
    }

    // Starts a registration attempt: IN_PROGRESS first, then the REGISTER.
    void start_registration(const char* reason = kReasonRegistering) {
        want_registered_ = true;
        cancel_retry();
        if (last_state_ != DG_REG_IN_PROGRESS) emit(DG_REG_IN_PROGRESS, 0, reason);  // no IN_PROGRESS twice
        try {
            setRegistration(true);
        } catch (const pj::Error& e) {
            emit(DG_REG_FAILED, 0, e.reason);
            throw;
        }
    }

    void stop_registration() {
        want_registered_ = false;
        cancel_retry();
        const bool active = last_state_ == DG_REG_REGISTERED || last_state_ == DG_REG_IN_PROGRESS;
        if (last_state_ == DG_REG_NONE) return;
        try {
            setRegistration(false);
            unregister_pending_ = true;
        } catch (const pj::Error& e) {
            // IN_PROGRESS: the registration transaction is busy; onRegState
            // unregisters as soon as it completes. FAILED: nothing to undo.
            if (!active || last_state_ == DG_REG_IN_PROGRESS) {
                log::debug("account " + std::to_string(id_) + ": unregister not sent: " + e.reason);
            } else {
                throw;
            }
        }
        if (!active) emit(DG_REG_NONE, 0, "unregistered");
    }

    // Stops all events from this account and deletes it in PJSUA.
    void detach_and_shutdown() {
        muted_ = true;
        want_registered_ = false;
        unregister_pending_ = false;
        cancel_retry();
        shutdown();  // PJSUA sends a best-effort unregister REGISTER
    }

    void emit_final_none() {
        muted_ = false;
        if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, 0, "account removed");
        muted_ = true;
    }

    void mute() { muted_ = true; }

    void cancel_retry() noexcept {
        if (!retry_scheduled_) return;
        pjsua_cancel_timer(&retry_timer_);
        retry_scheduled_ = false;
    }

    // ---- network change (AccountManager::begin/finish_network_change) ----

    void begin_network_change() {
        cancel_retry();
        backoff_.reset();
        pj_started_ = false;
        recovering_ = !muted_;
    }

    // handleIpChange has settled; PJSUA may or may not have re-registered us.
    void finish_network_change() {
        if (muted_ || pj_started_) return;  // PJSUA's REGISTER is running; onRegState settles
        if (!want_registered_) {
            settle_recovery();
            return;
        }
        try {
            start_registration(kReasonNetworkChange);
        } catch (const pj::Error&) {
            schedule_after_failure(0, std::nullopt);  // start_registration emitted FAILED
            settle_recovery();
        }
    }

    void on_transport_disconnected(const void* transport) {
        if (!transport || reg_transport_ != transport) return;
        reg_transport_ = nullptr;
        if (manager_.in_network_change_ || !want_registered_ || muted_ || last_state_ != DG_REG_REGISTERED) return;
        log::info("account " + std::to_string(id_) + ": registration transport disconnected");
        fail(0, kReasonTransportLost, std::nullopt);
    }

    // ---- PJSUA2 callbacks ----

    void onRegStarted(pj::OnRegStartedParam& prm) override {
        guard_callback("onRegStarted", [&] {
            if (!prm.renew) return;  // an unregistration: reported by onRegState
            if (manager_.in_network_change_) {
                // PJSUA re-registers this account because of the network change.
                pj_started_ = true;
                if (!want_registered_) {
                    // The user had unregistered it; PJSUA re-registers whatever
                    // it last registered successfully. Undone in onRegState.
                    unwanted_ = true;
                    return;
                }
                cancel_retry();
                if (last_state_ != DG_REG_IN_PROGRESS) emit(DG_REG_IN_PROGRESS, 0, kReasonNetworkChange);
                return;
            }
            if (unwanted_) return;
            // A refresh of a healthy registration is not news, and an attempt
            // start_registration() already announced is not announced twice.
            if (last_state_ != DG_REG_REGISTERED && last_state_ != DG_REG_IN_PROGRESS) {
                emit(DG_REG_IN_PROGRESS, 0, kReasonRegistering);
            }
        });
    }

    void onRegState(pj::OnRegStateParam& prm) override {
        guard_callback("onRegState", [&] {
            const int code = static_cast<int>(prm.code);
            const bool ok = prm.status == PJ_SUCCESS && code / 100 == 2;
            const auto* rdata = static_cast<const pjsip_rx_data*>(prm.rdata.pjRxData);
            // The answer to an unregistration we sent. If the user asked to
            // register again in the meantime, do so now (REVIEW-001 R8).
            const bool unregister_done = unregister_pending_ && !(ok && prm.expiration > 0);
            if (unregister_done) unregister_pending_ = false;
            if (unwanted_) {
                // Outcome of PJSUA's network-change re-registration of an
                // account the user had unregistered: take it back, no events.
                unwanted_ = false;
                if (ok && prm.expiration > 0) {
                    try {
                        setRegistration(false);
                        unregister_pending_ = true;
                    } catch (const pj::Error& e) {
                        log::warn("account " + std::to_string(id_) + ": undoing re-registration failed: " + e.reason);
                    }
                }
                settle_recovery();
                return;
            }
            if (ok && prm.expiration > 0) {
                reg_transport_ = rdata ? rdata->tp_info.transport : nullptr;
                backoff_.reset();
                cancel_retry();
                emit(DG_REG_REGISTERED, code, prm.reason);
                if (!want_registered_) {
                    // The user asked to unregister while this registration was in flight.
                    try {
                        setRegistration(false);
                        unregister_pending_ = true;
                    } catch (const pj::Error& e) {
                        log::warn("account " + std::to_string(id_) + ": deferred unregister failed: " + e.reason);
                    }
                }
                settle_recovery();
            } else if (unregister_done && want_registered_) {
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
                try {
                    start_registration();
                } catch (const pj::Error& e) {
                    log::warn("account " + std::to_string(id_) + ": re-registration failed: " + e.reason);
                }
            } else if (ok) {
                reg_transport_ = nullptr;
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
            } else if (!want_registered_) {
                // Failed unregistration: nothing is registered from our side.
                reg_transport_ = nullptr;
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
                settle_recovery();
            } else {
                reg_transport_ = nullptr;
                std::string reason = prm.reason;
                if (reason.empty()) reason = "registration failed (pj_status " + std::to_string(prm.status) + ")";
                fail(code, reason, retry_after(rdata));
                settle_recovery();
            }
        });
    }

    void onIncomingCall(pj::OnIncomingCallParam& prm) override {
        guard_callback("onIncomingCall", [&] {
            const auto& handler = manager_.incoming_handler();
            if (handler && !muted_) {
                try {
                    handler(id_, prm.callId);
                    return;
                } catch (...) {
                    reject(prm.callId);
                    throw;
                }
            }
            reject(prm.callId);
        });
    }

private:
    static void reject(int call_id) {
        const pj_status_t st = pjsua_call_answer(call_id, 486, nullptr, nullptr);
        if (st != PJ_SUCCESS) log::debug("rejecting call " + std::to_string(call_id) + " failed");
    }

    // Retry-After of a failure response (FR-REG-007), if any.
    static std::optional<std::chrono::seconds> retry_after(const pjsip_rx_data* rdata) {
        if (!rdata || !rdata->msg_info.msg) return std::nullopt;
        const auto* h = static_cast<const pjsip_retry_after_hdr*>(
            pjsip_msg_find_hdr(rdata->msg_info.msg, PJSIP_H_RETRY_AFTER, nullptr));
        if (!h || h->ivalue <= 0) return std::nullopt;
        return std::chrono::seconds(h->ivalue);
    }

    // FAILED with the SIP status, then the retry policy decides.
    void fail(int code, const std::string& reason, std::optional<std::chrono::seconds> retry_after) {
        emit(DG_REG_FAILED, code, reason);
        schedule_after_failure(code, retry_after);
    }

    void schedule_after_failure(int code, std::optional<std::chrono::seconds> retry_after) {
        if (muted_ || !want_registered_ || manager_.shutting_down_) return;
        const retry::Decision d =
            retry::on_failure(backoff_, code, [this] { return manager_.unit_random(); }, retry_after);
        const std::string who =
            "account " + std::to_string(id_) + ": registration failed (" + std::to_string(code) + ")";
        if (!d.retry) {
            log::info(who + "; no automatic retry (credentials rejected or forbidden) until "
                            "dg_account_set_registered(1) or a network change");
            return;
        }
        cancel_retry();
        pj_time_val delay;
        delay.sec = static_cast<long>(d.delay.count() / 1000);
        delay.msec = static_cast<long>(d.delay.count() % 1000);
        if (pjsua_schedule_timer(&retry_timer_, &delay) != PJ_SUCCESS) {
            log::warn(who + "; scheduling the retry failed");
            return;
        }
        retry_scheduled_ = true;
        log::info(who + "; retry " + std::to_string(backoff_.failures()) + " in " +
                  std::to_string(d.delay.count()) + " ms");
    }

    // PJSIP timer heap, engine thread (inside libHandleEvents).
    static void retry_timer_cb(pj_timer_heap_t*, pj_timer_entry* entry) {
        auto* self = static_cast<SipAccount*>(entry->user_data);
        self->retry_scheduled_ = false;
        self->guard_callback("retry timer", [self] { self->retry_now(); });
    }

    void retry_now() {
        if (muted_ || !want_registered_ || manager_.shutting_down_ || last_state_ != DG_REG_FAILED) return;
        try {
            start_registration();
        } catch (const pj::Error&) {
            schedule_after_failure(0, std::nullopt);  // start_registration emitted FAILED
        }
    }

    // The network-change registration of this account has an outcome (or the
    // account does not register): its calls can be re-INVITEd now.
    void settle_recovery() {
        if (!recovering_) return;
        recovering_ = false;
        manager_.notify_recovered(getId());
    }

    template <class Fn>
    void guard_callback(const char* what, Fn&& fn) noexcept {
        try {
            fn();
        } catch (...) {
            std::string message;
            map_exception(std::current_exception(), message);
            log::error(std::string(what) + " failed for account " + std::to_string(id_) + ": " + message);
        }
    }

    // Posts DG_EVENT_REG_STATE unless identical to the last one emitted.
    void emit(dg_reg_state state, int code, const std::string& reason) {
        if (muted_) return;
        if (state == last_state_ && code == last_code_ && reason == last_reason_) return;
        last_state_ = state;
        last_code_ = code;
        last_reason_ = reason;
        Event ev;
        ev.type = DG_EVENT_REG_STATE;
        ev.account_id = id_;
        ev.reg_state = state;
        ev.sip_status = code;
        ev.reason = reason;
        if (buffering_) {
            buffered_.push_back(std::move(ev));
        } else {
            engine_.post_event(std::move(ev));
        }
    }

    Engine& engine_;
    AccountManager& manager_;
    const dg_account_id id_;
    dg_reg_state last_state_ = DG_REG_NONE;
    int last_code_ = 0;
    std::string last_reason_;
    bool want_registered_ = false;
    bool unregister_pending_ = false;  // an unregister REGISTER was sent and is unanswered
    bool buffering_ = false;
    std::vector<Event> buffered_;
    bool muted_ = false;
    // Retry policy: consecutive transient failures and the pending retry
    // (a PJSIP timer; cancelled before the account goes away).
    retry::Backoff backoff_;
    pj_timer_entry retry_timer_{};
    bool retry_scheduled_ = false;
    // Transport the last successful REGISTER answer arrived on (compared for
    // identity only, never dereferenced): its disconnect ends the registration.
    const void* reg_transport_ = nullptr;
    // Network change: PJSUA started a REGISTER for this account inside
    // handleIpChange / calls wait for this account's registration outcome /
    // PJSUA re-registered an account the user had unregistered.
    bool pj_started_ = false;
    bool recovering_ = false;
    bool unwanted_ = false;
};

// ---- AccountManager -----------------------------------------------------------

AccountManager::AccountManager(Engine& engine) : engine_(engine) {}

AccountManager::~AccountManager() { destroy_all(); }

dg_status AccountManager::add(const dg_account_config& config, dg_account_id& out_id) {
    DG_ASSERT_ENGINE_THREAD();
    out_id = DG_INVALID_ID;
    if (dg_status s = validate_account_config(config); s != DG_OK) return s;
    const int32_t transport = abi_enum_value(config.transport);
    if (transport == DG_TRANSPORT_TLS && !engine_.config().enable_tls) {
        return fail(DG_ERR_INVALID_STATE, "TLS account requires an engine created with enable_tls");
    }
    // PJSUA_MAX_ACC also covers the local accounts PJSUA creates per transport.
    if (accounts_.size() >= kMaxAccounts || pjsua_acc_get_count() >= static_cast<unsigned>(PJSUA_MAX_ACC)) {
        return fail(DG_ERR_LIMIT, "maximum number of accounts reached");
    }

    const dg_account_id id = next_id_++;  // ids are never reused, even if create fails
    auto account = std::make_unique<SipAccount>(engine_, *this, id);
    {
        const int transport_id = transport == DG_TRANSPORT_TLS   ? engine_.tls_transport_id()
                                 : transport == DG_TRANSPORT_TCP ? engine_.tcp_transport_id()
                                                                 : -1;
        pj::AccountConfig pj_cfg = build_pj_config(config, transport_id);
        ConfigWipeGuard guard{pj_cfg};  // PJSIP keeps its own copy; ours is scrubbed here
        try {
            account->create(pj_cfg);
        } catch (const pj::Error& e) {
            account->mute();
            if (e.status == PJ_ETOOMANY) return fail(DG_ERR_LIMIT, "maximum number of accounts reached");
            throw;
        }
    }
    if (config.register_on_add) {
        // Events stay buffered until the id is committed below: if the REGISTER
        // cannot even be started, add() fails and nothing is emitted for `id`.
        account->begin_buffering();
        try {
            account->user_register();
        } catch (...) {
            account->discard_buffer();
            account->mute();
            account->detach_and_shutdown();
            throw;
        }
    }
    SipAccount& added = *account;
    accounts_.emplace(id, std::move(account));
    routes_[id] = AccountRoute{config.domain, transport};
    {
        AccountIdentity identity;  // labels call history rows (CORE-022)
        if (config.uuid && *config.uuid) validation::normalize_uuid(config.uuid, identity.uuid);  // validated
        identity.label = std::string(config.username) + "@" + config.domain;
        identities_[id] = std::move(identity);
    }
    out_id = id;
    added.commit_buffer();
    if (transport != DG_TRANSPORT_TLS && abi_enum_value(config.srtp) != DG_SRTP_DISABLED) {
        log::warn("account " + std::to_string(id) + ": SRTP keys will be exchanged over unencrypted " +
                  transport_name(transport) + " signalling (srtp_allow_insecure_signaling)");
    }
    log::info("account " + std::to_string(id) + " added (domain " + std::string(config.domain) + ", " +
              transport_name(transport) + ")");
    return DG_OK;
}

dg_status AccountManager::remove(dg_account_id id) {
    DG_ASSERT_ENGINE_THREAD();
    auto it = accounts_.find(id);
    if (it == accounts_.end()) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(id));
    // dg_account_remove promises that calls on the account are ended (their
    // DG_CALL_ENDED events queued) before the account goes away.
    if (removal_handler_) removal_handler_(id);
    it = accounts_.find(id);  // the handler may not touch accounts_, but do not trust a stale iterator
    if (it == accounts_.end()) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(id));
    std::unique_ptr<SipAccount> account = std::move(it->second);
    accounts_.erase(it);
    routes_.erase(id);
    identities_.erase(id);
    account->detach_and_shutdown();
    account->emit_final_none();
    account.reset();
    log::info("account " + std::to_string(id) + " removed");
    return DG_OK;
}

dg_status AccountManager::set_registered(dg_account_id id, bool registered) {
    DG_ASSERT_ENGINE_THREAD();
    auto it = accounts_.find(id);
    if (it == accounts_.end()) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(id));
    SipAccount& account = *it->second;
    if (registered) {
        if (account.state() == DG_REG_REGISTERED || account.state() == DG_REG_IN_PROGRESS) {
            account.want_registration();  // undo a pending unregistration (REVIEW-001 R8)
            return DG_OK;
        }
        account.user_register();  // back-off reset; a pending retry is replaced by this attempt
    } else {
        account.stop_registration();
    }
    return DG_OK;
}

pj::Account* AccountManager::find(dg_account_id id) {
    DG_ASSERT_ENGINE_THREAD();
    auto it = accounts_.find(id);
    return it == accounts_.end() ? nullptr : it->second.get();
}

const AccountRoute* AccountManager::route(dg_account_id id) const {
    DG_ASSERT_ENGINE_THREAD();
    auto it = routes_.find(id);
    return it == routes_.end() ? nullptr : &it->second;
}

const AccountIdentity* AccountManager::identity(dg_account_id id) const {
    DG_ASSERT_ENGINE_THREAD();
    auto it = identities_.find(id);
    return it == identities_.end() ? nullptr : &it->second;
}

void AccountManager::set_incoming_call_handler(IncomingCallHandler handler) {
    DG_ASSERT_ENGINE_THREAD();
    incoming_handler_ = std::move(handler);
}

void AccountManager::set_removal_handler(RemovalHandler handler) {
    DG_ASSERT_ENGINE_THREAD();
    removal_handler_ = std::move(handler);
}

void AccountManager::set_recovery_handler(RecoveryHandler handler) {
    DG_ASSERT_ENGINE_THREAD();
    recovery_handler_ = std::move(handler);
}

double AccountManager::unit_random() {
    return std::uniform_real_distribution<double>(0.0, 1.0)(rng_);
}

void AccountManager::notify_recovered(int pjsua_account_id) {
    if (recovery_handler_) recovery_handler_(pjsua_account_id);
}

void AccountManager::begin_network_change() {
    DG_ASSERT_ENGINE_THREAD();
    in_network_change_ = true;
    for (auto& [id, account] : accounts_) account->begin_network_change();
}

void AccountManager::finish_network_change() {
    DG_ASSERT_ENGINE_THREAD();
    in_network_change_ = false;
    for (auto& [id, account] : accounts_) account->finish_network_change();
}

void AccountManager::on_transport_disconnected(const void* transport) {
    DG_ASSERT_ENGINE_THREAD();
    if (shutting_down_) return;
    for (auto& [id, account] : accounts_) account->on_transport_disconnected(transport);
}

void AccountManager::unregister_all(std::chrono::milliseconds max_wait) {
    DG_ASSERT_ENGINE_THREAD();
    shutting_down_ = true;
    for (auto& [id, account] : accounts_) account->cancel_retry();
    for (auto& [id, account] : accounts_) {
        if (account->settled()) continue;
        try {
            account->stop_registration();
        } catch (...) {
            std::string message;
            map_exception(std::current_exception(), message);
            log::warn("account " + std::to_string(id) + ": unregister failed: " + message);
        }
    }
    const auto deadline = std::chrono::steady_clock::now() + max_wait;
    const auto all_settled = [&] {
        return std::all_of(accounts_.begin(), accounts_.end(), [](const auto& kv) { return kv.second->settled(); });
    };
    while (!all_settled() && std::chrono::steady_clock::now() < deadline) {
        engine_.endpoint().libHandleEvents(kPollSliceMs);
    }
}

void AccountManager::destroy_all() noexcept {
    try {
        while (!accounts_.empty()) {
            const dg_account_id id = accounts_.begin()->first;
            if (remove(id) != DG_OK) break;
        }
    } catch (...) {
        std::string message;
        map_exception(std::current_exception(), message);
        log::error("error while destroying accounts: " + message);
        accounts_.clear();
    }
}

} // namespace dringg
