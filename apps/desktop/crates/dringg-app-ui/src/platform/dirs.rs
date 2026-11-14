//! Per-user base folders (std only, no `dirs` crate). The identity's folder (`DringgPhoneDesktop`, `DringgPhoneDesktop.dev`) is created
//! below these by `AppIdentity::data_directory`.
//!
//! | OS | data (database) | config (preferences) |
//! |---|---|---|
//! | macOS (development only) | `~/Library/Application Support/DringgDesktop` | same |
//! | Linux | `$XDG_DATA_HOME` or `~/.local/share` | `$XDG_CONFIG_HOME` or `~/.config` |
//! | Windows (UNVERIFIED) | `%LOCALAPPDATA%` | `%APPDATA%` |
//!
//! `DRINGG_DATA_DIR` overrides both (tests and the autopilot can keep everything in one disposable folder).
//!
//! macOS: `AppIdentity::data_folder_name` used to yield `DringgPhone` / `DringgPhone.dev` (now `DringgPhoneDesktop…`), which were EXACTLY the folders of the
//! macOS Swift app (`org.dringg.phone`, and its dev build) in `~/Library/Application Support`. This desktop app is not
//! shipped on macOS, but runs there for development, so its base is namespaced (`…/DringgDesktop/`) to never open the
//! Swift app's database. (A change for `dringg-app-core`'s `AppIdentity` is proposed in the README.)

use std::path::PathBuf;

pub const DATA_DIR_ENV: &str = "DRINGG_DATA_DIR";
/// Below `~/Library/Application Support` on macOS (see the module docs).
pub const MACOS_BASE: &str = "Library/Application Support/DringgDesktop";

fn env_path(name: &str) -> Option<PathBuf> {
    std::env::var_os(name).filter(|v| !v.is_empty()).map(PathBuf::from)
}

fn home() -> Option<PathBuf> {
    env_path("HOME")
}

pub fn data_base_dir() -> Option<PathBuf> {
    if let Some(p) = env_path(DATA_DIR_ENV) {
        return Some(p);
    }
    if cfg!(target_os = "macos") {
        home().map(|h| h.join(MACOS_BASE))
    } else if cfg!(windows) {
        env_path("LOCALAPPDATA")
    } else {
        env_path("XDG_DATA_HOME").or_else(|| home().map(|h| h.join(".local/share")))
    }
}

pub fn config_base_dir() -> Option<PathBuf> {
    if let Some(p) = env_path(DATA_DIR_ENV) {
        return Some(p);
    }
    if cfg!(target_os = "macos") {
        home().map(|h| h.join(MACOS_BASE))
    } else if cfg!(windows) {
        env_path("APPDATA")
    } else {
        env_path("XDG_CONFIG_HOME").or_else(|| home().map(|h| h.join(".config")))
    }
}

#[cfg(test)]
mod tests {
    #[test]
    #[cfg(target_os = "macos")]
    fn macos_base_never_is_the_swift_apps_folder() {
        if std::env::var_os(super::DATA_DIR_ENV).is_some() {
            return;
        }
        let id = dringg_app_core::platform::AppIdentity::production();
        let db = id.database_path(&super::data_base_dir().unwrap());
        assert!(db.to_string_lossy().contains("/DringgDesktop/DringgPhoneDesktop/"), "{db:?}");
    }
}
