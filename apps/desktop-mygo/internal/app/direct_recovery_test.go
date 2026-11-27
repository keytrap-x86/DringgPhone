package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/engine"
	"dringgphone/desktop/internal/realtime"
)

type directRecoveryFixture struct {
	h       *harness
	observe func(realtime.DirectRecoveryObservation)
	id      domain.UUID
	eid     domain.AccountID
	remote  string
}

func newDirectRecoveryFixture(t *testing.T) *directRecoveryFixture {
	f := &directRecoveryFixture{h: newHarness(t), remote: "acc_" + strings.Repeat("a", 32)}
	f.h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { f.observe = cfg.DirectRecovery; return f.h.rt, nil }
	f.h.up()
	f.h.waitRunning()
	f.eid = f.h.registered("direct-recovery")
	for _, p := range f.h.core.store.State().Profiles {
		if p.EngineID == domain.Some(f.eid) {
			f.id = p.ID()
		}
	}
	if f.observe == nil || f.id == (domain.UUID{}) {
		t.Fatal("app recovery seam was not wired")
	}
	t.Cleanup(func() { f.h.quit() })
	return f
}
func (f *directRecoveryFixture) view(epoch domain.Option[uint64], self bool) realtime.View {
	master := "peer"
	if self {
		master = "self"
	}
	return realtime.View{Connected: true, Enrolled: true, InstallationID: domain.Some("self"), ValidForMs: 3000,
		Links:       []realtime.Link{{ID: f.remote, ClientAccountID: f.id.String(), Mode: "direct"}},
		Observation: domain.Some(realtime.Observation{Revision: 9, LeaseSeconds: 3, Accounts: []realtime.Account{{AccountID: f.remote, Master: domain.Some(realtime.Master{InstallationID: master}), DirectRegistrationEpoch: epoch}}})}
}
func (f *directRecoveryFixture) send(v realtime.View) {
	f.observe(realtime.DirectRecoveryObservation{View: v, NativeRevision: f.h.core.store.State().PresenceRevision, RoutingReady: true})
}
func (f *directRecoveryFixture) flush(t *testing.T) {
	t.Helper()
	if _, err := Wait(f.h.core, time.Second, func(*Env) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
}
func (f *directRecoveryFixture) registers() int {
	want := fmt.Sprintf("setRegistered:%d:true", f.eid)
	n := 0
	for _, call := range f.h.fe.Calls() {
		if call == want {
			n++
		}
	}
	return n
}
func (f *directRecoveryFixture) pending() bool {
	r := &f.h.core.directRecovery
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.entries[f.id]
	return e != nil && e.pending.IsSome()
}

func TestDirectRecoveryRefreshesOnceForWithdrawalsWithStableOrChangedMaster(t *testing.T) {
	for _, initialSelf := range []bool{true, false} {
		t.Run(fmt.Sprint(initialSelf), func(t *testing.T) {
			f := newDirectRecoveryFixture(t)
			f.h.registered("unrelated")
			f.send(f.view(domain.Some(uint64(14)), initialSelf))
			f.flush(t)
			if f.registers() != 0 {
				t.Fatal("initial nonzero epoch caused a registration")
			}
			before := len(f.h.fe.Calls())
			f.send(f.view(domain.Some(uint64(15)), true))
			f.flush(t)
			if f.registers() != 1 {
				t.Fatal("withdrawal epoch did not refresh the exact account once")
			}
			for revision := uint64(10); revision < 20; revision++ {
				v := f.view(domain.Some(uint64(15)), true)
				o := v.Observation.Unwrap()
				o.Revision = revision
				v.Observation = domain.Some(o)
				f.send(v)
			}
			f.flush(t)
			if f.registers() != 1 {
				t.Fatal("global revision or stable epoch repeated recovery")
			}
			for _, call := range f.h.fe.Calls()[before:] {
				if call != fmt.Sprintf("setRegistered:%d:true", f.eid) {
					t.Fatalf("recovery mutated another account/media: %s", call)
				}
			}
			if !f.h.core.store.State().Profiles[0].Settings.Enabled {
				t.Fatal("recovery rewrote enabled flag")
			}
		})
	}
}

func TestDirectRecoveryRetainsLiveCallAndBusyDeferralsUntilIdle(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprint(busy), func(t *testing.T) {
			f := newDirectRecoveryFixture(t)
			f.send(f.view(domain.Some(uint64(0)), true))
			var release func()
			if busy {
				release = f.h.core.acct.begin(&f.id)
				defer release()
			} else {
				f.h.active(91, f.eid)
			}
			f.send(f.view(domain.Some(uint64(1)), true))
			f.flush(t)
			if f.registers() != 0 || !f.pending() {
				t.Fatal("deferred epoch was consumed or registered during call/edit")
			}
			if busy {
				release()
				f.h.core.signalUI()
			} else {
				f.h.pump.emit(domain.NewCallStateEvent(91, f.eid, domain.CallEnded, domain.DirectionOutgoing, "sip:fake@invalid", 200, ""))
			}
			waitFor(t, "deferred recovery", time.Second, func() bool { return f.registers() == 1 })
			f.flush(t)
			if f.pending() {
				t.Fatal("completed recovery stayed pending")
			}
		})
	}
}

func TestDirectRecoveryRejectsStaleQueuedIdentityDisabledHostedAndAuthority(t *testing.T) {
	for _, mutation := range []string{"disabled", "deleted", "edited", "native-config", "hosted", "other-master", "stale-native-revision", "expired", "quitting"} {
		t.Run(mutation, func(t *testing.T) {
			f := newDirectRecoveryFixture(t)
			f.send(f.view(domain.Some(uint64(0)), true))
			release := f.h.blockSlowLane()
			defer release()
			f.send(f.view(domain.Some(uint64(1)), true))
			// Drift is injected while the accepted recovery waits, proving the
			// execution-time guard rather than the normal account queue's order.
			s := f.h.core.store
			switch mutation {
			case "disabled":
				if err := s.SetAccountEnabled(false, f.id); err != nil {
					t.Fatal(err)
				}
			case "deleted":
				if err := s.DeleteAccount(f.id); err != nil {
					t.Fatal(err)
				}
			case "edited":
				p := s.State().Profiles[0].Settings
				p.DisplayName = domain.Some("changed")
				if err := s.SaveAccount(p, domain.None[domain.Secret]()); err != nil {
					t.Fatal(err)
				}
			case "native-config":
				f.h.core.directRecovery.mu.Lock()
				e := f.h.core.directRecovery.entries[f.id]
				e.identity.config.Domain = "stale"
				f.h.core.directRecovery.mu.Unlock()
			case "hosted":
				f.h.core.gateway.RoutesMu.Lock()
				f.h.core.gateway.Routes[f.id] = domain.None[appengine.GatewayRoute]()
				f.h.core.gateway.RoutesMu.Unlock()
			case "other-master":
				f.send(f.view(domain.Some(uint64(1)), false))
			case "stale-native-revision":
				f.observe(realtime.DirectRecoveryObservation{View: f.view(domain.Some(uint64(1)), true), NativeRevision: s.State().PresenceRevision + 1, RoutingReady: true})
			case "expired":
				f.h.core.directRecovery.mu.Lock()
				f.h.core.directRecovery.validUntil = time.Time{}
				f.h.core.directRecovery.mu.Unlock()
			case "quitting":
				f.h.core.quitting.Store(true)
				defer f.h.core.quitting.Store(false)
			}
			release()
			f.flush(t)
			if f.registers() != 0 {
				t.Fatal("stale/disabled/hosted/unowned account was registered")
			}
		})
	}
}

func TestDirectRecoveryOldBackendAndEpochResetEarnNewBaselines(t *testing.T) {
	f := newDirectRecoveryFixture(t)
	for _, v := range []realtime.View{f.view(domain.None[uint64](), true), f.view(domain.Some(uint64(12)), true), f.view(domain.Some(uint64(3)), true), f.view(domain.None[uint64](), true), f.view(domain.Some(uint64(99)), true)} {
		f.send(v)
		f.flush(t)
	}
	if f.registers() != 0 {
		t.Fatal("old backend, initial epoch or decreasing/reset epoch caused recovery")
	}
	f.send(f.view(domain.Some(uint64(100)), false))
	f.flush(t)
	if f.registers() != 0 || f.pending() {
		t.Fatal("non-master retained a withdrawal it must not recover")
	}
	f.send(f.view(domain.Some(uint64(100)), true))
	f.flush(t)
	if f.registers() != 0 {
		t.Fatal("later ownership reused an old withdrawal")
	}
	f.send(f.view(domain.Some(uint64(101)), true))
	f.flush(t)
	if f.registers() != 1 {
		t.Fatal("new withdrawal on the current master did not recover")
	}
}

func TestDirectRecoveryLosingOwnershipCancelsDeferredWithdrawal(t *testing.T) {
	for _, noMaster := range []bool{false, true} {
		t.Run(fmt.Sprint(noMaster), func(t *testing.T) {
			f := newDirectRecoveryFixture(t)
			f.send(f.view(domain.Some(uint64(0)), true))
			f.h.active(91, f.eid)
			f.send(f.view(domain.Some(uint64(1)), true))
			if !f.pending() {
				t.Fatal("live call did not defer recovery")
			}
			v := f.view(domain.Some(uint64(1)), false)
			if noMaster {
				o := v.Observation.Unwrap()
				o.Accounts[0].Master = domain.None[realtime.Master]()
				v.Observation = domain.Some(o)
			}
			f.send(v)
			if f.pending() {
				t.Fatal("stale owner retained pending recovery")
			}
			f.h.pump.emit(domain.NewCallStateEvent(91, f.eid, domain.CallEnded, domain.DirectionOutgoing, "sip:fake@invalid", 200, ""))
			f.send(f.view(domain.Some(uint64(1)), true))
			f.flush(t)
			if f.registers() != 0 {
				t.Fatal("ownership round trip retriggered an old epoch")
			}
		})
	}
}

func TestDirectRecoveryWaitsForNewRoutingPlanAndFreshAuthority(t *testing.T) {
	f := newDirectRecoveryFixture(t)
	f.send(f.view(domain.Some(uint64(0)), true))
	v := f.view(domain.Some(uint64(1)), true)
	f.observe(realtime.DirectRecoveryObservation{View: v, NativeRevision: f.h.core.store.State().PresenceRevision, RoutingReady: false})
	f.flush(t)
	if f.registers() != 0 || !f.pending() {
		t.Fatal("unapplied routing plan consumed/dispatched recovery")
	}
	f.send(v)
	f.flush(t)
	if f.registers() != 1 {
		t.Fatal("fresh successful routing plan did not release recovery")
	}
}

func TestDirectRecoveryNativeSummaryMustMatchProviderSettings(t *testing.T) {
	f := newDirectRecoveryFixture(t)
	st := f.h.core.store.State()
	if _, ok := recoveryIdentity(st, f.id); !ok {
		t.Fatal("coherent direct identity rejected")
	}
	a := st.Accounts[f.eid]
	config := a.Config.Unwrap()
	config.Domain = "gateway.invalid"
	a.Config = domain.Some(config)
	st.Accounts[f.eid] = a
	if _, ok := recoveryIdentity(st, f.id); ok {
		t.Fatal("native gateway/config drift accepted as direct")
	}
}

func TestDirectRecoveryDefersOfflineAndRequiresFreshAuthorityOnReturn(t *testing.T) {
	f := newDirectRecoveryFixture(t)
	f.send(f.view(domain.Some(uint64(0)), true))
	f.h.active(91, f.eid)
	f.send(f.view(domain.Some(uint64(1)), true))
	f.h.core.store.SetNetwork(platform.NetworkOffline)
	f.h.pump.emit(domain.NewCallStateEvent(91, f.eid, domain.CallEnded, domain.DirectionOutgoing, "sip:fake@invalid", 200, ""))
	f.flush(t)
	if f.registers() != 0 || !f.pending() {
		t.Fatal("offline state dispatched or consumed recovery")
	}
	f.h.core.store.SetNetwork(platform.NetworkOnline)
	f.flush(t)
	if f.registers() != 0 {
		t.Fatal("return online used stale native revision")
	}
	f.send(f.view(domain.Some(uint64(1)), true))
	f.flush(t)
	if f.registers() != 1 {
		t.Fatal("fresh online authority did not release recovery")
	}
}

func TestDirectRecoveryIntermediateDeletionCannotReuseOldToken(t *testing.T) {
	f := newDirectRecoveryFixture(t)
	f.send(f.view(domain.Some(uint64(0)), true))
	f.h.active(91, f.eid)
	f.send(f.view(domain.Some(uint64(1)), true))
	if !f.pending() {
		t.Fatal("no deferred epoch")
	}
	before := f.h.core.store.State()
	removed := before.Clone()
	removed.ProfileRemoved(f.id)
	f.h.core.invalidateDirectRecoveryIdentity(before, removed)
	f.h.core.invalidateDirectRecoveryIdentity(removed, before)
	// The eventual native/config identity is deliberately identical. Only
	// observing the intermediate removal protects this incarnation boundary.
	f.send(f.view(domain.Some(uint64(1)), true))
	f.h.pump.emit(domain.NewCallStateEvent(91, f.eid, domain.CallEnded, domain.DirectionOutgoing, "sip:fake@invalid", 200, ""))
	f.flush(t)
	if f.registers() != 0 || f.pending() {
		t.Fatal("recreated identity inherited a previous incarnation's epoch")
	}
}

type recoveryRegistrationEngine struct {
	appengine.EngineClient
	registered func(domain.AccountID)
}

func (e recoveryRegistrationEngine) SetRegistered(id domain.AccountID, on bool) error {
	err := e.EngineClient.SetRegistered(id, on)
	if err == nil && on && e.registered != nil {
		e.registered(id)
	}
	return err
}

func TestDirectRecoverySynchronousRegistrationEventsCannotRetriggerEpoch(t *testing.T) {
	f := &directRecoveryFixture{h: newHarness(t), remote: "acc_" + strings.Repeat("a", 32)}
	f.h.deps.Realtime = func(cfg realtime.Config) (RealtimeClient, error) { f.observe = cfg.DirectRecovery; return f.h.rt, nil }
	f.h.deps.Engine = func(engine.Options) (EngineBundle, error) {
		return EngineBundle{Client: recoveryRegistrationEngine{EngineClient: &fxEngine{f.h.fe, f.h.fx}, registered: func(id domain.AccountID) {
			f.h.pump.emit(domain.NewRegistrationEvent(id, domain.RegistrationInProgress, 0, ""))
			f.observe(realtime.DirectRecoveryObservation{View: realtime.View{}, NativeRevision: ^uint64(0)})
			f.h.pump.emit(domain.NewRegistrationEvent(id, domain.RegistrationRegistered, 200, "OK"))
			f.send(f.view(domain.Some(uint64(1)), true))
		}}, Pump: f.h.pump}, nil
	}
	f.h.up()
	f.h.waitRunning()
	defer f.h.quit()
	f.eid = f.h.registered("direct-recovery")
	f.id = f.h.core.store.State().Profiles[0].ID()
	f.send(f.view(domain.Some(uint64(0)), true))
	f.send(f.view(domain.Some(uint64(1)), true))
	f.flush(t)
	f.flush(t)
	if f.registers() != 1 || f.pending() || f.h.core.UIViolations() != 0 {
		t.Fatal("registration callbacks retriggered or blocked UI")
	}
	for _, bad := range []string{"handleNetworkChange", "removeAccountIfIdle:"} {
		if slices.ContainsFunc(f.h.fe.Calls(), func(s string) bool { return strings.HasPrefix(s, bad) }) {
			t.Fatal("recovery changed media or account identity")
		}
	}
	if f.h.core.store.State().Network != platform.NetworkOnline || f.h.core.store.State().Engine.Kind != state.EngineRunning {
		t.Fatal("recovery changed lifecycle")
	}
}
