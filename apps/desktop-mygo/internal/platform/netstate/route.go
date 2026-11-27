package netstate

import (
	"errors"
	"net"
	"runtime"
	"time"

	"dringgphone/desktop/internal/core/platform"
)

// RouteProbe is the portable probe for macOS, Windows and other systems: which interface the kernel picks for an
// IPv4 and for an IPv6 destination (an unconnected UDP socket's connect selects a route and sends nothing; RFC 5737 /
// RFC 3849 documentation addresses, as the Rust macOS probe). The interface that owns the chosen source address
// carries the default route.
//
// The snapshot's interface set contains ONLY those default-route interfaces, not every UP|RUNNING interface (about 26
// on a Mac: utun*, awdl0, llw0, anpi*, ap1, bridge0 ...). The core re-registers SIP on any change of the set
// (intents.ShouldTriggerPathChange), so an AirDrop, Private Relay or VPN helper interface flapping must not be in it;
// a full-tunnel VPN, which really takes the default route, is (its interface owns the chosen source address). What
// changes the snapshot: online <-> offline, the default route moving to another interface (Wi-Fi -> Ethernet, or
// between two interfaces that were both up), IPv4/IPv6 default-route support. What does not: tunnels and helpers
// that do not carry the default route, an address change on the same interface (DHCP renew; the old macOS probe
// tracked the address, this one tracks the interface, which is what the SIP transport is bound to).
//
// Interface kind: net.Interface carries no type, and deriving Wi-Fi/wired from the NAME is unreliable (macOS en0 is
// Wi-Fi on a laptop and Ethernet on a desktop; Windows names are localised), so Primary is InterfaceOther; the
// interface NAME in the set already makes Wi-Fi -> Ethernet a change. Metric is unknown (0). Parity gap against Rust's
// Windows GetAdaptersAddresses probe; a cgo-free better answer needs per-OS system calls.
//
// An error from net.Interfaces is returned, never turned into an empty (offline) snapshot: a transient failure must
// not produce an offline -> online transition. Source keeps its previous snapshot then.
func RouteProbe() (platform.NetworkPathSnapshot, error) { return systemEnv().probe() }

// ifaceInfo is one interface as the probe sees it (a seam for tests).
type ifaceInfo struct {
	Name  string
	Flags net.Flags
	Addrs []net.IP
	// AddrsErr: listing the addresses failed (Addrs is then empty or partial); probe turns "the chosen source is on
	// no interface" into an error instead of an offline snapshot.
	AddrsErr bool
}

type routeEnv struct {
	interfaces func() ([]ifaceInfo, error)
	source     func(network, to string) net.IP
}

func systemEnv() routeEnv { return routeEnv{interfaces: systemInterfaces, source: routeSource} }

func (e routeEnv) probe() (platform.NetworkPathSnapshot, error) {
	ifs, err := e.interfaces()
	if err != nil {
		return platform.NetworkPathSnapshot{}, err
	}
	v4, v6 := e.source("udp4", "192.0.2.1:9"), e.source("udp6", "[2001:db8::1]:9")
	if !listed(ifs, v4) || !listed(ifs, v6) {
		// A route was chosen but no interface owns its source address (an address list that failed, or an address
		// that went away between the two calls): not "offline", just an unreliable read. The caller keeps its
		// previous snapshot.
		return platform.NetworkPathSnapshot{}, errSourceUnmatched
	}
	return SnapshotFrom(routeFactsFrom(ifs, v4, v6)), nil
}

var errSourceUnmatched = errors.New("netstate: the chosen route source address is on no listed interface")

// listed reports whether the chosen source (nil = no route of that family, nothing to match) is an address of some
// interface in the table.
func listed(ifs []ifaceInfo, src net.IP) bool {
	if src == nil {
		return true
	}
	for _, i := range ifs {
		for _, ip := range i.Addrs {
			if ip.Equal(src) {
				return true
			}
		}
	}
	return false
}

func systemInterfaces() ([]ifaceInfo, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]ifaceInfo, 0, len(ifs))
	for _, i := range ifs {
		info := ifaceInfo{Name: i.Name, Flags: i.Flags}
		if addrs, err := i.Addrs(); err == nil {
			for _, a := range addrs {
				if ip, _, err := net.ParseCIDR(a.String()); err == nil {
					info.Addrs = append(info.Addrs, ip)
				}
			}
		} else {
			info.AddrsErr = true
		}
		out = append(out, info)
	}
	return out, nil
}

func routeSource(network, to string) net.IP {
	c, err := net.DialTimeout(network, to, time.Second)
	if err != nil {
		return nil
	}
	defer c.Close()
	a, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok || a.IP == nil || a.IP.IsUnspecified() {
		return nil
	}
	return a.IP
}

// routeFactsFrom keeps only the interfaces that own the chosen IPv4/IPv6 source address (pure, tested with fake
// interface tables). v4 and v6 may be nil (no route of that family).
func routeFactsFrom(ifs []ifaceInfo, v4, v6 net.IP) []InterfaceFacts {
	var out []InterfaceFacts
	for _, i := range ifs {
		up := i.Flags&net.FlagUp != 0 && i.Flags&net.FlagRunning != 0
		kind := platform.InterfaceOther
		if i.Flags&net.FlagLoopback != 0 {
			kind = platform.InterfaceLoopback
		}
		f := InterfaceFacts{Name: i.Name, Kind: kind, Up: up}
		for _, ip := range i.Addrs {
			f.DefaultV4 = f.DefaultV4 || (v4 != nil && ip.Equal(v4))
			f.DefaultV6 = f.DefaultV6 || (v6 != nil && ip.Equal(v6))
		}
		if f.DefaultV4 || f.DefaultV6 {
			out = append(out, f)
		}
	}
	return out
}

// SystemSource is the source of this OS (Rust `system_path_source`): Linux polls sysfs every 3 s; the others use
// RouteProbe every 5 s. subscribe is the MyGo trigger (MyGoTrigger in production, nil in tests); onError (optional)
// receives probe errors.
func SystemSource(subscribe func(nudge func()) (off func()), onError func(error)) *Source {
	return systemSourceForOS(runtime.GOOS, subscribe, onError)
}

func systemSourceForOS(goos string, subscribe func(nudge func()) (off func()), onError func(error)) *Source {
	if goos == "linux" {
		return NewSource(Options{Probe: LinuxProbe, Interval: 3 * time.Second, Debounce: 500 * time.Millisecond, Subscribe: subscribe, OnError: onError})
	}
	return NewSource(Options{ProbeE: RouteProbe, Interval: 5 * time.Second, Debounce: 500 * time.Millisecond, Subscribe: subscribe, OnError: onError})
}
