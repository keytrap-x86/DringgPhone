// JNI shim: saved accounts and call history (persistence, ADR 0004). No secret ever passes through here.
#include "dringg_jni_common.h"

#include <cstring>

using namespace dgjni;

extern "C" {

DGJNI_FN(nSavedAccountPut)(JNIEnv* env, jclass, jlong handle, jbyteArray uuid, jbyteArray display_name,
                           jbyteArray username, jbyteArray domain, jbyteArray auth_username, jbyteArray outbound_proxy,
                           jint transport, jint srtp, jboolean srtp_allow_insecure_signaling, jint reg_expiry_sec,
                           jboolean enabled, jint sort_order, jbyteArray out_uuid) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_uuid, DG_UUID_SIZE)) return DG_ERR_INVALID_ARG;
        CStr id(env, uuid), dn(env, display_name), user(env, username), dom(env, domain), auth(env, auth_username),
            proxy(env, outbound_proxy);
        if (!id.ok() || !dn.ok() || !user.ok() || !dom.ok() || !auth.ok() || !proxy.ok()) return DG_ERR_INTERNAL;
        dg_saved_account a;
        std::memset(&a, 0, sizeof(a));
        a.struct_size = static_cast<uint32_t>(sizeof(a));
        a.transport = transport;
        a.srtp = srtp;
        a.srtp_allow_insecure_signaling = srtp_allow_insecure_signaling ? 1 : 0;
        a.reg_expiry_sec = static_cast<uint32_t>(reg_expiry_sec);
        a.enabled = enabled ? 1 : 0;
        a.sort_order = sort_order;
        a.reserved0 = 0;
        // Never truncate: a value that does not fit is refused (the Kotlin side checks first, this is the backstop).
        if (!copy_fixed(a.uuid, sizeof(a.uuid), id, "uuid") ||
            !copy_fixed(a.display_name, sizeof(a.display_name), dn, "display_name") ||
            !copy_fixed(a.username, sizeof(a.username), user, "username") ||
            !copy_fixed(a.domain, sizeof(a.domain), dom, "domain") ||
            !copy_fixed(a.auth_username, sizeof(a.auth_username), auth, "auth_username") ||
            !copy_fixed(a.outbound_proxy, sizeof(a.outbound_proxy), proxy, "outbound_proxy")) {
            return DG_ERR_INVALID_ARG;
        }
        char stored[DG_UUID_SIZE];
        std::memset(stored, 0, sizeof(stored));
        const dg_status st = dg_saved_account_put(e, &a, stored);
        if (st == DG_OK) {
            env->SetByteArrayRegion(out_uuid, 0, DG_UUID_SIZE, reinterpret_cast<const jbyte*>(stored));
        }
        return st;
    });
}

DGJNI_FN(nSavedAccountCount)(JNIEnv* env, jclass, jlong handle, jintArray out_count) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_count, 1)) return DG_ERR_INVALID_ARG;
        uint32_t n = 0;
        const dg_status st = dg_saved_account_count(e, &n);
        if (st == DG_OK) put_int(env, out_count, 0, static_cast<jint>(n));
        return st;
    });
}

DGJNI_FN(nSavedAccountGet)(JNIEnv* env, jclass, jlong handle, jint index, jintArray ints, jlongArray longs,
                           jobjectArray strings) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (index < 0 || !has_length(env, ints, 6) || !has_length(env, longs, 2) || !has_length(env, strings, 6)) {
            return DG_ERR_INVALID_ARG;
        }
        dg_saved_account a;
        std::memset(&a, 0, sizeof(a));
        a.struct_size = static_cast<uint32_t>(sizeof(a));
        const dg_status st = dg_saved_account_get(e, static_cast<uint32_t>(index), &a);
        if (st != DG_OK) return st;
        const jint iv[6] = {a.transport, a.srtp, a.srtp_allow_insecure_signaling, static_cast<jint>(a.reg_expiry_sec),
                            a.enabled, a.sort_order};
        env->SetIntArrayRegion(ints, 0, 6, iv);
        const jlong lv[2] = {a.created_at, a.updated_at};
        env->SetLongArrayRegion(longs, 0, 2, lv);
        put_bytes(env, strings, 0, fixed_to_bytes(env, a.uuid, sizeof(a.uuid)));
        put_bytes(env, strings, 1, fixed_to_bytes(env, a.display_name, sizeof(a.display_name)));
        put_bytes(env, strings, 2, fixed_to_bytes(env, a.username, sizeof(a.username)));
        put_bytes(env, strings, 3, fixed_to_bytes(env, a.domain, sizeof(a.domain)));
        put_bytes(env, strings, 4, fixed_to_bytes(env, a.auth_username, sizeof(a.auth_username)));
        put_bytes(env, strings, 5, fixed_to_bytes(env, a.outbound_proxy, sizeof(a.outbound_proxy)));
        return DG_OK;
    });
}

DGJNI_FN(nSavedAccountDelete)(JNIEnv* env, jclass, jlong handle, jbyteArray uuid) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        CStr id(env, uuid);
        if (!id.ok()) return DG_ERR_INTERNAL;
        return dg_saved_account_delete(e, id.get());
    });
}

DGJNI_FN(nHistoryCount)(JNIEnv* env, jclass, jlong handle, jintArray out_count) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_count, 1)) return DG_ERR_INVALID_ARG;
        uint32_t n = 0;
        const dg_status st = dg_history_count(e, &n);
        if (st == DG_OK) put_int(env, out_count, 0, static_cast<jint>(n));
        return st;
    });
}

DGJNI_FN(nHistoryGet)(JNIEnv* env, jclass, jlong handle, jint offset, jintArray ints, jlongArray longs,
                      jobjectArray strings) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (offset < 0 || !has_length(env, ints, 6) || !has_length(env, longs, 6) || !has_length(env, strings, 7)) {
            return DG_ERR_INVALID_ARG;
        }
        dg_history_entry h;
        std::memset(&h, 0, sizeof(h));
        h.struct_size = static_cast<uint32_t>(sizeof(h));
        const dg_status st = dg_history_get(e, static_cast<uint32_t>(offset), &h);
        if (st != DG_OK) return st;
        const jint iv[6] = {h.direction, h.answered, h.missed, h.srtp, h.end_sip_status, h.recording_status};
        env->SetIntArrayRegion(ints, 0, 6, iv);
        const jlong lv[6] = {h.id, h.started_at, h.answered_at, h.ended_at, h.duration_ms, h.recording_duration_ms};
        env->SetLongArrayRegion(longs, 0, 6, lv);
        put_bytes(env, strings, 0, fixed_to_bytes(env, h.remote_uri, sizeof(h.remote_uri)));
        put_bytes(env, strings, 1, fixed_to_bytes(env, h.remote_display, sizeof(h.remote_display)));
        put_bytes(env, strings, 2, fixed_to_bytes(env, h.account_uuid, sizeof(h.account_uuid)));
        put_bytes(env, strings, 3, fixed_to_bytes(env, h.account_label, sizeof(h.account_label)));
        put_bytes(env, strings, 4, fixed_to_bytes(env, h.end_reason, sizeof(h.end_reason)));
        put_bytes(env, strings, 5, fixed_to_bytes(env, h.codec, sizeof(h.codec)));
        put_bytes(env, strings, 6, fixed_to_bytes(env, h.recording_path, sizeof(h.recording_path)));
        return DG_OK;
    });
}

DGJNI_FN(nHistoryList)(JNIEnv* env, jclass, jlong handle, jint offset, jint capacity, jintArray ints,
                       jlongArray longs, jobjectArray strings, jintArray out_count) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (offset < 0 || capacity < 0 || capacity > DG_HISTORY_MAX_ROWS || !has_length(env, out_count, 1)) {
            return DG_ERR_INVALID_ARG;
        }
        const jsize count_cap = static_cast<jsize>(capacity);
        if (count_cap > 0 && (!has_length(env, ints, count_cap * 6) || !has_length(env, longs, count_cap * 6) ||
                              !has_length(env, strings, count_cap * 7))) {
            return DG_ERR_INVALID_ARG;
        }
        std::vector<dg_history_entry> entries(static_cast<size_t>(count_cap));
        for (auto& h : entries) {
            std::memset(&h, 0, sizeof(h));
            h.struct_size = static_cast<uint32_t>(sizeof(h));
        }
        uint32_t n = 0;
        const dg_status st = dg_history_list(
            e, static_cast<uint32_t>(offset), static_cast<uint32_t>(count_cap),
            entries.empty() ? nullptr : entries.data(), static_cast<uint32_t>(sizeof(dg_history_entry)), &n);
        if (st != DG_OK) return st;
        const jsize written =
            static_cast<jsize>(n < static_cast<uint32_t>(count_cap) ? n : static_cast<uint32_t>(count_cap));
        if (written > 0) {
            std::vector<jint> iv(static_cast<size_t>(written) * 6);
            std::vector<jlong> lv(static_cast<size_t>(written) * 6);
            for (jsize i = 0; i < written; ++i) {
                const dg_history_entry& h = entries[static_cast<size_t>(i)];
                const size_t base6 = static_cast<size_t>(i) * 6;
                iv[base6 + 0] = h.direction;
                iv[base6 + 1] = h.answered;
                iv[base6 + 2] = h.missed;
                iv[base6 + 3] = h.srtp;
                iv[base6 + 4] = h.end_sip_status;
                iv[base6 + 5] = h.recording_status;
                lv[base6 + 0] = h.id;
                lv[base6 + 1] = h.started_at;
                lv[base6 + 2] = h.answered_at;
                lv[base6 + 3] = h.ended_at;
                lv[base6 + 4] = h.duration_ms;
                lv[base6 + 5] = h.recording_duration_ms;
                const jsize base7 = i * 7;
                put_bytes(env, strings, base7 + 0, fixed_to_bytes(env, h.remote_uri, sizeof(h.remote_uri)));
                put_bytes(env, strings, base7 + 1, fixed_to_bytes(env, h.remote_display, sizeof(h.remote_display)));
                put_bytes(env, strings, base7 + 2, fixed_to_bytes(env, h.account_uuid, sizeof(h.account_uuid)));
                put_bytes(env, strings, base7 + 3, fixed_to_bytes(env, h.account_label, sizeof(h.account_label)));
                put_bytes(env, strings, base7 + 4, fixed_to_bytes(env, h.end_reason, sizeof(h.end_reason)));
                put_bytes(env, strings, base7 + 5, fixed_to_bytes(env, h.codec, sizeof(h.codec)));
                put_bytes(env, strings, base7 + 6, fixed_to_bytes(env, h.recording_path, sizeof(h.recording_path)));
                if (env->ExceptionCheck()) {
                    env->ExceptionClear();
                    set_shim_error("out of memory while marshalling history entries");
                    return DG_ERR_INTERNAL;
                }
            }
            env->SetIntArrayRegion(ints, 0, written * 6, iv.data());
            env->SetLongArrayRegion(longs, 0, written * 6, lv.data());
        }
        put_int(env, out_count, 0, static_cast<jint>(written));
        return DG_OK;
    });
}

DGJNI_FN(nHistoryDelete)(JNIEnv*, jclass, jlong handle, jlong id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_history_delete(e, id);
    });
}

DGJNI_FN(nHistoryClear)(JNIEnv*, jclass, jlong handle) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_history_clear(e);
    });
}

} // extern "C"
