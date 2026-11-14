//! Which application id this process runs as. Production (`org.dringg.phone.desktop`) only for release builds without
//! an override; debug builds use `org.dringg.phone.desktop.dev`; `DRINGG_APP_ID` overrides both (any value, sanitised by
//! `AppIdentity`; blank = `…unbundled`, never production by accident). Every data folder, preference key and credential
//! item derives from this id, so a dev build never touches production data.

use dringg_app_core::platform::AppIdentity;

pub const APP_ID_ENV: &str = "DRINGG_APP_ID";
pub const DEV_APP_ID: &str = "org.dringg.phone.desktop.dev";

/// `override_id` = the value of `DRINGG_APP_ID` (if set), `debug` = `cfg!(debug_assertions)`.
pub fn resolve(override_id: Option<&str>, debug: bool) -> AppIdentity {
    match override_id {
        Some(id) => AppIdentity::new(Some(id)),
        None if debug => AppIdentity::new(Some(DEV_APP_ID)),
        None => AppIdentity::production(),
    }
}

pub fn from_environment() -> AppIdentity {
    resolve(std::env::var(APP_ID_ENV).ok().as_deref(), cfg!(debug_assertions))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn debug_builds_and_overrides_never_default_to_production() {
        assert_eq!(resolve(None, true).app_id(), DEV_APP_ID);
        assert!(resolve(None, false).is_production());
        assert_eq!(resolve(Some(DEV_APP_ID), false).app_id(), DEV_APP_ID);
        assert!(!resolve(Some(""), false).is_production());
        assert_eq!(resolve(Some("org.dringg.phone.desktop.dev"), false).data_folder_name(), "DringgPhoneDesktop.dev");
    }
}
