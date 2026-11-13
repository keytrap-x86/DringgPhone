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
    void checkpoint_truncate() noexcept;

    const std::string& path() const { return path_; }
    bool is_memory() const { return memory_; }

    // Debug builds abort when called from a thread other than the owner.
    void check_thread() const;

private:
    Database() = default;
    friend class Statement;
    [[noreturn]] void throw_sqlite(const char* what) const;

    sqlite3* db_ = nullptr;
    std::string path_;
    bool memory_ = false;
    std::thread::id owner_;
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
