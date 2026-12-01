#include "presence_manager.hpp"
#include "account_manager.hpp"
#include "call_manager.hpp"
#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"
#include "validate.hpp"
#include <pjsua2.hpp>
#include <cstring>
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

namespace {
constexpr size_t kMaxPidfBytes = 64 * 1024;

std::string_view local_name(const pj_str_t& name) {
    std::string_view full(name.ptr ? name.ptr : "", name.ptr ? static_cast<size_t>(name.slen) : 0);
    const auto colon = full.rfind(':');
    return colon == std::string_view::npos ? full : full.substr(colon + 1);
}
template <class Fn> void for_each_child(const pj_xml_node* parent, Fn&& fn) {
    for (auto* n = parent->node_head.next; n != reinterpret_cast<const pj_xml_node*>(&parent->node_head); n = n->next) fn(n);
}
const pj_xml_node* child(const pj_xml_node* parent, std::string_view name) {
    const pj_xml_node* found = nullptr;
    for_each_child(parent, [&](const pj_xml_node* n) { if (!found && local_name(n->name) == name) found = n; });
    return found;
}
std::string_view trim(std::string_view text) {
    constexpr std::string_view ws = " \t\r\n";
    const auto first = text.find_first_not_of(ws);
    if (first == std::string_view::npos) return {};
    return text.substr(first, text.find_last_not_of(ws) - first + 1);
}
bool iequals(std::string_view a, std::string_view b) {
    if (a.size() != b.size()) return false;
    for (size_t i = 0; i < a.size(); ++i) {
        const auto x = static_cast<unsigned char>(a[i]), y = static_cast<unsigned char>(b[i]);
        if ((x >= 'A' && x <= 'Z' ? x + 32 : x) != (y >= 'A' && y <= 'Z' ? y + 32 : y)) return false;
    }
    return true;
}
} // namespace

PidfFacts read_pidf(pj_pool_t* pool, const char* body, size_t length) {
    PidfFacts facts;
    if (!pool || !body || length == 0 || length > kMaxPidfBytes) return facts;
    // pj_xml_parse scans in place: parse a pool copy, never the received buffer.
    auto* copy = static_cast<char*>(pj_pool_alloc(pool, length + 1));
    if (!copy) return facts;
    std::memcpy(copy, body, length);
    copy[length] = '\0';
    const pj_xml_node* root = pj_xml_parse(pool, copy, length);
    if (!root || local_name(root->name) != "presence") return facts;
    facts.parsed = true;
    const pj_xml_node* note = nullptr;
    // Same note order as PJSIP's pjrpid_get_element, so the note matches the event's reason.
    if (const auto* person = child(root, "person")) {
        const auto scan = [&](const pj_xml_node* activities) {
            if (!activities) return;
            if (!note) note = child(activities, "note");
            for_each_child(activities, [&](const pj_xml_node* n) {
                const auto name = local_name(n->name);
                if (name == "on-the-phone") facts.on_the_phone = true;
                if (name == "busy") facts.busy = true;
            });
        };
        scan(child(person, "activities"));                                  // RFC 4480 (res_pjsip)
        if (const auto* status = child(person, "status")) scan(child(status, "activities")); // chan_sip
        if (!note) note = child(person, "note");
    }
    if (!note) if (const auto* tuple = child(root, "tuple")) note = child(tuple, "note");
    if (!note) note = child(root, "note");
    if (note && note->content.ptr) facts.note.assign(note->content.ptr, static_cast<size_t>(note->content.slen));
    return facts;
}

bool is_ringing_note(std::string_view note) {
    // Documented PBX texts only. Asterisk (res_pjsip presence_xml.c and chan_sip) sends "Ringing"
    // for AST_EXTENSION_RINGING and RINGING|INUSE (call waiting). Never a substring match.
    return iequals(trim(note), "Ringing");
}

bool is_in_call_note(std::string_view note) {
    // Asterisk's texts for AST_EXTENSION_INUSE / BUSY and ONHOLD (res_pjsip and chan_sip).
    const auto text = trim(note);
    return iequals(text, "On the phone") || iequals(text, "On hold");
}

dg_presence_state refine_presence(dg_presence_state base, const PidfFacts& pidf) {
    if (base != DG_PRESENCE_AVAILABLE && base != DG_PRESENCE_BUSY && base != DG_PRESENCE_AWAY) return base;
    if (!pidf.parsed) return base;
    // RFC 4480 on-the-phone: a call for sure; only the documented ringing text makes it RINGING.
    if (pidf.on_the_phone) return is_ringing_note(pidf.note) ? DG_PRESENCE_RINGING : DG_PRESENCE_IN_CALL;
    // A generic busy activity (chan_sip's form) is a call only with one of Asterisk's exact texts.
    if (pidf.busy && is_ringing_note(pidf.note)) return DG_PRESENCE_RINGING;
    if (pidf.busy && is_in_call_note(pidf.note)) return DG_PRESENCE_IN_CALL;
    return base;
}

dg_presence_state map_presence(const pj::BuddyInfo& info, bool has_notify, const PidfFacts& pidf) {
    return refine_presence(map_presence(info, has_notify), pidf);
}

class SipBuddy final : public pj::Buddy {
public:
    SipBuddy(Engine& engine, dg_presence_id id, dg_account_id account, std::string uri)
        : engine(engine), id(id), account(account), uri(std::move(uri)) {}
    void onBuddyState() override {
        has_notify = true;
        changed();
    }
    void onBuddyEvSubState(pj::OnBuddyEvSubStateParam& prm) override {
        capture_pidf(prm.e);
        try { if (getInfo().subState != PJSIP_EVSUB_STATE_ACTIVE) { has_notify = false; pidf = {}; } }
        catch (...) { has_notify = false; pidf = {}; }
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
    PidfFacts pidf; // from the latest NOTIFY; reset with has_notify
    std::optional<std::tuple<dg_presence_state, int, std::string>> last;
private:
    // Engine thread (PJSIP callbacks run inside libHandleEvents). Each received NOTIFY replaces the
    // facts of the previous one; anything else (SUBSCRIBE responses, timers) leaves them alone.
    void capture_pidf(const pj::SipEvent& e) noexcept {
        if (e.type != PJSIP_EVENT_TSX_STATE || e.body.tsxState.type != PJSIP_EVENT_RX_MSG) return;
        auto* rdata = static_cast<pjsip_rx_data*>(e.body.tsxState.src.rdata.pjRxData);
        const pjsip_msg* msg = rdata ? rdata->msg_info.msg : nullptr;
        if (!msg || msg->type != PJSIP_REQUEST_MSG ||
            pjsip_method_cmp(&msg->line.req.method, pjsip_get_notify_method()) != 0) return;
        // PJSIP keeps the previous status for a NOTIFY without a body (pres_on_evsub_rx_notify):
        // keep the matching facts too. A NOTIFY PJSIP rejected never reaches this callback.
        const auto* body = msg->body;
        if (!body) return;
        pidf = {};
        static const pj_str_t kApplication = pj_str(const_cast<char*>("application"));
        static const pj_str_t kPidf = pj_str(const_cast<char*>("pidf+xml"));
        if (!body->data || pj_stricmp(&body->content_type.type, &kApplication) != 0 ||
            pj_stricmp(&body->content_type.subtype, &kPidf) != 0) return;
        try { pidf = read_pidf(rdata->tp_info.pool, static_cast<const char*>(body->data), body->len); }
        catch (...) { pidf = {}; }
    }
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
        const auto state = map_presence(info, buddy.has_notify, buddy.pidf);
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
        buddy->pidf = {};
        buddy->emit(DG_PRESENCE_UNKNOWN, 0, "Network changed; waiting for fresh server presence");
    }
}
} // namespace dringg
