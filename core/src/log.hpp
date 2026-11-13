// Logging: one process-wide sink (config.on_log) shared by core code and
// PJSIP. Every message is redacted before it reaches the sink.
#pragma once

#include <dringg/dringg.h>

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
void write(dg_log_level level, std::string_view message);

inline void error(std::string_view m) { write(DG_LOG_ERROR, m); }
inline void warn(std::string_view m) { write(DG_LOG_WARN, m); }
inline void info(std::string_view m) { write(DG_LOG_INFO, m); }
inline void debug(std::string_view m) { write(DG_LOG_DEBUG, m); }

// True while the calling thread is inside the on_log callback.
bool in_callback();

// Strips credential material: values of Authorization / Proxy-Authorization
// headers (including folded continuation lines) and the values of
// password= / passwd= / pwd= / secret= / response= / ha1= parameters.
std::string redact(std::string_view text);

// Level mapping between dg_log_level and PJSIP's 0..6 verbosity.
int to_pj_level(dg_log_level level);
dg_log_level from_pj_level(int pj_level);

// pj_log_func-compatible sink, used outside the PJSUA2 init..destroy window.
void pj_log_func(int level, const char* data, int len);

// New PJSUA2 LogWriter forwarding to write(); the Endpoint takes ownership.
pj::LogWriter* new_pj_writer();

} // namespace dringg::log
