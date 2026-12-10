// REVIEW-002 S8: compile-time layout table of every public struct in dringg.h.
//
// Rules (docs/architecture/native-interop.md, "Struct evolution"):
//  1. A struct never ends with implicit (tail) padding: sizeof == the offset
//     just after its last named field. A future field therefore cannot land in
//     bytes that an older core already reported as covered by struct_size.
//  2. Fields are append-only and a new field starts at or after the previous
//     version's sizeof. The table below is the "version 1" baseline (LP64 /
//     LLP64: macOS, Linux, Windows, Android and iOS 64-bit): reordering,
//     resizing or inserting a field changes an offset or a size and fails to
//     compile. Appending a field changes only sizeof: update the size here and
//     add the field's offset, which must be >= the old size.
// Nothing here runs: if this file compiles, the layout holds.
#include <doctest/doctest.h>

#include <dringg/dringg.h>

#include "event_dispatcher.hpp"

#include <chrono>
#include <condition_variable>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <mutex>

namespace {

// sizeof == end of the last named field (no tail padding), on every platform.
#define DG_NO_TAIL_PADDING(S, last)                                                                \
    static_assert(sizeof(S) == offsetof(S, last) + sizeof(S::last), #S " ends with tail padding; " \
                                                                       "add an int32_t reservedN field (S8)")

DG_NO_TAIL_PADDING(dg_event, recording_path);
DG_NO_TAIL_PADDING(dg_engine_config, reserved0);  // CORE-039 (was db_path in version 1)
DG_NO_TAIL_PADDING(dg_account_config, push_prid);  // PUSH-002 (was uuid in version 1)
DG_NO_TAIL_PADDING(dg_call_stats, rtt_usec);
DG_NO_TAIL_PADDING(dg_audio_device, driver);
DG_NO_TAIL_PADDING(dg_saved_account, outbound_proxy);
DG_NO_TAIL_PADDING(dg_history_entry, recording_path);

// ABI enums are int32_t-sized (native-interop.md).
static_assert(sizeof(dg_event_type) == 4 && sizeof(dg_status) == 4 && sizeof(dg_call_state) == 4 &&
                  sizeof(dg_transport) == 4 && sizeof(dg_log_level) == 4,
              "ABI enums must be int32_t-sized");

#define DG_FIELD(S, f, off) static_assert(offsetof(S, f) == (off), "layout of " #S "." #f " changed (S8)")
#define DG_SIZE(S, n) static_assert(sizeof(S) == (n), "sizeof(" #S ") changed: append-only, see the header (S8)")

#if UINTPTR_MAX == 0xFFFFFFFFFFFFFFFFu
// ---- version 1 baseline, 64-bit pointers ----
DG_FIELD(dg_event, struct_size, 0);
DG_FIELD(dg_event, type, 4);
DG_FIELD(dg_event, account_id, 8);
DG_FIELD(dg_event, call_id, 12);
DG_FIELD(dg_event, reg_state, 16);
DG_FIELD(dg_event, call_state, 20);
DG_FIELD(dg_event, direction, 24);
DG_FIELD(dg_event, media_state, 28);
DG_FIELD(dg_event, sip_status, 32);
DG_FIELD(dg_event, srtp_active, 36);
DG_FIELD(dg_event, dtmf_digit, 40);
DG_FIELD(dg_event, remote_uri, 48);
DG_FIELD(dg_event, reason, 56);
DG_FIELD(dg_event, codec, 64);
DG_FIELD(dg_event, transfer_state, 72);
DG_FIELD(dg_event, audio_state, 76);
constexpr std::size_t kV1EventSize = 80;  // version 1 sizeof(dg_event); see PUSH-002 below

DG_FIELD(dg_engine_config, struct_size, 0);
DG_FIELD(dg_engine_config, abi_version, 4);
DG_FIELD(dg_engine_config, user_agent, 8);
DG_FIELD(dg_engine_config, on_event, 16);
DG_FIELD(dg_engine_config, event_user_data, 24);
DG_FIELD(dg_engine_config, on_log, 32);
DG_FIELD(dg_engine_config, log_user_data, 40);
DG_FIELD(dg_engine_config, log_level, 48);
DG_FIELD(dg_engine_config, udp_port, 52);
DG_FIELD(dg_engine_config, tcp_port, 54);
DG_FIELD(dg_engine_config, tls_port, 56);
DG_FIELD(dg_engine_config, enable_tls, 60);
DG_FIELD(dg_engine_config, tls_ca_file, 64);
DG_FIELD(dg_engine_config, stun_server, 72);
DG_FIELD(dg_engine_config, null_audio, 80);
DG_FIELD(dg_engine_config, tls_insecure_skip_verify, 84);
DG_FIELD(dg_engine_config, tls_trust_mode, 88);
DG_FIELD(dg_engine_config, dns_servers, 96);
DG_FIELD(dg_engine_config, db_path, 104);
constexpr std::size_t kV1EngineConfigSize = 112;  // version 1 sizeof(dg_engine_config); see CORE-039 below

DG_FIELD(dg_account_config, struct_size, 0);
DG_FIELD(dg_account_config, display_name, 8);
DG_FIELD(dg_account_config, username, 16);
DG_FIELD(dg_account_config, domain, 24);
DG_FIELD(dg_account_config, auth_username, 32);
DG_FIELD(dg_account_config, password, 40);
DG_FIELD(dg_account_config, outbound_proxy, 48);
DG_FIELD(dg_account_config, transport, 56);
DG_FIELD(dg_account_config, srtp, 60);
DG_FIELD(dg_account_config, reg_expiry_sec, 64);
DG_FIELD(dg_account_config, register_on_add, 68);
DG_FIELD(dg_account_config, srtp_allow_insecure_signaling, 72);
DG_FIELD(dg_account_config, uuid, 80);
constexpr std::size_t kV1AccountConfigSize = 88;  // version 1 sizeof(dg_account_config); see PUSH-002 below

// ---- CORE-039 (additive, DG_ABI_VERSION stays 1), 64-bit pointers ----
// dg_engine_config: audio_session_mode + reserved0 appended at the version 1 sizeof.
static_assert(offsetof(dg_engine_config, audio_session_mode) >= kV1EngineConfigSize,
              "an appended field must start at or after the previous sizeof (S8)");
DG_FIELD(dg_engine_config, audio_session_mode, 112);
DG_FIELD(dg_engine_config, reserved0, 116);
DG_SIZE(dg_engine_config, 120);

// ---- PUSH-002 (additive, DG_ABI_VERSION stays 1), 64-bit pointers ----
// dg_event: push_token appended at the version 1 sizeof.
static_assert(offsetof(dg_event, push_token) >= kV1EventSize,
              "an appended field must start at or after the previous sizeof (S8)");
DG_FIELD(dg_event, push_token, 80);
constexpr std::size_t kPushEventSize = 88;
static_assert(offsetof(dg_event, presence_id) >= kPushEventSize);
DG_FIELD(dg_event, presence_id, 88);
DG_FIELD(dg_event, presence_state, 92);
constexpr std::size_t kPresenceEventSize = 96;
static_assert(offsetof(dg_event, recording_state) >= kPresenceEventSize,
              "an appended field must start at or after the previous sizeof (S8)");
DG_FIELD(dg_event, recording_state, 96);
DG_FIELD(dg_event, recording_duration_ms, 100);
DG_FIELD(dg_event, recording_path, 104);
DG_SIZE(dg_event, 112);
// dg_account_config: push_provider, push_param, push_prid appended at the version 1 sizeof.
static_assert(offsetof(dg_account_config, push_provider) >= kV1AccountConfigSize,
              "an appended field must start at or after the previous sizeof (S8)");
DG_FIELD(dg_account_config, push_provider, 88);
DG_FIELD(dg_account_config, push_param, 96);
DG_FIELD(dg_account_config, push_prid, 104);
DG_SIZE(dg_account_config, 112);
#endif

// CORE-039 enums (values are never renumbered).
static_assert(DG_AUDIO_STATE_WAITING_FOR_SESSION == 5 && DG_AUDIO_SESSION_AUTOMATIC == 0 &&
                  DG_AUDIO_SESSION_APP_CONTROLLED == 1 && sizeof(dg_audio_session_mode) == 4,
              "CORE-039 enum values changed");
// Presence states: RINGING / IN_CALL appended after OFFLINE; existing values never renumbered.
static_assert(DG_PRESENCE_UNKNOWN == 0 && DG_PRESENCE_AVAILABLE == 1 && DG_PRESENCE_BUSY == 2 &&
                  DG_PRESENCE_AWAY == 3 && DG_PRESENCE_OFFLINE == 4 && DG_PRESENCE_RINGING == 5 &&
                  DG_PRESENCE_IN_CALL == 6 && sizeof(dg_presence_state) == 4,
              "dg_presence_state values changed");
static_assert(DG_RECORDING_NONE == 0 && DG_RECORDING_ACTIVE == 1 && DG_RECORDING_STOPPED == 2 &&
                  DG_RECORDING_FAILED == 3 && sizeof(dg_recording_state) == 4 && DG_EVENT_CALL_RECORDING == 10,
              "dg_recording_state or DG_EVENT_CALL_RECORDING values changed");

// Pointer-free structs: the same on every supported platform.
DG_FIELD(dg_call_stats, struct_size, 0);
DG_FIELD(dg_call_stats, duration_ms, 4);
DG_FIELD(dg_call_stats, rx_packets, 8);
DG_FIELD(dg_call_stats, tx_packets, 16);
DG_FIELD(dg_call_stats, rx_lost, 24);
DG_FIELD(dg_call_stats, rx_jitter_usec, 32);
DG_FIELD(dg_call_stats, rtt_usec, 36);
DG_SIZE(dg_call_stats, 40);

DG_FIELD(dg_audio_device, struct_size, 0);
DG_FIELD(dg_audio_device, id, 4);
DG_FIELD(dg_audio_device, input_channels, 8);
DG_FIELD(dg_audio_device, output_channels, 12);
DG_FIELD(dg_audio_device, is_default_input, 16);
DG_FIELD(dg_audio_device, is_default_output, 20);
DG_FIELD(dg_audio_device, name, 24);
DG_FIELD(dg_audio_device, driver, 152);
DG_SIZE(dg_audio_device, 184);

DG_FIELD(dg_saved_account, struct_size, 0);
DG_FIELD(dg_saved_account, transport, 4);
DG_FIELD(dg_saved_account, srtp, 8);
DG_FIELD(dg_saved_account, srtp_allow_insecure_signaling, 12);
DG_FIELD(dg_saved_account, reg_expiry_sec, 16);
DG_FIELD(dg_saved_account, enabled, 20);
DG_FIELD(dg_saved_account, sort_order, 24);
DG_FIELD(dg_saved_account, reserved0, 28);
DG_FIELD(dg_saved_account, created_at, 32);
DG_FIELD(dg_saved_account, updated_at, 40);
DG_FIELD(dg_saved_account, uuid, 48);
DG_FIELD(dg_saved_account, display_name, 88);
DG_FIELD(dg_saved_account, username, 216);
DG_FIELD(dg_saved_account, domain, 344);
DG_FIELD(dg_saved_account, auth_username, 600);
DG_FIELD(dg_saved_account, outbound_proxy, 728);
DG_SIZE(dg_saved_account, 984);

DG_FIELD(dg_history_entry, struct_size, 0);
DG_FIELD(dg_history_entry, direction, 4);
DG_FIELD(dg_history_entry, answered, 8);
DG_FIELD(dg_history_entry, missed, 12);
DG_FIELD(dg_history_entry, srtp, 16);
DG_FIELD(dg_history_entry, end_sip_status, 20);
DG_FIELD(dg_history_entry, id, 24);
DG_FIELD(dg_history_entry, started_at, 32);
DG_FIELD(dg_history_entry, answered_at, 40);
DG_FIELD(dg_history_entry, ended_at, 48);
DG_FIELD(dg_history_entry, duration_ms, 56);
DG_FIELD(dg_history_entry, remote_uri, 64);
DG_FIELD(dg_history_entry, remote_display, 320);
DG_FIELD(dg_history_entry, account_uuid, 448);
DG_FIELD(dg_history_entry, account_label, 488);
DG_FIELD(dg_history_entry, end_reason, 744);
DG_FIELD(dg_history_entry, codec, 872);
constexpr std::size_t kV1HistoryEntrySize = 904;
static_assert(offsetof(dg_history_entry, recording_status) >= kV1HistoryEntrySize,
              "an appended field must start at or after the previous sizeof (S8)");
DG_FIELD(dg_history_entry, recording_status, 904);
DG_FIELD(dg_history_entry, reserved0, 908);
DG_FIELD(dg_history_entry, recording_duration_ms, 912);
DG_FIELD(dg_history_entry, recording_path, 920);
DG_SIZE(dg_history_entry, 1432);

} // namespace

// The struct the core hands to on_event has every byte defined: fields not
// listed for an event and all padding are zero (event_dispatcher.cpp), so a
// future field read by newer code from an older core's event can only be 0.
TEST_CASE("abi layout: the version 1 baseline compiles (static_asserts in this file)") {
    CHECK(sizeof(dg_event) == offsetof(dg_event, recording_path) + sizeof(const char*));
    CHECK(sizeof(dg_account_config) == offsetof(dg_account_config, push_prid) + sizeof(const char*));
    CHECK(sizeof(dg_history_entry) == offsetof(dg_history_entry, recording_path) + sizeof(dg_history_entry::recording_path));
}

namespace {
struct RawEvent {
    std::mutex mutex;
    std::condition_variable cv;
    bool seen = false;
    unsigned char bytes[sizeof(dg_event)] = {};

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<RawEvent*>(user_data);
        std::lock_guard<std::mutex> lock(self->mutex);
        std::memcpy(self->bytes, ev, sizeof(dg_event));
        self->seen = true;
        self->cv.notify_all();
    }
};
} // namespace

TEST_CASE("abi layout: delivered dg_event has zero padding and zero unused fields") {
    RawEvent raw;
    dringg::EventDispatcher dispatcher(&RawEvent::callback, &raw);
    dispatcher.start();
    dringg::Event ev;
    ev.type = DG_EVENT_DTMF;
    ev.call_id = 7;
    ev.dtmf_digit = '5';
    REQUIRE(dispatcher.post(std::move(ev)));
    {
        std::unique_lock<std::mutex> lock(raw.mutex);
        REQUIRE(raw.cv.wait_for(lock, std::chrono::seconds(5), [&] { return raw.seen; }));
    }
    dispatcher.stop();
    dg_event expected;
    std::memset(&expected, 0, sizeof(expected));
    expected.struct_size = sizeof(dg_event);
    expected.type = DG_EVENT_DTMF;
    expected.call_id = 7;
    expected.dtmf_digit = '5';
    CHECK(std::memcmp(raw.bytes, &expected, sizeof(dg_event)) == 0);
}
