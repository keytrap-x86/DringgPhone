// Shared helpers for core unit tests.
#pragma once

#include <dringg/dringg.h>

#include <atomic>
#include <condition_variable>
#include <mutex>
#include <string>
#include <vector>

namespace dgtest {

inline void DG_CALL ignore_event(const dg_event*, void*) {}

// Null audio, ephemeral ports: safe to run in parallel test processes.
inline dg_engine_config base_config(dg_event_cb on_event = &ignore_event, void* user_data = nullptr) {
    dg_engine_config c{};
    c.struct_size = sizeof(c);
    c.abi_version = DG_ABI_VERSION;
    c.on_event = on_event;
    c.event_user_data = user_data;
    c.null_audio = 1;
    return c;
}

// Thread-safe log capture.
struct LogCapture {
    std::mutex mutex;
    std::vector<std::string> lines;

    static void DG_CALL callback(dg_log_level, const char* message, void* user_data) {
        auto* self = static_cast<LogCapture*>(user_data);
        std::lock_guard<std::mutex> lock(self->mutex);
        self->lines.emplace_back(message);
    }
    std::vector<std::string> snapshot() {
        std::lock_guard<std::mutex> lock(mutex);
        return lines;
    }
};

} // namespace dgtest
