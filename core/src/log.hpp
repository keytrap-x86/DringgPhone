// Logging: one process-wide sink (config.on_log) shared by core code and
// PJSIP. Every message is redacted before it reaches the sink.
#pragma once

#include <dringg/dringg.h>

#include <cstddef>
#include <initializer_list>
#include <string>
#include <string_view>

namespace pj {
class LogWriter;
}

namespace dringg::log {

// Installed by dg_engine_create before any thread starts, removed by
// dg_engine_destroy after all threads are joined. cb may be NULL.
void install(dg_log_cb cb, void* user_data, dg_log_level level);
void uninstall();

bool enabled(dg_log_level level);
// Never throws (allocation failures and exceptions from the sink are contained).
void write(dg_log_level level, std::string_view message) noexcept;

inline void error(std::string_view m) noexcept { write(DG_LOG_ERROR, m); }
inline void warn(std::string_view m) noexcept { write(DG_LOG_WARN, m); }
inline void info(std::string_view m) noexcept { write(DG_LOG_INFO, m); }
inline void debug(std::string_view m) noexcept { write(DG_LOG_DEBUG, m); }

// Non-allocating message composition for noexcept functions and catch handlers
// (REVIEW-001 R20 residual): `std::string("a") + b` there terminates the
// process when the allocation fails. safe::warn({"call ", id, ": failed: ", why})
// joins the pieces in a fixed stack buffer (cut at kSafeMessageMax bytes) and
// hands it to write(); nothing is allocated before write(), which contains its
// own failures. A Piece only views its text: pass strings that outlive the call.
inline constexpr std::size_t kSafeMessageMax = 512;

class Piece {
public:
    Piece(std::string_view s) noexcept : view_(s) {}
    Piece(const char* s) noexcept : view_(s ? std::string_view(s) : std::string_view()) {}
    Piece(const std::string& s) noexcept : view_(s) {}
    Piece(long long v) noexcept;
    Piece(unsigned long long v) noexcept;
    Piece(int v) noexcept : Piece(static_cast<long long>(v)) {}
    Piece(long v) noexcept : Piece(static_cast<long long>(v)) {}
    Piece(unsigned v) noexcept : Piece(static_cast<unsigned long long>(v)) {}
    Piece(unsigned long v) noexcept : Piece(static_cast<unsigned long long>(v)) {}
    Piece(const Piece&) = delete;  // view_ may point into buf_
    Piece& operator=(const Piece&) = delete;
    std::string_view view() const noexcept { return view_; }

private:
    char buf_[24] = {};
    std::string_view view_;
};

void write_pieces(dg_log_level level, std::initializer_list<Piece> pieces) noexcept;

namespace safe {
inline void error(std::initializer_list<Piece> p) noexcept { write_pieces(DG_LOG_ERROR, p); }
inline void warn(std::initializer_list<Piece> p) noexcept { write_pieces(DG_LOG_WARN, p); }
inline void info(std::initializer_list<Piece> p) noexcept { write_pieces(DG_LOG_INFO, p); }
inline void debug(std::initializer_list<Piece> p) noexcept { write_pieces(DG_LOG_DEBUG, p); }
} // namespace safe

// True while the calling thread is inside the on_log callback.
bool in_callback();

// Strips credential and token material: values of Authorization /
// Proxy-Authorization / X-Dringg-Call-Token headers (including folded
// continuation lines); the values of password= / passwd= / pwd= / secret= /
// response= / ha1= / nonce= / cnonce= / nextnonce= / opaque= / pn-prid=
// parameters (and their JSON forms); SRTP master keys (SDP "inline:<b64>",
// PJSIP trace "key=<b64>"); and the password in "sip:user:password@host" URIs.
std::string redact(std::string_view text);

// Level mapping between dg_log_level and PJSIP's 0..6 verbosity.
int to_pj_level(dg_log_level level);
dg_log_level from_pj_level(int pj_level);

// pj_log_func-compatible sink, used outside the PJSUA2 init..destroy window.
void pj_log_func(int level, const char* data, int len);

// New PJSUA2 LogWriter forwarding to write(); the Endpoint takes ownership.
pj::LogWriter* new_pj_writer();

} // namespace dringg::log
