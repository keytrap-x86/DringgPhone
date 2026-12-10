// SQLite wrappers (CORE-020, ADR 0004): RAII database and statement handles.
//
// Rules for everything built on this:
//  - Prepared statements only. SQL text is a compile-time constant; every value
//    reaches SQLite through bind_*(). Nothing here builds SQL from data.
//  - A Database is confined to the thread that opened it (the engine thread):
//    every operation asserts that in debug builds (threading-model.md rule 1).
//  - Failures throw storage::Error; the C boundary maps it to DG_ERR_STORAGE.
#pragma once

#include <cstdint>
#include <memory>
#include <stdexcept>
#include <string>
#include <string_view>
#include <thread>

struct sqlite3;
struct sqlite3_stmt;

namespace dringg::storage {

// Any storage failure: open, corrupt or foreign file, newer schema, I/O, SQL.
// what() is a clear, path-free sentence.
class Error : public std::runtime_error {
public:
    using std::runtime_error::runtime_error;
};

// The database is locked by another connection or process (SQLITE_BUSY /
// SQLITE_LOCKED after the busy timeout): the operation may succeed later.
class BusyError : public Error {
public:
    using Error::Error;
};

// Busy timeout of the default connection settings (dg_* storage functions).
inline constexpr int kDefaultBusyTimeoutMs = 5000;

class Database;

// One prepared statement. Movable, not copyable. Bindings are 1-based.
class Statement {
public:
    Statement(Statement&& other) noexcept;
    Statement& operator=(Statement&& other) noexcept;
    Statement(const Statement&) = delete;
    Statement& operator=(const Statement&) = delete;
    ~Statement();

    Statement& bind_text(int index, std::string_view value);  // stored as given (length-bound, NULs allowed)
    Statement& bind_int64(int index, int64_t value);
    Statement& bind_null(int index);

    // true: a row is available; false: done. Throws Error on failure.
    bool step();
    // Runs a statement that returns no rows to completion.
    void run();
    // Rewinds and clears all bindings so the statement can be run again.
    void reset();

    int64_t column_int64(int column) const;
    std::string column_text(int column) const;  // NULL reads as ""
    bool column_is_null(int column) const;

private:
    friend class Database;
    Statement(Database* db, sqlite3_stmt* stmt) : db_(db), stmt_(stmt) {}
    void finalize() noexcept;

    Database* db_ = nullptr;
    sqlite3_stmt* stmt_ = nullptr;
};

class Database {
public:
    // Opens (creating it, mode 0600 on POSIX) the database at `path`, or a private
    // in-memory one for ":memory:", and applies the connection settings:
    // journal_mode=WAL, foreign_keys=ON, secure_delete=ON, a busy timeout,
    // defensive mode. Before anything is written the file is checked: not a
    // database, corrupt, not ours (application_id / foreign tables), or a
    // user_version above `max_user_version` => Error, file untouched. The
    // calling thread becomes the owner thread. Does not migrate (see schema.hpp).
    static std::unique_ptr<Database> open(const std::string& path, int max_user_version);

    ~Database();  // callable from any thread (error paths); closes the handle
    Database(const Database&) = delete;
    Database& operator=(const Database&) = delete;

    // `sql` must be a literal / constant; it is compiled once per call.
    Statement prepare(const char* sql);
    // Runs a constant script of one or more statements without parameters or rows
    // (BEGIN/COMMIT, migrations, pragmas with fixed values).
    void exec(const char* sql);

    int64_t last_insert_rowid() const;
    int changes() const;  // rows changed by the most recent INSERT/UPDATE/DELETE
    int64_t user_version();

    // After deletes: folds the write-ahead log back and truncates it so deleted
    // data does not linger there. Best effort (a busy database is not an error).
    // Returns true if the WAL is fully checkpointed and truncated (or not
    // applicable, e.g. in-memory database), false if frames remain or busy.
    bool checkpoint_truncate(int busy_timeout_ms = 0) noexcept;

    const std::string& path() const { return path_; }
    bool is_memory() const { return memory_; }

    // How long a statement waits for another connection's lock before it
    // fails with BusyError. Default kDefaultBusyTimeoutMs.
    void set_busy_timeout(int ms);
    int busy_timeout() const { return busy_timeout_ms_; }

    // Debug builds abort when called from a thread other than the owner.
    void check_thread() const;

private:
    Database() = default;
    friend class Statement;
    [[noreturn]] void throw_sqlite(const char* what) const;

    sqlite3* db_ = nullptr;
    std::string path_;
    bool memory_ = false;
    int busy_timeout_ms_ = kDefaultBusyTimeoutMs;
    std::thread::id owner_;
};

// Scoped busy timeout (e.g. short for writes that must not stall the engine
// thread); restores the previous value.
class BusyTimeout {
public:
    BusyTimeout(Database& db, int ms) : db_(db), previous_(db.busy_timeout()) { db_.set_busy_timeout(ms); }
    ~BusyTimeout() { db_.set_busy_timeout(previous_); }
    BusyTimeout(const BusyTimeout&) = delete;
    BusyTimeout& operator=(const BusyTimeout&) = delete;

private:
    Database& db_;
    int previous_;
};

// Exclusive use of a database file by ONE engine (REVIEW-002 S9): an OS
// advisory lock on one byte of the database file far beyond SQLite's own lock
// bytes (an open-file-description lock where the OS has them -- macOS, Linux
// -- so it neither interferes with SQLite's locks nor is lost when another
// descriptor of the file is closed; process-wide POSIX record lock otherwise).
// The kernel releases it when the descriptor is closed, including when the
// process exits or crashes: no stale lock is ever left behind, and nothing is
// written to the file. Acquired before the database is opened; a second
// engine (another process, or another holder in this one) fails at once with
// Error("... in use by another ..."). ":memory:": no lock.
// Windows: the same idea with LockFileEx (exclusive, fail immediately) on a
// handle of the file. Windows byte-range locks are MANDATORY (they block other
// handles' reads and writes of the range, SQLite's own included), so the byte
// is kWindowsLockOffset, far past any size a SQLite database can reach, not
// kLockOffset (which a database over 1 GiB would use for data). The kernel
// releases it when the handle is closed or the process ends.
// A path that cannot be opened is not an error here (Database::open reports it).
class ProcessLock {
public:
    explicit ProcessLock(const std::string& path);
    ~ProcessLock();
    ProcessLock(const ProcessLock&) = delete;
    ProcessLock& operator=(const ProcessLock&) = delete;
#if defined(_WIN32)
    bool held() const { return handle_ != nullptr; }
#else
    bool held() const { return fd_ >= 0; }
#endif

    static constexpr long long kLockOffset = 0x40000000LL + 0x10000;  // 1 GiB + 64 KiB: past SQLite's lock bytes
    static constexpr long long kWindowsLockOffset = 0x7FFFFFFF00000000LL;  // ~8 EiB: never file data (SQLite max ~281 TB)

private:
#if defined(_WIN32)
    void* handle_ = nullptr;  // HANDLE of the locked file, nullptr when not held
#else
    int fd_ = -1;
#endif
};

// BEGIN IMMEDIATE ... COMMIT; rolls back when destroyed without commit().
class Transaction {
public:
    explicit Transaction(Database& db);
    ~Transaction();
    Transaction(const Transaction&) = delete;
    Transaction& operator=(const Transaction&) = delete;
    void commit();

private:
    Database& db_;
    bool open_ = false;
};

} // namespace dringg::storage
