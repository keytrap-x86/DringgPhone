//! OS adapters for the `dringg_app_core::platform` traits that this slice needs: preferences (std file), the credential
//! store (GPUI's credential API behind an async bridge), random account ids (std), per-OS folders (std).
//! Not here yet (deferred, see README): notifications, tray, network path source, audio hot-plug source.

pub mod clock;
pub mod contacts_file;
pub mod dirs;
pub mod ids;
pub mod prefs_file;
pub mod secret_store;

pub use clock::LocalClock;
pub use ids::RandomIds;
pub use prefs_file::FilePreferences;
pub use secret_store::CredentialSecretStore;
