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
| UDP | always | `udp_port` (0 = ephemeral) | IPv4; IPv6 UDP is a second transport |
| TCP | always | `tcp_port` | IPv4; IPv6 second transport |
| TLS | `enable_tls = 1` | `tls_port` | OpenSSL 3 (ADR 0006). Trust anchors (CORE-013, implemented): one in-memory PEM bundle as `TlsConfig::CaBuf`; `tls_trust_mode` SYSTEM (default) = OS trust store (macOS Keychain export, Linux bundle discovery) + `tls_ca_file`; FILE_ONLY = `tls_ca_file` only. Windows/Android/iOS: SYSTEM not implemented (`DG_ERR_INVALID_STATE`). Details and what is not honoured: ADR 0006 |

IPv4+IPv6: design intent is one transport per family per type, with the address family chosen per
destination from DNS results. Whether IPv6 is enabled by default is an open question (S-1). Per-account
transport choice comes from `dg_account_config.transport`.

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

Planned additions (not in header): ICE/TURN per-account config, push-token/`pn-*` Contact params (ADR 0007).

## 4. Registration state machine

| `dg_reg_state` | Entered when | Leaves to |
|---|---|---|
| `NONE` | account added without `register_on_add`; `set_registered(0)` completed | `IN_PROGRESS` |
| `IN_PROGRESS` | REGISTER sent (initial, refresh after network change, retry) | `REGISTERED`, `FAILED` |
| `REGISTERED` | 2xx to REGISTER | `IN_PROGRESS` (refresh), `FAILED` (refresh failure), `NONE` |
| `FAILED` | final non-2xx, transport error, timeout; event carries `sip_status` + `reason` | `IN_PROGRESS` per retry policy |

Retry/back-off policy (proposed; exact numbers are an open question S-2):

| Failure class | Behaviour |
|---|---|
| 401/403 after credential retry | Do not hot-loop; report `FAILED`; wait for app action (`set_registered`) or long back-off |
| 408, 5xx, transport error | Exponential back-off with jitter, capped, reset on success; honour `Retry-After` |
| 503 with `Retry-After` | Use the header value as floor |
| Network change | Cancel back-off and re-register immediately (section 8) |

Keep-alive: for UDP/TCP/TLS PJSIP sends periodic keep-alive (CRLF) to hold NAT bindings (`UaConfig.keepAliveIntervalSec`);
interval default is an open question (S-3). Registration refresh occurs before expiry using PJSIP's refresh.

## 5. Address resolution

| Mechanism | Design |
|---|---|
| Resolver (CORE-014, implemented) | With at least one name server, PJSUA creates PJSIP's asynchronous resolver (`UaConfig.nameserver`; the ports are then applied with `pj_dns_resolver_set_ns`, as PJSUA only knows port 53). Queries run on the ioqueue the engine thread polls, so `dg_*` calls never wait for DNS. Without a name server PJSIP falls back to a BLOCKING `getaddrinfo()` on the engine thread (WARN logged at start). |
| SRV / NAPTR | Host without port: SRV (`_sip._udp`, `_sip._tcp`, `_sips._tcp` by transport), falling back to A/AAAA; PJSIP 2.17 does NOT do NAPTR (RFC 3263 partially). |
| Resolver source (S-4, decided) | `dg_engine_config.dns_servers` (1..4 IP literals with optional port). NULL: the core reads `/etc/resolv.conf` on macOS and Linux (`nameserver` lines; scoped link-local IPv6 skipped) at start and again on `dg_engine_handle_network_change`; a resolver is created then if none existed. macOS caveat: `/etc/resolv.conf` mirrors only the primary resolver; per-domain (split-DNS / VPN) resolvers are not seen. Windows, Android and iOS: no discovery — Android (`LinkProperties.getDnsServers()`) and iOS (`res_9_getservers`/`nw_resolver_config`) apps must pass the active network's servers; Windows apps should (`GetAdaptersAddresses`). An explicit list is never refreshed (re-create the engine to change it; changing it at runtime needs an ABI addition, follow-up). |
| Hosts file | PJSIP's resolver does not read `/etc/hosts`; the core injects its entries (macOS/Linux; elsewhere only `localhost`) and RFC 6761 `localhost` -> 127.0.0.1 into the resolver cache, re-injected every 60 s (PJSIP caps cache lifetime at 5 min) and on network change. A name with IPv4 entries gets an empty AAAA answer (transports are IPv4 only, S-1), so it is never asked of the DNS server. Removed hosts entries expire within 5 minutes. |
| Explicit port | If `domain` or proxy has `:port`, skip SRV (A/AAAA only). |
| IP literals | Only `inet_pton` forms are IP literals for PJSIP's resolver. Legacy `inet_aton` shorthands that account validation accepts (e.g. `127.1`) are sent to DNS as names (typically NXDOMAIN) while the async resolver is active; they only worked through the blocking `getaddrinfo` fallback. |
| Failover | PJSIP tries the next resolved address / SRV target on transport failure; failure after all targets yields `FAILED`. With a dual-stack answer the last error reported may be the IPv6 one ("unsuitable transport", no IPv6 transport). |
| Unresolvable / blackholed | PJSIP retransmits each query (2 s, 5 times by default); the registration fails with an event after ~14 s (measured in `test_dns.cpp`). |
| Unspecified addresses | A name resolving to 0.0.0.0 used to abort the process on TLS (PJSUA2 `TlsInfo::fromPj` printed an unset socket address). The engine wraps PJSIP's transport-state callback and hands PJSUA2 a sanitised copy; the registration fails instead. |

## 6. NAT traversal

| Feature | Design |
|---|---|
| rport (RFC 3581) | Enabled; Via and Contact rewrite from received/rport (`natConfig`/`allowViaRewrite`, `allowContactRewrite`) |
| STUN | `stun_server` used for SIP and media address discovery |
| ICE | Per-account `natConfig.iceEnabled`; default on/off undecided (S-5) |
| TURN | Per-account config planned; credentials follow secret rules of ADR 0004 (S-6) |
| Keep-alive | See section 4 |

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

Media state (`dg_media_state`) is derived from the SDP direction and `onCallMediaState`: `ACTIVE`,
`LOCAL_HOLD` (we sent sendonly/inactive), `REMOTE_HOLD` (peer did), `ERROR` (media transport failure).

## 8. Network change (`dg_engine_handle_network_change`)

Design: the app detects the change (`platform-integrations.md`); the core calls `Endpoint::handleIpChange`
with `IpChangeParam` (restart listener, shutdown transports on change, re-register, re-INVITE active calls
to update media addresses). Interaction of ICE restart with active calls is open (S-7). Behaviour with
TLS transports (reconnect, session reuse) needs validation.

## 9. In-call features

| Feature | Design | Status in header |
|---|---|---|
| Hold / resume | `CallOpParam` hold: re-INVITE `a=sendonly` (or `inactive` when remote also on hold); resume re-INVITE `sendrecv` | `dg_call_set_hold` |
| Mute | Disconnect local mic from the call's conference port (no SIP signalling) | `dg_call_set_mute` |
| DTMF | RFC 4733 telephone-events default; digits `[0-9*#A-D]+` | `dg_call_send_dtmf` |
| DTMF fallback | SIP INFO: not decided (S-8) | not in header |
| Blind transfer | `REFER` with `Refer-To` target | planned |
| Attended transfer | `REFER` with `Refer-To` carrying `Replaces` (`xferReplaces`) | planned |
| Call waiting | Up to `DG_MAX_CALLS` (4) concurrent calls per engine; a further incoming call raises `INCOMING` (180 sent) while another is `ACTIVE`; single audio focus with automatic hold (section 9.1); beyond the limit `DG_ERR_LIMIT` / 486 | `DG_MAX_CALLS`, calls-section comment |
| Conference | PJSIP conference bridge: each call media port connected to every other and to the sound device | planned |

REFER progress (`NOTIFY` sipfrag) handling and transfer-target dg events are not in the header (S-10).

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

## Open questions

| ID | Question |
|---|---|
| S-1 | IPv6 transports enabled by default? |
| S-2 | Exact registration retry/back-off intervals, cap, jitter. |
| S-3 | Default keep-alive interval per transport. |
| S-4 | Decided (CORE-014): app-supplied `dns_servers`, else core discovery on macOS/Linux; see section 5. Open: runtime update of an explicit list. |
| S-5 | ICE default on or off; TURN default. |
| S-6 | TURN credential API shape and storage. |
| S-7 | ICE restart and re-INVITE policy on network change with active calls. |
| S-8 | Whether to implement SIP INFO DTMF fallback, and negotiation rules. |
| S-9 | Max concurrent accounts and calls. |
| S-10 | Events/ABI for transfer progress and conference membership. |
