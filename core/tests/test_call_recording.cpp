// Local PJSIP WAV call recording unit tests (null_audio = 1 loopback calls).
// Verifies path validation, start/mute/hold/resume/stop WAV finalization,
// RIFF/WAVE mono 16-bit PCM header integrity, terminal recording event ordering
// before DG_CALL_ENDED on hangup and shutdown, and call_history persistence.
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "call_manager.hpp"

#include <chrono>
#include <cstdint>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <string>
#include <thread>
#include <vector>

#ifndef _WIN32
#include <sys/stat.h>
#endif

namespace {

using namespace std::chrono_literals;

uint16_t read_u16_le(const std::vector<uint8_t>& buf, size_t off) {
    return static_cast<uint16_t>(buf[off]) | (static_cast<uint16_t>(buf[off + 1]) << 8);
}

uint32_t read_u32_le(const std::vector<uint8_t>& buf, size_t off) {
    return static_cast<uint32_t>(buf[off]) | (static_cast<uint32_t>(buf[off + 1]) << 8) |
           (static_cast<uint32_t>(buf[off + 2]) << 16) | (static_cast<uint32_t>(buf[off + 3]) << 24);
}

// Validates that `path` is a finalized, non-empty mono 16-bit PCM RIFF/WAVE file
// whose RIFF chunk size and data chunk size match the actual file length.
void check_valid_pcm_wav(const std::string& path) {
    std::ifstream f(path, std::ios::binary);
    REQUIRE(f.is_open());
    const std::vector<uint8_t> bytes((std::istreambuf_iterator<char>(f)), std::istreambuf_iterator<char>());
    REQUIRE(bytes.size() > 44);
    CHECK(std::memcmp(bytes.data() + 0, "RIFF", 4) == 0);
    const uint32_t riff_size = read_u32_le(bytes, 4);
    CHECK(riff_size + 8 == bytes.size());
    CHECK(std::memcmp(bytes.data() + 8, "WAVE", 4) == 0);
    CHECK(std::memcmp(bytes.data() + 12, "fmt ", 4) == 0);
    const uint32_t fmt_size = read_u32_le(bytes, 16);
    CHECK(fmt_size >= 16);
    const uint16_t audio_format = read_u16_le(bytes, 20);
    const uint16_t num_channels = read_u16_le(bytes, 22);
    const uint32_t sample_rate = read_u32_le(bytes, 24);
    const uint16_t bits_per_sample = read_u16_le(bytes, 34);
    CHECK(audio_format == 1);      // PCM
    CHECK(num_channels == 1);      // mono
    CHECK(sample_rate >= 8000);    // conference bridge clock rate
    CHECK(bits_per_sample == 16);  // 16-bit PCM

    // Locate the "data" subchunk after fmt.
    size_t pos = 20 + fmt_size;
    bool found_data = false;
    uint32_t data_size = 0;
    while (pos + 8 <= bytes.size()) {
        const uint32_t chunk_size = read_u32_le(bytes, pos + 4);
        if (std::memcmp(bytes.data() + pos, "data", 4) == 0) {
            found_data = true;
            data_size = chunk_size;
            break;
        }
        pos += 8 + chunk_size + (chunk_size & 1u);
    }
    REQUIRE(found_data);
    CHECK(data_size > 0);
    CHECK(pos + 8 + data_size <= bytes.size());
}

struct LoopbackEngine {
    dgtest::TempDir dir;
    dgtest::EventLog log;
    dg_engine* h = nullptr;
    uint16_t udp_port = 0;
    dg_account_id acc = 0;

    explicit LoopbackEngine(bool with_storage = false) {
        udp_port = dgtest::reserve_udp_port();
        dg_engine_config c = dgtest::base_config(&dgtest::EventLog::callback, &log);
        c.udp_port = udp_port;
        std::string db_path;
        if (with_storage) {
            db_path = dir.path + "/dringg.db";
            c.db_path = db_path.c_str();
        }
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        const std::string domain = "127.0.0.1:" + std::to_string(udp_port);
        dg_account_config a = dgtest::account_config("alice", domain.c_str());
        a.transport = DG_TRANSPORT_UDP;
        REQUIRE(dg_account_add(h, &a, &acc) == DG_OK);
    }

    ~LoopbackEngine() { destroy(); }

    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    // Places a self-call over loopback UDP and answers it; returns {outgoing, incoming}.
    std::pair<dg_call_id, dg_call_id> make_active_call() {
        const size_t start = log.size();
        const std::string target = "sip:bob@127.0.0.1:" + std::to_string(udp_port);
        dg_call_id out = 0;
        REQUIRE(dg_call_make(h, acc, target.c_str(), &out) == DG_OK);
        dgtest::AnyEvent inc_ev;
        REQUIRE(log.wait_for(
            [](const dgtest::AnyEvent& ev) {
                return ev.type == DG_EVENT_CALL_STATE && ev.call_state == DG_CALL_INCOMING;
            },
            &inc_ev, start));
        const dg_call_id inc = inc_ev.call_id;
        REQUIRE(dg_call_answer(h, inc) == DG_OK);
        REQUIRE(log.wait_call_state(out, DG_CALL_ACTIVE));
        REQUIRE(log.wait_call_state(inc, DG_CALL_ACTIVE));
        REQUIRE(log.wait_media(out, DG_MEDIA_ACTIVE));
        REQUIRE(log.wait_media(inc, DG_MEDIA_ACTIVE));
        return {out, inc};
    }
};

} // namespace

TEST_CASE("recording: path validation rejects empty, traversal, control chars, bad extension, missing parent") {
    dgtest::TempDir dir;
    CHECK(dringg::validate_recording_path(nullptr) == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path("") == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path(".wav") == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path((dir.path + "/call.mp3").c_str()) == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path((dir.path + "/../escape.wav").c_str()) == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path((dir.path + "/bad\nname.wav").c_str()) == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path((dir.path + "/missing_sub/call.wav").c_str()) == DG_ERR_STORAGE);
    const std::string too_long = dir.path + "/" + std::string(512, 'a') + ".wav";
    CHECK(dringg::validate_recording_path(too_long.c_str()) == DG_ERR_INVALID_ARG);
    CHECK(dringg::validate_recording_path((dir.path + "/ok.wav").c_str()) == DG_OK);
    CHECK(dringg::validate_recording_path((dir.path + "/OK.WAV").c_str()) == DG_OK);
}

TEST_CASE("recording: start, mute, hold, resume, stop produces finalized 16-bit PCM WAV") {
    LoopbackEngine e;
    const auto [out, inc] = e.make_active_call();
    const std::string wav_path = e.dir.path + "/call_lifecycle.wav";

    // In a self-call, `out` holds audio focus after confirmation; ensure `out` is ACTIVE.
    const dg_call_id target = out;
    (void)inc;

    // Initial state is NONE.
    dg_recording_state st = DG_RECORDING_ACTIVE;
    uint32_t dur = 999;
    REQUIRE(dg_call_get_recording_state(e.h, target, &st, &dur) == DG_OK);
    CHECK(st == DG_RECORDING_NONE);
    CHECK(dur == 0);
    CHECK(dg_call_stop_recording(e.h, target) == DG_ERR_INVALID_STATE);

    const size_t before_start = e.log.size();
    REQUIRE(dg_call_start_recording(e.h, target, wav_path.c_str()) == DG_OK);
    // Starting twice on the same call returns ALREADY_EXISTS.
    CHECK(dg_call_start_recording(e.h, target, wav_path.c_str()) == DG_ERR_ALREADY_EXISTS);

    dgtest::AnyEvent active_ev;
    REQUIRE(e.log.wait_for(
        [target](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_CALL_RECORDING && ev.call_id == target &&
                   ev.recording_state == DG_RECORDING_ACTIVE;
        },
        &active_ev, before_start));
    CHECK(active_ev.recording_path == wav_path);

#ifndef _WIN32
    struct stat sb {};
    REQUIRE(::stat(wav_path.c_str(), &sb) == 0);
    CHECK((sb.st_mode & 0777) == 0600);
#endif

    // Let frames flow through the conference bridge.
    std::this_thread::sleep_for(120ms);

    // Mute and unmute while recording.
    REQUIRE(dg_call_set_mute(e.h, target, 1) == DG_OK);
    std::this_thread::sleep_for(60ms);
    REQUIRE(dg_call_set_mute(e.h, target, 0) == DG_OK);
    std::this_thread::sleep_for(60ms);

    // Hold and resume while recording.
    const size_t before_hold = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, target, 1) == DG_OK);
    REQUIRE(e.log.wait_media(target, DG_MEDIA_LOCAL_HOLD, before_hold));
    std::this_thread::sleep_for(60ms);
    const size_t before_resume = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, target, 0) == DG_OK);
    REQUIRE(e.log.wait_for(
        [target](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_CALL_MEDIA && ev.call_id == target &&
                   (ev.media_state == DG_MEDIA_ACTIVE || ev.media_state == DG_MEDIA_REMOTE_HOLD);
        },
        nullptr, before_resume));
    std::this_thread::sleep_for(120ms);

    REQUIRE(dg_call_get_recording_state(e.h, target, &st, &dur) == DG_OK);
    CHECK(st == DG_RECORDING_ACTIVE);
    CHECK(dur > 0);

    const size_t before_stop = e.log.size();
    REQUIRE(dg_call_stop_recording(e.h, target) == DG_OK);
    dgtest::AnyEvent stopped_ev;
    REQUIRE(e.log.wait_for(
        [target](const dgtest::AnyEvent& ev) {
            return ev.type == DG_EVENT_CALL_RECORDING && ev.call_id == target &&
                   ev.recording_state == DG_RECORDING_STOPPED;
        },
        &stopped_ev, before_stop));
    CHECK(stopped_ev.recording_path == wav_path);
    CHECK(stopped_ev.recording_duration_ms > 0);

    REQUIRE(dg_call_get_recording_state(e.h, target, &st, &dur) == DG_OK);
    CHECK(st == DG_RECORDING_STOPPED);
    CHECK(dur == stopped_ev.recording_duration_ms);

    check_valid_pcm_wav(wav_path);

    CHECK(dg_call_hangup(e.h, target, 0) == DG_OK);
    REQUIRE(e.log.wait_call_state(target, DG_CALL_ENDED));
    REQUIRE(e.log.wait_call_state(inc, DG_CALL_ENDED));
}

TEST_CASE("recording: hangup mid-recording finalizes WAV, emits terminal event before ENDED, and persists history") {
    LoopbackEngine e(/*with_storage=*/true);
    const auto [out, inc] = e.make_active_call();
    const std::string wav_path = e.dir.path + "/hangup_recording.wav";

    REQUIRE(dg_call_start_recording(e.h, inc, wav_path.c_str()) == DG_OK);
    std::this_thread::sleep_for(150ms);

    const size_t before_hangup = e.log.size();
    REQUIRE(dg_call_hangup(e.h, inc, 0) == DG_OK);
    REQUIRE(e.log.wait_call_state(inc, DG_CALL_ENDED));
    REQUIRE(e.log.wait_call_state(out, DG_CALL_ENDED));
    REQUIRE(e.log.wait_for(
        [](const dgtest::AnyEvent& ev) { return ev.type == DG_EVENT_HISTORY_CHANGED; }, nullptr, before_hangup));

    // Verify terminal DG_EVENT_CALL_RECORDING arrived strictly BEFORE DG_CALL_ENDED for `inc`.
    const auto events = e.log.snapshot();
    int rec_stopped_idx = -1;
    int call_ended_idx = -1;
    for (size_t i = 0; i < events.size(); ++i) {
        if (events[i].call_id != inc) continue;
        if (events[i].type == DG_EVENT_CALL_RECORDING && events[i].recording_state == DG_RECORDING_STOPPED) {
            rec_stopped_idx = static_cast<int>(i);
        }
        if (events[i].type == DG_EVENT_CALL_STATE && events[i].call_state == DG_CALL_ENDED) {
            call_ended_idx = static_cast<int>(i);
        }
    }
    REQUIRE(rec_stopped_idx >= 0);
    REQUIRE(call_ended_idx >= 0);
    CHECK(rec_stopped_idx < call_ended_idx);

    check_valid_pcm_wav(wav_path);

    // Verify call_history persisted the recording metadata.
    uint32_t count = 0;
    REQUIRE(dg_history_count(e.h, &count) == DG_OK);
    REQUIRE(count >= 1);
    bool found_in_history = false;
    for (uint32_t i = 0; i < count; ++i) {
        dg_history_entry entry{};
        entry.struct_size = sizeof(entry);
        REQUIRE(dg_history_get(e.h, i, &entry) == DG_OK);
        if (std::string(entry.recording_path) == wav_path) {
            found_in_history = true;
            CHECK(entry.recording_status == DG_RECORDING_STOPPED);
            CHECK(entry.recording_duration_ms > 0);
        }
    }
    CHECK(found_in_history);
}

TEST_CASE("recording: engine shutdown mid-recording finalizes valid WAV without crashing") {
    dgtest::TempDir dir;
    const std::string wav_path = dir.path + "/shutdown_recording.wav";
    {
        LoopbackEngine e;
        const auto [out, inc] = e.make_active_call();
        (void)out;
        REQUIRE(dg_call_start_recording(e.h, inc, wav_path.c_str()) == DG_OK);
        std::this_thread::sleep_for(150ms);
        // Destroy engine directly without stopping recording or hanging up first.
        e.destroy();
    }
    check_valid_pcm_wav(wav_path);
}
