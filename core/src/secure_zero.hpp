// Wipes secret material so the compiler cannot elide the stores.
#pragma once

#include <cstddef>
#include <string>

#if defined(_WIN32)
#  include <windows.h>
#endif

namespace dringg {

inline void secure_zero(void* data, std::size_t size) noexcept {
    if (!data || size == 0) return;
#if defined(_WIN32)
    SecureZeroMemory(data, size);
#else
    // Volatile stores plus a compiler barrier: the writes cannot be removed
    // as dead stores even if the buffer is freed right afterwards.
    volatile unsigned char* p = static_cast<volatile unsigned char*>(data);
    for (std::size_t i = 0; i < size; ++i) p[i] = 0;
    __asm__ __volatile__("" : : "r"(data) : "memory");
#endif
}

// Zeroes the characters of `s` and empties it.
inline void secure_clear(std::string& s) noexcept {
    secure_zero(s.data(), s.size());
    s.clear();
}

} // namespace dringg
