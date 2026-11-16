//! Value types: ids, tolerant enums, configuration, statistics.

use std::{fmt, path::PathBuf};

use dringg_sys::*;

/// Declares a tolerant mirror of a C enum: every named value, plus `Unknown(raw)` for a
/// value from a newer core (decoded, never a panic; `raw()` round-trips it).
macro_rules! tolerant_enum {
    ($(#[$meta:meta])* $name:ident { $($(#[$vmeta:meta])* $variant:ident = $c:path),* $(,)? }) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
        pub enum $name {
            $($(#[$vmeta])* $variant,)*
            /// A value this binding does not know (newer core).
            Unknown(i32),
        }
        impl $name {
            /// Decodes the raw C value; unnamed values become `Unknown`.
            pub fn from_raw(v: i32) -> Self {
                match v {
                    $(x if x == $c => Self::$variant,)*
                    v => Self::Unknown(v),
                }
            }
            /// The raw C value (`Unknown` round-trips).
            pub fn raw(self) -> i32 {
                match self {
                    $(Self::$variant => $c,)*
                    Self::Unknown(v) => v,
                }
            }
        }
    };
}

tolerant_enum!(
    /// Global own SIP presence. DoNotDisturb also rejects new incoming calls locally with 486.
    Availability {
        Available = DG_AVAILABILITY_AVAILABLE,
        Busy = DG_AVAILABILITY_BUSY,
        Away = DG_AVAILABILITY_AWAY,
        DoNotDisturb = DG_AVAILABILITY_DO_NOT_DISTURB,
    }
);

/// Core account id (`dg_account_id`, > 0 when valid).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct AccountId(pub i32);
/// Core call id (`dg_call_id`, > 0, never reused within an engine lifetime).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct CallId(pub i32);

/// A remote-presence subscription; never reused within one engine.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct PresenceId(pub i32);
pub const MAX_PRESENCE_SUBSCRIPTIONS: usize = DG_MAX_PRESENCE_SUBSCRIPTIONS as usize;

/// Server-provided presence. Unknown is not offline; unsupported servers and failed subscriptions stay unknown.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum PresenceState { Unknown, Available, Busy, Away, Offline, Other(i32) }
impl PresenceState {
    pub fn from_raw(raw: i32) -> Self {
        match raw {
            DG_PRESENCE_UNKNOWN => Self::Unknown,
            DG_PRESENCE_AVAILABLE => Self::Available,
            DG_PRESENCE_BUSY => Self::Busy,
            DG_PRESENCE_AWAY => Self::Away,
            DG_PRESENCE_OFFLINE => Self::Offline,
            raw => Self::Other(raw),
        }
    }
    pub fn raw(self) -> i32 {
        match self {
            Self::Unknown => DG_PRESENCE_UNKNOWN, Self::Available => DG_PRESENCE_AVAILABLE,
            Self::Busy => DG_PRESENCE_BUSY, Self::Away => DG_PRESENCE_AWAY,
            Self::Offline => DG_PRESENCE_OFFLINE, Self::Other(raw) => raw,
        }
    }
}

/// At most this many simultaneous calls per engine (`DG_MAX_CALLS`); `make_call` beyond it
/// is `ErrorCode::Limit`, further incoming calls are rejected with 486.
pub const MAX_CALLS: usize = DG_MAX_CALLS as usize;
/// Saved accounts the core stores (`DG_MAX_SAVED_ACCOUNTS`).
pub const MAX_SAVED_ACCOUNTS: usize = DG_MAX_SAVED_ACCOUNTS as usize;
/// History rows the core keeps (`DG_HISTORY_MAX_ROWS`).
pub const HISTORY_MAX_ROWS: usize = DG_HISTORY_MAX_ROWS as usize;

tolerant_enum! {
    /// Log severity (`dg_log_level`).
    LogLevel {
        Error = DG_LOG_ERROR, Warn = DG_LOG_WARN, Info = DG_LOG_INFO, Debug = DG_LOG_DEBUG,
        Trace = DG_LOG_TRACE,
    }
}

tolerant_enum! {
    /// SIP transport of an account (`dg_transport`).
    Transport { Udp = DG_TRANSPORT_UDP, Tcp = DG_TRANSPORT_TCP, Tls = DG_TRANSPORT_TLS }
}

tolerant_enum! {
    /// Media encryption policy of an account (`dg_srtp_mode`).
    SrtpMode { Disabled = DG_SRTP_DISABLED, Optional = DG_SRTP_OPTIONAL, Mandatory = DG_SRTP_MANDATORY }
}

tolerant_enum! {
    /// Trust anchors for TLS server verification (`dg_tls_trust`).
    TlsTrustMode {
        /// The operating system's trust store (macOS, Linux) plus `tls_ca_file` if given.
        /// NOT implemented on Windows, Android, iOS: engine creation with TLS fails there.
        System = DG_TLS_TRUST_SYSTEM,
        /// Only the certificates of `tls_ca_file` (then required).
        FileOnly = DG_TLS_TRUST_FILE_ONLY,
    }
}

tolerant_enum! {
    /// Registration state (`dg_reg_state`).
    RegistrationState {
        None = DG_REG_NONE, InProgress = DG_REG_IN_PROGRESS, Registered = DG_REG_REGISTERED,
        Failed = DG_REG_FAILED,
    }
}

tolerant_enum! {
    /// Call state (`dg_call_state`).
    CallState {
        Idle = DG_CALL_IDLE, Dialing = DG_CALL_DIALING, Incoming = DG_CALL_INCOMING,
        Ringing = DG_CALL_RINGING, Connecting = DG_CALL_CONNECTING, Active = DG_CALL_ACTIVE,
        /// Terminal: the call id is dead after this event.
        Ended = DG_CALL_ENDED,
    }
}

tolerant_enum! {
    /// Call direction (`dg_call_direction`).
    CallDirection { Outgoing = DG_DIR_OUTGOING, Incoming = DG_DIR_INCOMING }
}

tolerant_enum! {
    /// Media state of a call (`dg_media_state`).
    MediaState {
        None = DG_MEDIA_NONE, Active = DG_MEDIA_ACTIVE, LocalHold = DG_MEDIA_LOCAL_HOLD,
        RemoteHold = DG_MEDIA_REMOTE_HOLD, Error = DG_MEDIA_ERROR,
    }
}

tolerant_enum! {
    /// Progress of a blind transfer we initiated (`dg_transfer_state`).
    TransferState {
        /// Not a transfer event; also what an event from a core without the field decodes to.
        None = DG_TRANSFER_NONE,
        /// REFER sent (`sip_status` 0).
        Requested = DG_TRANSFER_REQUESTED,
        /// REFER answered 2xx (usually 202). Skipped if a NOTIFY overtakes the response.
        Accepted = DG_TRANSFER_ACCEPTED,
        /// NOTIFY with a 1xx sipfrag (`sip_status` 100, 180, ...).
        Progress = DG_TRANSFER_PROGRESS,
        /// NOTIFY with a 2xx sipfrag: the transferee reached the target; the core ends our leg.
        Succeeded = DG_TRANSFER_SUCCEEDED,
        /// `sip_status` is the final status (>= 300), or 0 when none arrived / our call ended
        /// first (`reason` says which). The call is unchanged; a new transfer may be tried.
        Failed = DG_TRANSFER_FAILED,
    }
}

tolerant_enum! {
    /// State of the sound device, from `Event::AudioState` (`dg_audio_state`). Never sent
    /// with `null_audio`.
    AudioState {
        /// Not an audio state event; also what an event from a core without the field decodes to.
        None = DG_AUDIO_STATE_NONE,
        /// The core started opening the device (off the engine thread).
        Opening = DG_AUDIO_STATE_OPENING,
        /// Open: carries the focused call's audio.
        Open = DG_AUDIO_STATE_OPEN,
        /// The open failed (`reason` says why); calls go on without audio.
        Failed = DG_AUDIO_STATE_FAILED,
        /// Closed: no call needs it any more.
        Closed = DG_AUDIO_STATE_CLOSED,
        /// `AudioSessionMode::AppControlled` only: a call needs the device but the app has not
        /// activated its audio session (or has deactivated it); nothing is opened and calls run
        /// without local audio. Not a failure: see [`Engine::set_audio_session_active`](crate::Engine::set_audio_session_active).
        WaitingForSession = DG_AUDIO_STATE_WAITING_FOR_SESSION,
    }
}

tolerant_enum! {
    /// Who decides when the sound device may be opened (`dg_audio_session_mode`).
    AudioSessionMode {
        /// The core opens the device as soon as a call needs it (desktop behaviour; default).
        Automatic = DG_AUDIO_SESSION_AUTOMATIC,
        /// iOS + CallKit: the core opens the device only while the app has declared its audio
        /// session active with [`Engine::set_audio_session_active`](crate::Engine::set_audio_session_active).
        /// Ignored with `null_audio`.
        AppControlled = DG_AUDIO_SESSION_APP_CONTROLLED,
    }
}

/// Call statistics (`dg_call_stats`).
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct CallStats {
    /// Since ACTIVE.
    pub duration_ms: u32,
    pub rx_packets: u64,
    pub tx_packets: u64,
    pub rx_lost: u64,
    /// Mean.
    pub rx_jitter_usec: u32,
    /// Mean, 0 if unknown.
    pub rtt_usec: u32,
}

/// Engine configuration (`dg_engine_config`; the callbacks are `Engine::new`'s arguments).
#[derive(Debug, Clone)]
pub struct EngineConfig {
    /// `None` => the core's `"DringgPhone/<version>"`.
    pub user_agent: Option<String>,
    pub log_level: LogLevel,
    /// Local listening ports; 0 => ephemeral. UDP and TCP are always created.
    pub udp_port: u16,
    pub tcp_port: u16,
    pub tls_port: u16,
    /// Create a TLS transport (needed for accounts with `Transport::Tls`).
    pub enable_tls: bool,
    /// PEM file of trust anchors, read once at engine creation; how it combines with the
    /// system store: `tls_trust_mode`. Given but unreadable => `InvalidArgument`.
    pub tls_ca_file: Option<PathBuf>,
    pub tls_trust_mode: TlsTrustMode,
    /// **Disables TLS certificate verification (chain AND host name) for ALL TLS connections
    /// of the engine**, leaving them open to man-in-the-middle attacks. Debugging only; an
    /// application that exposes it must show the state prominently. Default `false`.
    pub tls_insecure_skip_verify: bool,
    /// `"host[:port]"`.
    pub stun_server: Option<String>,
    /// 1..=4 IP literals with optional port (`"192.0.2.53"`, `"[2001:db8::53]:5353"`); no
    /// host names. Empty => the core reads the system resolvers where it can (macOS, Linux;
    /// NOT Windows, Android, iOS: pass them there, otherwise PJSIP falls back to a BLOCKING
    /// `getaddrinfo()` on the engine thread and SRV records are not used). An explicit list
    /// is kept across network changes. Invalid => `InvalidArgument` (message mentions
    /// `dns_servers`).
    pub dns_servers: Vec<String>,
    /// SQLite database for saved accounts and call history (non-secret data only; mode 0600
    /// on POSIX). `None` or empty => persistence disabled: nothing is recorded and every
    /// saved-account / history call fails with `InvalidState`. `":memory:"` => private
    /// in-memory database. The directory must exist; a corrupt file or a newer schema makes
    /// creation fail with `Storage` and the file is never modified. Use a path that only one
    /// engine/process opens at a time.
    pub db_path: Option<PathBuf>,
    /// `true` => no sound device is ever opened (tests, headless, CI). Device selection still
    /// works but only validates and remembers; `Event::AudioState` is never sent.
    pub null_audio: bool,
    /// Who decides when the sound device is opened. Mobile apps that must activate the OS audio
    /// session themselves (iOS CallKit) use `AppControlled` and drive it with
    /// [`Engine::set_audio_session_active`](crate::Engine::set_audio_session_active); every
    /// other platform keeps `Automatic` (the default). Ignored with `null_audio`.
    pub audio_session_mode: AudioSessionMode,
}

impl Default for EngineConfig {
    fn default() -> Self {
        Self {
            user_agent: None,
            log_level: LogLevel::Info,
            udp_port: 0,
            tcp_port: 0,
            tls_port: 0,
            enable_tls: false,
            tls_ca_file: None,
            tls_trust_mode: TlsTrustMode::System,
            tls_insecure_skip_verify: false,
            stun_server: None,
            dns_servers: Vec::new(),
            db_path: None,
            null_audio: false,
            audio_session_mode: AudioSessionMode::Automatic,
        }
    }
}

/// A live account (`dg_account_config`). Not persisted: see [`SavedAccount`](crate::SavedAccount).
#[derive(Clone)]
pub struct AccountConfig {
    pub display_name: Option<String>,
    /// Required: user part of the AOR.
    pub username: String,
    /// Required: host part of the AOR, `"host[:port]"`.
    pub domain: String,
    /// `None` => `username`.
    pub auth_username: Option<String>,
    /// Copied for the duration of `add_account` and zeroed afterwards; the core keeps its
    /// own copy in memory only. `Debug` redacts it. Storing it is the app's job (OS secret
    /// store).
    pub password: Option<String>,
    /// `"host[:port]"`.
    pub outbound_proxy: Option<String>,
    pub transport: Transport,
    pub srtp: SrtpMode,
    /// SDES keys travel in the SDP, so SRTP needs TLS signalling. With TCP/UDP and `srtp`
    /// not `Disabled`, `add_account` fails with `InvalidArgument` unless this is `true`, in
    /// which case the keys travel in clear text (the core logs a WARN). Ignored with TLS.
    pub srtp_allow_insecure_signaling: bool,
    /// 0 => 300.
    pub registration_expiry_sec: u32,
    /// Start REGISTER immediately.
    pub register_on_add: bool,
    /// The uuid of this account's [`SavedAccount`](crate::SavedAccount) (8-4-4-4-12 hex digits), or `None`. Only
    /// used to label call history rows; the core does not look the account up. Any other
    /// syntax => `InvalidArgument`.
    pub uuid: Option<String>,
    /// PUSH-002: RFC 8599 push parameters added to the Contact of every REGISTER (push
    /// gateway, ADR 0014). `None` => none. Validated by the core (`InvalidArgument` with the
    /// core's message otherwise).
    pub push: Option<PushParams>,
}

/// RFC 8599 push parameters (`dg_account_config.push_*`). The core requires `provider`
/// (1..32 of `[A-Za-z0-9-]`) and `prid` (1..512 of `[A-Za-z0-9._:~-]`); `param` is optional
/// (<= 255 of `[A-Za-z0-9._-]`). Anything else is refused by `add_account`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct PushParams {
    /// `pn-provider`, e.g. `"apns"` or `"fcm"`.
    pub provider: String,
    /// `pn-param`, e.g. `"<TeamID>.<bundle id>.voip"` for APNs VoIP.
    pub param: Option<String>,
    /// `pn-prid`: the device token.
    pub prid: String,
}

impl fmt::Debug for AccountConfig {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("AccountConfig")
            .field("username", &self.username)
            .field("domain", &self.domain)
            .field("password", &self.password.as_ref().map(|_| "<redacted>"))
            .field("transport", &self.transport)
            .field("srtp", &self.srtp)
            .field("uuid", &self.uuid)
            .finish_non_exhaustive()
    }
}

impl AccountConfig {
    pub fn new(username: impl Into<String>, domain: impl Into<String>) -> Self {
        Self {
            display_name: None,
            username: username.into(),
            domain: domain.into(),
            auth_username: None,
            password: None,
            outbound_proxy: None,
            transport: Transport::Udp,
            srtp: SrtpMode::Disabled,
            srtp_allow_insecure_signaling: false,
            registration_expiry_sec: 0,
            register_on_add: true,
            uuid: None,
            push: None,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn enums_decode_tolerantly_and_round_trip() {
        assert_eq!(CallState::from_raw(5), CallState::Active);
        assert_eq!(CallState::from_raw(77), CallState::Unknown(77));
        assert_eq!(CallState::Unknown(77).raw(), 77);
        assert_eq!(TransferState::from_raw(5), TransferState::Failed);
        assert_eq!(AudioState::from_raw(4), AudioState::Closed);
        assert_eq!(AudioState::from_raw(-3), AudioState::Unknown(-3));
        assert_eq!(AudioState::from_raw(5), AudioState::WaitingForSession);
        assert_eq!(AudioState::WaitingForSession.raw(), DG_AUDIO_STATE_WAITING_FOR_SESSION);
        assert_eq!(AudioSessionMode::from_raw(1), AudioSessionMode::AppControlled);
        assert_eq!(AudioSessionMode::from_raw(9), AudioSessionMode::Unknown(9));
        assert_eq!(EngineConfig::default().audio_session_mode, AudioSessionMode::Automatic);
        assert_eq!(Transport::from_raw(2).raw(), 2);
        assert_eq!(LogLevel::from_raw(0), LogLevel::Unknown(0));
        assert_eq!(TlsTrustMode::FileOnly.raw(), DG_TLS_TRUST_FILE_ONLY);
    }

    #[test]
    fn password_is_redacted_in_debug() {
        let mut a = AccountConfig::new("1002", "127.0.0.1");
        a.password = Some("hunter2".into());
        assert!(!format!("{a:?}").contains("hunter2"));
    }
}
