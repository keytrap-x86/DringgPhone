// Account model and SIP registration. Engine-thread confined (threading-model.md
// rule 1): every member function must run on the engine thread.
#pragma once

#include <dringg/dringg.h>

#include <chrono>
#include <cstdint>
#include <functional>
#include <map>
#include <memory>
#include <string>

namespace pj {
class Account;
}

namespace dringg {

class Engine;
class SipAccount;

// Highest number of core accounts. PJSUA_MAX_ACC (16) also counts the local
// accounts PJSUA creates per transport, so fewer may fit; see add().
inline constexpr std::size_t kMaxAccounts = 16;
inline constexpr std::size_t kMaxFieldLength = 255;

// Validates `c` (string syntax, lengths, enum ranges). On failure sets the
// last error detail and returns DG_ERR_INVALID_ARG. Pure: no engine needed.
dg_status validate_account_config(const dg_account_config& c);

// What the call module needs to complete a bare destination ("1001" ->
// sip:1001@<domain>[;transport=tcp|tls]).
struct AccountRoute {
    std::string domain;                     // "host[:port]" as configured
    int32_t transport = DG_TRANSPORT_UDP;   // dg_transport value
};

// How a live account is named in call history rows (copied at dg_account_add).
struct AccountIdentity {
    std::string uuid;   // dg_account_config.uuid, lower case; empty if none
    std::string label;  // "username@domain"
};

class AccountManager {
public:
    // Called (on the engine thread) for every incoming INVITE on an account.
    // The handler owns the call from then on (answer / reject it).
    using IncomingCallHandler = std::function<void(dg_account_id, int pjsua_call_id)>;
    // Called (on the engine thread) at the start of remove(), while the
    // pj::Account still exists, so calls on it can be ended first.
    using RemovalHandler = std::function<void(dg_account_id)>;

    explicit AccountManager(Engine& engine);
    ~AccountManager();
    AccountManager(const AccountManager&) = delete;
    AccountManager& operator=(const AccountManager&) = delete;

    dg_status add(const dg_account_config& config, dg_account_id& out_id);
    dg_status remove(dg_account_id id);
    dg_status set_registered(dg_account_id id, bool registered);

    // For other modules (calls). nullptr if unknown. Never cache the pointer
    // across tasks: the account may be removed.
    pj::Account* find(dg_account_id id);
    // nullptr if unknown. Same caching rule as find().
    const AccountRoute* route(dg_account_id id) const;
    // uuid and label of the account, nullptr if unknown. Same caching rule.
    const AccountIdentity* identity(dg_account_id id) const;

    // Without a handler, incoming calls are rejected with 486.
    void set_incoming_call_handler(IncomingCallHandler handler);
    void set_removal_handler(RemovalHandler handler);

    // Shutdown support. Unregisters every registered/registering account and
    // pumps libHandleEvents until all settled or `max_wait` elapsed.
    void unregister_all(std::chrono::milliseconds max_wait);
    // Removes every account (emitting final NONE events). Idempotent.
    void destroy_all() noexcept;

private:
    friend class SipAccount;
    const IncomingCallHandler& incoming_handler() const { return incoming_handler_; }

    Engine& engine_;
    std::map<dg_account_id, std::unique_ptr<SipAccount>> accounts_;
    std::map<dg_account_id, AccountRoute> routes_;
    std::map<dg_account_id, AccountIdentity> identities_;
    dg_account_id next_id_ = 1;
    IncomingCallHandler incoming_handler_;
    RemovalHandler removal_handler_;
};

} // namespace dringg
