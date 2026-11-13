// CORE-021: saved account settings (no secrets) through the C ABI.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "storage/schema.hpp"

#include <sqlite3.h>

#include <chrono>
#include <cstddef>
#include <cstring>
#include <fstream>
#include <functional>
#include <iterator>
#include <regex>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;

std::string read_file(const std::string& path) {
    std::ifstream in(path, std::ios::binary);
    return std::string(std::istreambuf_iterator<char>(in), std::istreambuf_iterator<char>());
}

struct SavedEngine {
    dgtest::TempDir dir;
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    std::string path;

    SavedEngine() : path(dir.path + "/saved.db") { start(); }
    ~SavedEngine() { stop(); }
    void start() {
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.db_path = path.c_str();
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
    }
    void stop() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }
};

dg_saved_account account(const char* user, const char* domain = "pbx.example.com") {
    dg_saved_account a{};
    a.struct_size = sizeof(a);
    std::strcpy(a.username, user);
    std::strcpy(a.domain, domain);
    a.enabled = 1;
    return a;
}

dg_saved_account get(dg_engine* h, uint32_t index) {
    dg_saved_account a{};
    a.struct_size = sizeof(a);
    REQUIRE(dg_saved_account_get(h, index, &a) == DG_OK);
    return a;
}

uint32_t count(dg_engine* h) {
    uint32_t n = 0;
    REQUIRE(dg_saved_account_count(h, &n) == DG_OK);
    return n;
}

bool looks_like_v4(const char* uuid) {
    static const std::regex re("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$");
    return std::regex_match(uuid, re);
}

} // namespace

TEST_CASE("saved accounts: put/get round trip with a generated v4 uuid") {
    SavedEngine e;
    dg_saved_account a = account("alice");
    std::strcpy(a.display_name, "Alice Example");
    std::strcpy(a.auth_username, "alice-auth");
    std::strcpy(a.outbound_proxy, "proxy.example.com:5070");
    a.transport = DG_TRANSPORT_TLS;
    a.srtp = DG_SRTP_MANDATORY;
    a.reg_expiry_sec = 600;
    a.sort_order = 3;
    char uuid[DG_UUID_SIZE] = {};
    const auto before = std::chrono::duration_cast<std::chrono::milliseconds>(
                            std::chrono::system_clock::now().time_since_epoch()).count();
    REQUIRE(dg_saved_account_put(e.h, &a, uuid) == DG_OK);
    CHECK(looks_like_v4(uuid));
    CHECK(count(e.h) == 1);

    const dg_saved_account g = get(e.h, 0);
    CHECK(g.struct_size == sizeof(dg_saved_account));
    CHECK(std::string(g.uuid) == uuid);
    CHECK(std::string(g.display_name) == "Alice Example");
    CHECK(std::string(g.username) == "alice");
    CHECK(std::string(g.domain) == "pbx.example.com");
    CHECK(std::string(g.auth_username) == "alice-auth");
    CHECK(std::string(g.outbound_proxy) == "proxy.example.com:5070");
    CHECK(g.transport == DG_TRANSPORT_TLS);
    CHECK(g.srtp == DG_SRTP_MANDATORY);
    CHECK(g.reg_expiry_sec == 600);
    CHECK(g.enabled == 1);
    CHECK(g.sort_order == 3);
    CHECK(g.created_at >= before);
    CHECK(g.updated_at == g.created_at);

    dg_saved_account out{};
    out.struct_size = sizeof(out);
    CHECK(dg_saved_account_get(e.h, 1, &out) == DG_ERR_NOT_FOUND);
}

TEST_CASE("saved accounts: data survives an engine restart") {
    SavedEngine e;
    char uuid[DG_UUID_SIZE] = {};
    dg_saved_account a = account("bob");
    std::strcpy(a.display_name, "Bob \xC3\xBCml\xC3\xA4ut \xF0\x9F\x99\x82");
    REQUIRE(dg_saved_account_put(e.h, &a, uuid) == DG_OK);
    e.stop();
    e.start();
    REQUIRE(count(e.h) == 1);
    const dg_saved_account g = get(e.h, 0);
    CHECK(std::string(g.uuid) == uuid);
    CHECK(std::string(g.display_name) == "Bob \xC3\xBCml\xC3\xA4ut \xF0\x9F\x99\x82");
}

TEST_CASE("saved accounts: put with an existing uuid updates and keeps created_at") {
    SavedEngine e;
    dg_saved_account a = account("carol");
    char uuid[DG_UUID_SIZE] = {};
    REQUIRE(dg_saved_account_put(e.h, &a, uuid) == DG_OK);
    const dg_saved_account first = get(e.h, 0);

    std::this_thread::sleep_for(10ms);
    dg_saved_account b = account("carol2", "other.example.org");
    std::strcpy(b.uuid, uuid);
    b.enabled = 0;
    b.srtp = DG_SRTP_OPTIONAL;
    b.transport = DG_TRANSPORT_TCP;
    b.srtp_allow_insecure_signaling = 1;
    char again[DG_UUID_SIZE] = {};
    REQUIRE(dg_saved_account_put(e.h, &b, again) == DG_OK);
    CHECK(std::string(again) == uuid);
    CHECK(count(e.h) == 1);
    const dg_saved_account g = get(e.h, 0);
    CHECK(std::string(g.username) == "carol2");
    CHECK(std::string(g.domain) == "other.example.org");
    CHECK(g.enabled == 0);
    CHECK(g.srtp == DG_SRTP_OPTIONAL);
    CHECK(g.srtp_allow_insecure_signaling == 1);
    CHECK(g.created_at == first.created_at);
    CHECK(g.updated_at > first.updated_at);
}

TEST_CASE("saved accounts: an app-supplied uuid is normalised to lower case") {
    SavedEngine e;
    dg_saved_account a = account("dave");
    std::strcpy(a.uuid, "ABCDEF01-2345-4678-9ABC-DEF012345678");
    char uuid[DG_UUID_SIZE] = {};
    REQUIRE(dg_saved_account_put(e.h, &a, uuid) == DG_OK);
    CHECK(std::string(uuid) == "abcdef01-2345-4678-9abc-def012345678");
    CHECK(std::string(get(e.h, 0).uuid) == "abcdef01-2345-4678-9abc-def012345678");
    CHECK(dg_saved_account_delete(e.h, "ABCDEF01-2345-4678-9ABC-DEF012345678") == DG_OK);
    CHECK(count(e.h) == 0);
}

TEST_CASE("saved accounts: list order is sort_order, then creation time") {
    SavedEngine e;
    struct Spec {
        const char* user;
        int sort;
    };
    for (const Spec& s : {Spec{"third", 5}, Spec{"first-a", 1}, Spec{"second", 2}, Spec{"first-b", 1}}) {
        dg_saved_account a = account(s.user);
        a.sort_order = s.sort;
        REQUIRE(dg_saved_account_put(e.h, &a, nullptr) == DG_OK);
        std::this_thread::sleep_for(5ms);  // created_at has millisecond resolution
    }
    REQUIRE(count(e.h) == 4);
    CHECK(std::string(get(e.h, 0).username) == "first-a");
    CHECK(std::string(get(e.h, 1).username) == "first-b");
    CHECK(std::string(get(e.h, 2).username) == "second");
    CHECK(std::string(get(e.h, 3).username) == "third");

    // Re-sorting an account moves it without changing its creation time.
    dg_saved_account g = get(e.h, 3);
    g.sort_order = 0;
    REQUIRE(dg_saved_account_put(e.h, &g, nullptr) == DG_OK);
    CHECK(std::string(get(e.h, 0).username) == "third");
}

TEST_CASE("saved accounts: delete") {
    SavedEngine e;
    char a[DG_UUID_SIZE] = {};
    char b[DG_UUID_SIZE] = {};
    dg_saved_account x = account("x");
    dg_saved_account y = account("y");
    y.sort_order = 1;
    REQUIRE(dg_saved_account_put(e.h, &x, a) == DG_OK);
    REQUIRE(dg_saved_account_put(e.h, &y, b) == DG_OK);
    CHECK(dg_saved_account_delete(e.h, a) == DG_OK);
    CHECK(count(e.h) == 1);
    CHECK(std::string(get(e.h, 0).username) == "y");
    CHECK(dg_saved_account_delete(e.h, a) == DG_ERR_NOT_FOUND);
    CHECK(dg_saved_account_delete(e.h, "not-a-uuid") == DG_ERR_INVALID_ARG);
    CHECK(dg_saved_account_delete(e.h, "") == DG_ERR_INVALID_ARG);
    CHECK(dg_saved_account_delete(e.h, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(count(e.h) == 1);
}

TEST_CASE("saved accounts: NULL arguments and the 64 account limit") {
    SavedEngine e;
    uint32_t n = 0;
    dg_saved_account out{};
    out.struct_size = sizeof(out);
    CHECK(dg_saved_account_put(e.h, nullptr, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_saved_account_count(e.h, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_saved_account_get(e.h, 0, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_saved_account_put(nullptr, &out, nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_saved_account_count(nullptr, &n) == DG_ERR_INVALID_ARG);

    char first[DG_UUID_SIZE] = {};
    for (int i = 0; i < DG_MAX_SAVED_ACCOUNTS; ++i) {
        dg_saved_account a = account(("u" + std::to_string(i)).c_str());
        REQUIRE(dg_saved_account_put(e.h, &a, i == 0 ? first : nullptr) == DG_OK);
    }
    dg_saved_account extra = account("one-too-many");
    CHECK(dg_saved_account_put(e.h, &extra, nullptr) == DG_ERR_LIMIT);
    CHECK(count(e.h) == DG_MAX_SAVED_ACCOUNTS);
    dg_saved_account update = account("renamed");
    std::strcpy(update.uuid, first);
    CHECK(dg_saved_account_put(e.h, &update, nullptr) == DG_OK);  // updating is not adding
}

TEST_CASE("saved accounts: copy-out honours a smaller caller struct (struct_size)") {
    SavedEngine e;
    dg_saved_account a = account("erin");
    std::strcpy(a.display_name, "Erin");
    a.sort_order = 7;
    a.reg_expiry_sec = 123;
    REQUIRE(dg_saved_account_put(e.h, &a, nullptr) == DG_OK);

    // A caller built against a struct that ends before the 64-bit fields.
    const uint32_t small = static_cast<uint32_t>(offsetof(dg_saved_account, created_at));
    unsigned char buffer[sizeof(dg_saved_account)];
    std::memset(buffer, 0xAA, sizeof(buffer));
    std::memcpy(buffer, &small, sizeof(small));
    REQUIRE(dg_saved_account_get(e.h, 0, reinterpret_cast<dg_saved_account*>(buffer)) == DG_OK);
    dg_saved_account view;
    std::memcpy(&view, buffer, sizeof(view));
    CHECK(view.struct_size == small);  // the caller's size is preserved
    CHECK(view.sort_order == 7);
    CHECK(view.reg_expiry_sec == 123);
    for (size_t i = small; i < sizeof(buffer); ++i) {
        REQUIRE(buffer[i] == 0xAA);  // nothing written past struct_size
    }

    // Too small to hold struct_size itself.
    dg_saved_account tiny{};
    tiny.struct_size = 2;
    CHECK(dg_saved_account_get(e.h, 0, &tiny) == DG_ERR_INVALID_ARG);

    // A caller with a larger (newer) struct: only what the core knows is written.
    struct Bigger {
        dg_saved_account base;
        unsigned char tail[16];
    } big;
    std::memset(&big, 0xCC, sizeof(big));
    big.base.struct_size = sizeof(big);
    REQUIRE(dg_saved_account_get(e.h, 0, &big.base) == DG_OK);
    CHECK(big.base.struct_size == sizeof(big));
    CHECK(std::string(big.base.username) == "erin");
    for (unsigned char b : big.tail) REQUIRE(b == 0xCC);

    // put() with a struct that is too small to carry the required fields.
    dg_saved_account partial = account("frank");
    partial.struct_size = 8;
    CHECK(dg_saved_account_put(e.h, &partial, nullptr) == DG_ERR_INVALID_ARG);
}

TEST_CASE("saved accounts: hostile text is stored and returned verbatim (bound parameters)") {
    SavedEngine e;
    dg_saved_account a = account("o'brien");
    std::strcpy(a.display_name, "Robert'); DROP TABLE accounts;-- \"q\" \\ 100% %s %n \xF0\x9F\x99\x82");
    std::strcpy(a.auth_username, "x';DROP/**/TABLE/**/accounts;--");
    std::strcpy(a.outbound_proxy, "proxy.example.com");
    char uuid[DG_UUID_SIZE] = {};
    REQUIRE(dg_saved_account_put(e.h, &a, uuid) == DG_OK);
    const dg_saved_account g = get(e.h, 0);
    CHECK(std::string(g.username) == "o'brien");
    CHECK(std::string(g.display_name) == "Robert'); DROP TABLE accounts;-- \"q\" \\ 100% %s %n \xF0\x9F\x99\x82");
    CHECK(std::string(g.auth_username) == "x';DROP/**/TABLE/**/accounts;--");
    // The table is intact and still writable.
    dg_saved_account b = account("after");
    REQUIRE(dg_saved_account_put(e.h, &b, nullptr) == DG_OK);
    CHECK(count(e.h) == 2);
}

namespace {

struct Case {
    const char* name;
    std::function<void(dg_saved_account&)> mutate;
};

} // namespace

TEST_CASE("saved accounts: validation uses the same rules as dg_account_add") {
    SavedEngine e;
    const std::vector<Case> invalid = {
        {"empty username", [](dg_saved_account& a) { a.username[0] = '\0'; }},
        {"username with @", [](dg_saved_account& a) { std::strcpy(a.username, "a@b"); }},
        {"username with space", [](dg_saved_account& a) { std::strcpy(a.username, "a b"); }},
        {"username with ;", [](dg_saved_account& a) { std::strcpy(a.username, "a;b"); }},
        {"username non-ASCII", [](dg_saved_account& a) { std::strcpy(a.username, "j\xC3\xBCrgen"); }},
        {"username with angle bracket", [](dg_saved_account& a) { std::strcpy(a.username, "a<b"); }},
        {"username with CR LF", [](dg_saved_account& a) { std::strcpy(a.username, "a\r\nVia: x"); }},
        {"empty domain", [](dg_saved_account& a) { a.domain[0] = '\0'; }},
        {"domain 0.0.0.0", [](dg_saved_account& a) { std::strcpy(a.domain, "0.0.0.0"); }},
        {"domain [::]", [](dg_saved_account& a) { std::strcpy(a.domain, "[::]"); }},
        {"domain port 0", [](dg_saved_account& a) { std::strcpy(a.domain, "host:0"); }},
        {"domain port 99999", [](dg_saved_account& a) { std::strcpy(a.domain, "host:99999"); }},
        {"domain with slash", [](dg_saved_account& a) { std::strcpy(a.domain, "host/x"); }},
        {"domain with space", [](dg_saved_account& a) { std::strcpy(a.domain, "ho st"); }},
        {"domain SQL", [](dg_saved_account& a) { std::strcpy(a.domain, "x';DROP/**/TABLE/**/accounts;--"); }},
        {"proxy with angle", [](dg_saved_account& a) { std::strcpy(a.outbound_proxy, "<p>"); }},
        {"proxy 0.0.0.0", [](dg_saved_account& a) { std::strcpy(a.outbound_proxy, "0.0.0.0:5060"); }},
        {"auth with space", [](dg_saved_account& a) { std::strcpy(a.auth_username, "a b"); }},
        {"auth with backslash", [](dg_saved_account& a) { std::strcpy(a.auth_username, "a\\b"); }},
        {"display with newline", [](dg_saved_account& a) { std::strcpy(a.display_name, "a\nb"); }},
        {"display with DEL", [](dg_saved_account& a) { std::strcpy(a.display_name, "a\x7f"); }},
        {"transport 3", [](dg_saved_account& a) { a.transport = 3; }},
        {"transport -1", [](dg_saved_account& a) { a.transport = -1; }},
        {"srtp 5", [](dg_saved_account& a) { a.srtp = 5; }},
        {"srtp over UDP without opt-in", [](dg_saved_account& a) { a.srtp = DG_SRTP_OPTIONAL; }},
        {"srtp over TCP without opt-in", [](dg_saved_account& a) {
             a.transport = DG_TRANSPORT_TCP;
             a.srtp = DG_SRTP_MANDATORY;
         }},
        {"expiry 86401", [](dg_saved_account& a) { a.reg_expiry_sec = 86401; }},
        {"uuid not a uuid", [](dg_saved_account& a) { std::strcpy(a.uuid, "not-a-uuid"); }},
        {"uuid with non-hex", [](dg_saved_account& a) { std::strcpy(a.uuid, "zzzzzzzz-2345-4678-9abc-def012345678"); }},
        {"uuid too long", [](dg_saved_account& a) { std::strcpy(a.uuid, "abcdef01-2345-4678-9abc-def0123456789"); }},
        {"domain without terminating NUL", [](dg_saved_account& a) { std::memset(a.domain, 'a', sizeof(a.domain)); }},
        {"username without terminating NUL", [](dg_saved_account& a) { std::memset(a.username, 'a', sizeof(a.username)); }},
    };
    for (const Case& c : invalid) {
        CAPTURE(c.name);
        dg_saved_account a = account("valid");
        c.mutate(a);
        CHECK(dg_saved_account_put(e.h, &a, nullptr) == DG_ERR_INVALID_ARG);
        CHECK(count(e.h) == 0);
    }

    const std::vector<Case> valid = {
        {"plain", [](dg_saved_account&) {}},
        {"IPv6 domain with port", [](dg_saved_account& a) { std::strcpy(a.domain, "[2001:db8::1]:5061"); }},
        {"max length username", [](dg_saved_account& a) { std::memset(a.username, 'u', 127); a.username[127] = '\0'; }},
        {"max length domain", [](dg_saved_account& a) {
             std::string d(40, 'a');
             for (int i = 0; i < 5; ++i) d += "." + std::string(40, 'b');
             std::strcpy(a.domain, d.c_str());  // 245 characters
         }},
        {"srtp over TLS", [](dg_saved_account& a) {
             a.transport = DG_TRANSPORT_TLS;
             a.srtp = DG_SRTP_MANDATORY;
         }},
        {"srtp over TCP with opt-in", [](dg_saved_account& a) {
             a.transport = DG_TRANSPORT_TCP;
             a.srtp = DG_SRTP_OPTIONAL;
             a.srtp_allow_insecure_signaling = 1;
         }},
        {"expiry 86400", [](dg_saved_account& a) { a.reg_expiry_sec = 86400; }},
        {"display with unicode", [](dg_saved_account& a) { std::strcpy(a.display_name, "J\xC3\xBCrgen \xE2\x82\xAC"); }},
    };
    for (const Case& c : valid) {
        CAPTURE(c.name);
        dg_saved_account a = account("valid");
        c.mutate(a);
        CHECK(dg_saved_account_put(e.h, &a, nullptr) == DG_OK);
    }
    CHECK(count(e.h) == valid.size());
    CHECK(std::string(dg_status_string(DG_ERR_INVALID_ARG)).size() > 0);

    // The live-account validator reaches the same verdict for the shared fields.
    for (const Case& c : invalid) {
        if (std::strncmp(c.name, "uuid", 4) == 0 || std::strstr(c.name, "NUL")) continue;  // not live fields
        CAPTURE(c.name);
        dg_saved_account s = account("valid");
        c.mutate(s);
        dg_account_config live{};
        live.struct_size = sizeof(live);
        live.username = s.username;
        live.domain = s.domain;
        live.auth_username = s.auth_username;
        live.outbound_proxy = s.outbound_proxy;
        live.display_name = s.display_name;
        std::memcpy(&live.transport, &s.transport, sizeof(s.transport));  // out-of-range enum values: bytes only
        std::memcpy(&live.srtp, &s.srtp, sizeof(s.srtp));
        live.srtp_allow_insecure_signaling = s.srtp_allow_insecure_signaling;
        live.reg_expiry_sec = s.reg_expiry_sec;
        dg_account_id id = 0;
        CHECK(dg_account_add(e.h, &live, &id) == DG_ERR_INVALID_ARG);
    }
}

TEST_CASE("saved accounts: dg_account_config.uuid is validated") {
    SavedEngine e;
    dg_account_config live = dgtest::account_config("tester", "127.0.0.1:1");
    dg_account_id id = 0;
    live.uuid = "nonsense";
    CHECK(dg_account_add(e.h, &live, &id) == DG_ERR_INVALID_ARG);
    live.uuid = "ABCDEF01-2345-4678-9ABC-DEF012345678";
    CHECK(dg_account_add(e.h, &live, &id) == DG_OK);
    live.uuid = "";
    CHECK(dg_account_add(e.h, &live, &id) == DG_OK);
}

TEST_CASE("saved accounts: the schema has no column that could hold a secret") {
    // Every column of every table and every index of the schema this build creates.
    const std::regex secret("pass|secret|token|cred", std::regex::icase);
    auto db = dringg::storage::open_and_migrate(":memory:");
    size_t columns = 0;
    {
        auto tables = db->prepare("SELECT name FROM sqlite_master WHERE type IN ('table', 'index', 'view', 'trigger')");
        while (tables.step()) {
            const std::string name = tables.column_text(0);
            CAPTURE(name);
            CHECK_FALSE(std::regex_search(name, secret));
        }
    }
    {
        auto cols = db->prepare(
            "SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table'");
        while (cols.step()) {
            const std::string table = cols.column_text(0);
            const std::string column = cols.column_text(1);
            ++columns;
            CAPTURE(table);
            CAPTURE(column);
            CHECK_FALSE(std::regex_search(column, secret));
        }
    }
    CHECK(columns >= 25);  // the query really saw the schema
}

TEST_CASE("saved accounts: a live account's password never reaches the database file") {
    const std::string password = "Zq9-NeverOnDisk-7f3a1c5e";
    SavedEngine e;
    {
        dg_saved_account a = account("1001", "127.0.0.1:1");
        a.transport = DG_TRANSPORT_TCP;
        char uuid[DG_UUID_SIZE] = {};
        REQUIRE(dg_saved_account_put(e.h, &a, uuid) == DG_OK);

        // The app's launch sequence: saved settings + keystore password -> live account.
        dg_account_config live = dgtest::account_config("1001", "127.0.0.1:1");
        live.transport = DG_TRANSPORT_TCP;
        live.password = password.c_str();
        live.uuid = uuid;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(e.h, &live, &id) == DG_OK);

        // Exercise history too: a failing call records a row for this account.
        dg_call_id call = 0;
        REQUIRE(dg_call_make(e.h, id, "100", &call) == DG_OK);
        REQUIRE(e.log.wait_call_state(call, DG_CALL_ENDED));
        uint32_t rows = 0;
        REQUIRE(dg_history_count(e.h, &rows) == DG_OK);
        CHECK(rows == 1);

        // While the engine runs the data may still be in the -wal file: look there too.
        CHECK(read_file(e.path).find(password) == std::string::npos);
        CHECK(read_file(e.path + "-wal").find(password) == std::string::npos);
        CHECK(read_file(e.path + "-shm").find(password) == std::string::npos);
    }
    e.stop();
    CHECK(read_file(e.path).find(password) == std::string::npos);
    CHECK(read_file(e.path + "-wal").find(password) == std::string::npos);
    // Sanity: the grep does see data that is in the file.
    CHECK(read_file(e.path).find("127.0.0.1:1") != std::string::npos);
}
