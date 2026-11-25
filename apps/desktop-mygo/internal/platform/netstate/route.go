package netstate

import (
	"net"
	"runtime"
	"time"

	"dringgphone/desktop/internal/core/platform"
)

// RouteProbe is the portable probe for macOS, Windows and other systems: which up, non-loopback interfaces exist
// (net.Interfaces) and which one the kernel picks for an IPv4 and an IPv6 destination (an unconnected UDP socket's
// connect selects a route and sends nothing; RFC 5737 / RFC 3849 documentation addresses, as the Rust macOS probe).
// The interface that owns the chosen source address carries the default route. Interface kind and metric are not
// available this way (kind Other, metric 0): parity gap against Rust's Windows GetAdaptersAddresses probe.
func RouteProbe() platform.NetworkPathSnapshot { return SnapshotFrom(routeFacts()) }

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

func routeFacts() []InterfaceFacts {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	v4 := routeSource("udp4", "192.0.2.1:9")
	v6 := routeSource("udp6", "[2001:db8::1]:9")
	var out []InterfaceFacts
	for _, i := range ifs {
		kind := platform.InterfaceOther
		if i.Flags&net.FlagLoopback != 0 {
			kind = platform.InterfaceLoopback
		}
		f := InterfaceFacts{Name: i.Name, Kind: kind, Up: i.Flags&net.FlagUp != 0 && i.Flags&net.FlagRunning != 0}
		if addrs, err := i.Addrs(); err == nil {
			for _, a := range addrs {
				if ip, _, err := net.ParseCIDR(a.String()); err == nil {
					f.DefaultV4 = f.DefaultV4 || (v4 != nil && ip.Equal(v4))
					f.DefaultV6 = f.DefaultV6 || (v6 != nil && ip.Equal(v6))
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// SystemSource is the source of this OS (Rust `system_path_source`): Linux polls sysfs every 3 s; the others use
// RouteProbe every 5 s. subscribe is the MyGo trigger (MyGoTrigger in production, nil in tests).
func SystemSource(subscribe func(nudge func()) (off func())) *Source {
	if runtime.GOOS == "linux" {
		return NewSource(Options{Probe: LinuxProbe, Interval: 3 * time.Second, Debounce: 500 * time.Millisecond, Subscribe: subscribe})
	}
	return NewSource(Options{Probe: RouteProbe, Interval: 5 * time.Second, Debounce: 500 * time.Millisecond, Subscribe: subscribe})
}
