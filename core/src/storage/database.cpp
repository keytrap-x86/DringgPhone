#include "storage/database.hpp"

#include "log.hpp"

#include <sqlite3.h>

#include <cstdio>
#include <cstdlib>
#include <utility>

#if !defined(_WIN32)
#include <fcntl.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

namespace dringg::storage {

namespace {

constexpr int kBusyTimeoutMs = 5000;
// PRAGMA application_id of every database this core creates ("DRNG").
constexpr int64_t kApplicationId = 0x44524E47;

#if !defined(_WIN32)
// Creates the file ahead of SQLite with mode 0600 (independent of the umask,
// which can only remove bits) and tightens an existing file that we own.
// SQLite creates the -wal and -shm files with the permissions of the main
// database file, so they inherit this. Throws Error if the path is unusable.
void prepare_file(const std::string& path) {
    struct stat st {};
    const bool existed = ::stat(path.c_str(), &st) == 0;
    if (existed && !S_ISREG(st.st_mode)) throw Error("database path is not a regular file");
    const int fd = ::open(path.c_str(), O_RDWR | O_CREAT | O_CLOEXEC, 0600);
    if (fd < 0) throw Error("cannot create or open the database file (check that its directory exists and is writable)");
    struct stat now {};
    const bool ours = ::fstat(fd, &now) == 0 && now.st_uid == ::geteuid();
    if (ours && (!existed || (now.st_mode & 077) != 0)) {
        if (::fchmod(fd, 0600) != 0) log::warn("storage: cannot restrict the database file permissions to 0600");
    }
    ::close(fd);
}

void restrict_sibling(const std::string& path) {
    struct stat st {};
    if (::stat(path.c_str(), &st) == 0 && st.st_uid == ::geteuid() && (st.st_mode & 077) != 0) {
        if (::chmod(path.c_str(), 0600) != 0) log::warn("storage: cannot restrict a database side file to 0600");
    }
}
#endif

[[noreturn]] void throw_open(const char* what, sqlite3* db, int rc) {
    std::string message = std::string(what) + ": " + (db ? sqlite3_errmsg(db) : sqlite3_errstr(rc));
    if (db) sqlite3_close_v2(db);
    throw Error(message);
}

} // namespace

// ---- Statement -----------------------------------------------------------------

Statement::Statement(Statement&& other) noexcept : db_(other.db_), stmt_(other.stmt_) {
    other.stmt_ = nullptr;
}

Statement& Statement::operator=(Statement&& other) noexcept {
    if (this != &other) {
        finalize();
        db_ = other.db_;
        stmt_ = other.stmt_;
        other.stmt_ = nullptr;
    }
    return *this;
}

Statement::~Statement() { finalize(); }

void Statement::finalize() noexcept {
    if (stmt_) sqlite3_finalize(stmt_);
    stmt_ = nullptr;
}

Statement& Statement::bind_text(int index, std::string_view value) {
    db_->check_thread();
    // SQLITE_TRANSIENT: SQLite copies, so the caller's buffer may go away at once.
    const int rc = sqlite3_bind_text64(stmt_, index, value.data(), static_cast<sqlite3_uint64>(value.size()),
                                       SQLITE_TRANSIENT, SQLITE_UTF8);
    if (rc != SQLITE_OK) db_->throw_sqlite("cannot bind a text value");
    return *this;
}

Statement& Statement::bind_int64(int index, int64_t value) {
    db_->check_thread();
    if (sqlite3_bind_int64(stmt_, index, value) != SQLITE_OK) db_->throw_sqlite("cannot bind an integer value");
    return *this;
}

Statement& Statement::bind_null(int index) {
    db_->check_thread();
    if (sqlite3_bind_null(stmt_, index) != SQLITE_OK) db_->throw_sqlite("cannot bind NULL");
    return *this;
}

bool Statement::step() {
    db_->check_thread();
    const int rc = sqlite3_step(stmt_);
    if (rc == SQLITE_ROW) return true;
    if (rc == SQLITE_DONE) return false;
    db_->throw_sqlite("database statement failed");
}

void Statement::run() {
    while (step()) {
    }
}

void Statement::reset() {
    db_->check_thread();
    sqlite3_reset(stmt_);  // reports the error of the last step, which was already thrown
    sqlite3_clear_bindings(stmt_);
}

int64_t Statement::column_int64(int column) const { return sqlite3_column_int64(stmt_, column); }

std::string Statement::column_text(int column) const {
    const unsigned char* text = sqlite3_column_text(stmt_, column);
    if (!text) return {};
    return std::string(reinterpret_cast<const char*>(text), static_cast<size_t>(sqlite3_column_bytes(stmt_, column)));
}

bool Statement::column_is_null(int column) const { return sqlite3_column_type(stmt_, column) == SQLITE_NULL; }

// ---- Database ------------------------------------------------------------------

std::unique_ptr<Database> Database::open(const std::string& path, int max_user_version) {
    if (path.empty()) throw Error("database path is empty");
    std::unique_ptr<Database> self(new Database());
    self->path_ = path;
    self->memory_ = path == ":memory:";
    self->owner_ = std::this_thread::get_id();
#if !defined(_WIN32)
    if (!self->memory_) prepare_file(path);
#endif
    sqlite3* db = nullptr;
    const int rc = sqlite3_open_v2(path.c_str(), &db, SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX,
                                   nullptr);
    if (rc != SQLITE_OK) throw_open("cannot open the database", db, rc);
    self->db_ = db;  // owned from here on: the destructor closes it
    sqlite3_busy_timeout(db, kBusyTimeoutMs);
    // Hardening: no schema editing through SQL, no trusted-schema functions.
    sqlite3_db_config(db, SQLITE_DBCONFIG_DEFENSIVE, 1, nullptr);
    sqlite3_db_config(db, SQLITE_DBCONFIG_TRUSTED_SCHEMA, 0, nullptr);

    // Read-only checks first: nothing below changes the file until they pass.
    // The first read of a file that is not a database fails here (SQLITE_NOTADB).
    int64_t tables = 0;
    try {
        {
            Statement s = self->prepare("SELECT count(*) FROM sqlite_master");
            if (s.step()) tables = s.column_int64(0);
        }
        Statement s = self->prepare("PRAGMA quick_check(1)");
        if (!s.step() || s.column_text(0) != "ok") throw Error("integrity check failed");
    } catch (const Error& e) {
        throw Error(std::string("the file is not a usable SQLite database (") + e.what() + ")");
    }
    const int64_t version = self->user_version();
    if (version > max_user_version) {
        throw Error("the database schema version " + std::to_string(version) +
                    " is newer than this version of the core supports (" + std::to_string(max_user_version) +
                    "); update the app or use another database file");
    }
    if (version == 0 && tables != 0) throw Error("the file is a SQLite database that does not belong to DringgPhone");
    if (version > 0) {
        Statement s = self->prepare("PRAGMA application_id");
        if (!s.step() || s.column_int64(0) != kApplicationId) {
            throw Error("the file is a SQLite database that does not belong to DringgPhone");
        }
    }

    self->exec("PRAGMA foreign_keys=ON");
    self->exec("PRAGMA secure_delete=ON");
    {
        Statement s = self->prepare("PRAGMA journal_mode=WAL");
        const std::string mode = s.step() ? s.column_text(0) : std::string();
        if (!self->memory_ && mode != "wal") {
            log::warn("storage: write-ahead logging is not available here (journal mode '" + mode +
                      "'); using it as is");
        }
    }
#if !defined(_WIN32)
    if (!self->memory_) {
        restrict_sibling(path + "-wal");
        restrict_sibling(path + "-shm");
    }
#endif
    return self;
}

Database::~Database() {
    if (db_) sqlite3_close_v2(db_);  // checkpoints and removes -wal/-shm when it is the last connection
}

void Database::check_thread() const {
#ifndef NDEBUG
    if (std::this_thread::get_id() != owner_) {
        std::fprintf(stderr, "dringg: database used from a thread other than the engine thread (%s)\n", __FILE__);
        std::abort();
    }
#endif
}

void Database::throw_sqlite(const char* what) const {
    throw Error(std::string(what) + ": " + sqlite3_errmsg(db_));
}

Statement Database::prepare(const char* sql) {
    check_thread();
    sqlite3_stmt* stmt = nullptr;
    if (sqlite3_prepare_v2(db_, sql, -1, &stmt, nullptr) != SQLITE_OK) {
        throw_sqlite("cannot prepare a database statement");
    }
    return Statement(this, stmt);
}

void Database::exec(const char* sql) {
    check_thread();
    char* err = nullptr;
    if (sqlite3_exec(db_, sql, nullptr, nullptr, &err) != SQLITE_OK) {
        std::string message = err ? err : "unknown error";
        sqlite3_free(err);
        throw Error("database command failed: " + message);
    }
}

int64_t Database::last_insert_rowid() const { return sqlite3_last_insert_rowid(db_); }

int Database::changes() const { return sqlite3_changes(db_); }

int64_t Database::user_version() {
    Statement s = prepare("PRAGMA user_version");
    return s.step() ? s.column_int64(0) : 0;
}

void Database::checkpoint_truncate() noexcept {
    if (memory_ || !db_) return;
    int log_frames = 0;
    int checkpointed = 0;
    const int rc = sqlite3_wal_checkpoint_v2(db_, nullptr, SQLITE_CHECKPOINT_TRUNCATE, &log_frames, &checkpointed);
    if (rc != SQLITE_OK) log::debug(std::string("storage: WAL checkpoint skipped: ") + sqlite3_errstr(rc));
}

// ---- Transaction -----------------------------------------------------------------

Transaction::Transaction(Database& db) : db_(db) {
    db_.exec("BEGIN IMMEDIATE");
    open_ = true;
}

Transaction::~Transaction() {
    if (!open_) return;
    try {
        db_.exec("ROLLBACK");
    } catch (...) {  // the connection is unusable anyway; never throw from a destructor
    }
}

void Transaction::commit() {
    db_.exec("COMMIT");
    open_ = false;
}

} // namespace dringg::storage
