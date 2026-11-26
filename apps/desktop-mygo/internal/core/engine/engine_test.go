package engine

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

func u(n uint64) domain.UUID { return domain.UUIDFromUint64(n) }

// Rust: engine/gateway.rs::reserved_hosted_route_never_registers_directly_without_secret
// Parity: CORE-079.
func TestReservedHostedRouteNeverRegistersDirectlyWithoutSecret(t *testing.T) {
	fake := NewFakeEngine()
	engine := NewGatewayEngine(fake, map[domain.UUID]domain.Option[GatewayRoute]{u(1): domain.None[GatewayRoute]()})
	config := domain.NewAccountConfiguration("provider-user", "provider.example")
	config.UUID = domain.Some(u(1))
	if _, err := engine.AddAccount(config, domain.SomeSecret("provider-secret")); err == nil {
		t.Fatal("expected an error")
	}
	if len(fake.Calls()) != 0 {
		t.Fatalf("calls: %v", fake.Calls())
	}
	config.UUID = domain.Some(u(2))
	if _, err := engine.AddAccount(config, domain.SomeSecret("provider-secret")); err != nil {
		t.Fatalf("unrouted account: %v", err)
	}
}

// Rust: engine/gateway.rs::hosted_route_keeps_provider_configuration_and_blocks_provider_presence
// Parity: CORE-081, CORE-082.
func TestHostedRouteKeepsProviderConfigurationAndBlocksProviderPresence(t *testing.T) {
	fake := NewFakeEngine()
	route := GatewayRoute{Username: "device", Domain: "phone.dringg.com:5061", Proof: domain.None[string](), Password: domain.NewSecret("gateway-secret")}
	engine := NewGatewayEngine(fake, map[domain.UUID]domain.Option[GatewayRoute]{u(1): domain.Some(route)})
	config := domain.NewAccountConfiguration("provider-user", "provider.example")
	config.UUID = domain.Some(u(1))
	id, err := engine.AddAccount(config, domain.SomeSecret("provider-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if config.Username != "provider-user" {
		t.Error("the caller's configuration was modified")
	}
	added := fake.AddedConfigs()
	routed := added[len(added)-1]
	if routed.Transport != domain.TransportTLS {
		t.Error("transport")
	}
	if routed.Srtp != domain.SrtpMandatory {
		t.Error("srtp")
	}
	if routed.OutboundProxy != domain.Some("phone.dringg.com:5061") {
		t.Error("proxy")
	}
	if routed.AuthUsername != domain.Some("device") {
		t.Error("auth")
	}
	if !reflect.DeepEqual(fake.Passwords(), []domain.Option[domain.Secret]{domain.SomeSecret("gateway-secret")}) {
		t.Error("passwords")
	}
	if _, err := engine.MakeCall(id, "sip:100@provider.example"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range fake.Calls() {
		if strings.Contains(s, "device@phone.dringg.com:5061") {
			found = true
		}
	}
	if !found {
		t.Errorf("calls: %v", fake.Calls())
	}
	if _, err := engine.SubscribePresence(id, "100"); err == nil {
		t.Error("presence must be blocked")
	}
	if err := engine.RemoveAccount(id); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.SubscribePresence(id, "100"); err != nil {
		t.Errorf("presence after remove: %v", err)
	}
}

// new (no Rust test): CORE-079 refusal text, CORE-082 presence text, CORE-081 rewrite.
func TestGatewayMessagesAndRewrite(t *testing.T) {
	fake := NewFakeEngine()
	routes := map[domain.UUID]domain.Option[GatewayRoute]{
		u(1): domain.None[GatewayRoute](),
		u(2): domain.Some(GatewayRoute{Username: "dev", Domain: "gw:5061", Password: domain.NewSecret("pw")}),
	}
	g := NewGatewayEngine(fake, routes)
	c := domain.NewAccountConfiguration("p", "d")
	c.UUID = domain.Some(u(1))
	c.SrtpAllowInsecureSignaling = true
	_, err := g.AddAccount(c, domain.NoSecret())
	var ee domain.EngineError
	if !errors.As(err, &ee) || ee.Kind != domain.ErrInvalidState || ee.Message != "Hosted credentials unavailable; direct registration is blocked" {
		t.Errorf("reserved: %v", err)
	}
	c.UUID = domain.Some(u(2))
	id, err := g.AddAccount(c, domain.NoSecret())
	if err != nil {
		t.Fatal(err)
	}
	r := fake.AddedConfigs()[0]
	if r.Username != "dev" || r.Domain != "gw:5061" || r.SrtpAllowInsecureSignaling || r.AuthUsername != domain.Some("dev") {
		t.Errorf("rewrite: %+v", r)
	}
	_, err = g.SubscribePresence(id, "x")
	if !errors.As(err, &ee) || ee.Message != "Provider presence is unavailable through hosted calling" || ee.Kind != domain.ErrInvalidState {
		t.Errorf("presence: %v", err)
	}
	if err := g.RemoveAccountIfIdle(id); err != nil {
		t.Fatal(err)
	}
	if _, err := g.SubscribePresence(id, "x"); err != nil {
		t.Error("hosted mark cleared by remove_account_if_idle")
	}
}

// new (no Rust test): CORE-080 a failing validator proof falls back to direct registration.
func TestGatewayFailedProofFallsBackToDirectRegistration(t *testing.T) {
	fake := NewFakeEngine()
	route := GatewayRoute{Username: "dev", Domain: "gw:5061", Password: domain.NewSecret("pw"), Proof: domain.Some("proof-1")}
	g := NewGatewayEngine(fake, map[domain.UUID]domain.Option[GatewayRoute]{u(1): domain.Some(route)})
	c := domain.NewAccountConfiguration("provider-user", "provider.example")
	c.UUID = domain.Some(u(1))
	// No validator installed: the route is used.
	if _, err := g.AddAccount(c, domain.SomeSecret("direct")); err != nil {
		t.Fatal(err)
	}
	var seen string
	g.SetRouteValidator(func(cfg domain.AccountConfiguration, p domain.Option[domain.Secret], proof string) bool {
		if !domain.SecretOptionEqual(p, domain.SomeSecret("direct")) {
			t.Errorf("validator password: %v", p)
		}
		seen = proof
		return false
	})
	id, err := g.AddAccount(c, domain.SomeSecret("direct"))
	if err != nil || seen != "proof-1" {
		t.Fatalf("%v %q", err, seen)
	}
	added := fake.AddedConfigs()
	if added[1].Username != "provider-user" || added[1].Domain != "provider.example" {
		t.Errorf("not the original configuration: %+v", added[1])
	}
	if !domain.SecretOptionEqual(fake.Passwords()[1], domain.SomeSecret("direct")) {
		t.Error("direct password")
	}
	if _, err := g.SubscribePresence(id, "x"); err != nil {
		t.Error("a directly registered account is not hosted")
	}
	g.SetRouteValidator(func(domain.AccountConfiguration, domain.Option[domain.Secret], string) bool { return true })
	if _, err := g.AddAccount(c, domain.NoSecret()); err != nil || fake.AddedConfigs()[2].Username != "dev" {
		t.Error("valid proof uses the route")
	}
}

// new (no Rust test): CORE-077/CORE-078 NoEngine and the trait defaults.
// Parity: CORE-076.
func TestNoEngineAndTraitDefaults(t *testing.T) {
	var e EngineClient = NoEngine{}
	check := func(name string, err error) {
		t.Helper()
		var ee domain.EngineError
		if !errors.As(err, &ee) || ee.Kind != domain.ErrInvalidState || ee.Message != "The phone engine is not running." {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := e.AddAccount(domain.NewAccountConfiguration("a", "b"), domain.NoSecret())
	check("AddAccount", err)
	_, err = e.MakeCall(1, "x")
	check("MakeCall", err)
	_, err = e.History(0, 1)
	check("History", err)
	check("Answer", e.Answer(1))
	_, _, err = e.SelectedAudioDevices()
	check("SelectedAudioDevices", err)
	if !e.PersistenceStatus().IsUnknown() || !e.TLSStatus().IsUnknown() {
		t.Error("statuses are Unknown")
	}
	e.Shutdown()
	for name, want := range map[string]string{
		"SetAvailability":     "InvalidState(0): The phone engine is not running.",
		"RemoveAccountIfIdle": "InvalidState(0): Atomic account handoff unavailable",
		"DeclineIncoming":     "InvalidState(0): Branch-local rejection is unavailable",
	} {
		var err error
		switch name {
		case "SetAvailability":
			err = e.SetAvailability(domain.AvailabilityBusy)
		case "RemoveAccountIfIdle":
			err = e.RemoveAccountIfIdle(1)
		case "DeclineIncoming":
			err = e.DeclineIncoming(1)
		}
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if MaxCalls != 4 {
		t.Error("MAX_CALLS")
	}
	// The fake keeps the defaults it does not override.
	f := NewFakeEngine()
	if err := f.DeclineIncoming(1); err == nil || err.Error() != "InvalidState(0): Branch-local rejection is unavailable" {
		t.Error("fake decline default")
	}
	if err := f.SetAvailability(domain.AvailabilityAway); err == nil || err.Error() != "InvalidState(0): Own availability is unsupported by this engine" {
		t.Error("fake availability default")
	}
}

// new (no Rust test): CORE-083/CORE-084 fake ids, logs, failure injection and persistence gating.
func TestFakeEngineBasics(t *testing.T) {
	f := NewFakeEngine()
	id, _ := f.AddAccount(domain.NewAccountConfiguration("1003", "pbx"), domain.SomeSecret("secret"))
	id2, _ := f.AddAccount(domain.NewAccountConfiguration("1004", "pbx"), domain.NoSecret())
	if pw := f.Passwords(); len(pw) != 2 || !domain.SecretOptionEqual(pw[0], domain.SomeSecret("secret")) || pw[1].IsSome() || domain.RevealOr(pw[0], "") != "secret" {
		t.Error("recorded passwords")
	}
	call, _ := f.MakeCall(id, "600")
	call2, _ := f.MakeCall(id, "601")
	pres, _ := f.SubscribePresence(id, "602")
	if id != 1 || id2 != 2 || call != 10 || call2 != 11 || pres != 1 {
		t.Errorf("ids %v %v %v %v %v", id, id2, call, call2, pres)
	}
	_ = f.Answer(call)
	_ = f.SetHold(call, false)
	_ = f.SetMute(call, true)
	_ = f.SendDtmf(call, "5")
	_ = f.Transfer(call, "602")
	_ = f.HangUp(call)
	want := []string{"addAccount:1003@pbx", "addAccount:1004@pbx", "makeCall:1:600", "makeCall:1:601", "answer:10", "hold:10:false", "mute:10:true", "dtmf:10:5", "transfer:10:602", "hangUp:10"}
	if !reflect.DeepEqual(f.Calls(), want) {
		t.Errorf("calls %v", f.Calls())
	}
	if !reflect.DeepEqual(f.DBCalls(), []string{"subscribePresence:1:602"}) {
		t.Errorf("db calls %v", f.DBCalls())
	}
	for _, got := range []string{fmt.Sprintf("%v", f), fmt.Sprintf("%+v", f), fmt.Sprintf("%#v", f)} {
		if got != "FakeEngine{<redacted>}" {
			t.Errorf("the fake must be redacted when formatted: %s", got)
		}
	}
	if strings.Contains(fmt.Sprintf("%+v", f), "secret") {
		t.Error("password leaked")
	}

	boom := domain.EngineErrorFromStatus(6, "boom")
	f.FailOp("answer", domain.Some(boom))
	if f.Answer(call) != boom {
		t.Error("fail_op")
	}
	f.FailOp("answer", domain.None[domain.EngineError]())
	if f.Answer(call) != nil {
		t.Error("fail_op cleared")
	}
	f.FailNext("hangUp", boom, 2)
	if f.HangUp(call) != boom || f.HangUp(call) != boom || f.HangUp(call) != nil {
		t.Error("fail_next counts down")
	}
	f.FailWith(domain.Some(boom))
	if _, err := f.Statistics(call); err != boom {
		t.Error("fail_with")
	}
	f.FailWith(domain.None[domain.EngineError]())

	f.SetPersistence(domain.PersistenceDisabled())
	_, err := f.SavedAccounts()
	var ee domain.EngineError
	if !errors.As(err, &ee) || ee.Kind != domain.ErrInvalidState || ee.Message != "persistence is not enabled" {
		t.Errorf("persistence gating: %v", err)
	}
	f.SetPersistence(domain.PersistenceUnavailable("p", "r"))
	if f.ClearHistory() == nil {
		t.Error("unavailable persistence")
	}
	if domain.PersistenceEnabled("/fake/dringg.sqlite") != NewFakeEngine().PersistenceStatus() || !NewFakeEngine().TLSStatus().IsAvailable() {
		t.Error("defaults")
	}
}

// new (no Rust test): CORE-083 events delivered before MakeCall returns, once, through the sink.
func TestFakeEngineEventsBeforeReturn(t *testing.T) {
	f := NewFakeEngine()
	var mu sync.Mutex
	var got []domain.Event
	f.SetEventSink(func(e domain.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	ev := domain.CallStateEvent{Call: 10, Account: 1, State: domain.CallDialing}
	f.SetEventsBeforeMakeCallReturns([]domain.Event{ev})
	f.SetEventsBeforePresenceReturns([]domain.Event{domain.PresenceEvent{Subscription: 1}})
	_, _ = f.MakeCall(1, "x")
	_, _ = f.MakeCall(1, "y")
	_, _ = f.SubscribePresence(1, "x")
	if len(got) != 2 || got[0] != domain.Event(ev) {
		t.Errorf("events %v", got)
	}
}

// new (no Rust test): fake persistence operations (saved accounts, history, devices).
func TestFakeEnginePersistenceAndDevices(t *testing.T) {
	f := NewFakeEngine()
	a := domain.NewSavedAccount("a", "d")
	a.SortOrder = 2
	b := domain.NewSavedAccount("b", "d")
	b.SortOrder = 1
	ua, _ := f.SaveAccount(a)
	ub, _ := f.SaveAccount(b)
	if ua != u(0x1000) || ub != u(0x1001) {
		t.Errorf("generated uuids %v %v", ua, ub)
	}
	rows, _ := f.SavedAccounts()
	if rows[0].Username != "b" || rows[1].Username != "a" || rows[0].UUID != domain.Some(ub) {
		t.Errorf("sorted by sort_order: %+v", rows)
	}
	a.UUID = domain.Some(ua)
	a.Username = "a2"
	_, _ = f.SaveAccount(a)
	if len(f.Saved()) != 2 || f.Saved()[0].Username != "a2" {
		t.Error("replace keeps position")
	}
	var ee domain.EngineError
	if err := f.DeleteSavedAccount(u(99)); !errors.As(err, &ee) || ee.Kind != domain.ErrNotFound || ee.Status != 3 || ee.Message != "no such account" {
		t.Errorf("%v", err)
	}
	if f.DeleteSavedAccount(ua) != nil || len(f.Saved()) != 1 {
		t.Error("delete")
	}

	f.SetHistory([]domain.HistoryEntry{{ID: 1}, {ID: 2}, {ID: 3}})
	h, _ := f.History(1, 5)
	n, _ := f.HistoryCount()
	if len(h) != 2 || h[0].ID != 2 || n != 3 {
		t.Error("history paging")
	}
	if err := f.DeleteHistoryEntry(9); !errors.As(err, &ee) || ee.Message != "no such history entry" {
		t.Error("history not found")
	}
	_ = f.DeleteHistoryEntry(2)
	_ = f.ClearHistory()
	if n, _ := f.HistoryCount(); n != 0 {
		t.Error("clear")
	}

	mic := domain.AudioDevice{ID: 0, Name: "Mic", Driver: "CoreAudio"}
	spk := domain.AudioDevice{ID: 1, Name: "Speaker", Driver: "CoreAudio"}
	f.SetDevices([]domain.AudioDevice{mic, spk})
	c0, p0, _ := f.SelectedAudioDevices()
	if !c0.IsSystemDefault() || !p0.IsSystemDefault() {
		t.Error("default selection")
	}
	_ = f.SetAudioDevices(domain.DeviceSelection(0), domain.DeviceSelection(1))
	spk2 := spk
	spk2.ID = 0
	f.SetDevicesAfterRefresh([]domain.AudioDevice{spk2})
	_ = f.RefreshAudioDevices()
	c, p, _ := f.SelectedAudioDevices()
	if !c.IsSystemDefault() || p != domain.DeviceSelection(0) {
		t.Errorf("remap: gone falls back to default, moved keeps pointing: %v %v", c, p)
	}
	if !reflect.DeepEqual(f.DBCalls()[len(f.DBCalls())-2:], []string{"setAudioDevices:0:1", "refreshAudioDevices"}) {
		t.Errorf("db calls: %v", f.DBCalls())
	}
	f.Shutdown()
	if f.ShutdownCount() != 1 {
		t.Error("shutdown count")
	}
}

// new (no Rust test): route passwords never print.
func TestGatewayRouteRedaction(t *testing.T) {
	r := GatewayRoute{Username: "u", Domain: "d", Password: domain.NewSecret("hunter2")}
	opt := domain.Some(r)
	for _, got := range []string{fmt.Sprintf("%v", r), fmt.Sprintf("%+v", r), fmt.Sprintf("%#v", r), fmt.Sprintf("%v", opt), fmt.Sprintf("%+v", []domain.Option[GatewayRoute]{opt}), fmt.Sprintf("%+v", NewGatewayEngine(NewFakeEngine(), map[domain.UUID]domain.Option[GatewayRoute]{u(1): opt}))} {
		if strings.Contains(got, "hunter2") {
			t.Errorf("leaked: %s", got)
		}
	}
}
