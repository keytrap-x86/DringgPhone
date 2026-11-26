package intents_test

import (
	. "dringgphone/desktop/internal/core/intents"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func snap(sat bool, primary domain.Option[platform.InterfaceKind], names []string, v4, v6 bool) platform.NetworkPathSnapshot {
	set := map[string]struct{}{}
	for _, n := range names {
		set[n] = struct{}{}
	}
	return platform.NetworkPathSnapshot{Satisfied: sat, Primary: primary, InterfaceNames: set, SupportsIPv4: v4, SupportsIPv6: v6}
}

func kind(k platform.InterfaceKind) domain.Option[platform.InterfaceKind] { return domain.Some(k) }

func wifi() platform.NetworkPathSnapshot {
	return snap(true, kind(platform.InterfaceWifi), []string{"en0"}, true, true)
}
func wifiOtherNames() platform.NetworkPathSnapshot {
	return snap(true, kind(platform.InterfaceWifi), []string{"en0", "utun4"}, true, true)
}
func ethernet() platform.NetworkPathSnapshot {
	return snap(true, kind(platform.InterfaceWired), []string{"en5"}, true, true)
}
func down() platform.NetworkPathSnapshot {
	return snap(false, domain.None[platform.InterfaceKind](), nil, true, true)
}
func wifiV4() platform.NetworkPathSnapshot {
	return snap(true, kind(platform.InterfaceWifi), []string{"en0"}, true, false)
}
func wifiV6() platform.NetworkPathSnapshot {
	return snap(true, kind(platform.InterfaceWifi), []string{"en0"}, false, true)
}

// Rust: network.rs::classifier_table
// Pins CORE-594, CORE-599.
func TestClassifierTable(t *testing.T) {
	rows := []struct {
		name     string
		old, new platform.NetworkPathSnapshot
		want     bool
	}{
		{"identical update", wifi(), wifi(), false},
		{"unsatisfied -> satisfied", down(), wifi(), true},
		{"satisfied -> unsatisfied", wifi(), down(), false},
		{"unsatisfied -> unsatisfied", down(), down(), false},
		{"unsatisfied (other interfaces) -> unsatisfied", down(), snap(false, kind(platform.InterfaceWifi), []string{"en0"}, true, true), false},
		{"wifi -> ethernet (type and names)", wifi(), ethernet(), true},
		{"same type, other interface set", wifi(), wifiOtherNames(), true},
		{"same names, other primary type", wifi(), snap(true, kind(platform.InterfaceOther), []string{"en0"}, true, true), true},
		{"IPv6 lost", wifi(), wifiV4(), true},
		{"IPv4 lost", wifi(), wifiV6(), true},
		{"IPv6 regained", wifiV4(), wifi(), true},
	}
	for _, row := range rows {
		assertEq(t, ShouldTriggerPathChange(row.old, row.new), row.want, row.name)
	}
	assertEq(t, wifi().Status(), platform.NetworkOnline, "online")
	assertEq(t, down().Status(), platform.NetworkOffline, "offline")
}

var t0 = domain.TimestampFromSecs(1_000)

func netMake() (*Rig, *NetworkCoordinator) {
	c := NewNetworkCoordinator(1.0)
	c.Start()
	return newRig(), c
}

func changes(r *Rig) int { return len(filterEq(r.Engine.Calls(), "handleNetworkChange")) }

func filterEq(calls []string, s string) []string {
	var out []string
	for _, c := range calls {
		if c == s {
			out = append(out, c)
		}
	}
	return out
}

// Rust: network.rs::first_report_never_triggers
// Pins CORE-597.
func TestFirstReportNeverTriggers(t *testing.T) {
	r, c := netMake()
	c.ReceivePath(r.Store, wifi(), t0)
	assertEq(t, r.Store.State().Network, platform.NetworkOnline, "online")
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(10)), "no trigger")
	assertEq(t, changes(r), 0, "no engine call")
	r2, c2 := netMake()
	c2.ReceivePath(r2.Store, down(), t0)
	assertEq(t, r2.Store.State().Network, platform.NetworkOffline, "offline")
	assertTrue(t, !c2.PollAndRun(r2.Store, t0.PlusSecs(10)), "no trigger")
	assertEq(t, changes(r2), 0, "no engine call")
}

// Rust: network.rs::identical_updates_do_not_trigger
// Pins CORE-598, CORE-603.
func TestIdenticalUpdatesDoNotTrigger(t *testing.T) {
	r, c := netMake()
	for i := 0; i < 3; i++ {
		c.ReceivePath(r.Store, wifi(), t0)
	}
	assertTrue(t, c.NextDeadline().IsNone(), "no window")
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(10)), "no trigger")
	assertEq(t, changes(r), 0, "no engine call")
}

// Rust: network.rs::offline_then_online_sets_state_and_triggers_once
// Pins CORE-560, CORE-600, CORE-604.
func TestOfflineThenOnlineSetsStateAndTriggersOnce(t *testing.T) {
	r, c := netMake()
	c.ReceivePath(r.Store, wifi(), t0)
	c.ReceivePath(r.Store, down(), t0.PlusSecs(1))
	assertEq(t, r.Store.State().Network, platform.NetworkOffline, "offline")
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(10)), "going offline does not trigger")
	assertEq(t, changes(r), 0, "going offline does not call the core")
	c.ReceivePath(r.Store, wifi(), t0.PlusSecs(20))
	assertEq(t, r.Store.State().Network, platform.NetworkOnline, "online")
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(20.5)), "the window is still open")
	assertTrue(t, c.PollAndRun(r.Store, t0.PlusSecs(21)), "window ended")
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(30)), "once")
	assertEq(t, changes(r), 1, "one engine call")
	assertEq(t, c.TriggerCount(), 1, "one trigger")
}

// Rust: network.rs::burst_is_coalesced_into_one_call
// Pins CORE-598, CORE-602, CORE-603, CORE-606.
func TestBurstIsCoalescedIntoOneCall(t *testing.T) {
	r, c := netMake()
	c.ReceivePath(r.Store, wifi(), t0)
	for i, s := range []platform.NetworkPathSnapshot{ethernet(), wifi(), wifiV4(), wifi()} {
		c.ReceivePath(r.Store, s, t0.PlusSecs(0.1*float64(i+1)))
	}
	c.ReceiveWake(t0.PlusSecs(0.6))
	assertEq(t, c.NextDeadline(), domain.Some(t0.PlusSecs(1.1)), "the window opened by the first trigger")
	assertTrue(t, c.PollAndRun(r.Store, t0.PlusSecs(1.2)), "call made")
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(5)), "once")
	assertEq(t, changes(r), 1, "one call")
	// A later change starts a new window.
	c.ReceivePath(r.Store, ethernet(), t0.PlusSecs(6))
	assertTrue(t, c.PollAndRun(r.Store, t0.PlusSecs(7)), "new window")
	assertEq(t, changes(r), 2, "two calls")
}

// Rust: network.rs::wake_calls_once_is_skipped_offline_and_stop_stops
// Pins CORE-595, CORE-596, CORE-601, CORE-604.
func TestWakeCallsOnceIsSkippedOfflineAndStopStops(t *testing.T) {
	r, c := netMake()
	c.ReceivePath(r.Store, wifi(), t0)
	c.ReceiveWake(t0.PlusSecs(1))
	assertTrue(t, c.PollAndRun(r.Store, t0.PlusSecs(3)), "wake")
	assertEq(t, changes(r), 1, "one call")
	r2, c2 := netMake()
	c2.ReceivePath(r2.Store, wifi(), t0)
	c2.ReceivePath(r2.Store, down(), t0.PlusSecs(0.1))
	c2.ReceiveWake(t0.PlusSecs(0.2))
	assertTrue(t, !c2.PollAndRun(r2.Store, t0.PlusSecs(5)), "wake while offline is skipped")
	assertEq(t, changes(r2), 0, "no call")
	r3, c3 := netMake()
	c3.ReceivePath(r3.Store, wifi(), t0)
	c3.Stop()
	c3.ReceiveWake(t0)
	c3.ReceivePath(r3.Store, ethernet(), t0)
	assertTrue(t, !c3.PollAndRun(r3.Store, t0.PlusSecs(5)), "stopped")
	assertEq(t, changes(r3), 0, "no call")
}

// Rust: network.rs::network_change_without_engine_is_harmless
// Pins CORE-560, CORE-605.
func TestNetworkChangeWithoutEngineIsHarmless(t *testing.T) {
	r := newUnstartedRig()
	c := NewNetworkCoordinator(1.0)
	c.Start()
	c.ReceivePath(r.Store, wifi(), t0)
	c.ReceivePath(r.Store, ethernet(), t0)
	assertTrue(t, c.PollAndRun(r.Store, t0.PlusSecs(2)), "the decision is made; the engine call fails quietly")
	assertEq(t, len(r.Engine.Calls()), 0, "engine untouched")
	assertTrue(t, r.Store.State().LastError.IsNone(), "not shown: best-effort nudge")
}
