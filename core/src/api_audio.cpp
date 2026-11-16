// Audio device C ABI. The model lives in audio_devices.cpp.
#include "api.hpp"
#include "audio_devices.hpp"

#include <cstring>
#include <limits>
#include <stdexcept>

using namespace dringg;

namespace {

AudioDevices& devices_of(Engine& eng) {
    AudioDevices* d = eng.audio_devices();
    if (!d) throw std::logic_error("audio devices are not running");
    return *d;
}

void copy_text(char* dst, size_t capacity, const std::string& raw) {
    const std::string clean = audio::sanitize_utf8(raw, capacity);
    std::memcpy(dst, clean.c_str(), clean.size() + 1);
}

void copy_device(const AudioDeviceEntry& e, dg_audio_device* out_device, uint32_t size) {
    dg_audio_device d{};
    d.struct_size = sizeof(d);
    d.id = e.id;
    d.input_channels = e.input_channels;
    d.output_channels = e.output_channels;
    d.is_default_input = e.default_input ? 1 : 0;
    d.is_default_output = e.default_output ? 1 : 0;
    copy_text(d.name, sizeof(d.name), e.name);
    copy_text(d.driver, sizeof(d.driver), e.driver);
    std::memcpy(out_device, &d, size < sizeof(d) ? size : sizeof(d));
    std::memcpy(out_device, &size, sizeof(size));
}

} // namespace

extern "C" {

DG_API dg_status DG_CALL dg_audio_device_count(dg_engine* engine, uint32_t* out_count) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_count) return fail(DG_ERR_INVALID_ARG, "out_count is NULL");
        *out_count = devices_of(eng).count();
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_audio_device_get(dg_engine* engine, uint32_t index, dg_audio_device* out_device) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_device) return fail(DG_ERR_INVALID_ARG, "out_device is NULL");
        uint32_t size = 0;
        std::memcpy(&size, out_device, sizeof(size));
        if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, "out_device->struct_size is too small");
        const AudioDeviceList& list = devices_of(eng).list();
        if (index >= list.size()) return fail(DG_ERR_NOT_FOUND, "audio device index out of range");
        copy_device(list[index], out_device, size);
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_audio_device_get_full(dg_engine* engine, uint32_t index, dg_audio_device* out_device,
                                                char* out_name, uint32_t capacity, uint32_t* out_name_size) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_device || !out_name_size || (capacity && !out_name))
            return fail(DG_ERR_INVALID_ARG, "audio device output pointer is NULL");
        uint32_t size = 0;
        std::memcpy(&size, out_device, sizeof(size));
        if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, "out_device->struct_size is too small");
        const AudioDeviceList& list = devices_of(eng).list();
        if (index >= list.size()) return fail(DG_ERR_NOT_FOUND, "audio device index out of range");
        const AudioDeviceEntry& e = list[index];
        const std::string name = audio::sanitize_utf8(e.name, (std::numeric_limits<size_t>::max)());
        if (name.size() >= (std::numeric_limits<uint32_t>::max)())
            return fail(DG_ERR_LIMIT, "audio device name exceeds the ABI size limit");
        *out_name_size = static_cast<uint32_t>(name.size() + 1);
        if (capacity && capacity < *out_name_size)
            return fail(DG_ERR_LIMIT, "audio device name buffer is too small");
        copy_device(e, out_device, size);
        if (capacity) std::memcpy(out_name, name.c_str(), name.size() + 1);
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_audio_set_devices(dg_engine* engine, int32_t capture_id, int32_t playback_id) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        return devices_of(eng).set_devices(capture_id, playback_id);
    });
}

DG_API dg_status DG_CALL dg_audio_get_devices(dg_engine* engine, int32_t* out_capture_id, int32_t* out_playback_id) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        int32_t cap = DG_AUDIO_DEVICE_DEFAULT;
        int32_t play = DG_AUDIO_DEVICE_DEFAULT;
        devices_of(eng).get_devices(cap, play);
        if (out_capture_id) *out_capture_id = cap;
        if (out_playback_id) *out_playback_id = play;
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_audio_refresh_devices(dg_engine* engine) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        devices_of(eng).refresh();
        return DG_OK;
    });
}

DG_API dg_status DG_CALL dg_audio_session_set_active(dg_engine* engine, int32_t active) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        return devices_of(eng).set_session_active(active != 0);
    });
}

} // extern "C"
