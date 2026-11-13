// Error detail storage (thread-local, see dg_last_error_message) and the
// exception -> dg_status mapping used at every ABI boundary.
#pragma once

#include <dringg/dringg.h>

#include <exception>
#include <string>
#include <string_view>

namespace dringg {

// Detail text for the calling thread. Stored redacted.
void set_last_error(std::string_view message);
void clear_last_error();
const std::string& last_error();

// set_last_error(message) and return status; convenience for API code.
dg_status fail(dg_status status, std::string_view message);

// Maps a PJSIP pj_status_t to DG_ERR_MEDIA (pjmedia ranges) or DG_ERR_SIP.
dg_status status_from_pj(int pj_status);

// Maps an exception to a dg_status and fills `message`:
// pj::Error -> SIP/MEDIA, std::bad_alloc / std::exception / unknown -> INTERNAL.
dg_status map_exception(const std::exception_ptr& ex, std::string& message);

} // namespace dringg
