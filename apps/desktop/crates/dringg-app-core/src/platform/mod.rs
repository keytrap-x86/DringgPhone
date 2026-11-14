//! What the app needs from the operating system, as TRAITS only, each with an in-memory fake. The real
//! implementations (Windows Credential Locker / libsecret, toasts / org.freedesktop.Notifications, WASAPI / ALSA
//! hardware change sources, ...) live in later crates (`docs/architecture/platform-integrations.md`).

mod app_identity;
mod audio_hardware;
mod clock;
mod ids;
mod network;
mod notifier;
mod preferences;
mod secret_store;

pub use app_identity::*;
pub use audio_hardware::*;
pub use clock::*;
pub use ids::*;
pub use network::*;
pub use notifier::*;
pub use preferences::*;
pub use secret_store::*;
