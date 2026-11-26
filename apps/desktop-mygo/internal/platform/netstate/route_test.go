package netstate

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
)

const upRun = net.FlagUp | net.FlagRunning

func ip(s string) net.IP { return net.ParseIP(s) }

// macTable is an interface table of a Mac: about 26 UP|RUNNING interfaces, only en0 carries the default route.
func macTable(extra ...ifaceInfo) []ifaceInfo {
	t := []ifaceInfo{
		{Name: "lo0", Flags: upRun | net.FlagLoopback, Addrs: []net.IP{ip("127.0.0.1"), ip("::1")}},
		{Name: "en0", Flags: upRun, Addrs: []net.IP{ip("192.168.1.10"), ip("fe80::1"), ip("2001:db8:1::10")}},
		{Name: "en5", Flags: upRun, Addrs: []net.IP{ip("10.0.0.7")}}, // a second, idle Ethernet
		{Name: "awdl0", Flags: upRun, Addrs: []net.IP{ip("fe80::2")}},
		{Name: "llw0", Flags: upRun, Addrs: []net.IP{ip("fe80::3")}},
		{Name: "anpi0", Flags: upRun},
		{Name: "ap1", Flags: upRun},
		{Name: "bridge0", Flags: upRun},
		{Name: "utun0", Flags: upRun, Addrs: []net.IP{ip("fe80::4")}},
		{Name: "utun1", Flags: upRun, Addrs: []net.IP{ip("fe80::5")}},
	}
	return append(t, extra...)
}

func probeOf(t *testing.T, ifs []ifaceInfo, v4, v6 string) platform.NetworkPathSnapshot {
	t.Helper()
	e := routeEnv{
		interfaces: func() ([]ifaceInfo, error) { return ifs, nil },
		source: func(network, _ string) net.IP {
			if network == "udp4" {
				return ip(v4)
			}
			return ip(v6)
		},
	}
	s, err := e.probe()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func names(s platform.NetworkPathSnapshot) []string { return s.SortedInterfaceNames() }

func TestRouteSnapshotHoldsOnlyTheDefaultRouteInterfaces(t *testing.T) {
	s := probeOf(t, macTable(), "192.168.1.10", "2001:db8:1::10")
	if !s.Satisfied || len(names(s)) != 1 || names(s)[0] != "en0" || !s.SupportsIPv4 || !s.SupportsIPv6 {
		t.Fatalf("%+v %v", s, names(s))
	}
	if s.Primary.UnwrapOr(platform.InterfaceWifi) != platform.InterfaceOther {
		t.Fatal("kind is Other where it cannot be known")
	}
}

// Reviewer scenario table (M8).
func TestRouteScenarioTable(t *testing.T) {
	base := probeOf(t, macTable(), "192.168.1.10", "")
	trig := intents.ShouldTriggerPathChange

	// Tunnel / AirDrop / Private Relay helpers flapping do not change the snapshot.
	flap := probeOf(t, macTable(ifaceInfo{Name: "utun7", Flags: upRun, Addrs: []net.IP{ip("fe80::9")}},
		ifaceInfo{Name: "awdl1", Flags: upRun}), "192.168.1.10", "")
	if !base.Equal(flap) || trig(base, flap) {
		t.Fatal("a helper interface appearing must not trigger")
	}
	var noAwdl []ifaceInfo
	for _, i := range macTable() {
		if i.Name != "awdl0" && i.Name != "utun0" {
			noAwdl = append(noAwdl, i)
		}
	}
	gone := probeOf(t, noAwdl, "192.168.1.10", "")
	if !base.Equal(gone) || trig(base, gone) {
		t.Fatal("a helper interface disappearing must not trigger")
	}

	// Wi-Fi -> Ethernet: the default route moves from en0 to a new en6.
	eth := probeOf(t, macTable(ifaceInfo{Name: "en6", Flags: upRun, Addrs: []net.IP{ip("172.16.0.5")}}), "172.16.0.5", "")
	if base.Equal(eth) || !trig(base, eth) {
		t.Fatal("Wi-Fi -> Ethernet must trigger")
	}

	// The default route moves between two interfaces that were both up already (en0 -> en5).
	moved := probeOf(t, macTable(), "10.0.0.7", "")
	if base.Equal(moved) || !trig(base, moved) || names(moved)[0] != "en5" {
		t.Fatalf("a default route moving between two up interfaces must trigger: %v", names(moved))
	}

	// A full-tunnel VPN that takes the default route does change it.
	vpn := probeOf(t, macTable(ifaceInfo{Name: "utun9", Flags: upRun, Addrs: []net.IP{ip("100.64.0.2")}}), "100.64.0.2", "")
	if !trig(base, vpn) {
		t.Fatal("a default route taken by a tunnel must trigger")
	}

	// Offline: no source address at all. offline -> online triggers, online -> offline does not.
	off := probeOf(t, macTable(), "", "")
	if off.Satisfied || len(off.InterfaceNames) != 0 || trig(base, off) || !trig(off, base) {
		t.Fatalf("%+v", off)
	}

	// IPv6 appearing is a change; the same interface with a new address is not.
	v6 := probeOf(t, macTable(), "192.168.1.10", "2001:db8:1::10")
	if !trig(base, v6) {
		t.Fatal("IPv6 support appearing must trigger")
	}
	renew := macTable()
	renew[1].Addrs = []net.IP{ip("192.168.1.99")}
	if s := probeOf(t, renew, "192.168.1.99", ""); !base.Equal(s) || trig(base, s) {
		t.Fatal("a DHCP renew on the same interface must not trigger")
	}

	// A down interface owning the chosen address does not count.
	down := macTable()
	down[1].Flags = net.FlagUp // not running
	if s := probeOf(t, down, "192.168.1.10", ""); s.Satisfied || len(s.InterfaceNames) != 0 {
		t.Fatalf("%+v", s)
	}
	// Loopback never counts.
	if s := probeOf(t, macTable(), "127.0.0.1", ""); s.Satisfied {
		t.Fatal("loopback")
	}
}

func TestInterfacesErrorIsReportedNotTurnedIntoOffline(t *testing.T) {
	e := routeEnv{interfaces: func() ([]ifaceInfo, error) { return nil, errors.New("boom") }, source: func(string, string) net.IP { return nil }}
	if _, err := e.probe(); err == nil {
		t.Fatal("error swallowed")
	}
}

// A transient probe error keeps the previous snapshot: no offline snapshot, no second baseline, error reported.
func TestSourceKeepsThePreviousSnapshotOnAProbeError(t *testing.T) {
	online := platform.NewNetworkPathSnapshot(true)
	online.InterfaceNames["en0"] = struct{}{}
	var n atomic.Int32
	var errs atomic.Int32
	src := NewSource(Options{
		Interval: 3 * time.Millisecond,
		ProbeE: func() (platform.NetworkPathSnapshot, error) {
			switch n.Add(1) {
			case 1:
				return online, nil
			case 2, 3, 4:
				return platform.NetworkPathSnapshot{}, errors.New("transient")
			}
			return online, nil
		},
		OnError: func(error) { errs.Add(1) },
	})
	var mu sync.Mutex
	var got []platform.NetworkPathSnapshot
	src.Start(func(s platform.NetworkPathSnapshot) { mu.Lock(); got = append(got, s); mu.Unlock() })
	deadline := time.Now().Add(5 * time.Second)
	for n.Load() < 8 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	src.Stop()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !got[0].Satisfied {
		t.Fatalf("callbacks: %d", len(got))
	}
	if errs.Load() != 3 {
		t.Fatalf("errors reported: %d", errs.Load())
	}
}

// A first probe that fails gives the baseline later, from the first successful probe.
func TestSourceBaselineAfterAFailedFirstProbe(t *testing.T) {
	var n atomic.Int32
	src := NewSource(Options{
		Interval: 3 * time.Millisecond,
		ProbeE: func() (platform.NetworkPathSnapshot, error) {
			if n.Add(1) == 1 {
				return platform.NetworkPathSnapshot{}, errors.New("transient")
			}
			return platform.NewNetworkPathSnapshot(true), nil
		},
	})
	got := make(chan bool, 4)
	src.Start(func(s platform.NetworkPathSnapshot) { got <- s.Satisfied })
	defer src.Stop()
	select {
	case v := <-got:
		if !v {
			t.Fatal("baseline")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no baseline")
	}
}

// Concurrent Start leaked goroutines: afterwards exactly one worker runs, and Stop ends all of them; subscriptions
// stay balanced.
// Parity rows: PLAT-172.
func TestConcurrentStartLeaksNothing(t *testing.T) {
	var probes, subs, offs atomic.Int32
	src := NewSource(Options{
		Interval: 2 * time.Millisecond,
		Probe:    func() platform.NetworkPathSnapshot { probes.Add(1); return platform.NewNetworkPathSnapshot(true) },
		Subscribe: func(func()) func() {
			subs.Add(1)
			return func() { offs.Add(1) }
		},
	})
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); src.Start(func(platform.NetworkPathSnapshot) {}) }()
	}
	wg.Wait()
	// One worker polls every 2 ms; a leak would multiply the rate.
	a := probes.Load()
	time.Sleep(100 * time.Millisecond)
	rate := probes.Load() - a
	if rate > 100 {
		t.Fatalf("%d probes in 100 ms: more than one worker is running", rate)
	}
	src.Stop()
	src.Stop()
	time.Sleep(30 * time.Millisecond) // a worker in flight finishes its probe
	b := probes.Load()
	time.Sleep(60 * time.Millisecond)
	if probes.Load() != b {
		t.Fatal("a worker survived Stop")
	}
	if subs.Load() != 64 || offs.Load() != 64 {
		t.Fatalf("subscriptions %d, unsubscriptions %d", subs.Load(), offs.Load())
	}
}

// An interface whose address list failed, or a source that matches no interface, is a probe error (the Source keeps
// its previous snapshot), never an offline snapshot followed by an online one.
func TestUnmatchedRouteSourceIsAProbeError(t *testing.T) {
	probe := func(ifs []ifaceInfo, v4, v6 string) (platform.NetworkPathSnapshot, error) {
		return routeEnv{
			interfaces: func() ([]ifaceInfo, error) { return ifs, nil },
			source: func(network, _ string) net.IP {
				if network == "udp4" {
					return ip(v4)
				}
				return ip(v6)
			},
		}.probe()
	}
	failed := macTable()
	failed[1].Addrs, failed[1].AddrsErr = nil, true // en0's Addrs() failed
	if _, err := probe(failed, "192.168.1.10", ""); !errors.Is(err, errSourceUnmatched) {
		t.Fatalf("addrs error on the default-route interface: %v", err)
	}
	if _, err := probe(macTable(), "203.0.113.9", ""); !errors.Is(err, errSourceUnmatched) {
		t.Fatalf("source on no interface: %v", err)
	}
	if _, err := probe(macTable(), "192.168.1.10", "2001:db8:ffff::1"); !errors.Is(err, errSourceUnmatched) {
		t.Fatalf("v6 source on no interface: %v", err)
	}
	if s, err := probe(macTable(), "", ""); err != nil || s.Satisfied {
		t.Fatal("no route at all is genuinely offline", s, err)
	}
	// the Source keeps online across such an error
	var n atomic.Int32
	cbs := make(chan bool, 4)
	src := NewSource(Options{Interval: 3 * time.Millisecond, ProbeE: func() (platform.NetworkPathSnapshot, error) {
		if n.Add(1) == 2 {
			return probe(failed, "192.168.1.10", "")
		}
		return probe(macTable(), "192.168.1.10", "")
	}})
	src.Start(func(s platform.NetworkPathSnapshot) { cbs <- s.Satisfied })
	for n.Load() < 6 {
		time.Sleep(time.Millisecond)
	}
	src.Stop()
	if len(cbs) != 1 {
		t.Fatalf("%d callbacks, want only the baseline", len(cbs))
	}
}
