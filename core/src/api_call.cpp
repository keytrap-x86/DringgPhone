// Call C ABI. The model lives in call_manager.cpp.
#include "api.hpp"
#include "call_manager.hpp"

#include <cstring>
#include <stdexcept>

using namespace dringg;

namespace {

CallManager& calls_of(Engine& eng) {
    CallManager* calls = eng.calls();
    if (!calls) throw std::logic_error("call manager is not running");
    return *calls;
}

// Writes `value` into a caller-owned size-prefixed struct: at most
// min(out->struct_size, sizeof(T)) bytes, the caller's struct_size kept.
template <class T>
void write_sized(T* out, const T& value) {
    uint32_t size = 0;
    std::memcpy(&size, out, sizeof(size));
    std::memcpy(out, &value, size < sizeof(T) ? size : sizeof(T));
    std::memcpy(out, &size, sizeof(size));
}

} // namespace

extern "C" {

DG_API dg_status DG_CALL dg_call_make(dg_engine* engine, dg_account_id account, const char* destination,
                                      dg_call_id* out_id) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_id) return fail(DG_ERR_INVALID_ARG, "out_id is NULL");
        *out_id = DG_INVALID_ID;
        return calls_of(eng).make(account, destination, *out_id);  // destination stays borrowed for this call
    });
}

DG_API dg_status DG_CALL dg_call_answer(dg_engine* engine, dg_call_id call) {
    return engine_call(engine, [&](Engine& eng) -> dg_status { return calls_of(eng).answer(call); });
}

DG_API dg_status DG_CALL dg_call_hangup(dg_engine* engine, dg_call_id call, int32_t sip_status) {
    return engine_call(engine, [&](Engine& eng) -> dg_status { return calls_of(eng).hangup(call, sip_status); });
}

DG_API dg_status DG_CALL dg_call_set_hold(dg_engine* engine, dg_call_id call, int32_t hold) {
    return engine_call(engine, [&](Engine& eng) -> dg_status { return calls_of(eng).set_hold(call, hold != 0); });
}

DG_API dg_status DG_CALL dg_call_set_mute(dg_engine* engine, dg_call_id call, int32_t mute) {
    return engine_call(engine, [&](Engine& eng) -> dg_status { return calls_of(eng).set_mute(call, mute != 0); });
}

DG_API dg_status DG_CALL dg_call_send_dtmf(dg_engine* engine, dg_call_id call, const char* digits) {
    return engine_call(engine, [&](Engine& eng) -> dg_status { return calls_of(eng).send_dtmf(call, digits); });
}

DG_API dg_status DG_CALL dg_call_get_stats(dg_engine* engine, dg_call_id call, dg_call_stats* out_stats) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_stats) return fail(DG_ERR_INVALID_ARG, "out_stats is NULL");
        uint32_t size = 0;
        std::memcpy(&size, out_stats, sizeof(size));
        if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, "out_stats->struct_size is too small");
        dg_call_stats stats{};
        stats.struct_size = sizeof(stats);
        const dg_status s = calls_of(eng).get_stats(call, stats);
        if (s == DG_OK) write_sized(out_stats, stats);
        return s;
    });
}

DG_API dg_status DG_CALL dg_call_get_audio_level(dg_engine* engine, dg_call_id call, float* out_remote_level,
                                                 float* out_local_level) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_remote_level && !out_local_level) return fail(DG_ERR_INVALID_ARG, "both level pointers are NULL");
        float remote = 0.0f;
        float local = 0.0f;
        const dg_status s = calls_of(eng).get_audio_level(call, remote, local);
        if (s == DG_OK) {
            if (out_remote_level) *out_remote_level = remote;
            if (out_local_level) *out_local_level = local;
        }
        return s;
    });
}

DG_API dg_status DG_CALL dg_call_start_recording(dg_engine* engine, dg_call_id call, const char* output_path) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        return calls_of(eng).start_recording(call, output_path);
    });
}

DG_API dg_status DG_CALL dg_call_stop_recording(dg_engine* engine, dg_call_id call) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        return calls_of(eng).stop_recording(call);
    });
}

DG_API dg_status DG_CALL dg_call_get_recording_state(dg_engine* engine, dg_call_id call,
                                                     dg_recording_state* out_state, uint32_t* out_duration_ms) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_state) return fail(DG_ERR_INVALID_ARG, "out_state is NULL");
        dg_recording_state state = DG_RECORDING_NONE;
        uint32_t duration_ms = 0;
        const dg_status s = calls_of(eng).get_recording_state(call, state, duration_ms);
        if (s == DG_OK) {
            *out_state = state;
            if (out_duration_ms) *out_duration_ms = duration_ms;
        }
        return s;
    });
}

DG_API dg_status DG_CALL dg_call_transfer(dg_engine* engine, dg_call_id call, const char* destination) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        return calls_of(eng).transfer(call, destination);  // destination stays borrowed for this call
    });
}

DG_API dg_status DG_CALL dg_call_transfer_attended(dg_engine* engine, dg_call_id call, dg_call_id consultation) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        return calls_of(eng).transfer_attended(call, consultation);
    });
}

} // extern "C"
