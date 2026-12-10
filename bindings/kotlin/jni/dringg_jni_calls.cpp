// JNI shim: accounts and calls.
#include "dringg_jni_common.h"

#include <cstring>

using namespace dgjni;

extern "C" {

DGJNI_FN(nAccountAdd)(JNIEnv* env, jclass, jlong handle, jbyteArray display_name, jbyteArray username,
                      jbyteArray domain, jbyteArray auth_username, jbyteArray password, jbyteArray outbound_proxy,
                      jint transport, jint srtp, jint reg_expiry_sec, jboolean register_on_add,
                      jboolean srtp_allow_insecure_signaling, jbyteArray uuid, jbyteArray push_provider,
                      jbyteArray push_param, jbyteArray push_prid, jintArray out_id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_id, 1)) return DG_ERR_INVALID_ARG;
        // CStr wipes its buffer when it goes out of scope (the password copy included).
        CStr dn(env, display_name), user(env, username), dom(env, domain), auth(env, auth_username),
            pw(env, password), proxy(env, outbound_proxy), id(env, uuid), provider(env, push_provider),
            param(env, push_param), prid(env, push_prid);
        if (!dn.ok() || !user.ok() || !dom.ok() || !auth.ok() || !pw.ok() || !proxy.ok() || !id.ok() ||
            !provider.ok() || !param.ok() || !prid.ok()) {
            return DG_ERR_INTERNAL;
        }
        dg_account_config c;
        std::memset(&c, 0, sizeof(c));
        c.struct_size = static_cast<uint32_t>(sizeof(c));
        c.display_name = dn.get();
        c.username = user.get();
        c.domain = dom.get();
        c.auth_username = auth.get();
        c.password = pw.get();
        c.outbound_proxy = proxy.get();
        c.transport = static_cast<dg_transport>(transport);
        c.srtp = static_cast<dg_srtp_mode>(srtp);
        c.reg_expiry_sec = static_cast<uint32_t>(reg_expiry_sec);
        c.register_on_add = register_on_add ? 1 : 0;
        c.srtp_allow_insecure_signaling = srtp_allow_insecure_signaling ? 1 : 0;
        c.uuid = id.get();
        c.push_provider = provider.get();
        c.push_param = param.get();
        c.push_prid = prid.get();
        dg_account_id out = DG_INVALID_ID;
        const dg_status st = dg_account_add(e, &c, &out);
        if (st == DG_OK) put_int(env, out_id, 0, out);
        return st;
    });
}

DGJNI_FN(nAccountRemove)(JNIEnv*, jclass, jlong handle, jint id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_account_remove(e, id);
    });
}

DGJNI_FN(nAccountSetRegistered)(JNIEnv*, jclass, jlong handle, jint id, jboolean registered) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_account_set_registered(e, id, registered ? 1 : 0);
    });
}

DGJNI_FN(nAccountRemoveIfIdle)(JNIEnv*, jclass, jlong handle, jint id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_account_remove_if_idle(e, id);
    });
}

DGJNI_FN(nCallMake)(JNIEnv* env, jclass, jlong handle, jint account, jbyteArray destination, jintArray out_id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_id, 1)) return DG_ERR_INVALID_ARG;
        CStr dest(env, destination);
        if (!dest.ok()) return DG_ERR_INTERNAL;
        dg_call_id out = DG_INVALID_ID;
        const dg_status st = dg_call_make(e, account, dest.get(), &out);
        if (st == DG_OK) put_int(env, out_id, 0, out);
        return st;
    });
}

DGJNI_FN(nPresenceSubscribe)(JNIEnv* env, jclass, jlong handle, jint account, jbyteArray destination, jintArray out_id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_id, 1)) return DG_ERR_INVALID_ARG;
        put_int(env, out_id, 0, 0);
        CStr dest(env, destination);
        if (!dest.ok()) return DG_ERR_INTERNAL;
        dg_presence_id out = 0;
        const dg_status st = dg_presence_subscribe(e, account, dest.get(), &out);
        if (st == DG_OK) put_int(env, out_id, 0, out);
        return st;
    });
}

DGJNI_FN(nPresenceUnsubscribe)(JNIEnv*, jclass, jlong handle, jint id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_presence_unsubscribe(e, id);
    });
}

DGJNI_FN(nCallAnswer)(JNIEnv*, jclass, jlong handle, jint call) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_call_answer(e, call);
    });
}

DGJNI_FN(nCallHangup)(JNIEnv*, jclass, jlong handle, jint call, jint sip_status) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_call_hangup(e, call, sip_status);
    });
}

DGJNI_FN(nCallSetHold)(JNIEnv*, jclass, jlong handle, jint call, jboolean hold) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_call_set_hold(e, call, hold ? 1 : 0);
    });
}

DGJNI_FN(nCallSetMute)(JNIEnv*, jclass, jlong handle, jint call, jboolean mute) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_call_set_mute(e, call, mute ? 1 : 0);
    });
}

DGJNI_FN(nCallSendDtmf)(JNIEnv* env, jclass, jlong handle, jint call, jbyteArray digits) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        CStr d(env, digits);
        if (!d.ok()) return DG_ERR_INTERNAL;
        return dg_call_send_dtmf(e, call, d.get());
    });
}

DGJNI_FN(nCallGetStats)(JNIEnv* env, jclass, jlong handle, jint call, jlongArray out) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out, 6)) return DG_ERR_INVALID_ARG;
        dg_call_stats s;
        std::memset(&s, 0, sizeof(s));
        s.struct_size = static_cast<uint32_t>(sizeof(s));
        const dg_status st = dg_call_get_stats(e, call, &s);
        if (st != DG_OK) return st;
        const jlong values[6] = {
            static_cast<jlong>(s.duration_ms), static_cast<jlong>(s.rx_packets), static_cast<jlong>(s.tx_packets),
            static_cast<jlong>(s.rx_lost),     static_cast<jlong>(s.rx_jitter_usec), static_cast<jlong>(s.rtt_usec),
        };
        env->SetLongArrayRegion(out, 0, 6, values);
        return DG_OK;
    });
}

DGJNI_FN(nCallTransfer)(JNIEnv* env, jclass, jlong handle, jint call, jbyteArray destination) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        CStr dest(env, destination);
        if (!dest.ok()) return DG_ERR_INTERNAL;
        return dg_call_transfer(e, call, dest.get());
    });
}

DGJNI_FN(nCallStartRecording)(JNIEnv* env, jclass, jlong handle, jint call, jbyteArray output_path) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        CStr path(env, output_path);
        if (!path.ok()) return DG_ERR_INTERNAL;
        return dg_call_start_recording(e, call, path.get());
    });
}

DGJNI_FN(nCallStopRecording)(JNIEnv*, jclass, jlong handle, jint call) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_call_stop_recording(e, call);
    });
}

DGJNI_FN(nCallGetRecordingState)(JNIEnv* env, jclass, jlong handle, jint call, jintArray out_state,
                                 jlongArray out_duration_ms) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_state, 1) || !has_length(env, out_duration_ms, 1)) return DG_ERR_INVALID_ARG;
        dg_recording_state state = DG_RECORDING_NONE;
        uint32_t duration_ms = 0;
        const dg_status st = dg_call_get_recording_state(e, call, &state, &duration_ms);
        if (st != DG_OK) return st;
        put_int(env, out_state, 0, static_cast<jint>(state));
        const jlong dur = static_cast<jlong>(duration_ms);
        env->SetLongArrayRegion(out_duration_ms, 0, 1, &dur);
        return DG_OK;
    });
}

DGJNI_FN(nCallTransferAttended)(JNIEnv*, jclass, jlong handle, jint call, jint consultation) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_call_transfer_attended(e, call, consultation);
    });
}

} // extern "C"
