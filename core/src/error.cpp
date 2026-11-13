#include "error.hpp"

#include "log.hpp"

#include <pjmedia-audiodev/errno.h>
#include <pjmedia-videodev/errno.h>
#include <pjmedia/errno.h>
#include <pjsua2.hpp>

#include <new>
#include <stdexcept>

namespace dringg {

namespace {
thread_local std::string t_last_error;

bool in_range(int status, int start) {
    return status >= start && status < start + PJ_ERRNO_SPACE_SIZE;
}
} // namespace

void set_last_error(std::string_view message) { t_last_error = log::redact(message); }

void clear_last_error() { t_last_error.clear(); }

const std::string& last_error() { return t_last_error; }

dg_status fail(dg_status status, std::string_view message) {
    set_last_error(message);
    return status;
}

dg_status status_from_pj(int pj_status) {
    if (in_range(pj_status, PJMEDIA_ERRNO_START) || in_range(pj_status, PJMEDIA_AUDIODEV_ERRNO_START) ||
        in_range(pj_status, PJMEDIA_VIDEODEV_ERRNO_START)) {
        return DG_ERR_MEDIA;
    }
    return DG_ERR_SIP;
}

dg_status map_exception(const std::exception_ptr& ex, std::string& message) {
    try {
        std::rethrow_exception(ex);
    } catch (const pj::Error& e) {
        message = e.title + ": " + e.reason + " (pj_status " + std::to_string(e.status) + ")";
        return status_from_pj(e.status);
    } catch (const std::bad_alloc&) {
        message = "out of memory";
        return DG_ERR_INTERNAL;
    } catch (const std::exception& e) {
        message = std::string("internal error: ") + e.what();
        return DG_ERR_INTERNAL;
    } catch (...) {
        message = "internal error: unknown exception";
        return DG_ERR_INTERNAL;
    }
}

} // namespace dringg
