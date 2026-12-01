package intents_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	. "dringgphone/desktop/internal/core/intents"
)

// End-to-end check of the handoff MODEL against the REAL gateway code (2026-12-01): two HandoffModels with the fake engine
// (a source device and a target device) talk HTTP to infrastructure/hosted-push-gateway's Registry + GatewayServer, started
// on 127.0.0.1 with a temporary database by tests/handoff_e2e_fixture.py, with installations enrolled through its real API.
// Opt-in: DRINGG_GATEWAY_PYTHON names a Python 3.13 with the gateway's requirements. The HTTP adapter below maps statuses
// as realtime.handoffRequest does; the realtime package's strict decoders are NOT on this path.

type e2eGateway struct {
	t       *testing.T
	base    string
	account string
	ids     map[string]string
	bearers map[string]string
	stdin   io.WriteCloser
	stdout  *bufio.Scanner
}

func startE2EGateway(t *testing.T) *e2eGateway {
	t.Helper()
	python := os.Getenv("DRINGG_GATEWAY_PYTHON")
	if python == "" {
		t.Skip("set DRINGG_GATEWAY_PYTHON to a Python with the gateway's requirements to run the end-to-end handoff test")
	}
	dir, err := filepath.Abs("../../../../../infrastructure/hosted-push-gateway")
	assertNoErr(t, err, "gateway dir")
	cmd := exec.Command(python, "-I", "tests/handoff_e2e_fixture.py")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	assertNoErr(t, err, "stdin")
	out, err := cmd.StdoutPipe()
	assertNoErr(t, err, "stdout")
	assertNoErr(t, cmd.Start(), "start the gateway fixture")
	g := &e2eGateway{t: t, stdin: stdin, stdout: bufio.NewScanner(out), ids: map[string]string{}, bearers: map[string]string{}}
	t.Cleanup(func() {
		_, _ = io.WriteString(stdin, "quit\n")
		_ = stdin.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
		}
	})
	if !g.stdout.Scan() {
		t.Fatal("gateway fixture did not start")
	}
	var hello struct {
		Port          int    `json:"port"`
		AccountID     string `json:"account_id"`
		Installations map[string]struct {
			ID     string `json:"id"`
			Bearer string `json:"bearer"`
		} `json:"installations"`
	}
	assertNoErr(t, json.Unmarshal(g.stdout.Bytes(), &hello), "fixture hello")
	g.base, g.account = fmt.Sprintf("http://127.0.0.1:%d", hello.Port), hello.AccountID
	for name, i := range hello.Installations {
		g.ids[name], g.bearers[name] = i.ID, i.Bearer
	}
	return g
}

func (g *e2eGateway) command(line string) {
	g.t.Helper()
	_, err := io.WriteString(g.stdin, line+"\n")
	assertNoErr(g.t, err, line)
	if !g.stdout.Scan() || g.stdout.Text() != "ok" {
		g.t.Fatalf("fixture command %q failed", line)
	}
}

func (g *e2eGateway) post(who, action string, body any) (int, map[string]any) {
	g.t.Helper()
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", g.base+"/v1/handoff/"+action, bytes.NewReader(raw))
	assertNoErr(g.t, err, "request")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.bearers[who])
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	assertNoErr(g.t, err, action)
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// run executes the model's requests as device `who` and feeds the replies back (as app.sendHandoff + HandoffModel.Result).
func (g *e2eGateway) run(who string, r *hoRig, reqs []HandoffRequest) {
	g.t.Helper()
	for len(reqs) > 0 {
		q := reqs[0]
		reqs = reqs[1:]
		if q.Refresh {
			continue // a listing request: the subtests observe explicitly (as app.observeHandoffs would)
		}
		var status int
		var out map[string]any
		if q.IsOffer() {
			status, out = g.post(who, "offer", map[string]any{"account_id": q.AccountID, "targets": q.Targets, "slot": q.Slot,
				"caller_name": q.OfferName, "caller_number": q.OfferNumber})
		} else {
			status, out = g.post(who, q.Action.String(), map[string]any{"handoff_id": q.HandoffID})
		}
		rep := domain.HandoffReply{HandoffID: q.HandoffID}
		switch {
		case status == 200 || status == 201:
			rep.Status = domain.HandoffOK
			if id, ok := out["handoff_id"].(string); ok {
				rep.HandoffID = id
			}
			if slot, ok := out["slot"].(string); ok {
				rep.Slot = slot
			}
			if s, ok := out["state"].(string); ok {
				st, _ := domain.HandoffStateFromWire(s)
				rep.State = domain.Some(st)
			}
		case status == 409:
			rep.Status = domain.HandoffConflict
		case status == 400 || status == 403 || status == 404:
			rep.Status = domain.HandoffRejected
		default:
			rep.Status = domain.HandoffUnreachable
		}
		reqs = append(reqs, r.take(r.m.Result(r.rig.Store, HandoffResult{Seq: q.Seq, Reply: rep}))...)
	}
}

func (g *e2eGateway) device(v any) domain.HandoffDevice {
	m, _ := v.(map[string]any)
	s := func(k string) string { x, _ := m[k].(string); return x }
	return domain.HandoffDevice{InstallationID: s("installation_id"), Name: s("name"), Kind: s("kind")}
}

// observe fetches /v1/handoff/list as `who` and applies it (as app.observeHandoffs).
func (g *e2eGateway) observe(who string, r *hoRig) []domain.HandoffRecord {
	g.t.Helper()
	recs, reqs := g.observeOnly(who, r)
	g.run(who, r, reqs)
	return recs
}

// observeOnly fetches and applies the listing but leaves the model's requests to the caller.
func (g *e2eGateway) observeOnly(who string, r *hoRig) ([]domain.HandoffRecord, []HandoffRequest) {
	g.t.Helper()
	status, out := g.post(who, "list", map[string]any{})
	assertEq(g.t, status, 200, "list")
	var recs []domain.HandoffRecord
	items, _ := out["handoffs"].([]any)
	for _, it := range items {
		m := it.(map[string]any)
		st, ok := domain.HandoffStateFromWire(m["state"].(string))
		assertTrue(g.t, ok, "known state")
		rec := domain.HandoffRecord{ID: m["handoff_id"].(string), AccountID: m["account_id"].(string), State: st,
			From: g.device(m["from"]), CallerName: m["caller_name"].(string), CallerNumber: m["caller_number"].(string),
			ExpiresIn: uint64(m["expires_in"].(float64))}
		_, hasSlot := m["slot"]
		assertTrue(g.t, !hasSlot, "no slot in a listing")
		if m["role"] == "source" {
			rec.Role = domain.HandoffSourceRole
		} else {
			rec.Role = domain.HandoffTargetRole
		}
		if m["claimed_by"] != nil {
			rec.ClaimedBy = domain.Some(g.device(m["claimed_by"]))
		}
		recs = append(recs, rec)
	}
	reqs := r.take(r.m.Observe(r.rig.Store, recs, g.ids[who], func(h string) domain.Option[domain.UUID] {
		if h == g.account {
			return domain.Some(uuid(1))
		}
		return domain.None[domain.UUID]()
	}))
	return recs, reqs
}

// handoffRevision posts a real /v1/realtime/sync as `who`, with or without the X-Dringg-Realtime-Handoff header, and returns
// the answer's handoff_revision (absent: the gateway did not announce handoff).
func (g *e2eGateway) handoffRevision(who string, header bool) domain.Option[uint64] {
	g.t.Helper()
	body := []byte(`{"kind":"desktop","name":"Desktop ` + who + `","ready_accounts":[]}`)
	req, err := http.NewRequest("POST", g.base+"/v1/realtime/sync", bytes.NewReader(body))
	assertNoErr(g.t, err, "sync request")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+g.bearers[who])
	if header {
		req.Header.Set("X-Dringg-Realtime-Handoff", "1")
	}
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	assertNoErr(g.t, err, "sync")
	defer resp.Body.Close()
	assertEq(g.t, resp.StatusCode, 200, "sync")
	var out map[string]any
	assertNoErr(g.t, json.NewDecoder(resp.Body).Decode(&out), "sync body")
	if v, ok := out["handoff_revision"].(float64); ok {
		return domain.Some(uint64(v))
	}
	return domain.None[uint64]()
}

// rigFor is a device on the gateway's account: its inputs carry the real ids, the support the real sync announces and the
// real /v1/handoff/peers answer (just fetched: fresh).
func (g *e2eGateway) rigFor(who string) *hoRig {
	g.t.Helper()
	r := newHoRig(g.t)
	r.in.InstallationID = g.ids[who]
	r.in.Links = map[domain.UUID]string{uuid(1): g.account}
	assertTrue(g.t, g.handoffRevision(who, false).IsNone(), "no handoff_revision without the header")
	r.in.Supported = g.handoffRevision(who, true).IsSome()
	assertTrue(g.t, r.in.Supported, "the gateway announces handoff to the header")
	r.in.PeersFresh = map[string]bool{g.account: true}
	status, out := g.post(who, "peers", map[string]any{"account_id": g.account})
	assertEq(g.t, status, 200, "peers")
	var peers []HandoffPeer
	for _, d := range out["devices"].([]any) {
		m := d.(map[string]any)
		peers = append(peers, HandoffPeer{Device: g.device(m), Online: m["online"].(bool)})
	}
	r.in.Peers = map[string][]HandoffPeer{g.account: peers}
	return r
}

// park begins a handoff of call 1 on the source to `targets` and reports the park transfer SUCCEEDED; the offer goes to the
// real gateway.
func (g *e2eGateway) park(src *hoRig, targets ...string) {
	g.t.Helper()
	src.call(1, domain.CallActive)
	var ids []string
	for _, n := range targets {
		ids = append(ids, g.ids[n])
	}
	assertNoErr(g.t, src.m.Begin(src.rig.Store, 1, ids, src.in), "begin")
	assertTrue(g.t, contains(src.rig.Engine.Calls(), "transfer:1:8705"), "parked with the template")
	src.transfer(1, domain.TransferSucceeded)
	src.call(1, domain.CallEnded)
	g.run("source", src, src.reconcile())
	assertEq(g.t, src.source().Phase, SourceOffering, "offered at the real gateway")
	assertTrue(g.t, strings.HasPrefix(src.source().HandoffID, "hof_"), "a real handoff id")
}

func TestHandoffEndToEndAgainstTheRealGateway(t *testing.T) {
	g := startE2EGateway(t)
	g.command("sync") // every device online
	t.Run("happy path", func(t *testing.T) {
		g.t = t
		src, dst := g.rigFor("source"), g.rigFor("target")
		// a device outside the peers is refused before parking
		src.call(1, domain.CallActive)
		err := src.m.Begin(src.rig.Store, 1, []string{"ins_" + strings.Repeat("9", 32)}, src.in)
		assertEq(t, err, error(RefuseInvalidTargets), "not a peer: refused")
		assertTrue(t, !contains(src.rig.Engine.Calls(), "transfer:1:8705"), "nothing parked")
		before := g.handoffRevision("target", true)
		g.park(src, "target")
		assertTrue(t, g.handoffRevision("target", true) != before, "the target's handoff_revision moved with the offer")
		still := g.handoffRevision("other", true)
		g.observe("target", dst)
		in := dst.incoming()
		assertEq(t, in.Phase, TargetIncoming, "rings on the target")
		assertEq(t, in.From.InstallationID, g.ids["source"], "from the source")
		assertEq(t, in.CallerName, "Alice Martin", "caller name through the gateway")
		reqs, err := dst.m.Accept(dst.rig.Store, in.ID, dst.in)
		assertNoErr(t, err, "accept")
		g.run("target", dst, dst.take(reqs))
		assertEq(t, dst.incoming().Phase, TargetConnecting, "won the claim")
		assertTrue(t, contains(dst.rig.Engine.Calls(), fmt.Sprintf("makeCall:%d:705", dst.account)), "dials the slot the gateway returned")
		g.observe("source", src)
		assertEq(t, src.source().Phase, SourceClaimed, "source sees the claim")
		assertEq(t, src.source().ClaimedBy.Unwrap().InstallationID, g.ids["target"], "claimed by the target")
		id := dst.incoming().Call.Unwrap()
		dst.call(id, domain.CallActive)
		g.run("target", dst, dst.reconcile())
		assertEq(t, dst.incoming().Phase, TargetConnecting, "complete waits until the call stayed ACTIVE 2 s")
		dst.rig.Clock.AdvanceSecs(2)
		g.run("target", dst, dst.reconcile())
		assertEq(t, dst.incoming().Phase, TargetConnected, "connected")
		g.observe("source", src)
		assertEq(t, src.source().Phase, SourceTaken, "moved to the target")
		assertEq(t, g.handoffRevision("other", true), still, "a device outside the handoff keeps its handoff_revision")
		assertTrue(t, !contains(src.rig.Engine.Calls(), "makeCall"), "the source never retrieves")
		g.command("advance 11") // the finished handoff leaves the listing
	})
	t.Run("nobody answers", func(t *testing.T) {
		g.t = t
		g.command("sync")
		src, dst := g.rigFor("source"), g.rigFor("target")
		g.park(src, "target", "other")
		g.observe("target", dst)
		assertEq(t, dst.incoming().Phase, TargetIncoming, "rings")
		g.command("advance 19")
		g.observe("source", src)
		assertEq(t, src.source().Phase, SourceOffering, "still offered at 19 s")
		g.command("advance 1") // the offer's 20 s
		g.observe("source", src)
		assertEq(t, src.source().Phase, SourceRetrieving, "retrieves")
		assertEq(t, src.source().Retrieve, RetrieveExpired, "because it expired")
		assertTrue(t, contains(src.rig.Engine.Calls(), fmt.Sprintf("makeCall:%d:705", src.account)), "the source calls the slot")
		g.observe("target", dst)
		assertEq(t, dst.incoming().Lost, LostExpired, "the target stops ringing: expired")
		_, err := dst.m.Accept(dst.rig.Store, dst.incoming().ID, dst.in)
		assertTrue(t, err != nil, "an expired offer cannot be accepted")
		// a late claim (the target's listing was stale) is refused by the real gateway and never dials
		dst2 := g.rigFor("other")
		status, _ := g.post("other", "claim", map[string]any{"handoff_id": src.source().HandoffID})
		assertEq(t, status, 409, "late claim refused")
		assertTrue(t, !contains(dst2.rig.Engine.Calls(), "makeCall"), "never dials")
		g.command("advance 11")
	})
	// R3: the offer reached the gateway but its reply was lost. The source lists, withdraws its live offer, then retrieves;
	// the target never rings once the cancel landed, and a late claim is refused.
	t.Run("lost offer reply", func(t *testing.T) {
		g.t = t
		g.command("sync")
		src, dst := g.rigFor("source"), g.rigFor("target")
		g.lostOffer(src)
		g.observe("source", src) // adopts the live record and cancels it at the gateway
		assertEq(t, src.source().Phase, SourceRetrieving, "retrieves after withdrawing")
		assertEq(t, src.source().Retrieve, RetrieveOfferFailed, "because the offer failed")
		recs := g.observe("target", dst)
		assertEq(t, len(recs), 1, "the target lists the handoff")
		assertEq(t, recs[0].State, domain.HandoffCancelled, "withdrawn at the gateway")
		assertEq(t, len(dst.m.Snapshot().Incoming), 0, "never rings")
		status, _ := g.post("target", "claim", map[string]any{"handoff_id": recs[0].ID})
		assertEq(t, status, 409, "a late claim is refused")
		g.command("advance 11")
	})
	// R3: the reply was lost and a target claims between the source's listing and its cancel: the cancel gets 409 and the
	// source follows the claimed path instead of dialing the slot.
	t.Run("lost offer reply, claimed before the cancel", func(t *testing.T) {
		g.t = t
		g.command("sync")
		src, dst := g.rigFor("source"), g.rigFor("target")
		g.lostOffer(src)
		_, reqs := g.observeOnly("source", src)
		assertEq(t, len(reqs), 1, "one cancel")
		assertEq(t, reqs[0].Action, domain.HandoffCancel, "the cancel")
		g.observe("target", dst)
		claim, err := dst.m.Accept(dst.rig.Store, dst.incoming().ID, dst.in)
		assertNoErr(t, err, "accept")
		g.run("target", dst, dst.take(claim)) // wins the claim and dials
		g.run("source", src, reqs)            // the cancel: 409
		assertTrue(t, src.source().Phase == SourceOffering || src.source().Phase == SourceClaimed, "not retrieving")
		g.observe("source", src)
		assertEq(t, src.source().Phase, SourceClaimed, "follows the claim")
		assertTrue(t, !contains(src.rig.Engine.Calls(), "makeCall"), "the source never dials the slot")
		g.command("advance 13") // the claim deadline passes without complete: failed at the gateway
		g.observe("source", src)
		g.command("advance 11")
	})
}

// lostOffer parks call 1 on the source, posts its offer to the gateway (201) and reports the reply as lost.
func (g *e2eGateway) lostOffer(src *hoRig) HandoffRequest {
	g.t.Helper()
	src.call(1, domain.CallActive)
	assertNoErr(g.t, src.m.Begin(src.rig.Store, 1, []string{g.ids["target"]}, src.in), "begin")
	src.transfer(1, domain.TransferSucceeded)
	src.call(1, domain.CallEnded)
	offer := src.only(src.reconcile(), "offer")
	status, _ := g.post("source", "offer", map[string]any{"account_id": offer.AccountID, "targets": offer.Targets, "slot": offer.Slot,
		"caller_name": offer.OfferName, "caller_number": offer.OfferNumber})
	assertEq(g.t, status, 201, "the gateway committed the offer")
	reqs := src.reply(offer, domain.HandoffReply{Status: domain.HandoffUnreachable}) // ...but the reply never arrived
	assertEq(g.t, src.source().Phase, SourceOffering, "unsure: not retrieving yet")
	assertTrue(g.t, len(reqs) == 1 && reqs[0].Refresh, "asks for the listing first")
	return offer
}
