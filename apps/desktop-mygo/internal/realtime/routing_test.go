package realtime

import (
	"errors"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/wiring"
)

type routingRig struct {
	store   *intents.Store
	native  *engine.FakeEngine
	secrets *platform.InMemorySecretStore
	prefs   *platform.InMemoryPreferences
	gateway *engine.GatewayEngine
	route   Route
}

func newRoutingRig(t *testing.T) *routingRig { return newRoutingRigTLS(t, domain.TLSAvailable()) }

func newRoutingRigTLS(t *testing.T, tls domain.TlsStatus) *routingRig {
	t.Helper()
	native := engine.NewFakeEngine()
	native.SetTLS(tls)
	secrets := platform.NewInMemorySecretStore()
	prefs := platform.NewInMemoryPreferences()
	gateway := engine.NewGatewayEngine(native, map[domain.UUID]domain.Option[engine.GatewayRoute]{})
	InstallValidator(gateway)
	store := wiring.NewStore(wiring.Config{Engine: gateway, Clock: platform.SystemClock{}, Secrets: secrets, Prefs: prefs,
		Identity: platform.NewAppIdentity(domain.None[string]())})
	native.SetEventSink(func(e domain.Event) { store.ApplyEvent(e) })
	store.Start()
	settings := domain.NewStoredAccount(uid(1), "Alice", "sip.example.com")
	if err := store.SaveAccount(settings, domain.SomeSecret("sëcret")); err != nil {
		t.Fatal(err)
	}
	proof, err := AccountProof(settings, domain.NewSecret("sëcret"))
	if err != nil {
		t.Fatal(err)
	}
	return &routingRig{store: store, native: native, secrets: secrets, prefs: prefs, gateway: gateway, route: Route{
		LocalID: uid(1).String(), RemoteID: accID('a'), Proof: domain.NewSecret(proof), Username: dgpID('b'), Password: domain.NewSecret(strings.Repeat("c", 43)),
	}}
}

func (r *routingRig) routesLen() int {
	r.gateway.RoutesMu.Lock()
	defer r.gateway.RoutesMu.Unlock()
	return len(r.gateway.Routes)
}

func okReserve([]string) error { return nil }

// Rust: routing.rs::edited_provider_credentials_never_use_an_old_gateway_route
// Parity: RT-063.
func TestEditedProviderCredentialsNeverUseAnOldGatewayRoute(t *testing.T) {
	r := newRoutingRig(t)
	if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{r.route}}); err != nil {
		t.Fatal(err)
	}
	changed := r.store.State().Profiles[0].Settings
	changed.Username = "Other"
	if err := r.store.SaveAccount(changed, domain.SomeSecret("new password")); err != nil {
		t.Fatal(err)
	}
	added := r.native.AddedConfigs()
	if added[len(added)-1].Username != "Other" {
		t.Fatalf("native username = %q", added[len(added)-1].Username)
	}
	pws := r.native.Passwords()
	if pw, _ := pws[len(pws)-1].Get(); pw.Reveal() != "new password" {
		t.Fatal("the edited account must register with its own password, not the old route")
	}
	proof, err := AccountProof(changed, domain.NewSecret("new password"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Claims: []Claim{{LocalID: changed.ID.String(), Proof: domain.NewSecret(proof)}}}); err != nil {
		t.Fatal(err)
	}
	if r.routesLen() != 0 {
		t.Fatal("the old route must be gone")
	}
	if pw, _ := r.secrets.Password(changed.ID); !domain.SecretOptionEqual(pw, domain.SomeSecret("new password")) {
		t.Fatal("the saved password must be untouched")
	}
}

// Rust: routing.rs::failed_marker_or_native_handoff_never_commits_a_route_and_retry_can_recover
// Parity: RT-066.
func TestFailedMarkerOrNativeHandoffNeverCommitsARouteAndRetryCanRecover(t *testing.T) {
	r := newRoutingRig(t)
	plan := Plan{Routes: []Route{r.route}}
	if err := ApplyPlan(r.store, r.secrets, r.gateway, func([]string) error { return errors.New("disk full") }, plan); err == nil {
		t.Fatal("a failing reserve must fail apply")
	}
	if r.routesLen() != 0 {
		t.Fatal("no route may be committed")
	}
	r.native.FailOp("removeAccountIfIdle", domain.Some(domain.NewEngineError(domain.ErrInvalidState, "busy")))
	if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, plan); err == nil {
		t.Fatal("a failing native removal must fail apply")
	}
	if r.routesLen() != 0 {
		t.Fatal("no route may be committed")
	}
	if r.store.State().Profiles[0].EngineID.IsNone() {
		t.Fatal("the engine id must be kept")
	}
	r.native.FailOp("removeAccountIfIdle", domain.None[domain.EngineError]())
	r.native.FailNext("addAccount", domain.NewEngineError(domain.ErrInternal, "try again"), 1)
	if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, plan); err == nil {
		t.Fatal("a failing native add must fail apply")
	}
	if r.store.State().Profiles[0].EngineID.IsSome() {
		t.Fatal("the engine id must be gone after a failed add")
	}
	if r.routesLen() != 0 {
		t.Fatal("no route may be committed")
	}
	if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, plan); err != nil {
		t.Fatal(err)
	}
	if r.store.State().Profiles[0].EngineID.IsNone() {
		t.Fatal("the retry must re-add the account")
	}
	pws := r.native.Passwords()
	if pw, _ := pws[len(pws)-1].Get(); pw.Reveal() != strings.Repeat("c", 43) {
		t.Fatal("the gateway password must reach the engine")
	}
	if pw, _ := r.secrets.Password(uid(1)); !domain.SecretOptionEqual(pw, domain.SomeSecret("sëcret")) {
		t.Fatal("the saved provider password must be untouched")
	}
	if r.store.State().Profiles[0].Settings.Domain != "sip.example.com" {
		t.Fatal("the saved provider domain must be untouched")
	}
}
