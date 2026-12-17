/*
 * DringgPhone core — public C ABI (version 1).
 *
 * This header is the ONLY interface between the shared native core and the
 * platform applications. See docs/architecture/native-interop.md.
 *
 * Rules that hold for every function:
 *  - Strings are NUL-terminated UTF-8. Input pointers are borrowed for the
 *    duration of the call only; the core copies what it keeps.
 *  - Every struct starts with `struct_size`; callers set it to sizeof(struct).
 *    The core never reads beyond it (forward/backward ABI compatibility).
 *  - Functions are thread-safe and may be called from any thread, including
 *    from inside the event callback, except dg_engine_destroy (see below).
 *  - Functions block until the engine thread has executed the request and
 *    return its dg_status. They never block on network round-trips or on
 *    opening the sound device; those outcomes arrive later as events.
 *  - No C++ exception ever crosses this boundary.
 */
#ifndef DRINGG_DRINGG_H
#define DRINGG_DRINGG_H

#include <stddef.h>
#include <stdint.h>

#if defined(_WIN32)
#  if defined(DRINGG_BUILD_SHARED)
#    define DG_API __declspec(dllexport)
#  elif defined(DRINGG_USE_SHARED)
#    define DG_API __declspec(dllimport)
#  else
#    define DG_API
#  endif
#  define DG_CALL __cdecl
#else
#  define DG_API __attribute__((visibility("default")))
#  define DG_CALL
#endif

#ifdef __cplusplus
extern "C" {
#endif

#define DG_ABI_VERSION 1

typedef struct dg_engine dg_engine; /* opaque */
typedef int32_t dg_account_id;      /* > 0 when valid */
typedef int32_t dg_presence_id;     /* > 0 when valid; never reused within an engine */
typedef int32_t dg_call_id;         /* > 0 when valid, never reused within an engine lifetime */
/* At most 4 simultaneous calls per engine: dg_call_make returns DG_ERR_LIMIT and
 * further incoming calls are rejected with 486 Busy Here. Call waiting and
 * audio focus rules: see "Multiple calls and audio focus" in the calls section. */
#define DG_MAX_CALLS 4
#define DG_MAX_PRESENCE_SUBSCRIPTIONS 64
#define DG_INVALID_ID 0

typedef enum dg_status {
    DG_OK = 0,
    DG_ERR_INVALID_ARG = 1,
    DG_ERR_INVALID_STATE = 2,
    DG_ERR_NOT_FOUND = 3,
    DG_ERR_ALREADY_EXISTS = 4,
    DG_ERR_ABI_MISMATCH = 5,
    DG_ERR_SIP = 6,      /* SIP stack rejected the request */
    DG_ERR_MEDIA = 7,
    DG_ERR_STORAGE = 8,
    DG_ERR_LIMIT = 9,    /* resource limit reached or output buffer too small */
    DG_ERR_INTERNAL = 100
} dg_status;

typedef enum dg_log_level {
    DG_LOG_ERROR = 1, DG_LOG_WARN = 2, DG_LOG_INFO = 3, DG_LOG_DEBUG = 4, DG_LOG_TRACE = 5
} dg_log_level;

typedef enum dg_transport {
    DG_TRANSPORT_UDP = 0, DG_TRANSPORT_TCP = 1, DG_TRANSPORT_TLS = 2
} dg_transport;

typedef enum dg_srtp_mode {
    DG_SRTP_DISABLED = 0,
    DG_SRTP_OPTIONAL = 1,
    DG_SRTP_MANDATORY = 2
} dg_srtp_mode;

typedef enum dg_reg_state {
    DG_REG_NONE = 0,        /* not registered, not trying */
    DG_REG_IN_PROGRESS = 1,
    DG_REG_REGISTERED = 2,
    DG_REG_FAILED = 3       /* see sip_status / reason; core retries per policy */
} dg_reg_state;
/* Retry policy after DG_REG_FAILED: 401, 407 and 403 are NOT retried automatically (a new attempt
 * starts on dg_account_set_registered(1) or dg_engine_handle_network_change); any other failure
 * (timeouts, transport/DNS errors, 404, 5xx, ...) is retried after 5 s, 10 s, 20 s, ... up to
 * 300 s (+/-20 % jitter, a Retry-After header raises the delay), each retry starting with
 * DG_REG_IN_PROGRESS. A REGISTERED account whose TCP/TLS connection to the registrar is lost
 * reports DG_REG_FAILED (sip_status 0, reason "connection to the registrar lost") at once. */

typedef enum dg_call_state {
    DG_CALL_IDLE = 0,
    DG_CALL_DIALING = 1,      /* outgoing INVITE sent */
    DG_CALL_INCOMING = 2,     /* incoming INVITE received, ringing locally */
    DG_CALL_RINGING = 3,      /* outgoing: 180/183 received */
    DG_CALL_CONNECTING = 4,   /* 200 OK sent/received, awaiting ACK */
    DG_CALL_ACTIVE = 5,
    DG_CALL_ENDED = 6         /* terminal; call id is dead after this event */
} dg_call_state;

typedef enum dg_call_direction { DG_DIR_OUTGOING = 0, DG_DIR_INCOMING = 1 } dg_call_direction;

typedef enum dg_media_state {
    DG_MEDIA_NONE = 0,
    DG_MEDIA_ACTIVE = 1,
    DG_MEDIA_LOCAL_HOLD = 2,
    DG_MEDIA_REMOTE_HOLD = 3,
    DG_MEDIA_ERROR = 4
} dg_media_state;

typedef enum dg_event_type {
    DG_EVENT_REG_STATE = 1,    /* account_id, reg_state, sip_status, reason */
    DG_EVENT_CALL_STATE = 2,   /* account_id, call_id, call_state, direction, remote_uri, sip_status, reason,
                                * push_token (incoming calls; appended field, see dg_event) */
    DG_EVENT_CALL_MEDIA = 3,   /* call_id, media_state, srtp_active, codec */
    DG_EVENT_DTMF = 4,         /* call_id, dtmf_digit */
    DG_EVENT_AUDIO_DEVICES_CHANGED = 5, /* no payload: the device list or the effective devices changed */
    DG_EVENT_CALL_TRANSFER = 6, /* account_id, call_id, transfer_state, sip_status, reason; see dg_call_transfer */
    DG_EVENT_HISTORY_CHANGED = 7, /* no payload: call history rows were added or deleted
                                   * (recording, dg_history_delete/clear, retention pruning);
                                   * re-read the pages you display. */
    DG_EVENT_AUDIO_STATE = 8,  /* audio_state, reason (FAILED: why); see dg_audio_state. Never sent
                                * with null_audio = 1. */
    DG_EVENT_PRESENCE = 9,     /* presence_id, account_id, presence_state, remote_uri, sip_status, reason */
    DG_EVENT_CALL_RECORDING = 10 /* call_id, recording_state, recording_duration_ms, recording_path, reason */
} dg_event_type;

/* State of local WAV call recording, reported by DG_EVENT_CALL_RECORDING in
 * dg_event.recording_state and queried via dg_call_get_recording_state. */
typedef enum dg_recording_state {
    DG_RECORDING_NONE = 0,     /* not recording / not a recording event */
    DG_RECORDING_ACTIVE = 1,   /* recording in progress */
    DG_RECORDING_STOPPED = 2,  /* stopped cleanly; WAV header finalized */
    DG_RECORDING_FAILED = 3    /* failed to start or finalize (reason says why) */
} dg_recording_state;

/* A remote contact's SIP presence; UNKNOWN means no current, supported server information.
 * OFFLINE is only a received PIDF basic=closed, never local registration or a SUBSCRIBE failure.
 * RINGING / IN_CALL (appended values; bindings must tolerate values they do not know) come from an
 * open PIDF whose person carries the RPID activity <on-the-phone/> (RFC 4480): RINGING when the
 * PIDF note is exactly "Ringing" (case-insensitive, surrounding white space ignored; Asterisk's
 * text for an extension with an unanswered incoming call, also with call waiting), IN_CALL for
 * any other note (Asterisk: "On the phone", "On hold"). Asterisk chan_sip's form (a generic <busy/>
 * activity under <person><status>) gives RINGING / IN_CALL only with exactly those Asterisk notes.
 * Otherwise the mapping is the one above; the note stays available as the event's reason. */
typedef enum dg_presence_state {
    DG_PRESENCE_UNKNOWN = 0,
    DG_PRESENCE_AVAILABLE = 1,
    DG_PRESENCE_BUSY = 2,
    DG_PRESENCE_AWAY = 3,
    DG_PRESENCE_OFFLINE = 4,
    DG_PRESENCE_RINGING = 5,   /* an incoming call is ringing there (directed pickup candidate) */
    DG_PRESENCE_IN_CALL = 6    /* in a call (answered, on hold, or dialling out) */
} dg_presence_state;

/* Progress of a blind transfer we initiated (dg_call_transfer), reported by
 * DG_EVENT_CALL_TRANSFER in dg_event.transfer_state. Per transfer the states only
 * move forward and at most one of SUCCEEDED / FAILED is reported; PROGRESS may
 * repeat, but only when the status changes (100, then 180, ...), at most 8 times. */
typedef enum dg_transfer_state {
    DG_TRANSFER_NONE = 0,       /* not a transfer event */
    DG_TRANSFER_REQUESTED = 1,  /* REFER sent; sip_status 0 */
    DG_TRANSFER_ACCEPTED = 2,   /* REFER answered 2xx (sip_status: usually 202). Skipped if a
                                 * NOTIFY overtakes the REFER response. */
    DG_TRANSFER_PROGRESS = 3,   /* NOTIFY with a 1xx sipfrag (sip_status: 100, 180, ...) */
    DG_TRANSFER_SUCCEEDED = 4,  /* NOTIFY with a 2xx sipfrag: the transferee reached the target */
    DG_TRANSFER_FAILED = 5      /* sip_status: the REFER's final response (>= 300, e.g. 603; a
                                 * 401/407 only once the credentials are missing or rejected --
                                 * the core re-sends the REFER with them first), the NOTIFY's
                                 * sipfrag status (>= 300, e.g. 486), or 0 when the subscription
                                 * ended without a final status, no final status arrived in
                                 * time, or our call ended before the REFER was accepted
                                 * (reason says which) */
} dg_transfer_state;

/* State of the sound device (speaker + microphone), reported by DG_EVENT_AUDIO_STATE in
 * dg_event.audio_state. See "Sound device opening" in the audio devices section. Transitions:
 * OPENING -> OPEN or FAILED; OPEN -> CLOSED (no call left) or OPENING (other devices selected);
 * OPENING -> CLOSED (every call ended first); FAILED -> OPENING (retried by the next
 * dg_call_make / dg_call_answer or a device change).
 * Only with dg_engine_config.audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED (see
 * dg_audio_session_set_active): a call needs the device while the app's audio session is inactive
 * -> WAITING_FOR_SESSION; WAITING_FOR_SESSION -> OPENING (dg_audio_session_set_active(1)) or
 * CLOSED (every call ended first); OPEN, OPENING or FAILED -> WAITING_FOR_SESSION
 * (dg_audio_session_set_active(0) while the device is still wanted). Bindings must tolerate
 * values they do not know (an older binding never sees 5 unless it enables APP_CONTROLLED). */
typedef enum dg_audio_state {
    DG_AUDIO_STATE_NONE = 0,    /* not an audio state event */
    DG_AUDIO_STATE_OPENING = 1, /* the core started opening the device (off the engine thread) */
    DG_AUDIO_STATE_OPEN = 2,    /* the device is open and carries the focused call's audio */
    DG_AUDIO_STATE_FAILED = 3,  /* the open failed (reason says why); calls go on without audio */
    DG_AUDIO_STATE_CLOSED = 4,  /* the device was closed: no call needs it any more */
    DG_AUDIO_STATE_WAITING_FOR_SESSION = 5 /* APP_CONTROLLED only: a call needs the device, but the
                                * app has not activated its audio session (CallKit didActivate ->
                                * dg_audio_session_set_active(1)) or deactivated it; nothing is
                                * opened, calls run without local audio. Not a failure. */
} dg_audio_state;

/*
 * Event payload. Pointers are valid only for the duration of the callback.
 * Fields not listed for an event type are zero/NULL.
 *
 * The core may append fields at the end of this struct (additive ABI change;
 * transfer_state was the first). The core always passes its own, complete
 * struct and sets struct_size to its sizeof(dg_event): code built against an
 * older, smaller struct simply ignores the tail. Code built against this
 * header that may run with an older core (e.g. dynamic linking, bindings that
 * copy the whole struct) must check struct_size before reading or copying a
 * field beyond it: offsetof(dg_event, transfer_state) + sizeof(int32_t) <=
 * struct_size.
 * Every byte the core passes is defined: fields not set for an event and all
 * padding are zero. Rules for appending (all public structs, see
 * docs/architecture/native-interop.md): a new field starts at or after the
 * previous version's sizeof, and no struct ends with implicit padding (an
 * int32_t reservedN field fills it; reserved fields are zero on output and
 * ignored on input). core/tests/test_abi_layout.cpp pins the current layout.
 */
typedef struct dg_event {
    uint32_t struct_size;
    dg_event_type type;
    dg_account_id account_id;
    dg_call_id call_id;
    dg_reg_state reg_state;
    dg_call_state call_state;
    dg_call_direction direction;
    dg_media_state media_state;
    int32_t sip_status;       /* last SIP status code, 0 if none */
    int32_t srtp_active;      /* 1 when media is SRTP-protected */
    char dtmf_digit;
    const char *remote_uri;   /* call events: the remote party as sent by the peer, e.g. "BALL Eug\xC3\xA8ne" <sip:600@host>;
                               * always UTF-8 (a non-UTF-8 display name is decoded as Windows-1252), control characters removed */
    const char *reason;       /* human-readable SIP reason / error text. REG_STATE FAILED
                               * without SIP response (CORE-041) says why: "no answer from the
                               * server (nothing received over IPv4|IPv6; 408 ...)" (nothing came
                               * back at all: suggest checking VPN / firewall), "no route to the server
                               * over IPv4|IPv6, network unreachable (...)", "DNS ..." texts; after
                               * a family fallback "...; before that: <first family's reason>". */
    const char *codec;        /* "<name>/<clock rate>[/<channels if > 1>]", e.g. "opus/48000", "PCMA/8000" */
    int32_t transfer_state;   /* dg_transfer_state, DG_EVENT_CALL_TRANSFER only (appended; see struct_size above) */
    int32_t audio_state;      /* dg_audio_state, DG_EVENT_AUDIO_STATE only (appended; check struct_size:
                               * offsetof(dg_event, audio_state) + sizeof(int32_t) <= struct_size) */
    /* PUSH-002 (appended at offset 80 on 64-bit platforms; check struct_size:
     * offsetof(dg_event, push_token) + sizeof(const char *) <= struct_size).
     * DG_EVENT_CALL_STATE of an INCOMING call only (every state event of that call): the push
     * gateway's call token (ADR 0014), read from the INVITE's "X-Dringg-Call-Token" header, as a
     * lower-case 8-4-4-4-12 UUID (36 characters). NULL when the INVITE has no such header, more
     * than one, or a value that is not exactly a UUID (optional surrounding spaces/tabs aside;
     * either case accepted). The core attaches no meaning to it: apps use it to match the call to
     * the VoIP push that announced it (iOS: the CallKit UUID). */
    const char *push_token;
    dg_presence_id presence_id; /* appended at offset 88 on 64-bit; check struct_size */
    int32_t presence_state;     /* dg_presence_state; appended at offset 92, size 96 */
    int32_t recording_state;    /* dg_recording_state, DG_EVENT_CALL_RECORDING only; offset 96 on 64-bit */
    uint32_t recording_duration_ms; /* elapsed/final recording duration in ms; offset 100 on 64-bit */
    const char *recording_path; /* output WAV file path, NULL when none; offset 104, size 112 on 64-bit */
} dg_event;

/*
 * Event callback. Invoked on the core's dedicated event thread, one event at
 * a time, in the order events occurred. Never on a SIP or audio thread and
 * never on the caller's UI thread: platforms must marshal to their UI thread.
 */
typedef void (DG_CALL *dg_event_cb)(const dg_event *event, void *user_data);

/* Log sink. Invoked from arbitrary core threads; must be thread-safe and fast.
 * Messages never contain passwords or Authorization header values.
 * The callback must not call any dg_* function: they return DG_ERR_INVALID_STATE. */
typedef void (DG_CALL *dg_log_cb)(dg_log_level level, const char *message, void *user_data);

typedef struct dg_engine_config {
    uint32_t struct_size;
    uint32_t abi_version;       /* must be DG_ABI_VERSION */
    const char *user_agent;     /* NULL => "DringgPhone/<version>" */
    dg_event_cb on_event;       /* required */
    void *event_user_data;
    dg_log_cb on_log;           /* optional */
    void *log_user_data;
    dg_log_level log_level;     /* 0 => DG_LOG_INFO */
    /* Local listening ports; 0 => ephemeral. UDP and TCP are always created, each in IPv4 AND
     * IPv6 (CORE-041): the IPv6 socket binds the same port number (IPV6_V6ONLY, both coexist; with
     * 0 each family gets its own ephemeral port); the same holds for TLS with enable_tls. All
     * sockets are bound to the wildcard address. A family the host lacks (no IPv6 in a container,
     * no IPv4 on an IPv6-only host) is skipped with one WARN log line; dg_engine_create fails only
     * when a protocol has neither family or a configured (non-zero) port is already in use.
     * Via sent-by and Contact carry the local address of the route towards each destination
     * (connect()+getsockname on a UDP socket, no packet sent), never an address chosen once at
     * start (which can be a VPN interface's): see docs/architecture/sip-engine.md section 2. */
    uint16_t udp_port;
    uint16_t tcp_port;
    uint16_t tls_port;
    int32_t enable_tls;         /* create a TLS transport */
    const char *tls_ca_file;    /* PEM file of trust anchors ("BEGIN CERTIFICATE" blocks; other PEM
                                 * types are ignored), read once at engine creation. How it combines
                                 * with the operating system's trust store: see tls_trust_mode.
                                 * Given but unreadable / without a certificate => DG_ERR_INVALID_ARG
                                 * (checked when enable_tls = 1 and verification is on). With
                                 * enable_tls = 0 it is ignored entirely, as is tls_trust_mode. */
    const char *stun_server;    /* "host[:port]" or NULL */
    int32_t null_audio;         /* 1 => no sound device (tests, headless) */
    /* TLS server certificates are verified (chain + host name) by default.
     * 1 disables verification for ALL TLS connections of this engine; apps
     * must surface this state prominently. PJSIP verifies per transport, so
     * this cannot be a per-account option. */
    int32_t tls_insecure_skip_verify;
    /* Trust anchors for TLS server verification (enum dg_tls_trust). Read at engine creation only
     * when enable_tls = 1 and verification is on. Callers built against an older, smaller struct
     * (struct_size not covering this field) get DG_TLS_TRUST_FILE_ONLY when they pass a non-empty
     * tls_ca_file (what that file meant before this field existed: the only trust source), and
     * DG_TLS_TRUST_SYSTEM otherwise. */
    int32_t tls_trust_mode;
    /* DNS servers for PJSIP's asynchronous SIP resolver (RFC 3263 SRV, then A/AAAA; no NAPTR):
     * 1..4 comma-separated IP literals with optional port, e.g. "192.0.2.53,[2001:db8::53]:5353".
     * No host names, no whitespace, no 0.0.0.0 / [::]; anything else => DG_ERR_INVALID_ARG.
     * The queries leave from the app's own sockets: on iOS a server on the LAN is then subject to
     * Local Network privacy (packets silently dropped without the user's permission).
     * NULL => macOS and iOS (CORE-041): host names are resolved through the SYSTEM resolver
     * (mDNSResponder: SRV via DNS-SD, addresses via getaddrinfo with AI_ADDRCONFIG, on helper
     * threads; NAT64 synthesis, VPN / split DNS and /etc/hosts included; not subject to Local
     * Network privacy). Each lookup is bounded to 10 s and fails with a specific reason
     * ("DNS lookup timed out", "DNS: host name not found (NXDOMAIN)", "DNS failure (no usable
     * address for this network)"). Linux: the core reads /etc/resolv.conf and re-reads it on
     * dg_engine_handle_network_change. Windows, Android: no discovery; if no server is known, a
     * WARN is logged and PJSIP falls back to a BLOCKING getaddrinfo() on the engine thread (every
     * API call can then stall for the duration of a DNS lookup, and SRV records are not used).
     * Android apps must pass the active network's DNS servers here and may update them at runtime
     * with dg_engine_set_dns_servers(); an explicit list is otherwise kept as-is across network
     * changes. */
    const char *dns_servers;
    /* Persistence (ADR 0004): path of the SQLite database for saved account settings and call
     * history; NON-secret data only, passwords never touch the disk. NULL or "" => persistence is
     * disabled: nothing is recorded and every dg_saved_account_* / dg_history_* function returns
     * DG_ERR_INVALID_STATE. ":memory:" selects a private in-memory database (tests). The file is
     * created if missing (mode 0600 on POSIX, as are its -wal/-shm files; Windows has no mode bits: the files
     * inherit the ACL of their directory, so keep them under the user profile, e.g. %LOCALAPPDATA%) but its directory must
     * exist and be writable. It is opened on the engine thread during dg_engine_create; a file that
     * is not a SQLite database, is corrupt, belongs to another program, or has a schema NEWER than
     * this core knows is never modified -- neither its content nor its permissions -- and makes
     * dg_engine_create return DG_ERR_STORAGE (detail in dg_last_error_message()). An accepted
     * existing file of ours is tightened to 0600. A path with control characters =>
     * DG_ERR_INVALID_ARG.
     * One engine per database file: while an engine uses the file, dg_engine_create with the same
     * path in another process (e.g. a second app instance) fails at once with DG_ERR_STORAGE ("in
     * use by another ... engine"). macOS/Linux: an OS advisory record lock on the file, released by
     * the kernel when the engine is destroyed or the process exits or crashes (never stale);
     * nothing is written for it. Windows: an exclusive LockFileEx byte-range lock far past the data,
     * released the same way. Call history rows are written by the
     * engine loop, never inside SIP processing: a file locked by another program (e.g. a backup
     * tool) delays rows (kept in memory, at most 100, retried about once per second) instead of
     * stalling calls. */
    const char *db_path;
    /* Who decides when the sound device may be opened (enum dg_audio_session_mode; appended at
     * offset 112 on 64-bit platforms). 0 / DG_AUDIO_SESSION_AUTOMATIC: the core opens it as soon as
     * a call needs it (desktop behaviour). DG_AUDIO_SESSION_APP_CONTROLLED: only after
     * dg_audio_session_set_active(1) (iOS CallKit). Callers built against an older, smaller struct
     * get AUTOMATIC. Ignored with null_audio = 1. Other values => DG_ERR_INVALID_ARG. */
    int32_t audio_session_mode;
    int32_t reserved0;          /* always 0 (ignored); keeps the struct free of tail padding */
} dg_engine_config;

/* dg_engine_config.audio_session_mode */
typedef enum dg_audio_session_mode {
    DG_AUDIO_SESSION_AUTOMATIC = 0,
    /* The core never opens the real sound device on its own: the app reports its audio session
     * with dg_audio_session_set_active. Required on iOS, where audio I/O may only start after
     * CallKit's provider(_:didActivate:) and must stop at provider(_:didDeactivate:). The session
     * starts inactive. */
    DG_AUDIO_SESSION_APP_CONTROLLED = 1
} dg_audio_session_mode;

/* dg_engine_config.tls_trust_mode */
typedef enum dg_tls_trust {
    /* The operating system's trust store, plus the certificates of tls_ca_file if given
     * (additional anchors, e.g. a private CA).
     *  - macOS: system roots and the user/admin/system Keychain trust settings for SSL (an explicit
     *    "Never Trust" removes a root; a user/admin "Always Trust" adds one, unless it is
     *    restricted to a host name or key usage). NOT honoured: Apple-specific root policies outside
     *    trust settings (date-constrained distrust, Certificate Transparency) and anchors that a
     *    configuration profile installs without trust settings.
     *  - iOS: native SecTrust verification through PJSIP's Apple SSL backend
     *    (Network.framework / Security.framework, CORE-040): the iOS system trust store is
     *    evaluated directly without enumerating system root certificates; if tls_ca_file is
     *    also given, its certificates are added as additional anchors alongside system roots
     *    (SecTrustSetAnchorCertificatesOnly(trust, false)).
     *  - Linux: $SSL_CERT_FILE / $SSL_CERT_DIR, else the distribution bundle
     *    (/etc/ssl/certs/ca-certificates.crt, /etc/pki/tls/certs/ca-bundle.crt, ...), else the
     *    /etc/ssl/certs directory. Read once, at engine creation.
     *  - Windows, Android: not implemented; dg_engine_create with enable_tls = 1 returns
     *    DG_ERR_INVALID_STATE (use DG_TLS_TRUST_FILE_ONLY).
     * If no system anchor can be loaded and tls_ca_file is NULL, dg_engine_create with
     * enable_tls = 1 fails (DG_ERR_INVALID_STATE) instead of creating a TLS transport that can
     * never verify. Revocation (OCSP/CRL) is not checked by the OpenSSL backend. */
    DG_TLS_TRUST_SYSTEM = 0,
    /* Only the certificates of tls_ca_file (then required: NULL => DG_ERR_INVALID_ARG).
     * On iOS, SecTrustSetAnchorCertificatesOnly(trust, true) restricts trust strictly to
     * tls_ca_file and excludes system roots. */
    DG_TLS_TRUST_FILE_ONLY = 1
} dg_tls_trust;

typedef struct dg_account_config {
    uint32_t struct_size;
    const char *display_name;   /* optional */
    const char *username;       /* required: user part of the AOR */
    const char *domain;         /* required: host part of the AOR, "host[:port]"; host is a DNS
                                 * name, an IPv4 literal or a bracketed IPv6 literal
                                 * ("[2001:db8::1]:5060"); IPv6 zone ids ("%en0") are rejected.
                                 * The account signals over IPv4 or IPv6 (sip-engine.md section 2):
                                 * an IPv6 literal => IPv6; otherwise IPv4 unless the network has no
                                 * IPv4 (then IPv6, through NAT64 for IPv4-only servers); a failure
                                 * without SIP response is retried once in the other family within
                                 * the same attempt. TCP/TLS accounts never use UDP in either. */
    const char *auth_username;  /* NULL => username */
    const char *password;       /* optional; held in memory only, wiped on removal */
    const char *outbound_proxy; /* optional "host[:port]" (same syntax as domain; when set, its
                                 * host decides the address family) */
    dg_transport transport;
    dg_srtp_mode srtp;
    uint32_t reg_expiry_sec;    /* 0 => 300 */
    int32_t register_on_add;    /* 1 => start REGISTER immediately */
    /* SRTP key exchange (SDES) puts the media keys into the SDP, so it needs
     * TLS signalling. transport == TLS: always required (this field is
     * ignored). TCP/UDP account with srtp != DISABLED: dg_account_add returns
     * DG_ERR_INVALID_ARG unless this is 1, in which case the keys travel in
     * clear text over the signalling path (a WARN is logged). Callers built
     * against an older, smaller struct get 0 (secure). */
    int32_t srtp_allow_insecure_signaling;
    /* Optional link to the account's saved settings (dg_saved_account.uuid): 8-4-4-4-12 hex digits,
     * either case (kept lower case), or NULL/"" for none. Only used to label call history rows
     * (dg_history_entry.account_uuid); the core does not look the account up. Any other syntax =>
     * DG_ERR_INVALID_ARG. Callers built against an older, smaller struct get none. */
    const char *uuid;
    /* PUSH-002: RFC 8599 push parameters (appended at offsets 88/96/104 on 64-bit platforms).
     * When set they are added as URI parameters to the Contact of every REGISTER of this account
     * (";pn-provider=<push_provider>[;pn-param=<push_param>];pn-prid=<push_prid>"), including
     * refreshes, re-registrations after a Contact rewrite (NAT) and after
     * dg_engine_handle_network_change. They are NOT added to the Contact of calls or other requests.
     * All NULL/"" => no push parameters (callers built against an older, smaller struct get none).
     * Otherwise push_provider and push_prid are required, push_param is optional, and each must be:
     *  - push_provider: 1..32 characters [A-Za-z0-9-] (e.g. "apns", "fcm");
     *  - push_param:    1..255 characters [A-Za-z0-9._-] (APNs: "<Team ID>.<bundle id>.voip");
     *  - push_prid:     1..512 characters [A-Za-z0-9._:~-] (APNs: the device token in hex).
     * Anything else (other characters, in particular ';', '=', '<', '>', '?', '&', '%', spaces and
     * control characters, which could inject URI or header syntax) => DG_ERR_INVALID_ARG. To change
     * a token, remove the account and add it again with the new value. */
    const char *push_provider;
    const char *push_param;
    const char *push_prid;
} dg_account_config;

typedef struct dg_call_stats {
    uint32_t struct_size;
    uint32_t duration_ms;       /* since ACTIVE */
    uint64_t rx_packets;
    uint64_t tx_packets;
    uint64_t rx_lost;
    uint32_t rx_jitter_usec;    /* mean */
    uint32_t rtt_usec;          /* mean, 0 if unknown */
} dg_call_stats;

/* ---- library ---------------------------------------------------------- */

DG_API uint32_t DG_CALL dg_abi_version(void);
DG_API const char *DG_CALL dg_version_string(void);          /* static storage */
DG_API const char *DG_CALL dg_status_string(dg_status s);    /* static storage */
/* Detail for the most recent failing call on THIS thread; "" if none.
 * Valid until the next dg_* call on the same thread. */
DG_API const char *DG_CALL dg_last_error_message(void);

/* ---- engine ----------------------------------------------------------- */

/* At most one engine may exist per process (PJSIP limitation);
 * a second create returns DG_ERR_ALREADY_EXISTS. */
DG_API dg_status DG_CALL dg_engine_create(const dg_engine_config *config, dg_engine **out_engine);

/* Hangs up all calls, unregisters all accounts (bounded wait), stops all
 * threads. After return no callback will fire. Must NOT be called from the
 * event or log callback (returns DG_ERR_INVALID_STATE). NULL is a no-op. */
DG_API dg_status DG_CALL dg_engine_destroy(dg_engine *engine);

/* Tell the core the host's IP connectivity changed (interface up/down,
 * Wi-Fi <-> cellular, new address or default route, wake from sleep). Returns
 * at once; the recovery runs on the engine thread 500 ms later, and further
 * calls within those 500 ms are merged into it (one recovery per burst). The
 * recovery: with dns_servers = NULL the system resolvers are re-read; pending
 * registration retries are cancelled and the back-off reset; the UDP socket is
 * re-created and every TCP/TLS connection closed; every account that wants
 * registration re-registers (DG_REG_IN_PROGRESS, then REGISTERED or FAILED;
 * also accounts that had failed with 401/403); then each active call of an
 * account gets a re-INVITE that moves its media to the new address (retried
 * for a few seconds while another re-INVITE/UPDATE of the call is still
 * pending, e.g. a hold). The call stays DG_CALL_ACTIVE; if neither RTP nor
 * RTCP arrives within 15 s of that re-INVITE while the call is not on hold, it
 * is ended (DG_CALL_ENDED, sip_status 408, reason "no media after network
 * change"). A peer that only stops sending RTP while silent (silence
 * suppression) keeps sending RTCP and is not ended. CORE-041: the accounts'
 * address family is re-evaluated first (Wi-Fi with IPv4 -> IPv6-only cellular:
 * the account moves to IPv6 / NAT64 before re-registering), and a REGISTER
 * still pending when the change arrives (initial, refresh or unregister) does
 * not strand the registration: PJSUA re-creates the registration client, and a
 * REGISTER refused as busy is retried every 250 ms while staying IN_PROGRESS.
 * Details: docs/architecture/sip-engine.md section 8. */
DG_API dg_status DG_CALL dg_engine_handle_network_change(dg_engine *engine);

/* Replace the engine's explicit DNS servers at runtime (1..4 comma-separated IP literals with
 * optional port, same syntax as dg_engine_config.dns_servers; NULL or empty => DG_ERR_INVALID_ARG).
 * Creates PJSIP's asynchronous resolver if none existed (e.g. engine started offline) and resets
 * cached DNS answers when the server list changes so subsequent lookups use the new network.
 * Returns DG_ERR_INVALID_STATE when the engine uses the system resolver (macOS/iOS with
 * dg_engine_config.dns_servers = NULL). Call dg_engine_handle_network_change() afterwards to
 * re-register accounts against the new resolvers. */
DG_API dg_status DG_CALL dg_engine_set_dns_servers(dg_engine *engine, const char *dns_servers);

/* ---- accounts --------------------------------------------------------- */

/* Events for the new account id (REG_STATE with register_on_add) may be
 * delivered to the event callback before this function returns, i.e. before
 * the caller has seen the id. Events are only ever emitted for ids that were
 * returned: if the account cannot be created (including a synchronous failure
 * to start the registration), an error is returned and no event is emitted. */
DG_API dg_status DG_CALL dg_account_add(dg_engine *engine, const dg_account_config *config,
                                        dg_account_id *out_id);
/* Unregisters (best effort) and removes. Calls on the account are ended. */
DG_API dg_status DG_CALL dg_account_remove(dg_engine *engine, dg_account_id id);
/* Removes only if this account has no live calls (including ringing/dialling/held calls).
 * The check and removal run atomically on the engine thread. Otherwise returns
 * DG_ERR_INVALID_STATE without unregistering, ending calls or changing the account.
 * Intended for automatic route replacement; dg_account_remove retains its existing semantics. */
DG_API dg_status DG_CALL dg_account_remove_if_idle(dg_engine *engine, dg_account_id id);
/* Starts, refreshes, or stops registration for an account. When already REGISTERED
 * (with no unregistration in flight), registered != 0 sends an immediate refresh REGISTER
 * on the wire (e.g. to reclaim a single-contact PBX binding); if a refresh is already in
 * flight it returns DG_OK without disrupting it. */
DG_API dg_status DG_CALL dg_account_set_registered(dg_engine *engine, dg_account_id id, int32_t registered);

/* Observe a remote destination using this account's configured server, auth and route set.
 * Uses standards-based Event: presence SUBSCRIBE / PIDF NOTIFY (RPID busy/away/on-the-phone when
 * supplied; see dg_presence_state for RINGING / IN_CALL).
 * Same destination rules as dg_call_make: an extension is completed with the account domain.
 * No presence is fabricated from local registration. Unsupported/denied/failed subscriptions stay
 * UNKNOWN. At most DG_MAX_PRESENCE_SUBSCRIPTIONS per engine; duplicate account+completed URI
 * returns ALREADY_EXISTS. Initial UNKNOWN may arrive before this function returns. out_id is zero
 * on failure. IDs never repeat per engine. The server/PJSIP handles refresh/retry while subscribed.
 * Removing the account also removes its subscriptions before deleting the underlying account. */
DG_API dg_status DG_CALL dg_presence_subscribe(dg_engine *engine, dg_account_id account,
                                               const char *destination, dg_presence_id *out_id);
/* Stops monitoring and emits a terminal UNKNOWN. Unknown id => NOT_FOUND. Already queued events
 * may still arrive: consumers must ignore IDs they no longer track. Local retirement succeeds even
 * if wire unsubscribe fails; the core retries native cleanup privately (still counted in the cap).
 * Removing an account with cleanup pending returns DG_ERR_SIP; retry after cleanup completes.
 * Shutdown detaches callbacks and destroys all remaining subscriptions. */
DG_API dg_status DG_CALL dg_presence_unsubscribe(dg_engine *engine, dg_presence_id subscription);

/* ---- calls ------------------------------------------------------------ */

/* Multiple calls and audio focus (identical on every platform):
 * - An engine has at most DG_MAX_CALLS live calls (any direction, all accounts).
 *   dg_call_make beyond that returns DG_ERR_LIMIT; an incoming call beyond it
 *   is rejected with 486 Busy Here and never reported.
 * - At most one call, the "focused" call, is connected to the sound device
 *   (speaker and, unless muted, microphone). The focus moves only by user
 *   action: dg_call_answer, dg_call_set_hold(call, 0), and a call placed with
 *   dg_call_make when its media starts (early media, e.g. 183 with SDP,
 *   included) or when it is answered. Dialling alone and a merely ringing
 *   incoming call (call waiting: INCOMING is reported, 180 is sent) never
 *   take the focus.
 * - When the focus moves, every other call leaves the sound device first, and
 *   every other ACTIVE call whose media flows is put on local hold
 *   automatically (re-INVITE sendonly), reported as usual through
 *   DG_EVENT_CALL_MEDIA LOCAL_HOLD. An answered incoming call that is still
 *   waiting for its ACK is held as soon as it is ACTIVE.
 * - If an automatic hold is rejected or cannot be sent (e.g. 488/491), that
 *   call stays ACTIVE with its negotiated media state (ACTIVE, not
 *   LOCAL_HOLD) but is not connected to the sound device: its party hears
 *   silence. dg_call_set_hold(call, 1) sends a new hold request;
 *   dg_call_set_hold(call, 0) makes it the focused call.
 * - Ending the focused call resumes nothing; the user picks the next call.
 * - Mute is per call and survives focus changes; DTMF goes to the call given
 *   by id (DG_ERR_INVALID_STATE unless its media is ACTIVE), focus or not. */

/* `destination` is a SIP URI ("sip:bob@example.com") or a bare number/user,
 * which is completed with the account's domain. Calls on a TCP/TLS account
 * always use that account's transport (a URI that explicitly asks for another
 * one is refused, never sent in clear). Events for the new call id may be
 * delivered before this function returns. Allowed while other calls exist;
 * see the audio focus rules above for when the new call takes the focus. */
DG_API dg_status DG_CALL dg_call_make(dg_engine *engine, dg_account_id account,
                                      const char *destination, dg_call_id *out_id);
/* Answers an unanswered incoming call (DG_ERR_INVALID_STATE otherwise). The
 * call takes the audio focus: other ACTIVE calls are put on hold. */
DG_API dg_status DG_CALL dg_call_answer(dg_engine *engine, dg_call_id call);
/* Ends or rejects a call. sip_status 0 => sensible default (486/603 for
 * unanswered incoming, normal clearing otherwise). Ending the focused call
 * does not resume any held call. */
DG_API dg_status DG_CALL dg_call_hangup(dg_engine *engine, dg_call_id call, int32_t sip_status);
/* ACTIVE calls only (DG_ERR_INVALID_STATE otherwise). hold = 1: local hold
 * (re-INVITE sendonly); a no-op if the media is already LOCAL_HOLD. hold = 0:
 * resume (re-INVITE sendrecv if the media is LOCAL_HOLD) and take the audio
 * focus, which puts the other ACTIVE calls on hold. The outcome is reported
 * by DG_EVENT_CALL_MEDIA; a rejected request leaves the media as it was. */
DG_API dg_status DG_CALL dg_call_set_hold(dg_engine *engine, dg_call_id call, int32_t hold);
/* Per call: stops sending the microphone to this call only. */
DG_API dg_status DG_CALL dg_call_set_mute(dg_engine *engine, dg_call_id call, int32_t mute);
/* digits: [0-9*#A-D]+, sent as RFC 4733 telephone-events. */
DG_API dg_status DG_CALL dg_call_send_dtmf(dg_engine *engine, dg_call_id call, const char *digits);
DG_API dg_status DG_CALL dg_call_get_stats(dg_engine *engine, dg_call_id call, dg_call_stats *out_stats);
/* Instantaneous audio levels of a call, for a level meter. Both are 0.0..1.0
 * and logarithmic, not linear: the conference bridge's signal level (the mean
 * absolute sample of the last frame, mu-law companded, 0..127) / 127. Ordinary
 * speech reads roughly 0.4 to 0.7 and line hiss below about 0.15:
 * `out_remote_level` is what the remote party sends us (decoded RTP), and
 * `out_local_level` is what we send them (after mute and call routing). Either
 * pointer may be NULL, but not both (DG_ERR_INVALID_ARG). Both are set to 0.0
 * and DG_OK is returned for a call that exists but has no flowing media (not
 * answered yet, media not ACTIVE: on hold either way, or in error). Unknown
 * call id: DG_ERR_NOT_FOUND. Meant to be polled (about 30 Hz is fine): it reads
 * two counters, allocates nothing and logs nothing, but like every call it runs
 * on the engine thread, so it waits behind other work queued there. */
DG_API dg_status DG_CALL dg_call_get_audio_level(dg_engine *engine, dg_call_id call,
                                                 float *out_remote_level, float *out_local_level);

/* ---- call recording ----------------------------------------------------- */

/* Start recording a call's mixed audio (remote audio plus focused, unmuted local
 * microphone) to a mono 16-bit PCM WAV file at `output_path`. `output_path` must be
 * a non-empty ".wav" path without control characters or directory traversal (".."),
 * whose parent directory exists and has sufficient free disk space. The call must be
 * ACTIVE (DG_ERR_INVALID_STATE otherwise) and not already recording (DG_ERR_ALREADY_EXISTS).
 * Emits DG_EVENT_CALL_RECORDING with DG_RECORDING_ACTIVE on success. */
DG_API dg_status DG_CALL dg_call_start_recording(dg_engine *engine, dg_call_id call,
                                                 const char *output_path);
/* Stop an active recording on `call`, finalize the WAV RIFF header, and emit
 * DG_EVENT_CALL_RECORDING with DG_RECORDING_STOPPED and the recorded duration.
 * Returns DG_ERR_INVALID_STATE if the call is not currently recording. */
DG_API dg_status DG_CALL dg_call_stop_recording(dg_engine *engine, dg_call_id call);
/* Query the current recording state of `call`. `out_state` is required;
 * `out_duration_ms` may be NULL. Unknown call id => DG_ERR_NOT_FOUND. */
DG_API dg_status DG_CALL dg_call_get_recording_state(dg_engine *engine, dg_call_id call,
                                                     dg_recording_state *out_state,
                                                     uint32_t *out_duration_ms);

/* ---- call transfer ------------------------------------------------------ */

/* Blind (unattended) transfer: asks the peer of `call` (the transferee) to call
 * `destination` (RFC 3515 REFER with Refer-To: <uri>). Only the transferor role is
 * implemented: an incoming REFER or INVITE with Replaces is still declined (603).
 *
 * `destination`: exactly the rules of dg_call_make (sip:/sips: URI without URI
 * headers, or a bare user completed with the call's account domain and transport);
 * DG_ERR_INVALID_ARG otherwise, and no REFER is sent.
 * State: the call must be ACTIVE, focused or held (DG_ERR_INVALID_STATE otherwise),
 * with no transfer of it in progress (DG_ERR_INVALID_STATE; allowed again after
 * DG_TRANSFER_FAILED). The call is transferred as it is: the core does not hold it
 * first (hold it with dg_call_set_hold beforehand if the peer should not hear the
 * hand-over; both work).
 *
 * DG_OK: the REFER was sent and DG_TRANSFER_REQUESTED is queued (it may be
 * delivered before this function returns). Progress follows as
 * DG_EVENT_CALL_TRANSFER events (see dg_transfer_state). Outcomes:
 *  - SUCCEEDED: our leg ends. Some servers send BYE after the final NOTIFY; if
 *    the peer has not done so within about 2 s (Asterisk does not) the core hangs
 *    up itself. Either way DG_CALL_ENDED follows exactly once.
 *  - FAILED: the call stays as it was (still ACTIVE, held or not, focus unchanged),
 *    so the user can resume it or try again. Also reported when no final status
 *    arrives within 90 s (the subscription is then dropped locally).
 *  - Our call ends before a final status (either side hangs up, account removed,
 *    engine destroyed): if the REFER was not accepted yet, FAILED with sip_status 0
 *    is reported right before DG_CALL_ENDED. If it was accepted (ACCEPTED or
 *    PROGRESS reported) the outcome is UNKNOWN -- the transferee proceeds on its
 *    own (RFC 3515) and a peer that hangs up right after accepting is usually
 *    completing the transfer -- so no further transfer event is reported; the
 *    call simply ENDS. Nothing about the transfer follows ENDED.
 *  - A NOTIFY that belongs to an earlier transfer attempt of the same call (or
 *    that omits the Event id after an earlier attempt the peer may have
 *    accepted) is rejected (481) and never reported as this attempt's outcome. */
DG_API dg_status DG_CALL dg_call_transfer(dg_engine *engine, dg_call_id call, const char *destination);

/* Attended transfer: replace the established consultation dialog with `call`
 * using REFER with Require=replaces and an escaped Replaces URI header (RFC
 * 3891). Both calls must be distinct, ACTIVE and belong to the same account;
 * either may be held. Progress and source-call teardown follow dg_call_transfer.
 * A rejected/failed transfer leaves both calls available. The application owns
 * the consultation call and should end it only after a confirmed SUCCEEDED
 * outcome, or let the target end it. Accepted REFER alone is not success. */
DG_API dg_status DG_CALL dg_call_transfer_attended(dg_engine *engine, dg_call_id call, dg_call_id consultation);

/* ---- audio devices ----------------------------------------------------- */

/* Audio device ids are indices into the core's current device list. They are
 * stable only until the next DG_EVENT_AUDIO_DEVICES_CHANGED event (or the next
 * dg_audio_refresh_devices call that changed the list); after that, re-read the
 * list. The core remembers a selection by (name, driver), not by id, and keeps
 * the right device selected across list changes.
 *
 * Behaviour with null_audio = 1: every function below works (the list is the
 * system's real device list, empty when there is none) and a selection is
 * validated and remembered, but no sound device is opened: the null device
 * stays in use and DG_EVENT_AUDIO_STATE is never sent.
 *
 * Sound device opening (null_audio = 0). Enumeration and selection never open
 * a microphone. The core opens the sound device when a call needs it
 * (dg_call_make, dg_call_answer) on its own helper thread, never on the engine
 * thread, so no dg_* function waits for it: opening can take long or block
 * until the user answers the OS microphone-permission prompt (macOS, iOS).
 * Meanwhile, and whenever opening fails, calls proceed normally and their
 * media (RTP) flows; only the local speaker/microphone are missing. Progress is
 * reported as DG_EVENT_AUDIO_STATE (OPENING, then OPEN or FAILED with a reason);
 * once OPEN the focused call is heard. The device is closed about 1 s after the
 * last call ended (CLOSED). Apps should obtain the microphone permission
 * (macOS/iOS AVCaptureDevice / AVAudioApplication, Android RECORD_AUDIO) BEFORE
 * the first call so the prompt does not appear mid-call. If dg_engine_destroy
 * runs while an open is still blocked in the OS, it waits at most 2 s; if the
 * open still has not returned, the engine is destroyed without releasing the
 * SIP/media library (it finishes the open in the background and frees the
 * device), and dg_engine_create fails in this process from then on.
 * With audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED (iOS + CallKit) the
 * device is additionally only opened while the app has declared its audio
 * session active (dg_audio_session_set_active below); until then a call that
 * needs audio reports DG_AUDIO_STATE_WAITING_FOR_SESSION and runs exactly as
 * during a slow open. */
#define DG_AUDIO_DEVICE_DEFAULT (-1) /* "follow the system default" in set/get_devices */

typedef struct dg_audio_device {
    uint32_t struct_size;
    int32_t id;                 /* index, see above */
    int32_t input_channels;     /* > 0 => usable as capture device */
    int32_t output_channels;    /* > 0 => usable as playback device */
    int32_t is_default_input;   /* 1 for the one device used when capture is DEFAULT */
    int32_t is_default_output;  /* 1 for the one device used when playback is DEFAULT */
    char name[128];             /* UTF-8, NUL-terminated; invalid bytes become U+FFFD; truncated on a code-point boundary */
    char driver[32];            /* backend name, e.g. "CoreAudio", "ALSA"; same sanitising */
} dg_audio_device;

/* Number of devices in the core's cached list (taken at engine start and after
 * each dg_audio_refresh_devices). */
DG_API dg_status DG_CALL dg_audio_device_count(dg_engine *engine, uint32_t *out_count);
/* Copies device `index` (0 <= index < count) into *out_device, honouring the
 * caller's out_device->struct_size (at most that many bytes are written;
 * struct_size itself is preserved). DG_ERR_NOT_FOUND when index is out of range. */
DG_API dg_status DG_CALL dg_audio_device_get(dg_engine *engine, uint32_t index, dg_audio_device *out_device);
/* Like get, with the complete UTF-8 device name in a caller-owned buffer. The
 * metadata and full name come from the same cached device. out_name_size is
 * required and receives the required byte count INCLUDING the terminating NUL.
 * capacity = 0 queries that size (out_name may be NULL). Otherwise out_name
 * must be non-NULL; a short buffer returns DG_ERR_LIMIT and the required size,
 * leaving out_device and out_name unchanged. On success, out_device honours
 * struct_size as above; its legacy name[128] remains truncated for ABI compatibility.
 * Re-query/retry if the device list changes between calls. Never opens audio. */
DG_API dg_status DG_CALL dg_audio_device_get_full(dg_engine *engine, uint32_t index, dg_audio_device *out_device,
                                                char *out_name, uint32_t capacity, uint32_t *out_name_size);
/* Selects capture and playback device by id; DG_AUDIO_DEVICE_DEFAULT follows
 * the system default (re-evaluated on refresh). Both ids are validated first
 * and applied together; on failure nothing changes. A capture id must have
 * input_channels > 0 and a playback id output_channels > 0 (DG_ERR_INVALID_ARG
 * otherwise, as for ids below -1); ids >= count are DG_ERR_NOT_FOUND.
 * Applies immediately: while the sound device is open (or opening, or failed)
 * the core closes it and opens the new devices off the engine thread (brief
 * audio gap; DG_EVENT_AUDIO_STATE OPENING, then OPEN or FAILED); the call's
 * conference connections, mute and hold state are unaffected. A failed reopen
 * is reported by that event, not by the return value. The selection lasts for
 * the engine's lifetime. */
DG_API dg_status DG_CALL dg_audio_set_devices(dg_engine *engine, int32_t capture_id, int32_t playback_id);
/* The current selection: a device id, or DG_AUDIO_DEVICE_DEFAULT when following
 * the default. Either out pointer may be NULL. */
DG_API dg_status DG_CALL dg_audio_get_devices(dg_engine *engine, int32_t *out_capture_id, int32_t *out_playback_id);
/* Re-enumerates the system's devices and re-resolves the selection. PJSIP 2.17
 * has no device-change notification on any backend, so apps call this when the
 * OS reports a change (it is cheap and may be called at any time). A selected
 * device that disappeared falls back to DEFAULT. Emits
 * DG_EVENT_AUDIO_DEVICES_CHANGED when the list or the effective devices
 * changed, and not otherwise. While the core is opening the sound device the
 * re-enumeration is deferred until that open has returned (the event follows
 * then); until then count/get return the previous list.
 * iOS: PJSIP has one fixed device ("iPhone IO device") that follows the
 * AVAudioSession route by itself; this call changes nothing there (see
 * dg_audio_session_set_active for route changes that need a restart). */
DG_API dg_status DG_CALL dg_audio_refresh_devices(dg_engine *engine);

/* App-controlled audio session (dg_engine_config.audio_session_mode =
 * DG_AUDIO_SESSION_APP_CONTROLLED; DG_ERR_INVALID_STATE in AUTOMATIC mode). Tells the core
 * whether the app's audio session is active; the session starts inactive.
 *  - active = 1: the core may open the sound device. If a call needs it now
 *    (DG_AUDIO_STATE_WAITING_FOR_SESSION was reported) the open starts at once,
 *    off the engine thread (OPENING, then OPEN or FAILED); otherwise the next
 *    call that needs audio opens it. While a device is open, opening or failed
 *    this is a no-op (a FAILED device is retried by the next dg_call_make /
 *    dg_call_answer or a device change, as in AUTOMATIC mode).
 *  - active = 0: the device is detached from the calls at once and destroyed
 *    off the engine thread (an open still running is discarded when it
 *    returns); calls continue on the core's internal clock -- RTP keeps
 *    flowing, held calls stay held, no SIP message is sent. Reported as
 *    WAITING_FOR_SESSION while a call still needs audio (else CLOSED or nothing).
 *  - Idempotent: repeating the current value does nothing and sends no event.
 *    A restart (interruption ended, media services reset, a route change that
 *    stopped the audio unit) is set_active(0) followed by set_active(1).
 * Never blocks on the device (same guarantee as every dg_* function). Any non-zero
 * `active` counts as 1. With null_audio = 1 the call succeeds but has no effect
 * (nothing is ever opened, no event). iOS call sequence: docs/architecture/mobile-lifecycle.md. */
DG_API dg_status DG_CALL dg_audio_session_set_active(dg_engine *engine, int32_t active);

/* ---- saved accounts (persistence, ADR 0004) ------------------------------ */

/* These functions manage the stored NON-SECRET settings of accounts, nothing else:
 *  - They never create, change or remove a live engine account. At launch an app reads the saved
 *    accounts, fetches each password from the operating system's secure store (Keychain, Credential
 *    Locker, Keystore, libsecret) and calls dg_account_add itself, setting dg_account_config.uuid
 *    to the saved uuid so that call history can refer to it.
 *  - There is deliberately no password (or any other secret) field, and no column for one.
 * All of them need an engine created with dg_engine_config.db_path; otherwise they return
 * DG_ERR_INVALID_STATE. Storage failures (I/O error, full disk, ...) return DG_ERR_STORAGE. */
#define DG_UUID_SIZE 40 /* uuid buffers: 36 characters + NUL, rounded up */
#define DG_MAX_SAVED_ACCOUNTS 64

typedef struct dg_saved_account {
    uint32_t struct_size;
    int32_t transport;                      /* dg_transport */
    int32_t srtp;                           /* dg_srtp_mode */
    int32_t srtp_allow_insecure_signaling;  /* as in dg_account_config */
    uint32_t reg_expiry_sec;                /* 0 => 300 when the account is added; <= 86400 */
    int32_t enabled;                        /* 0/1: the app's own "use this account" flag */
    int32_t sort_order;                     /* list order: ascending, ties by creation time */
    int32_t reserved0;                      /* always 0; keeps the 64-bit fields aligned */
    int64_t created_at;                     /* unix ms; output only (ignored by put) */
    int64_t updated_at;                     /* unix ms; output only (ignored by put) */
    char uuid[DG_UUID_SIZE];                /* see dg_saved_account_put */
    char display_name[128];
    char username[128];
    char domain[256];                       /* "host[:port]" */
    char auth_username[128];                /* "" => username */
    char outbound_proxy[256];               /* "" => none */
} dg_saved_account;

/* Inserts the account, or updates the one with the same uuid (created_at is kept). The input is
 * validated with exactly the rules dg_account_add applies to live accounts (username, domain,
 * auth_username, outbound_proxy and display_name syntax, transport/srtp ranges, the
 * SRTP-needs-TLS rule, reg_expiry_sec) and, because the fields are fixed-size, also the array
 * capacities (display_name, username, auth_username at most 127 bytes; domain, outbound_proxy at
 * most 255): nothing is ever truncated, DG_ERR_INVALID_ARG otherwise. Strings are stored verbatim
 * as data (bound parameters).
 * uuid: "" => the core generates a random RFC 4122 version 4 uuid; otherwise 8-4-4-4-12 hex digits,
 * any case, stored and returned in lower case. out_uuid (NULL allowed) receives the stored uuid and
 * must have room for DG_UUID_SIZE bytes. DG_ERR_LIMIT beyond DG_MAX_SAVED_ACCOUNTS. */
DG_API dg_status DG_CALL dg_saved_account_put(dg_engine *engine, const dg_saved_account *account,
                                              char *out_uuid);
DG_API dg_status DG_CALL dg_saved_account_count(dg_engine *engine, uint32_t *out_count);
/* Copies the account at `index` (0 <= index < count) of the list ordered by (sort_order,
 * created_at, insertion), honouring out_account->struct_size like dg_audio_device_get.
 * DG_ERR_NOT_FOUND when out of range. The list can change between calls: re-read the count. */
DG_API dg_status DG_CALL dg_saved_account_get(dg_engine *engine, uint32_t index, dg_saved_account *out_account);
/* DG_ERR_NOT_FOUND for an unknown uuid; invalid syntax => DG_ERR_INVALID_ARG. History rows of the
 * account keep their account_uuid and label. */
DG_API dg_status DG_CALL dg_saved_account_delete(dg_engine *engine, const char *uuid);

/* ---- call history (persistence, ADR 0004) --------------------------------- */

/* With persistence enabled the core records ONE row for every call when it ENDS (any direction and
 * outcome, including calls that never connected) by observing the call events; the app does
 * nothing. Persistence disabled: nothing is recorded and the functions below return
 * DG_ERR_INVALID_STATE. At most DG_HISTORY_MAX_ROWS rows are kept: an insert beyond that deletes
 * the oldest rows in the same transaction. Text fields come from remote peers: they are stored as
 * data, stripped of control characters, and truncated on a code-point boundary to the field size.
 * Text that is valid UTF-8 is kept as is; text that is not (some PBXes send "Eug\xE8ne" in
 * ISO-8859-1) is decoded as Windows-1252 as a whole and stored as UTF-8 ("Eug\xC3\xA8ne"; the five bytes
 * CP1252 leaves undefined become U+FFFD). Rows stored by earlier versions keep any U+FFFD. The same
 * rule applies to the remote party (display name) and the reason text of call events. No credentials, SIP messages or media are stored. */
#define DG_HISTORY_MAX_ROWS 5000

typedef struct dg_history_entry {
    uint32_t struct_size;
    int32_t direction;       /* dg_call_direction */
    int32_t answered;        /* 1 when the call became ACTIVE (a conversation took place) */
    /* 1 for an INCOMING call that was never answered and that the user did not decline. The core
     * cannot see the user's decision directly: an unanswered incoming call that ends with 480,
     * 486, 600 or 603 is taken as "declined" (missed = 0), any other end status (typically 487
     * Request Terminated after the caller's CANCEL, or 408/503 failures) as "missed". Limits:
     * destroying the engine or removing the account while a call rings is reported as declined
     * (603), and a user who hangs up with a custom status outside that list is reported as
     * missed. A call answered by the user that fails before ACTIVE is neither answered nor missed. */
    int32_t missed;
    int32_t srtp;            /* 1 when the media was SRTP-protected */
    int32_t end_sip_status;  /* last SIP status of the call, 0 if none (e.g. 200, 487, 603) */
    int64_t id;              /* row id: increasing, never reused; use with dg_history_delete */
    int64_t started_at;      /* unix ms: the call was created (dialled / INVITE received) */
    int64_t answered_at;     /* unix ms: the call became ACTIVE; 0 if it never did */
    int64_t ended_at;        /* unix ms */
    int64_t duration_ms;     /* talk time, ACTIVE to ended; 0 if never answered */
    char remote_uri[256];    /* e.g. "sip:600@host": no display name, no header parameters */
    char remote_display[128];/* display name of the remote party, "" if none */
    char account_uuid[DG_UUID_SIZE]; /* dg_account_config.uuid of the live account, "" if none */
    char account_label[256]; /* "user@domain" of the live account at call time */
    char end_reason[128];    /* SIP reason text or local error text, "" if none */
    char codec[32];          /* last negotiated codec, "" if none, e.g. "opus/48000" */
    int32_t recording_status;       /* dg_recording_state (0 = none, 2 = stopped, 3 = failed); offset 904 */
    int32_t reserved0;              /* always 0; aligns recording_duration_ms to 8 bytes; offset 908 */
    int64_t recording_duration_ms;  /* finalized recording duration in ms, 0 if none; offset 912 */
    char recording_path[512];       /* path to local WAV file on disk, "" if none; offset 920, size 1432 */
} dg_history_entry;

/* Number of rows (<= DG_HISTORY_MAX_ROWS). */
DG_API dg_status DG_CALL dg_history_count(dg_engine *engine, uint32_t *out_count);
/* Copies the row at `offset`, counted from the NEWEST row (0 = most recent), honouring
 * out_entry->struct_size. DG_ERR_NOT_FOUND when offset >= count. Paged by offset: one query
 * "ORDER BY id DESC LIMIT 1 OFFSET ?" on the primary key per call, so the cost grows with the
 * offset but is bounded by DG_HISTORY_MAX_ROWS index steps, and never more than one row is
 * loaded. New calls shift the offsets: re-read after DG_EVENT_HISTORY_CHANGED. */
DG_API dg_status DG_CALL dg_history_get(dg_engine *engine, uint32_t offset, dg_history_entry *out_entry);
/* Copies up to `capacity` rows starting at `offset`, counted from the NEWEST row (0 = most
 * recent), into `out_entries` spaced by `entry_stride` bytes, honouring each slot's
 * `struct_size` (preserved on output). Writes the number of rows copied to `*out_count` (0 when
 * `offset >= count` or `capacity == 0`, still returning DG_OK). Runs in one engine-thread call
 * and one SQLite query "ORDER BY id DESC LIMIT ? OFFSET ?". Rejects null `out_count`, null
 * `out_entries` when `capacity > 0`, `entry_stride < sizeof(uint32_t)`, or any slot with
 * `struct_size < sizeof(uint32_t)` or `struct_size > entry_stride` with DG_ERR_INVALID_ARG. */
DG_API dg_status DG_CALL dg_history_list(dg_engine *engine, uint32_t offset, uint32_t capacity,
                                         dg_history_entry *out_entries, uint32_t entry_stride,
                                         uint32_t *out_count);
/* Deletes one row by id (DG_ERR_NOT_FOUND if there is none). The data is overwritten in the
 * database file (secure_delete) and the write-ahead log is checkpointed and truncated. Emits
 * DG_EVENT_HISTORY_CHANGED. */
DG_API dg_status DG_CALL dg_history_delete(dg_engine *engine, int64_t id);
/* Deletes every row with the same file hygiene. Emits DG_EVENT_HISTORY_CHANGED once when at least
 * one row was deleted. */
DG_API dg_status DG_CALL dg_history_clear(dg_engine *engine);

/* Optional global own-presence policy. Existing applications retain their original presence
 * behaviour until this function is called. Available/Busy/Away remain online; DoNotDisturb
 * advertises RPID busy with a DND note and rejects NEW incoming calls with 486 before a call
 * event is emitted. Existing calls and outgoing calls are unaffected. */
typedef enum dg_availability {
    DG_AVAILABILITY_AVAILABLE = 0,
    DG_AVAILABILITY_BUSY = 1,
    DG_AVAILABILITY_AWAY = 2,
    DG_AVAILABILITY_DO_NOT_DISTURB = 3
} dg_availability;
/* Applies to existing and future accounts. Set before adding/registering accounts to restore
 * DND without an incoming-call race. Enables SIP presence publication (PUBLISH) on opt-in;
 * subscribers receive PIDF/RPID NOTIFY using PJSUA's default subscription handling.
 * Returns after local configuration is accepted, not after server acknowledgement. PUBLISH
 * support/authorization is server-dependent. A synchronous failure leaves the global policy
 * unchanged and restores previous local account presence on a best-effort basis. */
DG_API dg_status DG_CALL dg_engine_set_availability(dg_engine *engine, dg_availability availability);

#ifdef __cplusplus
}
#endif
#endif /* DRINGG_DRINGG_H */
