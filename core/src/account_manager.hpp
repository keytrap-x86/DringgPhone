// Account model and SIP registration. Engine-thread confined (threading-model.md
// rule 1): every member function must run on the engine thread.
#pragma once

#include "retry_policy.hpp"

#include <dringg/dringg.h>

#include <chrono>
#include <cstdint>
#include <functional>
#include <map>
#include <memory>
#include <optional>
#include <random>
#include <string>
#include <string_view>
#include <vector>

namespace pj {
class Account;
}

namespace dringg {

class Engine;
class SipAccount;
class RejectedCall;

// Highest number of core accounts. PJSUA_MAX_ACC (16) also counts the local
// accounts PJSUA creates per transport, so fewer may fit; see add().
inline constexpr std::size_t kMaxAccounts = 16;
inline constexpr std::size_t kMaxFieldLength = 255;
// UDP keep-alive (CRLF to the registrar after a successful registration;
// PJSUA2 natConfig.udpKaIntervalSec). sip-engine.md S-3. TCP/TLS keep-alive is
// transport-wide and set by the engine (kTcpKeepAliveSec in engine.cpp).
inline constexpr unsigned kUdpKeepAliveSec = 15;

// PUSH-002: the X-Dringg-Call-Token of an incoming INVITE (a pjsip_msg*),
// lower case, or nullopt when the message has none, more than one, or one
// whose value is not exactly a UUID (validation::parse_call_token).
inline constexpr const char* kCallTokenHeader = "X-Dringg-Call-Token";
std::optional<std::string> gateway_call_token(const void* pjsip_msg);

// Validates `c` (string syntax, lengths, enum ranges). On failure sets the
// last error detail and returns DG_ERR_INVALID_ARG. Pure: no engine needed.
dg_status validate_account_config(const dg_account_config& c);

// What the call module needs to complete a bare destination ("1001" ->
// sip:1001@<domain>[;transport=tcp|tls]).
struct AccountRoute {
    std::string domain;                     // "host[:port]" as configured
    int32_t transport = DG_TRANSPORT_UDP;   // dg_transport value
};

// The address family an account signals over (CORE-041, sip-engine.md
// section 2). TCP/TLS accounts are always bound to the listener of that
// family (never unbound: a TCP/TLS account must never send over UDP); UDP
// accounts are unbound in IPv4 mode (transport_id -1, PJSIP picks UDP or UDP6
// per resolved address) and bound to UDP6 in IPv6 mode.
struct AccountBinding {
    bool v6 = false;
    int transport_id = -1;
    bool nat64 = false;  // IPv6 mode on a network without IPv4: PJSIP NAT64 mode
};

// Pure family decisions (unit-tested).
namespace addrsel {
enum class HostKind { name, v4, v6 };
// "[v6]:port" -> v6, dotted quad -> v4, anything else a host name.
HostKind host_kind(std::string_view host_port);
struct Inputs {
    HostKind kind = HostKind::name;
    bool have4 = true, have6 = true;  // the engine has a transport of the protocol in that family
    bool net4 = true, net6 = true;    // the network routes that family (Engine::network_families)
};
// The family a fresh registration attempt starts with: an IPv6 literal ->
// IPv6; otherwise IPv4 unless the network has no IPv4 (then IPv6, through
// NAT64 for IPv4-only servers) or no IPv4 transport exists.
bool initial_v6(const Inputs& in);
// Whether a failure without SIP response in `current_v6` is retried once in
// the other family within the same attempt.
bool can_fall_back(const Inputs& in, bool current_v6);
} // namespace addrsel

// How a live account is named in call history rows (copied at dg_account_add).
struct AccountIdentity {
    std::string uuid;   // dg_account_config.uuid, lower case; empty if none
    std::string label;  // "username@domain"
};

class AccountManager {
public:
    // Called (on the engine thread) for every incoming INVITE on an account,
    // with the push gateway's call token of the INVITE (PUSH-002; see
    // gateway_call_token) if it carries a valid one.
    // The handler owns the call from then on (answer / reject it).
    using IncomingCallHandler =
        std::function<void(dg_account_id, int pjsua_call_id, const std::optional<std::string>& push_token)>;
    // Called (on the engine thread) at the start of remove(), while the
    // pj::Account still exists, so calls on it can be ended first.
    using RemovalHandler = std::function<void(dg_account_id)>;
    // Called (on the engine thread, possibly inside a PJSUA callback) when an
    // account's network-change registration has an outcome (or the account
    // does not register), with its PJSUA account id: its calls may now be
    // re-INVITEd. See Engine network-change recovery.
    using RecoveryHandler = std::function<void(int pjsua_account_id)>;

    explicit AccountManager(Engine& engine);
    ~AccountManager();
    AccountManager(const AccountManager&) = delete;
    AccountManager& operator=(const AccountManager&) = delete;

    dg_status add(const dg_account_config& config, dg_account_id& out_id);
    dg_status remove(dg_account_id id);
    dg_status set_registered(dg_account_id id, bool registered);
    dg_status set_availability(dg_availability availability);
    void reject_incoming(pj::Account& account, int slot);
    void reap_rejections() noexcept;
    dg_availability availability() const { return availability_; }
    bool availability_enabled() const { return availability_enabled_; }
    void set_before_availability_for_testing(std::function<void(dg_account_id)> hook) { before_availability_ = std::move(hook); }

    // For other modules (calls). nullptr if unknown. Never cache the pointer
    // across tasks: the account may be removed.
    pj::Account* find(dg_account_id id);
    // nullptr if unknown. Same caching rule as find().
    const AccountRoute* route(dg_account_id id) const;
    // uuid and label of the account, nullptr if unknown. Same caching rule.
    const AccountIdentity* identity(dg_account_id id) const;
    // The account's current family binding (tests / diagnostics).
    std::optional<AccountBinding> binding(dg_account_id id) const;
    // The binding of a `transport` account in one family (engine thread).
    AccountBinding binding_for(int32_t transport, bool v6) const;

    // Without a handler, incoming calls are rejected with 486.
    void set_incoming_call_handler(IncomingCallHandler handler);
    void set_removal_handler(RemovalHandler handler);
    void set_recovery_handler(RecoveryHandler handler);

    // ---- Network change (dg_engine_handle_network_change, engine.cpp) ----
    // Before Endpoint::handleIpChange: cancels every pending retry, resets
    // every back-off, and marks registrations PJSUA starts from now on as
    // network-change re-registrations (IN_PROGRESS "re-registering after
    // network change"). Transport disconnects are expected meanwhile.
    void begin_network_change();
    // After handleIpChange settled: every account that wants registration and
    // that PJSUA did not re-register is registered now; accounts that do not
    // register report their recovery outcome at once (RecoveryHandler).
    void finish_network_change();

    // A connection-oriented transport (TCP/TLS) was disconnected (engine
    // transport-state hook, engine thread, inside PJSIP's transport callback).
    // A REGISTERED account whose registration used it reports FAILED (0,
    // "connection to the registrar lost") and the retry policy takes over.
    void on_transport_disconnected(const void* transport);

    // Shutdown support. Cancels every pending retry (none is started any
    // more), unregisters every registered/registering account and pumps
    // libHandleEvents until all settled or `max_wait` elapsed.
    void unregister_all(std::chrono::milliseconds max_wait);
    // Removes every account (emitting final NONE events). Idempotent.
    void destroy_all() noexcept;

private:
    friend class SipAccount;
    friend class RejectedCall;
    void rejection_finished(int slot, uint64_t generation, const RejectedCall* expected);
    const IncomingCallHandler& incoming_handler() const { return incoming_handler_; }
    double unit_random();  // uniform [0, 1) for retry jitter
    // Runs `fn` on the account from the command loop (outside PJSIP
    // callbacks), unless it was removed meanwhile.
    void post_to_account(dg_account_id id, std::function<void(SipAccount&)> fn);
    void notify_recovered(int pjsua_account_id);

    Engine& engine_;
    uint64_t next_rejection_ = 1;
    std::map<int, std::unique_ptr<RejectedCall>> pending_rejections_;
    std::vector<std::unique_ptr<RejectedCall>> retired_rejections_;
    std::map<dg_account_id, std::unique_ptr<SipAccount>> accounts_;
    std::map<dg_account_id, AccountRoute> routes_;
    std::map<dg_account_id, AccountIdentity> identities_;
    dg_account_id next_id_ = 1;
    IncomingCallHandler incoming_handler_;
    RemovalHandler removal_handler_;
    RecoveryHandler recovery_handler_;
    bool in_network_change_ = false;  // between begin_ and finish_network_change
    dg_availability availability_ = DG_AVAILABILITY_AVAILABLE;
    bool availability_enabled_ = false;
    std::function<void(dg_account_id)> before_availability_;
    bool shutting_down_ = false;      // unregister_all() ran: no retries any more
    std::mt19937 rng_{std::random_device{}()};
};

} // namespace dringg
