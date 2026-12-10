#include "event_dispatcher.hpp"

#include "log.hpp"

#include <cstring>

namespace dringg {

namespace {
thread_local bool t_on_event_thread = false;

const char* c_str_or_null(const std::optional<std::string>& s) { return s ? s->c_str() : nullptr; }
} // namespace

EventDispatcher::EventDispatcher(dg_event_cb cb, void* user_data) : cb_(cb), user_data_(user_data) {}

EventDispatcher::~EventDispatcher() { stop(); }

void EventDispatcher::start() { thread_ = std::thread([this] { run(); }); }

bool EventDispatcher::post(Event event) { return queue_.push(std::move(event)); }

void EventDispatcher::stop() {
    queue_.close();
    if (thread_.joinable()) thread_.join();
}

bool EventDispatcher::on_event_thread() { return t_on_event_thread; }

void EventDispatcher::run() {
    t_on_event_thread = true;
    while (std::optional<Event> ev = queue_.pop_wait()) {
        // Every byte defined (REVIEW-002 S8): padding and fields not set for
        // this event type are zero, so a field a future header appends can
        // only ever read 0 from this core.
        dg_event out;
        std::memset(&out, 0, sizeof(out));
        out.struct_size = sizeof(dg_event);
        out.type = ev->type;
        out.account_id = ev->account_id;
        out.call_id = ev->call_id;
        out.reg_state = ev->reg_state;
        out.call_state = ev->call_state;
        out.direction = ev->direction;
        out.media_state = ev->media_state;
        out.sip_status = ev->sip_status;
        out.srtp_active = ev->srtp_active;
        out.dtmf_digit = ev->dtmf_digit;
        out.remote_uri = c_str_or_null(ev->remote_uri);
        out.reason = c_str_or_null(ev->reason);
        out.codec = c_str_or_null(ev->codec);
        out.transfer_state = ev->transfer_state;
        out.audio_state = ev->audio_state;
        out.push_token = c_str_or_null(ev->push_token);
        out.presence_id = ev->presence_id;
        out.presence_state = ev->presence_state;
        out.recording_state = ev->recording_state;
        out.recording_duration_ms = ev->recording_duration_ms;
        out.recording_path = c_str_or_null(ev->recording_path);
        try {
            cb_(&out, user_data_);
        } catch (...) {
            log::error("on_event callback threw an exception; it must not throw");
        }
    }
    t_on_event_thread = false;
}

} // namespace dringg
