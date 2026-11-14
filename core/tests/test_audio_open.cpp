// CORE-038: the sound device is opened off the engine thread.
//
// No real device is ever touched: every engine here runs with null_audio = 0,
// but before the first call each test replaces PJMEDIA's audio drivers by a
// fake one (fake::factory_create) and REQUIREs that only its devices are left,
// so neither PJSUA nor the core could open a microphone. The fake driver's
// create_stream() can wait (a slow open, e.g. the macOS microphone permission
// prompt), block until released, or fail; its streams clock like a device
// (a thread delivering a frame every ptime).
//
// Against the pre-CORE-038 core, "a slow open does not stall ..." fails at its
// first assertion: dg_call_make itself took the full open time (PJSUA opened the
// device inside pjsua_call_make_call on the engine thread).
#include <doctest/doctest.h>

#include "test_support.hpp"

#include "audio_open.hpp"
#include "call_manager.hpp"
#include "engine.hpp"

#include <pjmedia-audiodev/audiodev_imp.h>
#include <pjsua2.hpp>
// After pjsua2.hpp (needs pjsua.h): PJSUA's own sound-device state.
#include <pjsua-lib/pjsua_internal.h>

#if !defined(_WIN32)

#include <atomic>
#include <chrono>
#include <condition_variable>
#include <cstddef>
#include <cstring>
#include <functional>
#include <mutex>
#include <optional>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;
using Clock = std::chrono::steady_clock;

// ---- fake PJMEDIA audio driver --------------------------------------------------

namespace fake {

constexpr const char* kDriver = "dg-fake";
constexpr unsigned kDevices = 2;

struct Control {
    std::mutex mutex;
    std::condition_variable cv;
    int delay_ms = 0;                  // the first create_stream() after reset() waits this long ...
    bool block = false;                // ... or until release()
    bool released = false;
    bool waited = false;
    pj_status_t result = PJ_SUCCESS;   // what create_stream() returns after the wait
    std::atomic<int> creates{0};
    std::atomic<bool> in_create{false};
    std::atomic<int> live_streams{0};
    std::atomic<long> frames{0};       // play callbacks of all streams

    void reset(int delay, pj_status_t res = PJ_SUCCESS, bool blk = false) {
        std::lock_guard<std::mutex> lock(mutex);
        delay_ms = delay;
        result = res;
        block = blk;
        released = false;
        waited = false;
        creates = 0;
    }
    void set_result(pj_status_t res) {
        std::lock_guard<std::mutex> lock(mutex);
        result = res;
    }
    void release() {
        {
            std::lock_guard<std::mutex> lock(mutex);
            released = true;
        }
        cv.notify_all();
    }
};

Control g;

struct Stream {
    pjmedia_aud_param param{};
    pjmedia_aud_rec_cb rec_cb = nullptr;
    pjmedia_aud_play_cb play_cb = nullptr;
    void* user_data = nullptr;
    std::thread pump;
    std::atomic<bool> running{false};

    void run() {
        pj_thread_desc desc;
        pj_bzero(desc, sizeof(desc));
        pj_thread_t* self = nullptr;
        pj_thread_register("fake-audio", desc, &self);
        const unsigned spf = param.samples_per_frame;
        const auto ptime = std::chrono::microseconds(1000000ull * spf / (param.clock_rate * param.channel_count));
        std::vector<pj_int16_t> buf(spf);
        pj_uint64_t ts = 0;
        auto next = Clock::now();
        while (running.load()) {
            pjmedia_frame f{};
            f.type = PJMEDIA_FRAME_TYPE_AUDIO;
            f.buf = buf.data();
            f.size = spf * sizeof(pj_int16_t);
            f.timestamp.u64 = ts;
            play_cb(user_data, &f);
            g.frames.fetch_add(1);
            std::fill(buf.begin(), buf.end(), pj_int16_t{0});
            f.type = PJMEDIA_FRAME_TYPE_AUDIO;
            f.buf = buf.data();
            f.size = spf * sizeof(pj_int16_t);
            rec_cb(user_data, &f);
            ts += spf;
            next += ptime;
            std::this_thread::sleep_until(next);
        }
    }
};

// Standard layout: PJMEDIA casts between the two.
struct StreamHandle {
    pjmedia_aud_stream base;
    Stream* impl;
};

Stream* impl_of(pjmedia_aud_stream* s) { return reinterpret_cast<StreamHandle*>(s)->impl; }

pj_status_t s_get_param(pjmedia_aud_stream* s, pjmedia_aud_param* p) {
    *p = impl_of(s)->param;
    return PJ_SUCCESS;
}
pj_status_t s_get_cap(pjmedia_aud_stream*, pjmedia_aud_dev_cap, void*) { return PJMEDIA_EAUD_INVCAP; }
pj_status_t s_set_cap(pjmedia_aud_stream*, pjmedia_aud_dev_cap, const void*) { return PJMEDIA_EAUD_INVCAP; }
pj_status_t s_start(pjmedia_aud_stream* s) {
    Stream* st = impl_of(s);
    if (st->running.exchange(true)) return PJ_SUCCESS;
    st->pump = std::thread([st] { st->run(); });
    return PJ_SUCCESS;
}
pj_status_t s_stop(pjmedia_aud_stream* s) {
    Stream* st = impl_of(s);
    st->running = false;
    if (st->pump.joinable()) st->pump.join();
    return PJ_SUCCESS;
}
pj_status_t s_destroy(pjmedia_aud_stream* s) {
    s_stop(s);
    delete impl_of(s);
    delete reinterpret_cast<StreamHandle*>(s);
    g.live_streams.fetch_sub(1);
    return PJ_SUCCESS;
}
pjmedia_aud_stream_op g_stream_op = {&s_get_param, &s_get_cap, &s_set_cap, &s_start, &s_stop, &s_destroy};

pj_status_t f_init(pjmedia_aud_dev_factory*) { return PJ_SUCCESS; }
pj_status_t f_destroy(pjmedia_aud_dev_factory* f) {
    delete f;
    return PJ_SUCCESS;
}
unsigned f_count(pjmedia_aud_dev_factory*) { return kDevices; }
pj_status_t f_info(pjmedia_aud_dev_factory*, unsigned index, pjmedia_aud_dev_info* info) {
    if (index >= kDevices) return PJMEDIA_EAUD_INVDEV;
    pj_bzero(info, sizeof(*info));
    pj_ansi_strxcpy(info->name, index == 0 ? "Fake Device A" : "Fake Device B", sizeof(info->name));
    pj_ansi_strxcpy(info->driver, kDriver, sizeof(info->driver));
    info->input_count = 1;
    info->output_count = 1;
    info->default_samples_per_sec = 16000;
    return PJ_SUCCESS;
}
pj_status_t f_default_param(pjmedia_aud_dev_factory*, unsigned index, pjmedia_aud_param* p) {
    if (index >= kDevices) return PJMEDIA_EAUD_INVDEV;
    pj_bzero(p, sizeof(*p));
    p->dir = PJMEDIA_DIR_CAPTURE_PLAYBACK;
    p->rec_id = static_cast<int>(index);
    p->play_id = static_cast<int>(index);
    p->clock_rate = 16000;
    p->channel_count = 1;
    p->samples_per_frame = 320;
    p->bits_per_sample = 16;
    return PJ_SUCCESS;
}
pj_status_t f_create_stream(pjmedia_aud_dev_factory*, const pjmedia_aud_param* param, pjmedia_aud_rec_cb rec_cb,
                            pjmedia_aud_play_cb play_cb, void* user_data, pjmedia_aud_stream** out) {
    g.creates.fetch_add(1);
    pj_status_t result;
    {
        std::unique_lock<std::mutex> lock(g.mutex);
        if (!g.waited) {
            g.waited = true;
            g.in_create = true;
            if (g.block) {
                g.cv.wait(lock, [] { return g.released; });
            } else {
                g.cv.wait_for(lock, std::chrono::milliseconds(g.delay_ms), [] { return g.released; });
            }
            g.in_create = false;
        }
        result = g.result;
    }
    if (result != PJ_SUCCESS) return result;
    auto* st = new Stream;
    st->param = *param;
    st->rec_cb = rec_cb;
    st->play_cb = play_cb;
    st->user_data = user_data;
    auto* h = new StreamHandle{};
    h->base.op = &g_stream_op;
    h->impl = st;
    g.live_streams.fetch_add(1);
    *out = &h->base;
    return PJ_SUCCESS;
}
pj_status_t f_refresh(pjmedia_aud_dev_factory*) { return PJ_SUCCESS; }
pjmedia_aud_dev_factory_op g_factory_op = {&f_init,          &f_destroy,       &f_count,  &f_info,
                                           &f_default_param, &f_create_stream, &f_refresh};

pjmedia_aud_dev_factory* factory_create(pj_pool_factory*) {
    auto* f = new pjmedia_aud_dev_factory{};
    f->op = &g_factory_op;
    return f;
}

} // namespace fake

// ---- engine with the fake driver ---------------------------------------------------

struct AudioStateEvent {
    size_t index = 0;
    int32_t state = 0;
    std::string reason;
};

struct AudioLog : dgtest::EventLog {
    std::vector<AudioStateEvent> audio;  // guarded by EventLog::mutex

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<AudioLog*>(user_data);
        if (ev->type == DG_EVENT_AUDIO_STATE) {
            CHECK(ev->struct_size >= offsetof(dg_event, audio_state) + sizeof(ev->audio_state));
            std::lock_guard<std::mutex> lock(self->mutex);
            self->audio.push_back({self->events.size(), ev->audio_state, ev->reason ? ev->reason : ""});
        }
        EventLog::callback(ev, static_cast<EventLog*>(self));
    }

    std::vector<int32_t> states() {
        std::lock_guard<std::mutex> lock(mutex);
        std::vector<int32_t> out;
        for (const auto& a : audio) out.push_back(a.state);
        return out;
    }

    bool wait_audio(int32_t state, AudioStateEvent* found = nullptr, size_t from = 0,
                    std::chrono::milliseconds timeout = 10s) {
        std::unique_lock<std::mutex> lock(mutex);
        return cv.wait_for(lock, timeout, [&] {
            for (const auto& a : audio) {
                if (a.index >= from && a.state == state) {
                    if (found) *found = a;
                    return true;
                }
            }
            return false;
        });
    }
};

template <class Fn>
std::chrono::milliseconds timed(Fn&& fn) {
    const auto t0 = Clock::now();
    fn();
    return std::chrono::duration_cast<std::chrono::milliseconds>(Clock::now() - t0);
}

struct SoundState {
    bool pjsua_null_clock = false;  // PJSUA's null device drives bridge port 0
    bool pjsua_no_device = false;   // PJSUA was told "no device" (ours drives port 0)
};

struct FakeAudioEngine {
    AudioLog log;
    dg_engine* h = nullptr;

    explicit FakeAudioEngine(int null_audio = 0, int32_t session_mode = DG_AUDIO_SESSION_AUTOMATIC) {
        dg_engine_config c = dgtest::base_config(&AudioLog::callback, &log);
        c.null_audio = null_audio;
        c.audio_session_mode = session_mode;
        c.udp_port = dgtest::reserve_udp_port();
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        if (null_audio) return;
        // Replace every PJMEDIA driver by the fake one, then make sure nothing else is left.
        REQUIRE(h->impl.run_on_engine([]() -> dg_status {
            pjmedia_aud_subsys* sys = pjmedia_get_aud_subsys();
            std::vector<pjmedia_aud_dev_factory_create_func_ptr> others;
            for (unsigned i = 0; i < sys->drv_cnt; ++i) {
                if (sys->drv[i].create && sys->drv[i].create != &fake::factory_create) others.push_back(sys->drv[i].create);
            }
            for (auto create : others) pjmedia_aud_unregister_factory(create);
            return pjmedia_aud_register_factory(&fake::factory_create) == PJ_SUCCESS ? DG_OK : DG_ERR_MEDIA;
        }) == DG_OK);
        REQUIRE(dg_audio_refresh_devices(h) == DG_OK);
        uint32_t count = 0;
        REQUIRE(dg_audio_device_count(h, &count) == DG_OK);
        REQUIRE(count == fake::kDevices);
        for (uint32_t i = 0; i < count; ++i) {
            dg_audio_device d{};
            d.struct_size = sizeof(d);
            REQUIRE(dg_audio_device_get(h, i, &d) == DG_OK);
            REQUIRE(std::string(d.driver) == fake::kDriver);  // no real device can be opened
        }
    }
    ~FakeAudioEngine() { destroy(); }
    void destroy() {
        if (!h) return;
        CHECK(dg_engine_destroy(h) == DG_OK);
        h = nullptr;
    }

    dg_account_id account(uint16_t peer_port) {
        const std::string domain = "127.0.0.1:" + std::to_string(peer_port);
        dg_account_config a = dgtest::account_config("tester", domain.c_str());
        a.register_on_add = 0;
        dg_account_id id = 0;
        REQUIRE(dg_account_add(h, &a, &id) == DG_OK);
        return id;
    }

    SoundState sound_state() {
        SoundState s;
        REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
            s.pjsua_null_clock = pjsua_get_var()->null_snd != nullptr;
            s.pjsua_no_device = pjsua_get_var()->no_snd != PJ_FALSE;
            return DG_OK;
        }) == DG_OK);
        return s;
    }

    std::optional<dringg::CallManager::DeviceLink> device_link(dg_call_id id) {
        dringg::CallManager::DeviceLink link;
        bool found = false;
        REQUIRE(h->impl.run_on_engine([&]() -> dg_status {
            found = h->impl.calls()->device_link(id, link);
            return DG_OK;
        }) == DG_OK);
        if (!found) return std::nullopt;
        return link;
    }

    bool wait_linked(dg_call_id id, std::chrono::milliseconds timeout = 3000ms) {
        const auto deadline = Clock::now() + timeout;
        for (;;) {
            const auto l = device_link(id);
            if (l && l->to_speaker && l->from_mic) return true;
            if (Clock::now() >= deadline) return false;
            std::this_thread::sleep_for(20ms);
        }
    }

    uint64_t tx_packets(dg_call_id id) {
        dg_call_stats st{};
        st.struct_size = sizeof(st);
        if (dg_call_get_stats(h, id, &st) != DG_OK) return 0;
        return st.tx_packets;
    }

    // tx_packets grows within `timeout` (the conference bridge is clocked).
    bool rtp_advances(dg_call_id id, std::chrono::milliseconds timeout = 2000ms) {
        const uint64_t before = tx_packets(id);
        const auto deadline = Clock::now() + timeout;
        while (Clock::now() < deadline) {
            std::this_thread::sleep_for(100ms);
            if (tx_packets(id) > before) return true;
        }
        return false;
    }
};

struct ShutdownWaitOverride {
    explicit ShutdownWaitOverride(std::chrono::milliseconds wait) {
        dringg::SoundDevice::set_shutdown_wait_for_testing(wait);
    }
    ~ShutdownWaitOverride() { dringg::SoundDevice::set_shutdown_wait_for_testing(std::nullopt); }
};

bool wait_until(const std::function<bool()>& pred, std::chrono::milliseconds timeout) {
    const auto deadline = Clock::now() + timeout;
    while (!pred()) {
        if (Clock::now() >= deadline) return false;
        std::this_thread::sleep_for(20ms);
    }
    return true;
}

} // namespace

TEST_CASE("sound device: a slow open (3 s) does not stall the engine thread, the device attaches when ready") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(3000);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e;
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);

    const auto t0 = Clock::now();
    dg_call_id id = 0;
    const auto make_time = timed([&] { REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK); });
    CHECK(make_time < 1000ms);  // before CORE-038: >= 3000 ms (the open ran inside dg_call_make)
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPENING));

    // SIP goes on while the open is blocked: answered, ACKed, media up.
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE, nullptr, 2500ms));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE, 0, nullptr, 2500ms));
    CHECK(fake::g.in_create.load());  // still inside the device open
    // Other API calls return at once.
    uint32_t count = 0;
    CHECK(timed([&] { CHECK(dg_audio_device_count(e.h, &count) == DG_OK); }) < 500ms);
    CHECK(timed([&] { CHECK(dg_call_set_mute(e.h, id, 0) == DG_OK); }) < 500ms);
    CHECK(timed([&] { CHECK(dg_audio_refresh_devices(e.h) == DG_OK); }) < 500ms);  // deferred, not blocking
    // RTP flows on PJSUA's null clock meanwhile; the call is linked to bridge port 0.
    CHECK(e.rtp_advances(id));
    CHECK(e.wait_linked(id));
    const SoundState during = e.sound_state();
    CHECK(during.pjsua_null_clock);
    CHECK(fake::g.in_create.load());  // all of the above happened during the open
    CHECK(Clock::now() - t0 < 3000ms);

    // The open returns: the device takes over bridge port 0.
    AudioStateEvent open;
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN, &open, 0, 6000ms));
    CHECK(Clock::now() - t0 >= 2900ms);
    CHECK(e.wait_linked(id));
    const SoundState after = e.sound_state();
    CHECK_FALSE(after.pjsua_null_clock);
    CHECK(after.pjsua_no_device);
    const long frames = fake::g.frames.load();
    CHECK(wait_until([&] { return fake::g.frames.load() > frames + 10; }, 2000ms));  // the device clocks
    CHECK(e.rtp_advances(id));
    CHECK(e.log.states() == std::vector<int32_t>{DG_AUDIO_STATE_OPENING, DG_AUDIO_STATE_OPEN});
    CHECK(fake::g.creates.load() == 1);

    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    // No call left: the device is closed after the idle time.
    CHECK(e.log.wait_audio(DG_AUDIO_STATE_CLOSED, nullptr, open.index, 3000ms));
    CHECK(wait_until([] { return fake::g.live_streams.load() == 0; }, 2000ms));
    CHECK(e.sound_state().pjsua_null_clock);
    CHECK(timed([&] { e.destroy(); }) < 3000ms);
    CHECK(fake::g.live_streams.load() == 0);
}

TEST_CASE("sound device: a failed open is reported, the call continues without audio, the next call retries") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(500, PJMEDIA_EAUD_SYSERR);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e;
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);

    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    AudioStateEvent failed;
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_FAILED, &failed, 0, 5000ms));
    CHECK(failed.reason.find("opening the sound device failed") != std::string::npos);
    CHECK(e.log.states() == std::vector<int32_t>{DG_AUDIO_STATE_OPENING, DG_AUDIO_STATE_FAILED});
    // Every clock rate was tried (16000, 44100, 48000, 32000, 8000), then the core gave up.
    CHECK(fake::g.creates.load() == 5);
    CHECK(fake::g.live_streams.load() == 0);
    // The call is unaffected: still active, media flowing on the null clock, linked to port 0.
    CHECK(e.rtp_advances(id));
    CHECK(e.wait_linked(id));
    CHECK(e.sound_state().pjsua_null_clock);
    CHECK(e.log.for_call(id).back().call_state != DG_CALL_ENDED);

    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);

    // The next call tries again, and this time the device opens.
    std::this_thread::sleep_for(1500ms);  // idle: the failed device state is dropped
    fake::g.reset(0);
    const uint16_t peer2 = dgtest::reserve_udp_port();
    dgtest::Sipp uas2(dgtest::scenario("uas_answer.xml"), peer2, {});
    const std::string dest2 = "sip:uas@127.0.0.1:" + std::to_string(peer2);
    const size_t mark = e.log.size();
    dg_call_id id2 = 0;
    REQUIRE(dg_call_make(e.h, acc, dest2.c_str(), &id2) == DG_OK);
    CHECK(e.log.wait_audio(DG_AUDIO_STATE_OPENING, nullptr, mark));
    CHECK(e.log.wait_audio(DG_AUDIO_STATE_OPEN, nullptr, mark));
    REQUIRE(e.log.wait_call_state(id2, DG_CALL_ACTIVE));
    CHECK(e.wait_linked(id2));
    CHECK_FALSE(e.sound_state().pjsua_null_clock);
    CHECK(dg_call_hangup(e.h, id2, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id2, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas2);
    e.destroy();
    CHECK(fake::g.live_streams.load() == 0);
}

TEST_CASE("sound device: selecting other devices during a call reopens off the engine thread, links stay") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(0);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e;
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN));
    CHECK(e.wait_linked(id));

    // Device B, with a slow open: the API call returns at once.
    fake::g.reset(1000);
    const size_t mark = e.log.size();
    CHECK(timed([&] { CHECK(dg_audio_set_devices(e.h, 1, 1) == DG_OK); }) < 500ms);
    CHECK(e.log.wait_audio(DG_AUDIO_STATE_OPENING, nullptr, mark));
    CHECK(e.sound_state().pjsua_null_clock);  // old device gone, null clock meanwhile
    CHECK(e.rtp_advances(id));
    CHECK(e.log.wait_audio(DG_AUDIO_STATE_OPEN, nullptr, mark, 5000ms));
    CHECK(fake::g.creates.load() == 1);
    CHECK(e.wait_linked(id));
    CHECK_FALSE(e.sound_state().pjsua_null_clock);
    CHECK(wait_until([] { return fake::g.live_streams.load() == 1; }, 2000ms));  // the old stream was destroyed

    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(fake::g.live_streams.load() == 0);
}

TEST_CASE("sound device: dg_engine_destroy during an open waits for it (bounded) and releases everything") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(1500);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e;
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPENING));
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(fake::g.in_create.load());
    const auto took = timed([&] { e.destroy(); });  // hangs up, then waits for the worker
    CHECK(took < 3000ms);
    CHECK(dringg::SoundDevice::abandoned_workers() == 0);
    CHECK(fake::g.live_streams.load() == 0);  // the late stream was destroyed before PJSIP went away
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED, nullptr, 10ms));
    CHECK_SIPP_PASSED(uas);
}

TEST_CASE("sound device: an open that never returns is abandoned after the bounded wait at shutdown") {
    if (!dgtest::sipp_available()) return;
    ShutdownWaitOverride wait(300ms);
    fake::g.reset(0, PJ_SUCCESS, /*block=*/true);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e;
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(fake::g.in_create.load());

    const auto took = timed([&] { e.destroy(); });
    CHECK(took < 2500ms);  // calls hung up (BYE answered at once) + 300 ms wait
    CHECK(dringg::SoundDevice::abandoned_workers() == 1);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED, nullptr, 10ms));
    CHECK_SIPP_PASSED(uas);
    // PJSIP was left alive for the blocked worker: no new engine in this process.
    dg_engine* again = nullptr;
    dg_engine_config c = dgtest::base_config();
    CHECK(dg_engine_create(&c, &again) != DG_OK);
    CHECK(again == nullptr);

    // The OS call returns at last: the worker frees the late device and exits.
    fake::g.release();
    CHECK(wait_until([] { return dringg::SoundDevice::abandoned_workers() == 0; }, 5000ms));
    CHECK(wait_until([] { return fake::g.live_streams.load() == 0; }, 2000ms));
}

TEST_CASE("sound device: null_audio = 1 is unchanged (PJSUA null device, no audio state events)") {
    if (!dgtest::sipp_available()) return;
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e(/*null_audio=*/1);
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
    dg_call_id id = 0;
    CHECK(timed([&] { REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK); }) < 1000ms);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    CHECK(e.wait_linked(id));
    CHECK(e.rtp_advances(id));
    CHECK(e.sound_state().pjsua_null_clock);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    std::this_thread::sleep_for(1500ms);  // past the idle close
    e.destroy();
    CHECK(e.log.states().empty());
    for (const auto& ev : e.log.snapshot()) CHECK(ev.type != DG_EVENT_AUDIO_STATE);
}

// ---- CORE-039: app-controlled audio session (iOS CallKit) ------------------------------
//
// Before CORE-039 these tests do not compile (no audio_session_mode, no
// dg_audio_session_set_active, no DG_AUDIO_STATE_WAITING_FOR_SESSION). With the
// session gate disabled (SoundDevice treating the session as always active) the
// first test fails at its first wait (WAITING_FOR_SESSION never comes, the
// device is created at dg_call_make).

namespace {

std::vector<dg_media_state> media_since(dgtest::EventLog& log, dg_call_id id, size_t from) {
    std::vector<dg_media_state> out;
    const auto evs = log.snapshot();
    for (size_t i = from; i < evs.size(); ++i) {
        if (evs[i].type == DG_EVENT_CALL_MEDIA && evs[i].call_id == id) out.push_back(evs[i].media_state);
    }
    return out;
}

} // namespace

TEST_CASE("audio session app-controlled: no open before activation, then open, deactivate, reactivate, call runs throughout") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(0);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_focus.xml"), peer, {});
    FakeAudioEngine e(0, DG_AUDIO_SESSION_APP_CONTROLLED);
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);

    // 1. A call before CallKit activated the session: nothing is opened.
    dg_call_id id = 0;
    CHECK(timed([&] { REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK); }) < 1000ms);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION));
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_media(id, DG_MEDIA_ACTIVE));
    CHECK(e.rtp_advances(id));  // RTP on PJSUA's null clock
    CHECK(e.wait_linked(id));
    CHECK(e.sound_state().pjsua_null_clock);
    std::this_thread::sleep_for(500ms);
    CHECK(fake::g.creates.load() == 0);  // no open was even attempted
    CHECK(fake::g.live_streams.load() == 0);
    CHECK(e.log.states() == std::vector<int32_t>{DG_AUDIO_STATE_WAITING_FOR_SESSION});
    uint32_t count = 0;
    CHECK(dg_audio_device_count(e.h, &count) == DG_OK);  // enumeration and selection still work
    CHECK(dg_audio_set_devices(e.h, 1, 1) == DG_OK);     // remembered for the open, nothing opened
    CHECK(dg_audio_set_devices(e.h, DG_AUDIO_DEVICE_DEFAULT, DG_AUDIO_DEVICE_DEFAULT) == DG_OK);
    CHECK(fake::g.creates.load() == 0);

    // 2. didActivate: the device opens off the engine thread and takes bridge port 0.
    size_t mark = e.log.size();
    CHECK(timed([&] { CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK); }) < 500ms);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPENING, nullptr, mark));
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN, nullptr, mark, 5000ms));
    CHECK(e.wait_linked(id));
    SoundState s = e.sound_state();
    CHECK_FALSE(s.pjsua_null_clock);
    CHECK(s.pjsua_no_device);
    long frames = fake::g.frames.load();
    CHECK(wait_until([&] { return fake::g.frames.load() > frames + 10; }, 2000ms));
    CHECK(e.rtp_advances(id));
    CHECK(fake::g.creates.load() == 1);

    // Idempotent: the same value again changes nothing and sends no event.
    size_t n_states = e.log.states().size();
    CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
    CHECK(dg_audio_session_set_active(e.h, 7) == DG_OK);  // non-zero = 1
    std::this_thread::sleep_for(300ms);
    CHECK(e.log.states().size() == n_states);
    CHECK(fake::g.creates.load() == 1);

    // 3. didDeactivate: the device goes at once, the call continues on the null clock.
    mark = e.log.size();
    CHECK(timed([&] { CHECK(dg_audio_session_set_active(e.h, 0) == DG_OK); }) < 500ms);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION, nullptr, mark));
    CHECK(wait_until([] { return fake::g.live_streams.load() == 0; }, 2000ms));
    CHECK(e.sound_state().pjsua_null_clock);
    CHECK(e.rtp_advances(id));
    CHECK(e.wait_linked(id));
    CHECK(e.log.for_call(id).back().call_state != DG_CALL_ENDED);
    n_states = e.log.states().size();
    CHECK(dg_audio_session_set_active(e.h, 0) == DG_OK);  // idempotent
    std::this_thread::sleep_for(300ms);
    CHECK(e.log.states().size() == n_states);

    // 4. Interruption ended: reactivation resumes the audio of the still-active call.
    fake::g.reset(0);
    mark = e.log.size();
    CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN, nullptr, mark, 5000ms));
    CHECK(e.wait_linked(id));
    CHECK_FALSE(e.sound_state().pjsua_null_clock);
    CHECK(fake::g.creates.load() == 1);
    CHECK(wait_until([] { return fake::g.live_streams.load() == 1; }, 2000ms));

    // 5. A held call stays held across a session restart (no re-INVITE, no relink).
    mark = e.log.size();
    REQUIRE(dg_call_set_hold(e.h, id, 1) == DG_OK);
    REQUIRE(e.log.wait_media(id, DG_MEDIA_LOCAL_HOLD, mark));
    CHECK(wait_until([&] { const auto l = e.device_link(id); return l && !l->to_speaker && !l->from_mic; }, 2000ms));
    mark = e.log.size();
    CHECK(dg_audio_session_set_active(e.h, 0) == DG_OK);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION, nullptr, mark));
    CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN, nullptr, mark, 5000ms));
    std::this_thread::sleep_for(500ms);
    CHECK(media_since(e.log, id, mark).empty());
    const auto held = e.device_link(id);
    REQUIRE(held);
    CHECK_FALSE(held->to_speaker);
    CHECK_FALSE(held->from_mic);

    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    CHECK(e.log.wait_audio(DG_AUDIO_STATE_CLOSED, nullptr, mark, 3000ms));
    CHECK(wait_until([] { return fake::g.live_streams.load() == 0; }, 2000ms));
    CHECK(timed([&] { e.destroy(); }) < 3000ms);
    CHECK(fake::g.live_streams.load() == 0);
    CHECK(e.log.states() == std::vector<int32_t>{DG_AUDIO_STATE_WAITING_FOR_SESSION, DG_AUDIO_STATE_OPENING,
                                                  DG_AUDIO_STATE_OPEN, DG_AUDIO_STATE_WAITING_FOR_SESSION,
                                                  DG_AUDIO_STATE_OPENING, DG_AUDIO_STATE_OPEN,
                                                  DG_AUDIO_STATE_WAITING_FOR_SESSION, DG_AUDIO_STATE_OPENING,
                                                  DG_AUDIO_STATE_OPEN, DG_AUDIO_STATE_CLOSED});
}

TEST_CASE("audio session app-controlled: activation before any call opens nothing until a call needs audio") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(0);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e(0, DG_AUDIO_SESSION_APP_CONTROLLED);
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);

    CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
    std::this_thread::sleep_for(500ms);
    CHECK(fake::g.creates.load() == 0);
    CHECK(e.log.states().empty());

    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN));
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    CHECK(e.wait_linked(id));
    CHECK(fake::g.creates.load() == 1);
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_CLOSED, nullptr, 0, 3000ms));
    // Deactivating with nothing open sends no event.
    CHECK(dg_audio_session_set_active(e.h, 0) == DG_OK);
    std::this_thread::sleep_for(300ms);
    CHECK(e.log.states() ==
          std::vector<int32_t>{DG_AUDIO_STATE_OPENING, DG_AUDIO_STATE_OPEN, DG_AUDIO_STATE_CLOSED});
    e.destroy();
    CHECK(fake::g.live_streams.load() == 0);
}

TEST_CASE("audio session app-controlled: a call that ends while waiting for the session closes without opening") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(0);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e(0, DG_AUDIO_SESSION_APP_CONTROLLED);
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION));
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_CLOSED, nullptr, 0, 3000ms));
    // A late activation (CallKit) after the call is gone opens nothing.
    CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
    std::this_thread::sleep_for(300ms);
    CHECK(fake::g.creates.load() == 0);
    CHECK(e.log.states() == std::vector<int32_t>{DG_AUDIO_STATE_WAITING_FOR_SESSION, DG_AUDIO_STATE_CLOSED});
    e.destroy();
}

TEST_CASE("audio session app-controlled: deactivation during a slow open discards the late device") {
    if (!dgtest::sipp_available()) return;
    fake::g.reset(1000);
    const uint16_t peer = dgtest::reserve_udp_port();
    dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
    FakeAudioEngine e(0, DG_AUDIO_SESSION_APP_CONTROLLED);
    const dg_account_id acc = e.account(peer);
    const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
    dg_call_id id = 0;
    REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
    REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
    CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPENING));
    REQUIRE(wait_until([] { return fake::g.in_create.load(); }, 2000ms));
    const size_t mark = e.log.size();
    CHECK(timed([&] { CHECK(dg_audio_session_set_active(e.h, 0) == DG_OK); }) < 500ms);  // never waits for the open
    REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION, nullptr, mark));
    // The open returns: the stale device is destroyed by the worker, never attached.
    CHECK(wait_until([] { return !fake::g.in_create.load(); }, 3000ms));
    CHECK(wait_until([] { return fake::g.live_streams.load() == 0; }, 2000ms));
    std::this_thread::sleep_for(300ms);
    CHECK_FALSE(e.log.wait_audio(DG_AUDIO_STATE_OPEN, nullptr, mark, 10ms));
    CHECK(e.sound_state().pjsua_null_clock);
    CHECK(e.rtp_advances(id));
    CHECK(dg_call_hangup(e.h, id, 0) == DG_OK);
    CHECK(e.log.wait_call_state(id, DG_CALL_ENDED));
    CHECK_SIPP_PASSED(uas);
    e.destroy();
    CHECK(fake::g.live_streams.load() == 0);
}

TEST_CASE("audio session app-controlled: dg_engine_destroy is clean and bounded in every phase") {
    if (!dgtest::sipp_available()) return;
    // Phases: 0 waiting for the session, 1 opening (slow open), 2 open, 3 deactivated after open.
    for (int phase = 0; phase < 4; ++phase) {
        CAPTURE(phase);
        fake::g.reset(phase == 1 ? 1500 : 0);
        const uint16_t peer = dgtest::reserve_udp_port();
        dgtest::Sipp uas(dgtest::scenario("uas_answer.xml"), peer, {});
        FakeAudioEngine e(0, DG_AUDIO_SESSION_APP_CONTROLLED);
        const dg_account_id acc = e.account(peer);
        const std::string dest = "sip:uas@127.0.0.1:" + std::to_string(peer);
        dg_call_id id = 0;
        REQUIRE(dg_call_make(e.h, acc, dest.c_str(), &id) == DG_OK);
        REQUIRE(e.log.wait_call_state(id, DG_CALL_ACTIVE));
        REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION));
        if (phase >= 1) CHECK(dg_audio_session_set_active(e.h, 1) == DG_OK);
        if (phase == 1) REQUIRE(wait_until([] { return fake::g.in_create.load(); }, 2000ms));
        if (phase >= 2) REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_OPEN));
        if (phase == 3) {
            const size_t mark = e.log.size();
            CHECK(dg_audio_session_set_active(e.h, 0) == DG_OK);
            REQUIRE(e.log.wait_audio(DG_AUDIO_STATE_WAITING_FOR_SESSION, nullptr, mark));
        }
        CHECK(timed([&] { e.destroy(); }) < 3000ms);
        CHECK(dringg::SoundDevice::abandoned_workers() == 0);
        CHECK(fake::g.live_streams.load() == 0);
        CHECK(e.log.wait_call_state(id, DG_CALL_ENDED, nullptr, 10ms));
        CHECK_SIPP_PASSED(uas);
    }
}

TEST_CASE("audio session: AUTOMATIC mode refuses set_active, bad modes are rejected, an old struct_size means AUTOMATIC") {
    // AUTOMATIC (zero-initialised default), null audio.
    {
        dg_engine_config c = dgtest::base_config();
        dg_engine* h = nullptr;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        CHECK(dg_audio_session_set_active(h, 1) == DG_ERR_INVALID_STATE);
        CHECK(std::string(dg_last_error_message()).find("DG_AUDIO_SESSION_APP_CONTROLLED") != std::string::npos);
        CHECK(dg_audio_session_set_active(h, 0) == DG_ERR_INVALID_STATE);
        CHECK(dg_engine_destroy(h) == DG_OK);
    }
    // A caller built before the field: struct_size stops at db_path; whatever lies beyond is ignored.
    {
        dg_engine_config c = dgtest::base_config();
        c.audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED;  // beyond struct_size: must not be read
        c.struct_size = static_cast<uint32_t>(offsetof(dg_engine_config, db_path) + sizeof(c.db_path));
        dg_engine* h = nullptr;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        CHECK(dg_audio_session_set_active(h, 1) == DG_ERR_INVALID_STATE);
        CHECK(dg_engine_destroy(h) == DG_OK);
    }
    // Out of range.
    for (int32_t bad : {2, -1, 100}) {
        dg_engine_config c = dgtest::base_config();
        c.audio_session_mode = bad;
        dg_engine* h = nullptr;
        CHECK(dg_engine_create(&c, &h) == DG_ERR_INVALID_ARG);
        CHECK(h == nullptr);
    }
    // APP_CONTROLLED with null audio: accepted, nothing ever opened.
    {
        dg_engine_config c = dgtest::base_config();
        c.audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED;
        dg_engine* h = nullptr;
        REQUIRE(dg_engine_create(&c, &h) == DG_OK);
        CHECK(dg_audio_session_set_active(h, 1) == DG_OK);
        CHECK(dg_audio_session_set_active(h, 0) == DG_OK);
        CHECK(dg_engine_destroy(h) == DG_OK);
    }
    CHECK(dg_audio_session_set_active(nullptr, 1) != DG_OK);
}

#endif // !_WIN32
