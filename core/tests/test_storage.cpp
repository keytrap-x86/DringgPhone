// CORE-020: SQLite storage layer — open/migrate, file safety, permissions,
// persistence-disabled behaviour, thread confinement through the C ABI.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "saved_accounts.hpp"
#include "storage/database.hpp"
#include "storage/schema.hpp"

#include <sqlite3.h>
#if !defined(_WIN32)
#include <sys/stat.h>
#endif

#include <atomic>
#include <cstring>
#include <fstream>
#include <iterator>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace dringg;

std::string read_file(const std::string& path) {
    std::ifstream in(path, std::ios::binary);
    return std::string(std::istreambuf_iterator<char>(in), std::istreambuf_iterator<char>());
}

void write_file(const std::string& path, const std::string& bytes) {
    std::ofstream out(path, std::ios::binary | std::ios::trunc);
    out << bytes;
}

bool exists(const std::string& path) {
    std::error_code ec;
    return std::filesystem::exists(dgtest::path_from_utf8(path), ec);
}

#if !defined(_WIN32)
mode_t mode_of(const std::string& path) {
    struct stat st {};
    REQUIRE(::stat(path.c_str(), &st) == 0);
    return st.st_mode & 0777;
}
#endif

// Creates a plain SQLite file with raw SQL (as another program or an older/newer core would).
void raw_sql(const std::string& path, const char* sql) {
    sqlite3* db = nullptr;
    REQUIRE(sqlite3_open(path.c_str(), &db) == SQLITE_OK);
    char* err = nullptr;
    const int rc = sqlite3_exec(db, sql, nullptr, nullptr, &err);
    CHECK_MESSAGE(rc == SQLITE_OK, (err ? err : ""));
    sqlite3_free(err);
    sqlite3_close(db);
}

// Opens through the storage layer and returns the error text ("" if it opened).
std::string open_error(const std::string& path) {
    try {
        storage::open_and_migrate(path);
    } catch (const storage::Error& e) {
        return e.what();
    }
    return "";
}

int64_t scalar(storage::Database& db, const char* sql) {
    storage::Statement s = db.prepare(sql);
    REQUIRE(s.step());
    return s.column_int64(0);
}

dg_saved_account minimal_account(const char* user) {
    dg_saved_account a{};
    a.struct_size = sizeof(a);
    std::strcpy(a.username, user);
    std::strcpy(a.domain, "pbx.example.com");
    a.enabled = 1;
    return a;
}

} // namespace

TEST_CASE("storage: migration from an empty database creates schema v2") {
    auto db = storage::open_and_migrate(":memory:");
    CHECK(db->user_version() == storage::latest_version());
    CHECK(db->user_version() == 2);
    CHECK(scalar(*db, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'accounts'") == 1);
    CHECK(scalar(*db, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'call_history'") == 1);
    CHECK(scalar(*db, "SELECT count(*) FROM pragma_table_info('call_history') WHERE name = 'recording_path'") == 1);
    CHECK(scalar(*db, "SELECT count(*) FROM pragma_table_info('call_history') WHERE name = 'recording_duration_ms'") == 1);
    CHECK(scalar(*db, "SELECT count(*) FROM pragma_table_info('call_history') WHERE name = 'recording_status'") == 1);
    CHECK(scalar(*db, "PRAGMA foreign_keys") == 1);
    CHECK(scalar(*db, "PRAGMA secure_delete") == 1);
    CHECK(scalar(*db, "PRAGMA application_id") == 0x44524E47);
    // Migrating again is a no-op.
    storage::migrate(*db, storage::migrations());
    CHECK(db->user_version() == 2);
}

TEST_CASE("storage: connection settings of a file database (WAL, foreign keys, secure delete)") {
    dgtest::TempDir dir;
    auto db = storage::open_and_migrate(dir.path + "/s.db");
    storage::Statement s = db->prepare("PRAGMA journal_mode");
    REQUIRE(s.step());
    CHECK(s.column_text(0) == "wal");
    CHECK(scalar(*db, "PRAGMA foreign_keys") == 1);
    CHECK(scalar(*db, "PRAGMA secure_delete") == 1);
}

TEST_CASE("storage: reopening keeps the data and does not migrate again") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/keep.db";
    std::string uuid;
    {
        auto db = storage::open_and_migrate(path);
        SavedAccounts accounts(*db);
        REQUIRE(accounts.put(minimal_account("alice"), uuid) == DG_OK);
        CHECK(accounts.count() == 1);
    }
    {
        auto db = storage::open_and_migrate(path);
        CHECK(db->user_version() == 2);
        SavedAccounts accounts(*db);
        REQUIRE(accounts.count() == 1);
        const auto a = accounts.get(0);
        REQUIRE(a);
        CHECK(a->uuid == uuid);
        CHECK(a->username == "alice");
    }
}

TEST_CASE("storage: migrations are ordered, transactional and extendable") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/mig.db";
    auto db = storage::Database::open(path, 4);
    // First apply only v1, insert a history row, then upgrade to v2 and verify existing data survives.
    const auto all = storage::migrations();
    REQUIRE(all.size() >= 2);
    storage::migrate(*db, std::vector<storage::Migration>{all[0]});
    REQUIRE(db->user_version() == 1);
    db->exec("INSERT INTO call_history (account_uuid, remote_uri, remote_display, direction, started_at, ended_at, duration_ms, end_sip_status) "
             "VALUES ('', 'sip:old@example.com', 'Old', 0, 1000, 6000, 5000, 200)");
    storage::migrate(*db, all);
    REQUIRE(db->user_version() == 2);
    CHECK(scalar(*db, "SELECT count(*) FROM call_history WHERE remote_uri = 'sip:old@example.com' AND recording_status = 0") == 1);

    // A later build adds v3; data of v2 survives, user_version moves with the DDL.
    {
        SavedAccounts accounts(*db);
        std::string uuid;
        REQUIRE(accounts.put(minimal_account("bob"), uuid) == DG_OK);
    }
    std::vector<storage::Migration> list(all.begin(), all.end());
    list.push_back({3, "ALTER TABLE accounts ADD COLUMN note TEXT NOT NULL DEFAULT ''"});
    storage::migrate(*db, list);
    CHECK(db->user_version() == 3);
    CHECK(scalar(*db, "SELECT count(*) FROM accounts") == 1);
    CHECK(scalar(*db, "SELECT count(*) FROM pragma_table_info('accounts') WHERE name = 'note'") == 1);

    // A failing migration changes nothing at all (statement 1 is rolled back with statement 2).
    list.push_back({4, "CREATE TABLE half_done (x); CREATE TABLE half_done (y)"});
    CHECK_THROWS_AS(storage::migrate(*db, list), storage::Error);
    CHECK(db->user_version() == 3);
    CHECK(scalar(*db, "SELECT count(*) FROM sqlite_master WHERE name = 'half_done'") == 0);

    // A list that is not strictly increasing is refused.
    std::vector<storage::Migration> bad = {{1, "SELECT 1"}, {1, "SELECT 1"}};
    auto fresh = storage::Database::open(":memory:", 4);
    CHECK_THROWS_AS(storage::migrate(*fresh, bad), storage::Error);
    CHECK(fresh->user_version() == 0);

    // The previous build (knows only v2) refuses the v3 database and leaves it alone.
    db.reset();
    const std::string before = read_file(path);
    const std::string message = open_error(path);  // open_and_migrate: this build's latest is 2
    CHECK(message.find("newer") != std::string::npos);
    CHECK(read_file(path) == before);
}

TEST_CASE("storage: a garbage file is rejected with an error and left untouched") {
    dgtest::TempDir dir;
    for (size_t size : {size_t(50), size_t(100), size_t(4096), size_t(70000)}) {
        const std::string path = dir.path + "/garbage" + std::to_string(size) + ".db";
        std::string junk;
        for (size_t i = 0; i < size; ++i) junk += static_cast<char>('A' + i % 23);
        write_file(path, junk);
        const std::string message = open_error(path);
        CAPTURE(size);
        CHECK_FALSE(message.empty());
        CHECK(message.find("SQLite") != std::string::npos);
        CHECK(read_file(path) == junk);
        CHECK_FALSE(exists(path + "-wal"));
    }
}

TEST_CASE("storage: a truncated or damaged database is rejected without modification") {
    dgtest::TempDir dir;
    const std::string good = dir.path + "/good.db";
    {
        auto db = storage::open_and_migrate(good);
        SavedAccounts accounts(*db);
        std::string uuid;
        for (int i = 0; i < 30; ++i) REQUIRE(accounts.put(minimal_account(("u" + std::to_string(i)).c_str()), uuid) == DG_OK);
    }
    std::string bytes = read_file(good);
    REQUIRE(bytes.size() >= 8192);
    const std::string damaged = dir.path + "/damaged.db";
    bytes.replace(4096, 4096, std::string(4096, '\xAB'));  // page 2 overwritten with noise
    write_file(damaged, bytes);
    const std::string message = open_error(damaged);
    CHECK_FALSE(message.empty());
    CHECK(read_file(damaged) == bytes);
}

TEST_CASE("storage: a database with a newer schema version is refused and untouched") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/newer.db";
    {
        auto db = storage::open_and_migrate(path);
        db->exec("PRAGMA user_version = 99");
    }
    const std::string before = read_file(path);
    const std::string message = open_error(path);
    CHECK(message.find("newer") != std::string::npos);
    CHECK(message.find("99") != std::string::npos);
    CHECK(read_file(path) == before);
}

TEST_CASE("storage: another program's SQLite database is not adopted") {
    dgtest::TempDir dir;
    const std::string path = dir.path + "/foreign.db";
    raw_sql(path, "CREATE TABLE contacts (name TEXT); INSERT INTO contacts VALUES ('x');");
    const std::string before = read_file(path);
    CHECK(open_error(path).find("does not belong") != std::string::npos);
    CHECK(read_file(path) == before);

    const std::string other = dir.path + "/other-app.db";  // versioned by someone else
    raw_sql(other, "PRAGMA application_id = 12345; PRAGMA user_version = 1; CREATE TABLE t (x);");
    const std::string before_other = read_file(other);
    CHECK(open_error(other).find("does not belong") != std::string::npos);
    CHECK(read_file(other) == before_other);
}

TEST_CASE("storage: unusable paths fail cleanly") {
    dgtest::TempDir dir;
    CHECK_FALSE(open_error(dir.path + "/no/such/dir/x.db").empty());
    CHECK_FALSE(open_error(dir.path).empty());  // a directory
    CHECK_FALSE(open_error("").empty());
}

TEST_CASE("storage: the database file and its -wal/-shm files are not readable by others (umask 0)") {
    DG_SKIP_ON_WINDOWS("no POSIX permission bits or umask; the files inherit their directory's ACL (dringg.h db_path)");
#if !defined(_WIN32)
    dgtest::TempDir dir;
    const mode_t old = ::umask(0);  // the file must be private whatever the process umask says
    const std::string fresh = dir.path + "/fresh.db";
    const std::string loose = dir.path + "/loose.db";
    write_file(loose, "");  // an empty file created with the permissive umask
    REQUIRE(::chmod(loose.c_str(), 0666) == 0);
    {
        auto db = storage::open_and_migrate(fresh);
        auto db2 = storage::open_and_migrate(loose);
        SavedAccounts accounts(*db);
        std::string uuid;
        REQUIRE(accounts.put(minimal_account("carol"), uuid) == DG_OK);  // WAL is in use now
        for (const std::string& path : {fresh, loose}) {
            CAPTURE(path);
            CHECK((mode_of(path) & 077) == 0);
            REQUIRE(exists(path + "-wal"));
            REQUIRE(exists(path + "-shm"));
            CHECK((mode_of(path + "-wal") & 077) == 0);
            CHECK((mode_of(path + "-shm") & 077) == 0);
        }
        CHECK(mode_of(fresh) == 0600);
    }
    ::umask(old);
#endif
}

TEST_CASE("storage: statements bind values as data (SQL metacharacters, quotes, NUL bytes)") {
    auto db = storage::Database::open(":memory:", 1);
    db->exec("CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)");
    const std::vector<std::string> values = {
        "x'); DROP TABLE t;--", "\" OR \"1\"=\"1", "100% _wild_ \\ back", std::string("nul\0inside", 10),
        "emoji \xF0\x9F\x99\x82 and \xC3\xBCml\xC3\xA4ut", ""};
    for (const std::string& v : values) {
        storage::Statement ins = db->prepare("INSERT INTO t (v) VALUES (?1)");
        ins.bind_text(1, v);
        ins.run();
    }
    storage::Statement sel = db->prepare("SELECT v FROM t ORDER BY id");
    for (const std::string& v : values) {
        REQUIRE(sel.step());
        CHECK(sel.column_text(0) == v);
    }
    CHECK_FALSE(sel.step());
    CHECK(scalar(*db, "SELECT count(*) FROM t") == static_cast<int64_t>(values.size()));
}

TEST_CASE("storage: bad SQL and constraint violations throw storage::Error") {
    auto db = storage::open_and_migrate(":memory:");
    CHECK_THROWS_AS(db->prepare("SELEKT 1"), storage::Error);
    CHECK_THROWS_AS(db->exec("INSERT INTO accounts (uuid) VALUES ('short')"), storage::Error);
}

namespace {

struct StorageEngine {
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    dg_status status = DG_OK;
    explicit StorageEngine(const char* db_path) {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.db_path = db_path;
        status = dg_engine_create(&c, &h);
    }
    ~StorageEngine() {
        if (h) CHECK(dg_engine_destroy(h) == DG_OK);
    }
};

} // namespace

TEST_CASE("storage: dg_engine_create reports a bad database as DG_ERR_STORAGE and keeps the file") {
    dgtest::TempDir dir;
    const std::string garbage = dir.path + "/garbage.db";
    const std::string junk(5000, 'Q');
    write_file(garbage, junk);
    {
        StorageEngine e(garbage.c_str());
        CHECK(e.status == DG_ERR_STORAGE);
        CHECK(e.h == nullptr);
        CHECK(std::string(dg_last_error_message()).find("SQLite") != std::string::npos);
    }
    CHECK(read_file(garbage) == junk);

    const std::string newer = dir.path + "/newer.db";
    {
        auto db = storage::open_and_migrate(newer);
        db->exec("PRAGMA user_version = 42");
    }
    {
        StorageEngine e(newer.c_str());
        CHECK(e.status == DG_ERR_STORAGE);
        CHECK(std::string(dg_last_error_message()).find("newer") != std::string::npos);
    }
    // The engine slot was released: a healthy engine can be created afterwards.
    StorageEngine ok((dir.path + "/ok.db").c_str());
    CHECK(ok.status == DG_OK);
}

TEST_CASE("storage: db_path is validated and a missing directory is a storage error") {
    dgtest::TempDir dir;
    {
        StorageEngine e("/tmp/dringg\n-evil.db");
        CHECK(e.status == DG_ERR_INVALID_ARG);
    }
    {
        StorageEngine e((dir.path + "/missing-dir/x.db").c_str());
        CHECK(e.status == DG_ERR_STORAGE);
    }
}

TEST_CASE("storage: persistence disabled -> every storage function returns DG_ERR_INVALID_STATE") {
    for (const char* path : {static_cast<const char*>(nullptr), ""}) {
        dgtest::EventLog log;
        dg_engine* h = nullptr;
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.db_path = path;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);

        dg_saved_account a = minimal_account("dave");
        char uuid[DG_UUID_SIZE];
        uint32_t n = 0;
        dg_saved_account out{};
        out.struct_size = sizeof(out);
        dg_history_entry entry{};
        entry.struct_size = sizeof(entry);
        CHECK(dg_saved_account_put(h, &a, uuid) == DG_ERR_INVALID_STATE);
        CHECK(dg_saved_account_count(h, &n) == DG_ERR_INVALID_STATE);
        CHECK(dg_saved_account_get(h, 0, &out) == DG_ERR_INVALID_STATE);
        CHECK(dg_saved_account_delete(h, "00000000-0000-4000-8000-000000000000") == DG_ERR_INVALID_STATE);
        CHECK(dg_history_count(h, &n) == DG_ERR_INVALID_STATE);
        CHECK(dg_history_get(h, 0, &entry) == DG_ERR_INVALID_STATE);
        CHECK(dg_history_list(h, 0, 1, &entry, sizeof(entry), &n) == DG_ERR_INVALID_STATE);
        CHECK(dg_history_delete(h, 1) == DG_ERR_INVALID_STATE);
        CHECK(dg_history_clear(h) == DG_ERR_INVALID_STATE);
        CHECK(std::string(dg_last_error_message()).find("persistence is disabled") != std::string::npos);

        // Nothing is recorded: a failing call ends, and no HISTORY_CHANGED appears.
        dg_account_config acc = dgtest::account_config("tester", "127.0.0.1:1");
        acc.transport = DG_TRANSPORT_TCP;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &acc, &id) == DG_OK);
        dg_call_id call = 0;
        REQUIRE(dg_call_make(h, id, "100", &call) == DG_OK);
        CHECK(log.wait_call_state(call, DG_CALL_ENDED));
        for (const auto& e : log.snapshot()) CHECK(e.type != DG_EVENT_HISTORY_CHANGED);
        CHECK(dg_engine_destroy(h) == DG_OK);
    }
}

TEST_CASE("storage: concurrent callers are serialised on the engine thread") {
    dgtest::TempDir dir;
    StorageEngine e((dir.path + "/mt.db").c_str());
    REQUIRE(e.status == DG_OK);
    constexpr int kThreads = 4;
    constexpr int kPerThread = 10;
    std::atomic<int> failures{0};
    std::vector<std::thread> threads;
    for (int t = 0; t < kThreads; ++t) {
        threads.emplace_back([&, t] {
            for (int i = 0; i < kPerThread; ++i) {
                dg_saved_account a = minimal_account(("t" + std::to_string(t) + "n" + std::to_string(i)).c_str());
                if (dg_saved_account_put(e.h, &a, nullptr) != DG_OK) ++failures;
                uint32_t n = 0;
                if (dg_saved_account_count(e.h, &n) != DG_OK) ++failures;
            }
        });
    }
    for (auto& t : threads) t.join();
    CHECK(failures == 0);
    uint32_t n = 0;
    REQUIRE(dg_saved_account_count(e.h, &n) == DG_OK);
    CHECK(n == kThreads * kPerThread);
}
