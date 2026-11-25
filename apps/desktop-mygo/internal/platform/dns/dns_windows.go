//go:build windows

package dns

import (
	"net/netip"
	"syscall"
	"unsafe"
)

// COMPILE-CHECKED ONLY (never run on Windows by this work). iphlpapi GetAdaptersAddresses through syscall.LazyDLL;
// the IP_ADAPTER_ADDRESSES_LH layout is declared here up to Ipv6Metric because syscall.IpAdapterAddresses stops at
// FirstPrefix (no gateways, no metrics). The layout matches amd64/arm64 (natural alignment); 32-bit Windows would need
// 8-byte alignment of the ULONG64 fields and is not a target.

const (
	gaaSkipAnycast   = 0x2
	gaaSkipMulticast = 0x4
	gaaIncludeGate   = 0x80
	ifTypeLoopback   = 24
	ifOperUp         = 1
	errBufOverflow   = 111
)

type socketAddress struct {
	sockaddr *byte
	length   int32
}

type sockaddrList struct { // IP_ADAPTER_DNS_SERVER_ADDRESS / IP_ADAPTER_GATEWAY_ADDRESS: Length, Reserved, Next, SocketAddress
	length   uint32
	reserved uint32
	next     *sockaddrList
	address  socketAddress
}

type adapterAddresses struct {
	length                uint32
	ifIndex               uint32
	next                  *adapterAddresses
	adapterName           *byte
	firstUnicast          uintptr
	firstAnycast          uintptr
	firstMulticast        uintptr
	firstDNS              *sockaddrList
	dnsSuffix             *uint16
	description           *uint16
	friendlyName          *uint16
	physicalAddress       [8]byte
	physicalAddressLength uint32
	flags                 uint32
	mtu                   uint32
	ifType                uint32
	operStatus            int32
	ipv6IfIndex           uint32
	zoneIndices           [16]uint32
	firstPrefix           uintptr
	transmitLinkSpeed     uint64
	receiveLinkSpeed      uint64
	firstWins             uintptr
	firstGateway          *sockaddrList
	ipv4Metric            uint32
	ipv6Metric            uint32
}

var procGetAdaptersAddresses = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetAdaptersAddresses")

func sockaddrOf(sa socketAddress) (netip.Addr, bool) {
	if sa.sockaddr == nil || sa.length <= 0 || sa.length > 128 {
		return netip.Addr{}, false
	}
	return ParseSockaddr(unsafe.Slice(sa.sockaddr, sa.length))
}

// adapters reads all adapters (nil on failure).
func adapters() []Adapter {
	flags := uintptr(gaaIncludeGate | gaaSkipAnycast | gaaSkipMulticast)
	size := uint32(16 * 1024)
	var buf []uint64 // 8-byte aligned storage
	for range 4 {
		buf = make([]uint64, (int(size)+7)/8)
		r, _, _ := procGetAdaptersAddresses.Call(0, flags, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if r == 0 {
			break
		}
		if r != errBufOverflow {
			return nil
		}
		buf = nil
	}
	if buf == nil {
		return nil
	}
	var out []Adapter
	for p := (*adapterAddresses)(unsafe.Pointer(&buf[0])); p != nil; p = p.next {
		a := Adapter{Up: p.operStatus == ifOperUp, Loopback: p.ifType == ifTypeLoopback}
		if p.adapterName != nil {
			a.Name = cString(p.adapterName)
		}
		for g := p.firstGateway; g != nil; g = g.next {
			if ip, ok := sockaddrOf(g.address); ok && !ip.IsUnspecified() {
				if ip.Is4() {
					a.DefaultV4 = true
				} else {
					a.DefaultV6 = true
				}
			}
		}
		for d := p.firstDNS; d != nil; d = d.next {
			if ip, ok := sockaddrOf(d.address); ok {
				a.DNS = append(a.DNS, ip)
			}
		}
		a.Metric = p.ipv6Metric
		if a.DefaultV4 {
			a.Metric = p.ipv4Metric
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
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 && n < 256 {
		n++
	}
	return string(unsafe.Slice(p, n))
}
