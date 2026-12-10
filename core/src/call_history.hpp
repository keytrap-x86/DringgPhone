// Call history (CORE-022, ADR 0004).
//
//  - HistoryStore: the call_history table (insert with retention, paged read,
//    delete, clear). Engine-thread confined through the Database; methods throw
//    storage::Error.
//  - CallHistoryRecorder: derives ONE row per call purely from the stream of core
//    events (DG_EVENT_CALL_STATE / DG_EVENT_CALL_MEDIA), so call_manager is not
//    involved. Engine::post_event feeds it on the engine thread.
//
// Missed vs declined: the events do not say who ended an unanswered incoming
// call. The recorder infers it from the end status: 480, 486, 600 and 603 are
// codes the core itself sends when the user (or app) rejects a call
// (dg_call_hangup defaults to 603), so such a call is "declined"; every other
// end of an unanswered incoming call (487 after the caller's CANCEL, 408/503
// failures, no status) is "missed". Limits: a remote party can never answer our
// INVITE-response with those codes, but shutting the engine down or removing the
// account while a call rings also ends it with 603 (reported as declined), and a
// user who rejects with a status outside the list shows up as missed.
#pragma once

#include "account_manager.hpp"
#include "event_dispatcher.hpp"
#include "storage/database.hpp"

#include <dringg/dringg.h>

#include <cstddef>
#include <cstdint>
#include <deque>
#include <functional>
#include <map>
#include <optional>
#include <string>
#include <vector>

namespace dringg {

// Retention: oldest rows beyond this are deleted in the insert transaction.
inline constexpr std::size_t kMaxHistoryRows = DG_HISTORY_MAX_ROWS;

struct HistoryRow {
    int64_t id = 0;
    std::string account_uuid;  // "" => stored as NULL
    std::string account_label;
    int32_t direction = DG_DIR_OUTGOING;
    std::string remote_uri;
    std::string remote_display;
    int64_t started_at = 0;
    int64_t answered_at = 0;  // 0 => never answered (stored as NULL)
    int64_t ended_at = 0;
    int64_t duration_ms = 0;
    int32_t end_sip_status = 0;
    std::string end_reason;
    int32_t answered = 0;
    int32_t missed = 0;
    int32_t srtp = 0;
    std::string codec;
    std::string recording_path;
    int64_t recording_duration_ms = 0;
    int32_t recording_status = DG_RECORDING_NONE;
};

class HistoryStore {
public:
    explicit HistoryStore(storage::Database& db, std::size_t max_rows = kMaxHistoryRows);

    // Inserts `row` (its id is ignored) and prunes beyond max_rows, in one
    // transaction. Text fields are stored as given: callers sanitise first.
    int64_t insert(const HistoryRow& row);
    uint32_t count();
    // Newest first: offset 0 is the most recent row.
    std::optional<HistoryRow> get(uint32_t offset);
    // Up to `limit` rows starting at `offset` (newest first) in one query.
    std::vector<HistoryRow> list(uint32_t offset, uint32_t limit);
    // True if the row existed. Secure-deletes and marks a WAL truncation pending.
    bool erase(int64_t id);
    // Number of rows deleted. Same file hygiene as erase().
    std::size_t clear();

    bool checkpoint_pending() const { return checkpoint_pending_; }
    // Runs a non-blocking (or bounded) WAL truncation if pending. Returns true
    // if no checkpoint remains pending.
    bool retry_checkpoint(int busy_timeout_ms = kCheckpointBusyTimeoutMs) noexcept;
    // Engine shutdown: one last bounded attempt to truncate the WAL.
    void flush_checkpoint_at_shutdown() noexcept;

    static constexpr int kCheckpointBusyTimeoutMs = 0;
    static constexpr int kCheckpointShutdownBusyTimeoutMs = 500;

    storage::Database& database() { return db_; }

private:
    storage::Statement& cached(std::optional<storage::Statement>& slot, const char* sql);

    storage::Database& db_;
    std::size_t max_rows_;
    bool checkpoint_pending_ = false;
    std::optional<storage::Statement> stmt_insert_;
    std::optional<storage::Statement> stmt_prune_;
    std::optional<storage::Statement> stmt_count_;
    std::optional<storage::Statement> stmt_get_;
    std::optional<storage::Statement> stmt_list_;
    std::optional<storage::Statement> stmt_erase_;
    std::optional<storage::Statement> stmt_clear_;
};

class CallHistoryRecorder {
public:
    struct Clock {
        std::function<int64_t()> unix_ms;    // wall clock stamps
        std::function<int64_t()> steady_ms;  // monotonic, for talk time
    };
    // Account identity at the time a call is first seen; nullopt for an unknown account.
    using IdentityLookup = std::function<std::optional<AccountIdentity>(dg_account_id)>;
    // Called after every committed change of the table (insert, so far).
    using ChangeNotifier = std::function<void()>;

    CallHistoryRecorder(HistoryStore& store, IdentityLookup identity, ChangeNotifier changed,
                        Clock clock = default_clock());

    // Feed every core event; non-call events are ignored. Never throws: storage
    // failures are logged and the row is dropped. The engine calls it outside
    // every PJSIP callback (Engine::drain_history, REVIEW-002 S9).
    void on_event(const Event& event);

    // Rows whose insert found the database locked by another connection or
    // process wait here (in order, at most kMaxPendingHistoryRows; beyond that
    // the oldest is dropped with one WARN per episode) and are retried by the
    // engine loop with the same short busy timeout. A row is inserted only
    // after every older one, so history order is kept.
    void retry_pending() noexcept;
    std::size_t pending_rows() const { return pending_.size(); }
    uint64_t dropped_rows() const { return dropped_; }
    // Engine shutdown: one last attempt with a longer busy timeout; whatever is
    // still locked out is dropped (WARN with the number).
    void flush_at_shutdown() noexcept;

    static Clock default_clock();

    // Busy timeouts of the recorder's own writes. They run on the engine
    // thread (SIP processing waits meanwhile), so a lock held by someone else
    // is never waited for: the row is kept and retried by the engine loop
    // (about once per second, Engine::drain_history).
    static constexpr int kBusyTimeoutMs = 0;
    static constexpr int kShutdownBusyTimeoutMs = 500;
    static constexpr std::size_t kMaxPendingHistoryRows = 100;

private:
    struct Call {
        dg_call_direction direction = DG_DIR_OUTGOING;
        std::string remote_uri;
        std::string remote_display;
        std::string account_uuid;
        std::string account_label;
        int64_t started_at = 0;
        bool connected = false;  // CONNECTING or ACTIVE seen: the call was answered on the SIP level
        bool active = false;
        int64_t answered_at = 0;
        int64_t active_steady_ms = 0;
        int32_t srtp = 0;
        std::string codec;
        std::string recording_path;
        int64_t recording_duration_ms = 0;
        int32_t recording_status = DG_RECORDING_NONE;
    };

    void on_call_state(const Event& event);
    void on_call_media(const Event& event);
    void on_call_recording(const Event& event);
    void finish(const Event& event, Call& call);
    // Inserts pending rows, oldest first, until done or the database is busy.
    void flush(int busy_timeout_ms) noexcept;

    HistoryStore& store_;
    IdentityLookup identity_;
    ChangeNotifier changed_;
    Clock clock_;
    std::map<dg_call_id, Call> calls_;
    std::deque<HistoryRow> pending_;
    uint64_t dropped_ = 0;
    bool overflow_warned_ = false;  // one WARN per episode of a full queue
    bool busy_logged_ = false;      // one INFO per episode of a locked database
};

// "Display" <sip:user@host>;tag=x  ->  display "Display", uri "sip:user@host".
// Without angle brackets the whole text is the uri. Both sanitised and cut to
// the dg_history_entry field sizes.
void split_remote(const std::string& raw, std::string& uri, std::string& display);

} // namespace dringg
