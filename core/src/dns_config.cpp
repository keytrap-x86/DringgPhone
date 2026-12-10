#include "dns_config.hpp"

#include "validate.hpp"

#if defined(_WIN32)
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>  // GetSystemDirectoryW, GetFileAttributesExW, GetFileInformationByHandle
#else
#include <arpa/inet.h>
#include <fcntl.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <unistd.h>
#endif
#if defined(__APPLE__)
#include <TargetConditionals.h>
#include <resolv.h>  // res_ninit / res_getservers / res_ndestroy (-lresolv, core/CMakeLists.txt)
#endif

// Platforms where /etc/resolv.conf describes the system resolvers.
#if (defined(__APPLE__) && TARGET_OS_OSX) || (defined(__linux__) && !defined(__ANDROID__))
#define DG_DNS_HAVE_RESOLV_CONF 1
#else
#define DG_DNS_HAVE_RESOLV_CONF 0
#endif
// Platforms whose libresolv reports the configured servers (res_getservers).
#if defined(__APPLE__)
#define DG_DNS_HAVE_LIBRESOLV 1
#else
#define DG_DNS_HAVE_LIBRESOLV 0
#endif

#include <algorithm>
#include <cctype>
#include <cerrno>
#include <cstring>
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

std::vector<Server> servers_from_sockaddrs(const sockaddr* const* addrs, size_t count) {
    std::vector<Server> out;
    for (size_t i = 0; addrs && i < count && out.size() < kMaxServers; ++i) {
        const sockaddr* sa = addrs[i];
        if (!sa) continue;
        char text[INET6_ADDRSTRLEN] = {};
        uint16_t port = 0;
        if (sa->sa_family == AF_INET) {
            sockaddr_in in4{};
            std::memcpy(&in4, sa, sizeof(in4));
            if (!inet_ntop(AF_INET, &in4.sin_addr, text, sizeof(text))) continue;
            port = ntohs(in4.sin_port);
        } else if (sa->sa_family == AF_INET6) {
            sockaddr_in6 in6{};
            std::memcpy(&in6, sa, sizeof(in6));
            unsigned char b[16];
            std::memcpy(b, &in6.sin6_addr, sizeof(b));
            const bool link_local = b[0] == 0xFE && (b[1] & 0xC0) == 0x80;
            if (in6.sin6_scope_id != 0 || link_local) continue;  // needs a scope PJSIP cannot address
            if (!inet_ntop(AF_INET6, &in6.sin6_addr, text, sizeof(text))) continue;
            port = ntohs(in6.sin6_port);
        } else {
            continue;
        }
        const std::string ip(text);
        if (ip_literal(ip) == Family::none) continue;  // unspecified (0.0.0.0, ::)
        Server s{ip, port == 0 ? uint16_t{53} : port};
        if (std::find(out.begin(), out.end(), s) == out.end()) out.push_back(std::move(s));
    }
    return out;
}

namespace {

#if DG_DNS_HAVE_LIBRESOLV
// Apple's libresolv takes the default resolver from the SystemConfiguration
// DNS state (dns_configuration_copy); a private res_state keeps it thread-safe.
std::vector<Server> discover_libresolv(std::string& detail) {
    struct __res_state state;
    std::memset(&state, 0, sizeof(state));
    if (res_ninit(&state) != 0) {
        res_ndestroy(&state);
        detail = "res_ninit failed";
        return {};
    }
    union res_sockaddr_union raw[MAXNS * 2];
    std::memset(raw, 0, sizeof(raw));
    const int n = res_getservers(&state, raw, static_cast<int>(sizeof(raw) / sizeof(raw[0])));
    res_ndestroy(&state);
    std::vector<const sockaddr*> addrs;
    for (int i = 0; i < n; ++i) addrs.push_back(reinterpret_cast<const sockaddr*>(&raw[i]));
    detail = std::to_string(addrs.size()) + " server(s)";
    return servers_from_sockaddrs(addrs.data(), addrs.size());
}
#endif

#if DG_DNS_HAVE_RESOLV_CONF
// Reads at most `limit` bytes without scanning the rest of a huge file.
std::string read_file_bounded(std::ifstream& in, size_t limit) {
    std::string out(limit, '\0');
    in.read(out.data(), static_cast<std::streamsize>(limit));
    out.resize(static_cast<size_t>(in.gcount()));
    return out;
}

std::vector<Server> read_resolv_conf(std::string& source) {
    constexpr const char* kPath = "/etc/resolv.conf";
    std::ifstream in(kPath, std::ios::binary);
    if (!in) {
        source = std::string(kPath) + " (unreadable)";
        return {};
    }
    const std::string text = read_file_bounded(in, 64 * 1024);
    source = kPath;
    return parse_resolv_conf(text);
}
#endif

} // namespace

std::vector<Server> discover_system(std::string& source) {
#if DG_DNS_HAVE_LIBRESOLV
    std::string detail;
    std::vector<Server> servers = discover_libresolv(detail);
    if (!servers.empty()) {
        source = "libresolv (system DNS configuration)";
        return servers;
    }
#if DG_DNS_HAVE_RESOLV_CONF
    std::string file_source;
    servers = read_resolv_conf(file_source);
    source = "libresolv (" + detail + ", none usable), then " + file_source;
    return servers;
#else
    source = "libresolv (" + detail + ", none usable)";
    return {};
#endif
#elif DG_DNS_HAVE_RESOLV_CONF
    return read_resolv_conf(source);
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
    auto valid_name = [](std::string_view n) {
        if (n.empty() || n.size() > 253 || n.front() == '.' || n.front() == '-') return false;
        for (char c : n) {
            if (std::isalnum(static_cast<unsigned char>(c)) == 0 && c != '-' && c != '.' && c != '_') return false;
        }
        return true;
    };
    auto add_v4 = [&](const std::string& name, const std::array<unsigned char, 4>& a) {
        HostEntry* e = find(name);
        if (!e) {
            if (out.size() >= kMaxHostNames) return;
            index.emplace(name, out.size());
            out.push_back(HostEntry{name, {}, {}});
            e = &out.back();
        }
        if (e->v4.size() < kMaxAddrsPerName && std::find(e->v4.begin(), e->v4.end(), a) == e->v4.end()) {
            e->v4.push_back(a);
        }
    };
    auto add_v6 = [&](const std::string& name, const std::array<unsigned char, 16>& a) {
        HostEntry* e = find(name);
        if (!e) {
            if (out.size() >= kMaxHostNames) return;
            index.emplace(name, out.size());
            out.push_back(HostEntry{name, {}, {}});
            e = &out.back();
        }
        if (e->v6.size() < kMaxAddrsPerName && std::find(e->v6.begin(), e->v6.end(), a) == e->v6.end()) {
            e->v6.push_back(a);
        }
    };
    std::string ip_buf;
    std::string name;
    size_t pos = 0;
    while (pos < text.size()) {
        size_t eol = text.find('\n', pos);
        if (eol == std::string_view::npos) eol = text.size();
        std::string_view line = text.substr(pos, eol - pos);
        pos = eol + 1;
        if (const size_t hash = line.find('#'); hash != std::string_view::npos) line = line.substr(0, hash);
        size_t i = 0;
        auto next_tok = [&]() -> std::string_view {
            while (i < line.size() && (line[i] == ' ' || line[i] == '\t' || line[i] == '\r')) ++i;
            const size_t start = i;
            while (i < line.size() && line[i] != ' ' && line[i] != '\t' && line[i] != '\r') ++i;
            return line.substr(start, i - start);
        };
        const std::string_view ip_tok = next_tok();
        if (ip_tok.empty() || ip_tok.find('%') != std::string_view::npos) continue;
        ip_buf.assign(ip_tok);
        std::array<unsigned char, 4> v4{};
        std::array<unsigned char, 16> v6{};
        Family fam = Family::none;
        if (inet_pton(AF_INET, ip_buf.c_str(), v4.data()) == 1) {
            if (!std::all_of(v4.begin(), v4.end(), [](unsigned char b) { return b == 0; })) fam = Family::v4;
        } else if (inet_pton(AF_INET6, ip_buf.c_str(), v6.data()) == 1) {
            if (!std::all_of(v6.begin(), v6.end(), [](unsigned char b) { return b == 0; })) fam = Family::v6;
        }
        if (fam == Family::none) continue;  // also 0.0.0.0, ::, scoped v6
        for (std::string_view tok = next_tok(); !tok.empty(); tok = next_tok()) {
            while (!tok.empty() && tok.back() == '.') tok.remove_suffix(1);
            if (!valid_name(tok)) continue;
            name.resize(tok.size());
            for (size_t k = 0; k < tok.size(); ++k) {
                name[k] = static_cast<char>(std::tolower(static_cast<unsigned char>(tok[k])));
            }
            if (fam == Family::v4) {
                add_v4(name, v4);
            } else {
                add_v6(name, v6);
            }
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

namespace {

constexpr size_t kMaxHostsBytes = 1024 * 1024;

bool apply_missing_hosts(const std::string& display_source, HostsStamp& stamp, std::vector<HostEntry>& entries,
                         std::string& source) {
    const HostsStamp missing{/*initialized=*/true, /*exists=*/false};
    if (stamp == missing) return false;
    stamp = missing;
    entries = parse_hosts("");
    source = display_source + " (unreadable)";
    return true;
}

#if defined(_WIN32)
void filetime_to_sec_nsec(const FILETIME& ft, int64_t& sec, int64_t& nsec) {
    const uint64_t ticks =
        (static_cast<uint64_t>(ft.dwHighDateTime) << 32) | static_cast<uint64_t>(ft.dwLowDateTime);
    sec = static_cast<int64_t>(ticks / 10000000ULL);
    nsec = static_cast<int64_t>((ticks % 10000000ULL) * 100ULL);
}

bool read_handle_bounded(HANDLE h, size_t limit, std::string& out) {
    out.clear();
    out.resize(limit);
    size_t total = 0;
    while (total < limit) {
        DWORD got = 0;
        const DWORD chunk = static_cast<DWORD>(limit - total);
        if (!ReadFile(h, out.data() + total, chunk, &got, nullptr)) return false;
        if (got == 0) break;
        total += got;
    }
    out.resize(total);
    return true;
}

bool reload_hosts_file_w(const std::wstring& path, const std::string& display_source, HostsStamp& stamp,
                         std::vector<HostEntry>& entries, std::string& source) {
    WIN32_FILE_ATTRIBUTE_DATA attr{};
    if (!GetFileAttributesExW(path.c_str(), GetFileExInfoStandard, &attr) ||
        (attr.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0) {
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    const uint64_t attr_size =
        (static_cast<uint64_t>(attr.nFileSizeHigh) << 32) | static_cast<uint64_t>(attr.nFileSizeLow);
    int64_t attr_sec = 0;
    int64_t attr_nsec = 0;
    filetime_to_sec_nsec(attr.ftLastWriteTime, attr_sec, attr_nsec);
    if (stamp.initialized && stamp.exists && stamp.size == attr_size && stamp.mtime_sec == attr_sec &&
        stamp.mtime_nsec == attr_nsec) {
        return false;
    }
    HANDLE h = CreateFileW(path.c_str(), GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE, nullptr,
                           OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) {
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    BY_HANDLE_FILE_INFORMATION info{};
    if (!GetFileInformationByHandle(h, &info) || (info.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0) {
        CloseHandle(h);
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    HostsStamp handle_stamp;
    handle_stamp.initialized = true;
    handle_stamp.exists = true;
    handle_stamp.size =
        (static_cast<uint64_t>(info.nFileSizeHigh) << 32) | static_cast<uint64_t>(info.nFileSizeLow);
    filetime_to_sec_nsec(info.ftLastWriteTime, handle_stamp.mtime_sec, handle_stamp.mtime_nsec);
    handle_stamp.dev_id = static_cast<uint64_t>(info.dwVolumeSerialNumber);
    handle_stamp.file_id =
        (static_cast<uint64_t>(info.nFileIndexHigh) << 32) | static_cast<uint64_t>(info.nFileIndexLow);
    if (stamp.initialized && handle_stamp == stamp) {
        CloseHandle(h);
        return false;
    }
    std::string text;
    const bool ok = read_handle_bounded(h, kMaxHostsBytes, text);
    CloseHandle(h);
    if (!ok) {
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    entries = parse_hosts(text);
    source = display_source;
    stamp = handle_stamp;
    return true;
}
#else
HostsStamp stamp_from_stat(const struct stat& st) {
    HostsStamp s;
    s.initialized = true;
    s.exists = true;
    s.size = st.st_size >= 0 ? static_cast<uint64_t>(st.st_size) : 0;
#if defined(__APPLE__)
    s.mtime_sec = static_cast<int64_t>(st.st_mtimespec.tv_sec);
    s.mtime_nsec = static_cast<int64_t>(st.st_mtimespec.tv_nsec);
#elif defined(__linux__) || (defined(_POSIX_C_SOURCE) && _POSIX_C_SOURCE >= 200809L)
    s.mtime_sec = static_cast<int64_t>(st.st_mtim.tv_sec);
    s.mtime_nsec = static_cast<int64_t>(st.st_mtim.tv_nsec);
#else
    s.mtime_sec = static_cast<int64_t>(st.st_mtime);
    s.mtime_nsec = 0;
#endif
    s.dev_id = static_cast<uint64_t>(st.st_dev);
    s.file_id = static_cast<uint64_t>(st.st_ino);
    return s;
}

bool read_fd_bounded(int fd, size_t limit, std::string& out) {
    out.clear();
    out.resize(limit);
    size_t total = 0;
    while (total < limit) {
        const ssize_t n = ::read(fd, out.data() + total, limit - total);
        if (n < 0) {
            if (errno == EINTR) continue;
            return false;
        }
        if (n == 0) break;
        total += static_cast<size_t>(n);
    }
    out.resize(total);
    return true;
}

bool reload_hosts_file_posix(const std::string& path, const std::string& display_source, HostsStamp& stamp,
                             std::vector<HostEntry>& entries, std::string& source) {
    struct stat st{};
    if (::stat(path.c_str(), &st) != 0 || S_ISDIR(st.st_mode)) {
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    const HostsStamp candidate = stamp_from_stat(st);
    if (stamp.initialized && candidate == stamp) return false;

    int flags = O_RDONLY;
#ifdef O_CLOEXEC
    flags |= O_CLOEXEC;
#endif
    const int fd = ::open(path.c_str(), flags);
    if (fd < 0) {
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    struct stat fst{};
    if (::fstat(fd, &fst) != 0 || S_ISDIR(fst.st_mode)) {
        ::close(fd);
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    const HostsStamp fd_stamp = stamp_from_stat(fst);
    if (stamp.initialized && fd_stamp == stamp) {
        ::close(fd);
        return false;
    }
    std::string text;
    const bool ok = read_fd_bounded(fd, kMaxHostsBytes, text);
    ::close(fd);
    if (!ok) {
        return apply_missing_hosts(display_source, stamp, entries, source);
    }
    entries = parse_hosts(text);
    source = display_source;
    stamp = fd_stamp;
    return true;
}
#endif

} // namespace

bool reload_hosts_if_changed(const std::string& path, HostsStamp& stamp, std::vector<HostEntry>& entries,
                             std::string& source) {
#if defined(_WIN32)
    if (path.empty()) {
        return apply_missing_hosts(path, stamp, entries, source);
    }
    const int needed = MultiByteToWideChar(CP_UTF8, 0, path.data(), static_cast<int>(path.size()), nullptr, 0);
    if (needed <= 0) {
        return apply_missing_hosts(path, stamp, entries, source);
    }
    std::wstring wpath(static_cast<size_t>(needed), L'\0');
    MultiByteToWideChar(CP_UTF8, 0, path.data(), static_cast<int>(path.size()), wpath.data(), needed);
    return reload_hosts_file_w(wpath, path, stamp, entries, source);
#else
    return reload_hosts_file_posix(path, path, stamp, entries, source);
#endif
}

bool reload_hosts_if_changed(HostsStamp& stamp, std::vector<HostEntry>& entries, std::string& source) {
#if DG_DNS_HAVE_RESOLV_CONF
    constexpr const char* kPath = "/etc/hosts";
    return reload_hosts_file_posix(kPath, kPath, stamp, entries, source);
#elif defined(_WIN32)
    // Windows keeps the same hosts(5) format in <system directory>\drivers\etc\hosts.
    constexpr const char* kDisplay = "%SystemRoot%\\System32\\drivers\\etc\\hosts";
    wchar_t sys[MAX_PATH] = {};
    const UINT n = GetSystemDirectoryW(sys, MAX_PATH);
    if (n > 0 && n < MAX_PATH) {
        const std::wstring path = std::wstring(sys, n) + L"\\drivers\\etc\\hosts";
        return reload_hosts_file_w(path, kDisplay, stamp, entries, source);
    }
    return apply_missing_hosts(kDisplay, stamp, entries, source);
#else
    const HostsStamp built_in{/*initialized=*/true, /*exists=*/false};
    if (stamp == built_in) return false;
    stamp = built_in;
    entries = parse_hosts("");
    source = "built-in localhost only";
    return true;
#endif
}

std::vector<HostEntry> load_hosts(std::string& source) {
    HostsStamp stamp;
    std::vector<HostEntry> entries;
    reload_hosts_if_changed(stamp, entries, source);
    return entries;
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
