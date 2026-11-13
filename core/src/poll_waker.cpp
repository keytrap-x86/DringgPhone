#include "poll_waker.hpp"

#include "engine.hpp"
#include "log.hpp"

#include <pjsua2.hpp>

#include <atomic>
#include <mutex>
#include <string>

#if defined(_WIN32)
#include <winsock2.h>
#else
#include <sys/socket.h>
#endif

namespace dringg {

struct PollWaker::State {
    // Engine-thread confined.
    pj_pool_t* pool = nullptr;
    pj_ioqueue_key_t* key = nullptr;
    pj_ioqueue_op_key_t op{};
    char buf[16] = {};
    bool closing = false;

    // Shared with waking threads.
    std::mutex tx_mutex;
    pj_sock_t tx = PJ_INVALID_SOCKET;  // guarded by tx_mutex
    std::atomic<bool> pending{false};

    void arm() {
        pj_ssize_t len = sizeof(buf);
        pj_status_t st = pj_ioqueue_recv(key, &op, buf, &len, PJ_IOQUEUE_ALWAYS_ASYNC);
        if (st != PJ_EPENDING && st != PJ_SUCCESS) {
            log::warn("poll waker: re-arm failed (pj_status " + std::to_string(st) + ")");
        }
    }

    static void on_read(pj_ioqueue_key_t* key, pj_ioqueue_op_key_t*, pj_ssize_t) {
        auto* self = static_cast<State*>(pj_ioqueue_get_user_data(key));
        if (self && !self->closing) self->arm();
    }
};

PollWaker::PollWaker() : state_(std::make_unique<State>()) {}

PollWaker::~PollWaker() = default;

bool PollWaker::open() {
    DG_ASSERT_ENGINE_THREAD();
    State& s = *state_;
    pj_sock_t rx = PJ_INVALID_SOCKET;
    pj_sock_t tx = PJ_INVALID_SOCKET;
    auto fail = [&](const char* what, pj_status_t st) {
        log::warn(std::string("poll waker disabled (") + what + ", pj_status " + std::to_string(st) +
                  "); command latency bounded by the poll slice");
        if (tx != PJ_INVALID_SOCKET) pj_sock_close(tx);
        if (s.key == nullptr && rx != PJ_INVALID_SOCKET) pj_sock_close(rx);
        close();
        return false;
    };

    pj_status_t st = pj_sock_socket(pj_AF_INET(), pj_SOCK_DGRAM(), 0, &rx);
    if (st != PJ_SUCCESS) return fail("socket", st);
    pj_sockaddr_in addr;
    pj_str_t loopback = pj_str(const_cast<char*>("127.0.0.1"));
    pj_sockaddr_in_init(&addr, &loopback, 0);
    if ((st = pj_sock_bind(rx, &addr, sizeof(addr))) != PJ_SUCCESS) return fail("bind", st);
    int addr_len = sizeof(addr);
    if ((st = pj_sock_getsockname(rx, &addr, &addr_len)) != PJ_SUCCESS) return fail("getsockname", st);
    if ((st = pj_sock_socket(pj_AF_INET(), pj_SOCK_DGRAM(), 0, &tx)) != PJ_SUCCESS) return fail("socket", st);
    if ((st = pj_sock_connect(tx, &addr, sizeof(addr))) != PJ_SUCCESS) return fail("connect", st);

    s.pool = pjsua_pool_create("dg_waker", 512, 512);
    if (!s.pool) return fail("pool", PJ_ENOMEM);
    pj_ioqueue_callback cb{};
    cb.on_read_complete = &State::on_read;
    pj_ioqueue_t* ioq = pjsip_endpt_get_ioqueue(pjsua_get_pjsip_endpt());
    if ((st = pj_ioqueue_register_sock(s.pool, ioq, rx, &s, &cb, &s.key)) != PJ_SUCCESS) {
        return fail("register", st);
    }
    pj_ioqueue_op_key_init(&s.op, sizeof(s.op));
    s.closing = false;
    s.arm();
    {
        std::lock_guard<std::mutex> lock(s.tx_mutex);
        s.tx = tx;
    }
    return true;
}

void PollWaker::close() {
    State& s = *state_;
    {
        std::lock_guard<std::mutex> lock(s.tx_mutex);
        if (s.tx != PJ_INVALID_SOCKET) pj_sock_close(s.tx);
        s.tx = PJ_INVALID_SOCKET;
    }
    s.closing = true;
    if (s.key) {
        pj_ioqueue_unregister(s.key);  // also closes the receive socket
        s.key = nullptr;
    }
    if (s.pool) {
        pj_pool_release(s.pool);
        s.pool = nullptr;
    }
}

void PollWaker::wake() {
    State& s = *state_;
    if (s.pending.exchange(true, std::memory_order_acq_rel)) return;  // a wake is already in flight
    std::lock_guard<std::mutex> lock(s.tx_mutex);
    if (s.tx == PJ_INVALID_SOCKET) return;
    const char byte = 1;
    // Plain send(): callers are not PJLIB-registered threads. A failure only
    // costs latency (the poll slice still bounds it).
    (void)::send(s.tx, &byte, 1, 0);
}

void PollWaker::clear_pending() { state_->pending.exchange(false, std::memory_order_acq_rel); }

} // namespace dringg
