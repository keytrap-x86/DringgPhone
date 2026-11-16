#pragma once
#include <dringg/dringg.h>
#include <pjsua2/presence.hpp>
#include <map>
#include <memory>
#include <string>
#include <chrono>
#include <functional>
#include <vector>

namespace dringg {
class Engine;
class SipBuddy;

// Pure mapping: unavailable/terminated subscriptions never mean a remote peer is offline.
dg_presence_state map_presence(const pj::BuddyInfo& info, bool has_notify);

class PresenceManager {
public:
    explicit PresenceManager(Engine& engine);
    ~PresenceManager();
    dg_status subscribe(dg_account_id account, const char* destination, dg_presence_id& out);
    dg_status unsubscribe(dg_presence_id id);
    dg_status remove_account(dg_account_id account); // account stays alive until native cleanup finishes
    void destroy_all() noexcept;
    void reap(bool force = false) noexcept; // retry retired subscriptions outside PJSIP callbacks
    void refresh(dg_presence_id id); // queued callback; stale IDs ignored
    void invalidate_network(); // no cached status survives a path change without a new NOTIFY
    // Engine-thread test seam: inject an unsubscribe failure without touching the SIP stack.
    void set_before_unsubscribe_for_testing(std::function<void()> hook) { before_unsubscribe_ = std::move(hook); }
private:
    struct RetiredNative { int slot; dg_account_id account; };
    using Buddies = std::map<dg_presence_id, std::unique_ptr<SipBuddy>>;
    void destroy_buddy(Buddies::iterator it) noexcept;
    Engine& engine_;
    Buddies buddies_;
    std::vector<RetiredNative> retired_native_; // PJSUA2 detached userdata, but native delete needs retry
    std::chrono::steady_clock::time_point retry_at_{};
    std::function<void()> before_unsubscribe_;
    int64_t next_id_ = 1;
};
} // namespace dringg
