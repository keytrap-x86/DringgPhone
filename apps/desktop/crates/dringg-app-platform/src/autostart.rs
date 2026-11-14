//! Start at login. Implemented directly instead of with the `auto-launch` crate: on each OS it is one value or one file
//! and `auto-launch` would add its own path/registry crates for that (decision recorded in the README).
//!
//! | OS | What | Verification |
//! |---|---|---|
//! | Windows | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` value "Dringg Phone[ (id)]" = `"<exe>" "--start-in-tray"`; Task Manager's on/off read from `…\Explorer\StartupApproved\Run` | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME (content: unit-tested) |
//! | Linux | `$XDG_CONFIG_HOME/autostart/<app id>.desktop` (XDG Autostart Specification) | RUN in the Linux container against a temporary `XDG_CONFIG_HOME` |
//! | macOS (development) | not provided: the app ships on Windows/Linux only and must not touch the owner's login items | – |
//!
//! Written ONLY when the user flips the toggle in Settings ▸ General; never at startup. `state()` reads the real
//! current state each time (the user may change it in Task Manager or by deleting the file).

use dringg_app_core::platform::AppIdentity;
use std::path::PathBuf;
use std::sync::Mutex;

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum AutostartState {
    Enabled,
    Disabled,
    /// Windows: the Run value exists but Task Manager ▸ Startup apps has it turned off.
    DisabledInSystemSettings,
    /// Not offered on this OS (the row is not shown).
    Unsupported,
}

impl AutostartState {
    /// Whether the switch shows "on".
    pub fn is_on(&self) -> bool {
        *self == AutostartState::Enabled
    }
    /// The explanation under the switch.
    pub fn caption(&self) -> Option<&'static str> {
        match self {
            AutostartState::Enabled | AutostartState::Disabled => Some("Starts in the tray, without a window, when a tray is available."),
            AutostartState::DisabledInSystemSettings => Some("Turned off in Task Manager \u{25B8} Startup apps. Switching it on here turns it back on."),
            AutostartState::Unsupported => None,
        }
    }
}

pub trait Autostart: Send + Sync {
    fn state(&self) -> AutostartState;
    fn set_enabled(&self, on: bool) -> Result<(), String>;
}

/// In-memory autostart for tests.
pub struct FakeAutostart {
    state: Mutex<AutostartState>,
    pub writes: Mutex<Vec<bool>>,
}

impl FakeAutostart {
    pub fn new(state: AutostartState) -> Self {
        FakeAutostart { state: Mutex::new(state), writes: Mutex::default() }
    }
}

impl Autostart for FakeAutostart {
    fn state(&self) -> AutostartState {
        self.state.lock().map(|s| s.clone()).unwrap_or(AutostartState::Unsupported)
    }
    fn set_enabled(&self, on: bool) -> Result<(), String> {
        if let Ok(mut w) = self.writes.lock() {
            w.push(on);
        }
        if let Ok(mut s) = self.state.lock() {
            *s = if on { AutostartState::Enabled } else { AutostartState::Disabled };
        }
        Ok(())
    }
}

/// The real autostart of this OS for `exe`.
#[cfg_attr(not(any(target_os = "linux", windows)), allow(dead_code))]
pub struct SystemAutostart {
    identity: AppIdentity,
    exe: PathBuf,
    /// Linux: the XDG config home (`$XDG_CONFIG_HOME` or `~/.config`).
    config_home: Option<PathBuf>,
}

impl SystemAutostart {
    pub fn new(identity: AppIdentity, exe: PathBuf, config_home: Option<PathBuf>) -> Self {
        SystemAutostart { identity, exe, config_home }
    }

    /// Linux: `<config home>/autostart/<app id>.desktop`.
    pub fn linux_path(&self) -> Option<PathBuf> {
        self.config_home.as_ref().map(|c| c.join("autostart").join(crate::desktop_entry::desktop_file_name(&self.identity)))
    }
}

#[cfg(target_os = "linux")]
impl Autostart for SystemAutostart {
    fn state(&self) -> AutostartState {
        match self.linux_path().and_then(|p| std::fs::read_to_string(p).ok()) {
            Some(t) if crate::desktop_entry::autostart_active(&t) => AutostartState::Enabled,
            _ => AutostartState::Disabled,
        }
    }
    fn set_enabled(&self, on: bool) -> Result<(), String> {
        let path = self.linux_path().ok_or("no XDG config folder (HOME is not set)")?;
        if on {
            let text = crate::desktop_entry::autostart_entry(&self.identity, &self.exe.to_string_lossy());
            crate::fsutil::write_atomic(&path, text.as_bytes(), 0o644)
        } else {
            match std::fs::read_to_string(&path) {
                // Only a file we wrote (it carries our id) is removed.
                Ok(t) if crate::desktop_entry::entry_value(&t, crate::desktop_entry::OWNER_KEY).as_deref() == Some(self.identity.app_id()) => {
                    std::fs::remove_file(&path).map_err(|e| format!("cannot remove {}: {e}", path.display()))
                }
                Ok(_) => Err(format!("{} was not written by this app; it was left as it is", path.display())),
                Err(_) => Ok(()),
            }
        }
    }
}

#[cfg(windows)]
impl Autostart for SystemAutostart {
    fn state(&self) -> AutostartState {
        use crate::registry_model as m;
        use crate::win::{read_binary, read_string, Hive};
        let name = m::run_value_name(&self.identity);
        if read_string(Hive::CurrentUser, m::RUN_KEY, Some(&name)).is_none() {
            return AutostartState::Disabled;
        }
        match m::startup_approved(read_binary(Hive::CurrentUser, m::STARTUP_APPROVED_RUN_KEY, Some(&name)).as_deref()) {
            Some(false) => AutostartState::DisabledInSystemSettings,
            _ => AutostartState::Enabled,
        }
    }
    fn set_enabled(&self, on: bool) -> Result<(), String> {
        use crate::registry_model as m;
        let v = m::autostart_value(&self.identity, &self.exe.to_string_lossy());
        let name = v.name.clone().unwrap_or_default();
        if on {
            crate::win::write_string(&v.key, v.name.as_deref(), &v.data)?;
            // A stale "disabled" flag from Task Manager would keep it off: turning it on here clears that flag.
            crate::win::delete_value(m::STARTUP_APPROVED_RUN_KEY, &name)
        } else {
            crate::win::delete_value(&v.key, &name)
        }
    }
}

#[cfg(not(any(target_os = "linux", windows)))]
impl Autostart for SystemAutostart {
    fn state(&self) -> AutostartState {
        AutostartState::Unsupported
    }
    fn set_enabled(&self, _on: bool) -> Result<(), String> {
        Err("start at login is not provided on this OS".into())
    }
}

#[cfg(all(test, target_os = "linux"))]
mod tests {
    use super::*;

    #[test]
    fn linux_autostart_file_round_trip() {
        let dir = std::env::temp_dir().join(format!("dringg-autostart-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        let id = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        let a = SystemAutostart::new(id, PathBuf::from("/opt/Dringg Phone/dringg-desktop"), Some(dir.clone()));
        assert_eq!(a.state(), AutostartState::Disabled);
        a.set_enabled(true).unwrap();
        assert_eq!(a.state(), AutostartState::Enabled);
        let path = dir.join("autostart/org.dringg.phone.desktop.dev.desktop");
        let text = std::fs::read_to_string(&path).unwrap();
        assert!(text.contains("Exec=\"/opt/Dringg Phone/dringg-desktop\" --start-in-tray\n"), "{text}");
        std::fs::write(&path, format!("{text}Hidden=true\n")).unwrap();
        assert_eq!(a.state(), AutostartState::Disabled, "Hidden=true counts as off");
        a.set_enabled(false).unwrap();
        assert!(!path.exists());
        std::fs::write(&path, "[Desktop Entry]\nExec=someone-else\n").unwrap();
        assert!(a.set_enabled(false).is_err(), "a foreign file is never removed");
        assert!(path.exists());
        let _ = std::fs::remove_dir_all(&dir);
    }
}
