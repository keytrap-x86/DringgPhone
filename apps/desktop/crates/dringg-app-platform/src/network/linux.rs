//! Linux interface facts from sysfs and procfs (std only, no netlink): `/sys/class/net/<if>/{flags,operstate,type}`,
//! `/sys/class/net/<if>/wireless` (Wi-Fi), `/proc/net/route` (IPv4 default routes + metric), `/proc/net/ipv6_route`
//! (IPv6 default routes). Parsers are pure and unit-tested; `probe` reads the files.
//! Verification: parsers RUN on macOS and Linux; `probe` RUN in the Linux container (with a dummy interface up/down).

use super::{snapshot_from, InterfaceFacts};
use dringg_app_core::platform::{InterfaceKind, NetworkPathSnapshot};
use std::collections::HashMap;
use std::path::Path;

const IFF_UP: u32 = 0x1;
const ARPHRD_ETHER: u32 = 1;
const ARPHRD_LOOPBACK: u32 = 772;

/// IPv4 default routes: interface -> lowest metric. Columns: Iface Destination Gateway Flags RefCnt Use Metric Mask …
pub fn parse_proc_route(text: &str) -> HashMap<String, u32> {
    let mut out = HashMap::new();
    for line in text.lines().skip(1) {
        let c: Vec<&str> = line.split_whitespace().collect();
        if c.len() < 8 {
            continue;
        }
        let flags = u32::from_str_radix(c[3], 16).unwrap_or(0);
        if c[1] == "00000000" && c[7] == "00000000" && flags & 0x1 != 0 {
            let metric = c[6].parse().unwrap_or(u32::MAX);
            let e = out.entry(c[0].to_string()).or_insert(metric);
            *e = (*e).min(metric);
        }
    }
    out
}

/// IPv6 default routes: interface -> lowest metric. Columns: dest plen src splen nexthop metric refcnt use flags iface.
/// Reject routes (`RTF_REJECT` 0x200, the kernel's unreachable default on `lo`) are skipped.
pub fn parse_ipv6_route(text: &str) -> HashMap<String, u32> {
    let mut out = HashMap::new();
    for line in text.lines() {
        let c: Vec<&str> = line.split_whitespace().collect();
        if c.len() < 10 {
            continue;
        }
        let flags = u32::from_str_radix(c[8], 16).unwrap_or(0);
        if c[0].chars().all(|ch| ch == '0') && c[1] == "00" && flags & 0x1 != 0 && flags & 0x200 == 0 && c[9] != "lo" {
            let metric = u32::from_str_radix(c[5], 16).unwrap_or(u32::MAX);
            let e = out.entry(c[9].to_string()).or_insert(metric);
            *e = (*e).min(metric);
        }
    }
    out
}

/// One interface from its sysfs values.
pub fn interface_from(name: &str, flags: Option<&str>, operstate: Option<&str>, arp_type: Option<&str>, wireless: bool) -> (InterfaceKind, bool) {
    let flags = flags.and_then(|f| u32::from_str_radix(f.trim().trim_start_matches("0x"), 16).ok()).unwrap_or(0);
    let oper = operstate.map(str::trim).unwrap_or("unknown");
    let up = flags & IFF_UP != 0 && matches!(oper, "up" | "unknown");
    let t: u32 = arp_type.and_then(|t| t.trim().parse().ok()).unwrap_or(0);
    let kind = if t == ARPHRD_LOOPBACK || name == "lo" {
        InterfaceKind::Loopback
    } else if wireless {
        InterfaceKind::Wifi
    } else if name.starts_with("wwan") {
        InterfaceKind::Cellular
    } else if t == ARPHRD_ETHER {
        InterfaceKind::Wired
    } else {
        InterfaceKind::Other
    };
    (kind, up)
}

fn read(p: &Path) -> Option<String> {
    std::fs::read_to_string(p).ok()
}

/// Reads the facts of every interface.
pub fn facts() -> Vec<InterfaceFacts> {
    let v4 = read(Path::new("/proc/net/route")).map(|t| parse_proc_route(&t)).unwrap_or_default();
    let v6 = read(Path::new("/proc/net/ipv6_route")).map(|t| parse_ipv6_route(&t)).unwrap_or_default();
    let mut out = Vec::new();
    let Ok(dir) = std::fs::read_dir("/sys/class/net") else { return out };
    for e in dir.flatten() {
        let name = e.file_name().to_string_lossy().into_owned();
        let base = e.path();
        let (kind, up) = interface_from(&name, read(&base.join("flags")).as_deref(), read(&base.join("operstate")).as_deref(), read(&base.join("type")).as_deref(), base.join("wireless").exists() || base.join("phy80211").exists());
        let metric = v4.get(&name).copied().into_iter().chain(v6.get(&name).copied()).min().unwrap_or(u32::MAX);
        out.push(InterfaceFacts { default_v4: v4.contains_key(&name), default_v6: v6.contains_key(&name), name, kind, up, metric });
    }
    out
}

pub fn probe() -> NetworkPathSnapshot {
    snapshot_from(&facts())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn proc_route_parsing() {
        let t = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n\
eth0\t00000000\t0100A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n\
eth0\t0000A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n\
wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n\
wlan0\t00000000\t0101A8C0\t0003\t0\t0\t50\t00000000\t0\t0\t0\n\
down0\t00000000\t0101A8C0\t0002\t0\t0\t1\t00000000\t0\t0\t0\n";
        let r = parse_proc_route(t);
        assert_eq!(r.get("eth0"), Some(&100));
        assert_eq!(r.get("wlan0"), Some(&50), "lowest metric");
        assert!(!r.contains_key("down0"), "route not up");
        assert!(parse_proc_route("garbage\nonly two").is_empty());
    }

    #[test]
    fn ipv6_route_parsing() {
        let t = "00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 eth0\n\
fe800000000000000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0\n\
00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 ffffffff 00000001 00000000 00200200 lo\n";
        let r = parse_ipv6_route(t);
        assert_eq!(r.get("eth0"), Some(&0x400));
        assert_eq!(r.len(), 1, "the unreachable default on lo is skipped");
    }

    #[test]
    fn interface_kinds() {
        use InterfaceKind::*;
        assert_eq!(interface_from("lo", Some("0x9"), Some("unknown"), Some("772"), false), (Loopback, true));
        assert_eq!(interface_from("eth0", Some("0x1003"), Some("up"), Some("1"), false), (Wired, true));
        assert_eq!(interface_from("eth0", Some("0x1002"), Some("down"), Some("1"), false), (Wired, false));
        assert_eq!(interface_from("eth0", Some("0x1003"), Some("down\n"), Some("1"), false), (Wired, false), "no carrier");
        assert_eq!(interface_from("wlp2s0", Some("0x1003"), Some("up"), Some("1"), true), (Wifi, true));
        assert_eq!(interface_from("tun0", Some("0x1091"), Some("unknown"), Some("65534"), false), (Other, true));
        assert_eq!(interface_from("wwan0", Some("0x1"), Some("up"), Some("519"), false), (Cellular, true));
        assert_eq!(interface_from("x", None, None, None, false), (Other, false));
    }

    #[test]
    #[cfg(target_os = "linux")]
    fn probe_reads_this_machine() {
        let f = facts();
        assert!(f.iter().any(|i| i.kind == InterfaceKind::Loopback), "{f:?}");
        let _ = probe();
    }
}
