//! Installs the per-user Linux launcher and icon for an unpackaged desktop build.
//! The desktop file name and icon name match the windows' Wayland app id / X11 WM_CLASS.
//! This advertises support for call links without changing the user's default handlers.

use crate::{desktop_entry, fsutil};
use dringg_app_core::platform::AppIdentity;
use std::path::Path;
use std::time::SystemTime;

const ICON: &[u8] = include_bytes!(concat!(env!("CARGO_MANIFEST_DIR"), "/../../../../assets/icons/app-icon-256.png"));

fn set_directory_modified(path: &Path, time: SystemTime) -> std::io::Result<()> {
    let mut options = std::fs::OpenOptions::new();
    options.read(true);
    // The installer is also tested on Windows, where opening a directory needs these flags.
    #[cfg(windows)]
    {
        use std::os::windows::fs::OpenOptionsExt;
        use windows_sys::Win32::Storage::FileSystem::{FILE_FLAG_BACKUP_SEMANTICS, FILE_WRITE_ATTRIBUTES};
        options.access_mode(FILE_WRITE_ATTRIBUTES).custom_flags(FILE_FLAG_BACKUP_SEMANTICS);
    }
    options.open(path)?.set_modified(time)
}

/// Called only when OS integration is enabled. `data_home` is the absolute XDG data directory.
/// Files belonging to a different application are never overwritten.
pub fn install(identity: &AppIdentity, exe: &Path, data_home: &Path) -> Result<(), String> {
    let desktop = data_home.join("applications").join(desktop_entry::desktop_file_name(identity));
    let existing = match std::fs::read_to_string(&desktop) {
        Ok(text) => {
            if desktop_entry::entry_value(&text, desktop_entry::OWNER_KEY).as_deref() != Some(identity.app_id()) {
                return Err(format!("{} belongs to another application", desktop.display()));
            }
            Some(text)
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => None,
        Err(e) => return Err(format!("cannot read {}: {e}", desktop.display())),
    };
    let theme = data_home.join("icons/hicolor");
    let icon = theme.join("256x256/apps").join(format!("{}.png", identity.app_id()));
    if std::fs::read(&icon).ok().as_deref() != Some(ICON) {
        fsutil::write_atomic(&icon, ICON, 0o644)?;
        // Icon Theme Specification §8: caches observe the theme root, not each nested icon directory.
        // https://specifications.freedesktop.org/icon-theme/latest/#implementation-notes
        set_directory_modified(&theme, SystemTime::now()).map_err(|e| format!("cannot refresh {}: {e}", theme.display()))?;
    }
    let entry = desktop_entry::handler_entry(identity, &exe.to_string_lossy());
    if existing.as_deref() != Some(entry.as_str()) {
        fsutil::write_atomic(&desktop, entry.as_bytes(), 0o644)?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn installs_matching_launcher_and_icon_without_changing_mime_defaults() {
        let dir = std::env::temp_dir().join(format!("dringg-desktop-icon-{}", std::process::id()));
        let identity = AppIdentity::new(Some("org.dringg.phone.desktop.icon-test"));
        let desktop = dir.join("applications").join(desktop_entry::desktop_file_name(&identity));
        let theme = dir.join("icons/hicolor");
        let icon = theme.join("256x256/apps").join(format!("{}.png", identity.app_id()));
        std::fs::create_dir_all(icon.parent().unwrap()).unwrap();
        let old_time = SystemTime::UNIX_EPOCH + std::time::Duration::from_secs(1_000_000);
        set_directory_modified(&theme, old_time).unwrap();
        let defaults = dir.join("mimeapps.list");
        std::fs::write(&defaults, "[Default Applications]\nx-scheme-handler/tel=other.desktop;\n").unwrap();
        install(&identity, Path::new("/opt/Dringg Phone/dringg-desktop"), &dir).unwrap();
        let entry = std::fs::read_to_string(&desktop).unwrap();
        assert_eq!(desktop_entry::entry_value(&entry, "Icon").as_deref(), Some(identity.app_id()));
        assert_eq!(desktop_entry::entry_value(&entry, "StartupWMClass").as_deref(), Some(identity.app_id()));
        assert_eq!(std::fs::read(&icon).unwrap(), ICON);
        assert!(std::fs::metadata(&theme).unwrap().modified().unwrap() > old_time);
        assert_eq!(std::fs::read_to_string(defaults).unwrap(), "[Default Applications]\nx-scheme-handler/tel=other.desktop;\n");
        set_directory_modified(&theme, old_time).unwrap();
        install(&identity, Path::new("/opt/Dringg Phone/dringg-desktop"), &dir).unwrap();
        assert_eq!(std::fs::metadata(&theme).unwrap().modified().unwrap(), old_time, "unchanged icons should not invalidate the theme cache");
        std::fs::write(&icon, b"old icon").unwrap();
        install(&identity, Path::new("/opt/Dringg Phone/dringg-desktop"), &dir).unwrap();
        assert_eq!(std::fs::read(&icon).unwrap(), ICON);
        assert!(std::fs::metadata(&theme).unwrap().modified().unwrap() > old_time, "replaced icons must invalidate the theme cache");
        std::fs::write(&desktop, "[Desktop Entry]\nName=Someone else's launcher\n").unwrap();
        assert!(install(&identity, Path::new("/x"), &dir).is_err());
        assert_eq!(std::fs::read_to_string(&desktop).unwrap(), "[Desktop Entry]\nName=Someone else's launcher\n");
        std::fs::remove_dir_all(dir).unwrap();
    }
}
