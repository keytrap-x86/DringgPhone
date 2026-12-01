#pragma once
#include <dringg/dringg.h>
#include <pjsua2/presence.hpp>
#include <map>
#include <memory>
#include <string>
#include <string_view>
#include <chrono>
#include <functional>
#include <vector>

namespace dringg {
class Engine;
class SipBuddy;

// The parts of a received PIDF body (RFC 3863, RPID RFC 4480) that PJSIP's own parser drops.
// parsed = false (no/unsupported/malformed body) means "no extra facts": today's mapping applies.
struct PidfFacts {
    bool parsed = false;
    // Activities in <person><activities> (RFC 4480, res_pjsip) or <person><status><activities>
    // (Asterisk chan_sip), any namespace prefix.
    bool on_the_phone = false; // <on-the-phone/>
    bool busy = false;         // <busy/>
    std::string note;          // first note in PJSIP's order: activities, person, tuple, document
};
// Pure; allocates only from pool. Never classifies from text outside the elements above.
PidfFacts read_pidf(pj_pool_t* pool, const char* body, size_t length);

// Pure mapping: unavailable/terminated subscriptions never mean a remote peer is offline.
dg_presence_state map_presence(const pj::BuddyInfo& info, bool has_notify);
// Same, refined by the raw PIDF; UNKNOWN/OFFLINE are never refined. Open (AVAILABLE/BUSY/AWAY) +
// on-the-phone -> RINGING when the note is a documented ringing text, IN_CALL otherwise. Open + busy
// -> RINGING / IN_CALL only with an exact documented Asterisk note, otherwise unchanged.
dg_presence_state map_presence(const pj::BuddyInfo& info, bool has_notify, const PidfFacts& pidf);
dg_presence_state refine_presence(dg_presence_state base, const PidfFacts& pidf);
bool is_ringing_note(std::string_view note); // exact known PBX texts only ("Ringing"), case-insensitive
bool is_in_call_note(std::string_view note); // "On the phone", "On hold" (Asterisk), case-insensitive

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
