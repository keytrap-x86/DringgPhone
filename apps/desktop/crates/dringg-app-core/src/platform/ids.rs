use crate::domain::Uuid;
use std::sync::atomic::{AtomicU64, Ordering};

/// Source of new account identities (random in production, sequential in tests).
pub trait IdGenerator: Send + Sync {
    fn new_uuid(&self) -> Uuid;
}

/// Deterministic ids for tests: 1, 2, 3, ...
#[derive(Default)]
pub struct SequentialIds(AtomicU64);

impl IdGenerator for SequentialIds {
    fn new_uuid(&self) -> Uuid {
        Uuid(0xA000_0000 + self.0.fetch_add(1, Ordering::SeqCst) as u128 + 1)
    }
}
