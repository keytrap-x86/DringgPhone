#include "storage/database.hpp"

#include "log.hpp"

#include <sqlite3.h>

#include <cerrno>
#include <cstdio>
#include <cstdlib>
#include <utility>

#if defined(_WIN32)
#include <windows.h>
#else
#include <fcntl.h>
#include <sys/file.h>
#include <sys/stat.h>
#include <unistd.h>
#endif

namespace dringg::storage {

namespace {

// PRAGMA application_id of every database this core creates ("DRNG").
constexpr int64_t kApplicationId = 0x44524E47;

bool is_busy(int rc) {
    const int primary = rc & 0xFF;
    return primary == SQLITE_BUSY || primary == SQLITE_LOCKED;
}

#if !defined(_WIN32)
// Creates the file ahead of SQLite with mode 0600 (independent of the umask,
// which can only remove bits). An existing file is NOT touched here: its
// permissions are tightened only once it has passed the checks in
// Database::open (restrict_own_file), so a foreign, newer or corrupt file that
// is refused stays exactly as it was. SQLite creates the -wal and -shm files
// with the permissions of the main database file. Throws Error if the path is
// unusable.
void prepare_file(const std::string& path) {
    struct stat st {};
    const bool existed = ::stat(path.c_str(), &st) == 0;
    if (existed && !S_ISREG(st.st_mode)) throw Error("database path is not a regular file");
    const int fd = ::open(path.c_str(), O_RDWR | O_CREAT | O_CLOEXEC, 0600);
    if (fd < 0) throw Error("cannot create or open the database file (check that its directory exists and is writable)");
    struct stat now {};
    const bool ours = ::fstat(fd, &now) == 0 && now.st_uid == ::geteuid();
    if (ours && !existed && (now.st_mode & 077) != 0) {
        if (::fchmod(fd, 0600) != 0) log::warn("storage: cannot restrict the database file permissions to 0600");
    }
    ::close(fd);
}

// Tightens a file we own (the accepted database or its side files) to 0600.
void restrict_own_file(const std::string& path) {
    struct stat st {};
    if (::stat(path.c_str(), &st) == 0 && st.st_uid == ::geteuid() && (st.st_mode & 077) != 0) {
        if (::chmod(path.c_str(), 0600) != 0) log::warn("storage: cannot restrict a database file to 0600");
    }
}
#else
// Windows has no permission bits: a new file (and SQLite's -wal / -shm) inherits
// the ACL of its directory. Under the user profile (%LOCALAPPDATA%, where the
// apps keep the database) that ACL grants access to the user, SYSTEM and
// Administrators only, which is the equivalent of 0600. The core does not
// rewrite ACLs: a database placed in a shared directory keeps that directory's
// access rules (documented for app developers in dringg.h's db_path).

// UTF-8 (the ABI's encoding) to UTF-16 for the wide Win32 file API; empty on
// invalid UTF-8.
std::wstring to_wide(const std::string& utf8) {
    if (utf8.empty()) return {};
    const int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, utf8.data(), static_cast<int>(utf8.size()),
                                      nullptr, 0);
    if (n <= 0) return {};
    std::wstring wide(static_cast<size_t>(n), L'\0');
    MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, utf8.data(), static_cast<int>(utf8.size()), wide.data(), n);
    return wide;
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
    sqlite3_busy_timeout(db, self->busy_timeout_ms_);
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

#if !defined(_WIN32)
    // Accepted as ours: only now may its permissions change (before the -wal /
    // -shm files are created from them).
    if (!self->memory_) restrict_own_file(path);
#endif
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
        restrict_own_file(path + "-wal");
        restrict_own_file(path + "-shm");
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
    std::string message = std::string(what) + ": " + sqlite3_errmsg(db_);
    if (is_busy(sqlite3_extended_errcode(db_))) throw BusyError(message);
    throw Error(message);
}

void Database::set_busy_timeout(int ms) {
    check_thread();
    sqlite3_busy_timeout(db_, ms);
    busy_timeout_ms_ = ms;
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
    const int rc = sqlite3_exec(db_, sql, nullptr, nullptr, &err);
    if (rc != SQLITE_OK) {
        std::string message = err ? err : "unknown error";
        sqlite3_free(err);
        if (is_busy(rc)) throw BusyError("database command failed: " + message);
        throw Error("database command failed: " + message);
    }
}

int64_t Database::last_insert_rowid() const { return sqlite3_last_insert_rowid(db_); }

int Database::changes() const { return sqlite3_changes(db_); }

int64_t Database::user_version() {
    Statement s = prepare("PRAGMA user_version");
    return s.step() ? s.column_int64(0) : 0;
}

bool Database::checkpoint_truncate(int busy_timeout_ms) noexcept {
    check_thread();
    if (memory_ || !db_) return true;
    BusyTimeout timeout(*this, busy_timeout_ms);
    int log_frames = 0;
    int checkpointed = 0;
    const int rc = sqlite3_wal_checkpoint_v2(db_, nullptr, SQLITE_CHECKPOINT_TRUNCATE, &log_frames, &checkpointed);
    if (rc == SQLITE_OK && log_frames <= 0) return true;
    log::safe::debug({"storage: WAL checkpoint skipped: ", sqlite3_errstr(rc), " (log frames: ", log_frames, ")"});
    return false;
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

// ---- ProcessLock -------------------------------------------------------------------

ProcessLock::ProcessLock(const std::string& path) {
#if !defined(_WIN32)
    if (path.empty() || path == ":memory:") return;
    struct stat st {};
    if (::stat(path.c_str(), &st) == 0 && !S_ISREG(st.st_mode)) return;  // Database::open reports it
    // Same creation rule as prepare_file(): a new file is 0600.
    const int fd = ::open(path.c_str(), O_RDWR | O_CREAT | O_CLOEXEC, 0600);
    if (fd < 0) return;  // missing directory etc.: Database::open reports it
    int err = EINVAL;
#if defined(F_OFD_SETLK)
    struct flock lock {};
    lock.l_type = F_WRLCK;
    lock.l_whence = SEEK_SET;
    lock.l_start = static_cast<off_t>(kLockOffset);
    lock.l_len = 1;
    if (::fcntl(fd, F_OFD_SETLK, &lock) == 0) {
        fd_ = fd;
        return;
    }
    err = errno;
#endif
    if (err == EINVAL || err == ENOSYS) {
        // Fallback when F_OFD_SETLK is absent at compile time or unsupported by
        // the running kernel (e.g. macOS < 15 / iOS < 18 / Android): flock() is
        // per open-file-description and survives prepare_file()'s close(fd).
        if (::flock(fd, LOCK_EX | LOCK_NB) == 0) {
            fd_ = fd;
            return;
        }
        err = errno;
    }
    ::close(fd);
    if (err == EAGAIN || err == EACCES || err == EWOULDBLOCK) {
        throw Error("the database is in use by another DringgPhone engine (another app instance or process); "
                    "only one engine may use a database file at a time");
    }
    // The file system does not support record locks: run without exclusivity.
    log::warn("storage: cannot lock the database file for exclusive use (errno " + std::to_string(err) +
              "); a second engine on the same file would not be detected");
#else
    if (path.empty() || path == ":memory:") return;
    const std::wstring wide = to_wide(path);
    if (wide.empty()) return;  // not valid UTF-8: Database::open reports it
    const DWORD attrs = GetFileAttributesW(wide.c_str());
    if (attrs != INVALID_FILE_ATTRIBUTES && (attrs & FILE_ATTRIBUTE_DIRECTORY) != 0) return;  // Database::open reports it
    // Shared read/write/delete: SQLite opens its own handles of the same file. The handle is not
    // inheritable (no SECURITY_ATTRIBUTES), the equivalent of O_CLOEXEC.
    HANDLE h = CreateFileW(wide.c_str(), GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                           nullptr, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return;  // missing directory etc.: Database::open reports it
    OVERLAPPED at{};
    at.Offset = static_cast<DWORD>(static_cast<unsigned long long>(kWindowsLockOffset) & 0xFFFFFFFFULL);
    at.OffsetHigh = static_cast<DWORD>(static_cast<unsigned long long>(kWindowsLockOffset) >> 32);
    if (LockFileEx(h, LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &at)) {
        handle_ = h;
        return;
    }
    const DWORD err = GetLastError();
    CloseHandle(h);
    if (err == ERROR_LOCK_VIOLATION || err == ERROR_SHARING_VIOLATION) {
        throw Error("the database is in use by another DringgPhone engine (another app instance or process); "
                    "only one engine may use a database file at a time");
    }
    // The file system does not support byte-range locks: run without exclusivity.
    log::warn("storage: cannot lock the database file for exclusive use (Windows error " + std::to_string(err) +
              "); a second engine on the same file would not be detected");
#endif
}

ProcessLock::~ProcessLock() {
#if defined(_WIN32)
    if (handle_) CloseHandle(static_cast<HANDLE>(handle_));  // releases the lock
#else
    if (fd_ >= 0) ::close(fd_);  // releases the lock
#endif
}

} // namespace dringg::storage
