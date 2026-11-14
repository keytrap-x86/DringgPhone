//! `NetworkPathSource` implementations: they report path snapshots to the core crate's `NetworkCoordinator`, which
//! decides (`PathChangePolicy`, coalescing) when to call `Store::handle_network_change`.
//!
//! | OS | Source | Verification |
//! |---|---|---|
//! | Windows | `NotifyIpInterfaceChange` + `NotifyUnicastIpAddressChange` (iphlpapi; callbacks on a system thread only wake our worker), snapshot from `GetAdaptersAddresses` (oper status, interface type, default gateways, metrics), debounced 500 ms | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME |
//! | Linux | POLLING every 3 s of `/sys/class/net/*/{flags,operstate,type,wireless}` + `/proc/net/route` + `/proc/net/ipv6_route` (documented fallback: an rtnetlink socket needs `libc` or a netlink crate, neither is approved; `std` cannot open `AF_NETLINK`) | RUN in the Linux container (incl. a dummy interface brought up and down) |
//! | macOS (development) | coarse POLLING every 5 s: whether the kernel has an IPv4 / IPv6 route (an unconnected UDP socket's `connect`, which sends nothing) and a hash of the chosen source address | RUN on macOS (unit test of the probe; the source itself is off in `--no-os-integration` runs) |
//!
//! Snapshots carry interface NAMES only for comparison, never addresses (the macOS probe hashes the source address).

/// Parsers for Linux sysfs/procfs (pure; compiled everywhere so their tests run on every host).
pub mod linux;
#[cfg(windows)]
pub mod windows;

use dringg_app_core::platform::{InterfaceKind, NetworkPathSnapshot, NetworkPathSource};
use std::collections::BTreeSet;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// What the OS says about one interface.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct InterfaceFacts {
    pub name: String,
    pub kind: InterfaceKind,
    pub up: bool,
    pub default_v4: bool,
    pub default_v6: bool,
    /// Route/interface metric (lower = preferred).
    pub metric: u32,
}

/// The classifier glue: interface facts -> the snapshot the core compares. Satisfied when an up, non-loopback
/// interface has a default route; the primary kind is that of the default route with the lowest metric; the names are
/// all up, non-loopback interfaces (a VPN coming up changes the set).
pub fn snapshot_from(facts: &[InterfaceFacts]) -> NetworkPathSnapshot {
    let usable: Vec<&InterfaceFacts> = facts.iter().filter(|f| f.up && f.kind != InterfaceKind::Loopback).collect();
    let mut routed: Vec<&&InterfaceFacts> = usable.iter().filter(|f| f.default_v4 || f.default_v6).collect();
    routed.sort_by(|a, b| a.metric.cmp(&b.metric).then(a.name.cmp(&b.name)));
    NetworkPathSnapshot {
        satisfied: !routed.is_empty(),
        primary: routed.first().map(|f| f.kind),
        interface_names: usable.iter().map(|f| f.name.clone()).collect::<BTreeSet<_>>(),
        supports_ipv4: routed.iter().any(|f| f.default_v4),
        supports_ipv6: routed.iter().any(|f| f.default_v6),
    }
}

type PathCb = Box<dyn Fn(NetworkPathSnapshot) + Send + Sync>;
type Probe = Arc<dyn Fn() -> NetworkPathSnapshot + Send + Sync>;

/// Calls `probe` every `interval` on its own thread and reports the first snapshot (the coordinator's baseline) and
/// then every CHANGED one.
pub struct PollingPathSource {
    interval: Duration,
    probe: Probe,
    stop: Mutex<Option<Arc<AtomicBool>>>,
}

impl PollingPathSource {
    pub fn new(interval: Duration, probe: Probe) -> Self {
        PollingPathSource { interval, probe, stop: Mutex::new(None) }
    }
}

impl NetworkPathSource for PollingPathSource {
    fn start(&self, callback: PathCb) {
        let stop = Arc::new(AtomicBool::new(false));
        if let Ok(mut g) = self.stop.lock() {
            if let Some(old) = g.replace(stop.clone()) {
                old.store(true, Ordering::SeqCst);
            }
        }
        let (probe, interval) = (self.probe.clone(), self.interval);
        let _ = std::thread::Builder::new().name("dringg-netpoll".into()).spawn(move || {
            let mut last = probe();
            callback(last.clone());
            loop {
                std::thread::sleep(interval);
                if stop.load(Ordering::SeqCst) {
                    break;
                }
                let s = probe();
                if s != last {
                    callback(s.clone());
                    last = s;
                }
            }
        });
    }
    fn stop(&self) {
        if let Ok(mut g) = self.stop.lock() {
            if let Some(s) = g.take() {
                s.store(true, Ordering::SeqCst);
            }
        }
    }
}

/// macOS development probe (std only): is there an IPv4 / IPv6 route, and through which source address (hashed).
#[cfg(target_os = "macos")]
pub fn coarse_probe() -> NetworkPathSnapshot {
    use std::hash::{Hash, Hasher};
    use std::net::UdpSocket;
    // Documentation addresses (RFC 5737 / RFC 3849): `connect` on UDP only selects a route; nothing is sent.
    let route = |bind: &str, to: &str| -> Option<std::net::IpAddr> {
        let s = UdpSocket::bind(bind).ok()?;
        s.connect(to).ok()?;
        Some(s.local_addr().ok()?.ip()).filter(|ip| !ip.is_unspecified())
    };
    let v4 = route("0.0.0.0:0", "192.0.2.1:9");
    let v6 = route("[::]:0", "[2001:db8::1]:9");
    let mut names = BTreeSet::new();
    for (tag, ip) in [("v4", v4), ("v6", v6)] {
        if let Some(ip) = ip {
            let mut h = std::collections::hash_map::DefaultHasher::new();
            ip.hash(&mut h);
            names.insert(format!("{tag}-{:08x}", h.finish() as u32));
        }
    }
    NetworkPathSnapshot { satisfied: v4.is_some() || v6.is_some(), primary: (v4.is_some() || v6.is_some()).then_some(InterfaceKind::Other), interface_names: names, supports_ipv4: v4.is_some(), supports_ipv6: v6.is_some() }
}

/// The path source of this OS.
pub fn system_path_source() -> Box<dyn NetworkPathSource> {
    #[cfg(target_os = "linux")]
    {
        Box::new(PollingPathSource::new(Duration::from_secs(3), Arc::new(linux::probe)))
    }
    #[cfg(target_os = "macos")]
    {
        Box::new(PollingPathSource::new(Duration::from_secs(5), Arc::new(coarse_probe)))
    }
    #[cfg(windows)]
    {
        Box::new(windows::WindowsPathSource::new())
    }
    #[cfg(not(any(target_os = "linux", target_os = "macos", windows)))]
    {
        Box::new(PollingPathSource::new(Duration::from_secs(5), Arc::new(|| NetworkPathSnapshot::new(true))))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::intents::PathChangePolicy;

    fn f(name: &str, kind: InterfaceKind, up: bool, v4: bool, v6: bool, metric: u32) -> InterfaceFacts {
        InterfaceFacts { name: name.into(), kind, up, default_v4: v4, default_v6: v6, metric }
    }

    #[test]
    fn classifier_glue_table() {
        use InterfaceKind::*;
        let lo = f("lo", Loopback, true, false, false, 0);
        let none = snapshot_from(std::slice::from_ref(&lo));
        assert!(!none.satisfied && none.primary.is_none() && none.interface_names.is_empty());
        let wifi = snapshot_from(&[lo.clone(), f("wlan0", Wifi, true, true, false, 600)]);
        assert!(wifi.satisfied);
        assert_eq!(wifi.primary, Some(Wifi));
        assert_eq!((wifi.supports_ipv4, wifi.supports_ipv6), (true, false));
        let both = snapshot_from(&[f("wlan0", Wifi, true, true, false, 600), f("eth0", Wired, true, true, true, 100)]);
        assert_eq!(both.primary, Some(Wired), "lowest metric wins");
        assert_eq!(both.interface_names.len(), 2);
        let down = snapshot_from(&[f("eth0", Wired, false, true, true, 100)]);
        assert!(!down.satisfied, "a down interface does not count");
        let no_route = snapshot_from(&[f("eth0", Wired, true, false, false, 100)]);
        assert!(!no_route.satisfied, "up without a default route");
        // Glue -> the core's policy: wifi -> wired triggers; a VPN interface appearing triggers; identical does not.
        assert!(PathChangePolicy::should_trigger(&wifi, &both));
        let vpn = snapshot_from(&[lo, f("wlan0", Wifi, true, true, false, 600), f("tun0", Other, true, false, false, 50)]);
        assert!(PathChangePolicy::should_trigger(&wifi, &vpn));
        assert!(!PathChangePolicy::should_trigger(&wifi, &wifi.clone()));
        assert!(PathChangePolicy::should_trigger(&none, &wifi));
    }

    #[test]
    fn polling_reports_baseline_then_changes_only() {
        let n = Arc::new(std::sync::atomic::AtomicUsize::new(0));
        let n2 = n.clone();
        let probe: Probe = Arc::new(move || {
            let i = n2.fetch_add(1, Ordering::SeqCst);
            NetworkPathSnapshot::new(i >= 3)
        });
        let src = PollingPathSource::new(Duration::from_millis(5), probe);
        let seen = Arc::new(Mutex::new(Vec::new()));
        let s2 = seen.clone();
        src.start(Box::new(move |s| s2.lock().unwrap().push(s.satisfied)));
        let t = std::time::Instant::now();
        while seen.lock().unwrap().len() < 2 && t.elapsed() < Duration::from_secs(5) {
            std::thread::sleep(Duration::from_millis(5));
        }
        src.stop();
        assert_eq!(&seen.lock().unwrap()[..2], &[false, true]);
    }

    #[test]
    #[cfg(target_os = "macos")]
    fn macos_coarse_probe_runs_and_reveals_no_address() {
        let s = coarse_probe();
        for n in &s.interface_names {
            assert!(n.starts_with("v4-") || n.starts_with("v6-"));
            assert!(!n.contains('.') && !n.contains(':'), "no address in {n}");
        }
    }
}
