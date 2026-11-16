# Functional requirements

Status: specification (DOC-002). Nothing in this document claims an implemented feature. A requirement is "done" only per [acceptance-criteria.md](acceptance-criteria.md).

Conventions: IDs are `FR-<AREA>-NNN`, stable, never reused. **Owner**: `core` = shared C++20 core (behind `dringg.h`), `binding` = thin language binding, `app` = platform application. **M** = milestone that must deliver it (M2 registration/accounts, M3 basic calls, M4 advanced calls, M5 Windows, M6 macOS, M7 Linux, M8 Android, M9 iOS, M10 interop, M11 security/perf/a11y, M12 packaging). Where a requirement needs an ABI addition not yet in `dringg.h`, it is listed under "Planned additive surface" in `native-interop.md` and must be added only when implemented and tested. Requirement wording uses "shall"; "where supported" items are bounded by validation in [sip-interoperability.md](sip-interoperability.md).

## ACC — Accounts

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-ACC-001 | The system shall support at least 8 concurrently configured accounts (`DG_ERR_LIMIT` beyond the configured maximum). | M2 | core |
| FR-ACC-002 | The system shall allow adding an account with username, domain, optional auth username, optional display name, transport, SRTP mode and optional outbound proxy. | M2 | core |
| FR-ACC-003 | The system shall reject an account whose username or domain fails URI-component validation with `DG_ERR_INVALID_ARG` and a message naming the field. | M2 | core |
| FR-ACC-004 | The system shall persist account settings excluding the password in the core SQLite database and restore them on next launch. | M2 | core |
| FR-ACC-005 | The app shall store account passwords only in the platform secure store and supply them to the core at runtime. | M2 | app |
| FR-ACC-006 | The core shall zero a held password buffer when the account is removed or the engine is destroyed. | M2 | core |
| FR-ACC-007 | The app shall let the user edit, disable, enable and delete an account; deletion shall also delete its stored secret. | M2 | app |
| FR-ACC-008 | The system shall run with zero accounts configured and shall not require sign-in, registration with a vendor, or any DringgPhone-operated service. | M2 | app |
| FR-ACC-009 | The core shall reject adding a second account with an identical AOR and auth username with `DG_ERR_ALREADY_EXISTS`. | M2 | core |
| FR-ACC-010 | The app shall allow choosing a default account for outgoing calls and shall show the account used on every call card. | M3 | app |

## REG — Registration

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-REG-001 | The system shall send REGISTER on request (`register_on_add` or `dg_account_set_registered(1)`) and report `DG_REG_IN_PROGRESS` then `DG_REG_REGISTERED` or `DG_REG_FAILED` as events. | M2 | core |
| FR-REG-002 | The system shall deregister (REGISTER with Expires 0) on `dg_account_set_registered(0)` and on account removal, bounded by a 2 s wait on shutdown. | M2 | core |
| FR-REG-003 | The system shall answer 401/407 challenges using Digest authentication (MD5; SHA-256 where the server offers it). | M2 | core |
| FR-REG-004 | The system shall refresh a registration before expiry with a default expiry of 300 s when `reg_expiry_sec` is 0. | M2 | core |
| FR-REG-005 | The system shall report the last SIP status code and reason text with every `DG_EVENT_REG_STATE`. | M2 | core |
| FR-REG-006 | After `DG_REG_FAILED` the core shall retry with exponential backoff (initial 5 s, cap 300 s, jitter) except on authentication failure (401/403 after credentials supplied) which shall not retry until credentials change or the user requests it. | M2 | core |
| FR-REG-007 | The core shall honour a `Retry-After` header on 503 and 5xx REGISTER responses when scheduling the next attempt. | M2 | core |
| FR-REG-008 | The system shall keep NAT bindings and connection-oriented transports alive per FR-NET-012 and re-register after a transport failure without user action. | M2 | core |
| FR-REG-009 | The core shall record registration outcomes at INFO level without credentials or Authorization header values. | M2 | core |
| FR-REG-010 | The system shall surface registration state per account in the UI within 250 ms of the corresponding event. | M2 | app |

## NET — Networking and NAT

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-NET-001 | The system shall support SIP over UDP, TCP and TLS, selectable per account. | M2 | core |
| FR-NET-002 | The system shall resolve the account domain or outbound proxy using NAPTR, SRV then A/AAAA per RFC 3263 when no explicit port is given. | M2 | core |
| FR-NET-003 | The system shall fail over to the next SRV/A target when the current target is unreachable or returns 503 within the transaction timeout. | M2 | core |
| FR-NET-004 | The system shall operate over IPv4 and IPv6, including dual-stack hosts and IPv6-only networks. | M10 | core |
| FR-NET-005 | The system shall support a per-account outbound proxy given as `host[:port]` and route all out-of-dialog requests through it. | M2 | core |
| FR-NET-006 | The system shall implement `rport` (RFC 3581) and Contact/Via rewriting from received address for NAT traversal. | M2 | core |
| FR-NET-007 | The system shall support STUN server discovery of the public media address when `stun_server` is configured. | M3 | core |
| FR-NET-008 | The system shall support ICE (host, server-reflexive, relayed candidates) per account, with enable/disable and aggressive/regular nomination fixed by core policy. | M10 | core |
| FR-NET-009 | The system shall support TURN relay (UDP and TCP to the server; credentials per account) as an ICE candidate source. | M10 | core |
| FR-NET-010 | The app shall detect interface up/down and address changes (including Wi-Fi to cellular) and call `dg_engine_handle_network_change`. | M5 | app |
| FR-NET-011 | On a network-change call the core shall restart transports, re-resolve DNS, re-register all enabled accounts and send re-INVITE (or ICE restart) for active calls where the media path changed. | M10 | core |
| FR-NET-012 | The core shall send keep-alives: CRLF ping (RFC 5626) on TCP/TLS at a configurable interval (default 30 s) and an OPTIONS or CRLF keep-alive on UDP when NAT is detected. | M2 | core |
| FR-NET-013 | The core shall reuse a TLS/TCP connection for in-dialog and registration traffic to the same target (connection reuse). | M2 | core |
| FR-NET-014 | The system shall allow configuring local UDP/TCP/TLS listening ports and a local RTP port range. | M3 | core |
| FR-NET-015 | The app shall expose configured transport, outbound proxy and STUN/TURN/ICE settings in account settings forms. | M10 | app |

## CALL — Calls

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-CALL-001 | The system shall place an outgoing call to a `sip:`/`sips:` URI or to a bare user/number completed with the account domain. | M3 | core |
| FR-CALL-002 | The system shall reject a destination that fails SIP-URI grammar, contains control characters, or exceeds 255 bytes with `DG_ERR_INVALID_ARG`. | M3 | core |
| FR-CALL-003 | The system shall report incoming calls as `DG_EVENT_CALL_STATE` with `DG_CALL_INCOMING`, direction, remote URI and account id. | M3 | core |
| FR-CALL-004 | The system shall answer an incoming call (`dg_call_answer`) and reject it with a chosen status (default 486/603). | M3 | core |
| FR-CALL-005 | The system shall emit the call state sequence DIALING, RINGING, CONNECTING, ACTIVE, ENDED for outgoing calls and INCOMING, CONNECTING, ACTIVE, ENDED for answered incoming calls, in order. | M3 | core |
| FR-CALL-006 | The system shall support at least 4 simultaneous calls per engine and return `DG_ERR_LIMIT` beyond the configured maximum. | M4 | core |
| FR-CALL-007 | The system shall place a call on local hold and resume it using re-INVITE, reporting `DG_MEDIA_LOCAL_HOLD` and `DG_MEDIA_ACTIVE`. | M4 | core |
| FR-CALL-008 | The system shall detect remote hold (`a=sendonly`/`inactive` or `c=0.0.0.0`) and report `DG_MEDIA_REMOTE_HOLD`. | M4 | core |
| FR-CALL-009 | The system shall mute and unmute the local microphone for a call without signalling the remote party. | M3 | core |
| FR-CALL-010 | The system shall send DTMF digits `0-9 * # A-D` as RFC 4733 telephone-events and reject any other character with `DG_ERR_INVALID_ARG`. | M3 | core |
| FR-CALL-011 | The system shall offer SIP INFO DTMF fallback only when explicitly enabled per account and the peer does not negotiate telephone-event. | M10 | core |
| FR-CALL-012 | While a call is active, a new incoming call shall be presented as a call-waiting alert without interrupting the active call's media. | M4 | app |
| FR-CALL-013 | When answering a call-waiting call the app shall hold the active call first (or end it on user choice). | M4 | app |
| FR-CALL-014 | The core shall provide call statistics (duration, packets, loss, jitter, RTT) via `dg_call_get_stats`. | M3 | core |
| FR-CALL-015 | The system shall deliver exactly one `DG_CALL_ENDED` event per call with the final SIP status and reason, after which the id returns `DG_ERR_NOT_FOUND`. | M3 | core |
| FR-CALL-016 | The system shall answer an unsupported incoming offer with 488 (or 415 when applicable) and a Warning header, and end the call. | M3 | core |
| FR-CALL-017 | The system shall accept early media (183 with SDP) and play it, and shall use 180 without SDP to start local ringback. | M10 | core |
| FR-CALL-018 | The system shall handle re-INVITE and UPDATE from the remote party (hold, codec change, address change) without user action and resolve glare per RFC 3261 §14.1 (491 with randomised retry). | M10 | core |
| FR-CALL-019 | The app shall let the user redial the last number and call any history entry in one action. | M3 | app |
| FR-CALL-020 | The system shall support Do Not Disturb per account, answering incoming calls with 486 without alerting. | M4 | core |

## XFER — Transfer

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-XFER-001 | The system shall perform a blind transfer of an active call to a target URI using REFER (RFC 3515). | M4 | core |
| FR-XFER-002 | The system shall report transfer progress from NOTIFY sipfrag (100/180/200/failure) as call events and end the transferred call on 200. | M4 | core |
| FR-XFER-003 | The system shall perform an attended transfer by sending REFER with a Replaces header (RFC 3891) referencing a consultation call. | M4 | core |
| FR-XFER-004 | The app shall let the user hold the first call, dial a consultation call, then complete or cancel the transfer. | M4 | app |
| FR-XFER-005 | The system shall accept an incoming REFER, place the new call and report progress back, subject to a per-account "accept transfers" setting that defaults to on. | M4 | core |
| FR-XFER-006 | The system shall accept an incoming INVITE with Replaces and replace the targeted dialog. | M4 | core |
| FR-XFER-007 | The system shall reject a transfer whose target fails URI validation without sending REFER. | M4 | core |

## CONF — Conference

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-CONF-001 | The system shall mix 2 to 4 active calls into a local audio conference on request, each party hearing all others but not itself. | M4 | core |
| FR-CONF-002 | The system shall let the user remove one party, hold one party, or end the conference, leaving other calls intact. | M4 | core |
| FR-CONF-003 | The system shall conference only calls whose negotiated codecs the core can bridge, and shall report the limitation rather than failing silently. | M4 | core |
| FR-CONF-004 | Conference capability is "subject to validated capabilities": the UI shall expose the control only when a conference smoke test has passed in that build's CI. | M4 | app |
| FR-CONF-005 | The app shall show each conference participant with a state and a per-party hold/remove control. | M4 | app |

## MEDIA — Media

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-MEDIA-001 | The system shall support G.711 µ-law (PCMU) and A-law (PCMA). | M3 | core |
| FR-MEDIA-002 | The system shall support G.722 wideband. | M3 | core |
| FR-MEDIA-003 | The system shall support Opus (RFC 7587) with in-band FEC and DTX negotiable. | M3 | core |
| FR-MEDIA-004 | The system shall expose the negotiated codec name in `DG_EVENT_CALL_MEDIA`. | M3 | core |
| FR-MEDIA-005 | The system shall let the user order and enable/disable codecs per account, preserving RFC 3264 offer semantics. | M4 | core |
| FR-MEDIA-006 | The system shall carry audio over RTP with RTCP and shall support SRTP (RFC 3711) per `dg_srtp_mode`. | M3 | core |
| FR-MEDIA-007 | The system shall negotiate SRTP keys using SDES (RFC 4568) over TLS signalling; DTLS-SRTP (RFC 5763/5764) is bounded by FR-SEC-007. | M3 | core |
| FR-MEDIA-008 | The system shall enable acoustic echo cancellation by default on every platform build. | M3 | core |
| FR-MEDIA-009 | The system shall use an adaptive jitter buffer with configured bounds and report mean jitter in call stats. | M3 | core |
| FR-MEDIA-010 | The system shall conceal packet loss using the codec's PLC and Opus FEC where negotiated. | M3 | core |
| FR-MEDIA-011 | The system shall detect media inactivity (no RTP for a configurable timeout, default 30 s) and report `DG_MEDIA_ERROR`. | M4 | core |
| FR-MEDIA-012 | The system shall set DSCP EF on outgoing RTP where the OS permits. | M10 | core |
| FR-MEDIA-013 | The system shall produce no audio output or capture on a call in a mute or hold state beyond what FR-CALL-007/009 define. | M4 | core |

## DEV — Audio devices

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-DEV-001 | The system shall enumerate audio capture and playback devices with stable identifiers and names. | M4 | core |
| FR-DEV-002 | The user shall select capture, playback and ringer devices independently, and the choice shall persist per device id. | M4 | app |
| FR-DEV-003 | The system shall switch device mid-call without dropping the call. | M4 | core |
| FR-DEV-004 | The system shall emit a device-list-changed event on hot-plug and fall back to the system default when the selected device disappears. | M4 | core |
| FR-DEV-005 | The system shall provide input and output level values for each active call at least 10 times per second, polled from the engine thread. | M4 | core |
| FR-DEV-006 | The app shall provide microphone mute, speaker volume and microphone gain controls reachable in at most one action from the call card. | M4 | app |
| FR-DEV-007 | The system shall support running with `null_audio` for headless tests and shall not require an audio device to register. | M2 | core |
| FR-DEV-008 | The core shall target a capture-to-playback frame size of 20 ms with platform low-latency stream settings where available. | M11 | core |
| FR-DEV-009 | The app shall route to earpiece, speaker or Bluetooth on mobile via the platform route API. | M8 | app |

## HIST — Call history

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-HIST-001 | The core shall persist each call (direction, account, remote URI, display name if provided, start, duration, final SIP status, outcome) in SQLite. | M4 | core |
| FR-HIST-002 | The core shall classify outcomes as answered, missed, rejected, failed or cancelled. | M4 | core |
| FR-HIST-003 | The core shall provide paged history queries filterable by account, direction and outcome. | M4 | core |
| FR-HIST-004 | The user shall delete one entry or the whole history, and the data shall be removed from the database file. | M4 | core |
| FR-HIST-005 | The user shall be able to disable history recording per installation. | M4 | app |
| FR-HIST-006 | History shall never include credentials, SIP message bodies or media. | M4 | core |

## CONTACT — Local contacts

Scope amendment (2026-11-16): local contacts management is in scope for the Rust desktop app
(Windows/Linux), native macOS, iOS and Android. Each native app owns its local address book and shares the UTF-8 CSV
interchange contract. Operating-system address-book access, cloud synchronization and a contacts C ABI
are outside this feature.

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-CONTACT-001 | Windows/Linux desktop, native macOS, iOS and Android shall provide a Contacts tab with create, edit and confirmed delete actions. Each contact shall have a stable identifier, required name and phone number or SIP address, and optional email and notes. | M5/M6/M7/M8/M9 | app |
| FR-CONTACT-002 | The app shall persist contacts locally in the installation's identity-specific data directory, separate from account credentials and call history. Failed reads or writes shall be visible and shall not silently discard existing contacts. | M5/M6/M7/M8/M9 | app |
| FR-CONTACT-003 | The user shall search contacts by their stored details, copy a contact's destination, and call a contact directly with its Call action. The call shall use the existing account-selection and call-limit rules without replacing the dial draft; failures shall remain visible in Contacts. | M5/M6/M7/M8/M9 | app |
| FR-CONTACT-004 | The user shall import and export UTF-8 CSV files through native file dialogs. CSV shall support quoted commas, quotes and newlines, and exported data shall be importable again. | M5/M6/M7/M8/M9 | app |
| FR-CONTACT-005 | Import shall validate the complete file before saving, preserve existing contacts, skip duplicate destinations, and report the numbers imported and skipped. An invalid file or failed save shall leave the address book unchanged. | M5/M6/M7/M8/M9 | app |
| FR-CONTACT-006 | Contacts shall be usable without a SIP account or running SIP engine. Contact text entry shall not send DTMF to a live call. Contacts controls shall have keyboard access and translated English/French labels. | M5/M6/M7/M8/M9 | app |
| FR-CONTACT-007 | Contacts shall show remote availability (Available, Busy, Away, Offline, Unknown), with text and a color indicator, from SIP presence notifications through the selected registered account or its normal fallback. Missing, rejected or disconnected presence shall be Unknown, never inferred from local registration. Presence shall not prevent calling, be persisted, or be exported. Subscriptions shall be bounded to 64 filtered contacts and retired on account, contact, filter or visibility changes. | M5/M6/M7/M8/M9 | core/app |

## SEC — Security

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-SEC-001 | The system shall verify the TLS server certificate chain and hostname by default; `tls_verify_server = 0` shall require an explicit user-confirmed per-account opt-out marked insecure in the UI. | M2 | core |
| FR-SEC-002 | The system shall match certificate names against the SIP domain or SRV target per RFC 5922/3261 rules and send SNI. | M2 | core |
| FR-SEC-003 | The system shall use TLS 1.2 or higher only. | M2 | core |
| FR-SEC-004 | The system shall never write passwords, Authorization/Proxy-Authorization values, SRTP keys or SDES `a=crypto` lines to logs, crash reports or the database. | M2 | core |
| FR-SEC-005 | The system shall default SRTP to optional on TLS accounts and shall display the SRTP state on every call. | M3 | core |
| FR-SEC-006 | When `DG_SRTP_MANDATORY` is set the system shall refuse a call whose media would be unprotected and report why. | M3 | core |
| FR-SEC-007 | The system shall support DTLS-SRTP (RFC 5763/5764) only if validated against a target server in M10; otherwise it shall be documented as unsupported. | M10 | core |
| FR-SEC-008 | The system shall validate length, encoding (UTF-8) and grammar of every string crossing the C ABI before use. | M1 | core |
| FR-SEC-009 | The core shall ignore unknown enum and struct-tail values per the ABI rules and shall not read beyond `struct_size`. | M1 | core |
| FR-SEC-010 | The CI shall produce an SBOM for every release artefact and run a dependency vulnerability scan on the pinned set (PJSIP, OpenSSL, Opus, libsrtp, SQLite). | M11 | core |
| FR-SEC-011 | The system shall be fuzzed (SIP parsing via PJSIP-facing entry points, SDP, URI validation) for a recorded minimum duration before M11 closes. | M11 | core |
| FR-SEC-012 | Out-of-dialog requests (INVITE, OPTIONS, MESSAGE) from hosts other than the registrar or configured proxy shall be handled per a documented acceptance policy (open question OQ-F01). | M11 | core |
| FR-SEC-013 | The app shall mask the password field, disable clipboard history capture where the platform allows, and never echo the password. | M2 | app |
| FR-SEC-014 | The system shall rate-limit incoming INVITEs per source to bound resource use. | M11 | core |

## WIN — Windows integration

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-WIN-001 | The app shall store secrets in Windows Credential Locker (or DPAPI-backed equivalent recorded as an open question). | M5 | app |
| FR-WIN-002 | The app shall show a toast notification for an incoming call with Answer and Decline actions that works while the window is minimised. | M5 | app |
| FR-WIN-003 | The app shall enumerate WASAPI devices and follow default-device changes. | M5 | app |
| FR-WIN-004 | The app shall detect network changes via `NetworkChange`/`INetworkListManager` and call the core. | M5 | app |
| FR-WIN-005 | The app shall support start-on-login and run in the notification area when the main window is closed, both off by default. | M5 | app |
| FR-WIN-006 | The app shall bind the `sip:` and `tel:` URI schemes only after user consent. | M5 | app |
| FR-WIN-007 | The bindings shall use source-generated `LibraryImport` and an `[UnmanagedCallersOnly]` callback that never throws. | M5 | binding |

## MAC — macOS integration

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-MAC-001 | The app shall store secrets in the macOS Keychain with an access-group limited to the app. | M6 | app |
| FR-MAC-002 | The app shall show a UserNotifications banner for incoming calls with Answer and Decline actions. | M6 | app |
| FR-MAC-003 | The app shall list Core Audio devices and follow default-device changes. | M6 | app |
| FR-MAC-004 | The app shall request microphone permission with a purpose string and handle denial with an actionable message. | M6 | app |
| FR-MAC-005 | The app shall detect network changes with `NWPathMonitor` and call the core. | M6 | app |
| FR-MAC-006 | The app shall provide a menu-bar extra showing registration state and an optional incoming-call alert. | M6 | app |
| FR-MAC-007 | The bindings shall expose events as `AsyncStream` consumed on `@MainActor`. | M6 | binding |

## IOS — iOS integration

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-IOS-001 | The app shall report incoming and outgoing calls to CallKit and drive the system call UI via `CXProvider`/`CXCallController`. | M9 | app |
| FR-IOS-002 | The app shall activate and deactivate `AVAudioSession` only from CallKit `didActivate`/`didDeactivate` callbacks and then signal the core to start/stop audio. | M9 | app |
| FR-IOS-003 | The app shall register for PushKit VoIP pushes and shall report every received VoIP push to CallKit immediately. | M9 | app |
| FR-IOS-004 | The core shall add RFC 8599 `pn-provider`, `pn-param`, `pn-prid` Contact parameters when a push token is supplied. | M9 | core |
| FR-IOS-005 | Without a configured push-capable server the app shall state in settings that incoming calls arrive only while the app is in the foreground (ADR 0007). | M9 | app |
| FR-IOS-006 | The app shall store secrets in the iOS Keychain with `AfterFirstUnlock` accessibility. | M9 | app |
| FR-IOS-007 | The app shall handle audio route changes (Bluetooth, speaker, receiver) and interruptions (other calls) without orphaning core state. | M9 | app |
| FR-IOS-008 | The app shall notify the core of network path changes via `NWPathMonitor`. | M9 | app |

## AND — Android integration

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-AND-001 | The app shall integrate with Android Telecom (`ConnectionService` self-managed) for incoming and outgoing calls. | M8 | app |
| FR-AND-002 | The app shall hold registration in the background only through a user-enabled foreground service with a persistent notification and the declared foreground-service type. | M8 | app |
| FR-AND-003 | The app shall request `POST_NOTIFICATIONS`, `RECORD_AUDIO` and, where required, battery-optimisation exemption with an explanatory screen and shall function in degraded mode if denied. | M8 | app |
| FR-AND-004 | The app shall present incoming calls through a full-screen intent notification on a locked device where permitted. | M8 | app |
| FR-AND-005 | The app shall store secrets in the Android Keystore (key-wrapped storage). | M8 | app |
| FR-AND-006 | The app shall handle audio focus and route changes (speaker, Bluetooth, wired). | M8 | app |
| FR-AND-007 | The app shall detect network changes with `ConnectivityManager.NetworkCallback` and call the core. | M8 | app |
| FR-AND-008 | The JNI shim shall attach the event thread to the JVM once and shall not retain event-payload pointers. | M8 | binding |
| FR-AND-009 | FCM-based wake-up is optional and shall be implemented only if the push-gateway question (ADR 0007) is resolved. | M8 | app |

## LNX — Linux integration

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-LNX-001 | The app shall store secrets via libsecret (Secret Service) and shall refuse to store a password in plaintext if no Secret Service is present. | M7 | app |
| FR-LNX-002 | The app shall send incoming-call notifications through `org.freedesktop.Notifications` with Answer/Decline actions where the server supports actions. | M7 | app |
| FR-LNX-003 | The app shall work with PipeWire (through its PulseAudio or ALSA compatibility layer) and PulseAudio and list devices from them. | M7 | app |
| FR-LNX-004 | The app shall detect network changes via NetworkManager D-Bus or Qt `QNetworkInformation` and call the core. | M7 | app |
| FR-LNX-005 | The app shall run under both Wayland and X11 without X11-only APIs. | M7 | app |
| FR-LNX-006 | The C++ wrapper shall be RAII-only and marshal events to the Qt main thread with queued connections. | M7 | binding |

## UI — User interface behaviour

| ID | Requirement | M | Owner |
|---|---|---|---|
| FR-UI-001 | Each app shall provide the screens in the screen inventory of [ui-design-system.md](ui-design-system.md) §9. | M5 | app |
| FR-UI-002 | Each app shall render registration state per account as an account status pill within 250 ms of the event. | M2 | app |
| FR-UI-003 | Each call card shall show state, remote identity, duration, codec and SRTP status per the state table in the design system. | M3 | app |
| FR-UI-004 | The app shall follow the OS light/dark setting and provide a manual override. | M5 | app |
| FR-UI-005 | Every action available in the UI shall be reachable by keyboard on desktop platforms. | M11 | app |
| FR-UI-006 | The UI shall be a pure projection of the core event stream and shall not infer call state locally. | M3 | app |
| FR-UI-007 | All user-visible strings shall come from the platform localisation mechanism (see NFR-040). | M5 | app |
| FR-UI-008 | The app shall show a persistent, non-modal indicator whenever the active call has no SRTP or a certificate check is disabled. | M3 | app |
| FR-UI-009 | The dial field shall accept paste of SIP URIs, `tel:` URIs and plain numbers, normalising whitespace and visual separators. | M3 | app |
| FR-UI-010 | The app shall provide a log-export action that exports only redacted logs. | M11 | app |

## Open questions

| ID | Question |
|---|---|
| OQ-F01 | What is the default acceptance policy for out-of-dialog requests from sources other than the registrar/proxy (FR-SEC-012), e.g. direct IP calls and `sip:user@ip` URIs? |
| OQ-F02 | Are the numeric limits in FR-ACC-001 (8 accounts) and FR-CALL-006 (4 calls) correct, and may mobile use lower limits? |
| OQ-F03 | Is DTLS-SRTP in scope for the first release, or SDES only (FR-MEDIA-007, FR-SEC-007)? |
| OQ-F04 | Is SIP INFO DTMF fallback (FR-CALL-011) wanted at all, since the owner scope lists "DTMF" without a method? |
| OQ-F05 | Resolved in part (2026-11-16): the user requested contact availability from their configured SIP server. SIP presence/PIDF and RPID availability are in scope (FR-CONTACT-007); SIP MESSAGE and dialog-event BLF are outside this change. Server interoperability requires separate evidence. |
| OQ-F06 | Resolved (2026-11-16): local contacts management with CSV import/export and SIP availability is authorized for Windows/Linux desktop, native macOS, iOS and Android; see FR-CONTACT-001–007. OS address-book integration remains outside this feature. |
| OQ-F07 | Does the owner accept DPAPI vs Credential Locker as the Windows secret store (FR-WIN-001); ADR 0004 names Credential Locker, which is limited for unpackaged apps? |
| OQ-F08 | Is Android FCM wake-up and an iOS push gateway in scope (FR-AND-009, FR-IOS-003/004; ADR 0007 infrastructure open)? |
| OQ-F09 | Is a macOS menu-bar extra (FR-MAC-006) and Windows tray mode (FR-WIN-005) wanted in the first release? |
| OQ-F10 | Is Do Not Disturb (FR-CALL-020) in scope, since it is not listed in the owner scope? |
| OQ-F11 | Digest SHA-256 (FR-REG-003) depends on the PJSIP version's support; confirm requirement or restrict to MD5. |
