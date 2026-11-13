// Header-only input validators for strings that end up in SIP headers or in
// PJSIP configuration. account_manager.cpp could adopt valid_host_port().
#pragma once

#include <cctype>
#include <cstddef>
#include <cstdint>
#include <string_view>

namespace dringg::validation {

inline bool has_control_chars(std::string_view s) {
    for (char c : s) {
        unsigned char u = static_cast<unsigned char>(c);
        if (u < 0x20 || u == 0x7f) return true;
    }
    return false;
}

// User-Agent header value: bounded, no control characters (CR/LF would inject
// headers into every request).
inline bool valid_user_agent(std::string_view s, size_t max_len = 128) {
    return s.size() <= max_len && !has_control_chars(s);
}

// Paths: only embedded control characters are rejected (and an absurd length).
inline bool valid_path(std::string_view s) { return s.size() <= 4096 && !has_control_chars(s); }

// Decimal port 1..65535, digits only (no sign, no whitespace, at most 5 digits).
inline bool parse_port(std::string_view s, uint16_t& out) {
    if (s.empty() || s.size() > 5) return false;
    unsigned value = 0;
    for (char c : s) {
        if (c < '0' || c > '9') return false;
        value = value * 10 + static_cast<unsigned>(c - '0');
    }
    if (value == 0 || value > 65535) return false;
    out = static_cast<uint16_t>(value);
    return true;
}

// "host[:port]": host is a DNS name / IPv4 ([A-Za-z0-9.-], no empty labels at
// the ends) or a bracketed IPv6 literal; port, when present, is 1..65535.
inline bool valid_host_port(std::string_view s) {
    if (s.empty() || s.size() > 260) return false;
    std::string_view host = s;
    std::string_view port;
    bool have_port = false;
    if (s.front() == '[') {
        size_t close = s.find(']');
        if (close == std::string_view::npos || close < 3) return false;
        for (char c : s.substr(1, close - 1)) {
            if (std::isxdigit(static_cast<unsigned char>(c)) == 0 && c != ':' && c != '.') return false;
        }
        std::string_view rest = s.substr(close + 1);
        if (!rest.empty()) {
            if (rest.front() != ':') return false;
            port = rest.substr(1);
            have_port = true;
        }
        host = {};
    } else {
        size_t colon = s.find(':');
        if (colon != std::string_view::npos) {
            host = s.substr(0, colon);
            port = s.substr(colon + 1);
            have_port = true;
        }
        if (host.empty() || host.size() > 253 || host.front() == '.' || host.back() == '.' ||
            host.front() == '-') {
            return false;
        }
        for (char c : host) {
            if (std::isalnum(static_cast<unsigned char>(c)) == 0 && c != '-' && c != '.') return false;
        }
    }
    uint16_t ignored = 0;
    return !have_port || parse_port(port, ignored);
}

} // namespace dringg::validation
