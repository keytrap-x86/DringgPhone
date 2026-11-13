// Shared helpers for core unit tests.
#pragma once

#include <dringg/dringg.h>

#include <atomic>
#include <chrono>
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

// Records DG_EVENT_REG_STATE events (the event thread calls back, tests wait).
struct RegEvent {
    dg_account_id id;
    dg_reg_state state;
    int32_t sip_status;
    std::string reason;
};

struct RegRecorder {
    std::mutex mutex;
    std::condition_variable cv;
    std::vector<RegEvent> events;

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        if (ev->type != DG_EVENT_REG_STATE) return;
        auto* self = static_cast<RegRecorder*>(user_data);
        {
            std::lock_guard<std::mutex> lock(self->mutex);
            self->events.push_back({ev->account_id, ev->reg_state, ev->sip_status, ev->reason ? ev->reason : ""});
        }
        self->cv.notify_all();
    }

    std::vector<RegEvent> for_account(dg_account_id id) {
        std::lock_guard<std::mutex> lock(mutex);
        std::vector<RegEvent> out;
        for (const auto& e : events) {
            if (e.id == id) out.push_back(e);
        }
        return out;
    }

    // Waits until an event of `id` with `state` exists at index >= `from`;
    // returns its index or -1 on timeout.
    int wait_for(dg_account_id id, dg_reg_state state, size_t from = 0,
                 std::chrono::milliseconds timeout = std::chrono::seconds(10)) {
        std::unique_lock<std::mutex> lock(mutex);
        int found = -1;
        cv.wait_for(lock, timeout, [&] {
            size_t n = 0;
            for (const auto& e : events) {
                if (e.id != id) continue;
                if (n++ >= from && e.state == state) {
                    found = static_cast<int>(n - 1);
                    return true;
                }
            }
            return false;
        });
        return found;
    }
};

inline dg_account_config account_config(const char* user, const char* domain) {
    dg_account_config a{};
    a.struct_size = sizeof(a);
    a.username = user;
    a.domain = domain;
    return a;
}

} // namespace dgtest
