// DNS servers for PJSIP's asynchronous resolver (CORE-014, REVIEW-001 R7).
//
// With at least one server configured PJSIP resolves SIP targets with its own
// non-blocking resolver on the engine thread's ioqueue (RFC 3263 SRV then
// A/AAAA; PJSIP 2.17 does no NAPTR). Without one it falls back to a blocking
// getaddrinfo() on the engine thread.
#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>
#include <vector>

struct sockaddr;  // <sys/socket.h> / <winsock2.h>

namespace dringg::dns {

// PJSUA accepts at most 4 name servers.
constexpr size_t kMaxServers = 4;

struct Server {
    std::string ip;      // IPv4 or IPv6 literal, no brackets, no scope id
    uint16_t port = 53;
    bool operator==(const Server&) const = default;
};

// Parses dg_engine_config.dns_servers: 1..4 comma-separated entries, each
// "a.b.c.d", "a.b.c.d:port", "[v6]" or "[v6]:port" (an unbracketed IPv6
// literal is accepted when no port is given). No whitespace, no empty
// entries, no host names (resolving the resolver would need a resolver), no
// unspecified addresses (0.0.0.0, ::), port 1..65535. On failure returns false
// and a reason in `error`.
bool parse_servers(std::string_view list, std::vector<Server>& out, std::string& error);

// "nameserver <ip>" lines of resolv.conf(5) text, in order, at most
// kMaxServers. Entries that are not plain IP literals (e.g. link-local IPv6
// with a %scope, which PJSIP cannot address) are skipped.
std::vector<Server> parse_resolv_conf(std::string_view text);

// Name servers as libresolv's res_getservers() reports them (Apple
// platforms), in order, at most kMaxServers. IPv4 and IPv6 are kept with their
// port (0 => 53); scoped IPv6 (a non-zero sin6_scope_id, or link-local
// fe80::/10, which PJSIP cannot address), unspecified addresses, other
// families, null entries and duplicates are skipped -- the same rules as
// parse_resolv_conf. Pure; unit tested with hand-made sockaddrs.
std::vector<Server> servers_from_sockaddrs(const sockaddr* const* addrs, size_t count);

// The host's resolvers.
//  - Apple (macOS, iOS): libresolv (res_ninit + res_getservers). Apple's
//    libresolv takes the DEFAULT resolver from the SystemConfiguration DNS
//    state (dns_configuration_copy), live, without reading a file. iOS apps
//    cannot read /etc/resolv.conf; on macOS the result equals the file (configd
//    writes the same default resolver there), which is only read as a fallback
//    when libresolv reports nothing. Scoped / per-domain resolvers (split-DNS
//    VPNs: the "scutil --dns" resolvers with a domain or an if_index only) are
//    visible in neither.
//  - Linux: /etc/resolv.conf.
//  - Other platforms: empty (apps must pass dns_servers).
// `source` names what was read.
std::vector<Server> discover_system(std::string& source);

// PJSIP's resolver only speaks DNS: it never reads the hosts file that
// getaddrinfo() honours, so "localhost" or a test server named in /etc/hosts
// would leak to (and usually fail at) the upstream DNS server. The engine
// injects these entries into the resolver cache instead (see engine.cpp).
struct HostEntry {
    std::string name;                              // lower-case
    std::vector<std::array<unsigned char, 4>> v4;  // network byte order
    std::vector<std::array<unsigned char, 16>> v6;
};
struct HostsStamp {
    bool initialized = false;
    bool exists = false;
    uint64_t size = 0;
    int64_t mtime_sec = 0;
    int64_t mtime_nsec = 0;
    uint64_t dev_id = 0;
    uint64_t file_id = 0;
    bool operator==(const HostsStamp&) const = default;
};
constexpr size_t kMaxHostNames = 1024;
constexpr size_t kMaxAddrsPerName = 8;
// hosts(5) text: "<ip> <name> [aliases...]" with '#' comments. Scoped IPv6
// and invalid names are skipped; RFC 6761 "localhost" (127.0.0.1, ::1) is
// always present.
std::vector<HostEntry> parse_hosts(std::string_view text);
// /etc/hosts on macOS and Linux, %SystemRoot%\System32\drivers\etc\hosts on Windows (else only
// localhost). `source` names what was read.
std::vector<HostEntry> load_hosts(std::string& source);
// Checks the platform's hosts file metadata against `stamp`. Returns false
// without opening or parsing the file when unchanged. On first load or when
// metadata changes (including disappearance/recovery), updates `stamp`,
// `entries`, and `source`, and returns true.
bool reload_hosts_if_changed(HostsStamp& stamp, std::vector<HostEntry>& entries, std::string& source);
// Path-based overload (primarily for unit tests).
bool reload_hosts_if_changed(const std::string& path, HostsStamp& stamp, std::vector<HostEntry>& entries,
                             std::string& source);

// "1.1.1.1:53, [::1]:53" for logs.
std::string describe(const std::vector<Server>& servers);

} // namespace dringg::dns
