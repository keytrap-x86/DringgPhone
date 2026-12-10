// Event thread: delivers dg_event to config.on_event serially, in posting order.
// Never touches PJSIP.
#pragma once

#include "blocking_queue.hpp"

#include <dringg/dringg.h>

#include <optional>
#include <string>
#include <thread>

namespace dringg {

// Owned form of dg_event. nullopt strings are delivered as NULL.
struct Event {
    dg_event_type type{};
    dg_account_id account_id = DG_INVALID_ID;
    dg_call_id call_id = DG_INVALID_ID;
    dg_reg_state reg_state = DG_REG_NONE;
    dg_call_state call_state = DG_CALL_IDLE;
    dg_call_direction direction = DG_DIR_OUTGOING;
    dg_media_state media_state = DG_MEDIA_NONE;
    int32_t sip_status = 0;
    int32_t srtp_active = 0;
    char dtmf_digit = 0;
    std::optional<std::string> remote_uri;
    std::optional<std::string> reason;
    std::optional<std::string> codec;
    int32_t transfer_state = DG_TRANSFER_NONE;  // DG_EVENT_CALL_TRANSFER
    int32_t audio_state = DG_AUDIO_STATE_NONE;  // DG_EVENT_AUDIO_STATE
    std::optional<std::string> push_token;      // DG_EVENT_CALL_STATE of an incoming call (PUSH-002)
    dg_presence_id presence_id = DG_INVALID_ID;
    int32_t presence_state = DG_PRESENCE_UNKNOWN;
    int32_t recording_state = DG_RECORDING_NONE;
    uint32_t recording_duration_ms = 0;
    std::optional<std::string> recording_path;
};

class EventDispatcher {
public:
    EventDispatcher(dg_event_cb cb, void* user_data);
    ~EventDispatcher();
    EventDispatcher(const EventDispatcher&) = delete;
    EventDispatcher& operator=(const EventDispatcher&) = delete;

    void start();
    // Thread-safe. Returns false once stop() has begun.
    bool post(Event event);
    // Closes the queue, delivers everything already queued, joins. Idempotent.
    void stop();

    // True when the calling thread is any engine's event thread.
    static bool on_event_thread();

private:
    void run();

    dg_event_cb cb_;
    void* user_data_;
    BlockingQueue<Event> queue_;
    std::thread thread_;
};

} // namespace dringg
