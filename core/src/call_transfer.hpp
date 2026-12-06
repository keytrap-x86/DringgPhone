// Blind call transfer, transferor role (CORE-030). Engine-thread confined.
//
// Mechanism
// ---------
// We do NOT use PJSUA's pjsua_call_xfer() / PJSUA2 Call::xfer(): PJSUA ties
// the REFER subscription to the call SLOT (the evsub's module data is the
// pjsua_call struct, callbacks go to whatever pj::Call occupies the slot at
// NOTIFY time) and never exposes the subscription, so it can be neither
// terminated on a timeout nor detached when our call ends -- a NOTIFY of an old
// dialog could then be reported against a newer call that reuses the slot.
// Instead CallTransfers creates the REFER subscription itself in the call's
// dialog (pjsip_xfer_create_uac) and keeps the pjsip_evsub* in a record keyed by
// our dg_call_id. PJSIP calls our evsub callbacks (on_evsub_state, on_tsx_state,
// on_rx_notify, on_client_refresh) on the thread that polls the SIP endpoint,
// which is the engine thread (threadCnt = 0, see engine.cpp); a callback for a
// subscription that has no record is ignored. No pj::Call is created or shared:
// the transfer lives inside the existing dialog only.
//
// Lifecycle of a record
// ---------------------
//  start()        REFER sent -> REQUESTED (events produced synchronously while
//                 sending are held back until the REFER is out, see `announced`)
//  REFER 401/407  NOT an outcome (REVIEW-002 S1): PJSIP (evsub.c
//                 on_tsx_state_uac) re-sends the REFER with credentials from the
//                 dialog's auth session; the record stays REQUESTED and remembers
//                 the challenge. If PJSIP cannot answer it (no matching
//                 credentials, the same nonce challenged again = credentials
//                 rejected, too many stale nonces, sending failed) it terminates
//                 the subscription -> exactly one FAILED with the challenge status.
//  REFER 2xx      -> ACCEPTED; other >= 300 or transaction failure -> FAILED
//  NOTIFY         sipfrag parsed by parse_sipfrag_status(); 1xx PROGRESS, 2xx
//                 SUCCEEDED, >= 300 FAILED. A malformed / missing / wrongly typed
//                 body is answered 200 and IGNORED (a non-2xx answer would make
//                 PJSIP re-send a bodiless REFER five seconds later). PROGRESS is
//                 reported only when the sipfrag status code changes, at most
//                 kMaxProgressEvents times per transfer (REVIEW-002 S3); repeats
//                 are logged at DEBUG only.
//  subscription   terminated without a final status -> FAILED
//  call ends      before a final status: REQUESTED (REFER not accepted yet) ->
//                 FAILED (sip_status 0) BEFORE ENDED. ACCEPTED / PROGRESS -> no
//                 further transfer event: once the transferee accepted the REFER it
//                 proceeds independently of our dialog (RFC 3515), so the outcome
//                 is UNKNOWN, not failed; the call simply ENDS.
//  tick()         (outside every PJSIP callback, from CallManager::reap()):
//                 timeout -> FAILED; finished subscriptions still alive are
//                 terminated locally (pjsip_evsub_terminate without callbacks);
//                 SUCCEEDED + grace over + call still up -> returned for hangup.
// Final states are terminal for a record; a new transfer of the same call is
// allowed after FAILED (the old subscription is terminated first). A FAILED
// record is kept (without subscription) until the call ends, so a retry knows
// whether an earlier REFER of this dialog may still produce NOTIFYs.
//
// NOTIFY binding (REVIEW-002 S2)
// ------------------------------
// pjsip_xfer_create_uac() creates the subscription with PJSIP_EVSUB_NO_EVENT_ID
// and an empty id; evsub.c on_new_transaction() lets such a subscription ADOPT
// the id of the first NOTIFY it sees. After a retry, a late NOTIFY of the
// earlier REFER would be adopted by the new subscription, reported as ITS
// outcome, and the genuine NOTIFYs (id = CSeq of the new REFER) would then be
// answered 481. PJSIP offers no API to give an xfer subscription an id, and the
// adoption happens before any evsub callback runs, so filtering in on_rx_notify
// is too late. Instead a small PJSIP module (priority just below the UA layer,
// so it sees in-dialog requests before the dialog/evsub layer) checks every
// incoming NOTIFY with "Event: refer" in a dialog that has a live transfer
// subscription of ours: the Event id must equal the CSeq of a REFER this
// transfer sent (the original or PJSIP's authenticated re-send; RFC 3515
// 2.4.6). An id-less NOTIFY is accepted only while every earlier REFER of this
// dialog was definitively rejected (>= 300), i.e. while this transfer's REFER is
// the only one that can have created a subscription at the peer ("the first
// REFER in a dialog"); otherwise it is ambiguous and never attributed to the
// later REFER. A NOTIFY that does not belong is answered 481 statelessly and
// never reaches PJSIP's subscription layer, so it can neither be reported nor
// change the subscription's id. A NOTIFY that belongs is passed on with its
// Event id REMOVED: our subscriptions thus never adopt an id, and evsub.c
// matches the id-less NOTIFY to the only live (not terminated) id-less refer
// subscription of the dialog -- ours. Without this, an earlier subscription of
// the dialog that PJSIP has not destroyed yet (it lingers, terminated, while its
// REFER / NOTIFY transactions finish, up to 32 s over UDP) would adopt the id
// in on_new_transaction(), which does not skip terminated subscriptions there,
// and the NOTIFY would be answered 481 instead of reaching ours. A NOTIFY in a
// dialog without a live transfer subscription is left to PJSIP (481 once the
// dialog had a subscription, 500 otherwise).
#pragma once

#include "event_dispatcher.hpp"

#include <dringg/dringg.h>

#include <chrono>
#include <cstddef>
#include <cstdint>
#include <map>
#include <optional>
#include <set>
#include <string>
#include <string_view>
#include <vector>

struct pjsip_evsub;

namespace dringg {

class Engine;

// No final transfer status (REFER rejection or final NOTIFY) within this time
// after the REFER was sent -> DG_TRANSFER_FAILED, subscription dropped locally.
// Long enough for a target that rings for a minute before the transferee's
// server reports 480/408.
inline constexpr std::chrono::milliseconds kTransferTimeout{std::chrono::seconds(90)};
// After DG_TRANSFER_SUCCEEDED, time the peer gets to send its own BYE before
// the core hangs up our leg (avoids BYE glare with PBXs that end the
// transferor's leg themselves right after the final NOTIFY).
inline constexpr std::chrono::milliseconds kTransferHangupGrace{2000};
// NOTIFY bodies longer than this are not parsed (ignored).
inline constexpr std::size_t kMaxSipfragBytes = 4096;
// The sipfrag reason phrase is reduced to printable ASCII and cut to this length.
inline constexpr std::size_t kMaxSipfragReason = 128;
// Hard cap on DG_TRANSFER_PROGRESS events per transfer (each one also needs a
// sipfrag status code different from the previous one).
inline constexpr unsigned kMaxProgressEvents = 8;
// CSeqs remembered per transfer (the REFER and PJSIP's authenticated re-sends,
// which PJSIP bounds by PJSIP_MAX_STALE_COUNT).
inline constexpr std::size_t kMaxReferCseqs = 8;

struct SipfragStatus {
    int code = 0;        // 100..699
    std::string reason;  // printable ASCII, <= kMaxSipfragReason bytes (may be empty)
};

// Status line of a message/sipfrag body ("SIP/2.0 200 OK", optionally followed
// by CRLF and headers that are not looked at). nullopt for anything else:
// empty or oversized body, other version string, code not three digits in
// 100..699, missing separator, control bytes (NUL included) in the line.
std::optional<SipfragStatus> parse_sipfrag_status(std::string_view body);

// "message" / "sipfrag", case-insensitive.
bool is_sipfrag_content_type(std::string_view type, std::string_view subtype);

std::optional<std::string> attended_transfer_uri(std::string_view target_uri, std::string_view call_id,
                                               std::string_view remote_tag, std::string_view local_tag);

class CallTransfers {
public:
    using Clock = std::chrono::steady_clock;

    struct Timing {
        std::chrono::milliseconds timeout = kTransferTimeout;
        std::chrono::milliseconds hangup_grace = kTransferHangupGrace;
    };

    // Registers the NOTIFY-binding module with PJSIP's endpoint (after libInit).
    explicit CallTransfers(Engine& engine);
    ~CallTransfers();  // terminate_all(), unregisters the module (before libDestroy)
    CallTransfers(const CallTransfers&) = delete;
    CallTransfers& operator=(const CallTransfers&) = delete;

    // Sends REFER (Refer-To: <target_uri>) in the confirmed INVITE dialog of
    // PJSUA slot `slot`, which must belong to `call`. DG_ERR_INVALID_STATE if a
    // transfer of `call` is in progress or succeeded, or the dialog is not
    // confirmed; DG_ERR_SIP if PJSIP refuses (nothing is reported then).
    dg_status start(dg_call_id call, dg_account_id account, int slot, const std::string& target_uri);
    dg_status start_attended(dg_call_id call, dg_account_id account, int slot, dg_call_id consultation, int consultation_slot);

    // `call` is about to report ENDED: a transfer whose REFER was not accepted
    // yet is reported FAILED now (so the event precedes ENDED); an accepted one
    // gets no further event (outcome unknown, see above); nothing is reported
    // for this call afterwards. The subscription is dropped by the next tick().
    void on_call_ended(dg_call_id call);

    // Housekeeping, never from inside a PJSIP callback. Returns the calls whose
    // transfer succeeded and whose peer did not hang up within the grace time.
    std::vector<dg_call_id> tick(Clock::time_point now);
    bool empty() const noexcept { return records_.empty(); }

    // Shutdown: drops every subscription (no callbacks, no events).
    void terminate_all() noexcept;

    // Tests: shorter timeout / grace (applies to transfers started afterwards).
    void set_timing(const Timing& timing) { timing_ = timing; }

    // Tests only (engine thread): the engine's instance, and a record for `call`
    // keyed by `key`, an opaque pointer that is never dereferenced by the
    // callbacks below. The test must end the record's subscription with
    // on_evsub_state(key, PJSIP_EVSUB_STATE_TERMINATED, ...) before tick() or
    // terminate_all() can run (they would hand `key` to PJSIP).
    static CallTransfers* instance_for_test();
    void insert_for_test(dg_call_id call, dg_account_id account, pjsip_evsub* key);

    // PJSIP evsub callbacks (static trampolines in call_transfer.cpp).
    void on_evsub_state(pjsip_evsub* sub, int evsub_state, const std::string& reason);
    void on_refer_sent(pjsip_evsub* sub, int cseq);
    void on_refer_final(pjsip_evsub* sub, int code, const std::string& reason);
    void on_notify(pjsip_evsub* sub, int code, const std::string& reason);

    // NOTIFY binding (see the header comment). `event_id` is the Event header's
    // id parameter (empty if none).
    enum class NotifyBinding {
        kNotOurs,  // no live transfer subscription in this dialog: left to PJSIP
        kAccept,   // belongs to the live transfer of this dialog: passed on, id removed
        kReject,   // another REFER's (stale) or ambiguous: answered 481 here
    };
    NotifyBinding bind_notify(std::string_view call_id, std::string_view local_tag, std::string_view remote_tag,
                              std::string_view event_id) const;

private:
    struct Record {
        dg_call_id call = DG_INVALID_ID;
        dg_account_id account = DG_INVALID_ID;
        pjsip_evsub* sub = nullptr;  // nullptr once PJSIP destroyed it or we terminated it
        dg_transfer_state state = DG_TRANSFER_NONE;
        bool announced = false;      // false while start() is sending the REFER
        bool call_ended = false;     // nothing is reported any more
        std::vector<Event> pending;  // produced before `announced`
        Clock::time_point deadline{};
        std::optional<Clock::time_point> hangup_at;
        // S1: last 401/407 to our REFER while PJSIP re-sends it with credentials.
        int auth_challenge = 0;
        std::string auth_reason;
        // S2: the dialog (Call-ID, our tag, peer's tag) and the CSeqs of the
        // REFERs of this transfer; NOTIFY Event ids must be one of them.
        std::string dlg_call_id, dlg_local_tag, dlg_remote_tag;
        std::vector<int> refer_cseqs;
        bool idless_notify_ok = true;  // no earlier REFER of the dialog may have a subscription
        bool refer_rejected = false;   // the peer answered our REFER >= 300 (no subscription there)
        // S3: last PROGRESS status code reported and how many were reported.
        int last_progress_code = 0;
        unsigned progress_events = 0;
    };

    static bool is_final(dg_transfer_state s) { return s == DG_TRANSFER_SUCCEEDED || s == DG_TRANSFER_FAILED; }
    Record* find_sub(pjsip_evsub* sub);
    // Moves the record to `state` (forward only) and reports it.
    void report(Record& r, dg_transfer_state state, int32_t sip_status, const std::string& reason);
    static void drop_subscription(Record& r) noexcept;

    Engine& engine_;
    Timing timing_;
    std::map<dg_call_id, Record> records_;
    std::set<dg_call_id> idless_forbidden_;
    bool module_registered_ = false;
};

} // namespace dringg
