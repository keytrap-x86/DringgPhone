#include "system_resolver.hpp"

#include "log.hpp"

#include <algorithm>
#include <cstring>
#include <thread>

#if defined(_WIN32)
#include <winsock2.h>
#include <ws2tcpip.h>
#else
#include <netdb.h>
#include <netinet/in.h>
#include <sys/socket.h>
#endif
#if defined(__APPLE__)
#include <dns_sd.h>
#include <poll.h>
#endif

namespace dringg::sysdns {

namespace {

// Error texts the transaction layer puts into the reason of a failed request
// (pj_strerror). A private range in PJLIB's user error space.
constexpr pj_status_t kErrStart = PJ_ERRNO_START_USER + PJ_ERRNO_SPACE_SIZE * 40;
constexpr pj_status_t kErrTimeout = kErrStart + 1;
constexpr pj_status_t kErrNxdomain = kErrStart + 2;
constexpr pj_status_t kErrNoAddress = kErrStart + 3;
constexpr pj_status_t kErrFailure = kErrStart + 4;

pj_str_t error_text(pj_status_t code, char* buf, pj_size_t size) {
    const char* text = "DNS lookup failed";
    if (code == kErrTimeout) text = "DNS lookup timed out";
    else if (code == kErrNxdomain) text = "DNS: host name not found (NXDOMAIN)";
    else if (code == kErrNoAddress) text = "DNS failure (no usable address for this network)";
    pj_str_t out;
    out.ptr = buf;
    out.slen = 0;
    if (buf && size > 0) {
        const pj_size_t n = std::min<pj_size_t>(std::strlen(text), size - 1);
        std::memcpy(buf, text, n);
        buf[n] = '\0';
        out.slen = static_cast<pj_ssize_t>(n);
    }
    return out;
}

SipResolver* g_active = nullptr;  // engine thread; one engine per process

pjsip_transport_type_e base_type(const pjsip_host_info* t) {
    int type = t->type & ~PJSIP_TRANSPORT_IPV6;
    if (type == PJSIP_TRANSPORT_UNSPECIFIED) {
        if (t->flag & PJSIP_TRANSPORT_SECURE) type = PJSIP_TRANSPORT_TLS;
        else if (t->flag & PJSIP_TRANSPORT_RELIABLE) type = PJSIP_TRANSPORT_TCP;
        else type = PJSIP_TRANSPORT_UDP;
    }
    return static_cast<pjsip_transport_type_e>(type);
}

// ---- getaddrinfo / DNS-SD (helper threads) ------------------------------------------

Outcome add_addresses(const std::string& host, uint16_t port, uint16_t prio, uint16_t weight,
                      std::vector<Address>& out, std::string& detail) {
    addrinfo hints{};
    hints.ai_family = AF_UNSPEC;
    hints.ai_socktype = SOCK_DGRAM;  // one entry per address
    hints.ai_flags = AI_ADDRCONFIG;
    addrinfo* res = nullptr;
    const int rc = ::getaddrinfo(host.c_str(), nullptr, &hints, &res);
    if (rc != 0) {
        detail = "getaddrinfo(" + host + "): " + std::to_string(rc);
        if (rc == EAI_NONAME) return Outcome::nxdomain;
#if defined(EAI_NODATA) && EAI_NODATA != EAI_NONAME
        if (rc == EAI_NODATA) return Outcome::nxdomain;
#endif
        if (rc == EAI_AGAIN) return Outcome::timeout;
        return Outcome::failure;
    }
    for (addrinfo* ai = res; ai; ai = ai->ai_next) {
        Address a;
        a.port = port;
        a.priority = prio;
        a.weight = weight;
        a.name = host;
        if (ai->ai_family == AF_INET && ai->ai_addrlen >= sizeof(sockaddr_in)) {
            sockaddr_in in4{};
            std::memcpy(&in4, ai->ai_addr, sizeof(in4));
            std::memcpy(a.ip.data(), &in4.sin_addr, 4);
        } else if (ai->ai_family == AF_INET6 && ai->ai_addrlen >= sizeof(sockaddr_in6)) {
            sockaddr_in6 in6{};
            std::memcpy(&in6, ai->ai_addr, sizeof(in6));
            if (in6.sin6_scope_id != 0) continue;  // link-local: PJSIP cannot address a scope
            a.v6 = true;
            std::memcpy(a.ip.data(), &in6.sin6_addr, 16);
        } else {
            continue;
        }
        const bool dup = std::any_of(out.begin(), out.end(), [&](const Address& b) {
            return b.v6 == a.v6 && b.ip == a.ip && b.port == a.port;
        });
        if (!dup) out.push_back(std::move(a));
    }
    ::freeaddrinfo(res);
    return Outcome::ok;
}

struct SrvRecord {
    uint16_t priority = 0;
    uint16_t weight = 0;
    uint16_t port = 0;
    std::string target;
};

#if defined(__APPLE__)
// SRV through mDNSResponder (DNSServiceQueryRecord): the query never leaves
// from our own socket. Outcome::ok with records, nxdomain for "no such
// record/name", timeout, failure.
struct SrvContext {
    std::vector<SrvRecord> records;
    bool done = false;
    bool negative = false;
    DNSServiceErrorType error = kDNSServiceErr_NoError;
};

void DNSSD_API srv_reply(DNSServiceRef, DNSServiceFlags flags, uint32_t, DNSServiceErrorType err, const char*,
                         uint16_t rrtype, uint16_t, uint16_t rdlen, const void* rdata, uint32_t, void* ctx_ptr) {
    auto* ctx = static_cast<SrvContext*>(ctx_ptr);
    if (err == kDNSServiceErr_NoSuchRecord || err == kDNSServiceErr_NoSuchName) {
        ctx->negative = true;
    } else if (err != kDNSServiceErr_NoError) {
        ctx->error = err;
    } else if (rrtype == kDNSServiceType_SRV && (flags & kDNSServiceFlagsAdd) && rdlen >= 7) {
        const auto* p = static_cast<const unsigned char*>(rdata);
        if (rdlen == 7 && p[6] == 0) {
            // RFC 2782: target "." declares the service is not available.
            ctx->negative = true;
        } else {
            SrvRecord r;
            r.priority = static_cast<uint16_t>((p[0] << 8) | p[1]);
            r.weight = static_cast<uint16_t>((p[2] << 8) | p[3]);
            r.port = static_cast<uint16_t>((p[4] << 8) | p[5]);
            size_t i = 6;
            bool valid = true;
            while (i < rdlen && p[i] != 0) {  // uncompressed wire-format name
                const size_t len = p[i];
                if (len > 63 || i + 1 + len > rdlen) {
                    valid = false;
                    break;
                }
                if (!r.target.empty()) r.target += '.';
                r.target.append(reinterpret_cast<const char*>(p + i + 1), len);
                i += 1 + len;
            }
            if (!valid || i >= rdlen || p[i] != 0) r.target.clear();
            if (!r.target.empty() && r.target != "." && r.port != 0) ctx->records.push_back(std::move(r));
        }
    }
    ctx->done = (flags & kDNSServiceFlagsMoreComing) == 0;
}

Outcome query_srv(const std::string& name, std::vector<SrvRecord>& out, std::string& detail) {
    SrvContext ctx;
    DNSServiceRef ref = nullptr;
    const DNSServiceErrorType st =
        DNSServiceQueryRecord(&ref, kDNSServiceFlagsReturnIntermediates, 0, name.c_str(), kDNSServiceType_SRV,
                              kDNSServiceClass_IN, &srv_reply, &ctx);
    if (st != kDNSServiceErr_NoError || !ref) {
        detail = "DNSServiceQueryRecord: " + std::to_string(st);
        return Outcome::failure;
    }
    const int fd = DNSServiceRefSockFD(ref);
    if (fd < 0) {
        DNSServiceRefDeallocate(ref);
        detail = "DNSServiceRefSockFD failed";
        return Outcome::failure;
    }
    const auto deadline = std::chrono::steady_clock::now() + kSrvTimeout;
    Outcome outcome = Outcome::timeout;
    while (true) {
        const auto left = std::chrono::duration_cast<std::chrono::milliseconds>(deadline - std::chrono::steady_clock::now());
        if (left.count() <= 0) break;
        pollfd p{fd, POLLIN, 0};
        const int n = ::poll(&p, 1, static_cast<int>(left.count()));
        if (n < 0) {
            if (errno == EINTR) continue;
            outcome = Outcome::failure;
            break;
        }
        if (n == 0) break;
        if (DNSServiceProcessResult(ref) != kDNSServiceErr_NoError) {
            outcome = Outcome::failure;
            break;
        }
        if (ctx.error != kDNSServiceErr_NoError) {
            detail = "SRV " + name + ": " + std::to_string(ctx.error);
            outcome = Outcome::failure;
            break;
        }
        if (!ctx.records.empty() && ctx.done) {
            outcome = Outcome::ok;
            break;
        }
        if (ctx.negative && ctx.done) {
            outcome = Outcome::nxdomain;
            break;
        }
    }
    DNSServiceRefDeallocate(ref);
    out = std::move(ctx.records);
    return outcome;
}
#endif

class PlatformBackend final : public Backend {
public:
    Answer lookup(const Query& q) override {
        Answer a;
#if defined(__APPLE__)
        if (!q.srv_name.empty()) {
            std::vector<SrvRecord> srv;
            const Outcome so = query_srv(q.srv_name, srv, a.detail);
            if (so == Outcome::ok) {
                std::stable_sort(srv.begin(), srv.end(), [](const SrvRecord& x, const SrvRecord& y) {
                    return x.priority != y.priority ? x.priority < y.priority : x.weight > y.weight;
                });
                Outcome last = Outcome::no_address;
                for (const auto& r : srv) {
                    const Outcome o = add_addresses(r.target, r.port, r.priority, r.weight, a.addrs, a.detail);
                    if (o != Outcome::ok) last = o;
                }
                a.outcome = a.addrs.empty() ? last : Outcome::ok;
                return a;
            }
            // RFC 3263 4.2: no SRV records -> the host name's own addresses.
        }
#endif
        a.outcome = add_addresses(q.host, 0, 0, 0, a.addrs, a.detail);
        if (a.outcome == Outcome::ok && a.addrs.empty()) a.outcome = Outcome::no_address;
        return a;
    }
};

} // namespace

std::shared_ptr<Backend> platform_backend() { return std::make_shared<PlatformBackend>(); }

std::vector<Address> select_addresses(const std::vector<Address>& in, const Selection& s) {
    std::vector<Address> out;
    for (const auto& a : in) {
        if (a.v6 && (s.v4_only || !s.have_v6)) continue;
        if (!a.v6 && (s.v6_only || !s.have_v4)) continue;
        out.push_back(a);
    }
    const bool pv6 = s.prefer_v6;
    std::stable_sort(out.begin(), out.end(), [pv6](const Address& x, const Address& y) {
        if (x.priority != y.priority) return x.priority < y.priority;
        if (x.weight != y.weight) return x.weight > y.weight;
        if (x.v6 != y.v6) return x.v6 == pv6;
        return false;
    });
    return out;
}

int pj_status_of(Outcome o) {
    switch (o) {
        case Outcome::ok: return PJ_SUCCESS;
        case Outcome::timeout: return kErrTimeout;
        case Outcome::nxdomain: return kErrNxdomain;
        case Outcome::no_address: return kErrNoAddress;
        case Outcome::failure: return kErrFailure;
    }
    return kErrFailure;
}

void register_error_texts() {
    // PJLIB forgets registered error spaces at pj_shutdown (every engine
    // destroy): registered per engine; PJ_EEXISTS while still registered.
    (void)pj_register_strerror(kErrStart, PJ_ERRNO_SPACE_SIZE, &error_text);
}

// ---- SipResolver ----------------------------------------------------------------------

SipResolver::SipResolver(std::shared_ptr<Backend> backend, std::function<void()> wake, SelectionFn selection,
                         std::chrono::milliseconds timeout)
    : backend_(std::move(backend)), shared_(std::make_shared<Shared>()), selection_(std::move(selection)),
      timeout_(timeout) {
    shared_->wake = std::move(wake);
    register_error_texts();
}

SipResolver::~SipResolver() { close(); }

void SipResolver::install(pjsip_endpoint* endpt) {
    static pjsip_ext_resolver ext = {&SipResolver::hook};
    const pj_status_t st = pjsip_endpt_set_ext_resolver(endpt, &ext);
    if (st != PJ_SUCCESS) throw std::runtime_error("cannot install the system resolver (" + std::to_string(st) + ")");
    g_active = this;
    installed_ = true;
}

void SipResolver::close() {
    {
        std::lock_guard<std::mutex> lock(shared_->mutex);
        shared_->closed = true;
        shared_->done.clear();
    }
    if (g_active == this) g_active = nullptr;
    std::map<uint64_t, Pending> pending;
    pending.swap(pending_);
    for (auto& [id, p] : pending) (*p.cb)(PJ_ECANCELLED, p.token, nullptr);
}

void SipResolver::hook(pjsip_resolver_t*, pj_pool_t*, const pjsip_host_info* target, void* token,
                       pjsip_resolver_callback* cb) {
    if (!g_active) {
        (*cb)(PJ_ECANCELLED, token, nullptr);
        return;
    }
    g_active->resolve(target, token, cb);
}

void SipResolver::resolve(const pjsip_host_info* target, void* token, pjsip_resolver_callback* cb) {
    Pending p;
    p.host.assign(target->addr.host.ptr, static_cast<size_t>(target->addr.host.slen));
    p.type = base_type(target);
    p.port = static_cast<uint16_t>(target->addr.port);
    p.v6_flag = (target->type & PJSIP_TRANSPORT_IPV6) != 0;
    p.reliable = (pjsip_transport_get_flag_from_type(p.type) & PJSIP_TRANSPORT_RELIABLE) != 0;
    p.token = token;
    p.cb = cb;

    // Literals: no lookup, except an IPv4 literal for an IPv6-bound account
    // (NAT64: the system resolver synthesises the IPv6 address).
    pj_str_t host = target->addr.host;
    Address lit;
    bool is_literal = false;
    pj_in6_addr a6;
    pj_in_addr a4;
    if (pj_inet_pton(pj_AF_INET6(), &host, &a6) == PJ_SUCCESS) {
        lit.v6 = true;
        std::memcpy(lit.ip.data(), &a6, 16);
        is_literal = true;
    } else if (pj_inet_pton(pj_AF_INET(), &host, &a4) == PJ_SUCCESS) {
        std::memcpy(lit.ip.data(), &a4, 4);
        is_literal = !p.v6_flag;
    }
    if (is_literal) {
        lit.name = p.host;
        Answer a;
        a.outcome = Outcome::ok;
        a.addrs.push_back(std::move(lit));
        deliver(p, a);
        return;
    }

    Query q;
    q.host = p.host;
    const bool ipv4_literal = pj_inet_pton(pj_AF_INET(), &host, &a4) == PJ_SUCCESS;
    if (p.port == 0 && !ipv4_literal) {
        const char* prefix = p.type == PJSIP_TRANSPORT_TLS   ? "_sips._tcp."
                             : p.type == PJSIP_TRANSPORT_TCP ? "_sip._tcp."
                                                             : "_sip._udp.";
        q.srv_name = prefix + p.host;
    }
    const uint64_t id = next_id_++;
    p.deadline = std::chrono::steady_clock::now() + timeout_;
    log::debug("DNS (system): resolving " + p.host + (q.srv_name.empty() ? "" : " (SRV " + q.srv_name + ")"));
    try {
        std::thread([shared = shared_, backend = backend_, q, id] {
            Answer a;
            try {
                a = backend->lookup(q);
            } catch (...) {
                a.outcome = Outcome::failure;
            }
            std::lock_guard<std::mutex> lock(shared->mutex);
            if (shared->closed) return;
            shared->done.emplace_back(id, std::move(a));
            if (shared->wake) shared->wake();
        }).detach();
    } catch (...) {
        Answer a;
        a.outcome = Outcome::failure;
        deliver(p, a);
        return;
    }
    pending_.emplace(id, std::move(p));
}

void SipResolver::poll() {
    if (pending_.empty()) return;
    std::deque<std::pair<uint64_t, Answer>> done;
    {
        std::lock_guard<std::mutex> lock(shared_->mutex);
        done.swap(shared_->done);
    }
    for (auto& [id, answer] : done) {
        auto it = pending_.find(id);
        if (it == pending_.end()) continue;  // timed out before
        Pending p = std::move(it->second);
        pending_.erase(it);
        if (answer.outcome != Outcome::ok) log::debug("DNS (system): " + p.host + " failed: " + answer.detail);
        deliver(p, answer);
    }
    const auto now = std::chrono::steady_clock::now();
    for (auto it = pending_.begin(); it != pending_.end();) {
        if (now < it->second.deadline) {
            ++it;
            continue;
        }
        Pending p = std::move(it->second);
        it = pending_.erase(it);
        log::info("DNS (system): lookup of a SIP server name timed out after " + std::to_string(timeout_.count()) +
                  " ms");
        Answer a;
        a.outcome = Outcome::timeout;
        deliver(p, a);
    }
}

void SipResolver::deliver(const Pending& p, const Answer& a) {
    if (a.outcome != Outcome::ok) {
        (*p.cb)(pj_status_of(a.outcome), p.token, nullptr);
        return;
    }
    const std::vector<Address> sel = select_addresses(a.addrs, selection_(p.v6_flag, p.reliable));
    if (sel.empty()) {
        (*p.cb)(kErrNoAddress, p.token, nullptr);
        return;
    }
    pjsip_server_addresses sa;
    pj_bzero(&sa, sizeof(sa));
    for (const Address& x : sel) {
        if (sa.count >= PJSIP_MAX_RESOLVED_ADDRESSES) break;
        auto& e = sa.entry[sa.count];
        e.name = pj_str(const_cast<char*>(x.name.c_str()));  // copied by PJSIP inside the callback
        e.type = static_cast<pjsip_transport_type_e>(p.type | (x.v6 ? PJSIP_TRANSPORT_IPV6 : 0));
        const uint16_t port = x.port   ? x.port
                              : p.port ? p.port
                                       : static_cast<uint16_t>(pjsip_transport_get_default_port_for_type(e.type));
        pj_sockaddr_init(x.v6 ? pj_AF_INET6() : pj_AF_INET(), &e.addr, nullptr, port);
        if (x.v6) std::memcpy(&e.addr.ipv6.sin6_addr, x.ip.data(), 16);
        else std::memcpy(&e.addr.ipv4.sin_addr, x.ip.data(), 4);
        e.addr_len = pj_sockaddr_get_len(&e.addr);
        e.priority = x.priority;
        e.weight = x.weight;
        ++sa.count;
    }
    (*p.cb)(PJ_SUCCESS, p.token, &sa);
}

} // namespace dringg::sysdns
