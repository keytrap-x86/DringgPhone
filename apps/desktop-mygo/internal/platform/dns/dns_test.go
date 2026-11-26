package dns

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func ips(list ...string) []netip.Addr {
	var out []netip.Addr
	for _, s := range list {
		out = append(out, netip.MustParseAddr(s))
	}
	return out
}

// Rust: dns.rs::filtering_and_formatting_table
// Parity rows: PLAT-191.
func TestFilteringAndFormattingTable(t *testing.T) {
	rows := []struct{ in, want []string }{
		{[]string{"192.168.1.1", "8.8.8.8"}, []string{"192.168.1.1", "8.8.8.8"}},
		{[]string{"0.0.0.0", "::", "1.1.1.1"}, []string{"1.1.1.1"}},
		{[]string{"fec0:0:0:ffff::1", "fec0:0:0:ffff::2", "fec0:0:0:ffff::3", "2001:4860:4860::8888"}, []string{"2001:4860:4860::8888"}},
		{[]string{"fe80::1", "9.9.9.9"}, []string{"9.9.9.9"}},
		{[]string{"224.0.0.251", "ff02::fb", "255.255.255.255"}, []string{}},
		{[]string{"8.8.8.8", "8.8.8.8", "::ffff:8.8.8.8", "8.8.4.4"}, []string{"8.8.8.8", "8.8.4.4"}},
		{[]string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4", "9.9.9.9"}, []string{"1.1.1.1", "1.0.0.1", "8.8.8.8", "8.8.4.4"}},
		{[]string{"127.0.0.1"}, []string{"127.0.0.1"}},
		{[]string{"2606:4700:4700::1111"}, []string{"2606:4700:4700::1111"}},
	}
	for _, r := range rows {
		if got := SelectServers(ips(r.in...)); !reflect.DeepEqual(got, append([]string{}, r.want...)) && !(len(got) == 0 && len(r.want) == 0) {
			t.Errorf("%v: %v", r.in, got)
		}
	}
}

// Rust: dns.rs::output_is_what_the_core_parser_accepts
// Parity rows: PLAT-192.
func TestOutputIsWhatTheCoreParserAccepts(t *testing.T) {
	out := SelectServers(ips("2001:db8:ffff:ffff:ffff:ffff:ffff:fffe", "2001:db8::1", "10.0.0.1", "10.0.0.2"))
	if len(out) != 4 {
		t.Fatal(out)
	}
	joined := strings.Join(out, ",")
	if len(joined) > 512 || strings.ContainsAny(joined, " %[") {
		t.Fatal(joined)
	}
	for _, s := range out {
		if _, err := netip.ParseAddr(s); err != nil {
			t.Fatal(s)
		}
	}
}

// Rust: dns.rs::non_windows_lets_the_core_discover
// Parity rows: PLAT-193.
func TestNonWindowsLetsTheCoreDiscover(t *testing.T) {
	if isWindows {
		t.Skip("Windows discovers servers")
	}
	if len(SystemServers()) != 0 {
		t.Fatal("expected none")
	}
}

// new (no Rust test): PLAT Windows DNS: scope ids are dropped, link-local with a scope id is filtered, mapped IPv4
// is unwrapped, loopback servers are kept.
// Parity rows: PLAT-192.
func TestScopeIdsAndMappedAddresses(t *testing.T) {
	got := SelectServers(ips("fe80::1%eth0", "2001:db8::53%12", "::ffff:10.1.1.1", "::1"))
	want := []string{"2001:db8::53", "10.1.1.1", "::1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

// new (no Rust test): PLAT Windows DNS: gateway adapters first by metric, down and loopback adapters skipped.
// Parity rows: PLAT-189.
func TestCandidatesOrdering(t *testing.T) {
	a := []Adapter{
		{Name: "vpn", Up: true, DNS: ips("10.9.9.9")},
		{Name: "wifi", Up: true, DefaultV4: true, Metric: 600, DNS: ips("192.168.1.1")},
		{Name: "eth", Up: true, DefaultV4: true, Metric: 25, DNS: ips("172.16.0.1", "8.8.8.8")},
		{Name: "down", Up: false, DefaultV4: true, DNS: ips("1.2.3.4")},
		{Name: "lo", Up: true, Loopback: true, DNS: ips("127.0.0.53")},
	}
	got := SelectServers(Candidates(a))
	want := []string{"172.16.0.1", "8.8.8.8", "192.168.1.1", "10.9.9.9"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

// new (no Rust test): PLAT Windows DNS: raw SOCKADDR parsing (IPv4, IPv6 with scope id, short or foreign buffers).
func TestParseSockaddr(t *testing.T) {
	v4 := make([]byte, 16)
	v4[0] = 2
	copy(v4[4:], []byte{192, 168, 0, 1})
	if ip, ok := ParseSockaddr(v4); !ok || ip.String() != "192.168.0.1" {
		t.Fatal(ip, ok)
	}
	v6 := make([]byte, 28)
	v6[0] = 23
	copy(v6[8:], netip.MustParseAddr("fe80::1").AsSlice())
	v6[24] = 7 // scope id
	if ip, ok := ParseSockaddr(v6); !ok || ip.String() != "fe80::1" || ip.Zone() != "" {
		t.Fatal(ip, ok)
	}
	for _, bad := range [][]byte{nil, {2}, v4[:15], v6[:27], {99, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}} {
		if _, ok := ParseSockaddr(bad); ok {
			t.Errorf("accepted %v", bad)
		}
	}
}
