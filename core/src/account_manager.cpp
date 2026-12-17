#include "account_manager.hpp"
#include "presence_manager.hpp"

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
// A REGISTER refused because the registration client still has a transaction
// pending (PJSIP_EBUSY, e.g. right after a network change) is retried this
// often, at most kMaxBusyRetries times, without leaving IN_PROGRESS (CORE-041).
constexpr unsigned kBusyRetryMs = 250;
constexpr unsigned kMaxBusyRetries = 40;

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

pj::AccountConfig build_pj_config(const dg_account_config& c, const AccountBinding& b) {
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
    // PUSH-002: RFC 8599 pn-* parameters in the Contact URI of REGISTER only
    // (PJSUA's reg_contact_uri_params; update_regc_contact() re-applies them
    // whenever the Contact is rebuilt: NAT rewrite, re-bind, network change).
    // Calls and other requests keep the plain Contact: the token is for the
    // registrar (the push gateway), not for peers.
    cfg.regConfig.contactUriParams = validation::push_contact_uri_params(c.push_provider, c.push_param, c.push_prid);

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
    // refuses an explicit conflicting ;transport=). The listener is the one of
    // the account's current address family (AccountBinding, CORE-041). UDP
    // accounts stay unbound in IPv4 mode (PJSIP then uses the UDP or UDP6
    // transport per resolved address, the RFC 3261 switch to TCP for large
    // requests and ;transport=tcp URIs keep working; cleartext UDP is what a
    // UDP account asked for anyway) and are bound to UDP6 in IPv6 mode.
    if (transport != DG_TRANSPORT_UDP || b.v6) cfg.sipConfig.transportId = b.transport_id;
    // CORE-041: IPv6 mode. Media offers IPv6 (an IPv6 server or peer); on an
    // IPv6-only network PJSIP's NAT64 mode (media sockets IPv6, IPv4 peer
    // addresses synthesised through pj_getaddrinfo, Contact/Via from UDP6).
    cfg.mediaConfig.ipv6Use = b.v6 ? PJSUA_IPV6_ENABLED_PREFER_IPV6 : PJSUA_IPV6_ENABLED_PREFER_IPV4;
    cfg.natConfig.nat64Opt = b.nat64 ? PJSUA_NAT64_ENABLED : PJSUA_NAT64_DISABLED;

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

std::string lower(std::string s) {
    for (auto& ch : s) ch = static_cast<char>(std::tolower(static_cast<unsigned char>(ch)));
    return s;
}

// The reason of a failed registration that got no SIP response (CORE-041):
// specific about what went wrong instead of a bare "Request Timeout".
std::string describe_failure(int code, const std::string& reason, bool v6) {
    const std::string l = lower(reason);
    const char* fam = v6 ? "IPv6" : "IPv4";
    if (code == PJSIP_SC_REQUEST_TIMEOUT) {
        // Nothing at all came back (timer F): typically a VPN / exit node or a
        // firewall eating the traffic, not a server verdict (CORE-041).
        return std::string("no answer from the server (nothing received over ") + fam + "; 408 " + reason + ")";
    }
    if (l.find("unreachable") != std::string::npos || l.find("no route") != std::string::npos) {
        return std::string("no route to the server over ") + fam + ", network unreachable (" + reason + ")";
    }
    if (l.rfind("dns", 0) == 0) return reason;  // the system resolver's own texts
    if (l.find("unsuitable") != std::string::npos) {
        return "DNS failure (no usable address for this network): " + reason;
    }
    if (code == PJSIP_SC_BAD_GATEWAY || l.find("resolve") != std::string::npos || l.find("dns") != std::string::npos) {
        return "DNS failure: " + reason;
    }
    return reason;
}

} // namespace

// ---- address family (CORE-041) ----------------------------------------------------

namespace addrsel {

HostKind host_kind(std::string_view host_port) {
    if (!host_port.empty() && host_port.front() == '[') return HostKind::v6;
    const std::string_view host = host_port.substr(0, host_port.find(':'));
    int first = 0;
    return validation::parse_ipv4(host, first) ? HostKind::v4 : HostKind::name;
}

bool initial_v6(const Inputs& in) {
    if (!in.have6) return false;
    if (!in.have4) return true;
    switch (in.kind) {
        case HostKind::v6: return true;
        case HostKind::v4: return !in.net4 && in.net6;  // IPv6-only network: NAT64 synthesis
        case HostKind::name: return !in.net4 && in.net6;
    }
    return false;
}

bool can_fall_back(const Inputs& in, bool current_v6) {
    if (current_v6 ? !in.have4 : !in.have6) return false;
    switch (in.kind) {
        case HostKind::v6: return false;
        case HostKind::v4: return current_v6 || (!in.net4 && in.net6);
        case HostKind::name: return true;
    }
    return false;
}

} // namespace addrsel

std::optional<std::string> gateway_call_token(const void* msg_ptr) {
    const auto* msg = static_cast<const pjsip_msg*>(msg_ptr);
    if (!msg) return std::nullopt;
    const pj_str_t name = pj_str(const_cast<char*>(kCallTokenHeader));
    const auto* first = static_cast<const pjsip_generic_string_hdr*>(pjsip_msg_find_hdr_by_name(msg, &name, nullptr));
    if (!first) return std::nullopt;
    // A second header makes the token ambiguous: ignore both.
    if (pjsip_msg_find_hdr_by_name(msg, &name, first->next)) {
        log::warn(std::string("incoming INVITE has more than one ") + kCallTokenHeader + " header: ignored");
        return std::nullopt;
    }
    std::string token;
    const std::string_view value(first->hvalue.ptr ? first->hvalue.ptr : "",
                                 first->hvalue.ptr ? static_cast<size_t>(first->hvalue.slen) : 0);
    if (!validation::parse_call_token(value, token)) {
        log::warn(std::string("incoming INVITE has a malformed ") + kCallTokenHeader + " header: ignored");
        return std::nullopt;
    }
    return token;
}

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
    return validation::validate_push_fields(c.push_provider, c.push_param, c.push_prid);
}

// Keep RPID activity interoperable: DND is busy with an explicit note, never offline.
static pj::PresenceStatus own_presence(dg_availability availability) {
    pj::PresenceStatus status;
    status.status = PJSUA_BUDDY_STATUS_ONLINE;
    status.activity = PJRPID_ACTIVITY_UNKNOWN;
    switch (availability) {
        case DG_AVAILABILITY_BUSY: status.activity = PJRPID_ACTIVITY_BUSY; status.note = "Busy"; break;
        case DG_AVAILABILITY_AWAY: status.activity = PJRPID_ACTIVITY_AWAY; status.note = "Away"; break;
        case DG_AVAILABILITY_DO_NOT_DISTURB: status.activity = PJRPID_ACTIVITY_BUSY; status.note = "Do not disturb"; break;
        default: status.note = "Available"; break;
    }
    return status;
}

// Private call ownership suppresses PJSUA2's default500 fallback without emitting app call events.
// A disconnected pending owner is deleted in its callback before that slot can be reused.
class RejectedCall final : public pj::Call {
public:
    RejectedCall(pj::Account& account, AccountManager& manager, int slot, uint64_t generation)
        : pj::Call(account, slot), manager_(manager), slot_(slot), generation_(generation) {}
    int slot() const { return slot_; }
    uint64_t generation() const { return generation_; }
    void onCallReplaceRequest(pj::OnCallReplaceRequestParam& request) override { request.statusCode = PJSIP_SC_BUSY_HERE; }
    void onCallTransferRequest(pj::OnCallTransferRequestParam& request) override { request.statusCode = PJSIP_SC_DECLINE; }
    void onCallState(pj::OnCallStateParam&) override {
        pjsua_call_info info{};
        if (pjsua_call_get_info(slot_, &info) == PJ_SUCCESS && info.state == PJSIP_INV_STATE_DISCONNECTED) {
            manager_.rejection_finished(slot_, generation_, this);
            // The owner may have deleted this. PJSUA2 explicitly permits deletion here.
        }
    }
private:
    AccountManager& manager_;
    const int slot_;
    const uint64_t generation_;
};

// ---- SipAccount -------------------------------------------------------------

class SipAccount final : public pj::Account {
public:
    SipAccount(Engine& engine, AccountManager& manager, dg_account_id id, int32_t transport, std::string first_hop,
               AccountBinding binding)
        : engine_(engine), manager_(manager), id_(id), backoff_(retry::active_params()), transport_(transport),
          kind_(addrsel::host_kind(first_hop)), binding_(binding) {
        pj_timer_entry_init(&retry_timer_, 0, this, &SipAccount::retry_timer_cb);
    }
    ~SipAccount() override {
        cancel_retry();
        shutdown();
    }

    dg_account_id id() const { return id_; }
    const AccountBinding& binding() const { return binding_; }
    dg_reg_state state() const { return last_state_; }
    bool settled() const { return last_state_ != DG_REG_REGISTERED && last_state_ != DG_REG_IN_PROGRESS; }

    pj::PresenceStatus own_status() const {
        pjsua_acc_info info{};
        const auto result = pjsua_acc_get_info(getId(), &info);
        if (result != PJ_SUCCESS) throw pj::Error(result, "availability", "cannot read account presence", __FILE__, __LINE__);
        pj::PresenceStatus status;
        status.status = info.online_status ? PJSUA_BUDDY_STATUS_ONLINE : PJSUA_BUDDY_STATUS_OFFLINE;
        status.activity = info.rpid.activity;
        if (info.rpid.note.ptr) status.note.assign(info.rpid.note.ptr, info.rpid.note.slen);
        if (info.rpid.id.ptr) status.rpidId.assign(info.rpid.id.ptr, info.rpid.id.slen);
        return status;
    }
    bool publishing() const { return publishing_; }
    void set_publishing(bool enabled, bool refresh_registered = false) {
        if (enabled == publishing_) return;
        struct Pool {
            pj_pool_t* value = pjsua_pool_create("dg-own-presence", 1024, 1024);
            ~Pool() { if (value) pj_pool_secure_release(&value); }
        } pool;
        if (!pool.value) throw std::bad_alloc();
        pjsua_acc_config config{};
        auto result = pjsua_acc_get_config(getId(), pool.value, &config);
        if (result != PJ_SUCCESS) throw pj::Error(result, "availability", "cannot read account configuration", __FILE__, __LINE__);
        config.publish_enabled = enabled;
        // A disabled or failed account must never register merely because availability changed.
        // Existing registered accounts refresh once on opt-in so PJSUA starts their PUBLISH session.
        config.disable_reg_on_modify = !(enabled && refresh_registered && want_registered_ && !unregister_pending_ && last_state_ == DG_REG_REGISTERED);
        publishing_ = enabled;  // modify can mutate PJSUA config before a later failure; rollback must see it.
        result = pjsua_acc_modify(getId(), &config);
        if (result != PJ_SUCCESS) throw pj::Error(result, "availability", "cannot enable account presence publication", __FILE__, __LINE__);
        publishing_ = enabled;
    }
    void set_initial_publishing(bool enabled) { publishing_ = enabled; }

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
    bool unregister_pending() const noexcept { return unregister_pending_; }

    // Explicit refresh of an already-registered account (e.g. direct-registration
    // recovery after a peer withdrew its binding on a single-contact PBX).
    // Sends a fresh REGISTER on the wire without needlessly dropping the UI out of
    // REGISTERED while the refresh is in flight; if the refresh fails, onRegState
    // leaves REGISTERED and enters the normal fallback/retry path.
    void refresh_registration() {
        want_registered_ = true;
        cancel_retry();
        backoff_.reset();
        fallback_pending_ = false;
        fallback_tried_ = false;
        first_failure_.clear();
        busy_retries_ = 0;
        try {
            setRegistration(true);
        } catch (const pj::Error& e) {
            if (e.status == PJSIP_EBUSY) {
                log::debug("account " + std::to_string(id_) + ": refresh REGISTER already in flight");
                return;
            }
            log::warn("account " + std::to_string(id_) + ": refresh REGISTER failed: " + e.reason);
            fail(0, e.reason, std::nullopt);
        }
    }

    // dg_account_add / dg_account_set_registered(1): a user request starts the
    // back-off from its first step again and replaces a pending retry.
    void user_register() {
        backoff_.reset();
        start_registration();
    }

    // Starts a registration attempt: IN_PROGRESS first, then the REGISTER.
    // `new_round`: a fresh attempt (user, retry policy, network change) that
    // starts from the preferred address family again; false for the
    // family fallback and the busy retry within one attempt.
    void start_registration(const char* reason = kReasonRegistering, bool new_round = true) {
        want_registered_ = true;
        cancel_retry();
        if (new_round) {
            fallback_pending_ = false;
            fallback_tried_ = false;
            first_failure_.clear();
            busy_retries_ = 0;
            // Never inside PJSUA's registration callback: re-binding destroys
            // the registration client.
            if (!in_reg_callback_) rebind(addrsel::initial_v6(inputs()));
        }
        if (last_state_ != DG_REG_IN_PROGRESS) emit(DG_REG_IN_PROGRESS, 0, reason);  // no IN_PROGRESS twice
        try {
            setRegistration(true);
            busy_retries_ = 0;
        } catch (const pj::Error& e) {
            // The registration client still has a transaction pending (e.g.
            // PJSUA's own IP-change REGISTER): try again shortly, stay IN_PROGRESS.
            if (e.status == PJSIP_EBUSY && busy_retries_ < kMaxBusyRetries) {
                ++busy_retries_;
                busy_retry_ = true;
                schedule_timer(kBusyRetryMs);
                log::debug("account " + std::to_string(id_) + ": registration client busy, retry " +
                           std::to_string(busy_retries_) + " in " + std::to_string(kBusyRetryMs) + " ms");
                return;
            }
            emit(DG_REG_FAILED, 0, e.reason);
            throw;
        }
    }

    void stop_registration() {
        want_registered_ = false;
        fallback_pending_ = false;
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
        fallback_pending_ = false;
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
        busy_retry_ = false;
        if (!retry_scheduled_) return;
        pjsua_cancel_timer(&retry_timer_);
        retry_scheduled_ = false;
    }

    // Binds the account to the transport of one address family (CORE-041).
    // Through pjsua_acc_modify with disable_reg_on_modify: the registration
    // client is re-created on the next REGISTER, nothing is sent here. Never
    // call it inside PJSUA's registration callback.
    void rebind(bool v6) {
        const AccountBinding b = manager_.binding_for(transport_, v6);
        if (b.v6 == binding_.v6 && b.transport_id == binding_.transport_id && b.nat64 == binding_.nat64) return;
        pj_pool_t* pool = pjsua_pool_create("dg_rebind", 1024, 1024);
        if (!pool) return;
        pjsua_acc_config cfg;
        pj_status_t st = pjsua_acc_get_config(getId(), pool, &cfg);
        if (st == PJ_SUCCESS) {
            cfg.transport_id = b.transport_id;
            cfg.nat64_opt = b.nat64 ? PJSUA_NAT64_ENABLED : PJSUA_NAT64_DISABLED;
            cfg.ipv6_media_use = b.v6 ? PJSUA_IPV6_ENABLED_PREFER_IPV6 : PJSUA_IPV6_ENABLED_PREFER_IPV4;
            cfg.disable_reg_on_modify = PJ_TRUE;
            st = pjsua_acc_modify(getId(), &cfg);
            for (unsigned i = 0; i < cfg.cred_count; ++i) {  // our copy of the secret
                if (cfg.cred_info[i].data.ptr && cfg.cred_info[i].data.slen > 0) {
                    secure_zero(cfg.cred_info[i].data.ptr, static_cast<size_t>(cfg.cred_info[i].data.slen));
                }
            }
        }
        pj_pool_release(pool);
        if (st != PJ_SUCCESS) {
            log::warn("account " + std::to_string(id_) + ": switching to " + (v6 ? "IPv6" : "IPv4") +
                      " failed (pj_status " + std::to_string(st) + ")");
            return;
        }
        binding_ = b;
        reg_transport_ = nullptr;
        log::info("account " + std::to_string(id_) + ": signalling over " + (v6 ? "IPv6" : "IPv4") +
                  (b.nat64 ? " (NAT64: this network has no IPv4)" : ""));
    }

    // ---- network change (AccountManager::begin/finish_network_change) ----

    void begin_network_change() {
        cancel_retry();
        backoff_.reset();
        fallback_pending_ = false;
        pj_started_ = false;
        recovering_ = !muted_;
        // The new network may lack a family (Wi-Fi IPv4 -> IPv6-only cellular):
        // re-bind before PJSUA re-registers. A re-bound account has no
        // registration client, PJSUA leaves it alone and finish_network_change
        // registers it.
        if (!muted_ && want_registered_) rebind(addrsel::initial_v6(inputs()));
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
        InRegCallback in(in_reg_callback_);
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
        InRegCallback in(in_reg_callback_);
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
                fallback_pending_ = false;
                fallback_tried_ = false;
                first_failure_.clear();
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
                    schedule_after_failure(0, std::nullopt);
                    settle_recovery();
                }
            } else if (ok) {
                reg_transport_ = nullptr;
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
                settle_recovery();
            } else if (!want_registered_) {
                // Failed unregistration: nothing is registered from our side.
                reg_transport_ = nullptr;
                if (last_state_ != DG_REG_NONE) emit(DG_REG_NONE, code, prm.reason);
                settle_recovery();
            } else {
                reg_transport_ = nullptr;
                std::string reason = prm.reason;
                if (reason.empty()) reason = "registration failed (pj_status " + std::to_string(prm.status) + ")";
                if (!rdata) {
                    // No SIP response: unreachable, timed out or not resolvable
                    // over this family. Once per attempt, the other family is
                    // tried first (from the command loop: re-binding destroys
                    // the registration client, which is inside its callback now).
                    reason = describe_failure(code, reason, binding_.v6);
                    // A refused certificate is not a reachability problem: no fallback.
                    const std::string l = lower(reason);
                    const bool tls_refused =
                        l.find("verif") != std::string::npos || l.find("certificate") != std::string::npos;
                    // Neither is a name that does not exist / a DNS that does not answer.
                    const bool dns_dead = l.find("host name not found") != std::string::npos ||
                                          l.find("dns lookup timed out") != std::string::npos;
                    if (!tls_refused && !dns_dead && !fallback_tried_ && addrsel::can_fall_back(inputs(), binding_.v6)) {
                        fallback_tried_ = true;
                        fallback_pending_ = true;
                        first_failure_ = reason;
                        // A periodic refresh keeps last_state_ == DG_REG_REGISTERED until it
                        // fails; leave REGISTERED now so the UI reflects the loss and fall_back()
                        // executes on the command loop instead of silently returning.
                        if (last_state_ != DG_REG_IN_PROGRESS) emit(DG_REG_IN_PROGRESS, 0, kReasonRegistering);
                        log::info("account " + std::to_string(id_) + ": " + reason + "; trying " +
                                  (binding_.v6 ? "IPv4" : "IPv6"));
                        manager_.post_to_account(id_, [](SipAccount& a) { a.fall_back(); });
                        return;
                    }
                    if (!first_failure_.empty()) reason += "; before that: " + first_failure_;
                }
                fail(code, reason, retry_after(rdata));
                settle_recovery();
            }
        });
    }

    void onIncomingCall(pj::OnIncomingCallParam& prm) override {
        guard_callback("onIncomingCall", [&] {
            if (manager_.availability_enabled() && manager_.availability() == DG_AVAILABILITY_DO_NOT_DISTURB) {
                reject(prm.callId);
                return;
            }
            const auto& handler = manager_.incoming_handler();
            if (handler && !muted_) {
                const auto* rdata = static_cast<const pjsip_rx_data*>(prm.rdata.pjRxData);
                const std::optional<std::string> token = gateway_call_token(rdata ? rdata->msg_info.msg : nullptr);
                try {
                    handler(id_, prm.callId, token);
                    return;
                } catch (...) {
                    reject(prm.callId);
                    throw;
                }
            }
            reject(prm.callId);
        });
    }

    // The family fallback of one attempt (command loop).
    void fall_back() {
        if (!fallback_pending_ || muted_ || !want_registered_ || last_state_ != DG_REG_IN_PROGRESS) return;
        fallback_pending_ = false;
        rebind(!binding_.v6);
        try {
            start_registration(kReasonRegistering, false);
        } catch (const pj::Error&) {
            schedule_after_failure(0, std::nullopt);  // start_registration emitted FAILED
            settle_recovery();
        }
    }

private:
    struct InRegCallback {
        bool& flag;
        bool saved;
        explicit InRegCallback(bool& f) : flag(f), saved(f) { flag = true; }
        ~InRegCallback() { flag = saved; }
    };

    addrsel::Inputs inputs() const {
        addrsel::Inputs in;
        in.kind = kind_;
        in.have4 = engine_.transport_id(transport_, false) >= 0;
        in.have6 = engine_.transport_id(transport_, true) >= 0;
        const Engine::IpFamilies net = engine_.network_families();
        in.net4 = net.v4;
        in.net6 = net.v6;
        return in;
    }

    void schedule_timer(unsigned ms) {
        cancel_timer_only();
        pj_time_val delay;
        delay.sec = static_cast<long>(ms / 1000);
        delay.msec = static_cast<long>(ms % 1000);
        if (pjsua_schedule_timer(&retry_timer_, &delay) == PJ_SUCCESS) retry_scheduled_ = true;
    }
    void cancel_timer_only() noexcept {
        if (!retry_scheduled_) return;
        pjsua_cancel_timer(&retry_timer_);
        retry_scheduled_ = false;
    }

    void reject(int call_id) { manager_.reject_incoming(*this, call_id); }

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
        if (busy_retry_) {
            busy_retry_ = false;
            if (muted_ || !want_registered_ || manager_.shutting_down_) return;
            try {
                start_registration(kReasonRegistering, false);
            } catch (const pj::Error&) {
                schedule_after_failure(0, std::nullopt);
                settle_recovery();
            }
            return;
        }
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
    bool publishing_ = false;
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
    // CORE-041: address family and fallback state.
    const int32_t transport_;
    const addrsel::HostKind kind_;
    AccountBinding binding_;
    bool fallback_tried_ = false;    // the other family was tried in this attempt
    bool fallback_pending_ = false;  // a fall_back() task is queued for the current attempt
    std::string first_failure_;      // the first family's failure reason
    bool in_reg_callback_ = false;   // inside onRegStarted / onRegState
    bool busy_retry_ = false;        // the timer is a PJSIP_EBUSY retry
    unsigned busy_retries_ = 0;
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
    const std::string first_hop =
        (config.outbound_proxy && *config.outbound_proxy) ? config.outbound_proxy : config.domain;
    addrsel::Inputs in;
    in.kind = addrsel::host_kind(first_hop);
    in.have4 = engine_.transport_id(transport, false) >= 0;
    in.have6 = engine_.transport_id(transport, true) >= 0;
    const Engine::IpFamilies net = engine_.network_families();
    in.net4 = net.v4;
    in.net6 = net.v6;
    const AccountBinding binding = binding_for(transport, addrsel::initial_v6(in));
    auto account = std::make_unique<SipAccount>(engine_, *this, id, transport, first_hop, binding);
    {
        pj::AccountConfig pj_cfg = build_pj_config(config, binding);
        pj_cfg.presConfig.publishEnabled = availability_enabled_;
        ConfigWipeGuard guard{pj_cfg};  // PJSIP keeps its own copy; ours is scrubbed here
        try {
            account->create(pj_cfg);
            account->set_initial_publishing(availability_enabled_);
            if (availability_enabled_) account->setOnlineStatus(own_presence(availability_));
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
    std::string push;
    if (config.push_prid && *config.push_prid) {
        // Only the provider and the token's last 6 characters (diagnostics without the whole token).
        const std::string_view prid(config.push_prid);
        push = std::string(", push ") + config.push_provider + " token ..." +
               std::string(prid.substr(prid.size() > 6 ? prid.size() - 6 : 0));
    }
    log::info("account " + std::to_string(id) + " added (domain " + std::string(config.domain) + ", " +
              transport_name(transport) + (binding.v6 ? " over IPv6" : "") + (binding.nat64 ? ", NAT64" : "") + push +
              ")");
    return DG_OK;
}

dg_status AccountManager::remove(dg_account_id id) {
    DG_ASSERT_ENGINE_THREAD();
    auto it = accounts_.find(id);
    if (it == accounts_.end()) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(id));
    if (auto* presence = engine_.presence()) {
        if (const auto status = presence->remove_account(id); status != DG_OK) return status;
    }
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

void AccountManager::reject_incoming(pj::Account& account, int slot) {
    DG_ASSERT_ENGINE_THREAD();
    // PJSUA2 2.17 releases cloned incoming_data after onIncomingCall returns.
    // Final rejection inside that callback can reset its slot before that cleanup.
    // Do not destroy an old owner here either: async media init can release/reuse a slot
    // without DISCONNECTED, and a pj::Call destructor would clear its new occupant.
    if (auto old = pending_rejections_.find(slot); old != pending_rejections_.end()) {
        retired_rejections_.push_back(std::move(old->second));
        pending_rejections_.erase(old);
    }
    const auto generation = next_rejection_++;
    pending_rejections_[slot] = std::make_unique<RejectedCall>(account, *this, slot, generation);
    engine_.post_task([this, slot, generation] {
        auto found = pending_rejections_.find(slot);
        if (found == pending_rejections_.end() || found->second->generation() != generation) return;
        auto call = std::move(found->second);
        pending_rejections_.erase(found);
        // Cancellation/reset may already have detached it. A numeric slot is never ownership.
        if (pjsua_call_get_user_data(slot) == static_cast<pj::Call*>(call.get()) && pjsua_call_is_active(slot)) {
            const auto result = pjsua_call_hangup(slot, PJSIP_SC_BUSY_HERE, nullptr, nullptr);
            if (result != PJ_SUCCESS) log::debug("rejecting incoming call failed");
        }
        // Keep the owner alive until idle; callbacks during hangup cannot erase the local owner.
        retired_rejections_.push_back(std::move(call));
        reap_rejections();
    });
}

void AccountManager::rejection_finished(int slot, uint64_t generation, const RejectedCall* expected) {
    auto found = pending_rejections_.find(slot);
    if (found != pending_rejections_.end() && found->second.get() == expected && found->second->generation() == generation)
        pending_rejections_.erase(found);
}

void AccountManager::reap_rejections() noexcept {
    const auto idle = [](const auto& call) {
        return pjsua_call_get_user_data(call->slot()) == nullptr && !pjsua_call_is_active(call->slot());
    };
    for (auto it = pending_rejections_.begin(); it != pending_rejections_.end();) {
        if (idle(it->second)) it = pending_rejections_.erase(it); else ++it;
    }
    for (auto it = retired_rejections_.begin(); it != retired_rejections_.end();) {
        if (idle(*it)) it = retired_rejections_.erase(it); else ++it;
    }
}

dg_status AccountManager::set_availability(dg_availability availability) {
    DG_ASSERT_ENGINE_THREAD();
    struct Previous { SipAccount* account; pj::PresenceStatus status; bool publishing; };
    std::vector<Previous> previous;
    previous.reserve(accounts_.size());
    try {
        for (auto& [id, account] : accounts_) {
            previous.push_back({account.get(), account->own_status(), account->publishing()});
            if (before_availability_) before_availability_(id);
            account->setOnlineStatus(own_presence(availability));
            account->set_publishing(true, true);
        }
    } catch (...) {
        const auto failure = std::current_exception();
        for (auto& saved : previous) {
            try {
                saved.account->set_publishing(saved.publishing);
                saved.account->setOnlineStatus(saved.status);
            } catch (...) { log::error("availability rollback failed for an account"); }
        }
        std::rethrow_exception(failure);
    }
    availability_ = availability;
    availability_enabled_ = true;
    return DG_OK;
}

dg_status AccountManager::set_registered(dg_account_id id, bool registered) {
    DG_ASSERT_ENGINE_THREAD();
    auto it = accounts_.find(id);
    if (it == accounts_.end()) return fail(DG_ERR_NOT_FOUND, "unknown account id " + std::to_string(id));
    SipAccount& account = *it->second;
    if (registered) {
        if (account.state() == DG_REG_IN_PROGRESS || account.unregister_pending()) {
            account.want_registration();  // undo a pending unregistration (REVIEW-001 R8)
            return DG_OK;
        }
        if (account.state() == DG_REG_REGISTERED) {
            account.refresh_registration();  // send a fresh REGISTER on the wire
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

AccountBinding AccountManager::binding_for(int32_t transport, bool v6) const {
    AccountBinding b;
    b.v6 = v6;
    b.transport_id = (transport == DG_TRANSPORT_UDP && !v6) ? -1 : engine_.transport_id(transport, v6);
    b.nat64 = v6 && !engine_.network_families().v4;
    return b;
}

std::optional<AccountBinding> AccountManager::binding(dg_account_id id) const {
    DG_ASSERT_ENGINE_THREAD();
    auto it = accounts_.find(id);
    if (it == accounts_.end()) return std::nullopt;
    return it->second->binding();
}

void AccountManager::post_to_account(dg_account_id id, std::function<void(SipAccount&)> fn) {
    engine_.post_task([this, id, fn = std::move(fn)] {
        auto it = accounts_.find(id);
        if (it != accounts_.end() && !shutting_down_) fn(*it->second);
    });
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
        engine_.handle_events(kPollSliceMs);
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
