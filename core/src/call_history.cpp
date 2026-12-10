#include "call_history.hpp"

#include "log.hpp"
#include "validate.hpp"

#include <algorithm>
#include <chrono>

namespace dringg {

namespace {

constexpr size_t kUriCap = sizeof(dg_history_entry::remote_uri);
constexpr size_t kDisplayCap = sizeof(dg_history_entry::remote_display);
constexpr size_t kLabelCap = sizeof(dg_history_entry::account_label);
constexpr size_t kReasonCap = sizeof(dg_history_entry::end_reason);
constexpr size_t kCodecCap = sizeof(dg_history_entry::codec);
constexpr size_t kRecordingPathCap = sizeof(dg_history_entry::recording_path);
// Entries older than this many simultaneous calls cannot exist (DG_MAX_CALLS);
// the bound only protects against a missing ENDED event.
constexpr size_t kMaxTrackedCalls = 64;

// Statuses the core itself sends when a ringing call is rejected locally.
bool is_local_rejection(int32_t sip_status) {
    return sip_status == 480 || sip_status == 486 || sip_status == 600 || sip_status == 603;
}

std::string trim(const std::string& s) {
    size_t b = 0;
    size_t e = s.size();
    while (b < e && (s[b] == ' ' || s[b] == '\t')) ++b;
    while (e > b && (s[e - 1] == ' ' || s[e - 1] == '\t')) --e;
    return s.substr(b, e - b);
}

std::string unquote(const std::string& s) {
    if (s.size() < 2 || s.front() != '"' || s.back() != '"') return s;
    std::string out;
    for (size_t i = 1; i + 1 < s.size(); ++i) {
        if (s[i] == '\\' && i + 2 < s.size()) ++i;  // quoted-pair
        out += s[i];
    }
    return out;
}

int64_t system_unix_ms() {
    return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::system_clock::now().time_since_epoch())
        .count();
}

int64_t steady_ms() {
    return std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now().time_since_epoch())
        .count();
}

} // namespace

void split_remote(const std::string& raw, std::string& uri, std::string& display) {
    std::string u;
    std::string d;
    const size_t lt = raw.find('<');
    const size_t gt = lt == std::string::npos ? std::string::npos : raw.find('>', lt);
    if (lt != std::string::npos && gt != std::string::npos) {
        u = raw.substr(lt + 1, gt - lt - 1);
        d = unquote(trim(raw.substr(0, lt)));
    } else {
        u = raw;
    }
    uri = validation::sanitize_text(trim(u), kUriCap);
    display = validation::sanitize_text(d, kDisplayCap);
}

// ---- HistoryStore -------------------------------------------------------------------

namespace {

struct StmtResetGuard {
    storage::Statement& s;
    ~StmtResetGuard() noexcept {
        try {
            s.reset();
        } catch (...) {
        }
    }
};

} // namespace

HistoryStore::HistoryStore(storage::Database& db, std::size_t max_rows) : db_(db), max_rows_(max_rows) {}

storage::Statement& HistoryStore::cached(std::optional<storage::Statement>& slot, const char* sql) {
    if (!slot) slot.emplace(db_.prepare(sql));
    slot->reset();
    return *slot;
}

int64_t HistoryStore::insert(const HistoryRow& r) {
    storage::Transaction tx(db_);
    {
        storage::Statement& s = cached(
            stmt_insert_,
            "INSERT INTO call_history (account_uuid, account_label, direction, remote_uri, remote_display, "
            "started_at, answered_at, ended_at, duration_ms, end_sip_status, end_reason, answered, missed, srtp, "
            "codec, recording_path, recording_duration_ms, recording_status) "
            "VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17, ?18)");
        StmtResetGuard guard{s};
        if (r.account_uuid.empty()) {
            s.bind_null(1);
        } else {
            s.bind_text(1, r.account_uuid);
        }
        s.bind_text(2, r.account_label).bind_int64(3, r.direction).bind_text(4, r.remote_uri).bind_text(5, r.remote_display);
        s.bind_int64(6, r.started_at);
        if (r.answered_at == 0) {
            s.bind_null(7);
        } else {
            s.bind_int64(7, r.answered_at);
        }
        s.bind_int64(8, r.ended_at)
            .bind_int64(9, r.duration_ms)
            .bind_int64(10, r.end_sip_status)
            .bind_text(11, r.end_reason)
            .bind_int64(12, r.answered)
            .bind_int64(13, r.missed)
            .bind_int64(14, r.srtp)
            .bind_text(15, r.codec)
            .bind_text(16, r.recording_path)
            .bind_int64(17, r.recording_duration_ms)
            .bind_int64(18, r.recording_status);
        s.run();
    }
    const int64_t id = db_.last_insert_rowid();
    {
        // Retention: when more than max_rows rows exist, the row at position
        // max_rows (0-based, newest first) is the newest one to delete.
        storage::Statement& s = cached(
            stmt_prune_,
            "DELETE FROM call_history WHERE id <= (SELECT id FROM call_history ORDER BY id DESC LIMIT 1 OFFSET ?1)");
        StmtResetGuard guard{s};
        s.bind_int64(1, static_cast<int64_t>(max_rows_));
        s.run();
    }
    tx.commit();
    return id;
}

uint32_t HistoryStore::count() {
    storage::Statement& s = cached(stmt_count_, "SELECT count(*) FROM call_history");
    StmtResetGuard guard{s};
    return s.step() ? static_cast<uint32_t>(s.column_int64(0)) : 0;
}

namespace {

HistoryRow read_history_row(const storage::Statement& s) {
    HistoryRow r;
    r.id = s.column_int64(0);
    r.account_uuid = s.column_text(1);  // NULL reads as ""
    r.account_label = s.column_text(2);
    r.direction = static_cast<int32_t>(s.column_int64(3));
    r.remote_uri = s.column_text(4);
    r.remote_display = s.column_text(5);
    r.started_at = s.column_int64(6);
    r.answered_at = s.column_is_null(7) ? 0 : s.column_int64(7);
    r.ended_at = s.column_int64(8);
    r.duration_ms = s.column_int64(9);
    r.end_sip_status = static_cast<int32_t>(s.column_int64(10));
    r.end_reason = s.column_text(11);
    r.answered = static_cast<int32_t>(s.column_int64(12));
    r.missed = static_cast<int32_t>(s.column_int64(13));
    r.srtp = static_cast<int32_t>(s.column_int64(14));
    r.codec = s.column_text(15);
    r.recording_path = s.column_text(16);
    r.recording_duration_ms = s.column_int64(17);
    r.recording_status = static_cast<int32_t>(s.column_int64(18));
    return r;
}

} // namespace

std::optional<HistoryRow> HistoryStore::get(uint32_t offset) {
    storage::Statement& s = cached(
        stmt_get_,
        "SELECT id, account_uuid, account_label, direction, remote_uri, remote_display, started_at, answered_at, "
        "ended_at, duration_ms, end_sip_status, end_reason, answered, missed, srtp, codec, "
        "recording_path, recording_duration_ms, recording_status "
        "FROM call_history ORDER BY id DESC LIMIT 1 OFFSET ?1");
    StmtResetGuard guard{s};
    s.bind_int64(1, offset);
    if (!s.step()) return std::nullopt;
    return read_history_row(s);
}

std::vector<HistoryRow> HistoryStore::list(uint32_t offset, uint32_t limit) {
    std::vector<HistoryRow> rows;
    if (limit == 0) return rows;
    storage::Statement& s = cached(
        stmt_list_,
        "SELECT id, account_uuid, account_label, direction, remote_uri, remote_display, started_at, answered_at, "
        "ended_at, duration_ms, end_sip_status, end_reason, answered, missed, srtp, codec, "
        "recording_path, recording_duration_ms, recording_status "
        "FROM call_history ORDER BY id DESC LIMIT ?1 OFFSET ?2");
    StmtResetGuard guard{s};
    s.bind_int64(1, limit);
    s.bind_int64(2, offset);
    rows.reserve(std::min<std::size_t>(limit, max_rows_));
    while (s.step()) {
        rows.push_back(read_history_row(s));
    }
    return rows;
}

bool HistoryStore::erase(int64_t id) {
    int changed = 0;
    {
        storage::Statement& s = cached(stmt_erase_, "DELETE FROM call_history WHERE id = ?1");
        StmtResetGuard guard{s};
        s.bind_int64(1, id);
        s.run();
        changed = db_.changes();
    }
    if (changed > 0) checkpoint_pending_ = true;  // secure_delete zeroed the cell; drop old WAL frames asynchronously
    return changed > 0;
}

std::size_t HistoryStore::clear() {
    int changed = 0;
    {
        storage::Statement& s = cached(stmt_clear_, "DELETE FROM call_history");
        StmtResetGuard guard{s};
        s.run();
        changed = db_.changes();
    }
    if (changed > 0) checkpoint_pending_ = true;
    return static_cast<std::size_t>(changed);
}

bool HistoryStore::retry_checkpoint(int busy_timeout_ms) noexcept {
    if (!checkpoint_pending_) return true;
    if (!db_.checkpoint_truncate(busy_timeout_ms)) return false;
    checkpoint_pending_ = false;
    return true;
}

void HistoryStore::flush_checkpoint_at_shutdown() noexcept {
    if (!checkpoint_pending_) return;
    if (!retry_checkpoint(kCheckpointShutdownBusyTimeoutMs)) {
        log::safe::warn({"call history: WAL checkpoint did not complete at shutdown: "
                         "the database stayed locked by another connection"});
    }
}

// ---- CallHistoryRecorder ------------------------------------------------------------

CallHistoryRecorder::Clock CallHistoryRecorder::default_clock() { return Clock{&system_unix_ms, &steady_ms}; }

CallHistoryRecorder::CallHistoryRecorder(HistoryStore& store, IdentityLookup identity, ChangeNotifier changed,
                                         Clock clock)
    : store_(store), identity_(std::move(identity)), changed_(std::move(changed)), clock_(std::move(clock)) {}

void CallHistoryRecorder::on_event(const Event& event) {
    try {
        if (event.type == DG_EVENT_CALL_STATE) {
            on_call_state(event);
        } else if (event.type == DG_EVENT_CALL_MEDIA) {
            on_call_media(event);
        } else if (event.type == DG_EVENT_CALL_RECORDING) {
            on_call_recording(event);
        }
    } catch (const std::exception& e) {
        log::safe::warn({"call history: a call could not be recorded: ", e.what()});
    } catch (...) {
        log::safe::warn({"call history: a call could not be recorded"});
    }
}

void CallHistoryRecorder::on_call_state(const Event& ev) {
    auto it = calls_.find(ev.call_id);
    if (it == calls_.end()) {
        if (ev.call_state == DG_CALL_ENDED) return;  // never seen (or a duplicate ENDED): nothing to record
        if (calls_.size() >= kMaxTrackedCalls) calls_.erase(calls_.begin());
        Call c;
        c.direction = ev.direction;
        split_remote(ev.remote_uri.value_or(std::string()), c.remote_uri, c.remote_display);
        if (identity_) {
            if (std::optional<AccountIdentity> id = identity_(ev.account_id)) {
                c.account_uuid = validation::sanitize_text(id->uuid, sizeof(dg_history_entry::account_uuid));
                c.account_label = validation::sanitize_text(id->label, kLabelCap);
            }
        }
        c.started_at = clock_.unix_ms();
        it = calls_.emplace(ev.call_id, std::move(c)).first;
    }
    Call& call = it->second;
    switch (ev.call_state) {
        case DG_CALL_CONNECTING:
            call.connected = true;
            break;
        case DG_CALL_ACTIVE:
            call.connected = true;
            if (!call.active) {
                call.active = true;
                call.answered_at = clock_.unix_ms();
                call.active_steady_ms = clock_.steady_ms();
            }
            break;
        case DG_CALL_ENDED: {
            Call finished = std::move(call);
            calls_.erase(it);  // a duplicate ENDED finds nothing and is ignored
            finish(ev, finished);
            break;
        }
        default:
            break;
    }
}

void CallHistoryRecorder::on_call_media(const Event& ev) {
    auto it = calls_.find(ev.call_id);
    if (it == calls_.end()) return;
    // Media events without a codec (NONE / ERROR) carry no srtp or codec news.
    if (!ev.codec || ev.codec->empty()) return;
    it->second.codec = validation::sanitize_text(*ev.codec, kCodecCap);
    it->second.srtp = ev.srtp_active != 0 ? 1 : 0;
}

void CallHistoryRecorder::on_call_recording(const Event& ev) {
    auto it = calls_.find(ev.call_id);
    if (it == calls_.end()) return;
    if (ev.recording_state == DG_RECORDING_STOPPED || ev.recording_state == DG_RECORDING_FAILED) {
        it->second.recording_status = ev.recording_state;
        it->second.recording_duration_ms = static_cast<int64_t>(ev.recording_duration_ms);
        if (ev.recording_path && !ev.recording_path->empty()) {
            it->second.recording_path = validation::sanitize_text(*ev.recording_path, kRecordingPathCap);
        }
    } else if (ev.recording_state == DG_RECORDING_ACTIVE && ev.recording_path && !ev.recording_path->empty()) {
        it->second.recording_path = validation::sanitize_text(*ev.recording_path, kRecordingPathCap);
    }
}

void CallHistoryRecorder::finish(const Event& ev, Call& call) {
    HistoryRow row;
    row.account_uuid = call.account_uuid;
    row.account_label = call.account_label;
    row.direction = call.direction;
    row.remote_uri = call.remote_uri;
    row.remote_display = call.remote_display;
    row.started_at = call.started_at;
    row.answered_at = call.active ? call.answered_at : 0;
    row.ended_at = clock_.unix_ms();
    row.duration_ms = call.active ? std::max<int64_t>(0, clock_.steady_ms() - call.active_steady_ms) : 0;
    row.end_sip_status = ev.sip_status;
    row.end_reason = validation::sanitize_text(ev.reason.value_or(std::string()), kReasonCap);
    row.answered = call.active ? 1 : 0;
    row.missed = (call.direction == DG_DIR_INCOMING && !call.connected && !is_local_rejection(ev.sip_status)) ? 1 : 0;
    row.srtp = call.srtp;
    row.codec = call.codec;
    row.recording_path = call.recording_path;
    row.recording_duration_ms = call.recording_duration_ms;
    row.recording_status = call.recording_status;
    if (pending_.size() >= kMaxPendingHistoryRows) {
        pending_.pop_front();
        ++dropped_;
        if (!overflow_warned_) {
            overflow_warned_ = true;
            log::warn("call history: the database stays locked by another connection; dropping the oldest "
                      "unsaved row (at most " + std::to_string(kMaxPendingHistoryRows) + " are kept)");
        }
    }
    pending_.push_back(std::move(row));
    flush(kBusyTimeoutMs);
}

void CallHistoryRecorder::flush(int busy_timeout_ms) noexcept {
    bool inserted = false;
    while (!pending_.empty()) {
        try {
            storage::BusyTimeout timeout(store_.database(), busy_timeout_ms);
            store_.insert(pending_.front());
        } catch (const storage::BusyError&) {
            if (!busy_logged_) {
                busy_logged_ = true;
                log::safe::info({"call history: the database is locked by another connection; ", pending_.size(),
                                 " row(s) kept for a later attempt"});
            }
            break;
        } catch (const std::exception& e) {
            log::safe::warn({"call history: a call could not be recorded: ", e.what()});
            pending_.pop_front();
            ++dropped_;
            continue;
        } catch (...) {
            log::safe::warn({"call history: a call could not be recorded"});
            pending_.pop_front();
            ++dropped_;
            continue;
        }
        pending_.pop_front();
        inserted = true;
    }
    if (pending_.empty()) {
        busy_logged_ = false;
        overflow_warned_ = false;
    }
    if (inserted && changed_) {
        try {
            changed_();
        } catch (...) {
            log::warn("call history: the change notification failed");
        }
    }
}

void CallHistoryRecorder::retry_pending() noexcept {
    if (!pending_.empty()) flush(kBusyTimeoutMs);
}

void CallHistoryRecorder::flush_at_shutdown() noexcept {
    if (pending_.empty()) return;
    flush(kShutdownBusyTimeoutMs);
    if (pending_.empty()) return;
    dropped_ += pending_.size();
    log::safe::warn({"call history: ", pending_.size(),
                     " row(s) dropped at shutdown: the database stayed locked by another connection"});
    pending_.clear();
}

} // namespace dringg
