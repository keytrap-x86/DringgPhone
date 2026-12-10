// REVIEW-002 S9: the call-history recorder must not block SIP processing when
// another connection or process holds the database locked, and one database
// file is used by one engine at a time (exclusive OS advisory lock).
// Also the db_path documentation fix: a refused (foreign) file is not even
// re-permissioned.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_history.hpp"
#include "storage/database.hpp"
#include "storage/schema.hpp"

#include <sqlite3.h>
#if !defined(_WIN32)
#include <fcntl.h>
#include <signal.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>
#endif

#include <algorithm>
#include <chrono>
#include <cstring>
#include <fstream>
#include <memory>
#include <mutex>
#include <optional>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace dringg;
using namespace std::chrono_literals;
using Clock = std::chrono::steady_clock;

long long ms_since(Clock::time_point t0) {
    return std::chrono::duration_cast<std::chrono::milliseconds>(Clock::now() - t0).count();
}

// A second connection (as another process or tool would have) holding the
// database's write lock until release().
struct WriteLock {
    sqlite3* db = nullptr;
    explicit WriteLock(const std::string& path) {
        REQUIRE(sqlite3_open(path.c_str(), &db) == SQLITE_OK);
        char* err = nullptr;
        const int rc = sqlite3_exec(db, "BEGIN IMMEDIATE", nullptr, nullptr, &err);
        CHECK_MESSAGE(rc == SQLITE_OK, (err ? err : ""));
        sqlite3_free(err);
    }
    void release() {
        if (!db) return;
        sqlite3_exec(db, "ROLLBACK", nullptr, nullptr, nullptr);
        sqlite3_close(db);
        db = nullptr;
    }
    ~WriteLock() { release(); }
};

// A second connection holding a WAL read snapshot until release(), preventing
// SQLITE_CHECKPOINT_TRUNCATE from truncating the WAL while open.
struct ReadLock {
    sqlite3* db = nullptr;
    explicit ReadLock(const std::string& path) {
        REQUIRE(sqlite3_open(path.c_str(), &db) == SQLITE_OK);
        char* err = nullptr;
        int rc = sqlite3_exec(db, "BEGIN DEFERRED", nullptr, nullptr, &err);
        CHECK_MESSAGE(rc == SQLITE_OK, (err ? err : ""));
        sqlite3_free(err);
        // A deferred transaction only acquires a WAL read mark once a read runs.
        sqlite3_stmt* stmt = nullptr;
        REQUIRE(sqlite3_prepare_v2(db, "SELECT count(*) FROM call_history", -1, &stmt, nullptr) == SQLITE_OK);
        CHECK(sqlite3_step(stmt) == SQLITE_ROW);
        sqlite3_finalize(stmt);
    }
    void release() {
        if (!db) return;
        sqlite3_exec(db, "COMMIT", nullptr, nullptr, nullptr);
        sqlite3_close(db);
        db = nullptr;
    }
    ~ReadLock() { release(); }
};

std::string read_file(const std::string& path) {
    std::ifstream f(path, std::ios::binary);
    if (!f) return {};
    return std::string(std::istreambuf_iterator<char>(f), std::istreambuf_iterator<char>());
}

// Event log with arrival times.
struct TimedLog {
    dgtest::EventLog log;
    std::mutex mutex;
    std::vector<Clock::time_point> at;
    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<TimedLog*>(user_data);
        {
            std::lock_guard<std::mutex> lock(self->mutex);
            self->at.push_back(Clock::now());
        }
        dgtest::EventLog::callback(ev, &self->log);
    }
    // Arrival time of the first event matching `pred`, if any.
    template <class Pred>
    std::optional<std::pair<size_t, Clock::time_point>> first(Pred pred) {
        const auto evs = log.snapshot();
        std::lock_guard<std::mutex> lock(mutex);
        for (size_t i = 0; i < evs.size() && i < at.size(); ++i) {
            if (pred(evs[i])) return std::make_pair(i, at[i]);
        }
        return std::nullopt;
    }
};

bool is_history_changed(const dgtest::AnyEvent& e) { return e.type == DG_EVENT_HISTORY_CHANGED; }

} // namespace

TEST_CASE("S9: a database locked by another connection does not stall the engine, the row follows the release") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/history.db";
    TimedLog tl;
    dg_engine_config c = dgtest::base_config(&TimedLog::callback, &tl);
    c.db_path = path.c_str();
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:1");  // UDP black hole: stays DIALING
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
    dg_call_id call = 0;
    REQUIRE(dg_call_make(h, acc, "100", &call) == DG_OK);
    REQUIRE(tl.log.wait_call_state(call, DG_CALL_DIALING));

    WriteLock other(path);
    const auto t0 = Clock::now();
    REQUIRE(dg_call_hangup(h, call, 0) == DG_OK);
    const long long hangup_ms = ms_since(t0);
    REQUIRE(tl.log.wait_call_state(call, DG_CALL_ENDED, nullptr, 5s));
    const auto ended = tl.first([&](const dgtest::AnyEvent& e) {
        return e.type == DG_EVENT_CALL_STATE && e.call_id == call && e.call_state == DG_CALL_ENDED;
    });
    REQUIRE(ended);
    const long long ended_ms = std::chrono::duration_cast<std::chrono::milliseconds>(ended->second - t0).count();
    // Other dg_* calls go through while the recorder's rows wait (two engine
    // loop rounds, so a deferred insert attempt has run in between).
    long long worst_ms = 0;
    for (int i = 0; i < 10; ++i) {
        const auto t = Clock::now();
        uint32_t count = 99;
        CHECK(dg_history_count(h, &count) == DG_OK);  // a WAL reader is not blocked by the writer
        CHECK(count == 0);
        worst_ms = std::max(worst_ms, ms_since(t));
        std::this_thread::sleep_for(150ms);
    }
    MESSAGE("dg_call_hangup " << hangup_ms << " ms, ENDED after " << ended_ms << " ms, worst dg_history_count "
                              << worst_ms << " ms while the database was locked");
    CHECK(hangup_ms < 100);
    CHECK(ended_ms < 100);
    CHECK(worst_ms < 100);
    CHECK_FALSE(tl.first(is_history_changed));  // nothing could be written yet

    other.release();
    const auto released = Clock::now();
    REQUIRE(tl.log.wait_for(is_history_changed, nullptr, 0, 5s));
    MESSAGE("row written " << ms_since(released) << " ms after the release");
    uint32_t count = 0;
    REQUIRE(dg_history_count(h, &count) == DG_OK);
    CHECK(count == 1);
    const auto changed = tl.first(is_history_changed);
    REQUIRE(changed);
    CHECK(changed->first > ended->first);  // HISTORY_CHANGED after the ENDED that caused it
    CHECK(dg_engine_destroy(h) == DG_OK);
}

TEST_CASE("S9: dg_history_delete does not stall on a WAL reader and truncates WAL after release") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/delete_contention.db";
    dgtest::EventLog log;
    dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
    c.db_path = path.c_str();
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    dg_account_config a = dgtest::account_config("tester", "127.0.0.1:1");
    a.transport = DG_TRANSPORT_TCP;
    dg_account_id acc = 0;
    REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);

    const std::string marker = "zzcontend8821qq";
    auto record_call = [&](const std::string& tag) {
        const size_t from = log.snapshot().size();
        dg_call_id call = 0;
        REQUIRE(dg_call_make(h, acc, ("sip:" + tag + "@127.0.0.1:1").c_str(), &call) == DG_OK);
        REQUIRE(log.wait_call_state(call, DG_CALL_ENDED, nullptr, 5s));
        REQUIRE(log.wait_for(is_history_changed, nullptr, from, 5s));
    };
    auto contains = [&](const std::string& needle) {
        return read_file(path).find(needle) != std::string::npos ||
               read_file(path + "-wal").find(needle) != std::string::npos;
    };

    record_call(marker);
    REQUIRE(contains(marker));

    dg_history_entry entry{};
    entry.struct_size = sizeof(entry);
    REQUIRE(dg_history_get(h, 0, &entry) == DG_OK);

    ReadLock reader(path);
    const auto t0 = Clock::now();
    REQUIRE(dg_history_delete(h, entry.id) == DG_OK);
    const long long delete_ms = ms_since(t0);
    MESSAGE("dg_history_delete under WAL reader took " << delete_ms << " ms");
    CHECK(delete_ms < 100);

    // Poll past the 250 ms debounce while the reader is still held: the
    // non-blocking checkpoint attempt gets SQLITE_BUSY and must not stall
    // subsequent engine commands.
    long long worst_count_ms = 0;
    for (int i = 0; i < 6; ++i) {
        const auto t = Clock::now();
        uint32_t count = 99;
        CHECK(dg_history_count(h, &count) == DG_OK);
        CHECK(count == 0);
        worst_count_ms = std::max(worst_count_ms, ms_since(t));
        std::this_thread::sleep_for(60ms);
    }
    MESSAGE("worst dg_history_count under WAL reader: " << worst_count_ms << " ms");
    CHECK(worst_count_ms < 100);

    // Release the reader and confirm the deferred retry truncates the WAL.
    reader.release();
    const auto released = Clock::now();
    bool truncated = false;
    while (ms_since(released) < 3000) {
        if (!contains(marker)) {
            truncated = true;
            break;
        }
        std::this_thread::sleep_for(50ms);
    }
    MESSAGE("WAL truncated " << ms_since(released) << " ms after reader release");
    CHECK(truncated);

    // Immediate shutdown after delete (before the debounce fires) must still
    // flush the pending WAL truncation cleanly.
    const std::string marker2 = "zzshutdown9942qq";
    record_call(marker2);
    REQUIRE(contains(marker2));
    REQUIRE(dg_history_get(h, 0, &entry) == DG_OK);
    REQUIRE(dg_history_delete(h, entry.id) == DG_OK);
    CHECK(dg_engine_destroy(h) == DG_OK);
    CHECK_FALSE(contains(marker2));
}

TEST_CASE("S9: rows kept for a locked database are bounded (oldest dropped) and inserted in order later") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/bounded.db";
    auto db = storage::open_and_migrate(path);
    HistoryStore store(*db);
    int changes = 0;
    CallHistoryRecorder recorder(store, nullptr, [&] { ++changes; });
    auto call = [&](dg_call_id id) {
        Event ev;
        ev.type = DG_EVENT_CALL_STATE;
        ev.call_id = id;
        ev.direction = DG_DIR_OUTGOING;
        ev.remote_uri = "<sip:" + std::to_string(id) + "@example.com>";
        ev.call_state = DG_CALL_DIALING;
        recorder.on_event(ev);
        ev.call_state = DG_CALL_ENDED;
        ev.sip_status = 487;
        recorder.on_event(ev);
    };
    const size_t cap = CallHistoryRecorder::kMaxPendingHistoryRows;
    {
        WriteLock other(path);
        const auto t0 = Clock::now();
        for (dg_call_id id = 1; id <= static_cast<dg_call_id>(cap + 5); ++id) call(id);
        const long long per_call = ms_since(t0) / static_cast<long long>(cap + 5);
        MESSAGE("average recorder time per ended call while locked: " << per_call << " ms");
        CHECK(per_call < 100);
        CHECK(recorder.pending_rows() == cap);
        CHECK(recorder.dropped_rows() == 5);
        CHECK(changes == 0);
        recorder.retry_pending();  // still locked: nothing happens
        CHECK(recorder.pending_rows() == cap);
    }
    recorder.retry_pending();
    CHECK(recorder.pending_rows() == 0);
    CHECK(changes == 1);
    REQUIRE(store.count() == cap);
    // Newest first: call cap+5 ... call 6 (calls 1..5 were dropped).
    CHECK(store.get(0)->remote_uri == "sip:" + std::to_string(cap + 5) + "@example.com");
    CHECK(store.get(static_cast<uint32_t>(cap - 1))->remote_uri == "sip:6@example.com");
    // A new call after the backlog is simply inserted.
    call(1000);
    CHECK(recorder.pending_rows() == 0);
    CHECK(store.count() == cap + 1);
}

TEST_CASE("S9: a second engine on the same database file fails fast with DG_ERR_STORAGE") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/shared.db";
    dg_engine_config c = dgtest::base_config();
    c.db_path = path.c_str();
    {
        // Another holder of the file (another app instance's engine).
        storage::ProcessLock other(path);
        REQUIRE(other.held());
        dg_engine* h = nullptr;
        const auto t0 = Clock::now();
        CHECK(dg_engine_create(&c, &h) == DG_ERR_STORAGE);
        const std::string why = dg_last_error_message();
        CHECK(ms_since(t0) < 1000);
        CHECK(h == nullptr);
        MESSAGE(why);
        CHECK(why.find("in use by another") != std::string::npos);
    }
    dg_engine* h = nullptr;
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    // While this engine runs, nobody else gets the file; afterwards it is free again.
    CHECK_THROWS_AS(storage::ProcessLock{path}, storage::Error);
    CHECK(dg_engine_destroy(h) == DG_OK);
    storage::ProcessLock after(path);
    CHECK(after.held());
}

TEST_CASE("S9: the lock of a crashed process is gone with the process (no stale lock)") {
    DG_SKIP_ON_WINDOWS("the crashed lock holder is a fork()ed child; Windows releases LockFileEx locks when the "
                       "owning process ends, not exercised here");
#if !defined(_WIN32)
    dgtest::TempDir dir;
    const std::string path = dir.path + "/crash.db";
    int ready[2];
    REQUIRE(::pipe(ready) == 0);
    // No engine (no other thread) exists yet: the child only makes
    // async-signal-safe calls and is killed with SIGKILL while holding the lock.
    const pid_t child = ::fork();
    REQUIRE(child >= 0);
    if (child == 0) {
        ::close(ready[0]);
        const int fd = ::open(path.c_str(), O_RDWR | O_CREAT, 0600);
        struct flock lock {};
        lock.l_type = F_WRLCK;
        lock.l_whence = SEEK_SET;
        lock.l_start = static_cast<off_t>(storage::ProcessLock::kLockOffset);
        lock.l_len = 1;
#if defined(F_OFD_SETLK)
        const int ok = fd >= 0 && ::fcntl(fd, F_OFD_SETLK, &lock) == 0;
#else
        const int ok = fd >= 0 && ::fcntl(fd, F_SETLK, &lock) == 0;
#endif
        const char byte = ok ? '1' : '0';
        if (::write(ready[1], &byte, 1) != 1) ::_exit(2);
        for (;;) ::pause();
    }
    ::close(ready[1]);
    char byte = 0;
    REQUIRE(::read(ready[0], &byte, 1) == 1);
    ::close(ready[0]);
    REQUIRE(byte == '1');
    dg_engine_config c = dgtest::base_config();
    c.db_path = path.c_str();
    dg_engine* h = nullptr;
    CHECK(dg_engine_create(&c, &h) == DG_ERR_STORAGE);  // the other process holds it
    ::kill(child, SIGKILL);
    int status = 0;
    REQUIRE(::waitpid(child, &status, 0) == child);
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);  // the kernel released it with the process
    CHECK(dg_engine_destroy(h) == DG_OK);
#endif
}

TEST_CASE("db_path: a refused (foreign) database file keeps its content AND its permissions") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/foreign.db";
    {
        sqlite3* db = nullptr;
        REQUIRE(sqlite3_open(path.c_str(), &db) == SQLITE_OK);
        REQUIRE(sqlite3_exec(db, "CREATE TABLE contacts (name TEXT)", nullptr, nullptr, nullptr) == SQLITE_OK);
        sqlite3_close(db);
    }
#if defined(_WIN32)
    // Windows: the refusal is checked; permission bits do not exist there.
    dg_engine_config c = dgtest::base_config();
    c.db_path = path.c_str();
    dg_engine* h = nullptr;
    CHECK(dg_engine_create(&c, &h) == DG_ERR_STORAGE);
    MESSAGE("skipped on Windows: the permission half (no POSIX mode bits; files inherit their directory's ACL)");
#else
    REQUIRE(::chmod(path.c_str(), 0644) == 0);
    dg_engine_config c = dgtest::base_config();
    c.db_path = path.c_str();
    dg_engine* h = nullptr;
    CHECK(dg_engine_create(&c, &h) == DG_ERR_STORAGE);
    struct stat st {};
    REQUIRE(::stat(path.c_str(), &st) == 0);
    CHECK((st.st_mode & 0777) == 0644);
    // An accepted database of ours is still tightened to 0600.
    const std::string ours = dir.path + "/ours.db";
    c.db_path = ours.c_str();
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    CHECK(dg_engine_destroy(h) == DG_OK);
    REQUIRE(::chmod(ours.c_str(), 0644) == 0);
    REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    CHECK(dg_engine_destroy(h) == DG_OK);
    REQUIRE(::stat(ours.c_str(), &st) == 0);
    CHECK((st.st_mode & 0777) == 0600);
#endif
}
