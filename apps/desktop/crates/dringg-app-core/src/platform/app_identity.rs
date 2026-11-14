use std::path::{Path, PathBuf};

/// Everything that must differ between two copies of the app (the owner's production build and a development build)
/// is derived from ONE application id: the data folder, the credential-store service, the log subsystem and the
/// preference keys. A dev build therefore can never read or write production data.
///
/// The production id is `org.dringg.phone.desktop`. It deliberately differs from the macOS Swift app's
/// `org.dringg.phone`, so a Windows/Linux build never shares names with the macOS app's data.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AppIdentity {
    app_id: String,
}

impl AppIdentity {
    pub const PRODUCTION: &'static str = "org.dringg.phone.desktop";
    /// Used when no id is given (tests, bare executables): never the production data.
    pub const UNBUNDLED: &'static str = "org.dringg.phone.desktop.unbundled";
    pub const DATABASE_FILE_NAME: &'static str = "dringg.sqlite";

    /// A blank id becomes `UNBUNDLED`; anything else is sanitised to ASCII letters, digits, '.', '-' and '_'
    /// (at most 120 characters), so it is safe as a path component, a credential service and a key.
    pub fn new(app_id: Option<&str>) -> AppIdentity {
        let raw = app_id.map(str::trim).unwrap_or("");
        let id = if raw.is_empty() { Self::UNBUNDLED.to_string() } else { Self::sanitized(raw) };
        AppIdentity { app_id: id }
    }

    pub fn production() -> AppIdentity {
        AppIdentity::new(Some(Self::PRODUCTION))
    }

    fn sanitized(id: &str) -> String {
        id.chars().map(|c| if c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_') { c } else { '_' }).take(120).collect()
    }

    pub fn app_id(&self) -> &str {
        &self.app_id
    }

    pub fn is_production(&self) -> bool {
        self.app_id == Self::PRODUCTION
    }

    /// `DringgPhoneDesktop` for production, otherwise `DringgPhoneDesktop.<suffix>` (`DringgPhoneDesktop.dev`).
    pub fn data_folder_name(&self) -> String {
        if self.is_production() {
            return "DringgPhoneDesktop".to_string();
        }
        match self.app_id.strip_prefix(&format!("{}.", Self::PRODUCTION)) {
            Some(suffix) if !suffix.is_empty() => format!("DringgPhoneDesktop.{suffix}"),
            _ => format!("DringgPhoneDesktop.{}", self.app_id),
        }
    }

    /// Service name for the OS credential store.
    pub fn credential_service(&self) -> String {
        format!("{}.sip", self.app_id)
    }

    pub fn log_subsystem(&self) -> &str {
        &self.app_id
    }

    /// Namespaced preference key.
    pub fn pref_key(&self, name: &str) -> String {
        format!("{}.pref.{name}", self.app_id)
    }

    /// `<base>/<data folder>`.
    pub fn data_directory(&self, base: &Path) -> PathBuf {
        base.join(self.data_folder_name())
    }

    /// `<base>/<data folder>/dringg.sqlite`: the core database sits in the identity's own folder.
    pub fn database_path(&self, base: &Path) -> PathBuf {
        self.data_directory(base).join(Self::DATABASE_FILE_NAME)
    }
}

impl Default for AppIdentity {
    fn default() -> Self {
        AppIdentity::production()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // From MenuBarTests.PreferencesAndIdentityTests (testProductionIdentity..., testDevIdentity..., testMissingOrHostile...).
    #[test]
    fn production_identity_names() {
        let id = AppIdentity::production();
        assert!(id.is_production());
        assert_eq!(AppIdentity::default(), id);
        assert_eq!(id.app_id(), "org.dringg.phone.desktop");
        assert_eq!(id.credential_service(), "org.dringg.phone.desktop.sip");
        assert_eq!(id.data_folder_name(), "DringgPhoneDesktop");
        assert_eq!(id.log_subsystem(), "org.dringg.phone.desktop");
        let base = Path::new("/tmp/base");
        assert_eq!(id.data_directory(base), Path::new("/tmp/base/DringgPhoneDesktop"));
        assert_eq!(id.database_path(base), Path::new("/tmp/base/DringgPhoneDesktop/dringg.sqlite"));
    }

    #[test]
    fn dev_identity_is_disjoint_from_production() {
        let prod = AppIdentity::production();
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        assert_eq!(dev.data_folder_name(), "DringgPhoneDesktop.dev");
        assert_eq!(dev.credential_service(), "org.dringg.phone.desktop.dev.sip");
        assert_ne!(dev.credential_service(), prod.credential_service());
        assert_ne!(dev.data_folder_name(), prod.data_folder_name());
        assert_ne!(dev.pref_key("x"), prod.pref_key("x"));
        let base = Path::new("/tmp/base");
        assert!(!dev.data_directory(base).starts_with(prod.data_directory(base)), "not nested inside production data");
        assert_ne!(dev.database_path(base), prod.database_path(base));
        assert_eq!(dev.database_path(base), Path::new("/tmp/base/DringgPhoneDesktop.dev/dringg.sqlite"));
    }

    #[test]
    fn macos_app_id_is_not_the_desktop_production_id() {
        let mac = AppIdentity::new(Some("org.dringg.phone"));
        assert!(!mac.is_production());
        assert_ne!(mac.credential_service(), AppIdentity::production().credential_service());
        assert_ne!(mac.data_folder_name(), "DringgPhone");
    }

    #[test]
    fn missing_or_hostile_ids_never_fall_back_to_production() {
        assert_eq!(AppIdentity::new(None).app_id(), AppIdentity::UNBUNDLED);
        assert_eq!(AppIdentity::new(Some("  ")).app_id(), AppIdentity::UNBUNDLED);
        assert!(!AppIdentity::new(None).is_production());
        let evil = AppIdentity::new(Some("../../x/y z"));
        assert!(!evil.data_folder_name().contains('/'));
        assert!(!evil.is_production());
        assert!(!AppIdentity::new(Some("org.dringg.phone.desktop/../x")).data_folder_name().contains('/'));
        assert!(AppIdentity::new(Some("org.dringg.phone.desktop\n")).is_production(), "trimmed, still production");
        assert!(AppIdentity::new(Some(&"a".repeat(500))).app_id().len() <= 120);
        // Non-ASCII is replaced, never passed through.
        assert!(AppIdentity::new(Some("org.dringg.\u{202E}x")).app_id().is_ascii());
    }

    #[test]
    fn preference_keys_are_namespaced() {
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        assert_eq!(dev.pref_key("appearance"), "org.dringg.phone.desktop.dev.pref.appearance");
    }
}
