//! Registering the app as the handler of `sip:`, `sips:` and `tel:` links — ONLY on explicit user action
//! (Settings ▸ General ▸ "Make Dringg Phone the handler for call links"), never at startup. The status is read back
//! from the system each time the pane renders.
//!
//! | OS | What is written | Verification |
//! |---|---|---|
//! | Windows | per user (`HKCU\Software\Classes`): ProgID `DringgPhoneDesktop[.dev].CallLink` with `shell\open\command = "<exe>" "%1"`, the scheme keys, `Capabilities\URLAssociations` + `RegisteredApplications`. Windows 8+ keeps the user's choice (`UserChoice`, hash-protected): if another app was chosen, the user must pick Dringg Phone in Settings ▸ Default apps (the pane then offers that button) | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME (content unit-tested) |
//! | Linux | `$XDG_DATA_HOME/applications/<app id>.desktop` with `MimeType=x-scheme-handler/sip;…` and `Exec=… %u`, plus the defaults in `$XDG_CONFIG_HOME/mimeapps.list` | RUN in the Linux container against temporary XDG folders (`xdg-open` itself not run) |
//! | macOS (development) | not provided (the owner's URL handlers must not change) | – |
//!
//! The forwarded link reaches the app through single instance (`instance`) and is only pre-filled (`links`).

use crate::links::LinkScheme;
use dringg_app_core::platform::AppIdentity;
use std::path::PathBuf;
use std::sync::Mutex;

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum HandlerStatus {
    /// Every scheme opens this app.
    Registered,
    /// Some schemes open another app (or nothing): listed.
    Partly { other_app: Vec<LinkScheme>, unset: Vec<LinkScheme> },
    NotRegistered,
    Unsupported,
}

impl HandlerStatus {
    /// From the owner of each scheme.
    pub fn from_owners(owners: &[(LinkScheme, crate::registry_model::SchemeOwner)]) -> HandlerStatus {
        use crate::registry_model::SchemeOwner::*;
        let other: Vec<LinkScheme> = owners.iter().filter(|(_, o)| *o == OtherApp).map(|(s, _)| *s).collect();
        let unset: Vec<LinkScheme> = owners.iter().filter(|(_, o)| *o == Nobody).map(|(s, _)| *s).collect();
        if other.is_empty() && unset.is_empty() {
            HandlerStatus::Registered
        } else if unset.len() == owners.len() {
            HandlerStatus::NotRegistered
        } else {
            HandlerStatus::Partly { other_app: other, unset }
        }
    }
}

impl HandlerStatus {
    /// The status line of Settings ▸ General (`None` = no row).
    pub fn text(&self) -> Option<String> {
        let list = |v: &[LinkScheme]| v.iter().map(|s| format!("{}:", s.as_str())).collect::<Vec<_>>().join(", ");
        match self {
            HandlerStatus::Registered => Some("sip:, sips: and tel: links open in Dringg Phone.".into()),
            HandlerStatus::NotRegistered => Some("Dringg Phone does not open call links yet.".into()),
            HandlerStatus::Partly { other_app, unset } => {
                let mut parts = Vec::new();
                if !other_app.is_empty() {
                    parts.push(format!("{} links open in another app", list(other_app)));
                }
                if !unset.is_empty() {
                    parts.push(format!("{} links open in no app", list(unset)));
                }
                Some(format!("{}.", parts.join("; ")))
            }
            HandlerStatus::Unsupported => None,
        }
    }
}

pub trait UrlHandlerRegistrar: Send + Sync {
    fn status(&self) -> HandlerStatus;
    /// Writes the registration; returns the status read back afterwards.
    fn register(&self) -> Result<HandlerStatus, String>;
    /// Windows: a settings page where the user confirms the choice (`ms-settings:defaultapps`), when needed.
    fn system_settings_uri(&self) -> Option<&'static str> {
        None
    }
}

pub struct FakeRegistrar {
    status: Mutex<HandlerStatus>,
    pub registrations: Mutex<usize>,
}

impl FakeRegistrar {
    pub fn new(status: HandlerStatus) -> Self {
        FakeRegistrar { status: Mutex::new(status), registrations: Mutex::new(0) }
    }
}

impl UrlHandlerRegistrar for FakeRegistrar {
    fn status(&self) -> HandlerStatus {
        self.status.lock().map(|s| s.clone()).unwrap_or(HandlerStatus::Unsupported)
    }
    fn register(&self) -> Result<HandlerStatus, String> {
        if let Ok(mut n) = self.registrations.lock() {
            *n += 1;
        }
        if let Ok(mut s) = self.status.lock() {
            *s = HandlerStatus::Registered;
        }
        Ok(HandlerStatus::Registered)
    }
}

#[cfg_attr(not(any(target_os = "linux", windows)), allow(dead_code))]
pub struct SystemRegistrar {
    identity: AppIdentity,
    exe: PathBuf,
    #[cfg_attr(windows, allow(dead_code))]
    data_home: Option<PathBuf>,
    #[cfg_attr(windows, allow(dead_code))]
    config_home: Option<PathBuf>,
}

impl SystemRegistrar {
    pub fn new(identity: AppIdentity, exe: PathBuf, data_home: Option<PathBuf>, config_home: Option<PathBuf>) -> Self {
        SystemRegistrar { identity, exe, data_home, config_home }
    }
}

#[cfg(target_os = "linux")]
impl SystemRegistrar {
    fn desktop_path(&self) -> Option<PathBuf> {
        self.data_home.as_ref().map(|d| d.join("applications").join(crate::desktop_entry::desktop_file_name(&self.identity)))
    }
    fn mimeapps_path(&self) -> Option<PathBuf> {
        self.config_home.as_ref().map(|c| c.join("mimeapps.list"))
    }
}

#[cfg(target_os = "linux")]
impl UrlHandlerRegistrar for SystemRegistrar {
    fn status(&self) -> HandlerStatus {
        use crate::registry_model::SchemeOwner;
        let ours = crate::desktop_entry::desktop_file_name(&self.identity);
        let installed = self.desktop_path().map(|p| p.is_file()).unwrap_or(false);
        let list = self.mimeapps_path().and_then(|p| std::fs::read_to_string(p).ok()).unwrap_or_default();
        let owners: Vec<_> = LinkScheme::ALL
            .iter()
            .map(|s| {
                let owner = match crate::desktop_entry::mimeapps_default(&list, &format!("x-scheme-handler/{}", s.as_str())) {
                    Some(id) if id == ours && installed => SchemeOwner::Us,
                    Some(id) if id != ours => SchemeOwner::OtherApp,
                    _ => SchemeOwner::Nobody,
                };
                (*s, owner)
            })
            .collect();
        HandlerStatus::from_owners(&owners)
    }
    fn register(&self) -> Result<HandlerStatus, String> {
        let desktop = self.desktop_path().ok_or("no XDG data folder (HOME is not set)")?;
        let list_path = self.mimeapps_path().ok_or("no XDG config folder (HOME is not set)")?;
        let entry = crate::desktop_entry::handler_entry(&self.identity, &self.exe.to_string_lossy());
        crate::fsutil::write_atomic(&desktop, entry.as_bytes(), 0o644)?;
        let old = std::fs::read_to_string(&list_path).unwrap_or_default();
        let new = crate::desktop_entry::mimeapps_with_defaults(&old, &crate::desktop_entry::scheme_mimes(), &crate::desktop_entry::desktop_file_name(&self.identity));
        crate::fsutil::write_atomic(&list_path, new.as_bytes(), 0o644)?;
        Ok(self.status())
    }
}

#[cfg(windows)]
impl UrlHandlerRegistrar for SystemRegistrar {
    fn status(&self) -> HandlerStatus {
        use crate::registry_model as m;
        use crate::win::{read_string, Hive};
        let pid = m::prog_id(&self.identity);
        let cmd = m::open_command(&self.exe.to_string_lossy());
        let owners: Vec<_> = LinkScheme::ALL
            .iter()
            .map(|s| {
                let choice = read_string(Hive::CurrentUser, &m::user_choice_key(*s), Some("ProgId"));
                let class = read_string(Hive::CurrentUser, &m::scheme_command_key(*s), None);
                (*s, m::scheme_owner(choice.as_deref(), class.as_deref(), &pid, &cmd))
            })
            .collect();
        HandlerStatus::from_owners(&owners)
    }
    fn register(&self) -> Result<HandlerStatus, String> {
        for v in crate::registry_model::url_handler_values(&self.identity, &self.exe.to_string_lossy()) {
            crate::win::write_string(&v.key, v.name.as_deref(), &v.data)?;
        }
        Ok(self.status())
    }
    fn system_settings_uri(&self) -> Option<&'static str> {
        Some("ms-settings:defaultapps")
    }
}

#[cfg(not(any(target_os = "linux", windows)))]
impl UrlHandlerRegistrar for SystemRegistrar {
    fn status(&self) -> HandlerStatus {
        HandlerStatus::Unsupported
    }
    fn register(&self) -> Result<HandlerStatus, String> {
        Err("call-link registration is not provided on this OS".into())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::registry_model::SchemeOwner::*;

    #[test]
    fn status_from_owners() {
        use LinkScheme::*;
        assert_eq!(HandlerStatus::from_owners(&[(Sip, Us), (Sips, Us), (Tel, Us)]), HandlerStatus::Registered);
        assert_eq!(HandlerStatus::from_owners(&[(Sip, Nobody), (Sips, Nobody), (Tel, Nobody)]), HandlerStatus::NotRegistered);
        assert_eq!(
            HandlerStatus::from_owners(&[(Sip, Us), (Sips, Nobody), (Tel, OtherApp)]),
            HandlerStatus::Partly { other_app: vec![Tel], unset: vec![Sips] }
        );
        assert_eq!(HandlerStatus::Partly { other_app: vec![Tel], unset: vec![Sips] }.text().unwrap(), "tel: links open in another app; sips: links open in no app.");
        assert_eq!(HandlerStatus::Registered.text().unwrap(), "sip:, sips: and tel: links open in Dringg Phone.");
        assert_eq!(HandlerStatus::Unsupported.text(), None);
    }

    #[test]
    #[cfg(target_os = "linux")]
    fn linux_registration_round_trip() {
        let base = std::env::temp_dir().join(format!("dringg-handler-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&base);
        let (data, config) = (base.join("data"), base.join("config"));
        std::fs::create_dir_all(&config).unwrap();
        std::fs::write(config.join("mimeapps.list"), "[Default Applications]\nx-scheme-handler/tel=other.desktop;\ntext/html=firefox.desktop;\n").unwrap();
        let r = SystemRegistrar::new(AppIdentity::new(Some("org.dringg.phone.desktop.dev")), PathBuf::from("/usr/bin/dringg-desktop"), Some(data.clone()), Some(config.clone()));
        assert_eq!(r.status(), HandlerStatus::Partly { other_app: vec![LinkScheme::Tel], unset: vec![LinkScheme::Sip, LinkScheme::Sips] });
        assert_eq!(r.register().unwrap(), HandlerStatus::Registered);
        let entry = std::fs::read_to_string(data.join("applications/org.dringg.phone.desktop.dev.desktop")).unwrap();
        assert!(entry.contains("Exec=/usr/bin/dringg-desktop %u\n"));
        let list = std::fs::read_to_string(config.join("mimeapps.list")).unwrap();
        assert!(list.contains("text/html=firefox.desktop;"), "other defaults kept: {list}");
        let _ = std::fs::remove_dir_all(&base);
    }
}
