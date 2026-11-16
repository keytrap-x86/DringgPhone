//! The wall clock with the machine's real time zone (the core crate's `SystemClock` reports UTC). History rows say
//! "Today at 14:32" in local time.

use chrono::{Local, Offset, TimeZone};
use dringg_app_core::domain::Timestamp;
use dringg_app_core::platform::{Clock, SystemClock};

pub struct LocalClock;

/// Offset of the local zone from UTC in minutes at `millis` since the epoch (0 when the instant is out of range).
pub fn local_offset_minutes(millis: i64) -> i32 {
    Local
        .timestamp_millis_opt(millis)
        .single()
        .map(|t| t.offset().fix().local_minus_utc() / 60)
        .unwrap_or(0)
}

impl Clock for LocalClock {
    fn now(&self) -> Timestamp {
        SystemClock.now()
    }
    fn utc_offset_minutes(&self, at: Timestamp) -> i32 {
        local_offset_minutes(at.millis())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn offset_is_a_plausible_zone_offset() {
        let m = local_offset_minutes(1_600_000_000_000);
        assert!((-14 * 60..=14 * 60).contains(&m) && m % 15 == 0, "{m}");
        assert!(LocalClock.now().millis() > 1_600_000_000_000);
    }
}
