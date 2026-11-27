package realtime

// Ports of the 5 tests of heartbeat.rs.

import (
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/wiring"
)

func heartbeatFixture() (*state.AppState, *cache) {
	st, profile := profileFixture()
	c := &cache{
		identity: domain.Some(identity{bearer: domain.NewSecret("test-only-token"), name: "Test device", installationID: insID('1')}),
		links:    []Link{{ID: accID('2'), ClientAccountID: uid(1).String(), Label: "Line", Mode: "direct"}},
		accounts: map[domain.UUID]cacheEntry{uid(1): {profile: profile}},
	}
	return st, c
}

// Rust: heartbeat.rs::a_registered_direct_alias_cannot_vouch_for_an_unregistered_gateway_alias
// Parity: RT-050, RT-053.
func TestARegisteredDirectAliasCannotVouchForAnUnregisteredGatewayAlias(t *testing.T) {
	st, c := heartbeatFixture()
	second := state.AccountProfileWithEngine(domain.NewStoredAccount(uid(2), "a", "example.com"), 2)
	st.Profiles = append(st.Profiles, second)
	st.Accounts[2] = state.NewAccountState(2)
	c.accounts[uid(2)] = cacheEntry{profile: second, gateway: domain.Some(c.links[0].ID)}
	alias := c.links[0]
	alias.ClientAccountID = uid(2).String()
	alias.Mode = "gateway"
	c.links = append(c.links, alias)
	ready, _, gateway := c.inputs(st)
	if len(ready) != 1 {
		t.Fatalf("ready = %v", ready)
	}
	if len(gateway) != 0 {
		t.Fatalf("gateway = %v", gateway)
	}
	reg := st.Accounts[2]
	reg.Registration = domain.RegistrationRegistered
	st.Accounts[2] = reg
	ready, _, gateway = c.inputs(st)
	if len(gateway) != 1 || len(ready) != 1 || gateway[0] != ready[0] {
		t.Fatalf("ready = %v gateway = %v", ready, gateway)
	}
}

// Rust: heartbeat.rs::applied_gateway_identity_cannot_vouch_for_a_reassociated_group_or_direct_mode
// Parity: RT-049, RT-050.
func TestAppliedGatewayIdentityCannotVouchForAReassociatedGroupOrDirectMode(t *testing.T) {
	st, c := heartbeatFixture()
	remote := c.links[0].ID
	e := c.accounts[uid(1)]
	e.gateway = domain.Some(remote)
	c.accounts[uid(1)] = e
	c.links[0].Mode = "gateway"
	if _, _, gw := c.inputs(st); len(gw) != 1 {
		t.Fatalf("gateway = %v", gw)
	}
	c.links[0].Mode = "direct"
	if ready, _, _ := c.inputs(st); len(ready) != 0 {
		t.Fatalf("ready = %v", ready)
	}
	if len(c.acceptedLinks(st)) != 1 {
		t.Fatal("same-account authority remains useful during mode transition")
	}
	c.links[0].ID = accID('6')
	if len(c.acceptedLinks(st)) != 0 {
		t.Fatal("a re-associated link must not be accepted")
	}
	if ready, _, _ := c.inputs(st); len(ready) != 0 {
		t.Fatalf("ready = %v", ready)
	}
}

// Rust: heartbeat.rs::maintenance_projection_cannot_bind_a_stale_claim_to_an_edited_profile
// Parity: RT-051, RT-054.
func TestMaintenanceProjectionCannotBindAStaleClaimToAnEditedProfile(t *testing.T) {
	st, c := heartbeatFixture()
	st.Profiles = append(st.Profiles, state.AccountProfileWithEngine(domain.NewStoredAccount(uid(2), "edited", "different.example"), 2))
	foreign := accID('3')
	c.links = append(c.links, Link{ID: foreign, ClientAccountID: uid(2).String(), Label: "Stale claim", Mode: "gateway"})
	own, _ := c.identity.Get()
	peerA, peerB := insID('4'), insID('5')
	obs := Observation{
		Revision: 2, LeaseSeconds: 3,
		Accounts: []Account{
			{AccountID: c.links[0].ID, Label: "Line", Master: domain.Some(Master{InstallationID: peerA, Name: "A peer", Kind: "desktop"})},
			{AccountID: foreign, Label: "Stale claim", Master: domain.Some(Master{InstallationID: peerB, Name: "B peer", Kind: "desktop"})},
		},
	}
	for _, id := range []string{own.installationID, peerA, peerB} {
		obs.Devices = append(obs.Devices, Device{InstallationID: id, Name: "Peer", Kind: "desktop", Online: true})
	}
	projected, links, err := c.project(obs, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(projected.Accounts) != 1 || len(projected.Devices) != 2 || len(links) != 1 {
		t.Fatalf("accounts %d devices %d links %d", len(projected.Accounts), len(projected.Devices), len(links))
	}
	// Rust builds the view without an installation id, so any master is "another" master.
	view := View{Connected: true, Observation: domain.Some(projected), Links: links}
	if !view.OtherMaster(uid(1)) {
		t.Fatal("peer A is another master")
	}
	if view.OtherMaster(uid(2)) {
		t.Fatal("the stale claim must not count")
	}
}

// Rust: heartbeat.rs::password_edit_with_reused_native_slot_invalidates_the_accepted_proof
// Parity: RT-040, RT-052.
func TestPasswordEditWithReusedNativeSlotInvalidatesTheAcceptedProof(t *testing.T) {
	rig := wiring.NewRig()
	settings := domain.NewStoredAccount(uid(1), "a", "example.com")
	if err := rig.Store.SaveAccount(settings, domain.SomeSecret("old password")); err != nil {
		t.Fatal(err)
	}
	old := rig.Store.State()
	profile := old.Profiles[0]
	id, _ := profile.EngineID.Get()
	client := isolatedClient(View{}, NewFakeClock(time.Time{}))
	client.heartbeat.c.accounts[profile.ID()] = cacheEntry{profile: profile, gateway: domain.Some(accID('2'))}
	rig.Store.Subscribe(func(o, n *state.AppState) { client.nativeChanged(o, n) })
	rig.Engine.ReuseNextAccountID(id)
	if err := rig.Store.SaveAccount(old.Profiles[0].Settings, domain.SomeSecret("new password")); err != nil {
		t.Fatal(err)
	}
	now := rig.Store.State()
	if now.Profiles[0] != profile {
		t.Fatal("same settings and reused native slot reproduce the race")
	}
	if now.PresenceRevision <= old.PresenceRevision {
		t.Fatal("the presence revision must move")
	}
	if _, ok := client.heartbeat.c.accounts[profile.ID()]; ok {
		t.Fatal("the cached proof must be invalidated")
	}
}

// Rust: heartbeat.rs::unchanged_ready_account_renews_during_maintenance_longer_than_the_lease
// Parity: RT-047, RT-048, RT-078.
func TestUnchangedReadyAccountRenewsDuringMaintenanceLongerThanTheLease(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	st, c := heartbeatFixture()
	client := isolatedClient(View{}, clock)
	client.heartbeat.c = *c
	var mu sync.Mutex
	var sends []time.Time
	done := make(chan struct{})
	go func() {
		defer close(done)
		client.renewLoop(func() *state.AppState { return st.Clone() }, func(_ identity, ready, enabled, gateway []string) (Observation, error) {
			if len(ready) != 1 || len(enabled) != 1 || ready[0] != enabled[0] || len(gateway) != 0 {
				t.Errorf("ready %v enabled %v gateway %v", ready, enabled, gateway)
			}
			mu.Lock()
			sends = append(sends, clock.Now())
			mu.Unlock()
			sleep(clock, 35*time.Millisecond)
			return Observation{Revision: 1, LeaseSeconds: 3, Accounts: []Account{}, Devices: []Device{}}, nil
		})
	}()
	// 4050 ms of fake time in 50 ms steps, each step after the loop is parked on its timer again.
	for elapsed := time.Duration(0); elapsed < 4050*time.Millisecond; elapsed += 50 * time.Millisecond {
		if !clock.WaitTimers(1, 5*time.Second) {
			t.Fatal("renewal loop is not waiting")
		}
		clock.Advance(50 * time.Millisecond)
	}
	waitFor(t, "last send to settle", func() bool { return clock.Pending() >= 1 })
	if !client.View().Connected {
		t.Fatal("the view must be connected")
	}
	if client.View().ValidForMs >= 3000 {
		t.Fatalf("validForMs = %d", client.View().ValidForMs)
	}
	client.Stop()
	clock.Advance(50 * time.Millisecond)
	<-done
	mu.Lock()
	defer mu.Unlock()
	if len(sends) < 4 {
		t.Fatalf("sends = %d", len(sends))
	}
	for i := 1; i < len(sends); i++ {
		if sends[i].Sub(sends[i-1]) >= 1600*time.Millisecond {
			t.Fatalf("gap %v between sends %d and %d", sends[i].Sub(sends[i-1]), i-1, i)
		}
	}
}
