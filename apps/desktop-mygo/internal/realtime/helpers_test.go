package realtime

// Test doubles of the package: a loopback-only HTTPS service double (net/http/httptest), a transport guard that
// proves nothing leaves the loopback interface, a fake clock driver and a store rig. NOTHING here (or anywhere in the
// tests) contacts the real service: the only host the code under test can reach is a 127.0.0.1 httptest server.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/wiring"
)

func uid(n uint64) domain.UUID { return domain.UUIDFromUint64(n) }

func hex32(c byte) string { return strings.Repeat(string(c), 32) }

func accID(c byte) string { return "acc_" + hex32(c) }
func insID(c byte) string { return "ins_" + hex32(c) }
func tenID(c byte) string { return "ten_" + hex32(c) }
func dgeID(c byte) string { return "dge_" + hex32(c) }
func dgpID(c byte) string { return "dgp_" + hex32(c) }

// waitFor polls cond with tiny real sleeps (tens of microseconds) until it holds; the 5 s bound is only a hang guard.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Microsecond)
	}
}

// ---- loopback guard ----

// guardTransport refuses every request whose host is not a loopback IP literal, BEFORE any resolver or dialer runs,
// and wraps the inner transport's dialer with the same rule. A refusal fails the test unless allowRefusal is set.
type guardTransport struct {
	t            testing.TB
	inner        http.RoundTripper
	allowRefusal bool
	mu           sync.Mutex
	refused      []string
	passed       int
}

func newGuard(t testing.TB, base *http.Transport) *guardTransport {
	inner := base.Clone()
	inner.DisableCompression = true // as the production transport: no Accept-Encoding
	inner.ForceAttemptHTTP2 = false
	inner.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	dialer := &net.Dialer{}
	inner.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if a, perr := netip.ParseAddr(host); err != nil || perr != nil || !a.IsLoopback() {
			t.Errorf("dial to non-loopback address %q", addr)
			return nil, errors.New("guard: non-loopback dial")
		}
		return dialer.DialContext(ctx, network, addr)
	}
	return &guardTransport{t: t, inner: inner}
}

func (g *guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Hostname()
	if a, err := netip.ParseAddr(host); err != nil || !a.IsLoopback() {
		g.mu.Lock()
		g.refused = append(g.refused, req.URL.String())
		g.mu.Unlock()
		if !g.allowRefusal {
			g.t.Errorf("request to non-loopback host %q refused", host)
		}
		return nil, errors.New("guard: non-loopback host refused")
	}
	g.mu.Lock()
	g.passed++
	g.mu.Unlock()
	return g.inner.RoundTrip(req)
}

// ---- service double ----

type recorded struct {
	method string
	path   string
	header http.Header
	body   string
}

type handlerFunc func(w http.ResponseWriter, r recorded)

// service is an https server on 127.0.0.1 standing in for the hosted service.
type service struct {
	t        testing.TB
	srv      *httptest.Server
	mu       sync.Mutex
	reqs     []recorded
	handlers map[string]handlerFunc
}

func newService(t testing.TB) *service {
	s := &service{t: t, handlers: map[string]handlerFunc{}}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec := recorded{method: r.Method, path: r.URL.Path, header: r.Header.Clone(), body: string(body)}
		s.mu.Lock()
		s.reqs = append(s.reqs, rec)
		h := s.handlers[r.URL.Path]
		s.mu.Unlock()
		if h == nil {
			http.Error(w, "no handler", http.StatusNotFound)
			return
		}
		h(w, rec)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *service) on(path string, h handlerFunc) {
	s.mu.Lock()
	s.handlers[path] = h
	s.mu.Unlock()
}

// reply registers a fixed status and body.
func (s *service) reply(path string, status int, body string) {
	s.on(path, func(w http.ResponseWriter, _ recorded) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

func (s *service) all() []recorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recorded(nil), s.reqs...)
}

func (s *service) to(path string) []recorded {
	var out []recorded
	for _, r := range s.all() {
		if r.path == path {
			out = append(out, r)
		}
	}
	return out
}

// mainSyncs are the syncs of the worker (they carry after_revision), not the renewal ones.
func (s *service) mainSyncs() []recorded {
	var out []recorded
	for _, r := range s.to(pathSync) {
		if strings.Contains(r.body, `"after_revision"`) {
			out = append(out, r)
		}
	}
	return out
}

func jsonMap(t testing.TB, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("not json: %v: %s", err, s)
	}
	return m
}

// ---- environment ----

// env is a complete rig: a started store over fakes, the service double, a fake clock and a Config.
type env struct {
	t      *testing.T
	clock  *FakeClock
	svc    *service
	rig    *intents.Rig
	guard  *guardTransport
	d      *deps
	mu     sync.Mutex
	plans  []Plan
	routeE error
	views  []View
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, clock: NewFakeClock(time.Time{}), svc: newService(t), rig: wiring.NewRig()}
	e.guard = newGuard(t, e.svc.srv.Client().Transport.(*http.Transport))
	pattern := make([]byte, 64)
	for i := range pattern {
		pattern[i] = byte(i + 1)
	}
	e.d = &deps{
		clock: e.clock, rt: e.guard, base: e.svc.srv.URL, random: bytes.NewReader(append(pattern, pattern...)),
		lookupEnv: func(k string) (string, bool) {
			if k == "COMPUTERNAME" {
				return "Test Mac", true
			}
			return "", false
		},
		hostname: func() (string, error) { return "host.example", nil },
		total:    totalTimeout, realtime: realtimeTimeout,
	}
	return e
}

func (e *env) config() Config {
	return Config{
		Store: e.rig.Store, Secrets: e.rig.Secrets,
		Routing: func(p Plan) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.plans = append(e.plans, p)
			return e.routeE
		},
		Publish: func(v View) {
			e.mu.Lock()
			e.views = append(e.views, v)
			e.mu.Unlock()
		},
	}
}

func (e *env) start() *Client { return start(e.config(), e.d) }

// addAccount saves account n with a password and marks it registered; it returns its uuid.
func (e *env) addAccount(n uint64, user, password string) domain.UUID {
	e.t.Helper()
	acc := domain.NewStoredAccount(uid(n), user, "pbx.example.com")
	if err := e.rig.Store.SaveAccount(acc, domain.SomeSecret(password)); err != nil {
		e.t.Fatalf("save account: %v", err)
	}
	for _, p := range e.rig.Store.State().Profiles {
		if p.ID() == uid(n) {
			id, _ := p.EngineID.Get()
			e.rig.Send(domain.RegistrationEvent{Account: id, State: domain.RegistrationRegistered, SipStatus: 200, Reason: "OK"})
		}
	}
	return uid(n)
}

func (e *env) planCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.plans)
}

// storedSession reads the session document back from the secret store.
func (e *env) storedSession() *session {
	e.t.Helper()
	raw, err := e.rig.Secrets.Password(SessionKey())
	if err != nil {
		e.t.Fatal(err)
	}
	s, ok := raw.Get()
	if !ok {
		return nil
	}
	sess, err := decodeSessionDocument(s.Reveal())
	if err != nil {
		e.t.Fatalf("stored session: %v", err)
	}
	return sess
}

// serve installs a service that behaves like the real one for a device with the given accounts: enrolment succeeds,
// the account list echoes the claims as "direct" links with ids derived from the claim order, routes are missing and
// sync returns an observation with the given masters. Returns the link ids by local id.
type happy struct {
	e       *env
	mu      sync.Mutex
	revNo   uint64
	masters map[string]domain.Option[Master] // by remote account id
	lease   uint64
	mode    string
}

func (e *env) serveHappy() *happy {
	h := &happy{e: e, masters: map[string]domain.Option[Master]{}, lease: 3, mode: "direct"}
	nonce := b64.EncodeToString(bytes.Repeat([]byte{'n'}, 32))
	e.svc.on(pathEnrollBegin, func(w http.ResponseWriter, r recorded) {
		writeJSON(w, `{"challenge_id":"`+dgeID('a')+`","nonce":"`+nonce+`","expires_at":`+itoa(unixNow(e.clock)+60)+`}`)
	})
	e.svc.on(pathEnrollComplete, func(w http.ResponseWriter, r recorded) {
		writeJSON(w, `{"installation_id":"`+insID('1')+`","tenant_id":"`+tenID('2')+`"}`)
	})
	e.svc.on(pathAccounts, func(w http.ResponseWriter, r recorded) {
		var req struct {
			Accounts []struct {
				ClientAccountID string `json:"client_account_id"`
				Label           string `json:"label"`
			} `json:"accounts"`
		}
		_ = json.Unmarshal([]byte(r.body), &req)
		out := []byte(`{"accounts":[`)
		for i, a := range req.Accounts {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(out, newWriter().str("id", accID(byte('3'+i))).str("client_account_id", a.ClientAccountID).str("label", a.Label).str("mode", h.mode).bytes()...)
		}
		writeJSON(w, string(append(out, ']', '}')))
	})
	e.svc.reply(pathRoute, 404, `{}`)
	e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) { writeJSON(w, h.observation()) })
	e.svc.on(pathMaster, func(w http.ResponseWriter, r recorded) {
		m := jsonMap(e.t, r.body)
		id, _ := m["account_id"].(string)
		h.mu.Lock()
		if m["mode"] == "this_device" {
			h.masters[id] = domain.Some(Master{InstallationID: insID('1'), Name: "Test Mac", Kind: "desktop"})
		} else {
			h.masters[id] = domain.None[Master]()
		}
		h.mu.Unlock()
		writeJSON(w, h.observation())
	})
	return h
}

func itoa(n uint64) string { return strconv.FormatUint(n, 10) }

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

// observation renders the current observation: every account the local accounts are linked to, with its master.
func (h *happy) observation() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.revNo++
	o := Observation{Revision: h.revNo, LeaseSeconds: h.lease}
	var devices []Device
	own := false
	for i := 0; i < 3; i++ {
		id := accID(byte('3' + i))
		m, ok := h.masters[id]
		if !ok {
			continue
		}
		o.Accounts = append(o.Accounts, Account{AccountID: id, Label: "x", Master: m})
		if mm, ok := m.Get(); ok && mm.InstallationID == insID('1') {
			own = true
		}
	}
	_ = own
	devices = append(devices, Device{InstallationID: insID('1'), Name: "Test Mac", Kind: "desktop", Online: true})
	o.Devices = devices
	return string(observationJSON(o))
}

func (e *env) lastView() View {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.views) == 0 {
		return View{}
	}
	return e.views[len(e.views)-1]
}

// profileFixture builds a state with one registered profile for the unit tests of the cache.
func profileFixture() (*state.AppState, state.AccountProfile) {
	st := state.NewAppState()
	st.Engine = state.EngineRunningStatus()
	profile := state.AccountProfileWithEngine(domain.NewStoredAccount(uid(1), "a", "example.com"), 1)
	st.Profiles = append(st.Profiles, profile)
	acc := state.NewAccountState(1)
	acc.Registration = domain.RegistrationRegistered
	st.Accounts[1] = acc
	return st, profile
}

// isolatedClient builds a Client with no goroutines (Rust isolated_client): the request queue is never read.
func isolatedClient(v View, clock Clock) *Client {
	d := &deps{clock: clock}
	c := newClient(d, Config{})
	c.view, c.viewAt = v, clock.Now()
	c.lastSync = clock.Now().Add(-2 * time.Second)
	return c
}

var _ platform.SecretStore = (*platform.InMemorySecretStore)(nil)
var _ = engine.NewFakeEngine

// advanceUntil advances the clock by step while timers are pending until done is closed.
func advanceUntil(t testing.TB, clock *FakeClock, step time.Duration, done <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case <-done:
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("advanceUntil: timed out")
		}
		if clock.Pending() > 0 {
			clock.Advance(step)
		} else {
			time.Sleep(20 * time.Microsecond)
		}
	}
}

// halt stops the client and lets its goroutines end.
func (e *env) halt(c *Client) {
	e.t.Helper()
	c.Stop()
	advanceUntil(e.t, e.clock, 50*time.Millisecond, c.Done())
}
