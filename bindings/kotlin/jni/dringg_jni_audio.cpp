// JNI shim: audio devices and the app-controlled audio session.
#include "dringg_jni_common.h"

#include <cstring>

using namespace dgjni;

extern "C" {

DGJNI_FN(nAudioDeviceCount)(JNIEnv* env, jclass, jlong handle, jintArray out_count) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out_count, 1)) return DG_ERR_INVALID_ARG;
        uint32_t n = 0;
        const dg_status st = dg_audio_device_count(e, &n);
        if (st == DG_OK) put_int(env, out_count, 0, static_cast<jint>(n));
        return st;
    });
}

DGJNI_FN(nAudioDeviceGet)(JNIEnv* env, jclass, jlong handle, jint index, jintArray ints, jobjectArray strings) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (index < 0 || !has_length(env, ints, 5) || !has_length(env, strings, 2)) return DG_ERR_INVALID_ARG;
        dg_audio_device d;
        std::memset(&d, 0, sizeof(d));
        d.struct_size = static_cast<uint32_t>(sizeof(d));
        const dg_status st = dg_audio_device_get(e, static_cast<uint32_t>(index), &d);
        if (st != DG_OK) return st;
        const jint values[5] = {d.id, d.input_channels, d.output_channels, d.is_default_input, d.is_default_output};
        env->SetIntArrayRegion(ints, 0, 5, values);
        put_bytes(env, strings, 0, fixed_to_bytes(env, d.name, sizeof(d.name)));
        put_bytes(env, strings, 1, fixed_to_bytes(env, d.driver, sizeof(d.driver)));
        return DG_OK;
    });
}

DGJNI_FN(nAudioSetDevices)(JNIEnv*, jclass, jlong handle, jint capture_id, jint playback_id) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_audio_set_devices(e, capture_id, playback_id);
    });
}

DGJNI_FN(nAudioGetDevices)(JNIEnv* env, jclass, jlong handle, jintArray out) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        if (!has_length(env, out, 2)) return DG_ERR_INVALID_ARG;
        int32_t capture = DG_AUDIO_DEVICE_DEFAULT;
        int32_t playback = DG_AUDIO_DEVICE_DEFAULT;
        const dg_status st = dg_audio_get_devices(e, &capture, &playback);
        if (st != DG_OK) return st;
        const jint values[2] = {capture, playback};
        env->SetIntArrayRegion(out, 0, 2, values);
        return DG_OK;
    });
}

DGJNI_FN(nAudioRefreshDevices)(JNIEnv*, jclass, jlong handle) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_audio_refresh_devices(e);
    });
}

DGJNI_FN(nAudioSessionSetActive)(JNIEnv*, jclass, jlong handle, jboolean active) {
    return guarded([&]() -> jint {
        DGJNI_ENGINE(e, handle);
        return dg_audio_session_set_active(e, active ? 1 : 0);
    });
}

} // extern "C"
