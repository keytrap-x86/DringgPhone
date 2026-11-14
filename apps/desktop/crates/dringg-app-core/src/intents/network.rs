//! Turns path updates and wake notifications into `Store::handle_network_change` calls and keeps the store's network
//! status current. Pure decision logic with injected time: the caller feeds events and polls `poll(now)` (a timer or the
//! UI loop), nothing here sleeps. Ported from `NetworkPath.swift` and `NetworkMonitor.swift`.
//!
//! - The first path report only sets the baseline (and the online/offline state); it never triggers.
//! - Later reports trigger when `PathChangePolicy` says so. Triggers (path changes and wakes) are coalesced: the first one
//!   opens a window of `coalesce_secs` (about 1 s) and one call is made when it ends. The core debounces again (500 ms).
//! - A call is skipped when the path is unsatisfied at the end of the window; the return of connectivity triggers.

use super::Store;
use crate::domain::Timestamp;
use crate::platform::NetworkPathSnapshot;

/// Which path updates warrant `handle_network_change`.
pub struct PathChangePolicy;

impl PathChangePolicy {
    /// True when the usable path changed in a way that can leave the SIP sockets dead:
    /// - unsatisfied -> satisfied (connectivity returned);
    /// - while satisfied: another primary interface type, another set of available interface names, or a different
    ///   IPv4/IPv6 support.
    ///
    /// Becoming unsatisfied does not trigger (there is nothing to re-register on; the return does), and an update that is
    /// identical in these respects (sources repeat updates for cost or constraint changes) does not either.
    pub fn should_trigger(old: &NetworkPathSnapshot, new: &NetworkPathSnapshot) -> bool {
        if !new.satisfied {
            return false;
        }
        if !old.satisfied {
            return true;
        }
        old.primary != new.primary
            || old.interface_names != new.interface_names
            || old.supports_ipv4 != new.supports_ipv4
            || old.supports_ipv6 != new.supports_ipv6
    }
}

#[derive(Debug)]
pub struct NetworkCoordinator {
    coalesce_secs: f64,
    started: bool,
    last: Option<NetworkPathSnapshot>,
    /// End of the open coalescing window.
    pending: Option<Timestamp>,
    trigger_count: usize,
}

impl NetworkCoordinator {
    pub fn new(coalesce_secs: f64) -> Self {
        NetworkCoordinator { coalesce_secs, started: false, last: None, pending: None, trigger_count: 0 }
    }
    pub fn start(&mut self) {
        self.started = true;
    }
    pub fn stop(&mut self) {
        self.started = false;
        self.pending = None;
    }
    /// Number of `handle_network_change` requests made so far (tests, diagnostics).
    pub fn trigger_count(&self) -> usize {
        self.trigger_count
    }
    /// When the caller should poll next (`None` = nothing pending).
    pub fn next_deadline(&self) -> Option<Timestamp> {
        self.pending
    }

    /// A path report from the OS.
    pub fn receive_path(&mut self, store: &Store, snapshot: NetworkPathSnapshot, now: Timestamp) {
        if !self.started {
            return;
        }
        let previous = self.last.replace(snapshot.clone());
        store.set_network(snapshot.status());
        let Some(previous) = previous else { return }; // baseline
        if PathChangePolicy::should_trigger(&previous, &snapshot) {
            self.request(now);
        }
    }

    /// The machine woke from sleep.
    pub fn receive_wake(&mut self, now: Timestamp) {
        if self.started {
            self.request(now);
        }
    }

    fn request(&mut self, now: Timestamp) {
        if self.pending.is_none() {
            self.pending = Some(now.plus_secs(self.coalesce_secs));
        }
    }

    /// `true` when the window ended and the engine must be told now (counted). Skipped when the path is unsatisfied.
    pub fn poll(&mut self, now: Timestamp) -> bool {
        match self.pending {
            Some(deadline) if now >= deadline => {
                self.pending = None;
                if !self.last.as_ref().map(|l| l.satisfied).unwrap_or(true) {
                    return false;
                }
                self.trigger_count += 1;
                true
            }
            _ => false,
        }
    }

    /// `poll` + the engine call (best effort: the result is returned for logging, not shown).
    pub fn poll_and_run(&mut self, store: &Store, now: Timestamp) -> bool {
        if self.poll(now) {
            let _ = store.handle_network_change();
            true
        } else {
            false
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::intents::testkit::Rig;
    use crate::platform::{InterfaceKind, NetworkStatus};

    fn snap(sat: bool, primary: Option<InterfaceKind>, names: &[&str], v4: bool, v6: bool) -> NetworkPathSnapshot {
        NetworkPathSnapshot {
            satisfied: sat,
            primary,
            interface_names: names.iter().map(|s| s.to_string()).collect(),
            supports_ipv4: v4,
            supports_ipv6: v6,
        }
    }
    fn wifi() -> NetworkPathSnapshot { snap(true, Some(InterfaceKind::Wifi), &["en0"], true, true) }
    fn wifi_other_names() -> NetworkPathSnapshot { snap(true, Some(InterfaceKind::Wifi), &["en0", "utun4"], true, true) }
    fn ethernet() -> NetworkPathSnapshot { snap(true, Some(InterfaceKind::Wired), &["en5"], true, true) }
    fn down() -> NetworkPathSnapshot { snap(false, None, &[], true, true) }
    fn wifi_v4() -> NetworkPathSnapshot { snap(true, Some(InterfaceKind::Wifi), &["en0"], true, false) }
    fn wifi_v6() -> NetworkPathSnapshot { snap(true, Some(InterfaceKind::Wifi), &["en0"], false, true) }

    // From NetworkTests.PathChangePolicyTests.testClassifierTable.
    #[test]
    fn classifier_table() {
        let rows: Vec<(&str, NetworkPathSnapshot, NetworkPathSnapshot, bool)> = vec![
            ("identical update", wifi(), wifi(), false),
            ("unsatisfied -> satisfied", down(), wifi(), true),
            ("satisfied -> unsatisfied", wifi(), down(), false),
            ("unsatisfied -> unsatisfied", down(), down(), false),
            ("unsatisfied (other interfaces) -> unsatisfied", down(), snap(false, Some(InterfaceKind::Wifi), &["en0"], true, true), false),
            ("wifi -> ethernet (type and names)", wifi(), ethernet(), true),
            ("same type, other interface set", wifi(), wifi_other_names(), true),
            ("same names, other primary type", wifi(), snap(true, Some(InterfaceKind::Other), &["en0"], true, true), true),
            ("IPv6 lost", wifi(), wifi_v4(), true),
            ("IPv4 lost", wifi(), wifi_v6(), true),
            ("IPv6 regained", wifi_v4(), wifi(), true),
        ];
        for (name, old, new, expected) in rows {
            assert_eq!(PathChangePolicy::should_trigger(&old, &new), expected, "{name}");
        }
        assert_eq!(wifi().status(), NetworkStatus::Online);
        assert_eq!(down().status(), NetworkStatus::Offline);
    }

    const T0: Timestamp = Timestamp::from_secs(1_000);
    fn make() -> (Rig, NetworkCoordinator) {
        let mut c = NetworkCoordinator::new(1.0);
        c.start();
        (Rig::new(), c)
    }
    fn changes(r: &Rig) -> usize {
        r.engine.calls().iter().filter(|c| *c == "handleNetworkChange").count()
    }

    // From testFirstReportNeverTriggers.
    #[test]
    fn first_report_never_triggers() {
        let (r, mut c) = make();
        c.receive_path(&r.store, wifi(), T0);
        assert_eq!(r.store.state().network, NetworkStatus::Online);
        assert!(!c.poll_and_run(&r.store, T0.plus_secs(10.0)));
        assert_eq!(changes(&r), 0);
        let (r2, mut c2) = make();
        c2.receive_path(&r2.store, down(), T0);
        assert_eq!(r2.store.state().network, NetworkStatus::Offline);
        assert!(!c2.poll_and_run(&r2.store, T0.plus_secs(10.0)));
        assert_eq!(changes(&r2), 0);
    }

    // From testIdenticalUpdatesDoNotTrigger.
    #[test]
    fn identical_updates_do_not_trigger() {
        let (r, mut c) = make();
        for _ in 0..3 {
            c.receive_path(&r.store, wifi(), T0);
        }
        assert_eq!(c.next_deadline(), None);
        assert!(!c.poll_and_run(&r.store, T0.plus_secs(10.0)));
        assert_eq!(changes(&r), 0);
    }

    // From testOfflineThenOnlineSetsStateAndTriggersOnce.
    #[test]
    fn offline_then_online_sets_state_and_triggers_once() {
        let (r, mut c) = make();
        c.receive_path(&r.store, wifi(), T0);
        c.receive_path(&r.store, down(), T0.plus_secs(1.0));
        assert_eq!(r.store.state().network, NetworkStatus::Offline);
        assert!(!c.poll_and_run(&r.store, T0.plus_secs(10.0)));
        assert_eq!(changes(&r), 0, "going offline does not call the core");
        c.receive_path(&r.store, wifi(), T0.plus_secs(20.0));
        assert_eq!(r.store.state().network, NetworkStatus::Online);
        assert!(!c.poll_and_run(&r.store, T0.plus_secs(20.5)), "the window is still open");
        assert!(c.poll_and_run(&r.store, T0.plus_secs(21.0)));
        assert!(!c.poll_and_run(&r.store, T0.plus_secs(30.0)));
        assert_eq!((changes(&r), c.trigger_count()), (1, 1));
    }

    // From testBurstIsCoalescedIntoOneCall.
    #[test]
    fn burst_is_coalesced_into_one_call() {
        let (r, mut c) = make();
        c.receive_path(&r.store, wifi(), T0);
        for (i, s) in [ethernet(), wifi(), wifi_v4(), wifi()].into_iter().enumerate() {
            c.receive_path(&r.store, s, T0.plus_secs(0.1 * (i + 1) as f64));
        }
        c.receive_wake(T0.plus_secs(0.6));
        assert_eq!(c.next_deadline(), Some(T0.plus_secs(1.1)), "the window opened by the first trigger");
        assert!(c.poll_and_run(&r.store, T0.plus_secs(1.2)));
        assert!(!c.poll_and_run(&r.store, T0.plus_secs(5.0)));
        assert_eq!(changes(&r), 1);
        // A later change starts a new window.
        c.receive_path(&r.store, ethernet(), T0.plus_secs(6.0));
        assert!(c.poll_and_run(&r.store, T0.plus_secs(7.0)));
        assert_eq!(changes(&r), 2);
    }

    // From testWakeCallsOnce / testWakeWhileOfflineIsSkipped / testStopStopsSources.
    #[test]
    fn wake_calls_once_is_skipped_offline_and_stop_stops() {
        let (r, mut c) = make();
        c.receive_path(&r.store, wifi(), T0);
        c.receive_wake(T0.plus_secs(1.0));
        assert!(c.poll_and_run(&r.store, T0.plus_secs(3.0)));
        assert_eq!(changes(&r), 1);
        let (r2, mut c2) = make();
        c2.receive_path(&r2.store, wifi(), T0);
        c2.receive_path(&r2.store, down(), T0.plus_secs(0.1));
        c2.receive_wake(T0.plus_secs(0.2));
        assert!(!c2.poll_and_run(&r2.store, T0.plus_secs(5.0)), "wake while offline is skipped");
        assert_eq!(changes(&r2), 0);
        let (r3, mut c3) = make();
        c3.receive_path(&r3.store, wifi(), T0);
        c3.stop();
        c3.receive_wake(T0);
        c3.receive_path(&r3.store, ethernet(), T0);
        assert!(!c3.poll_and_run(&r3.store, T0.plus_secs(5.0)));
        assert_eq!(changes(&r3), 0);
    }

    // From testNetworkChangeWithoutEngineIsHarmless.
    #[test]
    fn network_change_without_engine_is_harmless() {
        let r = Rig::unstarted();
        let mut c = NetworkCoordinator::new(1.0);
        c.start();
        c.receive_path(&r.store, wifi(), T0);
        c.receive_path(&r.store, ethernet(), T0);
        assert!(c.poll_and_run(&r.store, T0.plus_secs(2.0)), "the decision is made; the engine call fails quietly");
        assert!(r.engine.calls().is_empty());
        assert_eq!(r.store.state().last_error, None, "not shown: best-effort nudge");
    }
}
