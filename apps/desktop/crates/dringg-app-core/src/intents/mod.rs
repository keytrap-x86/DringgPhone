//! User intents run against an [`EngineClient`](crate::engine::EngineClient), executor-agnostic: plain blocking functions
//! returning `Result<_, PresentableError>`. The [`Store`] holds the `AppState` behind a mutex with subscriber callbacks;
//! the GUI calls intents from a worker thread and re-renders from the subscriber. No threads of our own, no timers: time
//! is injected (`platform::Clock`) and timed behaviour (network coalescing, collapse of ended calls) is a pure decision
//! the caller polls.

mod accounts;
mod audio_model;
mod calls;
mod contacts_presence;
mod dial_pad;
mod history_model;
mod network;
mod store;
mod supervised;
#[cfg(test)]
mod tests;

pub use audio_model::AudioDeviceModel;
pub use calls::NotificationRoute;
pub use supervised::{Consultation, ConsultationPhase, SupervisedTransferModel};
pub use contacts_presence::{presence_account, ContactsPresence, PresenceSnapshot, MAX_CONTACT_PRESENCE};
pub use dial_pad::{DialPadModel, PadMode, TransferContact, TransferSheetModel};
pub use history_model::{account_for_call_back, HistoryModel};
pub use network::{NetworkCoordinator, PathChangePolicy};
pub use store::{account_title_in, Meta, Store, StoreConfig, Subscriber};

use crate::domain::PresentableError;

/// What an intent returns when it only needs to say whether it worked.
pub type IntentResult<T = ()> = Result<T, PresentableError>;

/// A ready-made store over fakes, for this crate's tests and for the tests of later crates (`test-util` feature).
#[cfg(any(test, feature = "test-util"))]
pub mod testkit {
    use super::*;
    use crate::domain::Event;
    use crate::engine::FakeEngine;
    use crate::platform::{AppIdentity, InMemoryPreferences, InMemorySecretStore, ManualClock};
    use std::sync::Arc;

    pub struct Rig {
        pub store: Arc<Store>,
        pub engine: Arc<FakeEngine>,
        pub secrets: Arc<InMemorySecretStore>,
        pub prefs: Arc<InMemoryPreferences>,
        pub clock: Arc<ManualClock>,
    }

    impl Rig {
        /// A store over fakes that is NOT started (engine status `Starting`).
        pub fn unstarted() -> Rig {
            let engine = Arc::new(FakeEngine::new());
            let secrets = Arc::new(InMemorySecretStore::new());
            let prefs = Arc::new(InMemoryPreferences::new());
            let clock = Arc::new(ManualClock::new(crate::domain::Timestamp::from_secs(1_000)));
            let store = Arc::new(Store::new(StoreConfig {
                engine: engine.clone(),
                clock: clock.clone(),
                secrets: secrets.clone(),
                prefs: prefs.clone(),
                identity: AppIdentity::new(Some("org.dringg.phone.desktop.test")),
            }));
            let weak = Arc::downgrade(&store);
            engine.set_event_sink(Arc::new(move |e| {
                if let Some(s) = weak.upgrade() {
                    s.apply_event(&e);
                }
            }));
            Rig { store, engine, secrets, prefs, clock }
        }
        /// Started: engine running, saved accounts restored.
        pub fn new() -> Rig {
            let r = Self::unstarted();
            r.store.start();
            r
        }
        pub fn send(&self, e: Event) {
            self.store.apply_event(&e);
        }
    }

    impl Default for Rig {
        fn default() -> Self {
            Self::new()
        }
    }
}
