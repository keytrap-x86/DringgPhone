// Local address per destination (CORE-041; field report: iPhone with a VPN).
//
// PJSIP binds the UDP socket and the TCP/TLS listeners to the wildcard address
// but PUBLISHES one host address chosen once at transport creation
// (pj_gethostip: hostname, "default route" towards 1.1.1.1 and the interface
// list, weighted). With a VPN (utun) interface that address can be the VPN's
// (a 100.64/10 CGNAT address) even for a registrar that is not routed through
// the VPN, and it then appears in Via sent-by and Contact of every UDP request
// (for a registrar given as a host name PJSIP cannot do better: its
// per-destination lookup only works for IP literals), and in the Contact of
// TCP/TLS requests (the listener's published address).
//
// This module sits just before PJSIP's message printer on every outgoing
// request and response and replaces a Via sent-by / Contact host that equals a
// transport's PUBLISHED address with the address the kernel actually uses
// towards the message's destination: for datagrams the source address of a
// UDP socket connect()ed to the destination (no packet is sent; routing
// decision only, getsockname), for a connection the connected socket's local
// address. Addresses that differ from the published one (the registrar's
// received/rport after PJSUA's Contact/Via rewrite, a configured public
// address) are never touched.
//
// It also logs, at INFO, each REGISTER sent (destination, transport, local
// source address) and each REGISTER response received (status, from where),
// so the app's Diagnostics screen shows the path without DEBUG logging.
#pragma once

#include <functional>
#include <optional>
#include <string>

#include <pjsip.h>

namespace dringg::source {

// Registers / unregisters the module (engine thread, after libInit / before
// libDestroy). `rewrite_datagram` false (STUN configured): the UDP published
// address is the STUN-mapped one and is left alone.
void install(pjsip_endpoint* endpt, bool rewrite_datagram);
void uninstall(pjsip_endpoint* endpt);

// The local address the kernel would use towards `dst` (UDP connect() +
// getsockname()); nullopt if there is no route. No packet is sent.
std::optional<pj_sockaddr> route_source(const pj_sockaddr& dst);

// Pure: the host a Via sent-by / Contact should carry. `host` is the header's
// host, `published` the transport's published host, `actual` the route
// source; `actual` replaces `host` only when `host` is the published address.
std::string choose_host(const std::string& host, const std::string& published, const std::string& actual);

// TEST HOOK: replaces route_source() (nullptr restores the kernel lookup).
void set_route_lookup_for_testing(std::function<std::optional<pj_sockaddr>(const pj_sockaddr&)> fn);

} // namespace dringg::source
