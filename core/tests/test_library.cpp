#include <doctest/doctest.h>

#include <dringg/dringg.h>

#include <cstring>
#include <set>
#include <string>

TEST_CASE("abi and version") {
    CHECK(dg_abi_version() == DG_ABI_VERSION);
    REQUIRE(dg_version_string() != nullptr);
    CHECK(std::strlen(dg_version_string()) > 0);
}

TEST_CASE("status strings are non-empty and distinct for every enum value") {
    const dg_status all[] = {DG_OK,           DG_ERR_INVALID_ARG,    DG_ERR_INVALID_STATE,
                             DG_ERR_NOT_FOUND, DG_ERR_ALREADY_EXISTS, DG_ERR_ABI_MISMATCH,
                             DG_ERR_SIP,      DG_ERR_MEDIA,          DG_ERR_STORAGE,
                             DG_ERR_LIMIT,    DG_ERR_INTERNAL};
    const std::string unknown = dg_status_string(static_cast<dg_status>(12345));
    CHECK(!unknown.empty());
    std::set<std::string> seen;
    for (dg_status s : all) {
        const char* text = dg_status_string(s);
        REQUIRE(text != nullptr);
        CHECK(std::strlen(text) > 0);
        CHECK(std::string(text) != unknown);
        seen.insert(text);
    }
    CHECK(seen.size() == sizeof(all) / sizeof(all[0]));
}

TEST_CASE("last error message is empty initially and set by a failing call") {
    REQUIRE(dg_last_error_message() != nullptr);
    CHECK(std::string(dg_last_error_message()).empty());

    dg_engine* engine = nullptr;
    CHECK(dg_engine_create(nullptr, &engine) == DG_ERR_INVALID_ARG);
    CHECK(!std::string(dg_last_error_message()).empty());

    // The next (successful) dg_* call resets it.
    CHECK(dg_engine_destroy(nullptr) == DG_OK);
    CHECK(std::string(dg_last_error_message()).empty());
}
