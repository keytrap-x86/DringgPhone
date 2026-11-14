//! Persistence: saved accounts and call history (`dg_saved_account_*`, `dg_history_*`).
//!
//! All of it needs an engine created with `EngineConfig::db_path`; otherwise every call fails
//! with `InvalidState`. Storage failures are `Storage`.

use std::{
    ffi::{c_char, CString},
    time::{Duration, SystemTime, UNIX_EPOCH},
};

use dringg_sys::*;

use crate::{
    engine::Engine,
    error::{check, Error, ErrorCode, Result},
    fixed::{cstring, get_fixed, non_empty, set_fixed},
    types::*,
};

fn time(ms: i64) -> Option<SystemTime> {
    (ms > 0).then(|| UNIX_EPOCH + Duration::from_millis(ms as u64))
}

/// Stored, non-secret settings of an account (`dg_saved_account`). There is deliberately no
/// password. Saving never creates a live account: at launch the app reads these, fetches the
/// password from the OS secret store and calls [`Engine::add_account`] with
/// `AccountConfig::uuid` set to this account's `uuid`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SavedAccount {
    /// `None` when saving a new account (the core generates a version-4 uuid); `Some` on
    /// every value read back (lower case). Otherwise 8-4-4-4-12 hex digits, any case.
    pub uuid: Option<String>,
    pub display_name: Option<String>,
    pub username: String,
    /// `"host[:port]"`.
    pub domain: String,
    /// `None` => `username`.
    pub auth_username: Option<String>,
    pub outbound_proxy: Option<String>,
    pub transport: Transport,
    pub srtp: SrtpMode,
    pub srtp_allow_insecure_signaling: bool,
    /// 0 => 300 when the account is added; at most 86400.
    pub registration_expiry_sec: u32,
    /// The app's own "use this account" flag; the core does not act on it.
    pub enabled: bool,
    /// List order: ascending, ties by creation time.
    pub sort_order: i32,
    /// Output only (ignored when saving).
    pub created_at: Option<SystemTime>,
    /// Output only (ignored when saving).
    pub updated_at: Option<SystemTime>,
}

impl SavedAccount {
    pub fn new(username: impl Into<String>, domain: impl Into<String>) -> Self {
        Self {
            uuid: None,
            display_name: None,
            username: username.into(),
            domain: domain.into(),
            auth_username: None,
            outbound_proxy: None,
            transport: Transport::Udp,
            srtp: SrtpMode::Disabled,
            srtp_allow_insecure_signaling: false,
            registration_expiry_sec: 0,
            enabled: true,
            sort_order: 0,
            created_at: None,
            updated_at: None,
        }
    }

    /// Fills the C struct; `InvalidArgument` if a string does not fit its field (display
    /// name, username, auth username, at most 127 bytes; domain, outbound proxy, at most 255;
    /// uuid at most 39) or contains a NUL. Nothing is truncated.
    pub(crate) fn to_c(&self) -> Result<dg_saved_account> {
        let mut c = dg_saved_account::default();
        c.transport = self.transport.raw();
        c.srtp = self.srtp.raw();
        c.srtp_allow_insecure_signaling = self.srtp_allow_insecure_signaling as i32;
        c.reg_expiry_sec = self.registration_expiry_sec;
        c.enabled = self.enabled as i32;
        c.sort_order = self.sort_order;
        set_fixed(&mut c.uuid, self.uuid.as_deref().unwrap_or(""), "uuid")?;
        set_fixed(&mut c.display_name, self.display_name.as_deref().unwrap_or(""), "display_name")?;
        set_fixed(&mut c.username, &self.username, "username")?;
        set_fixed(&mut c.domain, &self.domain, "domain")?;
        set_fixed(&mut c.auth_username, self.auth_username.as_deref().unwrap_or(""), "auth_username")?;
        set_fixed(&mut c.outbound_proxy, self.outbound_proxy.as_deref().unwrap_or(""), "outbound_proxy")?;
        Ok(c)
    }

    pub(crate) fn from_c(c: &dg_saved_account) -> Self {
        Self {
            uuid: non_empty(get_fixed(&c.uuid)),
            display_name: non_empty(get_fixed(&c.display_name)),
            username: get_fixed(&c.username),
            domain: get_fixed(&c.domain),
            auth_username: non_empty(get_fixed(&c.auth_username)),
            outbound_proxy: non_empty(get_fixed(&c.outbound_proxy)),
            transport: Transport::from_raw(c.transport),
            srtp: SrtpMode::from_raw(c.srtp),
            srtp_allow_insecure_signaling: c.srtp_allow_insecure_signaling != 0,
            registration_expiry_sec: c.reg_expiry_sec,
            enabled: c.enabled != 0,
            sort_order: c.sort_order,
            created_at: time(c.created_at),
            updated_at: time(c.updated_at),
        }
    }
}

/// One row of the call history (`dg_history_entry`), recorded by the core when a call ends.
/// Text fields come from remote peers: the core stores them as data, stripped of control
/// characters; render them as text, never interpret them.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HistoryEntry {
    /// Row id: increasing, never reused; use with [`Engine::delete_history_entry`].
    pub id: i64,
    pub direction: CallDirection,
    /// The call became ACTIVE (a conversation took place).
    pub answered: bool,
    /// An incoming call that was never answered and that the user did not decline. The core
    /// infers "declined" from an end status of 480, 486, 600 or 603; any other end status
    /// (typically 487 after the caller's CANCEL, or 408/503) counts as missed. Destroying the
    /// engine or removing the account while a call rings is reported as declined, and a user
    /// who hangs up with a custom status outside that list as missed.
    pub missed: bool,
    pub srtp: bool,
    /// Last SIP status of the call, 0 if none.
    pub end_sip_status: i32,
    /// The call was created (dialled / INVITE received).
    pub started_at: Option<SystemTime>,
    /// The call became ACTIVE.
    pub answered_at: Option<SystemTime>,
    pub ended_at: Option<SystemTime>,
    /// Talk time (ACTIVE to ended); zero if never answered.
    pub duration: Duration,
    /// e.g. `"sip:600@host"`: no display name, no header parameters.
    pub remote_uri: String,
    pub remote_display: String,
    /// `AccountConfig::uuid` of the live account, `None` if none.
    pub account_uuid: Option<String>,
    /// `"user@domain"` of the live account at call time.
    pub account_label: String,
    /// SIP reason text or local error text, empty if none.
    pub end_reason: String,
    /// Last negotiated codec, empty if none, e.g. `"opus/48000"`.
    pub codec: String,
}

impl HistoryEntry {
    pub(crate) fn from_c(c: &dg_history_entry) -> Self {
        Self {
            id: c.id,
            direction: CallDirection::from_raw(c.direction),
            answered: c.answered != 0,
            missed: c.missed != 0,
            srtp: c.srtp != 0,
            end_sip_status: c.end_sip_status,
            started_at: time(c.started_at),
            answered_at: time(c.answered_at),
            ended_at: time(c.ended_at),
            duration: Duration::from_millis(c.duration_ms.max(0) as u64),
            remote_uri: get_fixed(&c.remote_uri),
            remote_display: get_fixed(&c.remote_display),
            account_uuid: non_empty(get_fixed(&c.account_uuid)),
            account_label: get_fixed(&c.account_label),
            end_reason: get_fixed(&c.end_reason),
            codec: get_fixed(&c.codec),
        }
    }
}

impl Engine {
    /// Inserts the account, or updates the one with the same uuid (creation time is kept),
    /// and returns its uuid (generated when `account.uuid` is `None`). Stores settings only:
    /// never creates or changes a live account, and there is no password.
    ///
    /// Strings that do not fit the core's fixed-size fields are rejected here with
    /// `InvalidArgument` (display name, username, auth username: at most 127 bytes; domain,
    /// outbound proxy: at most 255) and never truncated; the core validates the rest with the
    /// rules of `add_account` (syntax, transport/srtp ranges, SRTP-needs-TLS, expiry). Strings
    /// are stored verbatim as data. `Limit` beyond [`MAX_SAVED_ACCOUNTS`] (64).
    pub fn save_account(&self, account: &SavedAccount) -> Result<String> {
        let c = account.to_c()?;
        let mut out = [0 as c_char; DG_UUID_SIZE];
        self.with(|h| check(unsafe { dg_saved_account_put(h, &c, out.as_mut_ptr()) }))?;
        let uuid = get_fixed(&out);
        if uuid.is_empty() {
            return Err(Error::binding(ErrorCode::Internal, "core returned an empty uuid"));
        }
        Ok(uuid)
    }

    /// All saved accounts ordered by (sort_order, creation time). Tolerates the list changing
    /// while it is read (a not-found mid-way ends the list).
    pub fn saved_accounts(&self) -> Result<Vec<SavedAccount>> {
        let mut count: u32 = 0;
        self.with(|h| check(unsafe { dg_saved_account_count(h, &mut count) }))?;
        let mut out = Vec::with_capacity(count.min(DG_MAX_SAVED_ACCOUNTS as u32) as usize);
        for index in 0..count {
            let mut c = dg_saved_account::default();
            match self.with(|h| check(unsafe { dg_saved_account_get(h, index, &mut c) })) {
                Ok(()) => out.push(SavedAccount::from_c(&c)),
                Err(e) if e.code == ErrorCode::NotFound => break,
                Err(e) => return Err(e),
            }
        }
        Ok(out)
    }

    /// `NotFound` for an unknown uuid; invalid syntax is `InvalidArgument`. History rows of
    /// the account keep their uuid and label.
    pub fn delete_saved_account(&self, uuid: &str) -> Result<()> {
        let u: CString = cstring(uuid, "uuid")?;
        self.with(|h| check(unsafe { dg_saved_account_delete(h, u.as_ptr()) }))
    }

    /// Number of call history rows (at most [`HISTORY_MAX_ROWS`]).
    pub fn history_count(&self) -> Result<usize> {
        let mut count: u32 = 0;
        self.with(|h| check(unsafe { dg_history_count(h, &mut count) }))?;
        Ok(count as usize)
    }

    /// Up to `limit` rows starting `offset` rows from the NEWEST (offset 0 = most recent
    /// call). Paged by offset, one query per row: the cost grows with `offset` (bounded by
    /// 5000 rows). New calls shift offsets: re-read after `Event::HistoryChanged`. Tolerates
    /// the table shrinking while it is read: a not-found ends the page early.
    pub fn history(&self, offset: usize, limit: usize) -> Result<Vec<HistoryEntry>> {
        let mut index = u32::try_from(offset)
            .map_err(|_| Error::invalid_argument("history offset does not fit the ABI (u32)"))?;
        let mut out = Vec::with_capacity(limit.min(256));
        while out.len() < limit {
            let mut c = dg_history_entry::default();
            match self.with(|h| check(unsafe { dg_history_get(h, index, &mut c) })) {
                Ok(()) => out.push(HistoryEntry::from_c(&c)),
                Err(e) if e.code == ErrorCode::NotFound => break,
                Err(e) => return Err(e),
            }
            match index.checked_add(1) {
                Some(i) => index = i,
                None => break,
            }
        }
        Ok(out)
    }

    /// Deletes one row by id (`NotFound` if there is none). The data is overwritten in the
    /// database file and the write-ahead log truncated. Emits `Event::HistoryChanged`.
    pub fn delete_history_entry(&self, id: i64) -> Result<()> {
        self.with(|h| check(unsafe { dg_history_delete(h, id) }))
    }

    /// Deletes every row (same file hygiene); emits `Event::HistoryChanged` once when at
    /// least one row was deleted.
    pub fn clear_history(&self) -> Result<()> {
        self.with(|h| check(unsafe { dg_history_clear(h) }))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn saved_account_round_trips_through_the_c_struct() {
        let mut a = SavedAccount::new("alice", "sip.example.com:5061");
        a.uuid = Some("123e4567-e89b-42d3-a456-426614174000".into());
        a.display_name = Some("Alice ✓".into());
        a.auth_username = Some("alice-auth".into());
        a.outbound_proxy = Some("proxy.example.com".into());
        a.transport = Transport::Tls;
        a.srtp = SrtpMode::Mandatory;
        a.registration_expiry_sec = 600;
        a.enabled = false;
        a.sort_order = -3;
        let c = a.to_c().unwrap();
        assert_eq!(SavedAccount::from_c(&c), a);
        // Unnamed enum values survive.
        let mut c = c;
        c.transport = 9;
        assert_eq!(SavedAccount::from_c(&c).transport, Transport::Unknown(9));
    }

    #[test]
    fn saved_account_limits_are_enforced_not_truncated() {
        let mut a = SavedAccount::new("u".repeat(127), "d".repeat(255));
        assert!(a.to_c().is_ok(), "127 / 255 bytes fit exactly");
        a.username = "u".repeat(128);
        let e = a.to_c().unwrap_err();
        assert_eq!(e.code, ErrorCode::InvalidArgument);
        assert!(e.message.contains("username"), "{e}");
        a.username = "u".into();
        a.domain = "d".repeat(256);
        assert!(a.to_c().unwrap_err().message.contains("domain"));
        a.domain = "d".into();
        a.outbound_proxy = Some("p".repeat(256));
        assert!(a.to_c().unwrap_err().message.contains("outbound_proxy"));
        a.outbound_proxy = None;
        a.display_name = Some("é".repeat(64)); // 128 bytes
        assert!(a.to_c().unwrap_err().message.contains("display_name"));
        a.display_name = Some("é".repeat(63)); // 126 bytes
        assert!(a.to_c().is_ok());
        a.uuid = Some("x".repeat(40));
        assert!(a.to_c().unwrap_err().message.contains("uuid"));
    }

    #[test]
    fn history_entry_decodes_hostile_arrays() {
        let mut c = dg_history_entry::default();
        c.id = 5;
        c.duration_ms = -1; // never panics on nonsense
        // Remote text filling the whole array with no terminator and invalid UTF-8.
        c.remote_uri = [0x61 as c_char; 256];
        c.remote_display[0] = 0xff_u8 as c_char;
        let e = HistoryEntry::from_c(&c);
        assert_eq!(e.remote_uri.len(), 256);
        assert_eq!(e.remote_display, "\u{fffd}");
        assert_eq!(e.duration, Duration::ZERO);
        assert_eq!(e.started_at, None);
        assert_eq!(e.account_uuid, None);
    }
}
