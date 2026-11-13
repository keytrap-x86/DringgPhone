// Shared helpers for core unit tests.
#pragma once

#include <dringg/dringg.h>

#include <atomic>
#include <chrono>
#include <condition_variable>
#include <mutex>
#include <string>
#include <vector>

#if !defined(_WIN32)
#include <arpa/inet.h>
#include <netinet/in.h>
#include <poll.h>
#include <sys/socket.h>
#include <unistd.h>

#include <cstdlib>
#endif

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

// ---- loopback sockets and openssl (POSIX only; used by transport tests) ----

#if !defined(_WIN32)

// Loopback UDP socket on an ephemeral port; tells whether anything arrives.
struct UdpSink {
    int fd = -1;
    uint16_t port = 0;

    UdpSink() {
        fd = ::socket(AF_INET, SOCK_DGRAM, 0);
        sockaddr_in a{};
        a.sin_family = AF_INET;
        a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        socklen_t len = sizeof(a);
        if (fd < 0 || ::bind(fd, reinterpret_cast<sockaddr*>(&a), len) != 0 ||
            ::getsockname(fd, reinterpret_cast<sockaddr*>(&a), &len) != 0) {
            fd = -1;
            return;
        }
        port = ntohs(a.sin_port);
    }
    ~UdpSink() {
        if (fd >= 0) ::close(fd);
    }
    UdpSink(const UdpSink&) = delete;
    UdpSink& operator=(const UdpSink&) = delete;

    // True (and the payload in `data`) if a datagram arrives within `timeout`.
    bool wait_datagram(std::chrono::milliseconds timeout, std::string* data = nullptr) {
        pollfd p{fd, POLLIN, 0};
        if (::poll(&p, 1, static_cast<int>(timeout.count())) <= 0) return false;
        char buf[4096];
        const ssize_t n = ::recv(fd, buf, sizeof(buf), 0);
        if (n < 0) return false;
        if (data) data->assign(buf, static_cast<size_t>(n));
        return true;
    }
};

// Loopback TCP listener on an ephemeral port.
struct TcpListener {
    int fd = -1;
    uint16_t port = 0;

    TcpListener() {
        fd = ::socket(AF_INET, SOCK_STREAM, 0);
        sockaddr_in a{};
        a.sin_family = AF_INET;
        a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        socklen_t len = sizeof(a);
        if (fd < 0 || ::bind(fd, reinterpret_cast<sockaddr*>(&a), len) != 0 || ::listen(fd, 4) != 0 ||
            ::getsockname(fd, reinterpret_cast<sockaddr*>(&a), &len) != 0) {
            fd = -1;
            return;
        }
        port = ntohs(a.sin_port);
    }
    ~TcpListener() {
        if (fd >= 0) ::close(fd);
    }
    TcpListener(const TcpListener&) = delete;
    TcpListener& operator=(const TcpListener&) = delete;

    // Waits for a connection and for its first bytes; true if both arrive in time.
    bool wait_first_bytes(std::chrono::milliseconds timeout, std::string& data) {
        pollfd p{fd, POLLIN, 0};
        if (::poll(&p, 1, static_cast<int>(timeout.count())) <= 0) return false;
        const int c = ::accept(fd, nullptr, nullptr);
        if (c < 0) return false;
        pollfd q{c, POLLIN, 0};
        bool ok = false;
        if (::poll(&q, 1, static_cast<int>(timeout.count())) > 0) {
            char buf[4096];
            const ssize_t n = ::recv(c, buf, sizeof(buf), 0);
            if (n > 0) {
                data.assign(buf, static_cast<size_t>(n));
                ok = true;
            }
        }
        ::close(c);
        return ok;
    }
};

// Path of a usable OpenSSL command line tool, or "" (tests then skip).
// DRINGG_OPENSSL overrides; Homebrew's openssl@3 is preferred over the
// platform's LibreSSL, which cannot restrict s_server protocols reliably.
inline std::string find_openssl() {
    std::vector<std::string> candidates;
    if (const char* env = std::getenv("DRINGG_OPENSSL")) candidates.emplace_back(env);
    candidates.emplace_back("/opt/homebrew/opt/openssl@3/bin/openssl");
    candidates.emplace_back("/usr/local/opt/openssl@3/bin/openssl");
    candidates.emplace_back("openssl");
    for (const auto& c : candidates) {
        const std::string cmd = "'" + c + "' version 2>/dev/null | grep -q '^OpenSSL 3'";
        if (std::system(cmd.c_str()) == 0) return c;
    }
    return "";
}

// A fresh temporary directory, removed (recursively) on destruction.
struct TempDir {
    std::string path;
    TempDir() {
        char tmpl[] = "/tmp/dringg-test-XXXXXX";
        if (const char* p = ::mkdtemp(tmpl)) path = p;
    }
    ~TempDir() {
        if (!path.empty() && path.rfind("/tmp/dringg-test-", 0) == 0) {
            const std::string cmd = "rm -rf '" + path + "'";
            if (std::system(cmd.c_str()) != 0) { /* best effort */ }
        }
    }
    TempDir(const TempDir&) = delete;
    TempDir& operator=(const TempDir&) = delete;
};

#endif // !_WIN32

// ---- CORE-030: DG_EVENT_CALL_TRANSFER ----------------------------------------------

struct TransferEvent {
    size_t index = 0;  // position in EventLog::events
    dg_call_id call_id = 0;
    dg_account_id account_id = 0;
    int32_t transfer_state = 0;
    int32_t sip_status = 0;
    std::string reason;
};

// EventLog that also keeps transfer_state (AnyEvent has no such field).
struct TransferLog : EventLog {
    std::vector<TransferEvent> transfers;  // guarded by EventLog::mutex

    static void DG_CALL callback(const dg_event* ev, void* user_data) {
        auto* self = static_cast<TransferLog*>(user_data);
        if (ev->type == DG_EVENT_CALL_TRANSFER) {
            std::lock_guard<std::mutex> lock(self->mutex);
            // The event thread is the only writer: the AnyEvent below lands at this index.
            self->transfers.push_back({self->events.size(), ev->call_id, ev->account_id, ev->transfer_state,
                                       ev->sip_status, ev->reason ? ev->reason : ""});
        }
        EventLog::callback(ev, static_cast<EventLog*>(self));
    }

    std::vector<TransferEvent> transfers_of(dg_call_id id) {
        std::lock_guard<std::mutex> lock(mutex);
        std::vector<TransferEvent> out;
        for (const auto& t : transfers) {
            if (t.call_id == id) out.push_back(t);
        }
        return out;
    }

    std::vector<int32_t> transfer_states(dg_call_id id) {
        std::vector<int32_t> out;
        for (const auto& t : transfers_of(id)) out.push_back(t.transfer_state);
        return out;
    }

    // Waits for a transfer event of `id` with `state` at event index >= `from`.
    bool wait_transfer(dg_call_id id, int32_t state, TransferEvent* found = nullptr, size_t from = 0,
                       std::chrono::milliseconds timeout = std::chrono::seconds(10)) {
        std::unique_lock<std::mutex> lock(mutex);
        return cv.wait_for(lock, timeout, [&] {
            for (const auto& t : transfers) {
                if (t.index >= from && t.call_id == id && t.transfer_state == state) {
                    if (found) *found = t;
                    return true;
                }
            }
            return false;
        });
    }
};

} // namespace dgtest
