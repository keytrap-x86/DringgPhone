// Header-only input validators for strings that end up in SIP headers, in
// PJSIP configuration or in the database. The account validators below are the
// single implementation behind dg_account_add and dg_saved_account_put.
#pragma once

#include "error.hpp"

#include <dringg/dringg.h>

#include <algorithm>
#include <cctype>
#include <cstddef>
#include <cstdint>
#include <string>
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

// ---- account settings (moved verbatim from account_manager.cpp, CORE-021) ----

inline constexpr std::size_t kMaxFieldLength = 255;
inline constexpr unsigned kMaxRegExpirySec = 86400;

inline bool is_control_char(unsigned char c) { return c < 0x20 || c == 0x7f; }

// Characters that could break out of a SIP URI / header field or confuse the
// parser. Applied to every identifier-like field.
inline bool is_hostile_char(unsigned char c) {
    return is_control_char(c) || c == ' ' || c == '<' || c == '>' || c == '"';
}

inline bool is_digits(std::string_view s) {
    return !s.empty() && std::all_of(s.begin(), s.end(), [](unsigned char c) { return std::isdigit(c) != 0; });
}

inline bool valid_port_text(std::string_view s) {
    if (!is_digits(s) || s.size() > 5) return false;
    const int port = std::stoi(std::string(s));
    return port >= 1 && port <= 65535;
}

// Strict dotted-quad parse. Returns false if `s` is not a.b.c.d with decimal
// parts 0..255; the first octet is returned in `first`.
inline bool parse_ipv4(std::string_view s, int& first) {
    int parts = 0;
    size_t pos = 0;
    while (pos <= s.size()) {
        const size_t dot = s.find('.', pos);
        const std::string_view part = s.substr(pos, dot == std::string_view::npos ? std::string_view::npos : dot - pos);
        if (!is_digits(part) || part.size() > 3 || std::stoi(std::string(part)) > 255) return false;
        if (parts == 0) first = std::stoi(std::string(part));
        ++parts;
        if (dot == std::string_view::npos) break;
        pos = dot + 1;
    }
    return parts == 4;
}

// Strict RFC 4291 text form of an IPv6 address (no brackets, no zone id):
// eight 16-bit hex groups, one "::" at most, an embedded dotted quad allowed
// as the last 32 bits. Pure (no socket headers), used by the validators below.
inline bool parse_ipv6(std::string_view s, unsigned char out[16]) {
    if (s.empty() || s.size() > 45) return false;
    unsigned short groups[8] = {};
    int n = 0, gap = -1;
    size_t i = 0;
    if (s.substr(0, 2) == "::") {
        gap = 0;
        i = 2;
        if (i == s.size()) {
            for (int k = 0; k < 16; ++k) out[k] = 0;
            return true;
        }
    } else if (s.front() == ':') {
        return false;
    }
    while (i < s.size()) {
        if (n >= 8) return false;
        const size_t end = std::min(s.find(':', i), s.size());
        const std::string_view part = s.substr(i, end - i);
        if (part.find('.') != std::string_view::npos) {  // embedded IPv4, last
            if (end != s.size() || n > 6) return false;
            int first = 0;
            if (!parse_ipv4(part, first)) return false;
            unsigned v[4] = {};
            size_t p = 0;
            for (int k = 0; k < 4; ++k) {
                const size_t dot = std::min(part.find('.', p), part.size());
                v[k] = static_cast<unsigned>(std::stoi(std::string(part.substr(p, dot - p))));
                p = dot + 1;
            }
            groups[n++] = static_cast<unsigned short>((v[0] << 8) | v[1]);
            groups[n++] = static_cast<unsigned short>((v[2] << 8) | v[3]);
            i = end;
            break;
        }
        if (part.empty() || part.size() > 4) return false;
        unsigned v = 0;
        for (char c : part) {
            if (std::isxdigit(static_cast<unsigned char>(c)) == 0) return false;
            v = v * 16 + static_cast<unsigned>(std::isdigit(static_cast<unsigned char>(c)) ? c - '0' : (std::tolower(c) - 'a' + 10));
        }
        groups[n++] = static_cast<unsigned short>(v);
        if (end == s.size()) {
            i = end;
            break;
        }
        i = end + 1;
        if (i < s.size() && s[i] == ':') {  // "::"
            if (gap >= 0) return false;
            gap = n;
            ++i;
            if (i == s.size()) break;
        } else if (i == s.size()) {
            return false;  // trailing single ':'
        }
    }
    if (gap < 0 ? n != 8 : n > 7) return false;
    unsigned short full[8] = {};
    if (gap < 0) {
        for (int k = 0; k < 8; ++k) full[k] = groups[k];
    } else {
        for (int k = 0; k < gap; ++k) full[k] = groups[k];
        for (int k = gap; k < n; ++k) full[8 - (n - k)] = groups[k];
    }
    for (int k = 0; k < 8; ++k) {
        out[2 * k] = static_cast<unsigned char>(full[k] >> 8);
        out[2 * k + 1] = static_cast<unsigned char>(full[k] & 0xff);
    }
    return true;
}

// Addresses that are never a reachable SIP server. The wildcard addresses are
// rejected because PJSIP aborts (sock_common.c assertion) when a TLS client
// connects to 0.0.0.0, and they cannot mean anything useful anyway.
inline bool valid_host_literal(std::string_view host, bool bracketed) {
    if (bracketed) {
        // CORE-041: a real IPv6 address; link-local (fe80::/10, needs a zone
        // id PJSIP URIs cannot carry) and multicast (ff00::/8) are no servers.
        unsigned char a6[16];
        if (!parse_ipv6(host, a6)) return false;
        if (a6[0] == 0xfe && (a6[1] & 0xc0) == 0x80) return false;
        if (a6[0] == 0xff) return false;
        // "::", "0:0:0:0:0:0:0:0", "::0.0.0.0": nothing but zeros, colons and dots.
        const bool all_zero = std::all_of(host.begin(), host.end(), [](unsigned char c) {
            return c == '0' || c == ':' || c == '.';
        });
        if (all_zero) return false;
        const auto last_colon = host.rfind(':');
        if (host.find('.') != std::string_view::npos && last_colon != std::string_view::npos) {
            int first = 0;
            if (parse_ipv4(host.substr(last_colon + 1), first) && first == 0) return false;  // v4-mapped/compatible
        }
        return true;
    }
    int first = 0;
    if (parse_ipv4(host, first)) return first != 0;  // 0.x.x.x is "this network", never a server
    // Not a dotted quad. Numeric/hex shorthand ("0", "0x0", "0.1") is parsed as an
    // IPv4 address by getaddrinfo; refuse the forms whose first part is zero
    // (0.0.0.0 in disguise). Other shorthand ("127.1") is a legitimate address.
    const size_t dot = host.rfind('.');
    const std::string_view last = dot == std::string_view::npos ? host : host.substr(dot + 1);
    const bool last_hex = last.size() > 2 && last[0] == '0' && (last[1] == 'x' || last[1] == 'X') &&
                          std::all_of(last.begin() + 2, last.end(), [](unsigned char c) { return std::isxdigit(c) != 0; });
    if (is_digits(last) || last_hex) {
        std::string_view first_part = host.substr(0, host.find('.'));
        if (first_part.size() > 2 && first_part[0] == '0' && (first_part[1] == 'x' || first_part[1] == 'X')) {
            first_part.remove_prefix(2);
        }
        if (!first_part.empty() && std::all_of(first_part.begin(), first_part.end(), [](char c) { return c == '0'; })) {
            return false;
        }
    }
    return true;
}

// Account/proxy "host[:port]": a DNS name, IPv4 literal or bracketed IPv6
// literal; stricter than valid_host_port() above (no unspecified addresses).
inline bool valid_account_host_port(std::string_view s) {
    if (s.empty()) return false;
    std::string_view host = s;
    std::string_view port;
    if (s.front() == '[') {
        const auto close = s.find(']');
        if (close == std::string_view::npos || close == 1) return false;
        host = s.substr(1, close - 1);
        const std::string_view rest = s.substr(close + 1);
        if (!rest.empty()) {
            if (rest.front() != ':') return false;
            port = rest.substr(1);
            if (!valid_port_text(port)) return false;
        }
        return std::all_of(host.begin(), host.end(),
                           [](unsigned char c) { return std::isxdigit(c) != 0 || c == ':' || c == '.'; }) &&
               valid_host_literal(host, true);
    }
    const auto colon = s.find(':');
    if (colon != std::string_view::npos) {
        host = s.substr(0, colon);
        port = s.substr(colon + 1);
        if (!valid_port_text(port)) return false;
    }
    if (host.empty()) return false;
    return std::all_of(host.begin(), host.end(),
                       [](unsigned char c) {
                           return (c < 0x80 && std::isalnum(c) != 0) || c == '.' || c == '-' || c == '_';
                       }) &&
           valid_host_literal(host, false);
}

// Optional string field: NULL is fine, "" is treated as absent by callers.
inline dg_status check_plain_field(const char* name, const char* value) {
    if (!value) return DG_OK;
    const std::string_view v(value);
    if (v.size() > kMaxFieldLength) {
        return fail(DG_ERR_INVALID_ARG, std::string(name) + " is longer than 255 bytes");
    }
    for (unsigned char c : v) {
        if (is_hostile_char(c)) {
            return fail(DG_ERR_INVALID_ARG,
                        std::string(name) + " contains a control character, space, '<', '>' or '\"'");
        }
    }
    return DG_OK;
}

inline dg_status validate_username_field(const char* value) {
    if (!value || !*value) return fail(DG_ERR_INVALID_ARG, "username is required");
    if (dg_status s = check_plain_field("username", value); s != DG_OK) return s;
    for (unsigned char c : std::string_view(value)) {
        if (c >= 0x80 || c == '@' || c == ';' || c == '?' || c == '/' || c == '\\' || c == '#' ||
            c == ':') {
            return fail(DG_ERR_INVALID_ARG, "username contains a character not allowed in a SIP user part");
        }
    }
    return DG_OK;
}

inline dg_status validate_host_field(const char* name, const char* value, bool required) {
    if (!value || !*value) {
        return required ? fail(DG_ERR_INVALID_ARG, std::string(name) + " is required") : DG_OK;
    }
    if (dg_status s = check_plain_field(name, value); s != DG_OK) return s;
    if (!valid_account_host_port(value)) {
        return fail(DG_ERR_INVALID_ARG,
                    std::string(name) + " is not a valid host[:port] (unspecified addresses such as 0.0.0.0 "
                                        "and [::] are not accepted)");
    }
    return DG_OK;
}

// The settings that dg_account_config and dg_saved_account have in common.
// Enum values are raw int32 (callers may pass anything).
struct AccountFields {
    const char* username = nullptr;
    const char* domain = nullptr;
    const char* auth_username = nullptr;
    const char* outbound_proxy = nullptr;
    const char* display_name = nullptr;
    const char* password = nullptr;  // length check only; saved accounts have none
    int32_t transport = 0;
    int32_t srtp = 0;
    int32_t srtp_allow_insecure_signaling = 0;
    uint32_t reg_expiry_sec = 0;
};

// Validates string syntax, lengths and enum ranges. On failure sets the last
// error detail and returns DG_ERR_INVALID_ARG. Pure: no engine needed.
inline dg_status validate_account_fields(const AccountFields& c) {
    if (dg_status s = validate_username_field(c.username); s != DG_OK) return s;
    if (dg_status s = validate_host_field("domain", c.domain, true); s != DG_OK) return s;
    if (c.auth_username && *c.auth_username) {
        if (dg_status s = check_plain_field("auth_username", c.auth_username); s != DG_OK) return s;
        if (std::string_view(c.auth_username).find('\\') != std::string_view::npos) {
            return fail(DG_ERR_INVALID_ARG, "auth_username must not contain a backslash");
        }
    }
    if (dg_status s = validate_host_field("outbound_proxy", c.outbound_proxy, false); s != DG_OK) return s;
    if (c.display_name) {
        const std::string_view d(c.display_name);
        if (d.size() > kMaxFieldLength) return fail(DG_ERR_INVALID_ARG, "display_name is longer than 255 bytes");
        for (unsigned char ch : d) {
            if (is_control_char(ch)) return fail(DG_ERR_INVALID_ARG, "display_name contains a control character");
        }
    }
    if (c.password && std::string_view(c.password).size() > kMaxFieldLength) {
        return fail(DG_ERR_INVALID_ARG, "password is longer than 255 bytes");
    }
    if (c.transport < DG_TRANSPORT_UDP || c.transport > DG_TRANSPORT_TLS) {
        return fail(DG_ERR_INVALID_ARG, "transport is out of range");
    }
    if (c.srtp < DG_SRTP_DISABLED || c.srtp > DG_SRTP_MANDATORY) {
        return fail(DG_ERR_INVALID_ARG, "srtp is out of range");
    }
    if (c.transport != DG_TRANSPORT_TLS && c.srtp != DG_SRTP_DISABLED && c.srtp_allow_insecure_signaling == 0) {
        return fail(DG_ERR_INVALID_ARG,
                    "SRTP key exchange needs TLS signalling: use transport TLS, or set "
                    "srtp_allow_insecure_signaling to accept keys in clear text over TCP/UDP");
    }
    if (c.reg_expiry_sec > kMaxRegExpirySec) {
        return fail(DG_ERR_INVALID_ARG, "reg_expiry_sec is larger than 86400");
    }
    return DG_OK;
}

// ---- uuid ---------------------------------------------------------------------

// 8-4-4-4-12 hex digits, either case. On success `out` is the lower-case form.
inline bool normalize_uuid(std::string_view s, std::string& out) {
    if (s.size() != 36) return false;
    std::string lower(s);
    for (size_t i = 0; i < lower.size(); ++i) {
        const unsigned char c = static_cast<unsigned char>(lower[i]);
        if (i == 8 || i == 13 || i == 18 || i == 23) {
            if (c != '-') return false;
        } else if (std::isxdigit(c) == 0) {
            return false;
        } else {
            lower[i] = static_cast<char>(std::tolower(c));
        }
    }
    out = std::move(lower);
    return true;
}

// ---- push (RFC 8599 contact parameters, gateway call token; PUSH-002) -------------

inline constexpr std::size_t kMaxPushProviderLength = 32;
inline constexpr std::size_t kMaxPushParamLength = 255;
inline constexpr std::size_t kMaxPushPridLength = 512;

// Every byte of `s` is an ASCII letter or digit or one of `extra`. Nothing
// else: no '%' escapes, no ';' '=' '?' '&' (URI parameter / header syntax), no
// '<' '>' '"' spaces or control characters (header syntax), no non-ASCII.
inline bool only_chars(std::string_view s, std::string_view extra) {
    return std::all_of(s.begin(), s.end(), [extra](unsigned char c) {
        return (c < 0x80 && std::isalnum(c) != 0) || extra.find(static_cast<char>(c)) != std::string_view::npos;
    });
}

// The three push fields of dg_account_config. All NULL/"" => no push
// parameters. Otherwise provider and prid are required, param optional.
inline dg_status validate_push_fields(const char* provider, const char* param, const char* prid) {
    const std::string_view pv = provider ? provider : "";
    const std::string_view pa = param ? param : "";
    const std::string_view pr = prid ? prid : "";
    if (pv.empty() && pa.empty() && pr.empty()) return DG_OK;
    if (pv.empty()) return fail(DG_ERR_INVALID_ARG, "push_provider is required when push parameters are given");
    if (pr.empty()) return fail(DG_ERR_INVALID_ARG, "push_prid is required when push parameters are given");
    if (pv.size() > kMaxPushProviderLength || !only_chars(pv, "-")) {
        return fail(DG_ERR_INVALID_ARG, "push_provider must be 1..32 characters [A-Za-z0-9-]");
    }
    if (pa.size() > kMaxPushParamLength || !only_chars(pa, "._-")) {
        return fail(DG_ERR_INVALID_ARG, "push_param must be at most 255 characters [A-Za-z0-9._-]");
    }
    if (pr.size() > kMaxPushPridLength || !only_chars(pr, "._:~-")) {
        return fail(DG_ERR_INVALID_ARG, "push_prid must be 1..512 characters [A-Za-z0-9._:~-]");
    }
    return DG_OK;
}

// The Contact URI parameters for validated push fields ("" when none):
// ";pn-provider=apns;pn-param=TEAM.bundle.voip;pn-prid=<hex>".
inline std::string push_contact_uri_params(const char* provider, const char* param, const char* prid) {
    const std::string_view pv = provider ? provider : "";
    const std::string_view pa = param ? param : "";
    const std::string_view pr = prid ? prid : "";
    if (pv.empty() || pr.empty()) return {};
    std::string out = ";pn-provider=";
    out.append(pv);
    if (!pa.empty()) {
        out += ";pn-param=";
        out.append(pa);
    }
    out += ";pn-prid=";
    out.append(pr);
    return out;
}

// Value of an X-Dringg-Call-Token header: exactly an 8-4-4-4-12 UUID, either
// case, optional surrounding spaces/tabs. On success `out` is lower case.
// The raw value is bounded before anything is copied.
inline bool parse_call_token(std::string_view v, std::string& out) {
    if (v.size() > 64) return false;
    while (!v.empty() && (v.front() == ' ' || v.front() == '\t')) v.remove_prefix(1);
    while (!v.empty() && (v.back() == ' ' || v.back() == '\t')) v.remove_suffix(1);
    return normalize_uuid(v, out);
}

// ---- untrusted text (call history) -----------------------------------------------

// Length of the well-formed UTF-8 sequence at in[i] (RFC 3629: no overlong
// forms, no surrogates, nothing above U+10FFFF), 0 if there is none.
inline size_t utf8_sequence_length(std::string_view in, size_t i) {
    const unsigned char c = static_cast<unsigned char>(in[i]);
    if (c < 0x80) return 1;
    size_t n = 0;
    unsigned min = 0;
    unsigned cp = 0;
    if (c >= 0xC2 && c <= 0xDF) {
        n = 2; cp = c & 0x1Fu; min = 0x80;
    } else if (c >= 0xE0 && c <= 0xEF) {
        n = 3; cp = c & 0x0Fu; min = 0x800;
    } else if (c >= 0xF0 && c <= 0xF4) {
        n = 4; cp = c & 0x07u; min = 0x10000;
    } else {
        return 0;
    }
    if (i + n > in.size()) return 0;
    for (size_t k = 1; k < n; ++k) {
        const unsigned char cc = static_cast<unsigned char>(in[i + k]);
        if ((cc & 0xC0) != 0x80) return 0;
        cp = (cp << 6) | (cc & 0x3Fu);
    }
    if (cp < min || cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF)) return 0;
    return n;
}

// True when every byte of `in` is part of a well-formed UTF-8 sequence.
inline bool is_valid_utf8(std::string_view in) {
    for (size_t i = 0; i < in.size();) {
        const size_t n = utf8_sequence_length(in, i);
        if (n == 0) return false;
        i += n;
    }
    return true;
}

// Appends the UTF-8 encoding of the Windows-1252 byte `b` to `out`. Bytes
// 0x00..0x7F and 0xA0..0xFF are identical to ISO-8859-1 (U+0000..U+00FF);
// 0x80..0x9F are the CP1252 printable characters (euro sign, curly quotes,
// ...); the five bytes CP1252 leaves undefined (0x81 0x8D 0x8F 0x90 0x9D)
// become U+FFFD.
inline void append_cp1252_as_utf8(unsigned char b, std::string& out) {
    static constexpr unsigned kHigh[32] = {
        0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160,
        0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD, 0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022,
        0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178};
    const unsigned cp = (b >= 0x80 && b < 0xA0) ? kHigh[b - 0x80] : b;
    if (cp < 0x80) {
        out += static_cast<char>(cp);
    } else if (cp < 0x800) {
        out += static_cast<char>(0xC0 | (cp >> 6));
        out += static_cast<char>(0x80 | (cp & 0x3F));
    } else {
        out += static_cast<char>(0xE0 | (cp >> 12));
        out += static_cast<char>(0x80 | ((cp >> 6) & 0x3F));
        out += static_cast<char>(0x80 | (cp & 0x3F));
    }
}

// Makes text from an untrusted peer safe to store and to hand to apps.
//  1. Encoding, decided for the WHOLE string, never per byte: valid UTF-8 is
//     kept as is. A string that is not valid UTF-8 is taken to be Windows-1252
//     (what PBXes send for "Eug\xE8ne"; a superset of ISO-8859-1's printable
//     range) and transcoded to UTF-8, so genuine UTF-8 is never reinterpreted.
//     The five bytes CP1252 leaves undefined become U+FFFD.
//  2. Control characters (C0, DEL and the C1 range U+0080..U+009F) are removed.
//  3. The result is cut on a code-point boundary to at most capacity - 1 bytes
//     (room for the terminating NUL); the limit applies to the transcoded
//     text, which is longer in bytes than the input.
inline std::string sanitize_text(std::string_view in, size_t capacity) {
    std::string out;
    if (capacity == 0) return out;
    std::string transcoded;
    if (!is_valid_utf8(in)) {
        transcoded.reserve(in.size() * 2);
        for (const char ch : in) append_cp1252_as_utf8(static_cast<unsigned char>(ch), transcoded);
        in = transcoded;
    }
    const size_t limit = capacity - 1;
    for (size_t i = 0; i < in.size();) {
        const size_t n = utf8_sequence_length(in, i);  // in is valid UTF-8 here
        const unsigned char c = static_cast<unsigned char>(in[i]);
        const bool c0 = n == 1 && is_control_char(c);
        const bool c1 = n == 2 && c == 0xC2 && static_cast<unsigned char>(in[i + 1]) < 0xA0;  // U+0080..U+009F
        if (!(c0 || c1)) {
            if (out.size() + n > limit) break;
            out.append(in.substr(i, n));
        }
        i += n;
    }
    return out;
}

} // namespace dringg::validation
