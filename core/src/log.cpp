#include "log.hpp"

#include <pjsua2.hpp>

#include <algorithm>
#include <array>
#include <atomic>
#include <cctype>
#include <charconv>
#include <condition_variable>
#include <cstdio>
#include <cstring>
#include <mutex>

namespace dringg::log {

namespace {

struct Sink {
    dg_log_cb cb = nullptr;
    void* user_data = nullptr;
    dg_log_level level = DG_LOG_INFO;
};

std::mutex g_sink_mutex;
std::condition_variable g_sink_cv;
Sink g_sink;                               // guarded by g_sink_mutex
size_t g_active_callbacks = 0;             // guarded by g_sink_mutex
std::atomic<int> g_level{0};               // fast-path filter; 0 => no sink
thread_local int t_callback_depth = 0;

struct CallbackDepthGuard {
    CallbackDepthGuard() { ++t_callback_depth; }
    ~CallbackDepthGuard() { --t_callback_depth; }
    CallbackDepthGuard(const CallbackDepthGuard&) = delete;
    CallbackDepthGuard& operator=(const CallbackDepthGuard&) = delete;
};

constexpr std::string_view kRedacted = "<redacted>";
constexpr std::array<std::string_view, 2> kSecretHeaders = {
    "authorization", "x-dringg-call-token"};
constexpr std::array<std::string_view, 11> kSecretKeys = {
    "password", "passwd", "pwd", "secret", "response", "ha1", "nonce", "cnonce", "nextnonce", "opaque", "pn-prid"};

bool is_word(char c) { return std::isalnum(static_cast<unsigned char>(c)) != 0 || c == '_'; }
bool is_eol(char c) { return c == '\r' || c == '\n'; }
bool is_blank(char c) { return c == ' ' || c == '\t'; }
bool is_value_delim(char c) {
    return std::isspace(static_cast<unsigned char>(c)) != 0 || c == ',' || c == ';' || c == '&' ||
           c == ')' || c == '>' || c == '"' || c == '\'';
}

bool starts_with_ci(std::string_view s, size_t pos, std::string_view word) {
    if (pos + word.size() > s.size()) return false;
    for (size_t k = 0; k < word.size(); ++k) {
        if (std::tolower(static_cast<unsigned char>(s[pos + k])) != word[k]) return false;
    }
    return true;
}

size_t line_end(std::string_view s, size_t pos) {
    while (pos < s.size() && !is_eol(s[pos])) ++pos;
    return pos;
}

size_t skip_blanks(std::string_view s, size_t pos) {
    while (pos < s.size() && is_blank(s[pos])) ++pos;
    return pos;
}

// Sensitive SIP headers ("Authorization:", "Proxy-Authorization:",
// "X-Dringg-Call-Token:") at `i`: emits the header name and a placeholder,
// returns the index after the (possibly folded) header value.
bool redact_secret_header(std::string_view in, size_t i, std::string& out, size_t& next) {
    for (std::string_view header : kSecretHeaders) {
        if (!starts_with_ci(in, i, header)) continue;
        size_t colon = skip_blanks(in, i + header.size());
        if (colon >= in.size() || in[colon] != ':') continue;
        out.append(in.substr(i, colon + 1 - i));
        out += ' ';
        out += kRedacted;
        size_t end = line_end(in, colon + 1);
        for (;;) {  // RFC 3261 header folding: continuation lines start with SP/HT
            size_t m = end;
            if (m < in.size() && in[m] == '\r') ++m;
            if (m < in.size() && in[m] == '\n') ++m;
            if (m == end || m >= in.size() || !is_blank(in[m])) break;
            end = line_end(in, m);
        }
        next = end;
        return true;
    }
    return false;
}

// key=value / key="value" / "key":"value" at `i` for a credential key.
bool redact_key_value(std::string_view in, size_t i, std::string& out, size_t& next) {
    for (std::string_view key : kSecretKeys) {
        if (!starts_with_ci(in, i, key)) continue;
        size_t j = i + key.size();
        if (j < in.size() && is_word(in[j])) continue;
        bool json_key = i > 0 && in[i - 1] == '"' && j < in.size() && in[j] == '"';
        if (json_key) ++j;
        size_t k = skip_blanks(in, j);
        if (k >= in.size() || !(in[k] == '=' || (json_key && in[k] == ':'))) continue;
        k = skip_blanks(in, k + 1);
        out.append(in.substr(i, k - i));
        if (k < in.size() && (in[k] == '"' || in[k] == '\'')) {
            char quote = in[k];
            size_t close = k + 1;
            while (close < in.size() && !is_eol(in[close])) {
                if (in[close] == '\\' && close + 1 < in.size() && !is_eol(in[close + 1])) {
                    close += 2;
                    continue;
                }
                if (in[close] == quote) break;
                ++close;
            }
            const bool found = close < in.size() && in[close] == quote;
            out += quote;
            out += kRedacted;
            if (!found) {
                next = close;
            } else {
                out += quote;
                next = close + 1;
            }
            return true;
        }
        size_t e = k;
        while (e < in.size() && !is_value_delim(in[e])) ++e;
        if (e > k) out += kRedacted;
        next = e;
        return true;
    }
    return false;
}

bool is_b64(char c) { return std::isalnum(static_cast<unsigned char>(c)) != 0 || c == '+' || c == '/' || c == '='; }

// SRTP master key material: SDES "inline:<b64>|lifetime|mki" and PJSIP's
// "TX: <suite> key=<b64>" trace lines (transport_srtp.c).
bool redact_srtp_key(std::string_view in, size_t i, std::string& out, size_t& next) {
    size_t min_len = 0;
    std::string_view tag;
    if (starts_with_ci(in, i, "inline:")) {
        tag = "inline:";
        min_len = 1;
    } else if (starts_with_ci(in, i, "key=")) {
        tag = "key=";
        min_len = 16;  // real keys are >= 28 chars; leaves "key=value" prose alone
    } else {
        return false;
    }
    size_t e = i + tag.size();
    size_t b = e;
    while (e < in.size() && is_b64(in[e])) ++e;
    if (e - b < min_len) return false;
    out.append(in.substr(i, tag.size()));
    out += kRedacted;
    next = e;
    return true;
}

// "sip:user:password@host" / "sips:...": drops the password component.
bool redact_uri_password(std::string_view in, size_t i, std::string& out, size_t& next) {
    size_t scheme = starts_with_ci(in, i, "sips:") ? 5 : starts_with_ci(in, i, "sip:") ? 4 : 0;
    if (scheme == 0) return false;
    size_t colon = std::string_view::npos;
    size_t j = i + scheme;
    for (; j < in.size(); ++j) {
        char c = in[j];
        if (c == '@') break;
        if (std::isspace(static_cast<unsigned char>(c)) != 0 || c == '<' || c == '>' || c == '"' ||
            c == '\'' || c == '/' || c == '?') {
            return false;
        }
        if (c == ':' && colon == std::string_view::npos) colon = j;
    }
    if (j >= in.size() || colon == std::string_view::npos) return false;
    out.append(in.substr(i, colon + 1 - i));
    out += kRedacted;
    next = j;  // the '@' is copied by the main loop
    return true;
}

class PjWriter final : public pj::LogWriter {
public:
    void write(const pj::LogEntry& entry) override {
        // Called from PJSIP C code on any thread: nothing may escape.
        try {
            log::write(from_pj_level(entry.level), entry.msg);
        } catch (...) {
        }
    }
};

} // namespace

void install(dg_log_cb cb, void* user_data, dg_log_level level) {
    std::lock_guard<std::mutex> lock(g_sink_mutex);
    g_sink = Sink{cb, user_data, level};
    g_level.store(cb ? static_cast<int>(level) : 0, std::memory_order_release);
}

void uninstall() {
    std::unique_lock<std::mutex> lock(g_sink_mutex);
    g_sink = Sink{};
    g_level.store(0, std::memory_order_release);
    g_sink_cv.wait(lock, [] { return g_active_callbacks == 0; });
}

bool enabled(dg_log_level level) {
    return static_cast<int>(level) <= g_level.load(std::memory_order_acquire);
}

void write(dg_log_level level, std::string_view message) noexcept {
    if (!enabled(level)) return;
    Sink sink;
    try {
        std::lock_guard<std::mutex> lock(g_sink_mutex);
        if (!g_sink.cb || level > g_sink.level) return;
        sink = g_sink;
        ++g_active_callbacks;
    } catch (...) {
        return;
    }
    struct ActiveGuard {
        ~ActiveGuard() noexcept {
            try {
                std::lock_guard<std::mutex> lock(g_sink_mutex);
                if (--g_active_callbacks == 0) g_sink_cv.notify_all();
            } catch (...) {
            }
        }
    } active_guard;

    try {  // allocation in redact()/string ops and the app's callback may throw
        std::string text = redact(message);
        while (!text.empty() && is_eol(text.back())) text.pop_back();

        CallbackDepthGuard guard;
        sink.cb(level, text.c_str(), sink.user_data);
    } catch (...) {
        // The sink itself failed; it cannot be used to report its own failure.
        std::fputs("dringg: log sink failed with an exception\n", stderr);
    }
}

bool in_callback() { return t_callback_depth > 0; }

Piece::Piece(long long v) noexcept {
    const auto r = std::to_chars(buf_, buf_ + sizeof(buf_), v);
    view_ = std::string_view(buf_, r.ec == std::errc() ? static_cast<std::size_t>(r.ptr - buf_) : 0);
}

Piece::Piece(unsigned long long v) noexcept {
    const auto r = std::to_chars(buf_, buf_ + sizeof(buf_), v);
    view_ = std::string_view(buf_, r.ec == std::errc() ? static_cast<std::size_t>(r.ptr - buf_) : 0);
}

void write_pieces(dg_log_level level, std::initializer_list<Piece> pieces) noexcept {
    if (!enabled(level)) return;
    char buf[kSafeMessageMax];
    std::size_t used = 0;
    for (const Piece& p : pieces) {
        const std::string_view v = p.view();
        const std::size_t n = std::min(v.size(), sizeof(buf) - used);
        if (n > 0) std::memcpy(buf + used, v.data(), n);
        used += n;
        if (used == sizeof(buf)) break;
    }
    write(level, std::string_view(buf, used));
}

std::string redact(std::string_view in) {
    std::string out;
    out.reserve(in.size());
    size_t i = 0;
    while (i < in.size()) {
        size_t next = 0;
        bool boundary = i == 0 || !is_word(in[i - 1]);
        if (boundary && (redact_secret_header(in, i, out, next) || redact_key_value(in, i, out, next) ||
                          redact_srtp_key(in, i, out, next) || redact_uri_password(in, i, out, next))) {
            i = next;
            continue;
        }
        out += in[i++];
    }
    return out;
}

int to_pj_level(dg_log_level level) {
    switch (level) {
    case DG_LOG_ERROR: return 1;
    case DG_LOG_WARN: return 2;
    case DG_LOG_INFO: return 3;
    case DG_LOG_DEBUG: return 4;
    case DG_LOG_TRACE: return 6;
    }
    return 3;
}

dg_log_level from_pj_level(int pj_level) {
    if (pj_level <= 1) return DG_LOG_ERROR;
    if (pj_level == 2) return DG_LOG_WARN;
    if (pj_level == 3) return DG_LOG_INFO;
    if (pj_level == 4) return DG_LOG_DEBUG;
    return DG_LOG_TRACE;
}

void pj_log_func(int level, const char* data, int len) {
    if (!data || len <= 0) return;
    write(from_pj_level(level), std::string_view(data, static_cast<size_t>(len)));
}

pj::LogWriter* new_pj_writer() { return new PjWriter(); }

} // namespace dringg::log
