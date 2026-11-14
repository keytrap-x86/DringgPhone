//! Editable state and validation rules of the add/edit account form. Pure value type. Ported from `AccountForm.swift`
//! and the signalling-security text of `StoredAccount.swift`. The core remains the authority on field syntax; only rules
//! the UI must enforce truthfully live here, plus the core's field limits (fixed-size C buffers).

use crate::domain::*;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum Field {
    DisplayName,
    Username,
    Domain,
    AuthUsername,
    OutboundProxy,
    Transport,
    Srtp,
    Expiry,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Problem {
    pub field: Field,
    pub message: String,
}

/// Core limits (`dg_saved_account` buffers hold at most capacity - 1 bytes) and the registration expiry maximum.
pub mod limits {
    pub const DISPLAY_NAME_BYTES: usize = 127;
    pub const USERNAME_BYTES: usize = 127;
    pub const AUTH_USERNAME_BYTES: usize = 127;
    pub const DOMAIN_BYTES: usize = 255;
    pub const OUTBOUND_PROXY_BYTES: usize = 255;
    pub const MAX_EXPIRY_SECONDS: u32 = 86_400;
}

#[derive(Clone, PartialEq, Eq)]
pub struct AccountForm {
    pub display_name: String,
    pub username: String,
    pub domain: String,
    pub auth_username: String,
    pub outbound_proxy: String,
    pub transport: StoredTransport,
    pub srtp: StoredSrtp,
    pub expiry: String,
    pub allow_insecure_srtp: bool,
    pub enabled: bool,
    /// Typed password (form input only, never in `AppState`). Empty on edit means "keep the saved one". Never pre-filled.
    pub password: String,
    pub editing_id: Option<Uuid>,
    pub had_password: bool,
    pub tls_available: bool,
    /// Why TLS cannot be selected (the engine's reason), when `tls_available` is false.
    pub tls_unavailable_reason: Option<String>,
}

impl std::fmt::Debug for AccountForm {
    /// The password never appears in debug output.
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("AccountForm")
            .field("username", &self.username)
            .field("domain", &self.domain)
            .field("transport", &self.transport)
            .field("srtp", &self.srtp)
            .field("password", &if self.password.is_empty() { "<empty>" } else { "<redacted>" })
            .finish_non_exhaustive()
    }
}

impl AccountForm {
    pub const INSECURE_SRTP_WARNING: &'static str =
        "SRTP keys are sent in clear over unencrypted signalling, so anyone on the network path can read them.";

    pub fn new(tls_available: bool, tls_unavailable_reason: Option<String>) -> AccountForm {
        AccountForm {
            display_name: String::new(),
            username: String::new(),
            domain: String::new(),
            auth_username: String::new(),
            outbound_proxy: String::new(),
            transport: StoredTransport::Udp,
            srtp: StoredSrtp::Disabled,
            expiry: String::new(),
            allow_insecure_srtp: false,
            enabled: true,
            password: String::new(),
            editing_id: None,
            had_password: false,
            tls_available,
            tls_unavailable_reason,
        }
    }

    pub fn editing(a: &StoredAccount, tls_available: bool, tls_unavailable_reason: Option<String>) -> AccountForm {
        AccountForm {
            display_name: a.display_name.clone().unwrap_or_default(),
            username: a.username.clone(),
            domain: a.domain.clone(),
            auth_username: a.auth_username.clone().unwrap_or_default(),
            outbound_proxy: a.outbound_proxy.clone().unwrap_or_default(),
            transport: a.transport,
            srtp: a.srtp,
            expiry: if a.registration_expiry_seconds == 0 { String::new() } else { a.registration_expiry_seconds.to_string() },
            allow_insecure_srtp: a.srtp_allow_insecure_signaling,
            enabled: a.enabled,
            password: String::new(),
            editing_id: Some(a.id),
            had_password: a.has_password,
            ..AccountForm::new(tls_available, tls_unavailable_reason)
        }
    }

    /// Shown when TLS cannot be selected. Verification is never switched off as a workaround.
    pub fn tls_unavailable_explanation(&self) -> String {
        let why = self
            .tls_unavailable_reason
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(|s| super::text::sanitize(s, 200))
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| "the phone engine could not enable it.".to_string());
        format!("TLS is unavailable: {why} Certificate verification is never switched off.")
    }

    pub fn is_transport_selectable(&self, t: StoredTransport) -> bool {
        t != StoredTransport::Tls || self.tls_available
    }

    /// SRTP optional/mandatory without TLS needs the explicit opt-in (the core refuses it otherwise). On a TLS account the
    /// SDES keys travel inside the encrypted signalling, so no opt-in exists or is shown.
    pub fn srtp_needs_insecure_opt_in(&self) -> bool {
        self.srtp != StoredSrtp::Disabled && self.transport != StoredTransport::Tls
    }

    pub fn password_placeholder(&self) -> &'static str {
        if self.had_password { "Leave blank to keep the saved password" } else { "Password (optional)" }
    }

    /// nil = invalid. Blank = 0 (core default).
    fn parsed_expiry(&self) -> Option<u32> {
        let t = self.expiry.trim();
        if t.is_empty() {
            return Some(0);
        }
        t.parse::<u32>().ok().filter(|v| *v <= limits::MAX_EXPIRY_SECONDS)
    }

    pub fn problems(&self) -> Vec<Problem> {
        let mut p = Vec::new();
        let mut add = |field, message: &str| p.push(Problem { field, message: message.to_string() });
        if self.username.trim().is_empty() {
            add(Field::Username, "Enter the user name.");
        }
        if self.domain.trim().is_empty() {
            add(Field::Domain, "Enter the server (domain).");
        }
        let too_long = |s: &str, max: usize| s.trim().len() > max;
        let bad_chars = |s: &str| s.chars().any(|c| c.is_control() && !matches!(c, '\t'));
        for (field, s, max, name) in [
            (Field::DisplayName, &self.display_name, limits::DISPLAY_NAME_BYTES, "The name"),
            (Field::Username, &self.username, limits::USERNAME_BYTES, "The user name"),
            (Field::AuthUsername, &self.auth_username, limits::AUTH_USERNAME_BYTES, "The authentication name"),
            (Field::Domain, &self.domain, limits::DOMAIN_BYTES, "The server"),
            (Field::OutboundProxy, &self.outbound_proxy, limits::OUTBOUND_PROXY_BYTES, "The proxy"),
        ] {
            if too_long(s, max) {
                add(field, &format!("{name} is too long (at most {max} bytes)."));
            } else if bad_chars(s) {
                add(field, &format!("{name} must not contain control characters."));
            }
        }
        if self.transport == StoredTransport::Tls && !self.tls_available {
            add(Field::Transport, &self.tls_unavailable_explanation());
        }
        if self.srtp_needs_insecure_opt_in() && !self.allow_insecure_srtp {
            add(Field::Srtp, "SRTP without TLS needs \u{201C}Allow SRTP keys over unencrypted signalling\u{201D}, or set SRTP to Off.");
        }
        if self.parsed_expiry().is_none() {
            let m = format!("Enter a whole number of seconds (at most {}), or leave blank for the default.", limits::MAX_EXPIRY_SECONDS);
            add(Field::Expiry, &m);
        }
        p
    }

    pub fn problem(&self, f: Field) -> Option<String> {
        self.problems().into_iter().find(|p| p.field == f).map(|p| p.message)
    }
    pub fn can_save(&self) -> bool {
        self.problems().is_empty()
    }
    /// The first reason Save is disabled, for a hint next to the button.
    pub fn save_blocked_reason(&self) -> Option<String> {
        self.problems().into_iter().next().map(|p| p.message)
    }

    /// Settings to persist/hand to the core. Strings are trimmed; the core validates the rest. `new_id` is used when this
    /// form does not edit an existing account (see `platform::IdGenerator`).
    pub fn settings(&self, new_id: Uuid) -> StoredAccount {
        let nz = |s: &str| {
            let t = s.trim();
            (!t.is_empty()).then(|| t.to_string())
        };
        StoredAccount {
            id: self.editing_id.unwrap_or(new_id),
            display_name: nz(&self.display_name),
            username: self.username.trim().to_string(),
            domain: self.domain.trim().to_string(),
            auth_username: nz(&self.auth_username),
            outbound_proxy: nz(&self.outbound_proxy),
            transport: self.transport,
            srtp: self.srtp,
            registration_expiry_seconds: self.parsed_expiry().unwrap_or(0),
            // Only meaningful (and only stored) when SRTP is on without TLS.
            srtp_allow_insecure_signaling: self.srtp_needs_insecure_opt_in() && self.allow_insecure_srtp,
            enabled: self.enabled,
            has_password: self.had_password || !self.password.is_empty(),
            sort_order: 0,
        }
    }
}

/// How the SIP signalling of an account is protected. Says nothing about the media (see the SRTP lock on a call).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SignallingSecurity {
    pub is_encrypted: bool,
    pub text: &'static str,
    pub detail: &'static str,
}

impl SignallingSecurity {
    pub fn make(t: StoredTransport) -> SignallingSecurity {
        match t {
            StoredTransport::Tls => SignallingSecurity {
                is_encrypted: true,
                text: "Signalling: TLS",
                detail: "Call setup (SIP) is encrypted with TLS and the server certificate is verified. This says nothing about the audio: only SRTP protects that.",
            },
            StoredTransport::Udp | StoredTransport::Tcp => SignallingSecurity {
                is_encrypted: false,
                text: "Signalling: unencrypted",
                detail: "Call setup (SIP) is sent without encryption. This says nothing about the audio: only SRTP protects that.",
            },
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const ID: Uuid = Uuid(0x77);
    fn valid(tls: bool) -> AccountForm {
        let mut f = AccountForm::new(tls, None);
        f.username = "1003".into();
        f.domain = "pbx".into();
        f
    }

    // From AccountTests.AccountFormTests.testRequiredFields.
    #[test]
    fn required_fields() {
        let mut f = AccountForm::new(false, None);
        assert!(!f.can_save());
        assert!(f.problem(Field::Username).is_some() && f.problem(Field::Domain).is_some());
        f.username = " 1003 ".into();
        f.domain = "pbx".into();
        assert!(f.can_save());
        assert_eq!(f.settings(ID).username, "1003", "trimmed");
    }

    #[test]
    fn tls_unavailable_is_not_selectable_and_blocks_save() {
        let mut f = valid(false);
        assert!(!f.is_transport_selectable(StoredTransport::Tls));
        assert!(f.is_transport_selectable(StoredTransport::Udp) && f.is_transport_selectable(StoredTransport::Tcp));
        f.transport = StoredTransport::Tls;
        assert!(!f.can_save());
        assert_eq!(f.problem(Field::Transport), Some(f.tls_unavailable_explanation()));
        assert!(valid(true).is_transport_selectable(StoredTransport::Tls));
        let mut r = AccountForm::new(false, Some("no system anchors could be loaded".into()));
        r.transport = StoredTransport::Tls;
        assert!(r.tls_unavailable_explanation().contains("no system anchors could be loaded"));
        assert!(r.tls_unavailable_explanation().contains("never switched off"));
        // The reason is the core's text: sanitised.
        let hostile = AccountForm::new(false, Some("bad\u{202E}\nreason".into()));
        assert!(hostile.tls_unavailable_explanation().contains("bad reason"));
    }

    #[test]
    fn tls_account_saves_without_insecure_opt_in_even_with_srtp() {
        let mut t = valid(true);
        t.transport = StoredTransport::Tls;
        t.srtp = StoredSrtp::Mandatory;
        t.allow_insecure_srtp = true;
        assert!(!t.srtp_needs_insecure_opt_in(), "the toggle is shown only for non-TLS + SRTP");
        assert!(t.can_save());
        let s = t.settings(ID);
        assert_eq!((s.transport, s.srtp), (StoredTransport::Tls, StoredSrtp::Mandatory));
        assert!(!s.srtp_allow_insecure_signaling, "a stale opt-in is dropped when TLS is chosen");
        assert!(!s.configuration().srtp_allow_insecure_signaling);
    }

    #[test]
    fn signalling_security_is_about_signalling_only() {
        let tls = SignallingSecurity::make(StoredTransport::Tls);
        assert!(tls.is_encrypted);
        assert_eq!(tls.text, "Signalling: TLS");
        for t in [StoredTransport::Udp, StoredTransport::Tcp] {
            let s = SignallingSecurity::make(t);
            assert!(!s.is_encrypted);
            assert_eq!(s.text, "Signalling: unencrypted");
        }
        for t in StoredTransport::ALL {
            let d = SignallingSecurity::make(t).detail;
            assert!(d.contains("audio") && d.contains("SRTP"), "never implies media security");
        }
    }

    #[test]
    fn srtp_without_tls_needs_explicit_opt_in() {
        let mut f = valid(false);
        assert!(!f.srtp_needs_insecure_opt_in(), "SRTP off: no opt-in");
        f.srtp = StoredSrtp::Optional;
        assert!(f.srtp_needs_insecure_opt_in() && !f.can_save() && f.problem(Field::Srtp).is_some());
        assert!(!f.allow_insecure_srtp, "default off");
        f.allow_insecure_srtp = true;
        assert!(f.can_save());
        assert!(f.settings(ID).srtp_allow_insecure_signaling);
        f.srtp = StoredSrtp::Mandatory;
        assert!(f.settings(ID).srtp_allow_insecure_signaling);
        f.srtp = StoredSrtp::Disabled;
        assert!(!f.settings(ID).srtp_allow_insecure_signaling, "flag only stored when it applies");
        let mut t = valid(true);
        t.transport = StoredTransport::Tls;
        t.srtp = StoredSrtp::Mandatory;
        assert!(!t.srtp_needs_insecure_opt_in() && t.can_save());
        assert!(!t.settings(ID).srtp_allow_insecure_signaling);
    }

    #[test]
    fn expiry_parsing() {
        let mut f = valid(false);
        assert_eq!(f.settings(ID).registration_expiry_seconds, 0);
        f.expiry = "300".into();
        assert_eq!(f.settings(ID).registration_expiry_seconds, 300);
        for bad in ["abc", "-5", "1.5", "86401", "99999999999"] {
            f.expiry = bad.into();
            assert!(!f.can_save() && f.problem(Field::Expiry).is_some(), "{bad}");
        }
        f.expiry = "86400".into();
        assert!(f.can_save(), "the core's maximum is allowed");
    }

    #[test]
    fn edit_does_not_prefill_password_and_keeps_identity() {
        let mut a = StoredAccount::new(Uuid(5), "u", "d");
        a.display_name = Some("W".into());
        a.has_password = true;
        let f = AccountForm::editing(&a, false, None);
        assert_eq!(f.password, "");
        assert!(f.password_placeholder().contains("keep"));
        assert_eq!(f.settings(Uuid(999)).id, a.id, "an edit keeps its id; the generated one is ignored");
        assert!(f.settings(ID).has_password);
        assert_eq!(f.display_name, "W");
        let fresh = valid(false);
        assert_eq!(fresh.settings(Uuid(999)).id, Uuid(999));
        assert!(!fresh.settings(ID).has_password);
        let mut typed = valid(false);
        typed.password = "x".into();
        assert!(typed.settings(ID).has_password);
    }

    #[test]
    fn optional_fields_become_none_when_blank() {
        let mut f = valid(false);
        f.display_name = "  ".into();
        f.auth_username = String::new();
        f.outbound_proxy = " sip:p ".into();
        let s = f.settings(ID);
        assert_eq!((s.display_name, s.auth_username, s.outbound_proxy), (None, None, Some("sip:p".to_string())));
    }

    #[test]
    fn stored_tls_account_is_flagged_when_tls_unavailable() {
        let mut a = StoredAccount::new(Uuid(1), "u", "d");
        a.transport = StoredTransport::Tls;
        assert!(!AccountForm::editing(&a, false, None).can_save());
        assert!(AccountForm::editing(&a, true, None).can_save());
    }

    // NEW: field limits of the core's fixed-size buffers, in bytes.
    #[test]
    fn field_limits_are_enforced_in_bytes() {
        let mut f = valid(false);
        f.username = "a".repeat(127);
        assert!(f.can_save());
        f.username = "a".repeat(128);
        assert!(f.problem(Field::Username).unwrap().contains("at most 127"));
        f.username = "\u{e9}".repeat(64); // 128 bytes
        assert!(!f.can_save(), "limits count bytes, not characters");
        f.username = "1003".into();
        f.domain = "d".repeat(256);
        assert!(f.problem(Field::Domain).is_some());
        f.domain = "pbx".into();
        f.display_name = "x".repeat(128);
        assert!(f.problem(Field::DisplayName).is_some());
        f.display_name = "bad\u{0}".into();
        assert!(f.problem(Field::DisplayName).unwrap().contains("control"));
    }

    #[test]
    fn debug_output_never_contains_the_password() {
        let mut f = valid(false);
        f.password = "hunter2".into();
        assert!(!format!("{f:?}").contains("hunter2"));
    }
}
