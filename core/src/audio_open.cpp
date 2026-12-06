#include "audio_open.hpp"

#include "engine.hpp"
#include "log.hpp"

#include <pjsua2.hpp>
// After pjsua2.hpp (needs pjsua.h): pjsua_get_var() for the media
// configuration and the bridge, pjsua_check_snd_dev_idle().
#include <pjsua-lib/pjsua_internal.h>

#include <algorithm>
#include <atomic>
#include <condition_variable>
#include <deque>
#include <functional>
#include <mutex>
#include <utility>
#include <vector>

namespace dringg {

namespace {

std::atomic<int> g_abandoned{0};
std::mutex g_wait_mutex;
std::optional<std::chrono::milliseconds> g_test_shutdown_wait;  // guarded by g_wait_mutex

std::string pj_error_text(pj_status_t st) {
    char buf[PJ_ERR_MSG_SIZE];
    const pj_str_t s = pj_strerror(st, buf, sizeof(buf));
    return std::string(s.ptr, static_cast<std::size_t>(s.slen)) + " (" + std::to_string(st) + ")";
}

} // namespace

// One opened sound device: the pjmedia_snd_port and its pool. Created and
// destroyed on the worker; connected to / disconnected from the conference
// bridge on the engine thread.
class OpenedSound {
public:
    OpenedSound(pj_pool_t* pool, pjmedia_snd_port* port, unsigned clock_rate, unsigned quality)
        : pool_(pool), port_(port), clock_rate_(clock_rate), quality_(quality) {}
    ~OpenedSound() {
        pjmedia_snd_port_destroy(port_);  // stops the stream, then destroys it
        pj_pool_release(pool_);           // also frees a resample port (never destroyed itself:
                                          // pjmedia_port_destroy would destroy the bridge port too)
    }
    OpenedSound(const OpenedSound&) = delete;
    OpenedSound& operator=(const OpenedSound&) = delete;

    // Engine thread. The bridge master port as the device's port, through a
    // resampler when the device runs at another clock rate (as PJSUA's
    // open_snd_dev does).
    pj_status_t connect(pjmedia_port* master) {
        pjmedia_port* port = master;
        if (PJMEDIA_PIA_SRATE(&master->info) != clock_rate_) {
            unsigned opt = 0;
            if (quality_ >= 3 && quality_ <= 4) opt |= PJMEDIA_RESAMPLE_USE_SMALL_FILTER;
            else if (quality_ < 3) opt |= PJMEDIA_RESAMPLE_USE_LINEAR;
            pj_status_t st = pjmedia_resample_port_create(pool_, master, clock_rate_, opt, &port);
            if (st != PJ_SUCCESS) return st;
        }
        return pjmedia_snd_port_connect(port_, port);
    }
    void disconnect() noexcept { pjmedia_snd_port_disconnect(port_); }

private:
    pj_pool_t* pool_;
    pjmedia_snd_port* port_;
    unsigned clock_rate_;
    unsigned quality_;
};

namespace {

// Worker thread: the only blocking call of the whole sound path. Mirrors
// PJSUA's pjsua_set_snd_dev2() + create_aud_param() (pjsua_aud.c) minus the
// PJSUA lock and PJSUA's own state: tries the configured rate first, then
// the usual alternatives, and leaves the resampling to connect().
std::unique_ptr<OpenedSound> open_sound(const SoundOpenParams& p, std::string& error) {
    pj_pool_t* pool = pjsua_pool_create("dg-snd", 4000, 4000);
    if (!pool) {
        error = "out of memory";
        return nullptr;
    }
    const pjmedia_aud_dev_index cap = p.capture_dev >= 0 ? p.capture_dev : PJMEDIA_AUD_DEFAULT_CAPTURE_DEV;
    const pjmedia_aud_dev_index play = p.playback_dev >= 0 ? p.playback_dev : PJMEDIA_AUD_DEFAULT_PLAYBACK_DEV;
    std::vector<unsigned> rates = {p.snd_clock_rate ? p.snd_clock_rate : p.bridge_clock_rate, 44100, 48000, 32000,
                                   16000, 8000};
    pj_status_t st = PJ_SUCCESS;
    for (std::size_t i = 0; i < rates.size(); ++i) {
        if (std::find(rates.begin(), rates.begin() + static_cast<std::ptrdiff_t>(i), rates[i]) !=
            rates.begin() + static_cast<std::ptrdiff_t>(i)) {
            continue;  // tried already
        }
        const unsigned rate = rates[i];
        pjmedia_snd_port_param prm;
        pjmedia_snd_port_param_default(&prm);
        st = pjmedia_aud_dev_default_param(cap, &prm.base);
        if (st != PJ_SUCCESS) break;  // no such device: no other rate helps
        prm.base.dir = PJMEDIA_DIR_CAPTURE_PLAYBACK;
        prm.base.rec_id = cap;
        prm.base.play_id = play;
        prm.base.clock_rate = rate;
        prm.base.channel_count = p.channel_count;
        prm.base.samples_per_frame = rate * p.ptime_ms * p.channel_count / 1000;
        prm.base.bits_per_sample = 16;
        prm.base.flags |= PJMEDIA_AUD_DEV_CAP_INPUT_LATENCY | PJMEDIA_AUD_DEV_CAP_OUTPUT_LATENCY;
        prm.base.input_latency_ms = p.rec_latency_ms;
        prm.base.output_latency_ms = p.play_latency_ms;
        if (p.ec_tail_ms) {
            prm.base.flags |= PJMEDIA_AUD_DEV_CAP_EC | PJMEDIA_AUD_DEV_CAP_EC_TAIL;
            prm.base.ec_enabled = PJ_TRUE;
            prm.base.ec_tail_ms = p.ec_tail_ms;
        } else {
            prm.base.flags &= ~(PJMEDIA_AUD_DEV_CAP_EC | PJMEDIA_AUD_DEV_CAP_EC_TAIL);
        }
        if (p.no_vad) {
            prm.base.flags &= ~PJMEDIA_AUD_DEV_CAP_VAD;
        } else {
            prm.base.flags |= PJMEDIA_AUD_DEV_CAP_VAD;
            prm.base.vad_enabled = PJ_TRUE;
        }
        prm.ec_options = p.ec_options;
        prm.options = p.sw_clock ? PJMEDIA_SND_PORT_USE_SW_CLOCK : 0;
        pjmedia_snd_port* port = nullptr;
        st = pjmedia_snd_port_create2(pool, &prm, &port);  // opens AND starts: may block (permission prompt)
        if (st == PJ_SUCCESS) {
            log::info("audio: sound device open (" + std::to_string(rate) + " Hz)");
            return std::make_unique<OpenedSound>(pool, port, rate, p.quality);
        }
    }
    pj_pool_release(pool);
    error = "opening the sound device failed: " + pj_error_text(st);
    return nullptr;
}

} // namespace

struct SoundDevice::Result {
    uint64_t generation = 0;
    std::unique_ptr<OpenedSound> sound;  // null: failed
    std::string error;
};

struct SoundDevice::Shared {
    struct Job {
        uint64_t generation = 0;
        std::optional<SoundOpenParams> open;   // open a device ...
        std::unique_ptr<OpenedSound> destroy;  // ... or destroy one
    };
    std::mutex mutex;
    std::condition_variable cv;
    std::deque<Job> jobs;
    std::vector<Result> results;
    std::atomic<bool> has_results{false};
    bool running = false;  // a job is being executed
    bool stop = false;     // set by shutdown(): no further results are wanted
    bool exited = false;
    bool abandoned = false;
    // Wakes the engine thread for tick(). Cleared (under `mutex`) by
    // shutdown(), so it is never called once the Engine may be gone.
    std::function<void()> notify;

    void run();
};

void SoundDevice::Shared::run() {
    pj_thread_desc desc;
    pj_bzero(desc, sizeof(desc));
    pj_thread_t* self = nullptr;
    if (!pj_thread_is_registered()) pj_thread_register("dg-audio-open", desc, &self);

    std::unique_lock<std::mutex> lock(mutex);
    for (;;) {
        cv.wait(lock, [&] { return stop || !jobs.empty(); });
        if (jobs.empty()) break;  // stop, nothing left to destroy
        Job job = std::move(jobs.front());
        jobs.pop_front();
        if (stop && job.open) continue;  // nobody wants it any more
        running = true;
        lock.unlock();
        std::unique_ptr<OpenedSound> garbage;
        Result result;
        if (job.open) {
            result.generation = job.generation;
            result.sound = open_sound(*job.open, result.error);
        } else {
            garbage = std::move(job.destroy);
        }
        garbage.reset();  // destroyed on this thread, outside the lock
        lock.lock();
        running = false;
        if (!job.open) continue;
        if (stop) {
            garbage = std::move(result.sound);  // shut down meanwhile: drop it here
            lock.unlock();
            garbage.reset();
            lock.lock();
            continue;
        }
        results.push_back(std::move(result));
        has_results.store(true, std::memory_order_release);
        if (notify) notify();  // under the lock: shutdown() cannot free the Engine meanwhile
    }
    std::vector<Result> leftovers = std::move(results);  // never taken by the engine thread
    lock.unlock();
    leftovers.clear();
    lock.lock();
    exited = true;
    if (abandoned) g_abandoned.fetch_sub(1, std::memory_order_acq_rel);
    cv.notify_all();
}

// ---- SoundDevice (engine thread) ---------------------------------------------

SoundDevice::SoundDevice(Engine& engine, bool app_controlled)
    : engine_(engine), shared_(std::make_shared<Shared>()), session_active_(!app_controlled) {
    DG_ASSERT_ENGINE_THREAD();
    Engine* eng = &engine_;
    // An empty task is enough: the poll loop runs CallManager::reap() ->
    // AudioDevices::tick() right after it.
    shared_->notify = [eng] { eng->post_task([] {}); };
    worker_ = std::thread([shared = shared_] { shared->run(); });
}

SoundDevice::~SoundDevice() { shutdown(); }

void SoundDevice::set_shutdown_wait_for_testing(std::optional<std::chrono::milliseconds> wait) {
    std::lock_guard<std::mutex> lock(g_wait_mutex);
    g_test_shutdown_wait = wait;
}

int SoundDevice::abandoned_workers() { return g_abandoned.load(std::memory_order_acquire); }

SoundOpenParams SoundDevice::params() const {
    const pjsua_media_config& m = pjsua_get_var()->media_cfg;
    SoundOpenParams p;
    p.capture_dev = capture_id_;
    p.playback_dev = playback_id_;
    p.bridge_clock_rate = m.clock_rate;
    p.snd_clock_rate = m.snd_clock_rate;
    p.channel_count = m.channel_count;
    p.ptime_ms = m.audio_frame_ptime;
    p.ec_tail_ms = m.ec_tail_len;
    p.ec_options = m.ec_options;
    p.no_vad = m.no_vad != PJ_FALSE;
    p.rec_latency_ms = m.snd_rec_latency;
    p.play_latency_ms = m.snd_play_latency;
    p.sw_clock = m.snd_use_sw_clock != PJ_FALSE;
    p.quality = m.quality;
    return p;
}

bool SoundDevice::busy() const {
    std::lock_guard<std::mutex> lock(shared_->mutex);
    return shared_->running || !shared_->jobs.empty();
}

void SoundDevice::report(State s, const std::optional<std::string>& reason) noexcept {
    state_ = s;
    try {
        Event ev;
        ev.type = DG_EVENT_AUDIO_STATE;
        switch (s) {
            case State::opening: ev.audio_state = DG_AUDIO_STATE_OPENING; break;
            case State::open: ev.audio_state = DG_AUDIO_STATE_OPEN; break;
            case State::failed: ev.audio_state = DG_AUDIO_STATE_FAILED; break;
            case State::closed: ev.audio_state = DG_AUDIO_STATE_CLOSED; break;
            case State::waiting: ev.audio_state = DG_AUDIO_STATE_WAITING_FOR_SESSION; break;
        }
        ev.reason = reason;
        engine_.post_event(std::move(ev));
    } catch (...) {
        log::error("audio: could not queue the audio state event");
    }
}

void SoundDevice::start_open() {
    Shared::Job job;
    job.generation = ++generation_;
    job.open = params();
    {
        std::lock_guard<std::mutex> lock(shared_->mutex);
        drop_queued_opens();  // superseded: only the newest request is worth opening
        shared_->jobs.push_back(std::move(job));
    }
    shared_->cv.notify_all();
    log::info("audio: opening the sound device off the engine thread");
    report(State::opening);
}

void SoundDevice::destroy_on_worker(std::unique_ptr<OpenedSound> sound) noexcept {
    if (!sound) return;
    try {
        Shared::Job job;
        job.destroy = std::move(sound);
        {
            std::lock_guard<std::mutex> lock(shared_->mutex);
            shared_->jobs.push_back(std::move(job));
        }
        shared_->cv.notify_all();
    } catch (...) {
        log::error("audio: could not hand the sound device to its worker");
    }
}

void SoundDevice::request_open() {
    DG_ASSERT_ENGINE_THREAD();
    idle_since_.reset();
    if (stopped_ || state_ == State::open || state_ == State::opening || state_ == State::waiting) return;
    if (!session_active_) {
        log::info("audio: a call needs the sound device; waiting for the app to activate its audio session");
        report(State::waiting);
        return;
    }
    start_open();
}

void SoundDevice::set_session_active(bool active) noexcept {
    DG_ASSERT_ENGINE_THREAD();
    if (stopped_ || active == session_active_) return;
    session_active_ = active;
    if (active) {
        log::info("audio: audio session activated by the app");
        if (state_ != State::waiting) return;  // the next call that needs audio opens it
        try {
            start_open();
        } catch (...) {
            log::error("audio: could not start opening the sound device");
            report(State::failed, "could not start opening the sound device");
        }
        return;
    }
    log::info("audio: audio session deactivated by the app");
    if (state_ == State::closed || state_ == State::waiting) return;
    // As close(), but the device stays wanted: an open still running is stale,
    // one not started yet never runs, the attached device leaves the bridge now
    // and is destroyed by the worker; the calls go back to PJSUA's null clock.
    ++generation_;
    {
        std::lock_guard<std::mutex> lock(shared_->mutex);
        drop_queued_opens();
    }
    detach();
    report(State::waiting);
}

void SoundDevice::set_devices(int32_t capture_id, int32_t playback_id) {
    DG_ASSERT_ENGINE_THREAD();
    if (capture_id == capture_id_ && playback_id == playback_id_) return;
    capture_id_ = capture_id;
    playback_id_ = playback_id;
    // Closed or waiting for the session: used by the next open.
    if (stopped_ || state_ == State::closed || state_ == State::waiting) return;
    // As PJSUA did: close, then open on the new devices (brief audio gap).
    detach();
    start_open();
}

void SoundDevice::attach(Result& r) noexcept {
    // PJSUA's null clock off, then the device drives bridge port 0.
    pjmedia_port* master = pjsua_set_no_snd_dev();
    const pj_status_t st = master ? r.sound->connect(master) : PJ_EINVALIDOP;
    if (st != PJ_SUCCESS) {
        pjsua_set_null_snd_dev();  // the calls keep their media on the null clock
        destroy_on_worker(std::move(r.sound));
        log::warn("audio: connecting the sound device to the conference bridge failed: " + pj_error_text(st));
        report(State::failed, "connecting the sound device failed: " + pj_error_text(st));
        return;
    }
    attached_ = std::move(r.sound);
    log::info("audio: sound device attached to the conference bridge");
    report(State::open);
}

void SoundDevice::detach() noexcept {
    if (!attached_) return;
    attached_->disconnect();
    destroy_on_worker(std::move(attached_));
    if (pjsua_set_null_snd_dev() != PJ_SUCCESS) log::warn("audio: could not restore the null sound device");
}

void SoundDevice::drop_queued_opens() {
    std::erase_if(shared_->jobs, [](const Shared::Job& j) { return j.open.has_value(); });
}

void SoundDevice::close() noexcept {
    const State before = state_;
    ++generation_;  // an open already running is stale now ...
    {
        std::lock_guard<std::mutex> lock(shared_->mutex);
        drop_queued_opens();  // ... and one not started yet never runs
    }
    detach();
    pjsua_check_snd_dev_idle();  // PJSUA closes its null device after its own idle time
    if (before == State::open || before == State::opening || before == State::waiting) {
        log::info("audio: sound device closed (no call)");
        report(State::closed);
    } else {
        state_ = State::closed;
    }
}

void SoundDevice::tick(bool calls_live) noexcept {
    if (stopped_) return;
    if (!shared_->has_results.load(std::memory_order_acquire) && state_ == State::closed && !idle_since_) {
        return;
    }
    std::vector<Result> results;
    if (shared_->has_results.load(std::memory_order_acquire)) {
        std::lock_guard<std::mutex> lock(shared_->mutex);
        results.swap(shared_->results);
        shared_->has_results.store(false, std::memory_order_release);
    }
    for (Result& r : results) {
        if (r.generation != generation_ || state_ != State::opening) {
            destroy_on_worker(std::move(r.sound));  // stale (devices changed, closed meanwhile)
        } else if (r.sound) {
            attach(r);
        } else {
            log::warn("audio: " + r.error + "; calls continue without the sound device");
            report(State::failed, r.error);
        }
    }
    const auto now = std::chrono::steady_clock::now();
    if (calls_live || state_ == State::closed) {
        idle_since_.reset();
    } else if (!idle_since_) {
        idle_since_ = now;
    } else if (now - *idle_since_ >= kIdleClose) {
        idle_since_.reset();
        close();
    }
}

bool SoundDevice::shutdown() noexcept {
    if (stopped_) return true;
    stopped_ = true;
    // Detach while the bridge still exists; the device itself is destroyed by
    // the worker. No null device: PJSUA is about to be destroyed.
    if (attached_) {
        attached_->disconnect();
        destroy_on_worker(std::move(attached_));
    }
    std::chrono::milliseconds wait = kShutdownWait;
    {
        std::lock_guard<std::mutex> lock(g_wait_mutex);
        if (g_test_shutdown_wait) wait = *g_test_shutdown_wait;
    }
    std::unique_lock<std::mutex> lock(shared_->mutex);
    shared_->stop = true;
    shared_->notify = nullptr;
    shared_->cv.notify_all();
    if (shared_->cv.wait_for(lock, wait, [&] { return shared_->exited; })) {
        lock.unlock();
        worker_.join();
        return true;
    }
    // The open is still blocked inside the OS (e.g. an unanswered permission
    // prompt). The worker keeps `shared_` and frees its device when the call
    // returns; PJMEDIA must outlive that.
    shared_->abandoned = true;
    g_abandoned.fetch_add(1, std::memory_order_acq_rel);
    lock.unlock();
    worker_.detach();
    log::error("audio: the sound device open did not return within " + std::to_string(wait.count()) +
               " ms of engine shutdown; leaving it to finish in the background");
    return false;
}

} // namespace dringg
