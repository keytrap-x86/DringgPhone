package netstate

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
)

func f(name string, kind platform.InterfaceKind, up, v4, v6 bool, metric uint32) InterfaceFacts {
	return InterfaceFacts{Name: name, Kind: kind, Up: up, DefaultV4: v4, DefaultV6: v6, Metric: metric}
}

func prim(s platform.NetworkPathSnapshot) platform.InterfaceKind {
	return s.Primary.UnwrapOr(platform.InterfaceOther)
}

// Rust: network/mod.rs::classifier_glue_table
// Parity rows: PLAT-170.
func TestClassifierGlueTable(t *testing.T) {
	lo := f("lo", platform.InterfaceLoopback, true, false, false, 0)
	none := SnapshotFrom([]InterfaceFacts{lo})
	if none.Satisfied || none.Primary.IsSome() || len(none.InterfaceNames) != 0 {
		t.Fatal("loopback only")
	}
	wifi := SnapshotFrom([]InterfaceFacts{lo, f("wlan0", platform.InterfaceWifi, true, true, false, 600)})
	if !wifi.Satisfied || prim(wifi) != platform.InterfaceWifi || !wifi.SupportsIPv4 || wifi.SupportsIPv6 {
		t.Fatal("wifi")
	}
	both := SnapshotFrom([]InterfaceFacts{f("wlan0", platform.InterfaceWifi, true, true, false, 600), f("eth0", platform.InterfaceWired, true, true, true, 100)})
	if prim(both) != platform.InterfaceWired || len(both.InterfaceNames) != 2 {
		t.Fatal("lowest metric wins")
	}
	if SnapshotFrom([]InterfaceFacts{f("eth0", platform.InterfaceWired, false, true, true, 100)}).Satisfied {
		t.Fatal("a down interface does not count")
	}
	if SnapshotFrom([]InterfaceFacts{f("eth0", platform.InterfaceWired, true, false, false, 100)}).Satisfied {
		t.Fatal("up without a default route")
	}
	if !intents.ShouldTriggerPathChange(wifi, both) {
		t.Fatal("wifi -> wired triggers")
	}
	vpn := SnapshotFrom([]InterfaceFacts{lo, f("wlan0", platform.InterfaceWifi, true, true, false, 600), f("tun0", platform.InterfaceOther, true, false, false, 50)})
	if !intents.ShouldTriggerPathChange(wifi, vpn) {
		t.Fatal("a VPN interface appearing triggers")
	}
	if intents.ShouldTriggerPathChange(wifi, wifi) {
		t.Fatal("identical does not trigger")
	}
	if !intents.ShouldTriggerPathChange(none, wifi) {
		t.Fatal("none -> wifi triggers")
	}
}

// Rust: network/mod.rs::polling_reports_baseline_then_changes_only
// Parity rows: PLAT-171.
func TestPollingReportsBaselineThenChangesOnly(t *testing.T) {
	var n atomic.Int32
	src := NewSource(Options{Interval: 5 * time.Millisecond, Probe: func() platform.NetworkPathSnapshot {
		return platform.NewNetworkPathSnapshot(n.Add(1)-1 >= 3)
	}})
	var mu sync.Mutex
	var seen []bool
	src.Start(func(s platform.NetworkPathSnapshot) { mu.Lock(); seen = append(seen, s.Satisfied); mu.Unlock() })
	end := time.Now().Add(5 * time.Second)
	for time.Now().Before(end) {
		mu.Lock()
		l := len(seen)
		mu.Unlock()
		if l >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	src.Stop()
	mu.Lock()
	defer mu.Unlock()
	if len(seen) < 2 || seen[0] || !seen[1] {
		t.Fatalf("%v", seen)
	}
}

// Rust: network/mod.rs::macos_coarse_probe_runs_and_reveals_no_address (adapted: RouteProbe names are interface names)
func TestRouteProbeRunsAndRevealsNoAddress(t *testing.T) {
	s, err := RouteProbe()
	if err != nil {
		t.Skip("net.Interfaces unavailable here:", err)
	}
	for n := range s.InterfaceNames {
		if strings.ContainsAny(n, ".:") && !strings.ContainsAny(n, " ") && len(strings.Split(n, ".")) == 4 {
			t.Errorf("address in %q", n)
		}
	}
}

// Rust: network/linux.rs::proc_route_parsing
// Parity rows: PLAT-176.
func TestProcRouteParsing(t *testing.T) {
	txt := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0100A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0000A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t50\t00000000\t0\t0\t0\n" +
		"down0\t00000000\t0101A8C0\t0002\t0\t0\t1\t00000000\t0\t0\t0\n"
	r := ParseProcRoute(txt)
	if r["eth0"] != 100 || r["wlan0"] != 50 {
		t.Fatalf("%v", r)
	}
	if _, ok := r["down0"]; ok {
		t.Fatal("route not up")
	}
	if len(ParseProcRoute("garbage\nonly two")) != 0 {
		t.Fatal("garbage")
	}
}

// Rust: network/linux.rs::ipv6_route_parsing
// Parity rows: PLAT-177.
func TestIPv6RouteParsing(t *testing.T) {
	txt := "00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00000003 eth0\n" +
		"fe800000000000000000000000000000 40 00000000000000000000000000000000 00 00000000000000000000000000000000 00000100 00000001 00000000 00000001 eth0\n" +
		"00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 ffffffff 00000001 00000000 00200200 lo\n"
	r := ParseIPv6Route(txt)
	if r["eth0"] != 0x400 || len(r) != 1 {
		t.Fatalf("%v", r)
	}
}

// Rust: network/linux.rs::interface_kinds
// Parity rows: PLAT-175.
func TestInterfaceKinds(t *testing.T) {
	s := func(v string) *string { return &v }
	type row struct {
		name       string
		fl, op, ty *string
		wl         bool
		kind       platform.InterfaceKind
		up         bool
	}
	rows := []row{
		{"lo", s("0x9"), s("unknown"), s("772"), false, platform.InterfaceLoopback, true},
		{"eth0", s("0x1003"), s("up"), s("1"), false, platform.InterfaceWired, true},
		{"eth0", s("0x1002"), s("down"), s("1"), false, platform.InterfaceWired, false},
		{"eth0", s("0x1003"), s("down\n"), s("1"), false, platform.InterfaceWired, false},
		{"wlp2s0", s("0x1003"), s("up"), s("1"), true, platform.InterfaceWifi, true},
		{"tun0", s("0x1091"), s("unknown"), s("65534"), false, platform.InterfaceOther, true},
		{"wwan0", s("0x1"), s("up"), s("519"), false, platform.InterfaceCellular, true},
		{"x", nil, nil, nil, false, platform.InterfaceOther, false},
	}
	for _, r := range rows {
		k, up := InterfaceFrom(r.name, r.fl, r.op, r.ty, r.wl)
		if k != r.kind || up != r.up {
			t.Errorf("%s: %v %v", r.name, k, up)
		}
	}
}

// new (no Rust test): PLAT network state: a MyGo nudge re-probes after the debounce, a burst yields ONE callback,
// an unchanged snapshot yields none.
func TestNudgeDebouncesBurstIntoOneSnapshot(t *testing.T) {
	var cur atomic.Bool
	var nudge func()
	var subscribed, unsubscribed atomic.Bool
	var probes atomic.Int32
	src := NewSource(Options{
		Debounce:  30 * time.Millisecond,
		Probe:     func() platform.NetworkPathSnapshot { probes.Add(1); return platform.NewNetworkPathSnapshot(cur.Load()) },
		Subscribe: func(n func()) func() { nudge = n; subscribed.Store(true); return func() { unsubscribed.Store(true) } },
	})
	got := make(chan bool, 8)
	src.Start(func(s platform.NetworkPathSnapshot) { got <- s.Satisfied })
	if first := <-got; first {
		t.Fatal("baseline offline")
	}
	nudge() // unchanged: no callback
	time.Sleep(80 * time.Millisecond)
	select {
	case <-got:
		t.Fatal("callback without change")
	default:
	}
	cur.Store(true)
	for i := 0; i < 10; i++ {
		nudge()
	}
	select {
	case v := <-got:
		if !v {
			t.Fatal("online expected")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
	time.Sleep(80 * time.Millisecond)
	select {
	case <-got:
		t.Fatal("burst produced a second callback")
	default:
	}
	src.Stop()
	if !subscribed.Load() || !unsubscribed.Load() {
		t.Fatal("subscription not balanced")
	}
}
