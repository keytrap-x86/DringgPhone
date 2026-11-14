// SIP server resolution through the platform's SYSTEM resolver (CORE-041).
//
// On Apple platforms the core does not talk to name servers from its own
// sockets (PJSIP's resolver): iOS Local Network privacy silently filters an
// app's own packets to a LAN name server, NAT64 synthesis, VPN and split-DNS
// configurations only exist inside the system resolver (mDNSResponder). There
// the engine installs SipResolver as PJSIP's external resolver
// (pjsip_endpt_set_ext_resolver): SRV records through DNSServiceQueryRecord
// (dns_sd.h), addresses through getaddrinfo(AI_ADDRCONFIG), both answered by
// mDNSResponder. The blocking lookups run on a helper thread; the result is
// handed to PJSIP on the engine thread as literal addresses. The request URI,
// Host and the TLS server name stay the ORIGINAL host name (PJSIP verifies the
// certificate against tdata->dest_info.name, never against the literal).
//
// Every lookup is bounded (kLookupTimeout, below the 32 s transaction timer F)
// and fails with a specific reason (registered PJ error texts): "DNS lookup
// timed out", "DNS: host name not found", "DNS failure (no usable address for
// this network)", "DNS lookup failed".
//
// Address selection (select_addresses, pure and unit-tested):
//  - target type with PJSIP_TRANSPORT_IPV6 (an account bound to an IPv6
//    transport): IPv6 addresses only (on a NAT64 network the system resolver
//    has synthesised them for IPv4-only servers, also for IPv4 literals);
//  - TCP/TLS target without it (account bound to an IPv4 listener): IPv4 only;
//  - UDP target without it (unbound UDP account): both families whose UDP
//    transport exists, IPv4 first unless the network has no usable IPv4.
//    Within the same SRV priority the preferred family comes first.
#pragma once

#include <array>
#include <chrono>
#include <cstdint>
#include <deque>
#include <functional>
#include <map>
#include <memory>
#include <mutex>
#include <string>
#include <vector>

#include <pjsip.h>

namespace dringg::sysdns {

inline constexpr auto kLookupTimeout = std::chrono::seconds(10);
inline constexpr auto kSrvTimeout = std::chrono::seconds(4);

struct Address {
    bool v6 = false;
    std::array<uint8_t, 16> ip{};  // first 4 bytes for IPv4
    uint16_t port = 0;             // 0: target / default port
    uint16_t priority = 0;         // SRV
    uint16_t weight = 0;           // SRV
    std::string name;              // SRV target (or the queried host)
};

enum class Outcome { ok, timeout, nxdomain, no_address, failure };

struct Answer {
    Outcome outcome = Outcome::failure;
    std::vector<Address> addrs;
    std::string detail;  // for DEBUG logs
};

struct Query {
    std::string host;      // name or IPv4 literal (synthesis)
    std::string srv_name;  // "_sip._udp.<host>" etc.; empty: no SRV lookup
    uint16_t default_port = 5060;
};

// The blocking part of a lookup; called on a helper thread, never on the
// engine thread. Implementations must be thread-safe.
class Backend {
public:
    virtual ~Backend() = default;
    virtual Answer lookup(const Query& q) = 0;
};

// Apple: DNSServiceQueryRecord (SRV) + getaddrinfo. Elsewhere: getaddrinfo
// only (no SRV); not used by default there (see Engine).
std::shared_ptr<Backend> platform_backend();

// What the network and the engine's transports allow (engine thread).
struct Selection {
    bool v4_only = false;   // reliable target without IPv6 flag
    bool v6_only = false;   // target with PJSIP_TRANSPORT_IPV6
    bool have_v4 = true;    // a transport of this protocol/family exists
    bool have_v6 = true;
    bool prefer_v6 = false; // the network has no usable IPv4
};

// Pure: filters `in` by family and orders it (SRV priority ascending, weight
// descending, preferred family first within a priority; stable otherwise).
std::vector<Address> select_addresses(const std::vector<Address>& in, const Selection& s);

// PJ status for an outcome (registered texts; PJ_SUCCESS for ok).
int pj_status_of(Outcome o);
// Registers the error texts with PJLIB (after pj_init; idempotent).
void register_error_texts();

// The engine side: PJSIP external resolver. Engine thread only, except the
// worker threads it starts (they only touch Shared).
class SipResolver {
public:
    using SelectionFn = std::function<Selection(bool target_v6, bool reliable)>;
    SipResolver(std::shared_ptr<Backend> backend, std::function<void()> wake, SelectionFn selection,
                std::chrono::milliseconds timeout = kLookupTimeout);
    ~SipResolver();  // close()
    SipResolver(const SipResolver&) = delete;
    SipResolver& operator=(const SipResolver&) = delete;

    // Makes this the resolver PJSIP's external hook dispatches to.
    void install(pjsip_endpoint* endpt);
    // Completes every pending lookup with PJ_ECANCELLED and stops accepting
    // worker results; the hook then fails new lookups at once. Engine thread.
    void close();
    // Delivers finished lookups and expired timeouts to PJSIP. Engine thread.
    void poll();
    size_t pending() const { return pending_.size(); }

private:
    struct Shared {
        std::mutex mutex;
        std::deque<std::pair<uint64_t, Answer>> done;
        std::function<void()> wake;
        bool closed = false;
    };
    struct Pending {
        std::string host;
        pjsip_transport_type_e type = PJSIP_TRANSPORT_UNSPECIFIED;
        uint16_t port = 0;
        bool v6_flag = false;
        bool reliable = false;
        void* token = nullptr;
        pjsip_resolver_callback* cb = nullptr;
        std::chrono::steady_clock::time_point deadline;
    };
    static void hook(pjsip_resolver_t* res, pj_pool_t* pool, const pjsip_host_info* target, void* token,
                     pjsip_resolver_callback* cb);
    void resolve(const pjsip_host_info* target, void* token, pjsip_resolver_callback* cb);
    void deliver(const Pending& p, const Answer& a);

    std::shared_ptr<Backend> backend_;
    std::shared_ptr<Shared> shared_;
    SelectionFn selection_;
    std::chrono::milliseconds timeout_;
    std::map<uint64_t, Pending> pending_;
    uint64_t next_id_ = 1;
    bool installed_ = false;
};

} // namespace dringg::sysdns
