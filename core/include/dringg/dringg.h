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
 *    return its dg_status. They never block on network round-trips; network
 *    outcomes arrive later as events.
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
typedef int32_t dg_call_id;         /* > 0 when valid, never reused within an engine lifetime */
/* At most 4 simultaneous calls per engine: dg_call_make returns DG_ERR_LIMIT and
 * further incoming calls are rejected with 486 Busy Here. */
#define DG_MAX_CALLS 4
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
    DG_ERR_LIMIT = 9,    /* max accounts / max calls reached */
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
    DG_EVENT_CALL_STATE = 2,   /* account_id, call_id, call_state, direction, remote_uri, sip_status, reason */
    DG_EVENT_CALL_MEDIA = 3,   /* call_id, media_state, srtp_active, codec */
    DG_EVENT_DTMF = 4          /* call_id, dtmf_digit */
} dg_event_type;

/*
 * Event payload. Pointers are valid only for the duration of the callback.
 * Fields not listed for an event type are zero/NULL.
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
    const char *remote_uri;   /* call events */
    const char *reason;       /* human-readable SIP reason / error text */
    const char *codec;        /* "<name>/<clock rate>[/<channels if > 1>]", e.g. "opus/48000", "PCMA/8000" */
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
    /* Local listening ports; 0 => ephemeral. UDP and TCP are always created. */
    uint16_t udp_port;
    uint16_t tcp_port;
    uint16_t tls_port;
    int32_t enable_tls;         /* create a TLS transport */
    const char *tls_ca_file;    /* PEM file of trust anchors ("BEGIN CERTIFICATE" blocks; other PEM
                                 * types are ignored), read once at engine creation. How it combines
                                 * with the operating system's trust store: see tls_trust_mode.
                                 * Given but unreadable / without a certificate => DG_ERR_INVALID_ARG
                                 * (checked when enable_tls = 1 and verification is on). */
    const char *stun_server;    /* "host[:port]" or NULL */
    int32_t null_audio;         /* 1 => no sound device (tests, headless) */
    /* TLS server certificates are verified (chain + host name) by default.
     * 1 disables verification for ALL TLS connections of this engine; apps
     * must surface this state prominently. PJSIP verifies per transport, so
     * this cannot be a per-account option. */
    int32_t tls_insecure_skip_verify;
    /* Trust anchors for TLS server verification (enum dg_tls_trust; 0 for callers built against an
     * older, smaller struct). Read at engine creation only when enable_tls = 1 and verification is on. */
    int32_t tls_trust_mode;
    /* DNS servers for the asynchronous SIP resolver (RFC 3263 SRV, then A/AAAA; no NAPTR):
     * 1..4 comma-separated IP literals with optional port, e.g. "192.0.2.53,[2001:db8::53]:5353".
     * No host names, no whitespace, no 0.0.0.0 / [::]; anything else => DG_ERR_INVALID_ARG.
     * NULL => the core reads the system resolvers itself where it can (macOS and Linux:
     * /etc/resolv.conf; NOT Windows, Android, iOS) and re-reads them on
     * dg_engine_handle_network_change. If no server is known, a WARN is logged and PJSIP falls back
     * to a BLOCKING getaddrinfo() on the engine thread (every API call can then stall for the
     * duration of a DNS lookup, and SRV records are not used). Android and iOS apps must pass the
     * active network's DNS servers here; an explicit list is kept as-is across network changes
     * (re-create the engine to change it). */
    const char *dns_servers;
} dg_engine_config;

/* dg_engine_config.tls_trust_mode */
typedef enum dg_tls_trust {
    /* The operating system's trust store, plus the certificates of tls_ca_file if given
     * (additional anchors, e.g. a private CA).
     *  - macOS: system roots and the user/admin/system Keychain trust settings for SSL (an explicit
     *    "Never Trust" removes a root; a user/admin "Always Trust" adds one, unless it is
     *    restricted to a host name or key usage). NOT honoured: Apple-specific root policies outside
     *    trust settings (date-constrained distrust, Certificate Transparency) and anchors that a
     *    configuration profile installs without trust settings.
     *  - Linux: $SSL_CERT_FILE / $SSL_CERT_DIR, else the distribution bundle
     *    (/etc/ssl/certs/ca-certificates.crt, /etc/pki/tls/certs/ca-bundle.crt, ...), else the
     *    /etc/ssl/certs directory. Read once, at engine creation.
     *  - Windows, Android, iOS: not implemented; dg_engine_create with enable_tls = 1 returns
     *    DG_ERR_INVALID_STATE (use DG_TLS_TRUST_FILE_ONLY).
     * If no system anchor can be loaded and tls_ca_file is NULL, dg_engine_create with
     * enable_tls = 1 fails (DG_ERR_INVALID_STATE) instead of creating a TLS transport that can
     * never verify. Revocation (OCSP/CRL) is not checked in any mode. */
    DG_TLS_TRUST_SYSTEM = 0,
    /* Only the certificates of tls_ca_file (then required: NULL => DG_ERR_INVALID_ARG). */
    DG_TLS_TRUST_FILE_ONLY = 1
} dg_tls_trust;

typedef struct dg_account_config {
    uint32_t struct_size;
    const char *display_name;   /* optional */
    const char *username;       /* required: user part of the AOR */
    const char *domain;         /* required: host part of the AOR, "host[:port]" */
    const char *auth_username;  /* NULL => username */
    const char *password;       /* optional; held in memory only, wiped on removal */
    const char *outbound_proxy; /* optional "host[:port]" */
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
 * Wi-Fi <-> cellular). Triggers transport restart and re-registration. With
 * dns_servers = NULL the system resolvers are re-read first (see dns_servers). */
DG_API dg_status DG_CALL dg_engine_handle_network_change(dg_engine *engine);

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
DG_API dg_status DG_CALL dg_account_set_registered(dg_engine *engine, dg_account_id id, int32_t registered);

/* ---- calls ------------------------------------------------------------ */

/* `destination` is a SIP URI ("sip:bob@example.com") or a bare number/user,
 * which is completed with the account's domain. Calls on a TCP/TLS account
 * always use that account's transport (a URI that explicitly asks for another
 * one is refused, never sent in clear). Events for the new call id may be
 * delivered before this function returns. */
DG_API dg_status DG_CALL dg_call_make(dg_engine *engine, dg_account_id account,
                                      const char *destination, dg_call_id *out_id);
DG_API dg_status DG_CALL dg_call_answer(dg_engine *engine, dg_call_id call);
/* Ends or rejects a call. sip_status 0 => sensible default (486/603 for
 * unanswered incoming, normal clearing otherwise). */
DG_API dg_status DG_CALL dg_call_hangup(dg_engine *engine, dg_call_id call, int32_t sip_status);
DG_API dg_status DG_CALL dg_call_set_hold(dg_engine *engine, dg_call_id call, int32_t hold);
DG_API dg_status DG_CALL dg_call_set_mute(dg_engine *engine, dg_call_id call, int32_t mute);
/* digits: [0-9*#A-D]+, sent as RFC 4733 telephone-events. */
DG_API dg_status DG_CALL dg_call_send_dtmf(dg_engine *engine, dg_call_id call, const char *digits);
DG_API dg_status DG_CALL dg_call_get_stats(dg_engine *engine, dg_call_id call, dg_call_stats *out_stats);

#ifdef __cplusplus
}
#endif
#endif /* DRINGG_DRINGG_H */
