package realtime

// Tests marked "new (no Rust test)" cover behaviour the Rust crate has no test for. They talk to a loopback https
// double (see helpers_test.go); nothing reaches a real host.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// The key of ring's own test suite (ring-0.17.14/tests/ecdsa_test_private_key_p256.p8): a PKCS#8 document in exactly
// the format the Rust crate stores. It is a public test vector, not a secret.
const ringKeyHex = "308187020100301306072a8648ce3d020106082a8648ce3d030107046d306b0201010420578329bff057bf48c84b9fc462940c57bb509e77e443228dbd627054a1fce283a14403420004fc116698a3e3236550c4c9efa9bd4d0619602a65d2930e9150ab33e84dbc83f8a6a6b9933f35ab59245e5b5a7af5dca76b33cbe7aeee5981b3ca350bebf52ecd"

const (
	ringKeyB64   = "MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgV4Mpv_BXv0jIS5_EYpQMV7tQnnfkQyKNvWJwVKH84oOhRANCAAT8EWaYo-MjZVDEye-pvU0GGWAqZdKTDpFQqzPoTbyD-KamuZM_NatZJF5bWnr13KdrM8vnru5ZgbPKNQvr9S7N"
	ringSPKIB64  = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE_BFmmKPjI2VQxMnvqb1NBhlgKmXSkw6RUKsz6E28g_imprmTPzWrWSReW1p69dynazPL567uWYGzyjUL6_UuzQ"
	seedBearer   = "dpi_AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
	seedNonce    = "ISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-P0A"
	bearerHash   = "73b7d570e40ea0adf4d8b330fee6129c34d0acf1224bc850304f9309ca18f06c"
	spkiHash     = "d94a9de174403555d3d34d2842d00897c6900ca0f6789ca86376e9525af87d2c"
	serverNonce  = "bm5ubm5ubm5ubm5ubm5ubm5ubm5ubm5ubm5ubm5ubm4" // 32 bytes 'n'
	signedDigest = "5db466aa41e99b7b462484b90f4b25cc042d95556d5386c2d8fd5901db2d2869"
)

// seedSession stores an un-enrolled session built on the ring test key (deterministic public key and hashes).
func seedSession(e *env, mutate func(*session)) *session {
	s := &session{key: domain.NewSecret(ringKeyB64), bearer: domain.NewSecret(seedBearer), clientNonce: seedNonce, name: "Test Mac"}
	if mutate != nil {
		mutate(s)
	}
	if err := e.rig.Secrets.SetPassword(domain.NewSecret(string(encodeSessionDocument(s))), SessionKey()); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func fixturePublicKey() *ecdsa.PublicKey {
	raw, _ := hex.DecodeString(ringKeyHex)
	pt := raw[len(raw)-65:]
	return &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(pt[1:33]), Y: new(big.Int).SetBytes(pt[33:])}
}

func hasHeader(r recorded, name string) bool { _, ok := r.header[name]; return ok }

// new (no Rust test): RT-006, RT-007, RT-005, RT-073 — the enrolment requests, byte for byte, and the signature.
func TestEnrolmentRequestsGolden(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	seedSession(e, nil)
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	begin := e.svc.to(pathEnrollBegin)[0]
	if begin.method != "POST" {
		t.Fatalf("method %s", begin.method)
	}
	want := `{"public_key":"` + ringSPKIB64 + `","client_nonce":"` + seedNonce + `","bearer_hash":"` + bearerHash + `","installation_name":"Test Mac"}`
	if begin.body != want {
		t.Fatalf("begin body\n got %s\nwant %s", begin.body, want)
	}
	if got := begin.header.Get("Accept"); got != "application/json" {
		t.Fatalf("Accept = %q", got)
	}
	if begin.header.Get("Content-Type") != "application/json" {
		t.Fatal("Content-Type")
	}
	for _, h := range []string{"Authorization", "User-Agent", "Accept-Encoding", "X-Dringg-Realtime-Lease", "X-Dringg-Realtime-Gateway-Ready"} {
		if hasHeader(begin, h) {
			t.Fatalf("begin must not send %s", h)
		}
	}
	complete := e.svc.to(pathEnrollComplete)[0]
	m := jsonMap(t, complete.body)
	if len(m) != 2 || m["challenge_id"] != dgeID('a') {
		t.Fatalf("complete body %s", complete.body)
	}
	if !strings.HasPrefix(complete.body, `{"challenge_id":"`+dgeID('a')+`","signature":"`) {
		t.Fatalf("complete body field order: %s", complete.body)
	}
	if hasHeader(complete, "Authorization") {
		t.Fatal("complete is unauthenticated")
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(m["signature"].(string))
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := hex.DecodeString(signedDigest) // sha256 of the literal signed text, computed outside Go (see below)
	if !ecdsa.VerifyASN1(fixturePublicKey(), digest, sig) {
		t.Fatal("the signature does not verify over the enrolment text")
	}
	// the signed text, written out literally (Rust format! string with ORIGIN)
	text := "DRINGGPHONE-DEVICE-ENROLLMENT-V1\nhttps://phone.dringg.com\n" + dgeID('a') + "\n" + serverNonce + "\n" + spkiHash + "\n" + seedNonce + "\n" + bearerHash + "\n"
	if sum := sha256.Sum256([]byte(text)); hex.EncodeToString(sum[:]) != signedDigest {
		t.Fatal("literal signed text and digest disagree")
	}
	// after completion the session is stored enrolled with the challenge cleared
	st := e.storedSession()
	if st.installationID != domain.Some(insID('1')) || st.tenantID != domain.Some(tenID('2')) || st.challenge.IsSome() {
		t.Fatalf("stored session after enrolment: %+v", st)
	}
	e.halt(c)
}

// new (no Rust test): RT-008 — an unexpired stored challenge is reused (no begin); an expired one is replaced.
func TestEnrolmentChallengeReuse(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	now := unixNow(e.clock)
	seedSession(e, func(s *session) {
		s.challenge = domain.Some(proofChallenge{ID: dgeID('c'), Signature: domain.NewSecret("stored-signature"), Expires: now + 30})
	})
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	if n := len(e.svc.to(pathEnrollBegin)); n != 0 {
		t.Fatalf("begin was sent %d times for an unexpired challenge", n)
	}
	if body := e.svc.to(pathEnrollComplete)[0].body; body != `{"challenge_id":"`+dgeID('c')+`","signature":"stored-signature"}` {
		t.Fatalf("complete body %s", body)
	}
	e.halt(c)

	e2 := newEnv(t)
	e2.serveHappy()
	e2.addAccount(1, "alice", "pw1")
	seedSession(e2, func(s *session) {
		s.challenge = domain.Some(proofChallenge{ID: dgeID('c'), Signature: domain.NewSecret("stale"), Expires: now}) // expires <= now: expired
	})
	c2 := e2.start()
	waitFor(t, "connected", func() bool { return c2.View().Connected })
	if len(e2.svc.to(pathEnrollBegin)) != 1 || strings.Contains(e2.svc.to(pathEnrollComplete)[0].body, "stale") {
		t.Fatal("an expired challenge must be replaced by a new begin")
	}
	e2.halt(c2)
}

// new (no Rust test): RT-009 — an enrolled session sends no enrolment request at all.
func TestEnrolledSessionSkipsEnrolment(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	seedSession(e, func(s *session) { s.installationID, s.tenantID = domain.Some(insID('1')), domain.Some(tenID('2')) })
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	if len(e.svc.to(pathEnrollBegin))+len(e.svc.to(pathEnrollComplete)) != 0 {
		t.Fatal("an enrolled session must not enrol again")
	}
	if !c.View().Enrolled || c.View().InstallationID != domain.Some(insID('1')) {
		t.Fatalf("view = %+v", c.View())
	}
	e.halt(c)
}

// new (no Rust test): RT-006, RT-009 — every way the enrolment responses can be wrong is the generic failure.
func TestEnrolmentResponseValidation(t *testing.T) {
	now := func(e *env, d int64) string { return itoa(uint64(int64(unixNow(e.clock)) + d)) }
	cases := []struct {
		name  string
		begin func(e *env) string
	}{
		{"challenge prefix", func(e *env) string {
			return `{"challenge_id":"dgx_` + hex32('a') + `","nonce":"` + serverNonce + `","expires_at":` + now(e, 60) + `}`
		}},
		{"challenge uppercase hex", func(e *env) string {
			return `{"challenge_id":"dge_` + strings.Repeat("A", 32) + `","nonce":"` + serverNonce + `","expires_at":` + now(e, 60) + `}`
		}},
		{"nonce not base64url", func(e *env) string {
			return `{"challenge_id":"` + dgeID('a') + `","nonce":"@@@","expires_at":` + now(e, 60) + `}`
		}},
		{"nonce padded", func(e *env) string {
			return `{"challenge_id":"` + dgeID('a') + `","nonce":"` + serverNonce + `=","expires_at":` + now(e, 60) + `}`
		}},
		{"nonce 31 bytes", func(e *env) string {
			return `{"challenge_id":"` + dgeID('a') + `","nonce":"` + base64.RawURLEncoding.EncodeToString(make([]byte, 31)) + `","expires_at":` + now(e, 60) + `}`
		}},
		{"expired", func(e *env) string {
			return `{"challenge_id":"` + dgeID('a') + `","nonce":"` + serverNonce + `","expires_at":` + now(e, 0) + `}`
		}},
		{"too far", func(e *env) string {
			return `{"challenge_id":"` + dgeID('a') + `","nonce":"` + serverNonce + `","expires_at":` + now(e, 181) + `}`
		}},
		{"missing field", func(e *env) string { return `{"challenge_id":"` + dgeID('a') + `","nonce":"` + serverNonce + `"}` }},
		{"wrong type", func(e *env) string {
			return `{"challenge_id":"` + dgeID('a') + `","nonce":"` + serverNonce + `","expires_at":"soon"}`
		}},
		{"not json", func(e *env) string { return `<html>` }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			s := seedSession(e, nil)
			e.svc.on(pathEnrollBegin, func(w http.ResponseWriter, r recorded) { writeJSON(w, tc.begin(e)) })
			err := enroll(e.d, e.d.newHTTP(), e.rig.Secrets, s)
			if err != ErrFailure {
				t.Fatalf("err = %v", err)
			}
			if len(e.svc.to(pathEnrollComplete)) != 0 {
				t.Fatal("complete must not be sent")
			}
		})
	}
	// the edge that is accepted: now+180
	e := newEnv(t)
	s := seedSession(e, nil)
	e.svc.on(pathEnrollBegin, func(w http.ResponseWriter, r recorded) {
		writeJSON(w, `{"challenge_id":"`+dgeID('a')+`","nonce":"`+serverNonce+`","expires_at":`+now(e, 180)+`}`)
	})
	e.svc.reply(pathEnrollComplete, 200, `{"installation_id":"`+insID('1')+`","tenant_id":"`+tenID('2')+`"}`)
	if err := enroll(e.d, e.d.newHTTP(), e.rig.Secrets, s); err != nil {
		t.Fatalf("now+180 must be accepted: %v", err)
	}
	for name, body := range map[string]string{
		"installation prefix": `{"installation_id":"ins2_` + hex32('1') + `","tenant_id":"` + tenID('2') + `"}`,
		"tenant prefix":       `{"installation_id":"` + insID('1') + `","tenant_id":"tex_` + hex32('2') + `"}`,
		"short id":            `{"installation_id":"ins_abc","tenant_id":"` + tenID('2') + `"}`,
		"missing tenant":      `{"installation_id":"` + insID('1') + `"}`,
	} {
		e := newEnv(t)
		s := seedSession(e, func(s *session) {
			s.challenge = domain.Some(proofChallenge{ID: dgeID('a'), Signature: domain.NewSecret("sig"), Expires: unixNow(e.clock) + 60})
		})
		e.svc.reply(pathEnrollComplete, 200, body)
		if err := enroll(e.d, e.d.newHTTP(), e.rig.Secrets, s); err != ErrFailure {
			t.Fatalf("%s: err = %v", name, err)
		}
		if s.installationID.IsSome() || s.challenge.IsNone() {
			t.Fatalf("%s: a failed completion must keep the challenge and set no id", name)
		}
	}
}

// new (no Rust test): RT-005, RT-013, RT-010, RT-026, RT-027, RT-028, RT-072, RT-004 — golden requests of the
// authenticated endpoints (method, path, headers that are not volatile, exact body bytes).
// Parity: RT-074.
func TestAuthenticatedRequestsGolden(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	e.addAccount(1, "alice", "pw1")
	seedSession(e, func(s *session) { s.installationID, s.tenantID = domain.Some(insID('1')), domain.Some(tenID('2')) })
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	auth := "Bearer " + seedBearer
	link := accID('3')

	acc := e.svc.to(pathAccounts)[0]
	wantAcc := `{"accounts":[{"client_account_id":"00000000-0000-0000-0000-000000000001","label":"alice@pbx.example.com","proof":"0539e3a9d86fef585dd7c01231a96625d2421379977906d968935c1522119880"}]}`
	if acc.method != "POST" || acc.body != wantAcc || acc.header.Get("Authorization") != auth || acc.header.Get("Accept") != "application/json" {
		t.Fatalf("accounts request: %+v", acc)
	}
	if hasHeader(acc, "X-Dringg-Realtime-Lease") {
		t.Fatal("the lease header is for sync and master only")
	}

	route := e.svc.to(pathRoute)[0]
	if route.method != "POST" || route.body != `{"account_id":"`+link+`"}` || route.header.Get("Authorization") != auth ||
		route.header.Get("Accept") != "*/*" || route.header.Get("Content-Type") != "application/json" {
		t.Fatalf("route request: %+v", route)
	}

	sync1 := e.svc.mainSyncs()[0]
	wantSync := `{"kind":"desktop","name":"Test Mac","ready_accounts":["` + link + `"],"enabled_accounts":["` + link + `"],"after_revision":null,"wait_seconds":1}`
	if sync1.method != "POST" || sync1.body != wantSync || sync1.header.Get("Authorization") != auth || sync1.header.Get("Accept") != "application/json" ||
		sync1.header.Get("X-Dringg-Realtime-Lease") != "3" || !hasHeader(sync1, "X-Dringg-Realtime-Gateway-Ready") || sync1.header.Get("X-Dringg-Realtime-Gateway-Ready") != "" {
		t.Fatalf("sync request: %+v", sync1)
	}
	for _, r := range e.svc.all() {
		if hasHeader(r, "User-Agent") || hasHeader(r, "Accept-Encoding") {
			t.Fatalf("%s sends User-Agent or Accept-Encoding", r.path)
		}
	}

	// second pass: after_revision carries the accepted revision
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "second sync", func() bool { return len(e.svc.mainSyncs()) >= 2 })
	want2 := `{"kind":"desktop","name":"Test Mac","ready_accounts":["` + link + `"],"enabled_accounts":["` + link + `"],"after_revision":1,"wait_seconds":1}`
	if got := e.svc.mainSyncs()[1].body; got != want2 {
		t.Fatalf("second sync\n got %s\nwant %s", got, want2)
	}

	// renewal sync: no after_revision, wait 0, same headers. The worker is parked, so one iteration of the renewal loop
	// is run directly (an urgent renewal needs no 1200 ms wait).
	e.parked(t)
	c.renewUrgent.Store(true)
	before := len(e.svc.to(pathSync))
	if c.renewOnce(c.store.State, renewSend(e.d.newHTTP())) {
		t.Fatal("renewal loop asked to quit")
	}
	renews := e.svc.to(pathSync)[before:]
	if len(renews) != 1 {
		t.Fatalf("renewal requests: %d", len(renews))
	}
	wantRenew := `{"kind":"desktop","name":"Test Mac","ready_accounts":["` + link + `"],"enabled_accounts":["` + link + `"],"wait_seconds":0}`
	if r := renews[0]; r.method != "POST" || r.body != wantRenew || r.header.Get("X-Dringg-Realtime-Lease") != "3" || r.header.Get("Accept") != "application/json" ||
		r.header.Get("Authorization") != auth || !hasHeader(r, "X-Dringg-Realtime-Gateway-Ready") {
		t.Fatalf("renewal request: %+v", r)
	}

	// withdrawal on quit (stop_and_withdraw) and the final sync of the worker
	n := len(e.svc.to(pathSync))
	done := make(chan struct{})
	go func() { defer close(done); c.StopAndWithdraw() }()
	advanceUntil(t, e.clock, 50*time.Millisecond, done)
	advanceUntil(t, e.clock, 50*time.Millisecond, c.Done())
	empty := `{"kind":"desktop","name":"Test Mac","ready_accounts":[],"enabled_accounts":[],"wait_seconds":0}`
	sawWithdraw, sawFinal := false, false
	for _, r := range e.svc.to(pathSync)[n:] {
		if strings.Contains(r.body, "after_revision") {
			continue // a pass that was already under way when the latch was set
		}
		if r.body != empty || r.header.Get("X-Dringg-Realtime-Lease") != "3" || r.header.Get("X-Dringg-Realtime-Gateway-Ready") != "" || r.header.Get("Authorization") != auth {
			t.Fatalf("empty sync: %+v", r)
		}
		switch r.header.Get("Accept") {
		case "*/*":
			sawWithdraw = true
		case "application/json":
			sawFinal = true
		}
	}
	if !sawWithdraw || !sawFinal {
		t.Fatalf("withdraw (Accept */*) seen=%v, worker final sync (Accept application/json) seen=%v", sawWithdraw, sawFinal)
	}
}

// new (no Rust test): RT-057, RT-058, RT-004 — selection "this device" and "automatic" (master request bodies).
func TestSelectionMasterRequests(t *testing.T) {
	e := newEnv(t)
	e.serveHappy()
	id := e.addAccount(1, "alice", "pw1")
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	link := accID('3')
	for i, tc := range []struct {
		mode SelectionMode
		body string
	}{
		{ThisDevice, `{"account_id":"` + link + `","mode":"this_device"}`},
		{Automatic, `{"account_id":"` + link + `","mode":"automatic"}`},
	} {
		view, err := c.Select(id, tc.mode)
		if err != nil {
			t.Fatal(err)
		}
		if s, _ := view.Selection.Get(); !s.Pending || s.LocalAccountID != id.String() {
			t.Fatalf("selection = %+v", s)
		}
		e.clock.Advance(50 * time.Millisecond)
		waitFor(t, "master request", func() bool { return len(e.svc.to(pathMaster)) > i })
		m := e.svc.to(pathMaster)[i]
		if m.method != "POST" || m.body != tc.body || m.header.Get("X-Dringg-Realtime-Lease") != "3" || hasHeader(m, "X-Dringg-Realtime-Gateway-Ready") ||
			m.header.Get("Authorization") != "Bearer "+e.storedSession().bearer.Reveal() || m.header.Get("Accept") != "application/json" {
			t.Fatalf("master request: %+v", m)
		}
		waitFor(t, "selection settled", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
		// the pass that carries a selection asks the sync not to hold (wait_seconds 0)
		syncs := e.svc.mainSyncs()
		if !strings.HasSuffix(syncs[len(syncs)-1].body, `"wait_seconds":0}`) {
			t.Fatalf("selection pass sync: %s", syncs[len(syncs)-1].body)
		}
		if s, _ := c.View().Selection.Get(); s.Error.IsSome() {
			t.Fatalf("selection error: %v", s.Error)
		}
	}
	// the master after "this device" then "automatic": observation of the last master reply
	waitFor(t, "automatic master published", func() bool {
		o, ok := c.View().Observation.Get()
		return ok && len(o.Accounts) == 1 && o.Accounts[0].Master.IsNone()
	})
	e.halt(c)
}

// ---- http layer: error classes (RT-003) ----

// new (no Rust test): RT-003 — status mapping of the transport (401/403/404/409/429/5xx, malformed JSON).
func TestHTTPErrorClasses(t *testing.T) {
	cases := []struct {
		path   string
		status int
		body   string
		want   string
	}{
		{pathSync, 200, `{}`, ""},
		{pathSync, 401, ``, MsgAuthorization},
		{pathSync, 403, ``, MsgAuthorization},
		{pathSync, 404, ``, MsgFailure},
		{pathSync, 409, ``, MsgFailure},
		{pathSync, 429, ``, MsgFailure},
		{pathSync, 500, ``, MsgFailure},
		{pathSync, 503, ``, MsgFailure},
		{pathSync, 302, ``, MsgFailure},
		{pathAccounts, 401, ``, MsgAuthorization},
		{pathAccounts, 409, ``, MsgFailure},
		{pathMaster, 401, ``, MsgAuthorization},
		{pathMaster, 403, ``, MsgAuthorization},
		{pathMaster, 409, ``, MsgMasterNotReady},
		{pathMaster, 404, ``, MsgMasterFailed},
		{pathMaster, 429, ``, MsgMasterFailed},
		{pathMaster, 500, ``, MsgMasterFailed},
		{pathSync, 200, `not json`, MsgFailure},
		{pathSync, 200, ``, MsgFailure},
		{pathSync, 200, `{"a":1} trailing`, MsgFailure},
		{pathSync, 200, "{\"a\":\"\xff\"}", MsgFailure},
		{pathMaster, 200, `[`, MsgFailure},
		{pathSync, 200, `"just a string"`, ""}, // any JSON value passes the transport; the caller's decoder rejects it
	}
	for _, tc := range cases {
		e := newEnv(t)
		e.svc.reply(tc.path, tc.status, tc.body)
		_, err := e.d.newHTTP().postBearer(tc.path, domain.Some(domain.NewSecret("b")), nil, []byte(`{}`))
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s %d %q: error %q, want %q", tc.path, tc.status, tc.body, got, tc.want)
		}
	}
}

// new (no Rust test): RT-002 — the 65536-byte cap.
func TestHTTPBodyCap(t *testing.T) {
	pad := func(n int) string { return `{"a":"` + strings.Repeat("x", n-8) + `"}` }
	for _, tc := range []struct {
		size int
		ok   bool
	}{{65536, true}, {65537, false}, {200000, false}} {
		e := newEnv(t)
		e.svc.reply(pathSync, 200, pad(tc.size))
		_, err := e.d.newHTTP().postBearer(pathSync, domain.None[domain.Secret](), nil, []byte(`{}`))
		if (err == nil) != tc.ok {
			t.Errorf("size %d: err = %v", tc.size, err)
		}
	}
	e := newEnv(t)
	e.svc.reply(pathRoute, 200, pad(65537))
	if _, err := e.d.newHTTP().route(domain.NewSecret("b"), accID('3')); err != ErrFailure {
		t.Fatalf("route cap: %v", err)
	}
}

// new (no Rust test): RT-010 — the route lookup statuses.
func TestRouteLookupStatuses(t *testing.T) {
	good := `{"id":"` + accID('3') + `","gateway":{"host":"phone.dringg.com","port":5061,"transport":"tls","srtp":"mandatory","username":"` + dgpID('b') + `","password":"` + strings.Repeat("c", 43) + `"},"extra":true}`
	cases := []struct {
		status int
		body   string
		kind   routeKind
		err    bool
	}{
		{200, good, routeAvailable, false},
		{404, ``, routeMissing, false},
		{409, `ignored`, routePaused, false},
		{401, ``, 0, true},
		{403, ``, 0, true},
		{500, ``, 0, true},
		{302, ``, 0, true},
		{200, `{}`, 0, true},
		{200, `nope`, 0, true},
		{200, `{"id":"x","gateway":{"host":"h","port":70000,"transport":"tls","srtp":"mandatory","username":"u","password":"p"}}`, 0, true},
		{200, `{"id":"x","id":"y","gateway":{}}`, 0, true}, // typed mode: duplicate key
	}
	for _, tc := range cases {
		e := newEnv(t)
		e.svc.reply(pathRoute, tc.status, tc.body)
		r, err := e.d.newHTTP().route(domain.NewSecret("b"), accID('3'))
		if (err != nil) != tc.err || (err == nil && r.kind != tc.kind) {
			t.Errorf("status %d: %+v %v", tc.status, r, err)
		}
		if err != nil && err != ErrFailure {
			t.Errorf("status %d: route errors are always the generic failure, got %v", tc.status, err)
		}
	}
}

// new (no Rust test): RT-001 — transport errors, refused connection, timeouts, redirects, https only.
// Parity: RT-004.
func TestHTTPTransportFailures(t *testing.T) {
	e := newEnv(t)
	e.svc.reply(pathSync, 200, `{}`)
	h := e.d.newHTTP()
	e.svc.srv.Close() // connection refused from now on
	if _, err := h.postBearer(pathSync, domain.None[domain.Secret](), nil, []byte(`{}`)); err != ErrFailure {
		t.Fatalf("connection refused: %v", err)
	}

	// timeouts: the handler blocks; the request must give up at the configured timeout (tiny here, the real values
	// are asserted in TestTimeoutConstants)
	e2 := newEnv(t)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	block := func(w http.ResponseWriter, r recorded) { <-release }
	e2.svc.on(pathSync, block)
	e2.svc.on(pathAccounts, block)
	e2.svc.on(pathMaster, block)
	h2 := e2.d.newHTTP()
	h2.realtime, h2.total = 5*time.Millisecond, 5*time.Millisecond
	for _, p := range []string{pathSync, pathMaster, pathAccounts} {
		began := time.Now()
		_, err := h2.postBearer(p, domain.None[domain.Secret](), nil, []byte(`{}`))
		if err != ErrFailure { // a transport error is the generic failure on every path, master included
			t.Fatalf("%s timeout: %v", p, err)
		}
		if time.Since(began) > 2*time.Second {
			t.Fatalf("%s: timeout took %v", p, time.Since(began))
		}
	}
	// the realtime timeout applies to sync and master only; other paths use the total timeout
	h2.realtime, h2.total = 5*time.Millisecond, 5*time.Second
	e2.svc.reply(pathAccounts, 200, `{}`)
	if _, err := h2.postBearer(pathAccounts, domain.None[domain.Secret](), nil, []byte(`{}`)); err != nil {
		t.Fatalf("accounts must not use the realtime timeout: %v", err)
	}

	// a redirect is a plain non-success status; it is not followed
	e3 := newEnv(t)
	e3.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusFound)
	})
	e3.svc.reply("/elsewhere", 200, `{}`)
	if _, err := e3.d.newHTTP().postBearer(pathSync, domain.None[domain.Secret](), nil, []byte(`{}`)); err != ErrFailure {
		t.Fatalf("redirect: %v", err)
	}
	if len(e3.svc.to("/elsewhere")) != 0 {
		t.Fatal("the redirect was followed")
	}

	// https only: a plain http base URL never reaches the transport
	e4 := newEnv(t)
	h4 := e4.d.newHTTP()
	h4.base = "http://127.0.0.1:1"
	if _, err := h4.postBearer(pathSync, domain.None[domain.Secret](), nil, []byte(`{}`)); err != ErrFailure {
		t.Fatalf("http base: %v", err)
	}
	if e4.guard.passed != 0 || len(e4.guard.refused) != 0 {
		t.Fatal("an http URL must be refused before the transport")
	}
}

// new (no Rust test): RT-001 — the shipped client values.
func TestTimeoutConstantsAndProductionTransport(t *testing.T) {
	if connectTimeout != 4*time.Second || totalTimeout != 8*time.Second || realtimeTimeout != 2200*time.Millisecond || maxBody != 65536 {
		t.Fatalf("constants: %v %v %v %d", connectTimeout, totalTimeout, realtimeTimeout, maxBody)
	}
	d := productionDeps()
	if d.total != 8*time.Second || d.realtime != 2200*time.Millisecond || d.base != "https://phone.dringg.com" {
		t.Fatalf("production deps: %+v", d)
	}
	tr := d.rt.(*http.Transport)
	if tr.Proxy != nil || !tr.DisableCompression || tr.TLSHandshakeTimeout != 4*time.Second || tr.ForceAttemptHTTP2 || tr.TLSClientConfig.MinVersion < 0x0303 {
		t.Fatalf("transport: %+v", tr)
	}
	h := d.newHTTP()
	if h.total != 8*time.Second || h.realtime != 2200*time.Millisecond {
		t.Fatal("http client timeouts")
	}
	if syncWaitSeconds != 1 || authoritySeconds != 3 {
		t.Fatal("sync wait / authority constants")
	}
	if got := SessionKey().String(); got != "d1607cf9-231c-4ed3-91b7-3f9de292ce11" {
		t.Fatalf("SessionKey = %s", got)
	}
}

// new (no Rust test): SAFETY — the client as configured in tests cannot reach a non-loopback address. The guard
// refuses the real origin before any resolver or dialer runs, and the transport underneath is never entered.
func TestClientCannotReachANonLoopbackAddress(t *testing.T) {
	e := newEnv(t)
	e.guard.allowRefusal = true
	h := e.d.newHTTP()
	h.base = Origin // the real host, which only exists in this package as a constant
	for _, p := range []string{pathEnrollBegin, pathAccounts, pathSync, pathMaster} {
		if _, err := h.postBearer(p, domain.None[domain.Secret](), nil, []byte(`{}`)); err != ErrFailure {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if _, err := h.route(domain.NewSecret("b"), accID('3')); err != ErrFailure {
		t.Fatal(err)
	}
	if len(e.guard.refused) != 5 || e.guard.passed != 0 {
		t.Fatalf("refused %v, passed %d", e.guard.refused, e.guard.passed)
	}
	for _, u := range e.guard.refused {
		if !strings.HasPrefix(u, "https://phone.dringg.com/") {
			t.Fatalf("unexpected refused url %s", u)
		}
	}
	if len(e.svc.all()) != 0 {
		t.Fatal("the double must not have seen a request")
	}
	// hostnames (even localhost) and non-loopback literals are refused too: the rule is "loopback IP literal"
	for _, base := range []string{"https://localhost:1", "https://192.0.2.1:443", "https://[2001:db8::1]:443"} {
		before := len(e.guard.refused)
		h.base = base
		if _, err := h.postBearer(pathSync, domain.None[domain.Secret](), nil, []byte(`{}`)); err != ErrFailure || len(e.guard.refused) != before+1 {
			t.Fatalf("%s must be refused by the guard", base)
		}
	}
	// and the deps used by every test point at the 127.0.0.1 double
	if !strings.HasPrefix(newEnv(t).d.base, "https://127.0.0.1:") {
		t.Fatal("test deps must point at the loopback double")
	}
}

// new (no Rust test): RT-005 — the double itself only accepts POST and records exactly one request per call.
func TestRequestsAreJSONPosts(t *testing.T) {
	e := newEnv(t)
	e.svc.reply(pathAccounts, 200, `{}`)
	if _, err := e.d.newHTTP().post(pathAccounts, domain.Some(domain.NewSecret("tok")), []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	r := e.svc.all()
	if len(r) != 1 || r[0].method != "POST" || r[0].header.Get("Content-Type") != "application/json" || r[0].header.Get("Authorization") != "Bearer tok" {
		t.Fatalf("%+v", r)
	}
	var v any
	if json.Unmarshal([]byte(r[0].body), &v) != nil {
		t.Fatal("body is not json")
	}
}
