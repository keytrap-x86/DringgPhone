//! Random account identities with std only: 128 bits from two `RandomState` SipHash keys (seeded once per process from
//! the OS random source by std) mixed with the time and a counter, formatted as a version-4 UUID. An account id is an
//! identity, not a secret: uniqueness is what matters here. (A `getrandom`/`uuid` crate would be the textbook choice;
//! not needed for this.)

use dringg_app_core::domain::Uuid;
use dringg_app_core::platform::IdGenerator;
use std::collections::hash_map::RandomState;
use std::hash::{BuildHasher, Hasher};
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{SystemTime, UNIX_EPOCH};

#[derive(Default)]
pub struct RandomIds {
    counter: AtomicU64,
}

impl RandomIds {
    pub fn new() -> Self {
        Self::default()
    }
    fn word(&self, salt: u64) -> u64 {
        let mut h = RandomState::new().build_hasher();
        let now = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_nanos())
            .unwrap_or(0);
        h.write_u128(now);
        h.write_u64(self.counter.fetch_add(1, Ordering::Relaxed));
        h.write_u64(salt);
        h.write_u32(std::process::id());
        h.finish()
    }
}

impl IdGenerator for RandomIds {
    fn new_uuid(&self) -> Uuid {
        let mut b = [0u8; 16];
        b[..8].copy_from_slice(&self.word(0x5eed_0001).to_be_bytes());
        b[8..].copy_from_slice(&self.word(0x5eed_0002).to_be_bytes());
        Uuid::from_random_bytes(b)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ids_are_v4_and_distinct() {
        let g = RandomIds::new();
        let ids: std::collections::HashSet<Uuid> = (0..1000).map(|_| g.new_uuid()).collect();
        assert_eq!(ids.len(), 1000);
        let s = ids.iter().next().unwrap().to_string();
        assert_eq!(&s[14..15], "4");
    }
}
