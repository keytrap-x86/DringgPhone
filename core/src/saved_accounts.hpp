// Saved account settings (CORE-021, ADR 0004): the NON-SECRET configuration of
// accounts in SQLite. There is no password column and no way to store one; the
// app keeps the password in the OS keystore and supplies it to dg_account_add.
// This class never touches live engine accounts. Engine-thread confined (the
// Database asserts it); methods throw storage::Error on database failures.
#pragma once

#include "storage/database.hpp"

#include <dringg/dringg.h>

#include <cstdint>
#include <functional>
#include <optional>
#include <string>
#include <string_view>

namespace dringg {

struct SavedAccount {
    std::string uuid;  // lower case
    std::string display_name;
    std::string username;
    std::string domain;
    std::string auth_username;
    std::string outbound_proxy;
    int32_t transport = DG_TRANSPORT_UDP;
    int32_t srtp = DG_SRTP_DISABLED;
    int32_t srtp_allow_insecure_signaling = 0;
    uint32_t reg_expiry_sec = 0;
    int32_t enabled = 1;
    int32_t sort_order = 0;
    int64_t created_at = 0;
    int64_t updated_at = 0;
};

class SavedAccounts {
public:
    using NowMs = std::function<int64_t()>;  // unix milliseconds
    explicit SavedAccounts(storage::Database& db, NowMs now = default_now());

    // Validates `in` with the live-account rules (validate.hpp) and inserts it or
    // updates the row with the same uuid. An empty uuid gets a fresh random v4
    // uuid. On success `out_uuid` is the stored (lower case) uuid. Failures that
    // are the caller's fault return INVALID_ARG / LIMIT with last-error detail;
    // database failures throw storage::Error.
    dg_status put(const dg_saved_account& in, std::string& out_uuid);
    uint32_t count();
    std::optional<SavedAccount> get(uint32_t index);  // (sort_order, created_at, insertion) order
    // NOT_FOUND for an unknown uuid, INVALID_ARG for invalid syntax.
    dg_status erase(std::string_view uuid);

    static NowMs default_now();
    static std::string generate_uuid_v4();

private:
    storage::Statement& cached(std::optional<storage::Statement>& slot, const char* sql);

    storage::Database& db_;
    NowMs now_;
    std::optional<storage::Statement> stmt_exists_;
    std::optional<storage::Statement> stmt_count_;
    std::optional<storage::Statement> stmt_put_;
    std::optional<storage::Statement> stmt_get_;
    std::optional<storage::Statement> stmt_erase_;
};

} // namespace dringg
