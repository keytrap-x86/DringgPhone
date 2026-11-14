//! DNS servers for the engine on Windows, where the core cannot discover them (`docs/architecture/sip-engine.md`
//! section 5, S-4): `GetAdaptersAddresses` → up to 4 unique servers in the textual form the core's `dns_servers` parser
//! accepts (`a.b.c.d` or a bare IPv6 literal, joined with `,` by the binding).
//!
//! Filtering ([`select_servers`], pure, RUN in unit tests): unspecified (`0.0.0.0`, `::`), multicast, IPv6 link-local
//! `fe80::/10` (needs a scope id the core does not accept) and the legacy site-local defaults `fec0::/10`
//! (`fec0:0:0:ffff::1..3`) are skipped; duplicates removed; order kept (adapters with a default gateway first, by metric).
//!
//! Known gap (core limitation, not worked around): the binding passes the list at engine creation; an explicit list is
//! never refreshed by `handle_network_change`. The UI re-reads it on network change and logs when it differs; using
//! the new list needs an app restart (or a future core ABI addition).
//!
//! | OS | `system_dns_servers()` | Verification |
//! |---|---|---|
//! | Windows | adapters' DNS servers through [`select_servers`] | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME |
//! | macOS, Linux | empty: the core reads `/etc/resolv.conf` itself | RUN |

use std::net::IpAddr;

pub const MAX_SERVERS: usize = 4;

fn usable(ip: &IpAddr) -> bool {
    match ip {
        IpAddr::V4(v4) => !v4.is_unspecified() && !v4.is_multicast() && !v4.is_broadcast(),
        IpAddr::V6(v6) => {
            let seg0 = v6.segments()[0];
            !v6.is_unspecified() && !v6.is_multicast() && (seg0 & 0xffc0) != 0xfe80 && (seg0 & 0xffc0) != 0xfec0
        }
    }
}

/// Up to [`MAX_SERVERS`] unique usable servers, as text (IPv4-mapped IPv6 is written as IPv4).
pub fn select_servers<I: IntoIterator<Item = IpAddr>>(addrs: I) -> Vec<String> {
    let mut out: Vec<IpAddr> = Vec::new();
    for ip in addrs {
        let ip = match ip {
            IpAddr::V6(v6) => v6.to_ipv4_mapped().map(IpAddr::V4).unwrap_or(ip),
            v4 => v4,
        };
        if usable(&ip) && !out.contains(&ip) {
            out.push(ip);
            if out.len() == MAX_SERVERS {
                break;
            }
        }
    }
    out.into_iter().map(|ip| ip.to_string()).collect()
}

/// The servers to hand to the engine on this OS.
pub fn system_dns_servers() -> Vec<String> {
    #[cfg(windows)]
    {
        select_servers(crate::network::windows::dns_candidates())
    }
    #[cfg(not(windows))]
    {
        Vec::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ips(list: &[&str]) -> Vec<IpAddr> {
        list.iter().map(|s| s.parse().unwrap()).collect()
    }

    #[test]
    fn filtering_and_formatting_table() {
        let rows: Vec<(Vec<&str>, Vec<&str>)> = vec![
            (vec!["192.168.1.1", "8.8.8.8"], vec!["192.168.1.1", "8.8.8.8"]),
            (vec!["0.0.0.0", "::", "1.1.1.1"], vec!["1.1.1.1"]),
            (vec!["fec0:0:0:ffff::1", "fec0:0:0:ffff::2", "fec0:0:0:ffff::3", "2001:4860:4860::8888"], vec!["2001:4860:4860::8888"]),
            (vec!["fe80::1", "9.9.9.9"], vec!["9.9.9.9"]),
            (vec!["224.0.0.251", "ff02::fb", "255.255.255.255"], vec![]),
            (vec!["8.8.8.8", "8.8.8.8", "::ffff:8.8.8.8", "8.8.4.4"], vec!["8.8.8.8", "8.8.4.4"]),
            (vec!["1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9"], vec!["1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4"]),
            (vec!["127.0.0.1"], vec!["127.0.0.1"]),
            (vec!["2606:4700:4700::1111"], vec!["2606:4700:4700::1111"]),
        ];
        for (input, want) in rows {
            assert_eq!(select_servers(ips(&input)), want, "{input:?}");
        }
    }

    #[test]
    fn output_is_what_the_core_parser_accepts() {
        // The core accepts "a.b.c.d" or an unbracketed IPv6 literal (no port, no scope, no whitespace), 1..4 entries,
        // the joined list at most 512 bytes.
        let out = select_servers(ips(&["2001:db8:ffff:ffff:ffff:ffff:ffff:fffe", "2001:db8::1", "10.0.0.1", "10.0.0.2"]));
        assert_eq!(out.len(), 4);
        let joined = out.join(",");
        assert!(joined.len() <= 512);
        assert!(!joined.contains(' ') && !joined.contains('%') && !joined.contains('['));
        for s in out {
            assert!(s.parse::<IpAddr>().is_ok());
        }
    }

    #[test]
    #[cfg(not(windows))]
    fn non_windows_lets_the_core_discover() {
        assert!(system_dns_servers().is_empty());
    }
}
