#include "presence_manager.hpp"
#include "account_manager.hpp"
#include "call_manager.hpp"
#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"
#include "validate.hpp"
#include <pjsua2.hpp>
#include <limits>
#include <tuple>

namespace dringg {
static_assert(DG_MAX_PRESENCE_SUBSCRIPTIONS <= PJSUA_MAX_BUDDIES);

dg_presence_state map_presence(const pj::BuddyInfo& info, bool has_notify) {
    if (!has_notify || info.subState != PJSIP_EVSUB_STATE_ACTIVE) return DG_PRESENCE_UNKNOWN;
    if (info.presStatus.status == PJSUA_BUDDY_STATUS_OFFLINE) return DG_PRESENCE_OFFLINE;
    if (info.presStatus.status != PJSUA_BUDDY_STATUS_ONLINE) return DG_PRESENCE_UNKNOWN;
    if (info.presStatus.activity == PJRPID_ACTIVITY_BUSY) return DG_PRESENCE_BUSY;
    if (info.presStatus.activity == PJRPID_ACTIVITY_AWAY) return DG_PRESENCE_AWAY;
    return DG_PRESENCE_AVAILABLE;
}

class SipBuddy final : public pj::Buddy {
public:
    SipBuddy(Engine& engine, dg_presence_id id, dg_account_id account, std::string uri)
        : engine(engine), id(id), account(account), uri(std::move(uri)) {}
    void onBuddyState() override {
        has_notify = true;
        changed();
    }
    void onBuddyEvSubState(pj::OnBuddyEvSubStateParam&) override {
        try { if (getInfo().subState != PJSIP_EVSUB_STATE_ACTIVE) has_notify = false; }
        catch (...) { has_notify = false; }
        changed();
    }
    void emit(dg_presence_state state, int status, const std::string& reason, bool force = false) {
        const auto summary = std::make_tuple(state, status, validation::sanitize_text(reason, 256));
        if (!force && last == summary) return;
        Event event;
        event.type = DG_EVENT_PRESENCE; event.presence_id = id; event.account_id = account;
        event.presence_state = state; event.remote_uri = uri; event.sip_status = status;
        event.reason = std::get<2>(summary);
        engine.post_event(std::move(event));
        last = summary;
    }
    Engine& engine;
    dg_presence_id id;
    dg_account_id account;
    std::string uri;
    bool muted = false;
    bool has_notify = false;
    std::optional<std::tuple<dg_presence_state, int, std::string>> last;
private:
    void changed() noexcept {
        if (muted) return;
        try {
            auto* owner = &engine; const auto subscription = id;
            engine.post_task([owner, subscription] {
                if (auto* presence = owner->presence()) presence->refresh(subscription);
            });
        } catch (...) { log::safe::error({"could not queue presence update"}); }
    }
};

PresenceManager::PresenceManager(Engine& engine) : engine_(engine) {
    retired_native_.reserve(DG_MAX_PRESENCE_SUBSCRIPTIONS);
}
PresenceManager::~PresenceManager() { destroy_all(); }

dg_status PresenceManager::subscribe(dg_account_id account, const char* destination, dg_presence_id& out) {
    DG_ASSERT_ENGINE_THREAD();
    out = DG_INVALID_ID;
    if (auto status = validate_call_destination(destination); status != DG_OK) return status;
    auto* acc = engine_.accounts().find(account);
    const auto* route = engine_.accounts().route(account);
    if (!acc || !route) return fail(DG_ERR_NOT_FOUND, "unknown presence account");
    std::string uri;
    if (auto status = complete_destination(destination, *route, uri); status != DG_OK) return status;
    for (const auto& [_, buddy] : buddies_) {
        if (!buddy->muted && buddy->account == account && buddy->uri == uri) return fail(DG_ERR_ALREADY_EXISTS, "presence subscription already exists");
    }
    // A rapid account/contact switch may refill the cap before the next 100 ms poll retry.
    // Reclaim transiently blocked retirement once before reporting a permanent-looking limit.
    if (buddies_.size() + retired_native_.size() >= DG_MAX_PRESENCE_SUBSCRIPTIONS) reap(true);
    if (buddies_.size() + retired_native_.size() >= DG_MAX_PRESENCE_SUBSCRIPTIONS || next_id_ > std::numeric_limits<int32_t>::max()) {
        return fail(DG_ERR_LIMIT, "presence subscription limit reached");
    }
    const auto id = static_cast<dg_presence_id>(next_id_++);
    auto buddy = std::make_unique<SipBuddy>(engine_, id, account, uri);
    pj::BuddyConfig config; config.uri = uri; config.subscribe = false; config.subscribe_dlg_event = false;
    buddy->create(*acc, config);
    auto* raw = buddy.get();
    buddies_.emplace(id, std::move(buddy));
    try { raw->subscribePresence(true); }
    catch (...) { raw->muted = true; destroy_buddy(buddies_.find(id)); throw; }
    out = id;
    raw->emit(DG_PRESENCE_UNKNOWN, 0, "Waiting for server presence", true);
    return DG_OK;
}

dg_status PresenceManager::unsubscribe(dg_presence_id id) {
    DG_ASSERT_ENGINE_THREAD();
    auto it = buddies_.find(id);
    if (it == buddies_.end() || it->second->muted) return fail(DG_ERR_NOT_FOUND, "unknown presence subscription");
    auto& buddy = *it->second;
    buddy.muted = true;
    // Local retirement is immediate, even if the wire unsubscribe or native deletion fails.
    // Retain ownership privately until cleanup succeeds; apps need not remember an abandoned ID.
    buddy.emit(DG_PRESENCE_UNKNOWN, 0, "Presence monitoring stopped", true);
    reap(true);
    return DG_OK;
}

dg_status PresenceManager::remove_account(dg_account_id account) {
    for (auto it = buddies_.begin(); it != buddies_.end();) {
        const auto id = it->first;
        const bool matches = it->second->account == account && !it->second->muted;
        ++it;
        if (matches) {
            auto& buddy = *buddies_.at(id);
            buddy.muted = true;
            buddy.emit(DG_PRESENCE_UNKNOWN, 0, "Presence monitoring stopped", true);
        }
    }
    reap(true);
    for (const auto& [_, buddy] : buddies_) if (buddy->account == account)
        return fail(DG_ERR_SIP, "presence cleanup pending; retry account removal");
    for (const auto& retired : retired_native_) if (retired.account == account)
        return fail(DG_ERR_SIP, "presence cleanup pending; retry account removal");
    return DG_OK;
}

void PresenceManager::refresh(dg_presence_id id) {
    const auto it = buddies_.find(id);
    if (it == buddies_.end() || it->second->muted) return;
    auto& buddy = *it->second;
    try {
        const auto info = buddy.getInfo();
        const auto state = map_presence(info, buddy.has_notify);
        const bool active = info.subState == PJSIP_EVSUB_STATE_ACTIVE;
        const int status = active ? 0 : static_cast<int>(info.subTermCode);
        buddy.emit(state, status, active ? info.presStatus.note : info.subTermReason);
    } catch (...) { buddy.emit(DG_PRESENCE_UNKNOWN, 0, "Presence information unavailable"); }
}

void PresenceManager::destroy_buddy(Buddies::iterator it) noexcept {
    const RetiredNative retired{it->second->getId(), it->second->account};
    // Let PJSUA2 free its private BuddyUserData and detach the account's buddy list first.
    // Calling pjsua_buddy_del before this destructor would leak that private ownership.
    buddies_.erase(it);
    if (pjsua_buddy_is_valid(retired.slot)) retired_native_.push_back(retired);
}

void PresenceManager::reap(bool force) noexcept {
    const auto now = std::chrono::steady_clock::now();
    if (!force && now < retry_at_) return;
    retry_at_ = now + std::chrono::milliseconds(100);
    for (auto it = buddies_.begin(); it != buddies_.end();) {
        auto current = it++;
        if (!current->second->muted) continue;
        try {
            if (before_unsubscribe_) before_unsubscribe_();
            current->second->subscribePresence(false);
            destroy_buddy(current);
        } catch (...) {
            // Remains muted and owned; next poll retries, without delivering stale state.
        }
    }
    std::erase_if(retired_native_, [](const RetiredNative& retired) {
        return !pjsua_buddy_is_valid(retired.slot) || pjsua_buddy_del(retired.slot) == PJ_SUCCESS;
    });
}

void PresenceManager::destroy_all() noexcept {
    for (auto& [_, buddy] : buddies_) buddy->muted = true;
    while (!buddies_.empty()) destroy_buddy(buddies_.begin());
    // The pinned PJSUA2 destructor clears userdata without locking before attempting deletion.
    // Even a persistent native lock failure therefore leaves no callbacks pointing at freed C++
    // objects. The endpoint's libDestroy owns any raw slots still pending at final shutdown.
    reap(true);
    if (!retired_native_.empty()) log::safe::error({"presence native cleanup deferred to endpoint shutdown"});
    retired_native_.clear();
}

void PresenceManager::invalidate_network() {
    for (auto& [_, buddy] : buddies_) {
        if (buddy->muted) continue;
        buddy->has_notify = false;
        buddy->emit(DG_PRESENCE_UNKNOWN, 0, "Network changed; waiting for fresh server presence");
    }
}
} // namespace dringg
