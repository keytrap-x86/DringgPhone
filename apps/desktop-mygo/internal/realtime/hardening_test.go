package realtime

// Review-hardening tests (no Rust test): host canonicalisation fail-closed cases, deep redaction, constructor
// validation and the QuietAfterStop opt-in. Everything stays on loopback: nothing here dials a network.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// RT-015: hosts that the url crate rejects and that x/net/idna alone accepted.
func TestCanonicalHostFailClosedPunycodeAndBidi(t *testing.T) {
	for _, in := range []string{
		"xn--。", "。xn--", "x。xn--", "x.xn--。y", "xn--．", "xn--｡", "x｡xn--", // empty punycode label next to an ideographic dot
		".", "..", "。", // an empty host
		"aℵb.example", "aℶb.example", "aℷb.example", "aℸb.example", // map to Hebrew letters inside an LTR label
		"1ℵ.example", "שלום.123", // Bidi Rule on the mapped / every label of a bidi domain
	} {
		if got, err := canonicalHost(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
		if _, err := AccountProof(domain.NewStoredAccount(uid(1), "u", in), domain.NewSecret("p")); err == nil {
			t.Errorf("AccountProof accepted the domain %q", in)
		}
	}
}

// RT-015: realistic hosts are unchanged (expected values are the idna ToASCII results the package produced before the
// hardening; the golden proofs ported from Rust are asserted by TestProofCanonicalizesIpv6AndIdnaTransitionalNames).
func TestCanonicalHostRealisticHostsUnchanged(t *testing.T) {
	cases := map[string]string{
		"sip.example.com": "sip.example.com", "SIP.Example.COM": "sip.example.com", "EXAMPLE.COM.": "example.com",
		"example.com:5061": "example.com", "example.com.:5061": "example.com", "a..b": "a..b", "example.com..": "example.com",
		"192.168.1.1": "192.168.1.1", "0x7f.1": "127.0.0.1", "127.1": "127.0.0.1", "2130706433": "127.0.0.1",
		"0300.0250.1.1": "192.168.1.1", "1.2.3.4.": "1.2.3.4",
		"[::1]": "::1", "[2001:DB8::1]:5061": "2001:db8::1",
		"münchen.example": "xn--mnchen-3ya.example", "straße.example": "xn--strae-oqa.example",
		"σοφίας.example": "xn--kxae4bobt.example", "ΟΔΥΣΣΕΥΣ.example": "xn--pxac2arabkd.example",
		"пример.example": "xn--e1afmkfd.example", "例え.テスト": "xn--r8jz45g.xn--zckzah", "例え。テスト": "xn--r8jz45g.xn--zckzah",
		"שלום.example": "xn--9dbne9b.example", "שלום.שלום": "xn--9dbne9b.xn--9dbne9b",
		"مثال.example": "xn--mgbh0fb.example", "مثال.إختبار": "xn--mgbh0fb.xn--kgbechtv",
		"xn--mnchen-3ya.example": "xn--mnchen-3ya.example", "ℵ.example": "xn--4db.example", // maps to a valid Hebrew label
		"a。b": "a.b", "a．b": "a.b", "a｡b": "a.b",
	}
	for in, want := range cases {
		if got, err := canonicalHost(in); err != nil || got != want {
			t.Errorf("%q -> %q, %v; want %q", in, got, err, want)
		}
	}
}

// RT-022: a distinctive value of every kind of secret must not appear in any textual form of any type reachable from
// Client or worker, by value, by pointer, or nested in an unexported field (where fmt falls back to reflection).
type deepHolder struct {
	session   session
	sessionP  *session
	worker    worker
	workerP   *worker
	client    *Client
	claim     accountClaim
	claims    []accountClaim
	claimM    map[string]accountClaim
	pubClaim  Claim
	route     Route
	routes    []Route
	plan      Plan
	challenge proofChallenge
	identity  identity
	withdraw  domain.Option[withdrawalIdentity]
	wid       withdrawalIdentity
	cache     cache
	hb        *heartbeat
	entry     cacheEntry
	view      View
	req       request
	http      *httpClient
	deps      *deps
}

const (
	secBearer = "dpi_DISTINCTIVEBEARER0001"
	secKey    = "DISTINCTIVEPRIVATEKEY0002"
	secGWPw   = "DISTINCTIVEGATEWAYPASSWORD0003"
	secProof  = "distinctiveproof0004"
	secSig    = "DISTINCTIVESIGNATURE0005"
)

func deepSecrets() []string { return []string{secBearer, secKey, secGWPw, secProof, secSig} }

func newDeepHolder() (deepHolder, *worker) {
	route := Route{LocalID: "l", RemoteID: "r", Proof: domain.NewSecret(secProof), Username: "dgp_u", Password: domain.NewSecret(secGWPw)}
	s := &session{key: domain.NewSecret(secKey), bearer: domain.NewSecret(secBearer), clientNonce: "n", name: "x",
		challenge: domain.Some(proofChallenge{ID: "dge_x", Signature: domain.NewSecret(secSig), Expires: 1}), routes: []Route{route}}
	claim := accountClaim{ClientAccountID: "l", Label: "x", Proof: domain.NewSecret(secProof)}
	id := identity{bearer: domain.NewSecret(secBearer), name: "n", installationID: "i"}
	wid := withdrawalIdentity{bearer: domain.NewSecret(secBearer), name: "n"}
	c := isolatedClient(View{}, NewFakeClock(time.Time{}))
	c.withdrawal = domain.Some(wid)
	c.heartbeat.c.identity = domain.Some(id)
	w := &worker{c: c, session: s, lastClaims: []accountClaim{claim}, haveClaims: true, h: newHTTPClient(&guardTransport{}, "https://127.0.0.1:1")}
	h := deepHolder{
		session: *s, sessionP: s, worker: *w, workerP: w, client: c, claim: claim, claims: []accountClaim{claim},
		claimM: map[string]accountClaim{"k": claim}, pubClaim: Claim{LocalID: "l", Proof: domain.NewSecret(secProof)}, route: route,
		routes: []Route{route}, plan: Plan{Routes: []Route{route}, Claims: []Claim{{LocalID: "l", Proof: domain.NewSecret(secProof)}}},
		challenge: proofChallenge{ID: "x", Signature: domain.NewSecret(secSig)}, identity: id, withdraw: domain.Some(wid), wid: wid,
		cache: cache{identity: domain.Some(id)}, hb: &c.heartbeat, entry: cacheEntry{}, http: w.h, deps: c.d,
	}
	return h, w
}

// RT-022: no secret appears in any textual form of anything reachable from the client or the worker (see deepHolder).
func TestSecretsAbsentFromEveryReachableTypeDeeply(t *testing.T) {
	h, w := newDeepHolder()
	check := func(what, text string) {
		t.Helper()
		for _, sec := range deepSecrets() {
			if strings.Contains(text, sec) {
				t.Errorf("%s shows %q: %s", what, sec, text)
			}
		}
	}
	// every value is also nested in an outer struct's unexported field, by value and by pointer
	type outer struct{ inner any }
	values := []any{
		h, &h, outer{h}, &outer{h}, outer{w}, outer{*w}, outer{&h.session}, outer{h.session}, outer{h.claims}, outer{h.claimM},
		w, *w, h.client, outer{h.client}, h.session, h.sessionP, h.claim, h.pubClaim, h.route, &h.route, h.plan, h.challenge,
		h.identity, h.withdraw, h.cache, h.entry, h.view, h.req, h.http, h.deps, h.hb, []any{w, h.client, h.session, h.claims},
		outer{[]any{w, h.client}}, struct{ worker worker }{*w}, struct{ claims []accountClaim }{h.claims},
		struct{ route Route }{h.route}, struct{ challenge proofChallenge }{h.challenge}, struct{ p []Claim }{h.plan.Claims},
	}
	for _, v := range values {
		name := fmt.Sprintf("%T", v)
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x", "%X", "%T"} {
			check(verb+" of "+name, fmt.Sprintf(verb, v))
		}
		// json.Marshal of everything: only the storage serialiser (encodeSessionDocument) may write the secrets
		if b, err := json.Marshal(v); err == nil {
			check("json of "+name, string(b))
		}
		var buf bytes.Buffer
		slog.New(slog.NewJSONHandler(&buf, nil)).Info("m", "v", v)
		slog.New(slog.NewTextHandler(&buf, nil)).Info("m", "v", v)
		slog.New(slog.NewTextHandler(&buf, nil)).Info("m", slog.Any("v", v), slog.Group("g", slog.Any("w", v)))
		check("slog of "+name, buf.String())
	}
	// the single storage serialiser does hold them (that is its job)
	doc := string(encodeSessionDocument(&h.session))
	for _, sec := range []string{secBearer, secKey, secGWPw, secProof, secSig} {
		if !strings.Contains(doc, sec) {
			t.Errorf("the stored document must hold %q", sec)
		}
	}
	// the redacting Format of the worker and the client
	if got := fmt.Sprintf("%v %+v %#v %s %q", w, *w, w, w, w); strings.Contains(got, "claim") || !strings.Contains(got, "redacted") {
		t.Errorf("worker format: %s", got)
	}
	if got := fmt.Sprintf("%v %s", h.client, h.client); !strings.Contains(got, "redacted") {
		t.Errorf("client format: %s", got)
	}
}

// Claims compare by content: the same claims are equal even though each Secret holds its own pointer, so the worker
// does not re-post the accounts on every pass.
func TestClaimsEqualComparesProofByContent(t *testing.T) {
	a := []accountClaim{{ClientAccountID: "l", Label: "x", Proof: domain.NewSecret("p")}}
	b := []accountClaim{{ClientAccountID: "l", Label: "x", Proof: domain.NewSecret("p")}}
	c := []accountClaim{{ClientAccountID: "l", Label: "x", Proof: domain.NewSecret("q")}}
	if !claimsEqual(a, b) || claimsEqual(a, c) || claimsEqual(a, nil) {
		t.Fatal("claimsEqual must compare the proof text")
	}
}

// Hardening (no Rust row): a nil round tripper must never fall back to http.DefaultTransport (proxy from the environment).
func TestNilRoundTripperIsRefused(t *testing.T) {
	func() {
		defer func() {
			r := recover()
			if s, _ := r.(string); !strings.Contains(s, "nil http.RoundTripper") {
				t.Fatalf("newHTTPClient(nil) must panic with a clear message, got %v", r)
			}
		}()
		newHTTPClient(nil, "https://127.0.0.1:1")
	}()
	e := newEnv(t)
	e.d.rt = nil
	if c, err := startChecked(e.config(), e.d); err == nil || c != nil || !strings.Contains(err.Error(), "nil http.RoundTripper") {
		t.Fatalf("startChecked with a nil transport: %v, %v", c, err)
	}
	if got := func() (msg any) { defer func() { msg = recover() }(); (&deps{}).newHTTP(); return nil }(); got == nil {
		t.Fatal("deps.newHTTP with a nil transport must panic")
	}
}

// Hardening (no Rust row): a Config without Routing (or Store or Secrets) is an error at construction, not a panic inside the worker.
func TestConfigWithoutRoutingIsRejected(t *testing.T) {
	e := newEnv(t)
	cfg := e.config()
	cfg.Routing = nil
	if c, err := startChecked(cfg, e.d); err == nil || c != nil || !strings.Contains(err.Error(), "Routing") {
		t.Fatalf("nil Routing: %v, %v", c, err)
	}
	for name, mutate := range map[string]func(*Config){"Store": func(c *Config) { c.Store = nil }, "Secrets": func(c *Config) { c.Secrets = nil }} {
		cfg := e.config()
		mutate(&cfg)
		if _, err := startChecked(cfg, e.d); err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("nil %s: %v", name, err)
		}
	}
	if _, err := StartChecked(Config{}); err == nil {
		t.Fatal("StartChecked of an empty Config must fail")
	}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("Start of an invalid Config must panic with the message at construction")
			}
		}()
		Start(Config{})
	}()
	// a valid configuration still starts (the transport guard of the test env keeps it on loopback)
	c, err := startChecked(e.config(), e.d)
	if err != nil {
		t.Fatal(err)
	}
	e.halt(c)
}

// Config.QuietAfterStop: after Stop a native change is still published to the subscriber (Rust behaviour) unless the
// opt-in is set; the stored view is updated either way.
// Parity: RT-042.
func TestQuietAfterStopSilencesLaterPublishes(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		clock := NewFakeClock(time.Time{})
		c := isolatedClient(View{Connected: true}, clock)
		c.quiet = quiet
		var n atomic.Int32
		c.publish = func(View) { n.Add(1) }
		c.publishUnconditional(View{})
		if n.Load() != 1 {
			t.Fatalf("quiet=%v: a publish before Stop must be delivered", quiet)
		}
		c.Stop()
		c.publishUnconditional(View{Connected: false, Error: domain.Some("after stop")})
		want := int32(2)
		if quiet {
			want = 1
		}
		if n.Load() != want {
			t.Fatalf("quiet=%v: %d deliveries after Stop, want %d", quiet, n.Load(), want)
		}
		if _, ok := c.view.Error.Get(); !ok {
			t.Fatalf("quiet=%v: the stored view must still be updated", quiet)
		}
	}
}
