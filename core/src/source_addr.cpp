#include "source_addr.hpp"

#include "log.hpp"

#include <mutex>

namespace dringg::source {

namespace {

std::mutex g_mutex;
std::function<std::optional<pj_sockaddr>(const pj_sockaddr&)> g_lookup;  // test hook, guarded by g_mutex
bool g_rewrite_datagram = true;  // engine thread; false with STUN (the published address is the mapped one)

std::string str(const pj_str_t& s) { return std::string(s.ptr ? s.ptr : "", s.ptr ? static_cast<size_t>(s.slen) : 0); }

std::string print_addr(const pj_sockaddr& a, unsigned flags) {
    char buf[PJ_INET6_ADDRSTRLEN + 10] = {};
    pj_sockaddr_print(&a, buf, sizeof(buf), flags);
    return buf;
}

bool unspecified(const std::string& host) { return host.empty() || host == "0.0.0.0" || host == "::"; }

// Replaces `host` (pool string) when choose_host() says so.
bool fix_host(pj_pool_t* pool, pj_str_t& host, const std::string& published, const std::string& actual) {
    const std::string current = str(host);
    const std::string wanted = choose_host(current, published, actual);
    if (wanted == current) return false;
    pj_strdup2(pool, &host, wanted.c_str());
    return true;
}

pj_status_t on_tx(pjsip_tx_data* tdata) {
    pjsip_transport* tr = tdata->tp_info.transport;
    if (!tr || !tdata->msg) return PJ_SUCCESS;
    // A retransmission (already printed): headers were fixed the first time.
    if (pjsip_tx_data_is_valid(tdata)) return PJ_SUCCESS;
    const bool datagram = (tr->flag & PJSIP_TRANSPORT_DATAGRAM) != 0;
    const bool is_request = tdata->msg->type == PJSIP_REQUEST_MSG;
    std::string published;
    std::string actual;
    if (datagram) {
        published = str(tr->local_name.host);
        if (g_rewrite_datagram) {
            if (const auto src = route_source(tdata->tp_info.dst_addr)) actual = print_addr(*src, 0);
        }
    } else {
        published = tr->factory ? str(tr->factory->addr_name.host) : std::string();
        actual = str(tr->local_name.host);  // the connected socket's local address
    }
    bool changed = false;
    if (!unspecified(actual) && !published.empty() && published != actual) {
        if (is_request) {
            auto* via = static_cast<pjsip_via_hdr*>(pjsip_msg_find_hdr(tdata->msg, PJSIP_H_VIA, nullptr));
            if (via) changed |= fix_host(tdata->pool, via->sent_by.host, published, actual);
        }
        for (auto* c = static_cast<pjsip_contact_hdr*>(pjsip_msg_find_hdr(tdata->msg, PJSIP_H_CONTACT, nullptr)); c;
             c = static_cast<pjsip_contact_hdr*>(pjsip_msg_find_hdr(tdata->msg, PJSIP_H_CONTACT, c->next))) {
            // expires=0: PJSUA removing the binding it registered under the
            // published address (its Contact update after the first answer);
            // rewritten it would remove the binding just registered.
            if (c->star || !c->uri || c->expires == 0) continue;
            if (!PJSIP_URI_SCHEME_IS_SIP(c->uri) && !PJSIP_URI_SCHEME_IS_SIPS(c->uri)) continue;
            auto* uri = static_cast<pjsip_sip_uri*>(pjsip_uri_get_uri(c->uri));
            changed |= fix_host(tdata->pool, uri->host, published, actual);
        }
        if (changed) pjsip_tx_data_invalidate_msg(tdata);
    }
    if (is_request && tdata->msg->line.req.method.id == PJSIP_REGISTER_METHOD) {
        const std::string local =
            datagram ? (unspecified(actual) ? published : actual) + ":" + std::to_string(tr->local_name.port)
                     : str(tr->local_name.host) + ":" + std::to_string(tr->local_name.port);
        log::info(std::string("REGISTER sent to ") + print_addr(tdata->tp_info.dst_addr, 3) + " over " +
                  tr->type_name + " from " + local + (changed ? " (Via/Contact: route source, not published " +
                                                                    published + ")"
                                                              : ""));
    }
    return PJ_SUCCESS;
}

pj_status_t on_tx_request(pjsip_tx_data* tdata) { return on_tx(tdata); }
pj_status_t on_tx_response(pjsip_tx_data* tdata) { return on_tx(tdata); }

pj_bool_t on_rx_response(pjsip_rx_data* rdata) {
    const pjsip_msg* msg = rdata->msg_info.msg;
    if (msg && rdata->msg_info.cseq && rdata->msg_info.cseq->method.id == PJSIP_REGISTER_METHOD) {
        log::info("REGISTER answered " + std::to_string(msg->line.status.code) + " " + str(msg->line.status.reason) +
                  " by " + std::string(rdata->pkt_info.src_name) + ":" + std::to_string(rdata->pkt_info.src_port) +
                  " (" + rdata->tp_info.transport->type_name + ")");
    }
    return PJ_FALSE;  // only observing
}

// Just before PJSIP's message printer (PJSIP_MOD_PRIORITY_TRANSPORT_LAYER) on
// the way out, just before the transaction layer on the way in.
pjsip_module g_module = {
    nullptr, nullptr,                            // prev, next
    {const_cast<char*>("mod-dg-source"), 13},    // name
    -1,                                          // id
    PJSIP_MOD_PRIORITY_TRANSPORT_LAYER + 1,      // priority
    nullptr, nullptr, nullptr, nullptr,          // load, start, stop, unload
    nullptr,                                     // on_rx_request
    &on_rx_response,                             // on_rx_response
    &on_tx_request,                              // on_tx_request
    &on_tx_response,                             // on_tx_response
    nullptr,                                     // on_tsx_state
};

} // namespace

std::string choose_host(const std::string& host, const std::string& published, const std::string& actual) {
    if (actual.empty() || unspecified(actual) || published.empty()) return host;
    return host == published ? actual : host;
}

std::optional<pj_sockaddr> route_source(const pj_sockaddr& dst) {
    {
        std::lock_guard<std::mutex> lock(g_mutex);
        if (g_lookup) return g_lookup(dst);
    }
    const int af = dst.addr.sa_family;
    if (af != pj_AF_INET() && af != pj_AF_INET6()) return std::nullopt;
    pj_sock_t sock = PJ_INVALID_SOCKET;
    if (pj_sock_socket(af, pj_SOCK_DGRAM(), 0, &sock) != PJ_SUCCESS) return std::nullopt;
    std::optional<pj_sockaddr> out;
    pj_sockaddr target;
    pj_sockaddr_cp(&target, &dst);
    if (pj_sockaddr_get_port(&target) == 0) pj_sockaddr_set_port(&target, 5060);
    if (pj_sock_connect(sock, &target, pj_sockaddr_get_len(&target)) == PJ_SUCCESS) {
        pj_sockaddr local;
        int len = sizeof(local);
        if (pj_sock_getsockname(sock, &local, &len) == PJ_SUCCESS && pj_sockaddr_has_addr(&local)) out = local;
    }
    pj_sock_close(sock);
    return out;
}

void install(pjsip_endpoint* endpt, bool rewrite_datagram) {
    g_rewrite_datagram = rewrite_datagram;
    if (g_module.id != -1) return;
    const pj_status_t st = pjsip_endpt_register_module(endpt, &g_module);
    if (st != PJ_SUCCESS) log::warn("source address module not registered (pj_status " + std::to_string(st) + ")");
}

void uninstall(pjsip_endpoint* endpt) {
    if (g_module.id == -1) return;
    pjsip_endpt_unregister_module(endpt, &g_module);
}

void set_route_lookup_for_testing(std::function<std::optional<pj_sockaddr>(const pj_sockaddr&)> fn) {
    std::lock_guard<std::mutex> lock(g_mutex);
    g_lookup = std::move(fn);
}

} // namespace dringg::source
