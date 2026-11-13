// Library-level C ABI: versions, status strings, last error.
#include "api.hpp"
#include "error.hpp"

#include <dringg/dringg.h>

#ifndef DRINGG_VERSION_STRING
#error "DRINGG_VERSION_STRING must be defined by the build"
#endif

extern "C" {

DG_API uint32_t DG_CALL dg_abi_version(void) { return DG_ABI_VERSION; }

DG_API const char* DG_CALL dg_version_string(void) { return DRINGG_VERSION_STRING; }

DG_API const char* DG_CALL dg_status_string(dg_status s) {
    switch (dringg::abi_enum_value(s)) {
    case DG_OK: return "ok";
    case DG_ERR_INVALID_ARG: return "invalid argument";
    case DG_ERR_INVALID_STATE: return "invalid state";
    case DG_ERR_NOT_FOUND: return "not found";
    case DG_ERR_ALREADY_EXISTS: return "already exists";
    case DG_ERR_ABI_MISMATCH: return "ABI version mismatch";
    case DG_ERR_SIP: return "SIP error";
    case DG_ERR_MEDIA: return "media error";
    case DG_ERR_STORAGE: return "storage error";
    case DG_ERR_LIMIT: return "limit reached";
    case DG_ERR_INTERNAL: return "internal error";
    }
    return "unknown status";
}

DG_API const char* DG_CALL dg_last_error_message(void) { return dringg::last_error().c_str(); }

} // extern "C"
