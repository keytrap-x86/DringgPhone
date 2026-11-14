#include <doctest/doctest.h>

#include "test_support.hpp"

#include "log.hpp"

#include <atomic>
#include <stdexcept>
#include <cstddef>
#include <cstring>
#include <string>
#include <vector>

TEST_CASE("engine create and destroy") {
    dg_engine_config c = dgtest::base_config();
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    CHECK(engine != nullptr);
    CHECK(std::string(dg_last_error_message()).empty());
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("second engine is rejected while one is alive") {
    dg_engine_config c = dgtest::base_config();
    dg_engine* first = nullptr;
    REQUIRE(dg_engine_create(&c, &first) == DG_OK);

    dg_engine* second = reinterpret_cast<dg_engine*>(0x1);
    CHECK(dg_engine_create(&c, &second) == DG_ERR_ALREADY_EXISTS);
    CHECK(second == nullptr);
    CHECK(!std::string(dg_last_error_message()).empty());

    CHECK(dg_engine_destroy(first) == DG_OK);
    // The slot is free again.
    REQUIRE(dg_engine_create(&c, &second) == DG_OK);
    CHECK(dg_engine_destroy(second) == DG_OK);
}

TEST_CASE("20 create/destroy cycles") {
    dg_engine_config c = dgtest::base_config();
    for (int i = 0; i < 20; ++i) {
        dg_engine* engine = nullptr;
        REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
        REQUIRE(dg_engine_destroy(engine) == DG_OK);
    }
}

TEST_CASE("abi version mismatch") {
    dg_engine_config c = dgtest::base_config();
    c.abi_version = DG_ABI_VERSION + 1;
    dg_engine* engine = reinterpret_cast<dg_engine*>(0x1);
    CHECK(dg_engine_create(&c, &engine) == DG_ERR_ABI_MISMATCH);
    CHECK(engine == nullptr);
    CHECK(!std::string(dg_last_error_message()).empty());
}

TEST_CASE("invalid arguments") {
    dg_engine_config c = dgtest::base_config();
    dg_engine* engine = nullptr;
    CHECK(dg_engine_create(nullptr, &engine) == DG_ERR_INVALID_ARG);
    CHECK(dg_engine_create(&c, nullptr) == DG_ERR_INVALID_ARG);

    dg_engine_config no_cb = c;
    no_cb.on_event = nullptr;
    CHECK(dg_engine_create(&no_cb, &engine) == DG_ERR_INVALID_ARG);
    CHECK(engine == nullptr);

    dg_engine_config bad_level = c;
    bad_level.log_level = static_cast<dg_log_level>(9);
    CHECK(dg_engine_create(&bad_level, &engine) == DG_ERR_INVALID_ARG);

    dg_engine_config tiny = c;
    tiny.struct_size = 4;  // abi_version not present => treated as 0
    CHECK(dg_engine_create(&tiny, &engine) == DG_ERR_ABI_MISMATCH);

    CHECK(dg_engine_destroy(nullptr) == DG_OK);
    CHECK(dg_engine_handle_network_change(nullptr) == DG_ERR_INVALID_ARG);

    // A handle that is not the live engine is rejected without being touched.
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    dg_engine* bogus = reinterpret_cast<dg_engine*>(reinterpret_cast<std::byte*>(engine) + 8);
    CHECK(dg_engine_destroy(bogus) == DG_ERR_INVALID_ARG);
    CHECK(dg_engine_destroy(engine) == DG_OK);
    CHECK(dg_engine_destroy(engine) == DG_ERR_INVALID_ARG);  // already destroyed
}

TEST_CASE("older (smaller) struct_size is tolerated and fields beyond it are never read") {
    // Garbage beyond struct_size: reading it would crash (on_log) or enable TLS.
    dg_engine_config c;
    std::memset(&c, 0xA5, sizeof(c));
    c.struct_size = static_cast<uint32_t>(offsetof(dg_engine_config, event_user_data));
    c.abi_version = DG_ABI_VERSION;
    c.user_agent = nullptr;
    c.on_event = &dgtest::ignore_event;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("newer (larger) struct_size is tolerated") {
    struct Newer {
        dg_engine_config base;
        uint64_t future_field;
    } n{};
    n.base = dgtest::base_config();
    n.base.struct_size = sizeof(Newer);
    n.future_field = 42;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&n.base, &engine) == DG_OK);
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("tls transport, user agent and network change") {
    dg_engine_config c = dgtest::base_config();
    dgtest::enable_tls(c);
    c.user_agent = "DringgPhone-test/1";
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    CHECK(dg_engine_handle_network_change(engine) == DG_OK);
    CHECK(dg_engine_handle_network_change(engine) == DG_OK);
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("missing tls_ca_file is reported, not fatal") {
    dg_engine_config c = dgtest::base_config();
    c.enable_tls = 1;
    c.tls_ca_file = "/nonexistent/dringg/ca.pem";
    dg_engine* engine = nullptr;
    dg_status s = dg_engine_create(&c, &engine);
    // CORE-013: the file is read at creation; an unreadable one is INVALID_ARG.
    CHECK(s == DG_ERR_INVALID_ARG);
    if (s == DG_OK) {
        CHECK(dg_engine_destroy(engine) == DG_OK);
    } else {
        CHECK(engine == nullptr);
        CHECK(!std::string(dg_last_error_message()).empty());
        // The failed create must leave the slot free.
        dg_engine_config ok = dgtest::base_config();
        REQUIRE(dg_engine_create(&ok, &engine) == DG_OK);
        CHECK(dg_engine_destroy(engine) == DG_OK);
    }
}

namespace {
struct DestroyFromLog {
    std::atomic<dg_engine*> engine{nullptr};
    std::atomic<int> attempts{0};
    std::atomic<int> refused{0};

    static void DG_CALL callback(dg_log_level, const char* message, void* user_data) {
        auto* self = static_cast<DestroyFromLog*>(user_data);
        if (std::strstr(message, "trigger-destroy") == nullptr) return;
        if (dg_engine* e = self->engine.load()) {
            self->attempts++;
            if (dg_engine_destroy(e) == DG_ERR_INVALID_STATE) self->refused++;
        }
    }
};
} // namespace

TEST_CASE("destroy from the log callback is refused") {
    DestroyFromLog state;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &DestroyFromLog::callback;
    c.log_user_data = &state;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    state.engine = engine;
    dringg::log::info("trigger-destroy");
    CHECK(state.attempts == 1);
    CHECK(state.refused == 1);
    state.engine = nullptr;
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("struct_size is honoured only at whole-field granularity (R16)") {
    const uint32_t sizes[] = {0, 3, 4, 7, 12, 20, 28,
                              static_cast<uint32_t>(sizeof(dg_engine_config) - 1),
                              static_cast<uint32_t>(sizeof(dg_engine_config)),
                              static_cast<uint32_t>(sizeof(dg_engine_config) + 64),
                              0xFFFFFFFFu};
    for (uint32_t size : sizes) {
        CAPTURE(size);
        // Trailing garbage: a torn pointer (user_agent, on_event...) would crash.
        dg_engine_config c;
        std::memset(&c, 0xA5, sizeof(c));
        c.struct_size = size;
        c.abi_version = DG_ABI_VERSION;
        c.user_agent = nullptr;
        c.on_event = &dgtest::ignore_event;
        c.on_log = nullptr;
        c.log_level = DG_LOG_INFO;
        c.tls_ca_file = nullptr;
        c.stun_server = nullptr;
        c.enable_tls = 0;
        c.tls_insecure_skip_verify = 0;
        c.null_audio = 1;
        c.udp_port = c.tcp_port = c.tls_port = 0;
        c.event_user_data = nullptr;
        c.log_user_data = nullptr;
        // Whole pointer fields the core reads when covered: garbage there is the caller's bug, not a torn
        // read. (Until PUSH-002 the garbage tls_trust_mode was refused before these were reached; with TLS
        // off the trust mode is now ignored, as dringg.h documents.)
        c.dns_servers = nullptr;
        c.db_path = nullptr;
        dg_engine* engine = reinterpret_cast<dg_engine*>(0x1);
        dg_status s = dg_engine_create(&c, &engine);
        if (size < 12) {
            // abi_version / on_event are not part of the honoured prefix.
            CHECK((s == DG_ERR_ABI_MISMATCH || s == DG_ERR_INVALID_ARG));
        }
        if (s == DG_OK) {
            CHECK(engine != nullptr);
            CHECK(dg_engine_destroy(engine) == DG_OK);
        } else {
            CHECK(engine == nullptr);
        }
    }
    dg_engine_config ok = dgtest::base_config();
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&ok, &engine) == DG_OK);
    REQUIRE(dg_engine_destroy(engine) == DG_OK);
}

// REVIEW-002 re-check of R16: struct_size ending in the MIDDLE of a pointer
// field whose full value would be rejected. A byte-exact copy (the pre-R16
// reader) keeps the low half of the pointer -- on 64-bit a torn address below
// 4 GiB, which crashes when validated -- and a reader that honoured the
// partly covered field would return DG_ERR_INVALID_ARG ("" is not a valid
// tls_ca_file / "not-a-uuid" not a valid uuid). Only a whole-field reader
// ignores the field and succeeds.
TEST_CASE("struct_size cutting inside a pointer field: dg_engine_config.tls_ca_file is ignored, not torn (R16)") {
    dg_engine_config c = dgtest::base_config();
    c.tls_ca_file = "";  // rejected (INVALID_ARG) whenever it is read
    c.struct_size = static_cast<uint32_t>(offsetof(dg_engine_config, tls_ca_file) + sizeof(uint32_t));
    dg_engine* engine = nullptr;
    const dg_status s = dg_engine_create(&c, &engine);
    CHECK_MESSAGE(s == DG_OK, dg_last_error_message());
    if (engine) CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("struct_size cutting inside a pointer field: dg_account_config.uuid is ignored, not torn (R16)") {
    dg_engine* engine = nullptr;
    dg_engine_config c = dgtest::base_config();
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    dg_account_config a = dgtest::account_config("alice", "example.invalid");
    a.uuid = "not-a-uuid";  // rejected (INVALID_ARG) whenever it is read
    a.struct_size = static_cast<uint32_t>(offsetof(dg_account_config, uuid) + sizeof(uint32_t));
    dg_account_id id = 0;
    const dg_status s = dg_account_add(engine, &a, &id);
    CHECK_MESSAGE(s == DG_OK, dg_last_error_message());
    CHECK(id > 0);
    a.struct_size = sizeof(a);  // the whole field: honoured and rejected
    CHECK(dg_account_add(engine, &a, &id) == DG_ERR_INVALID_ARG);
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

TEST_CASE("engine config strings are validated (R17)") {
    dg_engine* engine = reinterpret_cast<dg_engine*>(0x1);
    auto create_with = [&](auto mutate) {
        dg_engine_config c = dgtest::base_config();
        mutate(c);
        engine = reinterpret_cast<dg_engine*>(0x1);
        dg_status s = dg_engine_create(&c, &engine);
        if (s == DG_OK) {
            CHECK(dg_engine_destroy(engine) == DG_OK);
        } else {
            CHECK(engine == nullptr);
            CHECK(!std::string(dg_last_error_message()).empty());
        }
        return s;
    };
    CHECK(create_with([](dg_engine_config& c) { c.user_agent = "evil\r\nX-Injected: 1"; }) == DG_ERR_INVALID_ARG);
    CHECK(create_with([](dg_engine_config& c) { c.user_agent = "a\nb"; }) == DG_ERR_INVALID_ARG);
    const std::string long_ua(129, 'x');
    CHECK(create_with([&](dg_engine_config& c) { c.user_agent = long_ua.c_str(); }) == DG_ERR_INVALID_ARG);
    const std::string max_ua(128, 'x');
    CHECK(create_with([&](dg_engine_config& c) { c.user_agent = max_ua.c_str(); }) == DG_OK);

    for (const char* bad : {"", "stun.example.com:", "stun.example.com:0", "stun.example.com:70000", "a b",
                            "host\r\nx", "-host", "host:12ab", ":3478", "[::1", "stun.example.com:3478:1"}) {
        CAPTURE(bad);
        CHECK(create_with([&](dg_engine_config& c) { c.stun_server = bad; }) == DG_ERR_INVALID_ARG);
    }
    // tls_ca_file is only read with TLS on (PUSH-002 addendum: ignored entirely with enable_tls = 0).
    CHECK(create_with([](dg_engine_config& c) { c.enable_tls = 1; c.tls_ca_file = "/tmp/ca\n.pem"; }) == DG_ERR_INVALID_ARG);
    CHECK(create_with([](dg_engine_config& c) { c.tls_ca_file = "/tmp/ca\n.pem"; }) == DG_OK);

    // Failed validation must not consume the engine slot.
    dg_engine_config ok = dgtest::base_config();
    ok.stun_server = "stun.example.com:3478";
    ok.user_agent = "DringgPhone-test/2";
    REQUIRE(dg_engine_create(&ok, &engine) == DG_OK);
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

namespace {
struct ApiFromLog {
    std::atomic<dg_engine*> engine{nullptr};
    std::atomic<int> attempts{0};
    std::atomic<int> refused{0};
    std::atomic<int> static_ok{0};
    std::atomic<int> detail_ok{0};

    static void DG_CALL callback(dg_log_level, const char* message, void* user_data) {
        auto* self = static_cast<ApiFromLog*>(user_data);
        if (std::strstr(message, "trigger-api") == nullptr) return;
        dg_engine* e = self->engine.load();
        self->attempts++;
        if (dg_engine_handle_network_change(e) == DG_ERR_INVALID_STATE) {
            self->refused++;
            if (std::string(dg_last_error_message()).find("log callback") != std::string::npos) self->detail_ok++;
        }
        // Per-thread check comes before argument validation.
        if (dg_engine_handle_network_change(nullptr) == DG_ERR_INVALID_STATE) self->refused++;
        if (dg_abi_version() == DG_ABI_VERSION && dg_version_string() != nullptr &&
            std::string(dg_status_string(DG_OK)) == "ok" && dg_last_error_message() != nullptr) {
            self->static_ok++;
        }
    }
};
} // namespace

TEST_CASE("dg_* calls from the log callback are refused, static functions work (R10)") {
    ApiFromLog state;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &ApiFromLog::callback;
    c.log_user_data = &state;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    state.engine = engine;
    dringg::log::info("trigger-api");
    CHECK(state.attempts == 1);
    CHECK(state.refused == 2);
    CHECK(state.detail_ok == 1);
    CHECK(state.static_ok == 1);
    // Outside the callback the same call works (the restriction is per thread).
    CHECK(dg_engine_handle_network_change(engine) == DG_OK);
    state.engine = nullptr;
    CHECK(dg_engine_destroy(engine) == DG_OK);
}

namespace {
struct ThrowingSink {
    std::atomic<int> calls{0};
    static void DG_CALL callback(dg_log_level, const char*, void* user_data) {
        static_cast<ThrowingSink*>(user_data)->calls++;
        throw std::runtime_error("sink failure");
    }
};
} // namespace

TEST_CASE("an on_log callback that throws is contained (R20)") {
    ThrowingSink sink;
    dg_engine_config c = dgtest::base_config();
    c.on_log = &ThrowingSink::callback;
    c.log_user_data = &sink;
    c.log_level = DG_LOG_TRACE;
    dg_engine* engine = nullptr;
    REQUIRE(dg_engine_create(&c, &engine) == DG_OK);
    CHECK(dg_engine_handle_network_change(engine) == DG_OK);
    dringg::log::error("provoke");
    CHECK(dg_engine_handle_network_change(nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dg_engine_destroy(engine) == DG_OK);
    CHECK(sink.calls > 0);
}
