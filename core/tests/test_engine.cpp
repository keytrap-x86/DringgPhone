#include <doctest/doctest.h>

#include "test_support.hpp"

#include "log.hpp"

#include <atomic>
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
    c.enable_tls = 1;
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
