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

// Owned copy of any dg_event.
struct AnyEvent {
    dg_event_type type{};
    dg_account_id account_id = 0;
    dg_call_id call_id = 0;
    dg_reg_state reg_state{};
    dg_call_state call_state{};
    dg_call_direction direction{};
    dg_media_state media_state{};
    int32_t sip_status = 0;
    int32_t srtp_active = 0;
    char dtmf_digit = 0;
    std::string remote_uri;
    std::string reason;
    std::string codec;
};

// Records every event; tests wait on predicates with a timeout.
struct EventLog {
    std::mutex mutex;
    std::condition_variable cv;
    std::vector<AnyEvent> events;

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<EventLog*>(user_data);
        AnyEvent e;
        e.type = ev->type;
        e.account_id = ev->account_id;
        e.call_id = ev->call_id;
        e.reg_state = ev->reg_state;
        e.call_state = ev->call_state;
        e.direction = ev->direction;
        e.media_state = ev->media_state;
        e.sip_status = ev->sip_status;
        e.srtp_active = ev->srtp_active;
        e.dtmf_digit = ev->dtmf_digit;
        e.remote_uri = ev->remote_uri ? ev->remote_uri : "";
        e.reason = ev->reason ? ev->reason : "";
        e.codec = ev->codec ? ev->codec : "";
        {
            std::lock_guard<std::mutex> lock(self->mutex);
            self->events.push_back(std::move(e));
        }
        self->cv.notify_all();
    }

    std::vector<AnyEvent> snapshot() {
        std::lock_guard<std::mutex> lock(mutex);
        return events;
    }
    size_t size() {
        std::lock_guard<std::mutex> lock(mutex);
        return events.size();
    }

    // Events of one call (CALL_STATE, CALL_MEDIA, DTMF), in order.
    std::vector<AnyEvent> for_call(dg_call_id id) {
        std::lock_guard<std::mutex> lock(mutex);
        std::vector<AnyEvent> out;
        for (const auto& e : events) {
            if (e.type != DG_EVENT_REG_STATE && e.call_id == id) out.push_back(e);
        }
        return out;
    }

    // Waits until an event at index >= `from` satisfies `pred`; returns a copy.
    template <class Pred>
    bool wait_for(Pred pred, AnyEvent* found = nullptr, size_t from = 0,
                  std::chrono::milliseconds timeout = std::chrono::seconds(10)) {
        std::unique_lock<std::mutex> lock(mutex);
        return cv.wait_for(lock, timeout, [&] {
            for (size_t i = from; i < events.size(); ++i) {
                if (pred(events[i])) {
                    if (found) *found = events[i];
                    return true;
                }
            }
            return false;
        });
    }

    bool wait_call_state(dg_call_id id, dg_call_state state, AnyEvent* found = nullptr,
                         std::chrono::milliseconds timeout = std::chrono::seconds(10)) {
        return wait_for(
            [&](const AnyEvent& e) {
                return e.type == DG_EVENT_CALL_STATE && e.call_id == id && e.call_state == state;
            },
            found, 0, timeout);
    }

    bool wait_media(dg_call_id id, dg_media_state state, size_t from = 0, AnyEvent* found = nullptr,
                    std::chrono::milliseconds timeout = std::chrono::seconds(10)) {
        return wait_for(
            [&](const AnyEvent& e) {
                return e.type == DG_EVENT_CALL_MEDIA && e.call_id == id && e.media_state == state;
            },
            found, from, timeout);
    }

    bool wait_reg(dg_account_id id, dg_reg_state state, std::chrono::milliseconds timeout = std::chrono::seconds(10)) {
        return wait_for(
            [&](const AnyEvent& e) { return e.type == DG_EVENT_REG_STATE && e.account_id == id && e.reg_state == state; },
            nullptr, 0, timeout);
    }
};

// Sequence of CALL_STATE states of one call.
inline std::vector<dg_call_state> call_states(const std::vector<AnyEvent>& evs) {
    std::vector<dg_call_state> out;
    for (const auto& e : evs) {
        if (e.type == DG_EVENT_CALL_STATE) out.push_back(e.call_state);
    }
    return out;
}

inline dg_account_config account_config(const char* user, const char* domain) {
    dg_account_config a{};
    a.struct_size = sizeof(a);
    a.username = user;
    a.domain = domain;
    return a;
}

} // namespace dgtest
