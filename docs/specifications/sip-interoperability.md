# SIP interoperability

Status: specification (DOC-002). **Nothing here is validated.** Every status cell is initialised to `not yet validated` and may change only when the evidence rule in [acceptance-criteria.md](acceptance-criteria.md) §0 is met: a real or containerized server test (ADR 0008), with a recorded log/pcap reference. Mocked SIP is never interoperability evidence.

## 1. RFC support matrix

"Planned support" is intent, not fact. "Depends on PJSIP" names the stack capability the plan relies on; each must be **confirmed against the pinned PJSIP 2.17 build and `config_site.h`** (ADR 0001) before it is relied on. `core` means DringgPhone policy code in the core.

| RFC | Subject | Planned support | Depends on PJSIP feature | Validation method |
|---|---|---|---|---|
| 3261 | SIP core (UA, transactions, dialogs, Digest 401/407) | Full UAC/UAS | pjsip core, pjsip-ua | S01-S09 plus SIPp negative scenarios |
| 3263 | Locating servers (NAPTR, SRV, A/AAAA) | SRV + A/AAAA planned; NAPTR conditional | `pjsip_resolve` SRV; NAPTR support to be confirmed | S05 against DNS zone in test container |
| 3264 | Offer/answer with SDP | Full | pjmedia SDP negotiation | S08, S10, S13 |
| 3311 | UPDATE | Receive and send for session refresh/ICE | pjsip UPDATE method support | S22, S21 |
| 3515 | REFER (transfer) | Send and receive | pjsua call transfer | S14 |
| 3891 | Replaces header | Send in attended transfer, receive | pjsip-ua replaces | S15 |
| 4566 | SDP | Full for audio | pjmedia SDP | S08 |
| 8866 | SDP (obsoletes 4566) | Treated as 4566 superset; no extra work planned | pjmedia SDP | S08 |
| 4733 | DTMF telephone-event | Full (send and receive) | pjmedia telephone-event | S12 |
| 2833 | Telephone-event (obsoleted by 4733) | Accept on receive from legacy peers | pjmedia | S12 |
| 3711 | SRTP | Full | libsrtp via pjmedia-srtp | S18, S19 |
| 4568 | SDES key negotiation | Planned (TLS signalling) | pjmedia-srtp SDES | S18 |
| 5763 / 5764 | DTLS-SRTP | Conditional (OQ-I01, FR-SEC-007) | pjmedia-srtp DTLS (version/build dependent) | S20 |
| 5245 | ICE | Planned (FR-NET-008) | pjnath ICE | S21 |
| 8445 | ICE update (obsoletes 5245) | Planned as behaviour of the 5245 implementation; deltas unreviewed | pjnath; conformance to 8445 not assumed | S21 plus review of deltas |
| 5389 | STUN | Planned | pjnath STUN | S07, S21 |
| 8489 | STUN (obsoletes 5389) | As 5389 | pjnath | S21 |
| 5766 | TURN | Planned | pjnath TURN | S21 with coturn container |
| 5626 | Outbound (flow tokens, CRLF keep-alive) | Keep-alive planned; full reg-id/instance-id outbound conditional | pjsua `use_outbound`, keep-alive | S07, S24, S25 |
| 6026 | Correct INVITE 2xx transaction handling | Required for correctness; follows stack behaviour | pjsip-ua | SIPp retransmission scenarios |
| 7587 | Opus RTP payload | Planned | Opus codec build, pjmedia-codec-opus | S10 |
| 8599 | Push notifications in SIP (`pn-*`) | Contact parameters only (FR-IOS-004); server support external (ADR 0007) | account contact URI params (core-managed) | S-push: test PBX with RFC 8599, once available (OQ-I03) |
| 3581 | rport | Planned | pjsip core | S07 |
| 3327 | Path header | Planned | pjsip regc Path support | S26 |
| 3608 | Service-Route | Planned | pjsua service-route handling | S26 |
| 4028 | Session timers | Planned | pjsip-ua timer | S22 |
| 3262 | PRACK / 100rel | Planned (accept 100rel when required by UAS) | pjsip-ua 100rel | S11 |
| 3265 / 6665 | SUBSCRIBE/NOTIFY events | REFER (3515), plus contact presence (3856/PIDF/RPID). Presence is tested with a local SIP peer; PBX-specific presence interoperability is not yet validated. Dialog-event BLF is not implemented. | pjsip-simple | S14; contact presence tests |
| 3966 | `tel:` URI | Parse and map to SIP URI/user part | core normalisation | unit tests plus S08 |
| 5922 / 6125 | Domain certificate identity in SIP/TLS | Planned (FR-SEC-002) | OpenSSL verification callbacks plus core policy | S03, S04 |
| 7616 | HTTP Digest incl. SHA-256 | MD5 planned; SHA-256 conditional (OQ-F11) | pjsip auth | S01 with server offering SHA-256 |
| 2617 | HTTP Digest | Full | pjsip auth | S01 |
| 4960 / 6544 | SCTP, ICE-TCP | Not planned | n/a | n/a |
| 7118 | SIP over WebSocket | Not planned | n/a | n/a |
| 6140 | Registration for multiple phone numbers (gateways) | Not planned | n/a | n/a |
| 3323 / 3325 | Privacy / asserted identity | Parse P-Asserted-Identity for display only; no privacy services | pjsip headers | S08 (display name) |
| 5589 | Call transfer call-flows | Reference for S14/S15 | n/a | review |
| 5359 | SIP service examples | Reference for scenario design | n/a | review |

Rows marked "Not planned" are out of scope for this specification and must not be claimed.

## 2. Target server matrix

| Server | Test form | Version(s) | Status of the test environment |
|---|---|---|---|
| Asterisk | container (`infrastructure/sip-test-server`, ADR 0008) | open question OQ-I02 | not yet validated |
| FreeSWITCH | container (same) | OQ-I02 | not yet validated |
| FreePBX | Asterisk-based distribution; container or VM image | OQ-I02 | not yet validated |
| 3CX | real installation (Linux edition, licence required) | OQ-I04 | not yet validated |
| Generic provider | one or more real hosted SIP trunks/accounts | OQ-I05 | not yet validated |

Scenario status (each cell is one test result; evidence link added only when a test is run):

| ID | Scenario | Asterisk | FreeSWITCH | FreePBX | 3CX | Generic provider |
|---|---|---|---|---|---|---|
| S01 | Register UDP, Digest auth, re-register at expiry | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S02 | Register TCP | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S03 | Register TLS with server certificate verification (trusted CA) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S04 | TLS with wrong certificate name / untrusted CA is refused | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S05 | Register via SRV (and NAPTR if supported) with failover | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S06 | Register over IPv6 / dual-stack | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S07 | Registration behind NAT (rport, keep-alive, binding survives 10 min idle) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S08 | Outgoing call, G.711 µ-law/A-law, two-way audio, BYE both directions | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S09 | Incoming call, answer, reject (486/603), caller cancel (CANCEL) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S10 | G.722 and Opus negotiation and audio | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S11 | Early media (183 with SDP) and ringback (180 without SDP) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S12 | DTMF RFC 4733 to IVR; SIP INFO fallback if enabled | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S13 | Local hold/resume; remote hold detection (sendonly and c=0.0.0.0) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S14 | Blind transfer (REFER, NOTIFY progress) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S15 | Attended transfer (REFER with Replaces) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S16 | Call waiting: second incoming call while active | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S17 | Local 3-party conference | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S18 | SDES SRTP: optional and mandatory, over TLS | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S19 | SRTP mandatory against server offering RTP only is refused | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S20 | DTLS-SRTP (only if FR-SEC-007 is adopted) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S21 | ICE/STUN/TURN call with both parties behind NAT | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S22 | Session timers (RFC 4028) refresh, with UAC and UAS refresher | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S23 | re-INVITE glare resolution (491) | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S24 | Network change mid-call (interface switch) and re-registration | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S25 | Registration recovery after server restart and after 503 with Retry-After | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S26 | Outbound proxy and Path/Service-Route registration | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S27 | Multiple accounts registered concurrently on different servers | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |
| S28 | Failed auth (wrong password) reported without retry storm | not yet validated | not yet validated | not yet validated | not yet validated | not yet validated |

S-push (RFC 8599 push registration against a push-capable PBX) is tracked separately in OQ-I03 and carries the status `not yet validated`.

## 3. Known interoperability pitfalls checklist

Each item must be turned into a named test or an explicit "not applicable" note by M10. Unchecked means not addressed.

| # | Area | Pitfall | Intended handling | Tests | Checked |
|---|---|---|---|---|---|
| P01 | NAT | Servers ignore `rport`, replying to the Via IP:port | Honour rport; fall back to symmetric RTP and Contact rewrite | S07 | [ ] |
| P02 | NAT | SDP `c=` carries private address; one-way audio | STUN/ICE; symmetric RTP latching; configurable media address | S07, S21 | [ ] |
| P03 | NAT | UDP binding expires faster than 30 s on some carrier-grade NATs | Configurable keep-alive interval; detect via registration loss | S07 | [ ] |
| P04 | Early media | 183 without SDP, or 183 then 180 without a body | Do not start media without SDP; local ringback only on 180 without early media | S11 | [ ] |
| P05 | Early media | Early media from forked responses with different To tags | Treat per dialog; play only one stream | S11 | [ ] |
| P06 | 100rel | UAS requires 100rel; UAC must send PRACK and answer reliable provisional | Support 100rel | S11 | [ ] |
| P07 | re-INVITE glare | Simultaneous re-INVITEs: 491 with Retry-After (owner 2.1-4 s / non-owner 0-2 s) | Follow RFC 3261 §14.1 | S23 | [ ] |
| P08 | re-INVITE | Server sends re-INVITE without SDP (delayed offer) | Answer with an offer in the 200 OK | S22 | [ ] |
| P09 | Hold | Peers signal hold by `a=sendonly`, `a=inactive` or `c=0.0.0.0` (RFC 2543 style) | Detect all three; send `a=sendonly` for local hold, with an option for c=0.0.0.0 (OQ-I06) | S13 | [ ] |
| P10 | Hold | Peer answers our `sendonly` with `inactive` or `recvonly` | Treat as hold-acknowledged; report media state per direction | S13 | [ ] |
| P11 | DTMF | Server accepts only SIP INFO or only in-band | Negotiate telephone-event; INFO fallback optional; in-band not supported (OQ-I07) | S12 | [ ] |
| P12 | DTMF | telephone-event payload type is not 101 or differs per direction | Use negotiated PT; accept the answer's PT | S12 | [ ] |
| P13 | DTMF | Event end packets lost or duplicated | Retransmit end packets (RFC 4733 §2.5.1.4) | S12 | [ ] |
| P14 | SRTP | Server offers `RTP/AVP` and `RTP/SAVP` as separate m-lines or with `a=crypto` on RTP/AVP | Handle optional negotiation; show actual protection state | S18, S19 | [ ] |
| P15 | SRTP | SDES offered over UDP or TCP (unprotected signalling) | Refuse SDES keys unless signalling is TLS (policy, OQ-I08) | S18 | [ ] |
| P16 | SRTP | Crypto-suite mismatch (AES_CM_128_HMAC_SHA1_80 vs _32, AEAD suites) | Offer a documented suite list; report the failure reason | S18 | [ ] |
| P17 | TLS | Server certificate CN/SAN is the PBX hostname, not the SIP domain | Match per FR-SEC-002 and document the rule | S03, S04 | [ ] |
| P18 | TLS | SNI missing breaks virtual hosting; IP-literal servers have no SNI | Send SNI for DNS names only | S03 | [ ] |
| P19 | TLS | Private CA / self-signed servers | User imports CA into `tls_ca_file` or platform store; no silent bypass | S04 | [ ] |
| P20 | TLS | Mutual TLS required by some providers | Not planned; record as limitation (OQ-I09) | n/a | [ ] |
| P21 | TCP | Connection-oriented keep-alive: CRLF ping answered with CRLF pong; middleboxes idle-drop at 60-300 s | Configurable interval, default 30 s; reconnect on missing pong | S07, S25 | [ ] |
| P22 | TCP | Contact `;transport=tcp` mismatch; server opens a new connection to the Contact | Use connection reuse (alias) or outbound flow | S02, S26 | [ ] |
| P23 | Transport | UDP datagrams over MTU, INVITE with large SDP fragmented | Switch to TCP when > 1300 bytes (RFC 3261 §18.1.1) | S08 | [ ] |
| P24 | DNS | SRV records with weights/priorities; A-record fallback; stale DNS after network change | Honour RFC 2782 selection; re-resolve on network change | S05, S24 | [ ] |
| P25 | Registration | Server returns shorter Expires than requested or per-contact expires | Use the granted value | S01 | [ ] |
| P26 | Registration | 401 repeated indefinitely on wrong credentials | Stop after one retry with credentials; report failure | S28 | [ ] |
| P27 | Registration | Multiple registrations from the same user (stale bindings) | Use stable `+sip.instance` where outbound supported; unregister on shutdown | S25 | [ ] |
| P28 | Session timers | UAS demands Session-Expires with Min-SE; 422 response | Retry with the server's Min-SE | S22 | [ ] |
| P29 | Codec | Server offers only PCMU/PCMA with ptime other than 20 ms | Accept and adapt | S08 | [ ] |
| P30 | Codec | Opus offered as `opus/48000/2` with `sprop-stereo=0`, `useinbandfec` variants | Accept per RFC 7587 fmtp rules | S10 | [ ] |
| P31 | Transfer | REFER target in Refer-To needs URI escaping of the Replaces header | Escape per RFC 3515/3891 | S15 | [ ] |
| P32 | Transfer | Server does not send NOTIFY sipfrag | Treat as success only on BYE from transferee after timeout | S14 | [ ] |
| P33 | Forking | Multiple 180/200 from parallel forks | Accept first 2xx, BYE/CANCEL the others | S09 | [ ] |
| P34 | Identity | `From` display name and P-Asserted-Identity differ | Show PAI if present and mark the source | S08 | [ ] |
| P35 | IPv6 | SDP `c=IN IP6`, brackets in URIs, A/AAAA order | Support dual-stack; prefer per RFC 6724 | S06 | [ ] |

## Open questions

| ID | Question |
|---|---|
| OQ-I01 | Is DTLS-SRTP validated and supported, or documented unsupported for the first release? |
| OQ-I02 | Which exact Asterisk, FreeSWITCH and FreePBX versions and container images form the test matrix? |
| OQ-I03 | What push-capable PBX or gateway will be used to validate RFC 8599 behaviour (ADR 0007: infrastructure open)? |
| OQ-I04 | How is a 3CX instance and licence obtained for testing, and who bears the cost? |
| OQ-I05 | Which real SIP providers (accounts, cost, data protection) are used for "generic provider" tests? |
| OQ-I06 | Which hold signalling is the default for local hold: `a=sendonly` only, or `c=0.0.0.0` for legacy peers? |
| OQ-I07 | Is in-band DTMF supported as a last resort (not in the owner scope)? |
| OQ-I08 | Is SDES SRTP permitted over non-TLS signalling in any mode? |
| OQ-I09 | Is mutual-TLS client certificate authentication in scope? |
| OQ-I10 | NAPTR support in the pinned PJSIP build must be confirmed; if absent, is SRV + A/AAAA acceptable for RFC 3263 compliance claims? |


## Evidence log

Matrix cells above are updated only by interoperability tasks (IOP-*). This log records what has actually
been run so far; it is evidence for the listed scope only and is not a support claim.

| Date | Server | Client build | Transport / media | Scenarios run | Suite | Result |
|---|---|---|---|---|---|---|
| 2026-11-13 | Asterisk 20.6 (Ubuntu 24.04 package, container, loopback via Docker Desktop) | core at `bbfcc31`, macOS 27 arm64, null audio device | UDP, TCP, TLS (test CA); RTP and SRTP-SDES; Opus | Register / unregister / wrong password; outgoing, incoming, busy, cancel, server hangup, unknown extension; hold/resume; DTMF RFC 4733 both ways; two calls with automatic hold; call waiting; TLS verification negatives (wrong CA, no CA, host mismatch) | `tests/integration` (31) and core live tests | pass |
| 2026-11-14 | SIPp 3.8.0 (loopback `[::1]`, no Asterisk; CORE-041) | core CORE-041 branch, macOS 27 arm64, null audio device | UDP6, TCP6 signalling; RTP over IPv6 (SIPp `-rtp_echo` on ::1); PCMU | REGISTER to `[::1]` literal (UDP, TCP); AAAA-only host name (fake system resolver); A+AAAA with IPv6-only listener (TCP fallback 5 ms, UDP after one timer F); outgoing call with RTP both ways + hold/resume; incoming call; TCP/TLS never over UDP towards IPv6; network change IPv4 -> IPv6-only (re-bind + NAT64 flag); Via/Contact route source. Not run: TLS6 against a server, NAT64/DNS64 network | core tests `test_address_selection.cpp` | pass |

Not yet run against any server: real sound devices, NAT (STUN/ICE/TURN), IPv6, transfer, conference,
FreeSWITCH, FreePBX, 3CX, any hosted provider, any network path other than loopback.
