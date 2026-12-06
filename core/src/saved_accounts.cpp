#include "saved_accounts.hpp"

#include "error.hpp"
#include "validate.hpp"

#include <chrono>
#include <cstring>
#include <random>

namespace dringg {

namespace {

// Column order read_row() expects. A macro so statements stay single literals.
#define DG_ACCOUNT_SELECT                                                                           \
    "SELECT uuid, display_name, username, domain, auth_username, outbound_proxy, transport, srtp, " \
    "srtp_allow_insecure_signaling, reg_expiry_sec, enabled, sort_order, created_at, updated_at "   \
    "FROM accounts "

// Text of a fixed-size ABI array; false if it is not NUL-terminated inside the array.
template <size_t N>
bool array_text(const char (&field)[N], std::string& out) {
    const void* nul = std::memchr(field, '\0', N);
    if (!nul) return false;
    out.assign(field, static_cast<size_t>(static_cast<const char*>(nul) - field));
    return true;
}

SavedAccount read_row(storage::Statement& s) {
    SavedAccount a;
    a.uuid = s.column_text(0);
    a.display_name = s.column_text(1);
    a.username = s.column_text(2);
    a.domain = s.column_text(3);
    a.auth_username = s.column_text(4);
    a.outbound_proxy = s.column_text(5);
    a.transport = static_cast<int32_t>(s.column_int64(6));
    a.srtp = static_cast<int32_t>(s.column_int64(7));
    a.srtp_allow_insecure_signaling = static_cast<int32_t>(s.column_int64(8));
    a.reg_expiry_sec = static_cast<uint32_t>(s.column_int64(9));
    a.enabled = static_cast<int32_t>(s.column_int64(10));
    a.sort_order = static_cast<int32_t>(s.column_int64(11));
    a.created_at = s.column_int64(12);
    a.updated_at = s.column_int64(13);
    return a;
}

} // namespace

SavedAccounts::SavedAccounts(storage::Database& db, NowMs now) : db_(db), now_(std::move(now)) {}

SavedAccounts::NowMs SavedAccounts::default_now() {
    return [] {
        return std::chrono::duration_cast<std::chrono::milliseconds>(
                   std::chrono::system_clock::now().time_since_epoch())
            .count();
    };
}

std::string SavedAccounts::generate_uuid_v4() {
    std::random_device rd;  // the platform's entropy source
    uint8_t b[16];
    for (size_t i = 0; i < sizeof b; i += 4) {
        const uint32_t r = rd();
        std::memcpy(b + i, &r, 4);
    }
    b[6] = static_cast<uint8_t>((b[6] & 0x0F) | 0x40);  // version 4
    b[8] = static_cast<uint8_t>((b[8] & 0x3F) | 0x80);  // RFC 4122 variant
    static const char hex[] = "0123456789abcdef";
    std::string out;
    for (size_t i = 0; i < sizeof b; ++i) {
        if (i == 4 || i == 6 || i == 8 || i == 10) out += '-';
        out += hex[b[i] >> 4];
        out += hex[b[i] & 0x0F];
    }
    return out;
}

dg_status SavedAccounts::put(const dg_saved_account& in, std::string& out_uuid) {
    SavedAccount a;
    std::string uuid_text;
    const bool terminated = array_text(in.uuid, uuid_text) && array_text(in.display_name, a.display_name) &&
                            array_text(in.username, a.username) && array_text(in.domain, a.domain) &&
                            array_text(in.auth_username, a.auth_username) &&
                            array_text(in.outbound_proxy, a.outbound_proxy);
    if (!terminated) return fail(DG_ERR_INVALID_ARG, "a text field of the saved account is not NUL-terminated");
    a.transport = in.transport;
    a.srtp = in.srtp;
    a.srtp_allow_insecure_signaling = in.srtp_allow_insecure_signaling != 0 ? 1 : 0;
    a.reg_expiry_sec = in.reg_expiry_sec;
    a.enabled = in.enabled != 0 ? 1 : 0;
    a.sort_order = in.sort_order;

    // Same rules as dg_account_add (validate.hpp). Embedded NULs cannot occur: the
    // fields were cut at the first NUL above, so the c_str() views are exact.
    validation::AccountFields f;
    f.username = a.username.c_str();
    f.domain = a.domain.c_str();
    f.auth_username = a.auth_username.c_str();
    f.outbound_proxy = a.outbound_proxy.c_str();
    f.display_name = a.display_name.c_str();
    f.transport = a.transport;
    f.srtp = a.srtp;
    f.srtp_allow_insecure_signaling = a.srtp_allow_insecure_signaling;
    f.reg_expiry_sec = a.reg_expiry_sec;
    if (dg_status s = validation::validate_account_fields(f); s != DG_OK) return s;

    if (uuid_text.empty()) {
        a.uuid = generate_uuid_v4();
    } else if (!validation::normalize_uuid(uuid_text, a.uuid)) {
        return fail(DG_ERR_INVALID_ARG, "uuid must be empty or 8-4-4-4-12 hexadecimal digits");
    }

    storage::Transaction tx(db_);
    struct StmtResetGuard {
        storage::Statement& s;
        ~StmtResetGuard() noexcept {
            try {
                s.reset();
            } catch (...) {
            }
        }
    };
    bool exists = false;
    {
        storage::Statement& s = cached(stmt_exists_, "SELECT 1 FROM accounts WHERE uuid = ?1");
        StmtResetGuard guard{s};
        s.bind_text(1, a.uuid);
        exists = s.step();
    }
    if (!exists) {
        storage::Statement& s = cached(stmt_count_, "SELECT count(*) FROM accounts");
        StmtResetGuard guard{s};
        if (s.step() && s.column_int64(0) >= DG_MAX_SAVED_ACCOUNTS) {
            return fail(DG_ERR_LIMIT, "maximum number of saved accounts reached");
        }
    }
    const int64_t now = now_();
    {
        storage::Statement& s = cached(
            stmt_put_,
            "INSERT INTO accounts (uuid, display_name, username, domain, auth_username, outbound_proxy, transport, "
            "srtp, srtp_allow_insecure_signaling, reg_expiry_sec, enabled, sort_order, created_at, updated_at) "
            "VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?13) "
            "ON CONFLICT(uuid) DO UPDATE SET display_name = excluded.display_name, username = excluded.username, "
            "domain = excluded.domain, auth_username = excluded.auth_username, "
            "outbound_proxy = excluded.outbound_proxy, transport = excluded.transport, srtp = excluded.srtp, "
            "srtp_allow_insecure_signaling = excluded.srtp_allow_insecure_signaling, "
            "reg_expiry_sec = excluded.reg_expiry_sec, enabled = excluded.enabled, sort_order = excluded.sort_order, "
            "updated_at = excluded.updated_at");
        StmtResetGuard guard{s};
        s.bind_text(1, a.uuid)
            .bind_text(2, a.display_name)
            .bind_text(3, a.username)
            .bind_text(4, a.domain)
            .bind_text(5, a.auth_username)
            .bind_text(6, a.outbound_proxy)
            .bind_int64(7, a.transport)
            .bind_int64(8, a.srtp)
            .bind_int64(9, a.srtp_allow_insecure_signaling)
            .bind_int64(10, a.reg_expiry_sec)
            .bind_int64(11, a.enabled)
            .bind_int64(12, a.sort_order)
            .bind_int64(13, now);
        s.run();
    }
    tx.commit();
    out_uuid = a.uuid;
    return DG_OK;
}

storage::Statement& SavedAccounts::cached(std::optional<storage::Statement>& slot, const char* sql) {
    if (!slot) slot.emplace(db_.prepare(sql));
    slot->reset();
    return *slot;
}

uint32_t SavedAccounts::count() {
    storage::Statement& s = cached(stmt_count_, "SELECT count(*) FROM accounts");
    struct Guard {
        storage::Statement& s;
        ~Guard() noexcept {
            try { s.reset(); } catch (...) {}
        }
    } guard{s};
    return s.step() ? static_cast<uint32_t>(s.column_int64(0)) : 0;
}

std::optional<SavedAccount> SavedAccounts::get(uint32_t index) {
    storage::Statement& s = cached(stmt_get_, DG_ACCOUNT_SELECT "ORDER BY sort_order, created_at, rowid LIMIT 1 OFFSET ?1");
    struct Guard {
        storage::Statement& s;
        ~Guard() noexcept {
            try { s.reset(); } catch (...) {}
        }
    } guard{s};
    s.bind_int64(1, index);
    if (!s.step()) return std::nullopt;
    return read_row(s);
}

dg_status SavedAccounts::erase(std::string_view uuid) {
    std::string normalized;
    if (!validation::normalize_uuid(uuid, normalized)) {
        return fail(DG_ERR_INVALID_ARG, "uuid must be 8-4-4-4-12 hexadecimal digits");
    }
    storage::Statement& s = cached(stmt_erase_, "DELETE FROM accounts WHERE uuid = ?1");
    struct Guard {
        storage::Statement& s;
        ~Guard() noexcept {
            try { s.reset(); } catch (...) {}
        }
    } guard{s};
    s.bind_text(1, normalized);
    s.run();
    if (db_.changes() == 0) return fail(DG_ERR_NOT_FOUND, "no saved account with that uuid");
    return DG_OK;
}

} // namespace dringg
