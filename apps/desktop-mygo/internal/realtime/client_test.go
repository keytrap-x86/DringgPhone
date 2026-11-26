package realtime

// Ports of the 11 tests of lib.rs (RT-xxx ids from docs/parity-parts/engine-realtime.md). One Go test per Rust test.

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

func emptyObservation() Observation {
	return Observation{Revision: 1, LeaseSeconds: 3, Accounts: []Account{}, Devices: []Device{}}
}

// driveClock advances clock by step whenever a timer is pending until done is closed (a deterministic stand-in for
// real time passing while fn blocks on the clock).
func driveClock(t *testing.T, clock *FakeClock, step time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); fn() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-done:
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("driveClock: fn did not finish")
		}
		if clock.Pending() > 0 {
			clock.Advance(step)
		} else {
			time.Sleep(20 * time.Microsecond)
		}
	}
}

// Rust: lib.rs::lease_deadline_is_request_based_and_caps_legacy_wire_grace
// Parity: RT-023.
func TestLeaseDeadlineIsRequestBasedAndCapsLegacyWireGrace(t *testing.T) {
	now := NewFakeClock(time.Time{}).Now()
	for _, lease := range []uint64{3, 15} {
		make := func() View {
			o := emptyObservation()
			o.LeaseSeconds = lease
			return View{Connected: true, Observation: domain.Some(o)}
		}
		delayed := freshView(make(), now.Add(-1700*time.Millisecond), now)
		if !(delayed.Connected && delayed.ValidForMs <= 1300 && delayed.ValidForMs > 1100) {
			t.Fatalf("lease %d: delayed = %+v", lease, delayed)
		}
		if freshView(make(), now.Add(-3001*time.Millisecond), now).Connected {
			t.Fatalf("lease %d: still connected after 3001 ms", lease)
		}
	}
}

// Rust: lib.rs::graceful_withdrawal_waits_for_old_transport_and_is_bounded_when_unavailable
// Parity: RT-028, RT-030, RT-038, RT-041.
func TestGracefulWithdrawalWaitsForOldTransportAndIsBoundedWhenUnavailable(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	c := isolatedClient(View{}, clock)
	c.acceptedRevision.Store(0)
	c.maintenanceActive.Store(false)
	c.withdrawal = domain.Some(withdrawalIdentity{bearer: domain.NewSecret("native-only-test-token"), name: "Test device"})
	c.transport.Lock() // an old sync is in flight
	began := clock.Now()
	driveClock(t, clock, 10*time.Millisecond, func() {
		c.withdrawWith(35*time.Millisecond, func(domain.Secret, string, time.Duration) (bool, error) {
			t.Error("must not overlap old sync")
			return true, nil
		})
	})
	if clock.Now().Sub(began) >= 300*time.Millisecond {
		t.Fatalf("withdrawal took %v of fake time", clock.Now().Sub(began))
	}
	if !c.stopping.Load() {
		t.Fatal("withdrawal must set the stop latch")
	}
	c.transport.Unlock()
	attempts := 0
	driveClock(t, clock, 10*time.Millisecond, func() {
		c.withdrawWith(200*time.Millisecond, func(_ domain.Secret, name string, remaining time.Duration) (bool, error) {
			if name != "Test device" {
				t.Errorf("name = %q", name)
			}
			if remaining > 200*time.Millisecond {
				t.Errorf("remaining = %v", remaining)
			}
			if c.transport.TryLock() {
				t.Error("the transport lock must be held while sending")
			}
			attempts++
			return attempts == 2, nil // the server may release its per-installation gate just after the response
		})
	})
	if attempts != 2 {
		t.Fatalf("attempts = %d", attempts)
	}
	c.publish = func(View) { t.Error("stopped clients cannot publish") }
	if c.publishCurrentAt(View{}, 0, 0, clock.Now()) {
		t.Fatal("stopped clients cannot publish")
	}
}

// Rust: lib.rs::selection_is_queued_without_optimistic_master_and_survives_a_held_sync
// Parity: RT-056, RT-058, RT-059, RT-060.
func TestSelectionIsQueuedWithoutOptimisticMasterAndSurvivesAHeldSync(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	id, _ := domain.ParseUUID("00000000-0000-4000-8000-000000000001").Get()
	initial := View{
		Connected: true, Observation: domain.Some(emptyObservation()),
		Links: []Link{{ID: "account", ClientAccountID: id.String(), Label: "Office", Mode: "direct"}},
	}
	c := isolatedClient(initial, clock)
	c.epoch.Store(5)
	c.acceptedRevision.Store(0)
	c.maintenanceActive.Store(false)
	queued, err := c.Select(id, ThisDevice)
	if err != nil {
		t.Fatal(err)
	}
	if o, _ := queued.Observation.Get(); len(o.Accounts) != 0 {
		t.Fatal("no optimistic master")
	}
	if s, _ := queued.Selection.Get(); !s.Pending {
		t.Fatal("selection must be pending")
	}
	if _, err := c.Select(id, Automatic); err == nil {
		t.Fatal("a second selection must be refused")
	}
	select {
	case r := <-c.requests:
		if r.kind != reqSelect || r.epoch != 5 || r.mode != ThisDevice {
			t.Fatalf("request = %+v", r)
		}
	default:
		t.Fatal("no request queued")
	}
	if !c.publishCurrentAt(initial, 5, 0, clock.Now()) {
		t.Fatal("publish refused")
	}
	if s, _ := c.View().Selection.Get(); !s.Pending {
		t.Fatal("selection must survive a held sync")
	}
	c.finishSelection(domain.Some("retry"))
	failed, _ := c.View().Selection.Get()
	if failed.Pending || failed.Error != domain.Some("retry") {
		t.Fatalf("failed = %+v", failed)
	}
	c.viewAt = clock.Now().Add(-11 * time.Second)
	if _, err := c.Select(id, Automatic); err == nil {
		t.Fatal("a stale view must refuse selection")
	}
	if ThisDevice.String() != "this_device" || Automatic.String() != "automatic" {
		t.Fatal("mode wire names")
	}
}

// Rust: lib.rs::quit_cannot_be_dropped_when_refresh_queue_is_full
// Parity: RT-031, RT-032.
func TestQuitCannotBeDroppedWhenRefreshQueueIsFull(t *testing.T) {
	c := isolatedClient(View{}, NewFakeClock(time.Time{}))
	for range queueSize {
		c.requests <- request{kind: reqRefresh}
	}
	c.Stop()
	if !c.stopping.Load() {
		t.Fatal("the latch must be set even when the queue is full")
	}
	if len(c.requests) != queueSize {
		t.Fatalf("queue length %d: Stop must not have been queued", len(c.requests))
	}
}

// Rust: lib.rs::paused_hosted_provider_retains_only_the_matching_protected_route
// Parity: RT-011.
func TestPausedHostedProviderRetainsOnlyTheMatchingProtectedRoute(t *testing.T) {
	link := Link{ID: "account", ClientAccountID: "local", Label: "Office", Mode: "gateway"}
	route := Route{LocalID: "local", RemoteID: "account", Proof: domain.NewSecret("proof"), Username: "device", Password: domain.NewSecret("protected")}
	paused := remoteRoute{kind: routePaused}
	got, err := resolveRoute(paused, link, domain.NewSecret("proof"), []Route{route})
	if err != nil || got.IsNone() {
		t.Fatalf("matching route: %v %v", got, err)
	}
	got, err = resolveRoute(paused, link, domain.NewSecret("changed"), []Route{route})
	if err != nil || got.IsSome() {
		t.Fatalf("changed proof: %v %v", got, err)
	}
	got, err = resolveRoute(remoteRoute{kind: routeMissing}, link, domain.NewSecret("proof"), []Route{route})
	if err != nil || got.IsSome() {
		t.Fatalf("missing: %v %v", got, err)
	}
}

// Rust: lib.rs::response_started_before_an_account_edit_cannot_replace_invalidated_state
// Parity: RT-041.
func TestResponseStartedBeforeAnAccountEditCannotReplaceInvalidatedState(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	c := isolatedClient(View{}, clock)
	c.epoch.Store(1)
	c.acceptedRevision.Store(^uint64(0))
	c.maintenanceActive.Store(false)
	var emitted atomic.Bool
	c.publish = func(View) { emitted.Store(true) }
	if c.publishCurrentAt(View{Connected: true}, 0, 0, clock.Now()) {
		t.Fatal("a response of an old epoch must not publish")
	}
	if emitted.Load() {
		t.Fatal("nothing may be emitted")
	}
	if c.View().Connected {
		t.Fatal("the view must stay disconnected")
	}
	if !c.publishCurrentAt(View{Connected: true, Observation: domain.Some(emptyObservation())}, 1, 0, clock.Now()) {
		t.Fatal("current epoch must publish")
	}
	if !c.View().Connected {
		t.Fatal("the view must be connected")
	}
}

// Rust: lib.rs::proof_canonicalizes_host_only_and_preserves_password_bytes
// Parity: RT-015.
func TestProofCanonicalizesHostOnlyAndPreservesPasswordBytes(t *testing.T) {
	a := domain.NewStoredAccount(uid(1), "Alice", "SIP.Example.com.:5060")
	first, err := AccountProof(a, domain.NewSecret("sëcret"))
	if err != nil || first != "4b717a03faac0a89b3d5a4a828af8082818949ce08e0f0a9aa24ef36a798126d" {
		t.Fatalf("first = %q, %v", first, err)
	}
	a.Domain = "sip.example.com:5061"
	a.Transport = domain.StoredTLS
	a.AuthUsername = domain.Some("Alice")
	if got, _ := AccountProof(a, domain.NewSecret("sëcret")); got != first {
		t.Fatalf("auth username equal to the username and a different port must not change the proof: %q", got)
	}
	if got, _ := AccountProof(a, domain.NewSecret("Sëcret")); got == first {
		t.Fatal("the password is case sensitive")
	}
	a.Username = "alice"
	if got, _ := AccountProof(a, domain.NewSecret("sëcret")); got == first {
		t.Fatal("the username is case sensitive")
	}
}

// Rust: lib.rs::proof_canonicalizes_ipv6_and_idna_transitional_names
// Parity: RT-015.
func TestProofCanonicalizesIpv6AndIdnaTransitionalNames(t *testing.T) {
	a := domain.NewStoredAccount(uid(1), "Alice", "[2001:0DB8:0:0:0:0:0:1]:5061")
	if got, err := AccountProof(a, domain.NewSecret("sëcret")); err != nil || got != "f01ab41f3e00d29663b3b8e4ccad14e6f04ad29aedeb363acbbf52cd5d54b63d" {
		t.Fatalf("ipv6 proof = %q, %v", got, err)
	}
	a.Domain = "faß.example"
	unicode, err := AccountProof(a, domain.NewSecret("sëcret"))
	if err != nil {
		t.Fatal(err)
	}
	a.Domain = "fass.example"
	if got, _ := AccountProof(a, domain.NewSecret("sëcret")); got != unicode {
		t.Fatal("ß must canonicalise to ss")
	}
}

// Rust: lib.rs::delimiters_and_utf8_are_unambiguous
// Parity: RT-015.
func TestDelimitersAndUtf8AreUnambiguous(t *testing.T) {
	a := domain.NewStoredAccount(uid(1), "a:b", "sip.example.com")
	b := domain.NewStoredAccount(uid(2), "a", "sip.example.com")
	pa, _ := AccountProof(a, domain.NewSecret("c"))
	pb, _ := AccountProof(b, domain.NewSecret("b:c"))
	if pa == pb {
		t.Fatal("length prefixes must disambiguate")
	}
	if _, err := AccountProof(domain.NewStoredAccount(uid(1), "a", "example.com/path"), domain.NewSecret("p")); err == nil {
		t.Fatal("a path in the domain must be refused")
	}
}

// Rust: lib.rs::snapshots_have_no_credential_capabilities_and_expire
// Parity: RT-022, RT-023.
func TestSnapshotsHaveNoCredentialCapabilitiesAndExpire(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	o := Observation{Revision: 1, LeaseSeconds: 15}
	c := isolatedClient(View{Connected: true, Observation: domain.Some(o)}, clock)
	c.viewAt = clock.Now().Add(-11 * time.Second)
	if c.View().Connected {
		t.Fatal("an expired view must be disconnected")
	}
	if c.View().Observation.IsSome() {
		t.Fatal("an expired view has no observation")
	}
	safe, err := c.View().MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"bearer", "proof", "password"} {
		if strings.Contains(string(safe), word) {
			t.Fatalf("the snapshot mentions %q: %s", word, safe)
		}
	}
}

// Rust: lib.rs::missing_engine_or_network_cannot_claim_master
// Parity: RT-053.
func TestMissingEngineOrNetworkCannotClaimMaster(t *testing.T) {
	st := state.NewAppState()
	st.Engine = state.EngineRunningStatus()
	st.Profiles = append(st.Profiles, state.AccountProfileWithEngine(domain.NewStoredAccount(uid(1), "a", "example.com"), 1))
	acc := state.NewAccountState(1)
	acc.Registration = domain.RegistrationRegistered
	st.Accounts[1] = acc
	links := []Link{{ID: "remote", ClientAccountID: uid(1).String(), Label: "Office", Mode: "direct"}}
	if ready, _ := advertised(links, st); len(ready) != 1 || ready[0] != "remote" {
		t.Fatalf("ready = %v", ready)
	}
	st.Network = platform.NetworkOffline
	ready, enabled := advertised(links, st)
	if len(ready) != 0 {
		t.Fatalf("offline ready = %v", ready)
	}
	if len(enabled) != 1 || enabled[0] != "remote" {
		t.Fatalf("enabled = %v", enabled)
	}
}
