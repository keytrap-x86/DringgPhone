// Package dns discovers the system DNS servers for the engine on Windows, where the core cannot (Rust `dns.rs` and
// `network/windows.rs::dns_candidates`). Elsewhere SystemServers is empty: the core reads /etc/resolv.conf itself.
//
// The filtering is a pure function (SelectServers) tested on every OS: unspecified, multicast, broadcast, IPv6
// link-local fe80::/10 (needs a scope id the core does not accept) and the legacy site-local fec0::/10 are skipped;
// duplicates removed, IPv4-mapped IPv6 written as IPv4, first MaxServers kept, order kept. Loopback servers are KEPT
// (as Rust: only the loopback ADAPTER is skipped, in Candidates). Known gap inherited from Rust: the list is passed
// at engine creation and never refreshed on a network change.
//
// Goroutines: SystemServers is a blocking Win32 call; call it off the UI thread (engine creation does).
package dns

import (
	"net/netip"
	"sort"
)

// MaxServers is the number of servers handed to the engine.
const MaxServers = 4

func usable(ip netip.Addr) bool {
	if ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if ip.Is4() {
		return ip != netip.AddrFrom4([4]byte{255, 255, 255, 255})
	}
	b := ip.As16()
	if b[0] == 0xfe && b[1]&0xc0 == 0x80 { // fe80::/10 link-local
		return false
	}
	if b[0] == 0xfe && b[1]&0xc0 == 0xc0 { // fec0::/10 site-local
		return false
	}
	return true
}

// SelectServers returns up to MaxServers unique usable servers as text (no scope id, no brackets).
func SelectServers(addrs []netip.Addr) []string {
	var out []netip.Addr
	for _, ip := range addrs {
		ip = ip.WithZone("")
		if ip.Is4In6() {
			ip = ip.Unmap()
		}
		if !ip.IsValid() || !usable(ip) {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || o == ip
		}
		if dup {
			continue
		}
		out = append(out, ip)
		if len(out) == MaxServers {
			break
		}
	}
	res := make([]string, len(out))
	for i, ip := range out {
		res[i] = ip.String()
	}
	return res
}

// Adapter is one network adapter as far as DNS discovery cares.
type Adapter struct {
	Name      string
	Up        bool
	Loopback  bool
	DefaultV4 bool
	DefaultV6 bool
	// Metric: lower is preferred (the IPv4 metric when there is an IPv4 gateway, else the IPv6 one).
	Metric uint32
	DNS    []netip.Addr
}

// Candidates lists the DNS servers of the up, non-loopback adapters, those with a default gateway first, then by
// metric (stable).
func Candidates(adapters []Adapter) []netip.Addr {
	var a []Adapter
	for _, x := range adapters {
		if x.Up && !x.Loopback {
			a = append(a, x)
		}
	}
	sort.SliceStable(a, func(i, j int) bool {
		gi, gj := a[i].DefaultV4 || a[i].DefaultV6, a[j].DefaultV4 || a[j].DefaultV6
		if gi != gj {
			return gi
		}
		return a[i].Metric < a[j].Metric
	})
	var out []netip.Addr
	for _, x := range a {
		out = append(out, x.DNS...)
	}
	return out
}

const (
	afInet  = 2
	afInet6 = 23
)

// ParseSockaddr reads a Windows SOCKADDR_IN (16 bytes) or SOCKADDR_IN6 (28 bytes) from raw bytes: the family is the
// first two bytes (little endian), SOCKADDR_IN carries the address at offset 4, SOCKADDR_IN6 at offset 8 and the
// scope id at 24 (dropped). A buffer shorter than the structure of its family is rejected.
func ParseSockaddr(raw []byte) (netip.Addr, bool) {
	if len(raw) < 2 {
		return netip.Addr{}, false
	}
	switch uint16(raw[0]) | uint16(raw[1])<<8 {
	case afInet:
		if len(raw) < 16 {
			return netip.Addr{}, false
		}
		return netip.AddrFrom4([4]byte(raw[4:8])), true
	case afInet6:
		if len(raw) < 28 {
			return netip.Addr{}, false
		}
		return netip.AddrFrom16([16]byte(raw[8:24])), true
	}
	return netip.Addr{}, false
}
