//go:build windows

package dns

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Pins the layout of the x/sys types against the offsets verified for IP_ADAPTER_ADDRESSES_LH (amd64 and arm64):
// an x/sys upgrade that moved a field would make GetAdaptersAddresses results garbage, and this fails first.
func TestAdapterLayoutIsPinned(t *testing.T) {
	var a windows.IpAdapterAddresses
	for name, c := range map[string]struct{ got, want uintptr }{
		"Length":                 {unsafe.Offsetof(a.Length), 0},
		"IfIndex":                {unsafe.Offsetof(a.IfIndex), 4},
		"Next":                   {unsafe.Offsetof(a.Next), 8},
		"AdapterName":            {unsafe.Offsetof(a.AdapterName), 16},
		"FirstUnicastAddress":    {unsafe.Offsetof(a.FirstUnicastAddress), 24},
		"FirstAnycastAddress":    {unsafe.Offsetof(a.FirstAnycastAddress), 32},
		"FirstMulticastAddress":  {unsafe.Offsetof(a.FirstMulticastAddress), 40},
		"FirstDnsServerAddress":  {unsafe.Offsetof(a.FirstDnsServerAddress), 48},
		"DnsSuffix":              {unsafe.Offsetof(a.DnsSuffix), 56},
		"Description":            {unsafe.Offsetof(a.Description), 64},
		"FriendlyName":           {unsafe.Offsetof(a.FriendlyName), 72},
		"PhysicalAddress":        {unsafe.Offsetof(a.PhysicalAddress), 80},
		"PhysicalAddressLength":  {unsafe.Offsetof(a.PhysicalAddressLength), 88},
		"Flags":                  {unsafe.Offsetof(a.Flags), 92},
		"Mtu":                    {unsafe.Offsetof(a.Mtu), 96},
		"IfType":                 {unsafe.Offsetof(a.IfType), 100},
		"OperStatus":             {unsafe.Offsetof(a.OperStatus), 104},
		"Ipv6IfIndex":            {unsafe.Offsetof(a.Ipv6IfIndex), 108},
		"ZoneIndices":            {unsafe.Offsetof(a.ZoneIndices), 112},
		"FirstPrefix":            {unsafe.Offsetof(a.FirstPrefix), 176},
		"TransmitLinkSpeed":      {unsafe.Offsetof(a.TransmitLinkSpeed), 184},
		"ReceiveLinkSpeed":       {unsafe.Offsetof(a.ReceiveLinkSpeed), 192},
		"FirstWinsServerAddress": {unsafe.Offsetof(a.FirstWinsServerAddress), 200},
		"FirstGatewayAddress":    {unsafe.Offsetof(a.FirstGatewayAddress), 208},
		"Ipv4Metric":             {unsafe.Offsetof(a.Ipv4Metric), 216},
		"Ipv6Metric":             {unsafe.Offsetof(a.Ipv6Metric), 220},
	} {
		if c.got != c.want {
			t.Errorf("%s at %d, verified offset %d", name, c.got, c.want)
		}
	}
	var n windows.IpAdapterGatewayAddress
	if unsafe.Offsetof(n.Next) != 8 || unsafe.Offsetof(n.Address) != 16 || unsafe.Sizeof(n) != 32 {
		t.Errorf("address node: next %d address %d size %d", unsafe.Offsetof(n.Next), unsafe.Offsetof(n.Address), unsafe.Sizeof(n))
	}
	var d windows.IpAdapterDnsServerAdapter
	if unsafe.Offsetof(d.Next) != 8 || unsafe.Offsetof(d.Address) != 16 || unsafe.Sizeof(d) != 32 {
		t.Errorf("dns node layout")
	}
}
