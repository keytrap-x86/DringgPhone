#include "account_manager.hpp"

#include "api.hpp"
#include "error.hpp"
#include "log.hpp"
#include "secure_zero.hpp"

#include <pjsua2.hpp>

#include <algorithm>
#include <cctype>
#include <string_view>

namespace dringg {

namespace {

constexpr unsigned kDefaultRegExpirySec = 300;
constexpr unsigned kMaxRegExpirySec = 86400;
constexpr unsigned kRegRetryIntervalSec = 30;
constexpr unsigned kPollSliceMs = 10;

bool is_control(unsigned char c) { return c < 0x20 || c == 0x7f; }

// Characters that could break out of a SIP URI / header field or confuse the
// parser. Applied to every identifier-like field.
bool is_hostile(unsigned char c) {
    return is_control(c) || c == ' ' || c == '<' || c == '>' || c == '"';
}

bool is_digits(std::string_view s) {
    return !s.empty() && std::all_of(s.begin(), s.end(), [](unsigned char c) { return std::isdigit(c) != 0; });
}

bool valid_port(std::string_view s) {
    if (!is_digits(s) || s.size() > 5) return false;
    const int port = std::stoi(std::string(s));
    return port >= 1 && port <= 65535;
}

// "host[:port]" with a DNS name, IPv4 literal or bracketed IPv6 literal.
bool valid_host_port(std::string_view s) {
    if (s.empty()) return false;
    std::string_view host = s;
    std::string_view port;
    if (s.front() == '[') {
        const auto close = s.find(']');
        if (close == std::string_view::npos || close == 1) return false;
        host = s.substr(1, close - 1);
        const std::string_view rest = s.substr(close + 1);
        if (!rest.empty()) {
            if (rest.front() != ':') return false;
            port = rest.substr(1);
            if (!valid_port(port)) return false;
        }
        return std::all_of(host.begin(), host.end(), [](unsigned char c) {
            return std::isxdigit(c) != 0 || c == ':' || c == '.';
        });
    }
    const auto colon = s.find(':');
    if (colon != std::string_view::npos) {
        host = s.substr(0, colon);
        port = s.substr(colon + 1);
        if (!valid_port(port)) return false;
    }
    if (host.empty()) return false;
    return std::all_of(host.begin(), host.end(), [](unsigned char c) {
        return (c < 0x80 && std::isalnum(c) != 0) || c == '.' || c == '-' || c == '_';
    });
}

// Optional string field: NULL is fine, "" is treated as absent by callers.
dg_status check_plain(const char* name, const char* value) {
    if (!value) return DG_OK;
    const std::string_view v(value);
    if (v.size() > kMaxFieldLength) {
        return fail(DG_ERR_INVALID_ARG, std::string(name) + " is longer than 255 bytes");
    }
    for (unsigned char c : v) {
        if (is_hostile(c)) {
            return fail(DG_ERR_INVALID_ARG,
                        std::string(name) + " contains a control character, space, '<', '>' or '\"'");
        }
    }
    return DG_OK;
}

dg_status validate_username(const char* value) {
    if (!value || !*value) return fail(DG_ERR_INVALID_ARG, "username is required");
    if (dg_status s = check_plain("username", value); s != DG_OK) return s;
    for (unsigned char c : std::string_view(value)) {
        if (c >= 0x80 || c == '@' || c == ';' || c == '?' || c == '/' || c == '\\' || c == '#') {
            return fail(DG_ERR_INVALID_ARG, "username contains a character not allowed in a SIP user part");
        }
    }
    return DG_OK;
}

dg_status validate_host(const char* name, const char* value, bool required) {
    if (!value || !*value) {
        return required ? fail(DG_ERR_INVALID_ARG, std::string(name) + " is required") : DG_OK;
    }
    if (dg_status s = check_plain(name, value); s != DG_OK) return s;
    if (!valid_host_port(value)) {
        return fail(DG_ERR_INVALID_ARG, std::string(name) + " is not a valid host[:port]");
    }
    return DG_OK;
}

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

pj::AccountConfig build_pj_config(const dg_account_config& c) {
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
    cfg.regConfig.retryIntervalSec = kRegRetryIntervalSec;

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
    // 0: SRTP keys are not required to travel over TLS (so SRTP works with
    // UDP/TCP signalling). Tighten once the ABI gains a policy knob.
    cfg.mediaConfig.srtpSecureSignaling = 0;

    // NAT: honour rport / received, rewrite Contact and Via from the registrar's view.
    cfg.natConfig.contactRewriteUse = 1;
    cfg.natConfig.viaRewriteUse = 1;
    return cfg;
}

} // namespace

dg_status validate_account_config(const dg_account_config& c) {
    if (dg_status s = validate_username(c.username); s != DG_OK) return s;
    if (dg_status s = validate_host("domain", c.domain, true); s != DG_OK) return s;
    if (c.auth_username && *c.auth_username) {
        if (dg_status s = check_plain("auth_username", c.auth_username); s != DG_OK) return s;
    }
    if (dg_status s = validate_host("outbound_proxy", c.outbound_proxy, false); s != DG_OK) return s;
    if (c.display_name) {
        const std::string_view d(c.display_name);
        if (d.size() > kMaxFieldLength) return fail(DG_ERR_INVALID_ARG, "display_name is longer than 255 bytes");
        for (unsigned char ch : d) {
            if (is_control(ch)) return fail(DG_ERR_INVALID_ARG, "display_name contains a control character");
        }
    }
    if (c.password && std::string_view(c.password).size() > kMaxFieldLength) {
        return fail(DG_ERR_INVALID_ARG, "password is longer than 255 bytes");
    }
    const int32_t transport = abi_enum_value(c.transport);
    if (transport < DG_TRANSPORT_UDP || transport > DG_TRANSPORT_TLS) {
        return fail(DG_ERR_INVALID_ARG, "transport is out of range");
    }
    const int32_t srtp = abi_enum_value(c.srtp);
    if (srtp < DG_SRTP_DISABLED || srtp > DG_SRTP_MANDATORY) {
        return fail(DG_ERR_INVALID_ARG, "srtp is out of range");
    }
    if (c.reg_expiry_sec > kMaxRegExpirySec) {
        return fail(DG_ERR_INVALID_ARG, "reg_expiry_sec is larger than 86400");
    }
    return DG_OK;
}

// ---- SipAccount -------------------------------------------------------------

class SipAccount final : public pj::Account {
public:
    SipAccount(Engine& engine, AccountManager& manager, dg_account_id id)
        : engine_(engine), manager_(manager), id_(id) {}
    ~SipAccount() override { shutdown(); }

    dg_account_id id() const { return id_; }
    dg_reg_state state() const { return last_state_; }
    bool settled() const { return last_state_ != DG_REG_REGISTERED && last_state_ != DG_REG_IN_PROGRESS; }

    // Starts a registration attempt: IN_PROGRESS first, then the REGISTER.
    void start_registration() {
        want_registered_ = true;
        emit(DG_REG_IN_PROGRESS, 0, "registering");
        try {
            setRegistration(true);
        } catch (const pj::Error& e) {
            emit(DG_REG_FAILED, 0, e.reason);
            throw;
        }
    }

    void stop_registration() {
        want_registered_ = false;
        const bool active = last_state_ == DG_REG_REGISTERED || last_state_ == DG_REG_IN_PROGRESS;
        if (last_state_ == DG_REG_NONE) return;
        try {
            setRegistration(false);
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
        shutdown();  // PJSUA sends a best-effort unregister REGISTER
    }

    void emit_final_none() {
        muted_ = false;
        if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, 0, "account removed");
        muted_ = true;
    }

    void mute() { muted_ = true; }

    void onRegStarted(pj::OnRegStartedParam& prm) override {
        guard_callback("onRegStarted", [&] {
            // A refresh of a healthy registration is not news.
            if (prm.renew && last_state_ != DG_REG_REGISTERED) emit(DG_REG_IN_PROGRESS, 0, "registering");
        });
    }

    void onRegState(pj::OnRegStateParam& prm) override {
        guard_callback("onRegState", [&] {
            const int code = static_cast<int>(prm.code);
            const bool ok = prm.status == PJ_SUCCESS && code / 100 == 2;
            if (ok && prm.expiration > 0) {
                emit(DG_REG_REGISTERED, code, prm.reason);
                if (!want_registered_) {
                    // The user asked to unregister while this registration was in flight.
                    try {
                        setRegistration(false);
                    } catch (const pj::Error& e) {
                        log::warn("account " + std::to_string(id_) + ": deferred unregister failed: " + e.reason);
                    }
                }
            } else if (ok) {
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
            } else if (!want_registered_) {
                // Failed unregistration: nothing is registered from our side.
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
            } else {
                std::string reason = prm.reason;
                if (reason.empty()) reason = "registration failed (pj_status " + std::to_string(prm.status) + ")";
                emit(DG_REG_FAILED, code, reason);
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
        engine_.post_event(std::move(ev));
    }

    Engine& engine_;
    AccountManager& manager_;
    const dg_account_id id_;
    dg_reg_state last_state_ = DG_REG_NONE;
    int last_code_ = 0;
    std::string last_reason_;
    bool want_registered_ = false;
    bool muted_ = false;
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
        pj::AccountConfig pj_cfg = build_pj_config(config);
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
        try {
            account->start_registration();
        } catch (...) {
            account->mute();
            account->detach_and_shutdown();
            throw;
        }
    }
    accounts_.emplace(id, std::move(account));
    routes_[id] = AccountRoute{config.domain, transport};
    out_id = id;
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
        if (account.state() == DG_REG_REGISTERED || account.state() == DG_REG_IN_PROGRESS) return DG_OK;
        account.start_registration();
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

void AccountManager::set_incoming_call_handler(IncomingCallHandler handler) {
    DG_ASSERT_ENGINE_THREAD();
    incoming_handler_ = std::move(handler);
}

void AccountManager::set_removal_handler(RemovalHandler handler) {
    DG_ASSERT_ENGINE_THREAD();
    removal_handler_ = std::move(handler);
}

void AccountManager::unregister_all(std::chrono::milliseconds max_wait) {
    DG_ASSERT_ENGINE_THREAD();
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
