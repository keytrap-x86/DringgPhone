// The engine: owns the engine thread (command queue + PJSUA2 Endpoint poll
// loop) and the event dispatcher. See docs/architecture/threading-model.md.
#pragma once

#include "blocking_queue.hpp"
#include "event_dispatcher.hpp"
#include "poll_waker.hpp"

#include <dringg/dringg.h>

#include <cstdint>
#include <functional>
#include <future>
#include <memory>
#include <optional>
#include <string>
#include <thread>

namespace pj {
class Endpoint;
}

namespace dringg {

class AccountManager;
class AudioDevices;
class CallManager;

// Validated, owned copy of dg_engine_config.
struct EngineConfig {
    std::string user_agent;
    dg_event_cb on_event = nullptr;
    void* event_user_data = nullptr;
    dg_log_level log_level = DG_LOG_INFO;
    uint16_t udp_port = 0;
    uint16_t tcp_port = 0;
    uint16_t tls_port = 0;
    bool enable_tls = false;
    std::optional<std::string> tls_ca_file;
    std::optional<std::string> stun_server;
    bool null_audio = false;
    bool tls_insecure_skip_verify = false;
};

class Engine {
public:
    using Task = std::function<dg_status()>;

    explicit Engine(EngineConfig config);
    ~Engine();  // stop()
    Engine(const Engine&) = delete;
    Engine& operator=(const Engine&) = delete;

    // Starts the event and engine threads and initialises PJSUA2 on the engine
    // thread. On failure everything is stopped again and the calling thread's
    // last error is set.
    dg_status start();

    // Documented shutdown order; joins both threads. Idempotent.
    // Must not be called from the engine or event thread.
    void stop();

    // Runs `task` on the engine thread and returns its status. Posts and waits
    // from any other thread; runs inline on the engine thread. Exceptions are
    // mapped (see map_exception) and logged. Error detail ends up in the
    // CALLING thread's last error. DG_ERR_INVALID_STATE once stop() has begun.
    dg_status run_on_engine(const Task& task);

    // Fire-and-forget: queues `task` for the engine thread and returns at
    // once. Callable from any thread, including PJSIP media threads
    // (threading-model.md rule 8). Exceptions are logged. Returns false (and
    // drops the task) once stop() has begun.
    bool post_task(std::function<void()> task);

    // Queues an event for the event thread. Thread-safe; normally called from
    // engine-thread code (account/call managers).
    bool post_event(Event event);

    // Engine-thread only (asserted).
    pj::Endpoint& endpoint();
    const EngineConfig& config() const { return config_; }
    // Engine-thread only (asserted). Valid from start() until shutdown.
    AccountManager& accounts();
    // Engine-thread only (asserted). nullptr before start / during shutdown.
    CallManager* calls();

    // Engine-thread only (asserted). nullptr before start / during shutdown.
    AudioDevices* audio_devices();

    // PJSUA transport ids created by init_endpoint (-1 = none). Engine-thread
    // only; used to bind TCP/TLS accounts to their transport.
    int tcp_transport_id() const { return tcp_transport_id_; }
    int tls_transport_id() const { return tls_transport_id_; }

    // The engine whose engine thread is the calling thread, else nullptr.
    static Engine* current();

private:
    struct Command {
        const Task* task = nullptr;          // synchronous command (caller waits on `done`)
        std::function<void()> async_task;    // post_task(): heap-owned, deleted after running
        dg_status status = DG_OK;
        std::string error;
        std::promise<void> done;
    };
    struct InitResult {
        dg_status status = DG_OK;
        std::string error;
    };

    void thread_main(std::promise<InitResult>& init);
    void init_endpoint();
    void poll_loop();
    void shutdown_endpoint() noexcept;
    void fail_pending_commands();
    dg_status execute(const Task& task, std::string& error) noexcept;
    void run_commands();
    void after_poll_slice() noexcept;

    const EngineConfig config_;
    EventDispatcher events_;
    BlockingQueue<Command*> commands_;
    PollWaker waker_;
    std::thread thread_;

    // Engine-thread confined.
    std::unique_ptr<pj::Endpoint> endpoint_;
    std::unique_ptr<AccountManager> accounts_;
    std::unique_ptr<CallManager> calls_;  // destroyed before accounts_
    std::unique_ptr<AudioDevices> audio_devices_;  // after libStart, before libDestroy
    bool stop_requested_ = false;
    int tcp_transport_id_ = -1;
    int tls_transport_id_ = -1;
};

namespace detail {
[[noreturn]] void engine_thread_violation(const char* file, int line);
}

} // namespace dringg

// Guards engine-thread-confined code (threading-model.md rule 1). Debug only.
#ifndef NDEBUG
#define DG_ASSERT_ENGINE_THREAD()                                                                  \
    ((::dringg::Engine::current() != nullptr)                                                      \
         ? static_cast<void>(0)                                                                    \
         : ::dringg::detail::engine_thread_violation(__FILE__, __LINE__))
#else
#define DG_ASSERT_ENGINE_THREAD() static_cast<void>(0)
#endif

// The opaque handle behind the C ABI.
struct dg_engine {
    explicit dg_engine(dringg::EngineConfig config) : impl(std::move(config)) {}
    dringg::Engine impl;
};
