// Boundary helpers shared by every dg_* implementation file.
#pragma once

#include "engine.hpp"
#include "error.hpp"
#include "log.hpp"

#include <cstdint>
#include <cstring>
#include <exception>
#include <string>

namespace dringg {

// Outermost wrapper of every fallible dg_* function: resets the calling
// thread's last error and guarantees no exception crosses the C ABI.
template <class Fn>
dg_status guard(Fn&& fn) noexcept {
    try {
        clear_last_error();
        // The log callback runs synchronously on arbitrary core threads; any
        // dg_* call from inside it could re-enter or deadlock (REVIEW-001 R10).
        if (log::in_callback()) {
            return fail(DG_ERR_INVALID_STATE, "dg_* functions must not be called from the log callback");
        }
        return fn();
    } catch (...) {
        // Error reporting must itself never throw (allocation failure).
        try {
            std::string message;
            dg_status status = map_exception(std::current_exception(), message);
            set_last_error(message);
            log::error("API call failed: " + message);
            return status;
        } catch (...) {
            return DG_ERR_INTERNAL;
        }
    }
}

// guard() + NULL check + run_on_engine. `fn(Engine&)` runs on the engine
// thread and returns dg_status (use fail() to attach detail text).
template <class Fn>
dg_status engine_call(dg_engine* engine, Fn&& fn) noexcept {
    return guard([&]() -> dg_status {
        if (!engine) return fail(DG_ERR_INVALID_ARG, "engine is NULL");
        Engine& impl = engine->impl;
        return impl.run_on_engine([&]() -> dg_status { return fn(impl); });
    });
}

// Raw int32 value of an ABI enum. Callers (other languages, newer/older
// cores) may pass values outside the C++ enum's range; loading such a value
// as the enum type is undefined behaviour, so it is copied out as bytes.
template <class E>
int32_t abi_enum_value(const E& value) {
    static_assert(sizeof(E) == sizeof(int32_t), "ABI enums are int32_t-sized");
    int32_t raw = 0;
    std::memcpy(&raw, &value, sizeof(raw));
    return raw;
}

// Reads a size-prefixed ABI struct: only whole fields below struct_size are
// honoured, the rest is zero-filled (native-interop.md). `src` must be non-NULL.
//
// Mechanism: struct_size is clamped to sizeof(T) and rounded DOWN to a multiple
// of alignof(T). Every ABI field is naturally aligned and at most alignof(T)
// bytes wide, so no field can straddle such a boundary: a torn pointer is
// impossible. This needs no per-struct field table, so appending fields
// (append-only evolution rule) needs no change here. Cost: a caller whose
// struct_size is not a multiple of alignof(T) loses its trailing sub-aligned
// field(s); sizeof(any real version) is always a multiple, so honest callers
// are unaffected. Sizes that cannot hold struct_size itself read nothing.
template <class T>
size_t sized_extent(const T* src) {
    uint32_t size = 0;
    std::memcpy(&size, src, sizeof(size));
    size_t usable = size < sizeof(T) ? size : sizeof(T);
    usable -= usable % alignof(T);
    return usable >= sizeof(uint32_t) ? usable : 0;
}

template <class T>
T read_sized(const T* src) {
    T out{};
    const size_t usable = sized_extent(src);
    if (usable > 0) std::memcpy(&out, src, usable);
    return out;
}

// True when read_sized(src) honours the caller's value of the field that ends
// at `field_end` (offsetof + sizeof), i.e. the caller was built against a
// header that has the field. Use it where "field absent" must not mean 0.
template <class T>
bool sized_covers(const T* src, size_t field_end) {
    return sized_extent(src) >= field_end;
}

// Validates a caller-owned size-prefixed output struct before backend work:
// checks for NULL and ensures struct_size can hold at least struct_size
// itself, returning the caller's struct_size in `out_size`.
template <class T>
dg_status validate_sized_out(const T* out, const char* name, uint32_t& out_size) {
    if (!out) return fail(DG_ERR_INVALID_ARG, std::string(name) + " is NULL");
    uint32_t size = 0;
    std::memcpy(&size, out, sizeof(size));
    if (size < sizeof(uint32_t)) return fail(DG_ERR_INVALID_ARG, std::string(name) + "->struct_size is too small");
    out_size = size;
    return DG_OK;
}

// Writes `value` into a caller-owned size-prefixed output struct: copies at
// most min(caller_size, sizeof(T)) bytes and restores `caller_size` into the
// leading uint32_t. `out` and `caller_size` must have been validated by
// validate_sized_out().
template <class T>
void write_sized(T* out, const T& value, uint32_t caller_size) {
    std::memcpy(out, &value, caller_size < sizeof(T) ? caller_size : sizeof(T));
    std::memcpy(out, &caller_size, sizeof(caller_size));
}

} // namespace dringg
