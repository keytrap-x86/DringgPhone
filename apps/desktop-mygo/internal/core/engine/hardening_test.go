package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

const routeSecret = "gw-Secr3t-pass"

type routeHolder struct {
	route    GatewayRoute
	Route    GatewayRoute
	ptr      *GatewayRoute
	opt      domain.Option[GatewayRoute]
	routes   map[domain.UUID]domain.Option[GatewayRoute]
	engine   *GatewayEngine
	Engine   *GatewayEngine
	engineIn GatewayEngine
}

func newRouteHolder() (*routeHolder, GatewayRoute) {
	r := GatewayRoute{Username: "dev", Domain: "gw:5061", Password: domain.NewSecret(routeSecret), Proof: domain.Some("proof")}
	routes := map[domain.UUID]domain.Option[GatewayRoute]{u(1): domain.Some(r)}
	h := &routeHolder{route: r, Route: r, ptr: &r, opt: domain.Some(r), routes: routes,
		engine: NewGatewayEngine(NewFakeEngine(), routes), Engine: NewGatewayEngine(NewFakeEngine(), routes)}
	h.engineIn.Routes = routes
	return h, r
}

func TestGatewayRedactionAcrossFmtJSONAndSlog(t *testing.T) {
	h, r := newRouteHolder()
	check := func(what, out string) {
		t.Helper()
		if strings.Contains(out, routeSecret) || strings.Contains(out, "Secr3t") {
			t.Errorf("%s leaks the password: %s", what, out)
		}
	}
	values := map[string]any{"route": r, "route ptr": &r, "holder": h, "holders": []*routeHolder{h}, "engine": h.engine, "routes": h.routes, "opt": h.opt}
	for name, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x"} {
			check(name+" "+verb, fmt.Sprintf(verb, v))
		}
	}
	for name, v := range map[string]any{"route": r, "route ptr": &r, "engine": h.engine, "engine in holder": h.Engine, "holder": h} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		check(name+" json", string(b))
	}
	// The exported map of routes (a field of a struct that is marshalled by value) is also safe.
	b, _ := json.Marshal(struct{ Routes map[string]GatewayRoute }{map[string]GatewayRoute{"a": r}})
	check("routes json", string(b))
	for _, mk := range []func(*bytes.Buffer) *slog.Logger{
		func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) },
		func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) },
	} {
		var buf bytes.Buffer
		mk(&buf).Info("m", "route", r, "ptr", &r, "engine", h.engine, "holder", h, "routes", h.routes)
		check("slog", buf.String())
	}
	if r.Password.Reveal() != routeSecret {
		t.Error("the password is still usable")
	}
}

func TestSetEventsBeforeSettersCloneTheirInput(t *testing.T) {
	f := NewFakeEngine()
	var got []domain.Event
	f.SetEventSink(func(e domain.Event) { got = append(got, e) })
	in := []domain.Event{domain.HistoryChangedEvent{}}
	f.SetEventsBeforeMakeCallReturns(in)
	in[0] = domain.UnknownEvent{TypeID: 9}
	acc, _ := f.AddAccount(domain.NewAccountConfiguration("u", "d"), domain.None[string]())
	if _, err := f.MakeCall(acc, "sip:x@y"); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0] != (domain.HistoryChangedEvent{}) {
		t.Errorf("the setter kept the caller's slice: %v", got)
	}
	got = nil
	pin := []domain.Event{domain.HistoryChangedEvent{}}
	f.SetEventsBeforePresenceReturns(pin)
	pin[0] = domain.UnknownEvent{TypeID: 9}
	if _, err := f.SubscribePresence(acc, "sip:x@y"); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0] != (domain.HistoryChangedEvent{}) {
		t.Errorf("the presence setter kept the caller's slice: %v", got)
	}
}

func TestLiveNoEngineFollowsLanguageChanges(t *testing.T) {
	en := i18n.NewLocalizer(i18n.English())
	var fl i18n.Localizer
	for _, l := range i18n.Languages() {
		if c := i18n.NewLocalizer(l); c.T(i18n.ErrEngineNotRunning) != en.T(i18n.ErrEngineNotRunning) {
			fl = c
			break
		}
	}
	if fl.T(i18n.ErrEngineNotRunning) == en.T(i18n.ErrEngineNotRunning) {
		t.Fatal("no language translates the not-running message differently from English")
	}
	l := NewLiveNoEngine(en)
	msg := func() string {
		e, ok := domain.AsEngineError(l.HangUp(1))
		if !ok || e.Kind != domain.ErrInvalidState {
			t.Fatalf("error %v", e)
		}
		return e.Message
	}
	if msg() != en.T(i18n.ErrEngineNotRunning) {
		t.Error("english")
	}
	l.SetLocalizer(fl)
	if msg() != fl.T(i18n.ErrEngineNotRunning) {
		t.Error("language change not followed")
	}
	if _, err := l.AddAccount(domain.AccountConfiguration{}, domain.None[string]()); err == nil {
		t.Error("add")
	}
	if (&LiveNoEngine{}).HangUp(1) == nil {
		t.Error("zero value works")
	}
	// Concurrent switching and use (run with -race).
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); l.SetLocalizer(en); l.SetLocalizer(fl) }()
		go func() { defer wg.Done(); _ = l.Answer(1); _, _ = l.MakeCall(1, "x") }()
	}
	wg.Wait()
	var _ EngineClient = l
}
