#include "dns_config.hpp"

#include "validate.hpp"

#if defined(_WIN32)
#include <ws2tcpip.h>
#else
#include <arpa/inet.h>
#endif
#if defined(__APPLE__)
#include <TargetConditionals.h>
#endif

// Platforms where /etc/resolv.conf describes the system resolvers.
#if (defined(__APPLE__) && TARGET_OS_OSX) || (defined(__linux__) && !defined(__ANDROID__))
#define DG_DNS_HAVE_RESOLV_CONF 1
#else
#define DG_DNS_HAVE_RESOLV_CONF 0
#endif

#include <algorithm>
#include <cctype>
#include <fstream>
#include <iterator>
#include <unordered_map>

namespace dringg::dns {

namespace {

enum class Family { none, v4, v6 };

// IPv4 dotted quad or IPv6 literal (as accepted by inet_pton); rejects the
// unspecified addresses.
Family ip_literal(const std::string& s) {
    // Scoped IPv6 ("fe80::1%en0"): some inet_pton implementations (macOS)
    // accept the suffix, but PJSIP cannot address a scope.
    if (s.find('%') != std::string::npos) return Family::none;
    unsigned char buf[16] = {};
    if (inet_pton(AF_INET, s.c_str(), buf) == 1) {
        return std::all_of(buf, buf + 4, [](unsigned char b) { return b == 0; }) ? Family::none : Family::v4;
    }
    if (inet_pton(AF_INET6, s.c_str(), buf) == 1) {
        return std::all_of(buf, buf + 16, [](unsigned char b) { return b == 0; }) ? Family::none : Family::v6;
    }
    return Family::none;
}

bool parse_entry(std::string_view e, Server& out, std::string& error) {
    std::string ip;
    std::string_view port;
    bool have_port = false;
    if (!e.empty() && e.front() == '[') {
        const size_t close = e.find(']');
        if (close == std::string_view::npos) {
            error = "missing ']'";
            return false;
        }
        ip.assign(e.substr(1, close - 1));
        std::string_view rest = e.substr(close + 1);
        if (!rest.empty()) {
            if (rest.front() != ':') {
                error = "unexpected text after ']'";
                return false;
            }
            port = rest.substr(1);
            have_port = true;
        }
        if (ip_literal(ip) != Family::v6) {
            error = "not a usable IPv6 address inside []";
            return false;
        }
    } else {
        const size_t first = e.find(':');
        if (first != std::string_view::npos && e.find(':', first + 1) == std::string_view::npos) {
            ip.assign(e.substr(0, first));  // a.b.c.d:port
            port = e.substr(first + 1);
            have_port = true;
            if (ip_literal(ip) != Family::v4) {
                error = "not a usable IPv4 address";
                return false;
            }
        } else {
            ip.assign(e);  // a.b.c.d or bare IPv6
            if (ip_literal(ip) == Family::none) {
                error = "not a usable IP address literal (host names are not allowed)";
                return false;
            }
        }
    }
    out.ip = std::move(ip);
    out.port = 53;
    if (have_port && !validation::parse_port(port, out.port)) {
        error = "port must be 1..65535";
        return false;
    }
    return true;
}

} // namespace

bool parse_servers(std::string_view list, std::vector<Server>& out, std::string& error) {
    out.clear();
    if (list.empty()) {
        error = "empty (pass NULL to use the system resolvers)";
        return false;
    }
    if (list.size() > 512 || validation::has_control_chars(list) || list.find(' ') != std::string_view::npos) {
        error = "too long or contains whitespace/control characters";
        return false;
    }
    size_t start = 0;
    while (true) {
        const size_t comma = std::min(list.find(',', start), list.size());
        const std::string_view entry = list.substr(start, comma - start);
        if (out.size() == kMaxServers) {
            error = "more than " + std::to_string(kMaxServers) + " servers";
            return false;
        }
        if (entry.empty()) {
            error = "empty entry";
            return false;
        }
        Server s;
        std::string why;
        if (!parse_entry(entry, s, why)) {
            error = "'" + std::string(entry) + "': " + why;
            return false;
        }
        out.push_back(std::move(s));
        if (comma == list.size()) break;
        start = comma + 1;
    }
    return true;
}

std::vector<Server> parse_resolv_conf(std::string_view text) {
    std::vector<Server> out;
    size_t pos = 0;
    while (pos < text.size() && out.size() < kMaxServers) {
        size_t eol = text.find('\n', pos);
        if (eol == std::string_view::npos) eol = text.size();
        std::string_view line = text.substr(pos, eol - pos);
        pos = eol + 1;
        auto is_space = [](char c) { return c == ' ' || c == '\t' || c == '\r'; };
        auto skip = [&](std::string_view& s) {
            while (!s.empty() && is_space(s.front())) s.remove_prefix(1);
        };
        skip(line);
        constexpr std::string_view kKey = "nameserver";
        if (line.substr(0, kKey.size()) != kKey) continue;
        line.remove_prefix(kKey.size());
        if (line.empty() || !is_space(line.front())) continue;
        skip(line);
        size_t end = 0;
        while (end < line.size() && !is_space(line[end]) && line[end] != '#' && line[end] != ';') ++end;
        const std::string ip(line.substr(0, end));
        if (ip_literal(ip) == Family::none) continue;  // also skips "fe80::1%en0"
        Server s{ip, 53};
        if (std::find(out.begin(), out.end(), s) == out.end()) out.push_back(std::move(s));
    }
    return out;
}

std::vector<Server> discover_system(std::string& source) {
#if DG_DNS_HAVE_RESOLV_CONF
    constexpr const char* kPath = "/etc/resolv.conf";
    std::ifstream in(kPath);
    if (!in) {
        source = std::string(kPath) + " (unreadable)";
        return {};
    }
    std::string text((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
    if (text.size() > 64 * 1024) text.resize(64 * 1024);
    source = kPath;
    return parse_resolv_conf(text);
#else
    source = "none (no system resolver discovery on this platform)";
    return {};
#endif
}

std::vector<HostEntry> parse_hosts(std::string_view text) {
    std::vector<HostEntry> out;
    std::unordered_map<std::string, size_t> index;  // hosts files can be huge (block lists)
    auto find = [&](const std::string& name) -> HostEntry* {
        auto it = index.find(name);
        return it == index.end() ? nullptr : &out[it->second];
    };
    auto valid_name = [](const std::string& n) {
        if (n.empty() || n.size() > 253 || n.front() == '.' || n.front() == '-') return false;
        for (char c : n) {
            if (std::isalnum(static_cast<unsigned char>(c)) == 0 && c != '-' && c != '.' && c != '_') return false;
        }
        return true;
    };
    auto add = [&](const std::string& name, const std::string& ip) {
        HostEntry* e = find(name);
        if (!e) {
            if (out.size() >= kMaxHostNames) return;
            index.emplace(name, out.size());
            out.push_back(HostEntry{name, {}, {}});
            e = &out.back();
        }
        if (ip_literal(ip) == Family::v4) {
            std::array<unsigned char, 4> a{};
            inet_pton(AF_INET, ip.c_str(), a.data());
            if (e->v4.size() < kMaxAddrsPerName && std::find(e->v4.begin(), e->v4.end(), a) == e->v4.end()) {
                e->v4.push_back(a);
            }
        } else {
            std::array<unsigned char, 16> a{};
            inet_pton(AF_INET6, ip.c_str(), a.data());
            if (e->v6.size() < kMaxAddrsPerName && std::find(e->v6.begin(), e->v6.end(), a) == e->v6.end()) {
                e->v6.push_back(a);
            }
        }
    };
    size_t pos = 0;
    while (pos < text.size()) {
        size_t eol = text.find('\n', pos);
        if (eol == std::string_view::npos) eol = text.size();
        std::string_view line = text.substr(pos, eol - pos);
        pos = eol + 1;
        if (const size_t hash = line.find('#'); hash != std::string_view::npos) line = line.substr(0, hash);
        std::vector<std::string> tokens;
        size_t i = 0;
        while (i < line.size()) {
            while (i < line.size() && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r')) ++i;
            size_t j = i;
            while (j < line.size() && line[j] != ' ' && line[j] != '\t' && line[j] != '\r') ++j;
            if (j > i) tokens.emplace_back(line.substr(i, j - i));
            i = j;
        }
        if (tokens.size() < 2 || ip_literal(tokens[0]) == Family::none) continue;  // also 0.0.0.0, scoped v6
        for (size_t t = 1; t < tokens.size(); ++t) {
            std::string name = tokens[t];
            for (auto& c : name) c = static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
            while (!name.empty() && name.back() == '.') name.pop_back();
            if (valid_name(name)) add(name, tokens[0]);
        }
    }
    // RFC 6761: "localhost" is always loopback, never asked of a DNS server.
    HostEntry* lh = find("localhost");
    if (!lh) {
        // Always room for it: kMaxHostNames bounds the file's names, not this one.
        out.push_back(HostEntry{"localhost", {}, {}});
        lh = &out.back();
    }
    if (lh->v4.empty()) lh->v4.push_back({127, 0, 0, 1});
    if (lh->v6.empty()) {
        std::array<unsigned char, 16> one{};
        one[15] = 1;
        lh->v6.push_back(one);
    }
    return out;
}

std::vector<HostEntry> load_hosts(std::string& source) {
#if DG_DNS_HAVE_RESOLV_CONF
    constexpr const char* kPath = "/etc/hosts";
    std::ifstream in(kPath);
    if (in) {
        std::string text((std::istreambuf_iterator<char>(in)), std::istreambuf_iterator<char>());
        if (text.size() > 1024 * 1024) text.resize(1024 * 1024);
        source = kPath;
        return parse_hosts(text);
    }
    source = std::string(kPath) + " (unreadable)";
#else
    source = "built-in localhost only";
#endif
    return parse_hosts("");
}

std::string describe(const std::vector<Server>& servers) {
    std::string out;
    for (const auto& s : servers) {
        if (!out.empty()) out += ", ";
        const bool v6 = s.ip.find(':') != std::string::npos;
        out += (v6 ? "[" + s.ip + "]" : s.ip) + ":" + std::to_string(s.port);
    }
    return out;
}

} // namespace dringg::dns
