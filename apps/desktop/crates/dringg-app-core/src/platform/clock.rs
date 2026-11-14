use crate::domain::Timestamp;
use std::sync::atomic::{AtomicI64, Ordering};

/// Time is injected everywhere; nothing in this crate reads the system clock by itself.
pub trait Clock: Send + Sync {
    fn now(&self) -> Timestamp;
    /// Offset of the local time zone from UTC in minutes at `at` (used for "Today"/"Yesterday" and clock times).
    fn utc_offset_minutes(&self, at: Timestamp) -> i32;
}

/// The wall clock (standard library only). The time zone offset is UTC: a platform crate supplies the real one.
pub struct SystemClock;

impl Clock for SystemClock {
    fn now(&self) -> Timestamp {
        let ms = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_millis() as i64)
            .unwrap_or(0);
        Timestamp(ms)
    }
    fn utc_offset_minutes(&self, _at: Timestamp) -> i32 {
        0
    }
}

/// A clock the test moves by hand.
pub struct ManualClock {
    now: AtomicI64,
    offset: AtomicI64,
}

impl ManualClock {
    pub fn new(now: Timestamp) -> ManualClock {
        ManualClock { now: AtomicI64::new(now.0), offset: AtomicI64::new(0) }
    }
    pub fn set(&self, t: Timestamp) {
        self.now.store(t.0, Ordering::SeqCst);
    }
    pub fn advance_secs(&self, s: i64) {
        self.now.fetch_add(s * 1000, Ordering::SeqCst);
    }
    pub fn set_utc_offset_minutes(&self, m: i32) {
        self.offset.store(m as i64, Ordering::SeqCst);
    }
}

impl Clock for ManualClock {
    fn now(&self) -> Timestamp {
        Timestamp(self.now.load(Ordering::SeqCst))
    }
    fn utc_offset_minutes(&self, _at: Timestamp) -> i32 {
        self.offset.load(Ordering::SeqCst) as i32
    }
}
