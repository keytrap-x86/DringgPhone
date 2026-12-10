// Shared helpers for core unit tests.
#pragma once

#include <dringg/dringg.h>

#include <algorithm>
#include <atomic>
#include <chrono>
#include <condition_variable>
#include <mutex>
#include <string>
#include <vector>

#include <doctest/doctest.h>

#include <cerrno>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <optional>
#include <random>
#include <sstream>
#include <thread>
#include <utility>

#if defined(_WIN32)
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#else
#include <arpa/inet.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <poll.h>
#include <signal.h>
#include <spawn.h>
#include <sys/file.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

extern char** environ;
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
    dg_recording_state recording_state = DG_RECORDING_NONE;
    uint32_t recording_duration_ms = 0;
    std::string recording_path;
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
        e.recording_state = static_cast<dg_recording_state>(ev->recording_state);
        e.recording_duration_ms = ev->recording_duration_ms;
        e.recording_path = ev->recording_path ? ev->recording_path : "";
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

#if defined(DRINGG_TEST_ANCHOR_PEM)
// TLS on for a test engine. The core has no OS trust store on Windows and Android
// (SYSTEM mode is refused there by design: the app passes tls_ca_file with FILE_ONLY),
// so there a test that only needs a TLS transport trusts a throwaway anchor
// (core/tests/tls/test-anchor.pem; no private key for it exists) with FILE_ONLY.
// Elsewhere: the default SYSTEM mode, unchanged.
inline void enable_tls(dg_engine_config& c) {
    c.enable_tls = 1;
#if defined(_WIN32) || defined(__ANDROID__)
    c.tls_trust_mode = DG_TLS_TRUST_FILE_ONLY;
    c.tls_ca_file = DRINGG_TEST_ANCHOR_PEM;
#endif
}
#endif

inline dg_account_config account_config(const char* user, const char* domain) {
    dg_account_config a{};
    a.struct_size = sizeof(a);
    a.username = user;
    a.domain = domain;
    return a;
}

// ---- skipping on Windows ------------------------------------------------------------
//
// The suite's skip mechanism (a doctest MESSAGE naming the reason, then return)
// for tests whose subject or harness does not exist on Windows. The rest of such
// a test is compiled out on Windows with #if !defined(_WIN32) where it needs
// POSIX-only calls. No-op elsewhere.
#if defined(_WIN32)
#define DG_SKIP_ON_WINDOWS(reason)                      \
    do {                                                \
        MESSAGE("skipped on Windows: " reason);         \
        return;                                         \
    } while (false)
#else
#define DG_SKIP_ON_WINDOWS(reason) \
    do {                           \
    } while (false)
#endif

// ---- portable sockets (POSIX descriptors / Winsock SOCKETs) --------------------------

#if defined(_WIN32)
using socket_t = SOCKET;
using sock_len_t = int;
inline constexpr socket_t kInvalidSocket = INVALID_SOCKET;
inline void close_socket(socket_t s) { ::closesocket(s); }
// Winsock needs WSAStartup before the first socket call; PJSIP does it, but
// only once an engine exists. Reference counted by Winsock: harmless twice.
inline void ensure_sockets() {
    static const bool ok = [] {
        WSADATA data;
        return ::WSAStartup(MAKEWORD(2, 2), &data) == 0;
    }();
    REQUIRE(ok);
}
inline bool wait_readable(socket_t s, int timeout_ms) {
    WSAPOLLFD p{};
    p.fd = s;
    p.events = POLLRDNORM;
    return ::WSAPoll(&p, 1, timeout_ms) > 0;
}
#else
using socket_t = int;
using sock_len_t = socklen_t;
inline constexpr socket_t kInvalidSocket = -1;
inline void close_socket(socket_t s) { ::close(s); }
inline void ensure_sockets() {}
inline bool wait_readable(socket_t s, int timeout_ms) {
    pollfd p{s, POLLIN, 0};
    return ::poll(&p, 1, timeout_ms) > 0;
}
#endif

// recv / recvfrom / sendto with the same signature on both: -1 on error.
inline long recv_some(socket_t s, void* buf, size_t len) {
    return static_cast<long>(::recv(s, static_cast<char*>(buf), static_cast<int>(len), 0));
}
inline long recv_from(socket_t s, void* buf, size_t len, sockaddr* from, sock_len_t* from_len) {
    return static_cast<long>(::recvfrom(s, static_cast<char*>(buf), static_cast<int>(len), 0, from, from_len));
}
inline long send_to(socket_t s, const void* data, size_t len, const sockaddr* to, sock_len_t to_len) {
    return static_cast<long>(::sendto(s, static_cast<const char*>(data), static_cast<int>(len), 0, to, to_len));
}

// A socket of `type` bound to 127.0.0.1:`port` (0: ephemeral); kInvalidSocket
// on failure, else `port` is set to the bound port.
inline socket_t bind_loopback(int type, uint16_t& port) {
    ensure_sockets();
    socket_t s = ::socket(AF_INET, type, 0);
    if (s == kInvalidSocket) return kInvalidSocket;
    sockaddr_in a{};
    a.sin_family = AF_INET;
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    a.sin_port = htons(port);
    sock_len_t len = sizeof(a);
    if (::bind(s, reinterpret_cast<sockaddr*>(&a), len) != 0 ||
        ::getsockname(s, reinterpret_cast<sockaddr*>(&a), &len) != 0) {
        close_socket(s);
        return kInvalidSocket;
    }
    port = ntohs(a.sin_port);
    return s;
}

// Loopback UDP socket on an ephemeral port; tells whether anything arrives.
struct UdpSink {
    socket_t fd = kInvalidSocket;
    uint16_t port = 0;

    UdpSink() { fd = bind_loopback(SOCK_DGRAM, port); }
    ~UdpSink() {
        if (valid()) close_socket(fd);
    }
    UdpSink(const UdpSink&) = delete;
    UdpSink& operator=(const UdpSink&) = delete;
    bool valid() const { return fd != kInvalidSocket; }

    // True (and the payload in `data`) if a datagram arrives within `timeout`.
    bool wait_datagram(std::chrono::milliseconds timeout, std::string* data = nullptr) {
        if (!wait_readable(fd, static_cast<int>(timeout.count()))) return false;
        char buf[4096];
        const long n = recv_some(fd, buf, sizeof(buf));
        if (n < 0) return false;
        if (data) data->assign(buf, static_cast<size_t>(n));
        return true;
    }
};

// Loopback TCP listener on an ephemeral port.
struct TcpListener {
    socket_t fd = kInvalidSocket;
    uint16_t port = 0;

    TcpListener() {
        fd = bind_loopback(SOCK_STREAM, port);
        if (valid() && ::listen(fd, 4) != 0) {
            close_socket(fd);
            fd = kInvalidSocket;
        }
    }
    ~TcpListener() {
        if (valid()) close_socket(fd);
    }
    TcpListener(const TcpListener&) = delete;
    TcpListener& operator=(const TcpListener&) = delete;
    bool valid() const { return fd != kInvalidSocket; }

    // Waits for a connection and for its first bytes; true if both arrive in time.
    bool wait_first_bytes(std::chrono::milliseconds timeout, std::string& data) {
        if (!wait_readable(fd, static_cast<int>(timeout.count()))) return false;
        const socket_t c = ::accept(fd, nullptr, nullptr);
        if (c == kInvalidSocket) return false;
        bool ok = false;
        if (wait_readable(c, static_cast<int>(timeout.count()))) {
            char buf[4096];
            const long n = recv_some(c, buf, sizeof(buf));
            if (n > 0) {
                data.assign(buf, static_cast<size_t>(n));
                ok = true;
            }
        }
        close_socket(c);
        return ok;
    }
};

// ---- openssl command line tool (POSIX shell harness) ------------------------------------

#if !defined(_WIN32)
// Path of a usable OpenSSL command line tool, or "" (tests then skip).
// DRINGG_OPENSSL overrides; Homebrew's openssl@3 is preferred over the
// platform's LibreSSL, which cannot restrict s_server protocols reliably.
// POSIX only: the tests drive it through /bin/sh pipelines ("sleep 60 | openssl
// s_server ... &"); on Windows they skip (DG_SKIP_ON_WINDOWS).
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
#endif

// ---- temporary directories ------------------------------------------------------------

// UTF-8 text of a path (the C ABI's encoding for file names), and back.
inline std::string utf8_path(const std::filesystem::path& p) {
    const auto u8 = p.u8string();
    return std::string(u8.begin(), u8.end());
}
inline std::filesystem::path path_from_utf8(const std::string& s) {
    return std::filesystem::path(std::u8string(s.begin(), s.end()));
}

// A fresh directory under the system temporary directory whose name starts with
// `prefix`; "" on failure.
inline std::string make_temp_dir(const std::string& prefix) {
#if defined(_WIN32)
    std::error_code ec;
    const std::filesystem::path base = std::filesystem::temp_directory_path(ec);
    if (ec) return "";
    std::random_device rd;
    for (int attempt = 0; attempt < 100; ++attempt) {
        char suffix[16];
        std::snprintf(suffix, sizeof(suffix), "%08x", static_cast<unsigned>(rd()));
        const std::filesystem::path p = base / (prefix + suffix);
        if (std::filesystem::create_directory(p, ec)) return utf8_path(p);
    }
    return "";
#else
    const std::string tmpl = (std::filesystem::temp_directory_path() / (prefix + "XXXXXX")).string();
    std::vector<char> dir(tmpl.begin(), tmpl.end());
    dir.push_back('\0');
    const char* made = ::mkdtemp(dir.data());
    return made ? std::string(made) : std::string();
#endif
}

// A fresh temporary directory, removed (recursively) on destruction.
struct TempDir {
    std::string path;
#if defined(_WIN32)
    TempDir() : path(make_temp_dir("dringg-test-")) {}
    ~TempDir() {
        std::error_code ec;
        if (!path.empty() && path_from_utf8(path).filename().u8string().rfind(u8"dringg-test-", 0) == 0) {
            std::filesystem::remove_all(path_from_utf8(path), ec);  // best effort
        }
    }
#elif defined(__ANDROID__)
    // Android has no /tmp: the directory comes from TMPDIR (temp_directory_path), e.g. /data/local/tmp/...
    TempDir() : path(make_temp_dir("dringg-test-")) {}
    ~TempDir() {
        const std::string base = (std::filesystem::temp_directory_path() / "dringg-test-").string();
        if (!path.empty() && path.rfind(base, 0) == 0 && path.find('\'') == std::string::npos) {
            const std::string cmd = "rm -rf '" + path + "'";
            if (std::system(cmd.c_str()) != 0) { /* best effort */ }
        }
    }
#else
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
#endif
    TempDir(const TempDir&) = delete;
    TempDir& operator=(const TempDir&) = delete;
};

// ---- UDP ports for SIPp peers and fixed engine ports -------------------------------
//
// Test processes run in parallel (ctest -j8). A port found free with bind(0)
// and released again (the former free_udp_port()) can be handed to any other
// process's bind(0) before SIPp or the engine binds it, so the later bind
// failed now and then (dg_engine_create -> DG_ERR_SIP, SIPp exit 254 "Unable to
// bind main socket"). reserve_udp_port() instead takes ports from a range BELOW
// every kernel ephemeral range (macOS 49152-65535, Linux default 32768-60999,
// Windows 49152-65535), so no bind(0) anywhere can be given one, and reserves
// each port across processes with an exclusive lock on a per-port lock file
// (flock(); Windows: LockFileEx) that this process holds until it exits. A port
// some unrelated program has bound (or Windows has excluded) is skipped (a bind
// probe).

inline constexpr uint16_t kReservedPortBase = 21000;
inline constexpr uint16_t kReservedPortCount = 8000;  // 21000-28999

// Opens `path` (created if missing) and locks it exclusively without waiting;
// false if another process holds it. On success `out` keeps it locked until it
// is closed with close_lock_file() -- or until the process exits.
#if defined(_WIN32)
using lock_file_t = HANDLE;
inline bool try_lock_file(const std::filesystem::path& path, lock_file_t& out) {
    HANDLE h = ::CreateFileW(path.wstring().c_str(), GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE,
                             nullptr, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return false;
    OVERLAPPED at{};
    if (!::LockFileEx(h, LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &at)) {
        ::CloseHandle(h);
        return false;
    }
    out = h;
    return true;
}
inline void close_lock_file(lock_file_t h) { ::CloseHandle(h); }
#else
using lock_file_t = int;
inline bool try_lock_file(const std::filesystem::path& path, lock_file_t& out) {
    const int fd = ::open(path.string().c_str(), O_CREAT | O_RDWR | O_CLOEXEC, 0600);
    if (fd < 0) return false;
    if (::flock(fd, LOCK_EX | LOCK_NB) != 0) {  // another test process holds it
        ::close(fd);
        return false;
    }
    out = fd;
    return true;
}
inline void close_lock_file(lock_file_t fd) { ::close(fd); }
#endif

inline unsigned process_id() {
#if defined(_WIN32)
    return static_cast<unsigned>(::GetCurrentProcessId());
#else
    return static_cast<unsigned>(::getpid());
#endif
}

inline uint16_t reserve_udp_port() {
    static std::mutex mutex;
    static unsigned next = 0;
    std::lock_guard<std::mutex> lock(mutex);
    const std::filesystem::path dir = std::filesystem::temp_directory_path() / "dringg-test-ports";
    std::error_code ec;
    std::filesystem::create_directories(dir, ec);
    if (next == 0) next = process_id() * 7919u;  // spread processes over the range
    for (unsigned attempt = 0; attempt < kReservedPortCount; ++attempt) {
        const uint16_t port = static_cast<uint16_t>(kReservedPortBase + (next++ % kReservedPortCount));
        lock_file_t lock_file{};
        if (!try_lock_file(dir / (std::to_string(port) + ".lock"), lock_file)) continue;
        uint16_t probe_port = port;
        const socket_t probe = bind_loopback(SOCK_DGRAM, probe_port);
        if (probe == kInvalidSocket) {  // used outside the test suite
            close_lock_file(lock_file);
            continue;
        }
        close_socket(probe);
        return port;  // the lock file stays locked until this process exits
    }
    FAIL("no free UDP port in the reserved test range");
    return 0;
}

// ---- child processes (SIPp) -----------------------------------------------------------

inline std::optional<std::string> find_on_path(const std::string& exe) {
    const char* path = std::getenv("PATH");
    if (!path) return std::nullopt;
    std::stringstream ss(path);
    std::string dir;
#if defined(_WIN32)
    while (std::getline(ss, dir, ';')) {
        if (dir.empty()) continue;
        for (const char* ext : {"", ".exe"}) {
            const std::filesystem::path candidate = path_from_utf8(dir) / (exe + ext);
            std::error_code ec;
            if (std::filesystem::is_regular_file(candidate, ec)) return utf8_path(candidate);
        }
    }
#else
    while (std::getline(ss, dir, ':')) {
        if (dir.empty()) continue;
        const std::string candidate = dir + "/" + exe;
        if (::access(candidate.c_str(), X_OK) == 0) return candidate;
    }
#endif
    return std::nullopt;
}

inline bool sipp_available() {
    static const bool available = find_on_path("sipp").has_value();
    if (!available) MESSAGE("sipp is not on PATH: SIPp test skipped");
    return available;
}

#if defined(DRINGG_SIPP_SCENARIO_DIR)
inline std::string scenario(const char* name) { return std::string(DRINGG_SIPP_SCENARIO_DIR) + "/" + name; }
#endif

// A child process (looked up on PATH) with stdin/stdout/stderr on the null
// device: posix_spawnp on POSIX, CreateProcessW on Windows.
class ChildProcess {
public:
    ChildProcess() = default;
    ~ChildProcess() { kill(); }
    ChildProcess(const ChildProcess&) = delete;
    ChildProcess& operator=(const ChildProcess&) = delete;

    bool running() const {
#if defined(_WIN32)
        return process_ != nullptr;
#else
        return pid_ > 0;
#endif
    }

    // False if it could not be started.
    bool start(std::vector<std::string> args) {
        if (running() || args.empty()) return false;
#if defined(_WIN32)
        const std::optional<std::string> exe = find_on_path(args[0]);
        if (!exe) return false;
        std::wstring cmdline;
        for (const auto& a : args) {
            if (!cmdline.empty()) cmdline += L' ';
            cmdline += quote(path_from_utf8(a).wstring());
        }
        SECURITY_ATTRIBUTES inherit{sizeof(SECURITY_ATTRIBUTES), nullptr, TRUE};
        HANDLE nul = ::CreateFileW(L"NUL", GENERIC_READ | GENERIC_WRITE, FILE_SHARE_READ | FILE_SHARE_WRITE, &inherit,
                                   OPEN_EXISTING, 0, nullptr);
        if (nul == INVALID_HANDLE_VALUE) return false;
        STARTUPINFOW si{};
        si.cb = sizeof(si);
        si.dwFlags = STARTF_USESTDHANDLES;
        si.hStdInput = si.hStdOutput = si.hStdError = nul;
        PROCESS_INFORMATION pi{};
        const std::wstring app = path_from_utf8(*exe).wstring();
        const BOOL ok = ::CreateProcessW(app.c_str(), cmdline.data(), nullptr, nullptr, TRUE, CREATE_NO_WINDOW, nullptr,
                                         nullptr, &si, &pi);
        ::CloseHandle(nul);
        if (!ok) return false;
        ::CloseHandle(pi.hThread);
        process_ = pi.hProcess;
        return true;
#else
        std::vector<char*> argv;
        for (auto& a : args) argv.push_back(a.data());
        argv.push_back(nullptr);
        posix_spawn_file_actions_t actions;
        posix_spawn_file_actions_init(&actions);
        posix_spawn_file_actions_addopen(&actions, STDIN_FILENO, "/dev/null", O_RDONLY, 0);
        posix_spawn_file_actions_addopen(&actions, STDOUT_FILENO, "/dev/null", O_WRONLY, 0);
        posix_spawn_file_actions_addopen(&actions, STDERR_FILENO, "/dev/null", O_WRONLY, 0);
        const int rc = ::posix_spawnp(&pid_, args[0].c_str(), &actions, nullptr, argv.data(), environ);
        posix_spawn_file_actions_destroy(&actions);
        if (rc != 0) pid_ = -1;
        return rc == 0;
#endif
    }

    // Ends it at once (SIGKILL / TerminateProcess) and reaps it.
    void kill() {
        if (!running()) return;
#if defined(_WIN32)
        ::TerminateProcess(process_, 137);
        ::WaitForSingleObject(process_, INFINITE);
        ::CloseHandle(process_);
        process_ = nullptr;
#else
        ::kill(pid_, SIGKILL);
        int status = 0;
        ::waitpid(pid_, &status, 0);
        pid_ = -1;
#endif
    }

    // Its exit status (128 + signal when killed by one), -1 on timeout.
    int wait(std::chrono::milliseconds timeout) {
        const auto deadline = std::chrono::steady_clock::now() + timeout;
        while (running()) {
#if defined(_WIN32)
            if (::WaitForSingleObject(process_, 0) == WAIT_OBJECT_0) {
                DWORD code = 0;
                ::GetExitCodeProcess(process_, &code);
                ::CloseHandle(process_);
                process_ = nullptr;
                return static_cast<int>(code);
            }
#else
            int status = 0;
            if (::waitpid(pid_, &status, WNOHANG) == pid_) {
                pid_ = -1;
                return WIFEXITED(status) ? WEXITSTATUS(status) : 128 + WTERMSIG(status);
            }
#endif
            if (std::chrono::steady_clock::now() > deadline) break;
            std::this_thread::sleep_for(std::chrono::milliseconds(50));
        }
        return -1;
    }

private:
#if defined(_WIN32)
    // One argument quoted for CommandLineToArgvW / the MSVC runtime.
    static std::wstring quote(const std::wstring& arg) {
        if (!arg.empty() && arg.find_first_of(L" \t\"") == std::wstring::npos) return arg;
        std::wstring out = L"\"";
        size_t backslashes = 0;
        for (wchar_t c : arg) {
            if (c == L'\\') {
                ++backslashes;
                continue;
            }
            out.append(c == L'"' ? backslashes * 2 + 1 : backslashes, L'\\');
            backslashes = 0;
            out += c;
        }
        out.append(backslashes * 2, L'\\');
        return out + L"\"";
    }
    HANDLE process_ = nullptr;
#else
    pid_t pid_ = -1;
#endif
};

using SippKeys = std::vector<std::pair<std::string, std::string>>;

// One SIPp process running one call of a scenario, bound to `port` (use
// reserve_udp_port()).
class Sipp {
public:
    // `remote`: host:port for UAC scenarios, empty for UAS scenarios.
    // `extra`: further SIPp options (e.g. {"-d", "1500"} for <pause/>).
    Sipp(const std::string& scenario_file, uint16_t port, const SippKeys& keys, const std::string& remote = {},
         const std::vector<std::string>& extra = {}) {
        dir_ = make_temp_dir("dringg-sipp-");
        REQUIRE(!dir_.empty());
        error_file_ = dir_ + "/errors.log";
        message_file_ = dir_ + "/messages.log";
        std::vector<std::string> args = {"sipp",
                                         "-sf", scenario_file,
                                         "-i", "127.0.0.1",
                                         "-p", std::to_string(port),
                                         "-t", "u1",
                                         "-m", "1",
                                         "-nostdin",
                                         "-timeout", "30",
                                         "-timeout_error",
                                         "-recv_timeout", "10000",
                                         "-trace_err", "-error_file", error_file_,
                                         "-trace_msg", "-message_file", message_file_};
        for (const auto& [k, v] : keys) {
            args.push_back("-key");
            args.push_back(k);
            args.push_back(v);
        }
        // SIPp keeps the FIRST -i / -t / -m: an option given in `extra`
        // (CORE-041: "-i ::1", "-t t1", "-m 1000") replaces the default above.
        for (const char* opt : {"-i", "-t", "-m"}) {
            if (std::find(extra.begin(), extra.end(), opt) == extra.end()) continue;
            auto it = std::find(args.begin(), args.end(), opt);
            args.erase(it, it + 2);
        }
        args.insert(args.end(), extra.begin(), extra.end());
        if (!remote.empty()) args.push_back(remote);
        REQUIRE(process_.start(std::move(args)));
        // Usually lets SIPp bind its port before the core sends anything. Not
        // load-bearing: a UAS that starts late gets PJSIP's INVITE
        // retransmission (500 ms, 1 s, 2 s, ...); a UAC sends to the engine,
        // which is already up.
        std::this_thread::sleep_for(std::chrono::milliseconds(300));
    }

    ~Sipp() {
        process_.kill();
        std::remove(error_file_.c_str());
        std::remove(message_file_.c_str());
        std::error_code ec;
        std::filesystem::remove(path_from_utf8(dir_), ec);
    }
    Sipp(const Sipp&) = delete;
    Sipp& operator=(const Sipp&) = delete;

    // SIPp's exit status (0: the scenario passed), -1 on timeout (killed).
    int wait(std::chrono::seconds timeout = std::chrono::seconds(20)) { return process_.wait(timeout); }

    // Diagnostics for a failed scenario.
    std::string report() const {
        return "--- sipp errors ---\n" + slurp(error_file_) + "--- sipp messages ---\n" + slurp(message_file_);
    }

private:
    static std::string slurp(const std::string& path) {
        std::ifstream in(path_from_utf8(path));
        std::stringstream ss;
        ss << in.rdbuf();
        return ss.str();
    }

    ChildProcess process_;
    std::string dir_;
    std::string error_file_;
    std::string message_file_;
};

#define CHECK_SIPP_PASSED(sipp)                                  \
    do {                                                         \
        const int sipp_status_ = (sipp).wait();                  \
        if (sipp_status_ != 0) MESSAGE((sipp).report());         \
        CHECK(sipp_status_ == 0);                                \
    } while (false)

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
