# SIP engine

Design document for how the core configures and uses PJSUA2 (PJSIP 2.17, ADR 0001). Nothing here claims
implemented or tested behaviour. PJSIP option names are given from PJSUA2 as understood at design time and
must be checked against the pinned 2.17 headers when implemented. Anything not decided is in Open questions.

## 1. Endpoint configuration

| Setting | Value | Reason |
|---|---|---|
| `UaConfig.threadCnt` | 0 | Engine thread polls (ADR 0003) |
| `UaConfig.mainThreadOnly` | false | `threading-model.md` |
| Poll loop | `libHandleEvents(<=10 ms)`; commands wake the loop | ADR 0003 |
| `UaConfig.userAgent` | `dg_engine_config.user_agent`, else `DringgPhone/<version>` | header |
| `UaConfig.stunServer` | from `stun_server` ("host[:port]") | header |
| Log | PJSIP log routed into core Log (redaction) | `components.md` |
| Compile-time | One shared `third_party/config_site.h`; video and unused codecs compiled out | ADR 0001 |

## 2. Transports

| Transport | Created when | Port | Notes |
|---|---|---|---|
| UDP | always | `udp_port` (0 = ephemeral) | UDP and UDP6 (CORE-041) |
| TCP | always | `tcp_port` | TCP and TCP6 |
| TLS | `enable_tls = 1` | `tls_port` | OpenSSL 3 (ADR 0006). Trust anchors (CORE-013, implemented): one in-memory PEM bundle as `TlsConfig::CaBuf`; `tls_trust_mode` SYSTEM (default) = OS trust store (macOS Keychain export, Linux bundle discovery) + `tls_ca_file`; FILE_ONLY = `tls_ca_file` only. Windows/Android/iOS: SYSTEM not implemented (`DG_ERR_INVALID_STATE`). Details and what is not honoured: ADR 0006 |

### 2.1 IPv4 and IPv6 (CORE-041, S-1 resolved: IPv6 on by default)

| Topic | Behaviour |
|---|---|
| Sockets | Every protocol in both families (`Engine::create_transports`); the IPv6 socket binds the same configured port number (`IPV6_V6ONLY` is set by PJLIB on every IPv6 socket, so both coexist; port 0 = each its own ephemeral port). All bound to the wildcard address. TLS6 uses the same `TlsConfig` object as TLS (trust anchors, verification, TLS 1.2/1.3). |
| Missing family | A family whose socket cannot be created (no IPv6 in a container, no IPv4 on an IPv6-only host) is skipped with one WARN line ("IPv6 transports unavailable, continuing IPv4-only: ..."). The start fails only if a protocol has neither family, or a configured non-zero port is in use (`EADDRINUSE`, as before). Test hook `Engine::set_transport_families_for_testing`. |
| Network families | `Engine::network_families()`: a UDP `connect()` per family towards a public address (`pj_getdefaultipinterface`, no packet sent) tells whether the network routes IPv4 / IPv6. Evaluated at account add, at every fresh registration attempt and on network change. Test hook `set_network_families_for_testing`. |
| Account family | Pure rules in `account_manager.cpp` (`addrsel::initial_v6` / `can_fall_back`, unit-tested). First hop = outbound proxy, else domain. IPv6 literal -> IPv6. IPv4 literal -> IPv4, or IPv6 + NAT64 if the network has no IPv4. Host name -> IPv4 (least change from before; IPv4 is what most providers test), IPv6 if the network has no IPv4. |
| Binding (security property) | `AccountBinding`: TCP/TLS accounts are ALWAYS bound to the listener of their current family (never unbound, so never UDP: REVIEW-001 R3; PJSIP refuses a listener of the other family and a conflicting `;transport=`). UDP accounts are unbound in IPv4 mode (PJSIP uses UDP or UDP6 per resolved address; the RFC 3261 switch to TCP for large requests and `;transport=tcp` dial strings keep working) and bound to UDP6 in IPv6 mode. A TCP/TLS account bound to IPv4 cannot call an IPv6 literal (refused, not sent in clear). Tests: "ipv6: TCP and TLS accounts never send over UDP ..." and R3. |
| Family switch | `pjsua_acc_get_config` + `pjsua_acc_modify` (transport id, `nat64_opt`, `ipv6_media_use`) with `disable_reg_on_modify` (the registration client is re-created by the next REGISTER; nothing is sent by the switch), never inside PJSUA's registration callback (deferred to the command loop). |
| Fallback | A registration failure WITHOUT SIP response (408 timer F, transport error such as connection refused / network unreachable, "no usable address") is retried once in the other family within the same attempt, without emitting FAILED. Not for NXDOMAIN, DNS timeouts and TLS certificate refusals. Sequential, not happy eyeballs: worst case one timer F (32 s) for UDP into a black hole, immediate for refused TCP or a missing address family (measured: TCP 5 ms, UDP with timer F shortened to 1.5 s: 1.5 s). |
| Media | IPv6 mode offers IPv6 media (`ipv6_media_use = PREFER_IPV6`); an incoming offer is answered in its own family (PJSUA). |
| NAT64 | IPv6 mode on a network without IPv4 sets PJSUA's `nat64_opt`: PJSIP 2.17 then uses IPv6 media sockets, synthesises the IPv6 address of IPv4 peers (SDP `c=` IPv4) through `pj_getaddrinfo(AF_INET6)` at media attach (`pj_sockaddr_synthesize`; Apple's getaddrinfo performs the NAT64/RFC 7050 synthesis) and takes Contact/Via from UDP6. Signalling to an IPv4-only server: the account is bound to UDP6, so PJSIP resolves with the IPv6 flag; host names get the DNS64 / system-resolver synthesised AAAA, IPv4 literals are synthesised by the system resolver (`SipResolver`, Apple) or by PJSIP's `pj_getaddrinfo(AF_INET6)` (PJSIP resolver path). Our own SDP `c=` line is IPv6 (PJSIP prescribes STUN for an IPv4 `c=` behind NAT64; without STUN an IPv4-only peer must latch onto our source, symmetric RTP). UNVERIFIED end to end (needs a real NAT64 network). |
| Literals | `[2001:db8::1]:5060` in domain, outbound proxy and dial strings; zone ids (`%en0`) are rejected by validation (not addressable through PJSIP's URIs). |
| Source address (VPN fix) | See section 6, "Local source address". |
| Diagnostics | INFO per REGISTER sent ("REGISTER sent to <dst ip:port> over <transport> from <source ip:port>") and per answer ("REGISTER answered <code> <reason> by <ip:port> (<transport>)"); a failure without answer says so in the event reason ("no answer from the server (nothing received over IPv4; 408 Request Timeout)"). |

## 3. Account configuration mapping (`dg_account_config` to `AccountConfig`)

| `dg_account_config` field | PJSUA2 target | Notes |
|---|---|---|
| `display_name`, `username`, `domain` | `idUri` = `"Display" <sip:user@domain>` | Validated first (`security.md`); display name escaped |
| `domain` | `regConfig.registrarUri` = `sip:domain[;transport=x]` | Transport param from `transport` |
| `auth_username`, `password` | `sipConfig.authCreds` (realm `*`, scheme digest) | Password held in core memory, zeroed on removal (ADR 0004) |
| `outbound_proxy` | `sipConfig.proxies` with `;lr` | Proxy used for all requests |
| `transport` | `sipConfig.transportId` / URI parameter | UDP/TCP/TLS |
| `srtp` | `mediaConfig.srtpUse` (0/1/2); `srtpSecureSignaling` | See `media-engine.md` |
| `reg_expiry_sec` (0 = 300) | `regConfig.timeoutSec` | |
| `register_on_add` | `regConfig.registerOnAdd` | `dg_account_set_registered` toggles later |
| `tls_verify_server` | `TransportConfig.tlsConfig.verifyServer` | 0 is an explicit opt-out; see `security.md` |

| `push_provider`, `push_param`, `push_prid` (PUSH-002) | `regConfig.contactUriParams` = `;pn-provider=P[;pn-param=X];pn-prid=T` | RFC 8599, REGISTER Contact URI only (PJSUA `reg_contact_uri_params`); `update_regc_contact()` re-applies them whenever PJSUA rebuilds the Contact (NAT rewrite, re-bind, network change). Calls and other requests keep the plain Contact. Strict charset/length per field (`validate.hpp` `validate_push_fields`): nothing that could start a URI parameter, a URI header or a header line. |

Planned additions (not in header): ICE/TURN per-account config.

## 4. Registration state machine

| `dg_reg_state` | Entered when | Leaves to |
|---|---|---|
| `NONE` | account added without `register_on_add`; `set_registered(0)` completed | `IN_PROGRESS` |
| `IN_PROGRESS` | REGISTER sent: initial (`reason` "registering"), automatic retry ("registering"), network change ("re-registering after network change") | `REGISTERED`, `FAILED` |
| `REGISTERED` | 2xx to REGISTER (a refresh of a healthy registration emits nothing) | `IN_PROGRESS` (network change), `FAILED` (refresh failure, TCP/TLS connection lost), `NONE` |
| `FAILED` | final non-2xx, transport error, timeout (`sip_status` + `reason` as PJSIP reports them); registration connection lost (`sip_status` 0, "connection to the registrar lost") | `IN_PROGRESS` when a retry actually starts |

Events never repeat a state back to back (FAILED is always followed by IN_PROGRESS before the next FAILED).

### 4.1 Retry / back-off policy (CORE-011, implemented; S-2 resolved)

Pure function in `core/src/retry_policy.hpp/.cpp` (unit tests: `test_retry_policy.cpp`); scheduled per account
in `account_manager.cpp` with a PJSIP timer on the engine thread. PJSUA's own automatic re-registration is
disabled (`regConfig.retryIntervalSec = 0`, which turns `schedule_reregistration()` into a no-op after a failed
REGISTER and after a transport disconnect), so the two can never double-fire.

| Failure (final status after PJSIP's own digest and 423 handling) | Behaviour |
|---|---|
| 401, 407 (credentials sent and rejected, or none configured), 403 | `FAILED`, **no automatic retry**. A wrong password or a forbidden account does not fix itself, and repeated attempts trip registrar security (fail2ban, Asterisk `security` events, account lock-out). A new attempt starts only on `dg_account_set_registered(1)` or a network change. Note: PJSIP itself re-sends credentials up to `PJSIP_MAX_STALE_COUNT` (3) times when the server changes the nonce; that is one attempt. |
| Everything else: 404, 408, 423 that PJSIP could not fix (it retries once with `Min-Expires` itself), 480, 5xx, 6xx, transport errors, DNS failures, timeouts (`sip_status` 0 or PJSIP's synthesised code), registration connection lost | Exponential back-off: the n-th consecutive failure waits `min(5 s x 2^n, 300 s)`, +/-20 % jitter -> 5, 10, 20, 40, 80, 160, 300, 300 ... s (at the cap 240..360 s). |
| `Retry-After` in the failure response (FR-REG-007) | Floor for that delay, itself capped at 300 s. |
| Reset to the 5 s step | successful registration; `dg_account_set_registered(1)` (which also replaces a pending retry with an immediate attempt); `dg_engine_handle_network_change` (pending retries cancelled, immediate re-registration, section 8). |
| `dg_account_set_registered(0)`, account removal, engine shutdown | pending retry cancelled; no retry is ever started during shutdown. |

FR-REG-006 numbers (initial 5 s, cap 300 s, jitter) are used as written. Tests: `test_recovery.cpp` ("recovery:"
cases against SIPp registrars, with shortened timings through `retry::set_params_for_testing`).

### 4.2 Keep-alive (implemented; S-3 resolved)

| Transport | Interval | Mechanism |
|---|---|---|
| UDP | 15 s (randomised down to -20 % by PJSUA) | Per account `natConfig.udpKaIntervalSec` (`kUdpKeepAliveSec`): CRLF to the registrar's address after each successful registration; holds the NAT binding (many NATs drop idle UDP mappings after 30 s). |
| TCP, TLS | 30 s | Transport-wide `pjsip_cfg()->tcp/tls.keep_alive_interval` (`kTcpKeepAliveSec`/`kTlsKeepAliveSec` in `engine.cpp`, PJSIP default 90 s): CRLFCRLF on every idle connection, per FR-NET-012 (default 30 s). Set at engine start, restored at shutdown. Not configurable through the ABI (a field would be an ABI addition). |

Connection loss: the engine's transport-state hook (`engine.cpp`, same hook as the TLS 0.0.0.0 guard, now installed
for every engine) reports every TCP/TLS `DISCONNECTED` to the account manager; a `REGISTERED` account whose last
REGISTER answer arrived on that connection reports `FAILED` (0, "connection to the registrar lost") at once and
the retry policy takes over (PJSUA alone would only notice at the next refresh, up to `reg_expiry_sec` later).
Registration refresh before expiry is PJSIP's (5 s before expiry).

## 5. Address resolution

| Mechanism | Design |
|---|---|
| System resolver (CORE-041; Apple default) | macOS and iOS without `dns_servers`: `sysdns::SipResolver` is PJSIP's external resolver (`pjsip_endpt_set_ext_resolver`). SRV through `DNSServiceQueryRecord` (DNS-SD, `kDNSServiceFlagsReturnIntermediates` so NXDOMAIN is reported, 4 s), addresses through `getaddrinfo(AF_UNSPEC, AI_ADDRCONFIG)`, both answered by mDNSResponder (NAT64 synthesis, VPN/split DNS, `/etc/hosts`; exempt from iOS Local Network privacy), on a helper thread per lookup; the engine thread is never blocked and gets the result through the poll loop. Whole lookup bounded to 10 s (`kLookupTimeout`, below timer F 32 s); reasons "DNS lookup timed out", "DNS: host name not found (NXDOMAIN)", "DNS failure (no usable address for this network)", "DNS lookup failed" (registered PJLIB error texts; the transaction reports them with 503). PJSIP receives literal addresses: the request URI, Host and the TLS server name stay the original host name (PJSIP verifies against `tdata->dest_info.name`; test "TLS verifies the certificate against the host name, not the resolved literal"). Selection (`select_addresses`): target with the IPv6 flag (account bound to IPv6) -> IPv6 only; TCP/TLS without it -> IPv4 only; unbound UDP -> both, IPv4 first unless the network has no IPv4; SRV priority, then weight, then family. Re-resolved for every request (mDNSResponder caches), i.e. also on refresh, failure and network change. Seam: `Engine::set_system_resolver_for_testing` (fake backend, every platform). |
| Resolver (CORE-014, implemented; explicit `dns_servers`, Linux) | With at least one name server, PJSUA creates PJSIP's asynchronous resolver (`UaConfig.nameserver`; the ports are then applied with `pj_dns_resolver_set_ns`, as PJSUA only knows port 53). Queries run on the ioqueue the engine thread polls, so `dg_*` calls never wait for DNS. Without a name server PJSIP falls back to a BLOCKING `getaddrinfo()` on the engine thread (WARN logged at start). |
| SRV / NAPTR | Host without port: SRV (`_sip._udp`, `_sip._tcp`, `_sips._tcp` by transport), falling back to A/AAAA; PJSIP 2.17 does NOT do NAPTR (RFC 3263 partially). |
| Resolver source (S-4, decided) | `dg_engine_config.dns_servers` (1..4 IP literals with optional port). NULL: the core reads `/etc/resolv.conf` on macOS and Linux (`nameserver` lines; scoped link-local IPv6 skipped) at start and again on `dg_engine_handle_network_change`; a resolver is created then if none existed. macOS caveat: `/etc/resolv.conf` mirrors only the primary resolver; per-domain (split-DNS / VPN) resolvers are not seen. Windows, Android and iOS: no discovery — Android (`LinkProperties.getDnsServers()`) and iOS (`res_9_getservers`/`nw_resolver_config`) apps must pass the active network's servers; Windows apps should (`GetAdaptersAddresses`). An explicit list is never refreshed (re-create the engine to change it; changing it at runtime needs an ABI addition, follow-up). |
| Hosts file | PJSIP's resolver does not read `/etc/hosts`; the core injects its entries (macOS/Linux; elsewhere only `localhost`) and RFC 6761 `localhost` -> 127.0.0.1 into the resolver cache, re-injected every 60 s (PJSIP caps cache lifetime at 5 min) and on network change. A name with IPv4 entries gets an empty AAAA answer unless the network has no IPv4 (CORE-041: an account bound to IPv4 asks A and AAAA and would fail over from a refused IPv4 address to `::1` and report "unsuitable transport" instead of the real reason; IPv6-bound accounts ask AAAA only), so it is never asked of the DNS server. Not used with the system resolver (it reads `/etc/hosts` itself). Removed hosts entries expire within 5 minutes. |
| Explicit port | If `domain` or proxy has `:port`, skip SRV (A/AAAA only). |
| IP literals | Only `inet_pton` forms are IP literals for PJSIP's resolver. Legacy `inet_aton` shorthands that account validation accepts (e.g. `127.1`) are sent to DNS as names (typically NXDOMAIN) while the async resolver is active; they only worked through the blocking `getaddrinfo` fallback. |
| Failover | PJSIP tries the next resolved address / SRV target on transport failure; failure after all targets yields `FAILED`. With a dual-stack answer the last error reported may be the IPv6 one ("unsuitable transport", no IPv6 transport). |
| Unresolvable / blackholed | PJSIP retransmits each query (2 s, 5 transmissions = 10 s per query, sent to all selected servers at once, so the number of servers does not lengthen it); SRV timeout then A/AAAA: the registration fails after ~14-20 s (measured ~14 s in `test_dns.cpp`) with 503 and PJSIP's "timed out" text, i.e. before timer F (32 s, armed when the REGISTER is handed to the transaction, before resolution). A sendto() refused by the OS (iOS Local Network privacy: EHOSTUNREACH) fails the query at once. |
| Unspecified addresses | A name resolving to 0.0.0.0 used to abort the process on TLS (PJSUA2 `TlsInfo::fromPj` printed an unset socket address). The engine wraps PJSIP's transport-state callback and hands PJSUA2 a sanitised copy; the registration fails instead. |

## 6. NAT traversal

| Feature | Design |
|---|---|
| rport (RFC 3581) | Enabled; Via and Contact rewrite from received/rport (`natConfig`/`allowViaRewrite`, `allowContactRewrite`) |
| STUN | `stun_server` used for SIP and media address discovery |
| ICE | Per-account `natConfig.iceEnabled`; default on/off undecided (S-5) |
| TURN | Per-account config planned; credentials follow secret rules of ADR 0004 (S-6) |
| Keep-alive | See section 4.2 |
| Local source address (CORE-041, VPN field report) | PJSIP binds UDP and the TCP/TLS listeners to the wildcard address but publishes ONE host address per transport, chosen at creation by `pj_gethostip` (hostname resolution +1, interface of the route to 1.1.1.1 +2, interface list +1). With a VPN that routes 1.1.1.1 or answers the device name (Tailscale MagicDNS 100.100.100.100), that is the VPN's 100.64/10 address; it went into Via sent-by of every UDP request, the Contact of UDP requests to host names and of all TCP/TLS requests (the listener's published name; the "tcp 100.x:port" of the start log is that name, the listener itself is bound to 0.0.0.0). `source_addr.cpp`, a module just before PJSIP's printer, replaces a Via sent-by / Contact host equal to the transport's published address with the source address the kernel uses towards the message's destination (UDP `connect()` + `getsockname()`, no packet sent; for a connection its local address). Never touched: addresses PJSUA learned from the registrar (received/rport rewrite), STUN-mapped addresses (no rewrite of UDP with `stun_server`), `expires=0` Contacts (PJSUA removing a binding). Nothing sets `IP_BOUND_IF`. INFO log per REGISTER: "REGISTER sent to <dst> over <transport> from <source>" and "REGISTER answered <code> <reason> by <src> (<transport>)". Tests: `test_source_addr.cpp`. |

## 7. Call state machine

| PJSIP invite state / event | `dg_call_state` | Notes |
|---|---|---|
| `makeCall` accepted, INVITE sent (`PJSIP_INV_STATE_CALLING`) | `DIALING` | outgoing |
| `PJSIP_INV_STATE_INCOMING` | `INCOMING` | emit before local ring |
| `PJSIP_INV_STATE_EARLY` (180/183) | `RINGING` | outgoing only |
| `PJSIP_INV_STATE_CONNECTING` | `CONNECTING` | 200 OK sent/received, awaiting ACK |
| `PJSIP_INV_STATE_CONFIRMED` | `ACTIVE` | |
| `PJSIP_INV_STATE_DISCONNECTED` | `ENDED` | terminal; id dead after event |
| `IDLE` | pre-INVITE only | not driven by a PJSIP state |

Incoming INVITE (PUSH-002): an `X-Dringg-Call-Token` header (push gateway, ADR 0014) is read in the account's
incoming-call callback and reported as `dg_event.push_token` on every `DG_EVENT_CALL_STATE` of that call. Accepted only
as exactly one header whose value is an 8-4-4-4-12 UUID (either case, surrounding blanks allowed, at most 64 bytes before
trimming); missing, duplicated, oversized or malformed => NULL and a WARN log line; the call itself is offered as usual.

Media state (`dg_media_state`) is derived from the SDP direction and `onCallMediaState`: `ACTIVE`,
`LOCAL_HOLD` (we sent sendonly/inactive), `REMOTE_HOLD` (peer did), `ERROR` (media transport failure).

## 8. Network change (`dg_engine_handle_network_change`)

Implemented (CORE-036): `api_engine.cpp` only calls `Engine::request_network_change()`; the sequence lives in
`engine.cpp` (network-change section) and `account_manager.cpp`. Tests: `test_recovery.cpp` ("network change:"
cases, SIPp registrars and UASs), `test_call_live.cpp` (echo call), `tests/integration/test_recovery.py`.

| Step | What happens |
|---|---|
| 0. Debounce | The first call opens a 500 ms window (`kNetworkChangeDebounce`); further calls inside it are merged. One recovery runs at its end. `dg_engine_handle_network_change` returns at once (DG_OK). |
| 1. DNS | With `dns_servers = NULL` the system resolvers are re-read (section 5; nothing to do with the system resolver), before anything re-registers. |
| 1a. Address family (CORE-041) | Every account that wants registration re-evaluates its family against `network_families()` and is re-bound before `handleIpChange` (e.g. Wi-Fi IPv4 -> IPv6-only cellular: IPv6 + NAT64; test "network change: Wi-Fi (IPv4) -> IPv6-only network ..."). A re-bound account has no registration client; step 4 registers it. |
| 2. Back-off | Every account cancels its pending retry and resets its back-off (section 4.1). |
| 3. `handleIpChange` | `IpChangeParam{restartListener = true, restartLisDelay = 10 ms, shutdownTransport = true}`: the UDP listener socket is re-created on the same port and its published address re-resolved (new interface address); every TCP/TLS connection is closed (TCP/TLS listeners restarted). Per account (`AccountIpChangeConfig{shutdownTp = true, hangupCalls = false, reinviteFlags = 0}`, `contactRewriteUse = 1`): PJSUA re-registers every account that has a registration session or whose last failure was temporary (408/500/502/503/504/480); its REGISTER is reported as `IN_PROGRESS` "re-registering after network change". |
| 3a. REGISTER pending (CORE-041) | A change while a REGISTER transaction is pending (initial, refresh, unregister): PJSUA's IP-change REGISTER gets `PJSIP_EBUSY`, logs it at ERROR ("Unable to create/send REGISTER: Object is busy"), then destroys and re-creates the registration client and sends a fresh REGISTER over the restarted transport (pjsua_acc.c, `pjsua_acc_update_contact_on_ip_change`). Measured with a registrar that answers after 1.5 s: REGISTERED 1.6 s after the change (UDP, TCP, during a refresh, two changes in a row), no FAILED. A REGISTER the core itself starts that is refused as busy is retried every 250 ms (at most 40 times) while staying `IN_PROGRESS`, instead of FAILED + back-off. |
| 4. Remaining accounts | 200 ms later (`kIpChangeSettle`, covers PJSUA's delayed listener restart) every account that wants registration but that PJSUA skipped (permanent failure such as 401/403/404, never registered) registers itself. An account the user unregistered and PJSUA re-registered anyway (PJSUA re-registers anything whose last REGISTER answer was 200, including an un-REGISTER) is unregistered again right after the 2xx, without any event (it stays `NONE`; the registrar briefly sees one REGISTER + un-REGISTER -- PJSUA offers no per-account opt-out). |
| 5. Calls | When an account's network-change registration has an outcome (REGISTERED or FAILED; at once for accounts that do not register) every CONFIRMED call of that account gets a re-INVITE with `PJSUA_CALL_REINIT_MEDIA \| UPDATE_CONTACT \| UPDATE_VIA` (new RTP socket and local address, new Contact/Via; the call's settings otherwise unchanged). A held call keeps its hold SDP (PJSUA builds the hold offer). Waiting for the registration means the re-INVITE carries the Contact the registrar's answer rewrote (NAT). PJSUA's own call handling is off (`reinviteFlags = 0`) because it skips calls of unregistered accounts and of failed re-registrations. Calls still being set up are left to their own transactions. Retry (REVIEW-002 S5): PJSUA refuses a re-INVITE while another offer/answer of the call is pending (our automatic hold or `dg_call_set_hold`, the peer's re-INVITE/UPDATE: `PJ_EINVALIDOP`, `PJ_EBUSY`, `PJ_EPENDING`, `PJMEDIA_SDPNEG_EINSTATE`); the core then retries every 500 ms (`kReinviteRetryDelay`), at most 8 attempts in all (`kReinviteMaxAttempts`, about 3.5 s), re-checking that the call is still the same CONFIRMED call. The media guard (step 6) is armed only once the re-INVITE was sent; if it could not be sent (retries exhausted or another error) the guard is armed anyway for a call whose media flows, so a call that could not be moved and receives nothing ends with 408 rather than staying silent, while one whose media still arrives (the change did not affect its path) goes on. The call stays `ACTIVE`; the media is re-negotiated (`DG_EVENT_CALL_MEDIA`), RTP counters of `dg_call_get_stats` restart from 0 with the new stream (briefly `DG_ERR_INVALID_STATE` while it is re-created). |
| 6. Media guard | A re-INVITEd call whose audio was flowing (`PJSUA_CALL_MEDIA_ACTIVE`) and that receives neither an RTP packet nor an RTCP report within 15 s (`kRecoveryMediaTimeout`) of its re-INVITE is hung up. Final rule (REVIEW-002 S4): any received RTP packet (`rtcp.rx.pkt` of the stream statistics) or RTCP SR/RR carrying a report block (`rtcp.tx.update_cnt`, counted by PJMEDIA for every report about our stream) after the re-INVITE proves the peer is alive; one is enough and ends the watch. RTCP counts because a peer with silence suppression / comfort noise sends no RTP while silent but keeps sending RTCP (RFC 3550 6.2; our own side never suppresses, `noVad`). Not counted: RTCP without a report block (an empty RR from a peer that receives none of our RTP), so a one-way-dead path still ends. Ended calls get: `DG_CALL_ENDED` with `sip_status` 408, `reason` "no media after network change". It applies only after a network change, never in normal operation, and a call that is (or becomes) held is not watched (held calls legitimately receive no RTP). A failed or unanswered re-INVITE is caught by it too (PJSUA keeps a call whose re-INVITE times out for ~32 s after `handleIpChange`, see below); a 481 answer ends the call at once (PJSIP). |
| Shutdown | `handleIpChange` sets the process-global `pjsip_cfg()->endpt.keep_inv_after_tsx_timeout` and resets it from a timer 32 s later; the engine saves the PJSIP globals it touches at start (that flag, TCP/TLS keep-alive) and restores them after `libDestroy`, so an engine destroyed within those 32 s no longer leaks the flag into the next engine (REVIEW-001). A pending recovery is dropped. |

S-7 (resolved): no ICE restart -- ICE is not enabled (S-5); the media address is updated with a re-INVITE
(`REINIT_MEDIA`), not UPDATE. TLS: connections are closed and re-established (new handshake, no session reuse
relied on); covered for TCP by "network change: registered TCP account ..." in `test_recovery.cpp`.

What each platform app must call (FR-NET-010; the core debounces, but apps should not call on every
notification of the same change):

| Platform | Detect with | Call `dg_engine_handle_network_change` when | Also |
|---|---|---|---|
| iOS / macOS | `NWPathMonitor` (`pathUpdateHandler`) | path status becomes `.satisfied` after `.unsatisfied`, the primary interface type changes (Wi-Fi <-> cellular / wired), or the path's interfaces/gateways change; macOS also on wake from sleep (`NSWorkspace.didWakeNotification`) | iOS: pass the new network's DNS servers in `dns_servers` only by re-creating the engine (explicit lists are not refreshed) |
| Android | `ConnectivityManager.registerDefaultNetworkCallback` | `onAvailable` of a new default network, `onLinkPropertiesChanged` with changed addresses or DNS servers, `onLost` followed by a new default network | same DNS caveat as iOS (`LinkProperties.getDnsServers()`) |
| Linux | NetworkManager D-Bus (`StateChanged`, `PrimaryConnection`) or netlink (`RTM_NEWADDR`/`RTM_DELADDR`, `RTM_NEWROUTE` for the default route); Qt `QNetworkInformation` | the default route or a global address of the default interface changes, connectivity returns | `/etc/resolv.conf` is re-read by the core |
| Windows | Network List Manager (`INetworkListManagerEvents::ConnectivityChanged`) or `NotifyIpInterfaceChange` / `NetworkInformation.NetworkStatusChanged` | connectivity changes or the address/default route of the internet interface changes; resume from modern standby | pass `dns_servers` (no discovery on Windows) |

## 9. In-call features

| Feature | Design | Status in header |
|---|---|---|
| Hold / resume | `CallOpParam` hold: re-INVITE `a=sendonly` (or `inactive` when remote also on hold); resume re-INVITE `sendrecv` | `dg_call_set_hold` |
| Mute | Disconnect local mic from the call's conference port (no SIP signalling) | `dg_call_set_mute` |
| DTMF | RFC 4733 telephone-events default; digits `[0-9*#A-D]+` | `dg_call_send_dtmf` |
| DTMF fallback | SIP INFO: not decided (S-8) | not in header |
| Blind transfer (transferor) | In-dialog `REFER` with `Refer-To: <uri>`, progress from `NOTIFY` sipfrag (section 9.2) | `dg_call_transfer`, `DG_EVENT_CALL_TRANSFER` |
| Attended transfer | `REFER` with `Refer-To` carrying `Replaces` (`xferReplaces`) | planned (not implemented) |
| Transferee / transfer target roles | Accepting an incoming `REFER` / `INVITE` with `Replaces` | not implemented: both declined with 603 (REVIEW-001 R1/R2) |
| Call waiting | Up to `DG_MAX_CALLS` (4) concurrent calls per engine; a further incoming call raises `INCOMING` (180 sent) while another is `ACTIVE`; single audio focus with automatic hold (section 9.1); beyond the limit `DG_ERR_LIMIT` / 486 | `DG_MAX_CALLS`, calls-section comment |
| Conference | PJSIP conference bridge: each call media port connected to every other and to the sound device | planned |

Transfer progress is in the header since CORE-030 (section 9.2); conference membership events remain S-10.

### 9.1 Multiple calls and audio focus (CORE-032)

The policy lives in the core so every platform behaves the same; apps observe it only through the
normal call and media events (no extra event type or ABI field).

| Rule | Behaviour |
|---|---|
| Limit | `DG_MAX_CALLS` live calls, any direction and account. `dg_call_make` beyond it: `DG_ERR_LIMIT`; incoming beyond it: 486 Busy Here, no event. |
| Single focus | At most one call (the focused call) is connected to the sound device (conference bridge slot 0): call -> speaker and, unless muted, mic -> call. Every other call is disconnected from the device, whatever its media state. |
| Focus moves (user action only) | `dg_call_answer`; `dg_call_set_hold(call, 0)`; an outgoing call when its media first flows (early media included) and again when it is answered. Dialling alone and a ringing incoming call never move it. |
| Automatic hold | When the focus moves, the other calls leave the device first; every other `ACTIVE` call whose media flows (`ACTIVE`/`REMOTE_HOLD`) gets a hold re-INVITE (sendonly) and reports `LOCAL_HOLD` as for a manual hold. An answered incoming call still waiting for its ACK (`CONNECTING`) is held once it becomes `ACTIVE`. Ringing/early calls cannot be held; they only lose the device. |
| Rejected automatic hold | 488/491/timeout or a request that cannot be sent: the call stays `ACTIVE` with its negotiated media state (truthfully `ACTIVE`, not `LOCAL_HOLD`) and without the device (its party hears silence, no audio mixes). `dg_call_set_hold(call, 1)` sends a new hold; `dg_call_set_hold(call, 0)` makes it the focused call without a re-INVITE for it. |
| Ending the focused call | The focus is cleared; no held call is resumed automatically (the user decides). |
| Mute / DTMF | Mute is per call and kept across focus changes. DTMF is sent to the call given by id regardless of focus (`DG_ERR_INVALID_STATE` unless its media is `ACTIVE`). |

Early media decision: an outgoing call takes the focus at media start, not only at the 200 OK. The
user who just dialled must hear the ringback/announcements a 183 with SDP carries (busy and "number
unavailable" announcements often never reach a 200), and playing them needs the device, which under the
single-focus rule means the active call must give it up -- holding it then keeps its state truthful
instead of leaving it silently `ACTIVE`. If the user resumes the first call while the new one still
rings, the new one loses the device and takes it back when it is answered (an answered outgoing call is a
focus trigger). If the new call fails, the first one stays held (no auto-resume).

Implementation: `CallManager::focus_on()` / `on_confirmed()` (core/src/call_manager.cpp) are the only
places that move the focus; `SipCall::sync_device()` applies "focused and media flows" to the bridge on
every media update, focus change and mute change. A local conference (CORE-033) can take the focus as a
group by replacing the single focused id with its member set.

### 9.2 Blind transfer, transferor role (CORE-030)

`dg_call_transfer(engine, call, destination)` asks the peer of an `ACTIVE` call (focused or held) to call
`destination`. Only this role exists: an incoming `REFER` and an incoming `INVITE` with `Replaces` are still
declined with 603 and nothing is dialled; attended transfer (`Replaces` in `Refer-To`) is not implemented.

| Aspect | Behaviour |
|---|---|
| Destination | Same rules as `dg_call_make` (shared `validate_call_destination` + `complete_destination`): `sip:`/`sips:` URI without URI headers or `?`, or a bare user completed with the account's domain and transport. Sent as `Refer-To: <uri>` (angle brackets keep URI parameters out of the header's parameters) plus `Referred-By` with our dialog identity. |
| Preconditions | `DG_ERR_INVALID_STATE` unless the call is `ACTIVE` and no transfer of it is in progress or has succeeded; a new attempt is allowed after `FAILED`. Argument errors (`DG_ERR_INVALID_ARG`) are checked first; nothing is sent on any error. |
| Hold before REFER | No. The call is transferred as it is (focused or held; both tested). RFC 3515 allows REFER on an active dialog and Asterisk/FreeSWITCH accept it; RFC 5589 shows a hold before the REFER as optional. An automatic hold would add a re-INVITE that can fail (488/491, see section 9.1) or cross the REFER, and on `FAILED` the core would have to guess whether to resume. Apps that want the transferee to hear music-on-hold call `dg_call_set_hold(call, 1)` first. |
| Events | `DG_EVENT_CALL_TRANSFER` with `transfer_state` (appended `dg_event` field) and `sip_status`: `REQUESTED` (0) when the REFER is out, `ACCEPTED` (REFER 2xx, usually 202), `PROGRESS` when a `NOTIFY` 1xx sipfrag CHANGES the status (repeats of the same code are logged at DEBUG only; at most `kMaxProgressEvents` = 8 per transfer, FIX-004/S3), then at most one of `SUCCEEDED` (sipfrag 2xx) / `FAILED` (REFER >= 300, sipfrag >= 300, subscription ended without a final status, timeout, or our call ended before the REFER was accepted: then `FAILED` precedes `ENDED`). States only move forward; nothing about the transfer follows `ENDED`. |
| REFER challenged (401/407) | Not an outcome (FIX-004/S1): PJSIP's subscription layer (`evsub.c` `on_tsx_state_uac`) re-sends the REFER with credentials from the dialog's auth session (the account's credentials); the transfer stays `REQUESTED` and a second `dg_call_transfer` is refused meanwhile. Only when PJSIP cannot answer the challenge -- no matching credentials (`PJSIP_ENOCREDENTIAL`), the authenticated REFER challenged again with the same nonce (credentials rejected, `PJSIP_EFAILEDCREDENTIAL`), too many stale nonces, or sending fails -- does it terminate the subscription, and exactly one `FAILED` is reported with the challenge status (401/407). |
| Call ends during the transfer | REFER not accepted yet (`REQUESTED`): `FAILED` (0) right before `ENDED`. Accepted (`ACCEPTED`/`PROGRESS`): nothing more is reported for the transfer, the call simply ends -- the outcome is unknown, since the transferee proceeds on its own once it accepted (RFC 3515), and a peer that hangs up right after the 202 is usually completing the transfer; reporting `FAILED` there would be untrue (FIX-004, REVIEW-002 note). Same for account removal, engine destroy and our own hangup. |
| After `SUCCEEDED` | Our leg ends: some servers send BYE after the final NOTIFY; if none arrived within `kTransferHangupGrace` (2 s) the core sends BYE (Asterisk never BYEs the transferor, see below). `ENDED` is reported exactly once either way. |
| After `FAILED` | The call stays as it was (`ACTIVE`, held or not, focus unchanged). |
| Timeout | `kTransferTimeout` (90 s from the REFER) without a final status: `FAILED` (sip_status 0), the subscription is dropped locally (no unsubscribe request is sent). |
| NOTIFY parsing | Only `message/sipfrag` bodies up to 4096 bytes; the status line must be `SIP/2.0 <3 digits 100..699>[ <reason>]` with no control bytes; the reason is reduced to printable ASCII (128 bytes max). Anything else is answered 200 and ignored (a non-2xx answer would make PJSIP send a bodiless REFER 5 s later). A `NOTIFY` for a subscription we do not have is rejected by PJSIP: 481 once the dialog had a subscription, 500 otherwise. |
| NOTIFY binding (retry) | FIX-004/S2. Each transfer accepts only `NOTIFY`s whose `Event: refer;id=` equals the CSeq of one of ITS REFERs (the original or PJSIP's authenticated re-send). An id-less `NOTIFY` is accepted only while no earlier REFER of the dialog may have created a subscription at the peer (every earlier one was answered >= 300 other than 408): RFC 3515 lets only the first REFER's NOTIFYs omit the id, so after a retry an id-less one is ambiguous and is never attributed to the new REFER. Anything else in a dialog with a live transfer subscription is answered 481 statelessly by a small PJSIP module that runs before the dialog layer (priority `UA_PROXY_LAYER - 1`); accepted ones are passed on with the id removed. Why a module: `pjsip_xfer_create_uac` creates the subscription with `PJSIP_EVSUB_NO_EVENT_ID` and an empty id, and `evsub.c` `on_new_transaction` lets such a subscription ADOPT the id of the first `NOTIFY` it sees (before any callback runs; there is no API to set the id) -- including an earlier, terminated subscription that PJSIP keeps until its transactions end (up to 32 s over UDP). Removing the id of accepted NOTIFYs means no refer subscription of ours ever adopts one, and the id-less NOTIFY matches the only live one (terminated id-less ones are skipped). |

Implementation (`core/src/call_transfer.hpp/.cpp`): the core does NOT use PJSUA's `pjsua_call_xfer` /
PJSUA2 `Call::xfer` + `onCallTransferStatus`. PJSUA stores the call SLOT as the subscription's module
data and reports progress to whatever `pj::Call` occupies that slot when a NOTIFY arrives; it never exposes
the subscription, so it can be neither dropped on timeout nor detached when our call ends, and a NOTIFY of
an old dialog could reach a newer call that reused the slot. `CallTransfers` creates the REFER subscription
itself in the call's dialog (`pjsip_xfer_create_uac`) and keys it by `dg_call_id`; PJSIP runs the evsub
callbacks on the engine thread (the only thread polling the SIP endpoint, `threadCnt = 0`). A callback for a
subscription without a record is ignored (the NOTIFY binding module above decides which subscription a `NOTIFY`
may reach at all); finished subscriptions are terminated (`pjsip_evsub_terminate`
without callbacks) from `CallManager::reap()`, outside every PJSIP callback, and at engine shutdown before
`libDestroy`. No `pj::Call` is created or shared for a transfer.

Peer requests during our transfer: the peer's own `REFER` is still declined with 603 and nothing is
dialled. If it carries `Event: refer`, PJSIP's subscription layer matches it against our refer subscription
and ends that subscription when the 603 goes out, so our transfer reports `FAILED` (the call stays up) --
a peer can fail our transfer anyway (`NOTIFY` 4xx).

Interop with the Asterisk test server (res_pjsip_refer), asserted by the live tests:

| Case | What Asterisk does | Test |
|---|---|---|
| Bridged call (1002 calls 1003 via `Dial()`), 1002 transfers to 600 | 202 Accepted, `NOTIFY` "100 Trying" (active), `NOTIFY` "200 OK" (terminated); Asterisk does NOT send BYE to the transferor, so the core hangs up after the 2 s grace; 1003 never sees a REFER (B2BUA) and ends up in `Echo()` | `tests/integration/test_transfer.py` |
| Call to an application (1001 calls 600 `Echo()`), transfer to 602 | 202 Accepted, `NOTIFY` "100 Trying", `NOTIFY` "400 Bad Request" (the channel is in no bridge, so there is no transferee); the call stays up and usable | `core/tests/test_call_live.cpp` |

## Open questions

| ID | Question |
|---|---|
| S-1 | IPv6 transports enabled by default? |
| S-2 | Resolved (CORE-011/036): 5 s, x2, cap 300 s, +/-20 % jitter, Retry-After floor; 401/407/403 never retried automatically; section 4.1. |
| S-3 | Resolved (CORE-036): UDP 15 s per account, TCP/TLS 30 s transport-wide; section 4.2. |
| S-4 | Decided (CORE-014): app-supplied `dns_servers`, else core discovery on macOS/Linux; see section 5. Open: runtime update of an explicit list. |
| S-5 | ICE default on or off; TURN default. |
| S-6 | TURN credential API shape and storage. |
| S-7 | Resolved (CORE-036): re-INVITE with REINIT_MEDIA/UPDATE_CONTACT/UPDATE_VIA after the account's re-registration, no ICE restart (ICE off), re-INVITE retried while another offer/answer is pending, 15 s media guard on RTP or RTCP (REVIEW-002 S4/S5); section 8. Revisit with ICE (S-5). |
| S-8 | Whether to implement SIP INFO DTMF fallback, and negotiation rules. |
| S-9 | Max concurrent accounts and calls. |
| S-10 | Events/ABI for conference membership (transfer progress: decided, CORE-030, section 9.2). |
