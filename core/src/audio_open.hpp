// Sound device opening off the engine thread (CORE-038).
//
// Why: PJSUA opens the sound device itself, inside pjsua_call_make_call()
// (pjsua_call.c, "Create sound port if none is instantiated") and inside
// pjsua_conf_connect2() (pjsua_aud.c), both times through
// pjsua_set_snd_dev() -> pjsua_set_snd_dev2() -> open_snd_dev() ->
// pjmedia_snd_port_create2() WITH PJSUA_LOCK HELD. On macOS the CoreAudio
// stream start can wait for the user to answer the microphone permission
// prompt, so the engine thread (and every dg_* call) stalled with it. Calling
// the same PJSUA functions from another thread would not help: the engine
// thread would then stall on PJSUA_LOCK instead.
//
// What: PJSUA never sees a real device any more. Its sound device is always
// the null device (pjsua_set_null_snd_dev: a master port that clocks the
// conference bridge) or "no device" (pjsua_set_no_snd_dev) while ours drives
// bridge port 0. SoundDevice opens the real device with plain PJMEDIA
// (pjmedia_snd_port_create2, no PJSUA lock) on its own worker thread, then
// the engine thread swaps it in: pjsua_set_no_snd_dev() stops the null clock
// and pjmedia_snd_port_connect() attaches the device to the bridge master port.
// Calls never wait for the device: their media runs on the null clock until the
// device is attached, and keeps running on it when the open fails.
//
// Threads: every member function runs on the engine thread except the worker.
// The worker only ever touches the job/result queues (Shared) and PJMEDIA
// objects it owns; it never touches PJSUA. Device create/destroy happen on the
// worker; connect/disconnect (pointer swaps in pjmedia_snd_port) on the engine
// thread.
#pragma once

#include <dringg/dringg.h>

#include <chrono>
#include <cstdint>
#include <memory>
#include <optional>
#include <string>
#include <thread>

namespace dringg {

class Engine;
class OpenedSound;  // audio_open.cpp: one opened pjmedia_snd_port

// Everything the worker needs to open a device, captured on the engine thread
// (PJSUA's media configuration is engine-thread state).
struct SoundOpenParams {
    int capture_dev = -1;   // PJMEDIA device index; < 0: PJMEDIA_AUD_DEFAULT_CAPTURE_DEV
    int playback_dev = -1;  // PJMEDIA device index; < 0: PJMEDIA_AUD_DEFAULT_PLAYBACK_DEV
    unsigned bridge_clock_rate = 16000;
    unsigned snd_clock_rate = 0;  // 0: try the bridge rate first
    unsigned channel_count = 1;
    unsigned ptime_ms = 20;
    unsigned ec_tail_ms = 0;
    unsigned ec_options = 0;
    bool no_vad = true;
    unsigned rec_latency_ms = 0;
    unsigned play_latency_ms = 0;
    bool sw_clock = false;
    unsigned quality = 4;
};

class SoundDevice {
public:
    // Device-level state as reported by DG_EVENT_AUDIO_STATE.
    enum class State { closed, opening, open, failed };

    // Idle time (no live call) after which the device is closed again
    // (PJSUA's own snd_auto_close_time default).
    static constexpr std::chrono::milliseconds kIdleClose{1000};
    // dg_engine_destroy waits at most this long for an open that is still
    // running on the worker (see shutdown()).
    static constexpr std::chrono::milliseconds kShutdownWait{2000};

    explicit SoundDevice(Engine& engine);  // engine thread; starts the worker
    ~SoundDevice();                        // shutdown() if not done yet
    SoundDevice(const SoundDevice&) = delete;
    SoundDevice& operator=(const SoundDevice&) = delete;

    // Effective devices (concrete ids from AudioDevices, -1: none / default).
    // An open, opening or failed device is reopened on the new devices.
    void set_devices(int32_t capture_id, int32_t playback_id);
    // A call needs audio (dg_call_make, dg_call_answer): opens unless the
    // device is open or opening. Retries after FAILED.
    void request_open();
    // Engine poll slice (CallManager::reap): takes worker results, closes the
    // device after kIdleClose without live calls. Never throws.
    void tick(bool calls_live) noexcept;
    // The worker is running or has queued a job (device enumeration must not
    // refresh PJMEDIA's device list meanwhile).
    bool busy() const;
    State state() const { return state_; }

    // Engine shutdown, before libDestroy: detaches the device, lets the worker
    // destroy it, and waits for the worker at most `kShutdownWait`. False: an
    // open is still blocked inside the OS after the wait; the worker was
    // detached and will finish (and free its device) on its own, so PJMEDIA
    // must stay alive (the engine then skips libDestroy, see engine.cpp).
    bool shutdown() noexcept;

    // TEST HOOKS. Shutdown wait (nullopt: kShutdownWait). Workers that were
    // detached by shutdown() and have not finished yet (process-wide).
    static void set_shutdown_wait_for_testing(std::optional<std::chrono::milliseconds> wait);
    static int abandoned_workers();

private:
    struct Shared;
    struct Result;

    SoundOpenParams params() const;
    void start_open();
    void drop_queued_opens();  // caller holds shared_->mutex
    void attach(Result& r) noexcept;
    void detach() noexcept;   // device -> worker for destruction, null clock back
    void close() noexcept;    // idle close
    void report(State s, const std::optional<std::string>& reason = std::nullopt) noexcept;
    void destroy_on_worker(std::unique_ptr<OpenedSound> sound) noexcept;

    Engine& engine_;
    std::shared_ptr<Shared> shared_;
    std::thread worker_;
    bool stopped_ = false;
    State state_ = State::closed;
    uint64_t generation_ = 0;  // results of older requests are stale
    int32_t capture_id_ = -1;
    int32_t playback_id_ = -1;
    std::unique_ptr<OpenedSound> attached_;  // drives bridge port 0
    std::optional<std::chrono::steady_clock::time_point> idle_since_;
};

} // namespace dringg
