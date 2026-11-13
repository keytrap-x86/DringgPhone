// Call model: outgoing/incoming calls, state + media events, hold, mute, DTMF,
// statistics. Engine-thread confined (threading-model.md rule 1): every member
// function runs on the engine thread. The only exception is SipCall's DTMF
// callback, which may fire on a PJSIP media thread and does nothing but
// Engine::post_task (rule 8).
//
// pj::Call lifetime scheme
// ------------------------
// A pj::Call must never be deleted inside one of its own callbacks, and its
// destructor touches the PJSUA slot it was created for (clears the slot's
// user data and hangs the slot up if it is still active). So:
//  1. On DISCONNECTED (or when a call is force-ended) the call's id is removed
//     from the live map -- after that every dg_call_* returns NOT_FOUND -- and
//     its owning pointer moves to `graveyard_`. Nothing else holds a pointer.
//  2. reap() deletes graveyard entries. It runs only at points outside every
//     PJSUA2 callback: after each libHandleEvents slice / command batch
//     (Engine::after_poll_slice) and at the start of make / incoming handling.
//  3. An entry is deleted only when its PJSUA slot is idle (no user data and
//     not active), so the destructor cannot clobber a newer call that reused
//     the slot; otherwise it waits for a later reap(). destroy_all() (engine
//     shutdown, after every call was hung up) deletes whatever remains.
#pragma once

#include <dringg/dringg.h>

#include <cstddef>
#include <map>
#include <memory>
#include <string>
#include <string_view>
#include <vector>

namespace dringg {

class Engine;
class SipCall;

// Highest number of simultaneous core calls (dg_call_make -> DG_ERR_LIMIT,
// incoming beyond it -> 486). Below PJSUA_MAX_CALLS on purpose, see engine.cpp.
inline constexpr std::size_t kMaxCalls = 4;
inline constexpr std::size_t kMaxDestinationLength = 255;
inline constexpr std::size_t kMaxDtmfDigits = 32;

// Pure validation helpers (set the last error detail on failure).
dg_status validate_call_destination(const char* destination);
dg_status validate_dtmf_digits(const char* digits);

class CallManager {
public:
    explicit CallManager(Engine& engine);  // registers the account hooks
    ~CallManager();                        // destroy_all(), unregisters the hooks
    CallManager(const CallManager&) = delete;
    CallManager& operator=(const CallManager&) = delete;

    dg_status make(dg_account_id account, const char* destination, dg_call_id& out_id);
    dg_status answer(dg_call_id id);
    dg_status hangup(dg_call_id id, int32_t sip_status);
    dg_status set_hold(dg_call_id id, bool hold);
    dg_status set_mute(dg_call_id id, bool mute);
    dg_status send_dtmf(dg_call_id id, const char* digits);
    dg_status get_stats(dg_call_id id, dg_call_stats& out);

    // Deletes graveyard calls whose PJSUA slot is idle. Never call it from
    // inside a PJSUA2 callback.
    void reap() noexcept;
    // Shutdown step 1: hangs up every live call (ENDED events queued).
    void hangup_all() noexcept;
    // Shutdown step 2: ends anything left and deletes every pj::Call.
    void destroy_all() noexcept;

private:
    friend class SipCall;

    void on_incoming(dg_account_id account, int pjsua_call_id);
    void on_account_removed(dg_account_id account) noexcept;
    void on_dtmf(dg_call_id id, char digit);
    // SipCall reached ENDED: drop the id, keep the object until reap().
    void retire(dg_call_id id);
    // Hangs up; if PJSUA refuses, ends the call locally so ENDED still fires.
    void terminate(SipCall& call, int sip_status) noexcept;
    SipCall* find(dg_call_id id);

    Engine& engine_;
    std::map<dg_call_id, std::unique_ptr<SipCall>> live_;
    std::vector<std::unique_ptr<SipCall>> graveyard_;
    dg_call_id next_id_ = 1;  // never reused within the engine lifetime
};

} // namespace dringg
