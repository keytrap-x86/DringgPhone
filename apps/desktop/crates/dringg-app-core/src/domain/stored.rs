use super::*;

/// Transport choices the app offers (the core may report others; see `StoredAccount::from_saved`).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum StoredTransport {
    Udp,
    Tcp,
    Tls,
}

impl StoredTransport {
    pub const ALL: [StoredTransport; 3] = [Self::Udp, Self::Tcp, Self::Tls];
    pub fn transport(self) -> Transport {
        match self {
            Self::Udp => Transport::Udp,
            Self::Tcp => Transport::Tcp,
            Self::Tls => Transport::Tls,
        }
    }
    pub fn label(self) -> &'static str {
        match self {
            Self::Udp => "UDP",
            Self::Tcp => "TCP",
            Self::Tls => "TLS",
        }
    }
}

/// How the media of an account is protected.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum StoredSrtp {
    Disabled,
    Optional,
    Mandatory,
}

impl StoredSrtp {
    pub const ALL: [StoredSrtp; 3] = [Self::Disabled, Self::Optional, Self::Mandatory];
    pub fn mode(self) -> SrtpMode {
        match self {
            Self::Disabled => SrtpMode::Disabled,
            Self::Optional => SrtpMode::Optional,
            Self::Mandatory => SrtpMode::Mandatory,
        }
    }
    /// Stable, untranslated id (element ids, tests).
    pub fn id_str(self) -> &'static str {
        match self {
            Self::Disabled => "off",
            Self::Optional => "optional",
            Self::Mandatory => "mandatory",
        }
    }
    pub fn label(self) -> String {
        crate::i18n::t(match self {
            Self::Disabled => crate::i18n::Msg::SrtpOff,
            Self::Optional => crate::i18n::Msg::SrtpOptional,
            Self::Mandatory => crate::i18n::Msg::SrtpMandatory,
        })
    }
}

/// The non-secret settings of one account. There is deliberately NO password field anywhere.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct StoredAccount {
    /// Stable identity; also the secret-store key.
    pub id: Uuid,
    pub display_name: Option<String>,
    pub username: String,
    pub domain: String,
    pub auth_username: Option<String>,
    pub outbound_proxy: Option<String>,
    pub transport: StoredTransport,
    pub srtp: StoredSrtp,
    /// 0 = core default.
    pub registration_expiry_seconds: u32,
    pub srtp_allow_insecure_signaling: bool,
    /// Enabled = registered with the server; disabled = kept but unregistered.
    pub enabled: bool,
    /// A password was saved to the secret store. Not stored by the core (no such field): at launch it is derived from
    /// the secret store (an item exists for `id`).
    pub has_password: bool,
    /// List order in the core database (ascending). Assigned by the store; the form never touches it.
    pub sort_order: i32,
}

impl StoredAccount {
    pub fn new(id: Uuid, username: impl Into<String>, domain: impl Into<String>) -> StoredAccount {
        StoredAccount {
            id,
            display_name: None,
            username: username.into(),
            domain: domain.into(),
            auth_username: None,
            outbound_proxy: None,
            transport: StoredTransport::Udp,
            srtp: StoredSrtp::Disabled,
            registration_expiry_seconds: 0,
            srtp_allow_insecure_signaling: false,
            enabled: true,
            has_password: false,
            sort_order: 0,
        }
    }

    /// The display name when set, else "user@domain".
    pub fn title(&self) -> String {
        match &self.display_name {
            Some(n) if !n.is_empty() => n.clone(),
            _ => format!("{}@{}", self.username, self.domain),
        }
    }

    /// Engine configuration (without password: that is passed to `add_account` separately).
    pub fn configuration(&self) -> AccountConfiguration {
        AccountConfiguration {
            display_name: self.display_name.clone(),
            username: self.username.clone(),
            domain: self.domain.clone(),
            auth_username: self.auth_username.clone(),
            outbound_proxy: self.outbound_proxy.clone(),
            transport: self.transport.transport(),
            srtp: self.srtp.mode(),
            registration_expiry_seconds: self.registration_expiry_seconds,
            register_on_add: self.enabled,
            srtp_allow_insecure_signaling: self.srtp_allow_insecure_signaling,
            uuid: Some(self.id),
        }
    }

    /// The settings as the core stores them (no secret).
    pub fn saved(&self) -> SavedAccount {
        SavedAccount {
            uuid: Some(self.id),
            display_name: self.display_name.clone(),
            username: self.username.clone(),
            domain: self.domain.clone(),
            auth_username: self.auth_username.clone(),
            outbound_proxy: self.outbound_proxy.clone(),
            transport: self.transport.transport(),
            srtp: self.srtp.mode(),
            srtp_allow_insecure_signaling: self.srtp_allow_insecure_signaling,
            registration_expiry: self.registration_expiry_seconds,
            enabled: self.enabled,
            sort_order: self.sort_order,
            created_at: None,
            updated_at: None,
        }
    }

    /// `None` for a row without a valid uuid. A transport this app does not know falls back to UDP; an unknown SRTP
    /// mode falls back to the STRICTEST one (mandatory), never to "off".
    pub fn from_saved(s: &SavedAccount, has_password: bool) -> Option<StoredAccount> {
        let id = s.uuid?;
        let transport = match s.transport {
            Transport::Tcp => StoredTransport::Tcp,
            Transport::Tls => StoredTransport::Tls,
            _ => StoredTransport::Udp,
        };
        let srtp = match s.srtp {
            SrtpMode::Disabled => StoredSrtp::Disabled,
            SrtpMode::Optional => StoredSrtp::Optional,
            _ => StoredSrtp::Mandatory,
        };
        Some(StoredAccount {
            id,
            display_name: s.display_name.clone(),
            username: s.username.clone(),
            domain: s.domain.clone(),
            auth_username: s.auth_username.clone(),
            outbound_proxy: s.outbound_proxy.clone(),
            transport,
            srtp,
            registration_expiry_seconds: s.registration_expiry,
            srtp_allow_insecure_signaling: s.srtp_allow_insecure_signaling,
            enabled: s.enabled,
            has_password,
            sort_order: s.sort_order,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // From AccountTests.SavedAccountMappingTests.
    #[test]
    fn round_trip_keeps_everything_and_has_no_password_field() {
        let mut a = StoredAccount::new(Uuid(5), "1003", "pbx.example:5060");
        a.display_name = Some("Home".into());
        a.auth_username = Some("auth".into());
        a.outbound_proxy = Some("sip:proxy".into());
        a.transport = StoredTransport::Tcp;
        a.srtp = StoredSrtp::Mandatory;
        a.registration_expiry_seconds = 300;
        a.srtp_allow_insecure_signaling = true;
        a.enabled = false;
        a.has_password = true;
        a.sort_order = 7;
        let saved = a.saved();
        assert_eq!(saved.uuid, Some(a.id));
        assert_eq!((saved.transport, saved.srtp, saved.sort_order, saved.enabled), (Transport::Tcp, SrtpMode::Mandatory, 7, false));
        assert!(saved.srtp_allow_insecure_signaling);
        assert_eq!(StoredAccount::from_saved(&saved, true), Some(a));
        assert!(!format!("{saved:?}").to_lowercase().contains("password"));
    }

    #[test]
    fn unknown_values_fail_closed() {
        let mut s = SavedAccount::new("u", "d");
        s.uuid = Some(Uuid(1));
        s.srtp = SrtpMode::Unknown(9);
        s.transport = Transport::Unknown(9);
        let a = StoredAccount::from_saved(&s, false).unwrap();
        assert_eq!(a.srtp, StoredSrtp::Mandatory, "an unknown SRTP mode is never shown as off");
        assert_eq!(a.transport, StoredTransport::Udp);
        s.uuid = None;
        assert_eq!(StoredAccount::from_saved(&s, false), None, "a row without uuid is unusable");
    }

    #[test]
    fn configuration_links_history_by_uuid_and_register_follows_enabled() {
        let mut a = StoredAccount::new(Uuid(9), "u", "d");
        a.transport = StoredTransport::Tcp;
        a.srtp = StoredSrtp::Optional;
        a.srtp_allow_insecure_signaling = true;
        a.enabled = false;
        let c = a.configuration();
        assert_eq!((c.transport, c.srtp, c.uuid), (Transport::Tcp, SrtpMode::Optional, Some(Uuid(9))));
        assert!(c.srtp_allow_insecure_signaling && !c.register_on_add);
        assert_eq!(a.title(), "u@d");
        a.display_name = Some(String::new());
        assert_eq!(a.title(), "u@d", "an empty display name is no name");
        a.display_name = Some("Work".into());
        assert_eq!(a.title(), "Work");
    }
}
