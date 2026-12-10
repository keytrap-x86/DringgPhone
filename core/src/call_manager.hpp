// Call model: outgoing/incoming calls, state + media events, hold, mute, DTMF,
// statistics. Engine-thread confined (threading-model.md rule 1): every member
// function runs on the engine thread. The only exception is the received-DTMF
// path, which starts on a PJSIP media thread (see "Received DTMF" below).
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
//     (Engine::after_poll_slice) and at the start of make. Incoming handling
//     runs inside PJSUA's on_incoming_call, so it only collects the graveyard
//     (collect_graveyard); transfer housekeeping never runs there (S10).
//  3. An entry is deleted only when its own PJSUA slot (the slot it was bound
//     to, not whatever pj::Call::getId() says now) is idle (no user data and
//     not active), so the destructor cannot clobber a newer call that reused
//     the slot; otherwise it waits for a later reap(). destroy_all() (engine
//     shutdown, after every call was hung up) deletes whatever remains.
//
// Slot sweep (REVIEW-001 R1/R2/R19)
// ---------------------------------
// PJSUA can (a) create a call slot that carries an existing call's pj::Call
// as user data (REFER-initiated call, INVITE/Replaces -- both rejected by
// SipCall, but PJSUA skips the application callbacks for a call that is
// already hanging up), after which Call::lookup() rewrites that pj::Call's id;
// and (b) end a call without any onCallState (async media-init failure:
// reset_call() clears the slot). reap() first sweeps: (a) every PJSUA slot
// whose user data is one of our calls but which is not that call's own slot is
// detached (user data cleared) and hung up, and the call's id is restored;
// (b) every live call whose own slot no longer carries it gets ENDED (once).
//
// Received DTMF (REVIEW-001 R14/R15)
// ----------------------------------
// PJSUA2's Endpoint::on_dtmf_event runs on the media thread and dereferences
// the pj::Call (Call::lookup, onDtmfEvent, onDtmfDigit) with no lock against
// the engine thread deleting it. CallManager replaces that PJSUA callback with
// deliver_media_dtmf(), which reads only a static slot -> call-id table of
// atomics and posts a task carrying plain values; no call object is reachable
// from the media thread. Per slot at most kMaxQueuedDtmf digits may wait in
// the command queue, and per call a token bucket (DtmfLimiter) bounds the
// digits turned into events; the rest is dropped, counted, logged once (WARN).
//
// Audio focus (CORE-032)
// ----------------------
// At most one call -- the focused call, `focus_` -- is connected to the sound
// device (conference bridge slot 0). The focus moves only through user
// action: dg_call_answer, dg_call_set_hold(call, 0), and an outgoing call
// whose media starts (early media included) or that is answered. Moving the
// focus first disconnects every other call from the device and puts every
// other ACTIVE call whose media flows on local hold (re-INVITE sendonly); an
// incoming call answered but not yet confirmed (no ACK) is held once it is.
// A rejected or impossible automatic hold leaves that call ACTIVE with its
// negotiated media state (truthful) but without the device. Ending the
// focused call clears the focus; nothing is resumed automatically. All focus
// decisions live in CallManager::focus_on() / on_confirmed() / has_focus();
// SipCall::sync_device() applies "focused && media flows" to the bridge. A
// later conference group (CORE-033) replaces the single id with its members.
// Bridge port 0 is PJSUA's null device until the real sound device has been
// opened off the engine thread (CORE-038, audio_open.hpp) and swapped in; the
// links are made against port 0 either way, so nothing here waits for it.
//
// Blind transfer (CORE-030)
// -------------------------
// dg_call_transfer: transfer() validates the destination exactly as make()
// does (complete_destination()), then SipCall::do_transfer() checks the call is
// ACTIVE and hands the call's PJSUA slot to `transfers_` (call_transfer.hpp),
// which owns the REFER subscription inside the call's dialog -- no new pj::Call.
// SipCall reports ENDED through on_call_ending() first, so a pending transfer is
// reported FAILED before ENDED; reap() runs CallTransfers::tick() (timeouts,
// dropping finished subscriptions) and hangs up calls whose transfer succeeded
// when the peer did not send BYE within the grace time. Incoming REFER and
// INVITE/Replaces (transferee / target roles) are still declined with 603.
#pragma once

#include "call_transfer.hpp"

#include <dringg/dringg.h>

#include <chrono>
#include <cstddef>
#include <cstdint>
#include <map>
#include <memory>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

namespace dringg {

class Engine;
struct AccountRoute;
// Shared account-aware URI completion for calling, transfers and presence. Engine thread only.
dg_status complete_destination(const char* destination, const AccountRoute& route, std::string& uri);
class SipCall;

// Highest number of simultaneous core calls (dg_call_make -> DG_ERR_LIMIT,
// incoming beyond it -> 486). Below PJSUA_MAX_CALLS on purpose, see engine.cpp.
inline constexpr std::size_t kMaxCalls = 4;
inline constexpr std::size_t kMaxDestinationLength = 255;
inline constexpr std::size_t kMaxDtmfDigits = 32;
// Received DTMF digits per PJSUA slot that may be queued for the engine thread.
inline constexpr uint32_t kMaxQueuedDtmf = 16;

// Pure validation helpers (set the last error detail on failure).
dg_status validate_call_destination(const char* destination);
dg_status validate_dtmf_digits(const char* digits);
dg_status validate_recording_path(const char* output_path);

// Token bucket for received DTMF digits of one call: a burst of kBurst digits,
// refilled at kPerSecond digits per second (RFC 4733 senders, people and IVRs
// stay far below; a flood does not). Engine-thread confined.
class DtmfLimiter {
public:
    using Clock = std::chrono::steady_clock;
    static constexpr double kBurst = 16.0;
    static constexpr double kPerSecond = 20.0;

    // True: deliver the digit. False: drop it (counted in dropped()).
    bool admit(Clock::time_point now) noexcept;
    uint64_t dropped() const noexcept { return dropped_; }

private:
    double tokens_ = kBurst;
    std::optional<Clock::time_point> last_;
    uint64_t dropped_ = 0;
};

// Media-thread entry of the received-DTMF path (installed as PJSUA's
// on_dtmf_event, also called by tests from arbitrary threads). Touches only
// atomics and Engine::post_task.
void deliver_media_dtmf(int pjsua_call_id, char digit) noexcept;

class CallManager {
public:
    explicit CallManager(Engine& engine);  // registers the account hooks and the DTMF callback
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
    dg_status get_audio_level(dg_call_id id, float& remote, float& local);
    dg_status start_recording(dg_call_id id, const char* output_path);
    dg_status stop_recording(dg_call_id id);
    dg_status get_recording_state(dg_call_id id, dg_recording_state& out_state, uint32_t& out_duration_ms);
    dg_status transfer(dg_call_id id, const char* destination);
    dg_status transfer_attended(dg_call_id id, dg_call_id consultation);
    // Engine-thread-only guard for automatic account route replacement.
    bool has_calls(dg_account_id account) const;

    // Slot sweep (see above), then deletes graveyard calls whose own PJSUA
    // slot is idle, then lets the sound device (CORE-038) take its worker's
    // results and close when no call is left. Never call it from inside a
    // PJSUA2 callback of a call.
    void reap() noexcept;
    // Shutdown step 1: hangs up every live call (ENDED events queued).
    void hangup_all() noexcept;
    // Explicit network reset closes TCP/TLS, so an unanswered incoming dialog cannot reliably receive its CANCEL.
    // End only these ringing calls before closing the old transport. Answered CONNECTING/ACTIVE calls are preserved.
    void end_unanswered_incoming_for_network_change() noexcept;
    // Shutdown step 2: ends anything left and deletes every pj::Call.
    void destroy_all() noexcept;

    // Network-change media guard (CORE-036, engine.cpp): hangs up the live
    // call bound to PJSUA slot `pjsua_call_id`; its ENDED event carries
    // `sip_status` and `reason`. False if no live core call owns that slot.
    bool end_with_reason(int pjsua_call_id, int32_t sip_status, const std::string& reason) noexcept;

    // Diagnostics / tests: the PJSUA slot a live call is bound to and the slot
    // its pj::Call currently addresses (PJSUA_INVALID_ID if unknown).
    int own_slot(dg_call_id id) const;
    int pj_slot(dg_call_id id) const;

    // Diagnostics / tests (CORE-032): the call holding the audio focus
    // (DG_INVALID_ID if none), and the conference-bridge links between a live
    // call and the sound device as the bridge reports them now (connect and
    // disconnect are applied asynchronously, on the bridge's next clock tick).
    // False if the call is unknown or has no conference port.
    struct DeviceLink {
        bool to_speaker = false;   // call -> playback
        bool from_mic = false;     // capture -> call
    };
    dg_call_id focused() const;
    bool device_link(dg_call_id id, DeviceLink& out) const;

    // Tests (CORE-030): shorter transfer timeout / hangup grace.
    void set_transfer_timing(const CallTransfers::Timing& timing);

    // Tests (REVIEW-002 S10): times transfer housekeeping was asked to run
    // while an incoming call was being handled inside PJSUA's callback (it is
    // skipped then; must stay 0).
    unsigned transfer_ticks_in_callback() const { return transfer_ticks_in_callback_; }

private:
    friend class SipCall;
    friend void deliver_media_dtmf(int, char) noexcept;

    void on_incoming(dg_account_id account, int pjsua_call_id, const std::optional<std::string>& push_token);
    void on_account_removed(dg_account_id account) noexcept;
    void on_dtmf(dg_call_id id, char digit);
    // SipCall reached ENDED: drop the id, keep the object until reap().
    void retire(dg_call_id id);
    // Hangs up; if PJSUA refuses, ends the call locally so ENDED still fires.
    void terminate(SipCall& call, int sip_status) noexcept;
    SipCall* find(dg_call_id id) const;
    SipCall* owner_of(const void* user_data) const;
    void sweep_slots() noexcept;
    // The part of reap() that is safe inside PJSUA's incoming-call callback:
    // deletes graveyard calls whose own slot is idle. Nothing else.
    void collect_graveyard() noexcept;
    // A call is about to report ENDED (a pending transfer reports FAILED first).
    void on_call_ending(dg_call_id id) noexcept;
    // reap(): transfer timeouts / cleanup, hangup after a successful transfer.
    void poll_transfers() noexcept;
    // A call needs the sound device (make, answer): AudioDevices opens it off
    // the engine thread (audio_open.hpp); nothing here waits for it.
    void want_sound() noexcept;

    // ---- Audio focus (see above) ----
    // Makes `call` the focused call: disconnects and auto-holds the others,
    // then links `call` to the sound device (if its media flows).
    void focus_on(SipCall& call) noexcept;
    // `call` reached ACTIVE (CONFIRMED): an outgoing call takes the focus; an
    // incoming call that lost it before its ACK is held now.
    void on_confirmed(SipCall& call) noexcept;
    bool has_focus(dg_call_id id) const { return id != DG_INVALID_ID && focus_ == id; }

    Engine& engine_;
    std::map<dg_call_id, std::unique_ptr<SipCall>> live_;
    std::vector<std::unique_ptr<SipCall>> graveyard_;
    dg_call_id next_id_ = 1;  // never reused within the engine lifetime
    dg_call_id focus_ = DG_INVALID_ID;
    CallTransfers transfers_;
    int in_incoming_ = 0;  // > 0 while on_incoming runs (inside PJSUA's on_incoming_call)
    unsigned transfer_ticks_in_callback_ = 0;
};

} // namespace dringg
