// Persistence C ABI (ADR 0004): dg_saved_account_* and dg_history_*. The models
// live in saved_accounts.cpp and call_history.cpp; everything here runs on the
// engine thread (the only thread that touches SQLite).
#include "api.hpp"
#include "call_history.hpp"
#include "saved_accounts.hpp"
#include "storage/persistence.hpp"
#include "validate.hpp"

#include <cstring>
#include <string>

using namespace dringg;

namespace {

// engine_call + "persistence is enabled" + storage::Error -> DG_ERR_STORAGE.
template <class Fn>
dg_status persistence_call(dg_engine* engine, Fn&& fn) noexcept {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        Persistence* p = eng.persistence();
        if (!p) return fail(DG_ERR_INVALID_STATE, "persistence is disabled: dg_engine_config.db_path was not set");
        try {
            return fn(eng, *p);
        } catch (const storage::Error& e) {
            return fail(DG_ERR_STORAGE, e.what());
        }
    });
}

template <size_t N>
void copy_text(char (&dst)[N], const std::string& raw) {
    const std::string clean = validation::sanitize_text(raw, N);  // stored data is validated; stay safe anyway
    std::memcpy(dst, clean.c_str(), clean.size() + 1);
}

// Copies `full` into *out honouring the caller's struct_size (at most that many
// bytes; struct_size itself is preserved), like dg_audio_device_get.
template <class T>
dg_status copy_out(T* out, T full, const char* what) {
    uint32_t size = 0;
    std::memcpy(&size, out, sizeof(size));
    if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, std::string(what) + "->struct_size is too small");
    full.struct_size = sizeof(T);
    std::memcpy(out, &full, size < sizeof(T) ? size : sizeof(T));
    std::memcpy(out, &size, sizeof(size));
    return DG_OK;
}

void notify_history_changed(Engine& eng) {
    Event ev;
    ev.type = DG_EVENT_HISTORY_CHANGED;
    eng.post_event(std::move(ev));
}

dg_history_entry to_c_history_entry(const HistoryRow& r) {
    dg_history_entry d{};
    d.direction = r.direction;
    d.answered = r.answered;
    d.missed = r.missed;
    d.srtp = r.srtp;
    d.end_sip_status = r.end_sip_status;
    d.id = r.id;
    d.started_at = r.started_at;
    d.answered_at = r.answered_at;
    d.ended_at = r.ended_at;
    d.duration_ms = r.duration_ms;
    copy_text(d.remote_uri, r.remote_uri);
    copy_text(d.remote_display, r.remote_display);
    copy_text(d.account_uuid, r.account_uuid);
    copy_text(d.account_label, r.account_label);
    copy_text(d.end_reason, r.end_reason);
    copy_text(d.codec, r.codec);
    return d;
}

} // namespace

extern "C" {

DG_API dg_status DG_CALL dg_saved_account_put(dg_engine* engine, const dg_saved_account* account, char* out_uuid) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!account) return fail(DG_ERR_INVALID_ARG, "account is NULL");
        const dg_saved_account in = read_sized(account);
        std::string uuid;
        if (dg_status s = p.saved_accounts().put(in, uuid); s != DG_OK) return s;
        if (out_uuid) std::memcpy(out_uuid, uuid.c_str(), uuid.size() + 1);  // 36 + NUL <= DG_UUID_SIZE
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_saved_account_count(dg_engine* engine, uint32_t* out_count) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!out_count) return fail(DG_ERR_INVALID_ARG, "out_count is NULL");
        *out_count = p.saved_accounts().count();
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_saved_account_get(dg_engine* engine, uint32_t index, dg_saved_account* out_account) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!out_account) return fail(DG_ERR_INVALID_ARG, "out_account is NULL");
        uint32_t size = 0;
        std::memcpy(&size, out_account, sizeof(size));
        if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, "out_account->struct_size is too small");
        const std::optional<SavedAccount> a = p.saved_accounts().get(index);
        if (!a) return fail(DG_ERR_NOT_FOUND, "saved account index out of range");
        dg_saved_account d{};
        d.transport = a->transport;
        d.srtp = a->srtp;
        d.srtp_allow_insecure_signaling = a->srtp_allow_insecure_signaling;
        d.reg_expiry_sec = a->reg_expiry_sec;
        d.enabled = a->enabled;
        d.sort_order = a->sort_order;
        d.created_at = a->created_at;
        d.updated_at = a->updated_at;
        copy_text(d.uuid, a->uuid);
        copy_text(d.display_name, a->display_name);
        copy_text(d.username, a->username);
        copy_text(d.domain, a->domain);
        copy_text(d.auth_username, a->auth_username);
        copy_text(d.outbound_proxy, a->outbound_proxy);
        return copy_out(out_account, d, "out_account");
    });
}

DG_API dg_status DG_CALL dg_saved_account_delete(dg_engine* engine, const char* uuid) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!uuid) return fail(DG_ERR_INVALID_ARG, "uuid is NULL");
        return p.saved_accounts().erase(uuid);
    });
}

DG_API dg_status DG_CALL dg_history_count(dg_engine* engine, uint32_t* out_count) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!out_count) return fail(DG_ERR_INVALID_ARG, "out_count is NULL");
        *out_count = p.history().count();
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_history_get(dg_engine* engine, uint32_t offset, dg_history_entry* out_entry) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!out_entry) return fail(DG_ERR_INVALID_ARG, "out_entry is NULL");
        uint32_t size = 0;
        std::memcpy(&size, out_entry, sizeof(size));
        if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, "out_entry->struct_size is too small");
        const std::optional<HistoryRow> r = p.history().get(offset);
        if (!r) return fail(DG_ERR_NOT_FOUND, "history offset out of range");
        return copy_out(out_entry, to_c_history_entry(*r), "out_entry");
    });
}

DG_API dg_status DG_CALL dg_history_list(dg_engine* engine, uint32_t offset, uint32_t capacity,
                                         dg_history_entry* out_entries, uint32_t entry_stride, uint32_t* out_count) {
    return persistence_call(engine, [&](Engine&, Persistence& p) -> dg_status {
        if (!out_count) return fail(DG_ERR_INVALID_ARG, "out_count is NULL");
        if (entry_stride < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, "entry_stride is too small");
        if (capacity > 0 && !out_entries) return fail(DG_ERR_INVALID_ARG, "out_entries is NULL");
        if (capacity == 0) {
            *out_count = 0;
            return DG_OK;
        }
        auto* base = reinterpret_cast<unsigned char*>(out_entries);
        uint32_t first_size = 0;
        std::memcpy(&first_size, base, sizeof(first_size));
        if (first_size < sizeof(uint32_t) || first_size > entry_stride) {
            return fail(DG_ERR_INVALID_ARG, "out_entries[0].struct_size is invalid");
        }
        const uint32_t limit = capacity > DG_HISTORY_MAX_ROWS ? DG_HISTORY_MAX_ROWS : capacity;
        const std::vector<HistoryRow> rows = p.history().list(offset, limit);
        for (size_t i = 0; i < rows.size(); ++i) {
            uint32_t size = 0;
            std::memcpy(&size, base + i * static_cast<size_t>(entry_stride), sizeof(size));
            if (size < sizeof(uint32_t) || size > entry_stride) {
                return fail(DG_ERR_INVALID_ARG, "out_entries[i].struct_size is invalid");
            }
        }
        for (size_t i = 0; i < rows.size(); ++i) {
            unsigned char* slot = base + i * static_cast<size_t>(entry_stride);
            uint32_t size = 0;
            std::memcpy(&size, slot, sizeof(size));
            dg_history_entry d = to_c_history_entry(rows[i]);
            d.struct_size = sizeof(d);
            std::memcpy(slot, &d, size < sizeof(d) ? size : sizeof(d));
            std::memcpy(slot, &size, sizeof(size));
        }
        *out_count = static_cast<uint32_t>(rows.size());
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_history_delete(dg_engine* engine, int64_t id) {
    return persistence_call(engine, [&](Engine& eng, Persistence& p) -> dg_status {
        if (!p.history().erase(id)) return fail(DG_ERR_NOT_FOUND, "no history entry with that id");
        notify_history_changed(eng);
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_history_clear(dg_engine* engine) {
    return persistence_call(engine, [&](Engine& eng, Persistence& p) -> dg_status {
        if (p.history().clear() > 0) notify_history_changed(eng);
        return DG_OK;
    });
}

} // extern "C"
