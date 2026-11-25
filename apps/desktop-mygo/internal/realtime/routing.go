package realtime

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// This file is routing.rs: the hosted-route response, its validation, the plan handed to the application and the
// reconciliation of the gateway routes of the native engine.

// HostedProfileIDsPref is the preference name of the route reservations (JSON array of account uuids); the key is
// identity.PrefKey(HostedProfileIDsPref), i.e. "<app_id>.pref.hostedProfileIDs".
const HostedProfileIDsPref = "hostedProfileIDs"

// Gateway constants of the hosted service: the route response must carry exactly these, and the native domain of a
// hosted account is gatewayDomain.
const (
	gatewayHost   = "phone.dringg.com"
	gatewayPort   = 5061
	gatewayDomain = "phone.dringg.com:5061"
)

// Claim is routing::Claim: a local account and the proof of its credentials as the realtime client computed it.
type Claim struct {
	LocalID string
	Proof   domain.Secret
}

// Format redacts (the proof is derived from the password).
func (Claim) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "Claim{<redacted>}") }

// MarshalJSON redacts.
func (Claim) MarshalJSON() ([]byte, error) { return []byte(`"` + domain.RedactedText + `"`), nil }

// MarshalText redacts.
func (Claim) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// Plan is what the realtime worker asks the application to apply: the routes to install and the claims they were
// computed for.
type Plan struct {
	Routes []Route
	Claims []Claim
}

// Apply is routing::Apply: the application's closure that runs ApplyPlan on its account serial queue and waits for
// the result (the Rust app waits up to 28 s). It is called from the realtime worker goroutine.
type Apply func(Plan) error

// Route is a hosted SIP route of one local account: the credentials of the gateway account, bound to the proof of the
// provider credentials. Password is a domain.Secret; formatting, JSON and slog never show any field. Compare with
// Equal: == compares the Secret by identity.
type Route struct {
	LocalID  string
	RemoteID string
	Proof    domain.Secret
	Username string
	Password domain.Secret
}

// Equal compares every field, the password by content.
func (r Route) Equal(o Route) bool {
	return r.LocalID == o.LocalID && r.RemoteID == o.RemoteID && r.Proof.Equal(o.Proof) && r.Username == o.Username && r.Password.Equal(o.Password)
}

// Format redacts the whole route.
func (Route) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "Route{<redacted>}") }

// MarshalJSON redacts the whole route (the stored document is written by encodeSessionDocument only).
func (Route) MarshalJSON() ([]byte, error) { return []byte(`"` + domain.RedactedText + `"`), nil }

// MarshalText redacts.
func (Route) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// providerAccount is routing::Account: the /v1/presence/route response (unknown fields tolerated, typed mode).
type providerAccount struct {
	ID      string
	Gateway gatewayAccount
}

type gatewayAccount struct {
	Host      string
	Port      uint64 // u16 in Rust: a value above 65535 is a parse failure
	Transport string
	Srtp      string
	Username  string
	Password  domain.Secret
}

func decodeProviderAccount(body []byte) (providerAccount, error) {
	o, err := parseObject(body, false)
	if err != nil {
		return providerAccount{}, err
	}
	a := providerAccount{ID: o.str("id")}
	if g, ok := o.optObject("gateway", false); ok {
		a.Gateway = gatewayAccount{Host: g.str("host"), Port: g.u64("port"), Transport: g.str("transport"), Srtp: g.str("srtp"),
			Username: g.str("username"), Password: domain.NewSecret(g.str("password"))}
		if g.err() != nil || a.Gateway.Port > 65535 {
			o.fail()
		}
	} else {
		o.fail()
	}
	return a, o.err()
}

// route is Account::route (RT-012): the response must be for the requested account and describe exactly the hosted
// gateway (host, port 5061, TLS, mandatory SRTP), with a "dgp_" username and a 43-character base64url password.
func (a providerAccount) route(id, localID string, proof domain.Secret) (Route, error) {
	pw := a.Gateway.Password.Reveal()
	if a.ID != id || !opaque(a.ID, "acc_") || a.Gateway.Host != gatewayHost || a.Gateway.Port != gatewayPort ||
		a.Gateway.Transport != "tls" || a.Gateway.Srtp != "mandatory" || !opaque(a.Gateway.Username, "dgp_") ||
		len(pw) != 43 || !allBase64URL(pw) {
		return Route{}, Error(MsgInvalidRoute)
	}
	return Route{LocalID: localID, RemoteID: a.ID, Proof: proof, Username: a.Gateway.Username, Password: a.Gateway.Password}, nil
}

func allBase64URL(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// resolveRoute is resolve_route (RT-011): an available route is validated; a paused provider keeps the stored route
// only when its local id, remote id and proof all still match; a missing one drops the route.
func resolveRoute(remote remoteRoute, link Link, proof domain.Secret, previous []Route) (domain.Option[Route], error) {
	switch remote.kind {
	case routeAvailable:
		r, err := remote.account.route(link.ID, link.ClientAccountID, proof)
		if err != nil {
			return domain.None[Route](), err
		}
		return domain.Some(r), nil
	case routePaused:
		for _, r := range previous {
			if r.LocalID == link.ClientAccountID && r.RemoteID == link.ID && r.Proof.Equal(proof) {
				return domain.Some(r), nil
			}
		}
		return domain.None[Route](), nil
	}
	return domain.None[Route](), nil
}

// InstallValidator is install_validator (RT-068): the engine registers an account directly, not through its hosted
// route, unless the route's proof still matches the account's current configuration and password.
func InstallValidator(g *engine.GatewayEngine) {
	g.SetRouteValidator(func(config domain.AccountConfiguration, password domain.Option[domain.Secret], proof string) bool {
		settings := domain.NewStoredAccount(config.UUID.UnwrapOr(domain.UUID{}), config.Username, config.Domain)
		settings.AuthUsername = config.AuthUsername
		p, ok := password.Get()
		if !ok {
			return false
		}
		actual, err := AccountProof(settings, p)
		return err == nil && actual == proof
	})
}

// Reservations is reservations (RT-067): the stored text is a JSON array of strings; each string that parses as a uuid
// becomes a reserved account (a route with no readable secret). Anything that is not such an array gives none.
func Reservations(raw domain.Option[string]) map[domain.UUID]domain.Option[engine.GatewayRoute] {
	out := map[domain.UUID]domain.Option[engine.GatewayRoute]{}
	s, ok := raw.Get()
	if !ok {
		return out
	}
	var items []json.RawMessage
	if json.Unmarshal([]byte(s), &items) != nil || !validJSON([]byte(s)) {
		return out
	}
	strs := make([]string, 0, len(items))
	for _, it := range items {
		str, ok := decodeString(it)
		if !ok { // Vec<String>: one non-string element fails the whole list
			return out
		}
		strs = append(strs, str)
	}
	for _, str := range strs {
		if id, ok := domain.ParseUUID(str).Get(); ok {
			out[id] = domain.None[engine.GatewayRoute]()
		}
	}
	return out
}

// EncodeReservations is serde_json::to_string(&Vec<String>) as the application's reserve closure writes it.
func EncodeReservations(ids []string) string { return string(stringList(ids)) }

// ReserveInPreferences is the reserve closure of the Rust application: it stores the ids as JSON under
// identity.PrefKey(HostedProfileIDsPref) with the durable TrySetString (a failure is the returned error text of
// preferences, "Durable preferences unavailable" for a store without durability).
func ReserveInPreferences(prefs platform.Preferences, identity platform.AppIdentity) func([]string) error {
	return func(ids []string) error {
		return prefs.TrySetString(identity.PrefKey(HostedProfileIDsPref), EncodeReservations(ids))
	}
}

// RouteStore is the part of *intents.Store that ApplyPlan uses.
type RouteStore interface {
	State() *state.AppState
	Meta() intents.Meta
	RefreshAccountRouteIfIdle(id domain.UUID) error
}

func gatewayRouteEqual(a, b domain.Option[engine.GatewayRoute]) bool {
	x, aok := a.Get()
	y, bok := b.Get()
	if aok != bok {
		return false
	}
	return !aok || (x.Username == y.Username && x.Domain == y.Domain && x.Password.Equal(y.Password) && x.Proof == y.Proof)
}

func routeMapEqual(a, b map[domain.UUID]domain.Option[engine.GatewayRoute]) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok || !gatewayRouteEqual(v, w) {
			return false
		}
	}
	return true
}

func savedPassword(secrets platform.SecretStore, id domain.UUID) (domain.Secret, error) {
	pw, err := secrets.Password(id)
	p, ok := pw.Get()
	if err != nil || !ok {
		return domain.Secret{}, Error("Saved SIP password unavailable")
	}
	return p, nil
}

// ApplyPlan is routing::apply (RT-061 to RT-066). It must run on the same serial queue that handles account edits and
// call intents. Order: verify every claim against the saved accounts; require verified TLS when there are routes;
// build the desired route map (reservations of unclaimed accounts are kept); do nothing when nothing changes; refuse
// while calls are live; persist the reservations with reserve; install the map; re-add every changed account through
// the store, restoring the previous map when one fails.
//
// The reserved ids are passed to reserve sorted (Rust passes HashMap order, which is arbitrary).
func ApplyPlan(store RouteStore, secrets platform.SecretStore, gateway *engine.GatewayEngine, reserve func([]string) error, plan Plan) error {
	routes := plan.Routes
	st := store.State()
	for _, claim := range plan.Claims {
		id, ok := domain.ParseUUID(claim.LocalID).Get()
		if !ok {
			return Error("Invalid account claim")
		}
		i := slices.IndexFunc(st.Profiles, func(p state.AccountProfile) bool { return p.ID() == id })
		if i < 0 {
			return Error("SIP account changed during connection")
		}
		password, err := savedPassword(secrets, id)
		if err != nil {
			return err
		}
		proof, perr := AccountProof(st.Profiles[i].Settings, password)
		if perr != nil {
			return perr
		}
		if proof != claim.Proof.Reveal() {
			return Error("SIP account changed during connection")
		}
	}
	if len(routes) > 0 && !store.Meta().TLS.IsAvailable() {
		return Error("Verified SIP TLS is required for hosted calling")
	}
	gateway.RoutesMu.Lock()
	previous := make(map[domain.UUID]domain.Option[engine.GatewayRoute], len(gateway.Routes))
	for k, v := range gateway.Routes {
		previous[k] = v
	}
	gateway.RoutesMu.Unlock()
	desired := map[domain.UUID]domain.Option[engine.GatewayRoute]{}
	for id, v := range previous {
		if v.IsNone() && !slices.ContainsFunc(plan.Claims, func(c Claim) bool { return c.LocalID == id.String() }) {
			desired[id] = domain.None[engine.GatewayRoute]()
		}
	}
	for _, route := range routes {
		id, ok := domain.ParseUUID(route.LocalID).Get()
		if !ok {
			return Error("Invalid hosted profile")
		}
		i := slices.IndexFunc(st.Profiles, func(p state.AccountProfile) bool { return p.ID() == id })
		if i < 0 {
			return Error("SIP account changed during hosted connection")
		}
		password, err := savedPassword(secrets, id)
		if err != nil {
			return err
		}
		proof, perr := AccountProof(st.Profiles[i].Settings, password)
		if perr != nil {
			return perr
		}
		if proof != route.Proof.Reveal() {
			return Error("SIP account changed during hosted connection")
		}
		desired[id] = domain.Some(engine.GatewayRoute{Username: route.Username, Domain: gatewayDomain, Password: route.Password, Proof: domain.Some(route.Proof.Reveal())})
	}
	var changed []domain.UUID
	for _, p := range st.Profiles {
		prev, hadPrev := previous[p.ID()]
		want, hasWant := desired[p.ID()]
		differs := hadPrev != hasWant || (hadPrev && !gatewayRouteEqual(prev, want))
		if differs || (p.EngineID.IsNone() && hasWant && want.IsSome()) {
			changed = append(changed, p.ID())
		}
	}
	if len(changed) == 0 && routeMapEqual(previous, desired) {
		return nil
	}
	if len(st.LiveCalls()) > 0 {
		return Error("Waiting for current calls before updating hosted routing")
	}
	ids := make([]string, 0, len(desired))
	for id := range desired {
		ids = append(ids, id.String())
	}
	sort.Strings(ids)
	if err := reserve(ids); err != nil {
		return err
	}
	install := make(map[domain.UUID]domain.Option[engine.GatewayRoute], len(desired))
	for k, v := range desired {
		install[k] = v
	}
	gateway.RoutesMu.Lock()
	gateway.Routes = install
	gateway.RoutesMu.Unlock()
	for _, id := range changed {
		if err := store.RefreshAccountRouteIfIdle(id); err != nil {
			gateway.RoutesMu.Lock()
			gateway.Routes = previous
			gateway.RoutesMu.Unlock()
			if p, ok := intents.Presentable(err); ok {
				return Error(p.Title)
			}
			return err
		}
	}
	return nil
}
