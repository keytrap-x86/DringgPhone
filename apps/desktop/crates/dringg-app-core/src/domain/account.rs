use super::*;

/// Account configuration handed to the engine. The password is NOT part of it: it is passed separately and
/// transiently to `EngineClient::add_account` and exists nowhere in state.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AccountConfiguration {
    pub display_name: Option<String>,
    pub username: String,
    /// "host[:port]".
    pub domain: String,
    pub auth_username: Option<String>,
    pub outbound_proxy: Option<String>,
    pub transport: Transport,
    pub srtp: SrtpMode,
    /// 0 = the core default.
    pub registration_expiry_seconds: u32,
    pub register_on_add: bool,
    /// SDES keys travel in clear over non-TLS signalling when true. Leave false.
    pub srtp_allow_insecure_signaling: bool,
    /// Links the live account to its saved settings (labels call history rows).
    pub uuid: Option<Uuid>,
}

impl AccountConfiguration {
    pub fn new(username: impl Into<String>, domain: impl Into<String>) -> Self {
        AccountConfiguration {
            display_name: None,
            username: username.into(),
            domain: domain.into(),
            auth_username: None,
            outbound_proxy: None,
            transport: Transport::Udp,
            srtp: SrtpMode::Disabled,
            registration_expiry_seconds: 0,
            register_on_add: true,
            srtp_allow_insecure_signaling: false,
            uuid: None,
        }
    }
}

/// Stored, non-secret settings of an account as the core's database keeps them (`dg_saved_account`).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SavedAccount {
    /// `None` when saving a new account (the core generates one); always set on values read back.
    pub uuid: Option<Uuid>,
    pub display_name: Option<String>,
    pub username: String,
    pub domain: String,
    pub auth_username: Option<String>,
    pub outbound_proxy: Option<String>,
    pub transport: Transport,
    pub srtp: SrtpMode,
    pub srtp_allow_insecure_signaling: bool,
    pub registration_expiry: u32,
    pub enabled: bool,
    pub sort_order: i32,
    pub created_at: Option<Timestamp>,
    pub updated_at: Option<Timestamp>,
}

impl SavedAccount {
    pub fn new(username: impl Into<String>, domain: impl Into<String>) -> Self {
        SavedAccount {
            uuid: None,
            display_name: None,
            username: username.into(),
            domain: domain.into(),
            auth_username: None,
            outbound_proxy: None,
            transport: Transport::Udp,
            srtp: SrtpMode::Disabled,
            srtp_allow_insecure_signaling: false,
            registration_expiry: 0,
            enabled: true,
            sort_order: 0,
            created_at: None,
            updated_at: None,
        }
    }
}

/// Whether the core database (saved accounts, call history) is in use.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum PersistenceStatus {
    /// The engine has not been created yet.
    Unknown,
    /// No database path was configured: nothing is stored or recorded.
    Disabled,
    Enabled { path: String },
    /// The database could not be opened; the engine runs WITHOUT persistence and the file is untouched.
    Unavailable { path: String, reason: String },
}

impl PersistenceStatus {
    pub fn is_enabled(&self) -> bool {
        matches!(self, PersistenceStatus::Enabled { .. })
    }
}

/// Signalling-security capability of the running engine. TLS is only ever available with verification on.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum TlsStatus {
    Unknown,
    Available,
    /// The engine runs without TLS; `reason` is the core's message, never a verification bypass.
    Unavailable { reason: String },
}

impl TlsStatus {
    pub fn is_available(&self) -> bool {
        matches!(self, TlsStatus::Available)
    }
}
