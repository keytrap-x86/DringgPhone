//! What the app needs from the phone engine, as a trait. The binding adapter (`crates/dringg-app-engine`, later)
//! implements it over the `dringg` crate; tests use [`FakeEngine`].
//!
//! Events are PUSHED: the adapter forwards every core event to `Store::apply_event` (on any thread). All methods
//! block briefly on the core thread, so a GUI calls intents off its UI thread.

use crate::domain::*;
pub mod gateway;

#[cfg(any(test, feature = "test-util"))]
mod fake;
#[cfg(any(test, feature = "test-util"))]
pub use fake::FakeEngine;

/// Maximum number of live calls the core accepts (`DG_MAX_CALLS`).
pub const MAX_CALLS: usize = 4;

pub trait EngineClient: Send + Sync {
    fn set_availability(&self, _availability: Availability) -> EngineResult<()> {
        Err(EngineError::new(ErrorKind::InvalidState, "Own availability is unsupported by this engine"))
    }
    /// `password` is forwarded to the engine only; it is never retained.
    fn add_account(&self, config: &AccountConfiguration, password: Option<&str>) -> EngineResult<AccountId>;
    fn remove_account(&self, id: AccountId) -> EngineResult<()>;
    fn remove_account_if_idle(&self, _id: AccountId) -> EngineResult<()> {
        Err(EngineError::new(ErrorKind::InvalidState, "Atomic account handoff unavailable"))
    }
    fn set_registered(&self, id: AccountId, registered: bool) -> EngineResult<()>;
    fn make_call(&self, account: AccountId, destination: &str) -> EngineResult<CallId>;
    fn subscribe_presence(&self, account: AccountId, destination: &str) -> EngineResult<PresenceId>;
    fn unsubscribe_presence(&self, id: PresenceId) -> EngineResult<()>;
    fn answer(&self, call: CallId) -> EngineResult<()>;
    fn hang_up(&self, call: CallId) -> EngineResult<()>;
    fn decline_incoming(&self, _call: CallId) -> EngineResult<()> {
        Err(EngineError::new(ErrorKind::InvalidState, "Branch-local rejection is unavailable"))
    }
    fn set_hold(&self, call: CallId, hold: bool) -> EngineResult<()>;
    fn set_mute(&self, call: CallId, mute: bool) -> EngineResult<()>;
    fn send_dtmf(&self, call: CallId, digits: &str) -> EngineResult<()>;
    /// Blind transfer (REFER). Progress arrives as `Event::CallTransfer`.
    fn transfer(&self, call: CallId, destination: &str) -> EngineResult<()>;
    fn transfer_attended(&self, call: CallId, consultation: CallId) -> EngineResult<()>;
    /// The network changed (or the machine woke up): the core re-registers and re-INVITEs live calls.
    fn handle_network_change(&self) -> EngineResult<()>;
    fn statistics(&self, call: CallId) -> EngineResult<CallStatistics>;

    // Persistence. All throw `InvalidState` when `persistence_status` is not `Enabled`.
    fn save_account(&self, account: &SavedAccount) -> EngineResult<Uuid>;
    fn saved_accounts(&self) -> EngineResult<Vec<SavedAccount>>;
    fn delete_saved_account(&self, uuid: Uuid) -> EngineResult<()>;
    fn history(&self, offset: usize, limit: usize) -> EngineResult<Vec<HistoryEntry>>;
    fn history_count(&self) -> EngineResult<usize>;
    fn delete_history_entry(&self, id: i64) -> EngineResult<()>;
    fn clear_history(&self) -> EngineResult<()>;
    fn persistence_status(&self) -> PersistenceStatus;
    fn tls_status(&self) -> TlsStatus;

    fn audio_devices(&self) -> EngineResult<Vec<AudioDevice>>;
    fn selected_audio_devices(&self) -> EngineResult<(AudioDeviceSelection, AudioDeviceSelection)>;
    fn set_audio_devices(&self, capture: AudioDeviceSelection, playback: AudioDeviceSelection) -> EngineResult<()>;
    fn refresh_audio_devices(&self) -> EngineResult<()>;

    /// Blocks about a second. Never call on a UI thread.
    fn shutdown(&self);
}

/// Stand-in used when the engine could not be created: every operation fails with a clear message.
pub struct NoEngine;

impl NoEngine {
    fn err<T>() -> EngineResult<T> {
        Err(EngineError::new(ErrorKind::InvalidState, crate::i18n::t(crate::i18n::Msg::ErrEngineNotRunning)))
    }
}

impl EngineClient for NoEngine {
    fn set_availability(&self, _: Availability) -> EngineResult<()> { Self::err() }
    fn add_account(&self, _: &AccountConfiguration, _: Option<&str>) -> EngineResult<AccountId> { Self::err() }
    fn remove_account(&self, _: AccountId) -> EngineResult<()> { Self::err() }
    fn set_registered(&self, _: AccountId, _: bool) -> EngineResult<()> { Self::err() }
    fn make_call(&self, _: AccountId, _: &str) -> EngineResult<CallId> { Self::err() }
    fn subscribe_presence(&self, _: AccountId, _: &str) -> EngineResult<PresenceId> { Self::err() }
    fn unsubscribe_presence(&self, _: PresenceId) -> EngineResult<()> { Self::err() }
    fn answer(&self, _: CallId) -> EngineResult<()> { Self::err() }
    fn hang_up(&self, _: CallId) -> EngineResult<()> { Self::err() }
    fn set_hold(&self, _: CallId, _: bool) -> EngineResult<()> { Self::err() }
    fn set_mute(&self, _: CallId, _: bool) -> EngineResult<()> { Self::err() }
    fn send_dtmf(&self, _: CallId, _: &str) -> EngineResult<()> { Self::err() }
    fn transfer(&self, _: CallId, _: &str) -> EngineResult<()> { Self::err() }
    fn transfer_attended(&self, _: CallId, _: CallId) -> EngineResult<()> { Self::err() }
    fn handle_network_change(&self) -> EngineResult<()> { Self::err() }
    fn statistics(&self, _: CallId) -> EngineResult<CallStatistics> { Self::err() }
    fn save_account(&self, _: &SavedAccount) -> EngineResult<Uuid> { Self::err() }
    fn saved_accounts(&self) -> EngineResult<Vec<SavedAccount>> { Self::err() }
    fn delete_saved_account(&self, _: Uuid) -> EngineResult<()> { Self::err() }
    fn history(&self, _: usize, _: usize) -> EngineResult<Vec<HistoryEntry>> { Self::err() }
    fn history_count(&self) -> EngineResult<usize> { Self::err() }
    fn delete_history_entry(&self, _: i64) -> EngineResult<()> { Self::err() }
    fn clear_history(&self) -> EngineResult<()> { Self::err() }
    fn persistence_status(&self) -> PersistenceStatus { PersistenceStatus::Unknown }
    fn tls_status(&self) -> TlsStatus { TlsStatus::Unknown }
    fn audio_devices(&self) -> EngineResult<Vec<AudioDevice>> { Self::err() }
    fn selected_audio_devices(&self) -> EngineResult<(AudioDeviceSelection, AudioDeviceSelection)> { Self::err() }
    fn set_audio_devices(&self, _: AudioDeviceSelection, _: AudioDeviceSelection) -> EngineResult<()> { Self::err() }
    fn refresh_audio_devices(&self) -> EngineResult<()> { Self::err() }
    fn shutdown(&self) {}
}
