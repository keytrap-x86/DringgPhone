package realtime

// new (no Rust test) — behaviour of the worker and the renewal over the loopback double, driven by the fake clock.

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

func (e *env) parked(t *testing.T) {
	t.Helper()
	if !e.clock.WaitTimers(2, 5*time.Second) {
		t.Fatal("worker and renewal are not both waiting")
	}
}

// gate makes the first sync request block until released.
type gate struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	hold    sync.Once
}

func newGate() *gate { return &gate{entered: make(chan struct{}), release: make(chan struct{})} }

func (g *gate) wait() {
	first := false
	g.once.Do(func() { first = true })
	if first {
		close(g.entered)
		<-g.release
	}
}

// new (no Rust test): RT-044, RT-045: failures back off 1, 2, 4, 8, 8, 8 s; the schedule is measured on the fake clock.
func TestBackoffSchedule(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.svc.reply(pathSync, 500, `{}`)
	e.addAccount(1, "alice", "pw1")
	c := e.start()
	delays := []time.Duration{1, 2, 4, 8, 8, 8}
	for i, d := range delays {
		d *= time.Second
		waitFor(t, "pass", func() bool { return len(e.svc.mainSyncs()) == i+1 })
		e.parked(t)
		e.clock.Advance(d - time.Millisecond)
		e.parked(t)
		if n := len(e.svc.mainSyncs()); n != i+1 {
			t.Fatalf("after %v-1ms there were %d passes, want %d", d, n, i+1)
		}
		e.clock.Advance(time.Millisecond)
	}
	waitFor(t, "last pass", func() bool { return len(e.svc.mainSyncs()) == len(delays)+1 })
	if v := e.lastView(); v.Connected || v.Error != domain.Some(MsgFailure) {
		t.Fatalf("view = %+v", v)
	}
	e.halt(c)
}

// new (no Rust test): RT-043: after a success the next pass runs 50 ms later, with the accepted revision; failures reset to success.
func TestSuccessCadenceAndBackoffReset(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	_ = h
	e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "first pass", func() bool { return len(e.svc.mainSyncs()) == 1 })
	e.parked(t)
	e.clock.Advance(49 * time.Millisecond)
	e.parked(t)
	if len(e.svc.mainSyncs()) != 1 {
		t.Fatal("the next pass must wait the full 50 ms")
	}
	e.clock.Advance(time.Millisecond)
	waitFor(t, "second pass", func() bool { return len(e.svc.mainSyncs()) == 2 })
	// a failure, then a success: the delay returns to 50 ms
	e.svc.reply(pathSync, 500, `{}`)
	e.parked(t)
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "failing pass", func() bool { return len(e.svc.mainSyncs()) == 3 })
	e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) { writeJSON(w, h.observation()) })
	e.parked(t)
	e.clock.Advance(time.Second)
	waitFor(t, "recovery", func() bool { return c.View().Connected })
	body := e.svc.mainSyncs()[3].body
	if !strings.Contains(body, `"after_revision":null`) {
		t.Fatalf("a failed pass forgets the revision: %s", body)
	}
	e.parked(t)
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "next pass after recovery", func() bool { return len(e.svc.mainSyncs()) == 5 })
	e.halt(c)
}

// new (no Rust test): RT-033, RT-034: Refresh re-posts the account list at once; so does the 10 s reconciliation.
func TestRefreshAndPeriodicReconciliation(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	if n := len(e.svc.to(pathAccounts)); n != 1 {
		t.Fatalf("accounts posted %d times", n)
	}
	e.parked(t)
	c.Refresh()
	waitFor(t, "refresh", func() bool { return len(e.svc.to(pathAccounts)) == 2 })
	e.parked(t)
	e.clock.Advance(9 * time.Second)
	for range 3 { // a few passes inside the 10 s window do not re-post
		e.parked(t)
		e.clock.Advance(50 * time.Millisecond)
	}
	if n := len(e.svc.to(pathAccounts)); n != 2 {
		t.Fatalf("accounts re-posted inside 10 s: %d", n)
	}
	e.parked(t)
	e.clock.Advance(2 * time.Second)
	waitFor(t, "periodic", func() bool {
		if len(e.svc.to(pathAccounts)) >= 3 {
			return true
		}
		e.clock.Advance(50 * time.Millisecond)
		return false
	})
	e.halt(c)
}

// new (no Rust test): RT-020: with no saved account nothing is sent and the view says why.
func TestNoAccountsNothingIsSent(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	c := e.start()
	waitFor(t, "error view", func() bool { return e.lastView().Error.IsSome() })
	if v := e.lastView(); v.Error != domain.Some(MsgAddAccount) || v.Connected || v.Enrolled {
		t.Fatalf("view = %+v", v)
	}
	if len(e.svc.all()) != 0 {
		t.Fatalf("requests: %+v", e.svc.all())
	}
	if raw, _ := e.rig.Secrets.Password(SessionKey()); raw.IsSome() {
		t.Fatal("no session may be created without an account")
	}
	e.halt(c)
	if len(e.svc.all()) != 0 {
		t.Fatal("stopping without a session sends nothing")
	}
}

// new (no Rust test): RT-016, RT-017, RT-018: the first run creates and stores a session; a restart reuses it without enrolling again.
func TestSessionCreationAndRestart(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.halt(c)
	s := e.storedSession()
	if s.bearer.Reveal() != seedBearer || s.clientNonce != seedNonce || s.name != "Test Mac" {
		t.Fatalf("created session: bearer %q nonce %q name %q", s.bearer.Reveal(), s.clientNonce, s.name)
	}
	der, err := b64Decode(s.key.Reveal())
	if err != nil || len(der) != 138 {
		t.Fatalf("key: %d bytes, %v", len(der), err)
	}
	if _, err := parsePKCS8(der); err != nil {
		t.Fatal(err)
	}
	if s.installationID != domain.Some(insID('1')) || s.tenantID != domain.Some(tenID('2')) || s.challenge.IsSome() || len(s.routes) != 0 {
		t.Fatalf("stored session: %+v", s)
	}
	begins, completes := len(e.svc.to(pathEnrollBegin)), len(e.svc.to(pathEnrollComplete))
	// restart: same secret store
	c2 := e.start()
	waitFor(t, "reconnected", func() bool { return len(e.svc.mainSyncs()) >= 2 && c2.View().Connected })
	if len(e.svc.to(pathEnrollBegin)) != begins || len(e.svc.to(pathEnrollComplete)) != completes {
		t.Fatal("an enrolled session must not enrol again after a restart")
	}
	for _, r := range e.svc.to(pathAccounts) {
		if r.header.Get("Authorization") != "Bearer "+seedBearer {
			t.Fatal("the restarted client must reuse the stored bearer")
		}
	}
	e.halt(c2)
}

// new (no Rust test): RT-016: a stored document that cannot be read is the storage failure, is never overwritten, and nothing is sent.
func TestCorruptedStoredSession(t *testing.T) {
	good := string(encodeSessionDocument(&session{key: domain.NewSecret("k"), bearer: domain.NewSecret("b"), clientNonce: "n", name: "x"}))
	for name, doc := range map[string]string{
		"not json":          `{broken`,
		"empty":             ``,
		"array":             `[]`,
		"missing bearer":    `{"key":"k","client_nonce":"n","name":"x"}`,
		"wrong type":        `{"key":1,"bearer":"b","client_nonce":"n","name":"x"}`,
		"null required":     `{"key":"k","bearer":null,"client_nonce":"n","name":"x"}`,
		"duplicate key":     strings.Replace(good, `"name":"x"`, `"name":"x","name":"y"`, 1),
		"routes null":       strings.Replace(good, `"routes":[]`, `"routes":null`, 1),
		"route incomplete":  strings.Replace(good, `"routes":[]`, `"routes":[{"local_id":"a"}]`, 1),
		"challenge partial": strings.Replace(good, `"challenge":null`, `"challenge":{"id":"x"}`, 1),
		"trailing":          good + ` x`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.serveHappy()
			e.addAccount(1, "alice", "pw1")
			if err := e.rig.Secrets.SetPassword(domain.NewSecret(doc), SessionKey()); err != nil {
				t.Fatal(err)
			}
			c := e.start()
			waitFor(t, "error view", func() bool { return e.lastView().Error.IsSome() })
			if v := e.lastView(); v.Error != domain.Some(MsgStorage) || v.Connected {
				t.Fatalf("view = %+v", v)
			}
			if len(e.svc.all()) != 0 {
				t.Fatal("nothing may be sent with an unreadable session")
			}
			if raw, _ := e.rig.Secrets.Password(SessionKey()); !domain.SecretOptionEqual(raw, domain.SomeSecret(doc)) {
				t.Fatal("an unreadable session must not be overwritten")
			}
			e.halt(c)
		})
	}
}

// new (no Rust test): RT-016: secret store failures are the storage message.
func TestSecretStoreFailures(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	e.rig.Secrets.SetFailingOp("read", "locked")
	if _, err := loadOrCreate(e.d, e.rig.Secrets); err != ErrStorage {
		t.Fatalf("read failure: %v", err)
	}
	e.rig.Secrets.ClearFailingOp()
	e.rig.Secrets.SetFailingOp("write", "full")
	if _, err := loadOrCreate(e.d, e.rig.Secrets); err != ErrStorage {
		t.Fatalf("write failure: %v", err)
	}
	if e.rig.Secrets.Contains(SessionKey()) {
		t.Fatal("nothing stored")
	}
	e.rig.Secrets.ClearFailingOp()
	// a failed save while enrolling
	s := seedSession(e, nil)
	e.rig.Secrets.SetFailingOp("write", "full")
	e.svc.on(pathEnrollBegin, func(w http.ResponseWriter, r recorded) {
		writeJSON(w, `{"challenge_id":"`+dgeID('a')+`","nonce":"`+serverNonce+`","expires_at":`+itoa(unixNow(e.clock)+60)+`}`)
	})
	if err := enroll(e.d, e.d.newHTTP(), e.rig.Secrets, s); err != ErrStorage {
		t.Fatalf("enrol save failure: %v", err)
	}
	// a secret store that fails to read the SIP password
	e.rig.Secrets.ClearFailingOp()
	e.rig.Secrets.SetFailingOp("read", "locked")
	if _, err := claims(e.rig.Store.State(), e.rig.Secrets); err != ErrStorage {
		t.Fatalf("claims: %v", err)
	}
}

// new (no Rust test): RT-014: claims.
func TestClaims(t *testing.T) {
	e := newEnv(t)
	e.addAccount(1, "alice", "pw1")
	e.addAccount(2, "bob", "")
	got, err := claims(e.rig.Store.State(), e.rig.Secrets)
	if err != nil || len(got) != 1 || got[0].ClientAccountID != uid(1).String() || got[0].Label != "alice@pbx.example.com" {
		t.Fatalf("an empty password is skipped: %v %v", got, err)
	}
	e.addAccount(3, "carol", "pw3")
	e.addAccount(4, "dave", "pw4")
	if _, err := claims(e.rig.Store.State(), e.rig.Secrets); err == nil || err.Error() != MsgThreeAccounts {
		t.Fatalf("four accounts: %v", err)
	}
	// a domain the proof refuses fails the claims
	bad := domain.NewStoredAccount(uid(9), "x", "host/with/path")
	e2 := newEnv(t)
	if err := e2.rig.Store.SaveAccount(bad, domain.SomeSecret("pw")); err != nil {
		t.Fatal(err)
	}
	if _, err := claims(e2.rig.Store.State(), e2.rig.Secrets); err == nil || err.Error() != MsgInvalidDomain {
		t.Fatalf("bad domain: %v", err)
	}
}

// new (no Rust test): RT-057: a refused selection keeps the original observation and shows the HTTP text.
// Parity: RT-003, RT-057.
func TestSelectionFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{{409, MsgMasterNotReady}, {500, MsgMasterFailed}, {401, MsgAuthorization}, {404, MsgMasterFailed}} {
		e := newEnv(t)
		e.serveHappy()
		id := e.addAccount(1, "alice", "pw1")
		c := e.start()
		waitFor(t, "connected", func() bool { return c.View().Connected })
		e.svc.reply(pathMaster, tc.status, `{}`)
		e.parked(t)
		if _, err := c.Select(id, ThisDevice); err != nil {
			t.Fatal(err)
		}
		e.clock.Advance(50 * time.Millisecond)
		waitFor(t, "selection settled", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
		s, _ := c.View().Selection.Get()
		if s.Error != domain.Some(tc.want) {
			t.Fatalf("status %d: selection error %v, want %q", tc.status, s.Error, tc.want)
		}
		if !c.View().Connected {
			t.Fatal("a failed selection keeps the connection")
		}
		e.halt(c)
	}
	// malformed master body
	e := newEnv(t)
	e.serveHappy()
	id := e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.svc.reply(pathMaster, 200, `{"nonsense":true}`)
	e.parked(t)
	_, _ = c.Select(id, Automatic)
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "settled", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
	if s, _ := c.View().Selection.Get(); s.Error != domain.Some(MsgFailure) {
		t.Fatalf("malformed master reply: %v", s.Error)
	}
	// a master reply naming an account that is not ours is refused
	e.svc.reply(pathMaster, 200, `{"revision":9,"lease_seconds":3,"accounts":[{"account_id":"`+accID('9')+`","label":"x","master":null}],"devices":[]}`)
	e.parked(t)
	_, _ = c.Select(id, Automatic)
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "settled again", func() bool {
		s, ok := c.View().Selection.Get()
		return ok && !s.Pending && len(e.svc.to(pathMaster)) >= 2
	})
	if s, _ := c.View().Selection.Get(); s.Error != domain.Some(MsgFailure) {
		t.Fatalf("foreign account in the master reply: %v", s.Error)
	}
	e.halt(c)
}

// new (no Rust test): RT-057: when the sync of the selection pass fails, the selection fails with its own text and no master is posted.
func TestSelectionWhenSyncFails(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	id := e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.svc.reply(pathSync, 500, `{}`)
	e.parked(t)
	if _, err := c.Select(id, ThisDevice); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "settled", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
	if s, _ := c.View().Selection.Get(); s.Error != domain.Some(MsgChooseFailed) {
		t.Fatalf("selection error: %v", s.Error)
	}
	if len(e.svc.to(pathMaster)) != 0 {
		t.Fatal("no master request when the sync failed")
	}
	e.halt(c)
}

// new (no Rust test): RT-056: Select is refused while not connected, for an unknown account, while pending, and when the queue is full.
func TestSelectRefusals(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	_ = h
	id := e.addAccount(1, "alice", "pw1")
	c := newClient(e.d, e.config())
	if _, err := c.Select(id, ThisDevice); err == nil || err.Error() != MsgReconnectFirst {
		t.Fatalf("not connected: %v", err)
	}
	c.view = View{Connected: true, Observation: domain.Some(emptyObservation()), Links: []Link{{ID: accID('3'), ClientAccountID: id.String(), Label: "l", Mode: "direct"}}}
	c.viewAt = e.clock.Now()
	if _, err := c.Select(uid(77), ThisDevice); err == nil || err.Error() != MsgReconnectFirst {
		t.Fatalf("unknown account: %v", err)
	}
	for range queueSize {
		c.requests <- request{kind: reqRefresh}
	}
	if _, err := c.Select(id, ThisDevice); err == nil || err.Error() != MsgBusy {
		t.Fatalf("full queue: %v", err)
	}
	if s, ok := c.view.Selection.Get(); ok && s.Pending {
		t.Fatal("a refused request must not leave a pending selection")
	}
	for range queueSize {
		<-c.requests
	}
	if _, err := c.Select(id, ThisDevice); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Select(id, ThisDevice); err == nil || err.Error() != MsgSelectionInProgress {
		t.Fatalf("pending: %v", err)
	}
	c.Stop()
	c.finishSelection(domain.None[string]())
	if _, err := c.Select(id, ThisDevice); err == nil || err.Error() != MsgReconnectFirst {
		t.Fatalf("stopping: %v", err)
	}
}

// new (no Rust test): RT-039, RT-040: a change of the account state while a sync is in flight discards its answer and re-runs at once.
func TestAccountChangeDuringHeldSync(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	g := newGate()
	e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
		if strings.Contains(r.body, "after_revision") {
			g.wait()
		}
		writeJSON(w, h.observation())
	})
	c := e.start()
	<-g.entered
	e.rig.Store.SetNetwork(platform.NetworkOffline)
	waitFor(t, "disconnect published", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.views) > 0
	})
	if v := e.lastView(); v.Connected || v.Observation.IsSome() {
		t.Fatalf("the change must publish a disconnected view: %+v", v)
	}
	close(g.release)
	waitFor(t, "second pass without advancing the clock", func() bool { return len(e.svc.mainSyncs()) >= 2 })
	second := e.svc.mainSyncs()[1].body
	if !strings.Contains(second, `"ready_accounts":[]`) || !strings.Contains(second, `"enabled_accounts":["`+accID('3')+`"]`) {
		t.Fatalf("offline account must be enabled but not ready: %s", second)
	}
	waitFor(t, "connected again", func() bool { return c.View().Connected })
	e.mu.Lock()
	for _, v := range e.views {
		if o, ok := v.Observation.Get(); ok && o.Revision == 1 {
			t.Error("the answer of the invalidated pass must not be published")
		}
	}
	e.mu.Unlock()
	e.halt(c)
}

// new (no Rust test): RT-043: another device taking a direct account's master forces the accounts to be re-posted on the next pass.
func TestMasterChangeForcesRouteDiscovery(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	link := accID('3')
	h.mu.Lock()
	h.masters[link] = domain.Some(Master{InstallationID: insID('4'), Name: "Peer A", Kind: "desktop"})
	h.mu.Unlock()
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	e.parked(t)
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "second pass", func() bool { return len(e.svc.mainSyncs()) >= 2 })
	if n := len(e.svc.to(pathAccounts)); n != 1 {
		t.Fatalf("no master change yet, accounts posted %d times", n)
	}
	h.mu.Lock()
	h.masters[link] = domain.Some(Master{InstallationID: insID('5'), Name: "Peer B", Kind: "desktop"})
	h.mu.Unlock()
	for i := 0; i < 5 && len(e.svc.to(pathAccounts)) < 2; i++ {
		e.parked(t)
		e.clock.Advance(50 * time.Millisecond)
		time.Sleep(time.Millisecond)
	}
	waitFor(t, "accounts re-posted", func() bool { return len(e.svc.to(pathAccounts)) >= 2 })
	e.halt(c)
}

// new (no Rust test): RT-010, RT-011, RT-012, RT-035, RT-036, RT-037: hosted route discovery, storage, the plan and the gateway header.
func TestHostedRouteFlow(t *testing.T) {
	good := `{"id":"` + accID('3') + `","gateway":{"host":"phone.dringg.com","port":5061,"transport":"tls","srtp":"mandatory","username":"` + dgpID('b') + `","password":"` + strings.Repeat("c", 43) + `"}}`
	e := newEnv(t)
	h := e.serveHappy()
	h.mode = "gateway"
	id := e.addAccount(1, "alice", "pw1")
	e.svc.reply(pathRoute, 200, good)
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	link := accID('3')
	if got := e.svc.mainSyncs()[0].header.Get("X-Dringg-Realtime-Gateway-Ready"); got != link {
		t.Fatalf("gateway header = %q, want the ready gateway account", got)
	}
	e.mu.Lock()
	plan := e.plans[0]
	e.mu.Unlock()
	if len(plan.Routes) != 1 || len(plan.Claims) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	r := plan.Routes[0]
	wantProof, _ := AccountProof(domain.NewStoredAccount(id, "alice", "pbx.example.com"), domain.NewSecret("pw1"))
	if r.LocalID != id.String() || r.RemoteID != link || r.Username != dgpID('b') || r.Password.Reveal() != strings.Repeat("c", 43) || r.Proof.Reveal() != wantProof ||
		plan.Claims[0].LocalID != id.String() || plan.Claims[0].Proof.Reveal() != wantProof {
		t.Fatalf("plan route/claim mismatch")
	}
	st := e.storedSession()
	if len(st.routes) != 1 || !st.routes[0].Equal(r) {
		t.Fatalf("stored routes: %v", st.routes)
	}
	e.halt(c)

	// restart + provider paused (409): the stored route with the same proof is kept
	e.svc.reply(pathRoute, 409, `{}`)
	c2 := e.start()
	waitFor(t, "reconnected", func() bool { return c2.View().Connected })
	if st := e.storedSession(); len(st.routes) != 1 || !st.routes[0].Equal(r) {
		t.Fatal("a paused provider must keep the matching stored route")
	}
	e.halt(c2)

	// the provider no longer knows the account (404): the route is dropped from the plan and the store
	e.svc.reply(pathRoute, 404, `{}`)
	c3 := e.start()
	waitFor(t, "reconnected", func() bool { return c3.View().Connected })
	if st := e.storedSession(); len(st.routes) != 0 {
		t.Fatal("a missing provider account drops the route")
	}
	e.mu.Lock()
	last := e.plans[len(e.plans)-1]
	e.mu.Unlock()
	if len(last.Routes) != 0 || len(last.Claims) != 1 {
		t.Fatalf("last plan: %+v", last)
	}
	e.halt(c3)
}

// new (no Rust test): RT-012, RT-035: an invalid route response is a visible error; a failing lookup is the generic one.
func TestHostedRouteErrors(t *testing.T) {
	bad := `{"id":"` + accID('3') + `","gateway":{"host":"evil.example","port":5061,"transport":"tls","srtp":"mandatory","username":"` + dgpID('b') + `","password":"` + strings.Repeat("c", 43) + `"}}`
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"invalid route": {200, bad, MsgInvalidRoute},
		"route 500":     {500, ``, MsgFailure},
		"route garbage": {200, `{`, MsgFailure},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			h := e.serveHappy()
			h.mode = "gateway"
			e.addAccount(1, "alice", "pw1")
			e.svc.reply(pathRoute, tc.status, tc.body)
			c := e.start()
			waitFor(t, "error", func() bool { return e.lastView().Error.IsSome() })
			if v := e.lastView(); v.Error != domain.Some(tc.want) || v.Connected {
				t.Fatalf("view = %+v", v)
			}
			if len(e.svc.mainSyncs()) != 0 {
				t.Fatal("no sync before the accounts are reconciled")
			}
			e.halt(c)
		})
	}
}

// new (no Rust test): RT-036, RT-037: a routing plan the application refuses keeps the sync going but advertises nothing as gateway.
func TestRoutingFailureKeepsSyncingWithoutGatewayAdvert(t *testing.T) {
	good := `{"id":"` + accID('3') + `","gateway":{"host":"phone.dringg.com","port":5061,"transport":"tls","srtp":"mandatory","username":"` + dgpID('b') + `","password":"` + strings.Repeat("c", 43) + `"}}`
	e := newEnv(t)
	h := e.serveHappy()
	h.mode = "gateway"
	e.addAccount(1, "alice", "pw1")
	e.svc.reply(pathRoute, 200, good)
	e.routeE = errString("waiting for calls")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	s := e.svc.mainSyncs()[0]
	if s.header.Get("X-Dringg-Realtime-Gateway-Ready") != "" || !strings.Contains(s.body, `"ready_accounts":[]`) {
		t.Fatalf("with the cache not refreshed nothing is ready: %+v", s)
	}
	e.halt(c)
}

type errString string

func (e errString) Error() string { return string(e) }

// new (no Rust test): RT-031, RT-045, RT-072: stopping in each state of the worker.
func TestStopInEachState(t *testing.T) {
	t.Run("no session", func(t *testing.T) {
		e := newEnv(t)
		c := e.start()
		waitFor(t, "idle", func() bool { return e.lastView().Error.IsSome() })
		e.parked(t)
		e.halt(c)
		if len(e.svc.all()) != 0 {
			t.Fatal("no session, no request")
		}
	})
	t.Run("waiting in backoff sends the final sync", func(t *testing.T) {
		e := newEnv(t)
		e.serveHappy()
		e.svc.reply(pathSync, 500, `{}`)
		e.addAccount(1, "alice", "pw1")
		c := e.start()
		waitFor(t, "failed pass", func() bool { return len(e.svc.mainSyncs()) == 1 })
		e.parked(t)
		n := len(e.svc.to(pathSync))
		e.halt(c)
		last := e.svc.to(pathSync)[len(e.svc.to(pathSync))-1]
		if len(e.svc.to(pathSync)) != n+1 || last.body != `{"kind":"desktop","name":"Test Mac","ready_accounts":[],"enabled_accounts":[],"wait_seconds":0}` {
			t.Fatalf("final sync missing: %+v", last)
		}
	})
	t.Run("during a held sync", func(t *testing.T) {
		e := newEnv(t)
		h := e.serveHappy()
		e.addAccount(1, "alice", "pw1")
		g := newGate()
		e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
			if strings.Contains(r.body, "after_revision") {
				g.wait()
			}
			writeJSON(w, h.observation())
		})
		c := e.start()
		<-g.entered
		e.mu.Lock()
		published := len(e.views)
		e.mu.Unlock()
		c.Stop()
		close(g.release)
		advanceUntil(t, e.clock, 50*time.Millisecond, c.Done())
		e.mu.Lock()
		after := len(e.views)
		e.mu.Unlock()
		if after != published {
			t.Fatal("nothing may be published after Stop")
		}
		if c.View().Connected {
			t.Fatal("the answer that returned after Stop must not connect the view")
		}
		syncs := e.svc.to(pathSync)
		if syncs[len(syncs)-1].body != `{"kind":"desktop","name":"Test Mac","ready_accounts":[],"enabled_accounts":[],"wait_seconds":0}` {
			t.Fatalf("final sync: %s", syncs[len(syncs)-1].body)
		}
	})
	t.Run("the latch alone does not wake a sleeping worker (a lost Stop request, simulated; RT-031)", func(t *testing.T) {
		// Port of the oddity: Stop() sets the latch and only TRIES to queue the request. If the request is lost, a
		// worker that is asleep in its backoff notices the latch only when the backoff timer fires.
		e := newEnv(t)
		e.serveHappy()
		e.svc.reply(pathSync, 500, `{}`)
		e.addAccount(1, "alice", "pw1")
		c := e.start()
		waitFor(t, "failed pass", func() bool { return len(e.svc.mainSyncs()) == 1 })
		e.parked(t) // worker asleep for 1 s of fake time
		c.stopping.Store(true)
		select {
		case <-c.Done():
			t.Fatal("the worker must not notice the latch while it sleeps")
		case <-time.After(3 * time.Millisecond):
		}
		e.clock.Advance(time.Second)
		advanceUntil(t, e.clock, 50*time.Millisecond, c.Done())
	})
}

// new (no Rust test): RT-055: the incoming-call admission.
// Parity: RT-054.
func TestIncomingAdmission(t *testing.T) {
	e := newEnv(t)
	id := e.addAccount(1, "alice", "pw1")
	c := newClient(e.d, e.config())
	c.store = e.rig.Store
	rev := e.rig.Store.State().PresenceRevision
	link := Link{ID: accID('3'), ClientAccountID: id.String(), Label: "l", Mode: "direct"}
	peer := Observation{Revision: 1, LeaseSeconds: 3, Accounts: []Account{{AccountID: link.ID, Label: "x", Master: domain.Some(Master{InstallationID: insID('4'), Name: "p", Kind: "desktop"})}}}
	c.view = View{Connected: true, InstallationID: domain.Some(insID('1')), Observation: domain.Some(peer), Links: []Link{link}}
	c.viewAt = e.clock.Now()
	// the view was accepted for another store revision: not trusted, admit
	c.acceptedRevision.Store(rev + 1)
	if !c.admit(id) {
		t.Fatal("a view of another revision must not decline calls")
	}
	c.acceptedRevision.Store(^uint64(0))
	if !c.admit(id) {
		t.Fatal("before any accepted view, admit")
	}
	c.acceptedRevision.Store(rev)
	if c.admit(id) {
		t.Fatal("another device is the master: decline")
	}
	own := peer
	own.Accounts = []Account{{AccountID: link.ID, Label: "x", Master: domain.Some(Master{InstallationID: insID('1'), Name: "me", Kind: "desktop"})}}
	c.view.Observation = domain.Some(own)
	if !c.admit(id) {
		t.Fatal("this device is the master: admit")
	}
	c.view.Observation = domain.Some(Observation{Revision: 1, LeaseSeconds: 3})
	if !c.admit(id) {
		t.Fatal("no master: admit")
	}
	c.view.Observation = domain.Some(peer)
	c.viewAt = e.clock.Now().Add(-4 * time.Second)
	if !c.admit(id) {
		t.Fatal("an expired view is not trusted: admit")
	}
	if !c.admit(uid(99)) {
		t.Fatal("an account without a link: admit")
	}
	// the store receives the closure when the client starts
	cs := &capStore{Store: e.rig.Store}
	cfg := e.config()
	cfg.Store = cs
	cl := start(cfg, e.d)
	if cs.adm == nil {
		t.Fatal("start must install the admission")
	}
	e.halt(cl)
}

type capStore struct {
	*intents.Store
	adm intents.IncomingAdmission
}

func (s *capStore) SetIncomingAdmission(f intents.IncomingAdmission) {
	s.adm = f
	s.Store.SetIncomingAdmission(f)
}

// new (no Rust test): RT-041: an observation older than the newest published one is dropped.
func TestPublishRejectsOlderObservations(t *testing.T) {
	clock := NewFakeClock(time.Time{})
	c := isolatedClient(View{}, clock)
	c.maintenanceActive.Store(false)
	mk := func(rev uint64) View {
		return View{Connected: true, Observation: domain.Some(Observation{Revision: rev, LeaseSeconds: 3})}
	}
	if !c.publishCurrentAt(mk(5), 0, 7, clock.Now()) || c.acceptedRevision.Load() != 7 {
		t.Fatal("first publish")
	}
	if c.publishCurrentAt(mk(4), 0, 8, clock.Now()) || c.acceptedRevision.Load() != 7 {
		t.Fatal("older revision must be dropped without touching the accepted revision")
	}
	if !c.publishCurrentAt(mk(5), 0, 9, clock.Now()) || c.acceptedRevision.Load() != 9 {
		t.Fatal("the same revision is accepted")
	}
	// a view without an observation is always accepted
	if !c.publishCurrentAt(View{Error: domain.Some("x")}, 0, 9, clock.Now()) {
		t.Fatal("error view")
	}
}

// new (no Rust test): RT-040: any relevant change invalidates; an irrelevant one does not.
// Parity: RT-042.
func TestNativeChangedConditions(t *testing.T) {
	e := newEnv(t)
	c := isolatedClient(View{Connected: true, Observation: domain.Some(emptyObservation())}, e.clock)
	st := state.NewAppState()
	same := st.Clone()
	c.nativeChanged(st, same)
	if c.epoch.Load() != 0 || c.renewUrgent.Load() {
		t.Fatal("no change, no invalidation")
	}
	other := st.Clone()
	other.Network = platform.NetworkOffline
	var published []View
	c.publish = func(v View) { published = append(published, v) }
	c.nativeChanged(st, other)
	if c.epoch.Load() != 1 || !c.renewUrgent.Load() || len(published) != 1 || published[0].Connected || published[0].Observation.IsSome() {
		t.Fatalf("network change: epoch %d urgent %v published %+v", c.epoch.Load(), c.renewUrgent.Load(), published)
	}
	if len(c.requests) != 1 {
		t.Fatal("a refresh must be queued")
	}
	third := st.Clone()
	third.Engine = state.EngineStoppedStatus()
	c.nativeChanged(st, third)
	if c.epoch.Load() != 2 {
		t.Fatal("engine change")
	}
	_ = json.Marshal
}
