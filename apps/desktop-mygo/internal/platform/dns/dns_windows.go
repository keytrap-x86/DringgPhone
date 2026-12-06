//go:build windows

package dns

import (
	"errors"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

// COMPILE-CHECKED ONLY (never run on Windows by this work). GetAdaptersAddresses through
// golang.org/x/sys/windows (v0.48.0, a direct requirement of the module): its IpAdapterAddresses already declares
// FirstGatewayAddress, Ipv4Metric and Ipv6Metric, so no struct is hand-declared here any more (the earlier version
// copied the IP_ADAPTER_ADDRESSES_LH layout by hand; the offsets of the x/sys type are pinned by
// dns_windows_test.go instead).

// maxAdapterBytes caps the buffer GetAdaptersAddresses may ask for (it is a few KB per adapter).
const maxAdapterBytes = 4 << 20

func sockaddrOf(sa windows.SocketAddress) (netip.Addr, bool) {
	if sa.Sockaddr == nil || sa.SockaddrLength <= 0 || sa.SockaddrLength > 128 {
		return netip.Addr{}, false
	}
	return ParseSockaddr(unsafe.Slice((*byte)(unsafe.Pointer(sa.Sockaddr)), sa.SockaddrLength))
}

// adapters reads all adapters (nil on failure).
func adapters() []Adapter {
	flags := uint32(windows.GAA_FLAG_INCLUDE_GATEWAYS | windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST)
	size := uint32(16 * 1024)
	var buf []uint64 // 8-byte aligned storage
	for range 4 {
		buf = make([]uint64, (int(size)+7)/8)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, first, &size)
		if err == nil {
			break
		}
		buf = nil
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) || size == 0 || size > maxAdapterBytes {
			return nil
		}
	}
	if buf == nil {
		return nil
	}
	var out []Adapter
	for p := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); p != nil; p = p.Next {
		a := Adapter{Up: p.OperStatus == windows.IfOperStatusUp, Loopback: p.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK}
		if p.AdapterName != nil {
			a.Name = cString(p.AdapterName)
		}
		for g := p.FirstGatewayAddress; g != nil; g = g.Next {
			if ip, ok := sockaddrOf(g.Address); ok && !ip.IsUnspecified() {
				if ip.Is4() {
					a.DefaultV4 = true
				} else {
					a.DefaultV6 = true
				}
			}
		}
		for d := p.FirstDnsServerAddress; d != nil; d = d.Next {
			if ip, ok := sockaddrOf(d.Address); ok {
				a.DNS = append(a.DNS, ip)
			}
		}
		a.Metric = p.Ipv6Metric
		if a.DefaultV4 {
			a.Metric = p.Ipv4Metric
		}
		out = append(out, a)
	}
	return out
}

// SystemServers is the adapters' DNS servers through Candidates and SelectServers.
func SystemServers() []string { return SelectServers(Candidates(adapters())) }

// cString reads a NUL-terminated ANSI string (adapter names are ASCII GUIDs).
func cString(p *byte) string {
	n := 0
	for n < 256 && *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}
