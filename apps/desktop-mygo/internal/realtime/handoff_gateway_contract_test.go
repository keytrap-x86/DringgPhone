package realtime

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
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// Contract check (2026-12-01): the strict decoders of this package accept what the REAL gateway code answers (field names,
// types, nullability), for every state a listing can show. The gateway runs on 127.0.0.1 with a temporary database
// (infrastructure/hosted-push-gateway/tests/handoff_e2e_fixture.py). Opt-in: DRINGG_GATEWAY_PYTHON names a Python 3.13 with
// the gateway's requirements.
func TestHandoffDecodersAcceptTheRealGatewayAnswers(t *testing.T) {
	python := os.Getenv("DRINGG_GATEWAY_PYTHON")
	if python == "" {
		t.Skip("set DRINGG_GATEWAY_PYTHON to run the gateway contract check")
	}
	dir, err := filepath.Abs("../../../../infrastructure/hosted-push-gateway")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(python, "-I", "tests/handoff_e2e_fixture.py")
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	stdin, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = io.WriteString(stdin, "quit\n")
		_ = stdin.Close()
		_ = cmd.Wait()
	}()
	lines := bufio.NewScanner(out)
	if !lines.Scan() {
		t.Fatal("fixture did not start")
	}
	var hello struct {
		Port          int                                    `json:"port"`
		AccountID     string                                 `json:"account_id"`
		Installations map[string]struct{ ID, Bearer string } `json:"installations"`
	}
	if err := json.Unmarshal(lines.Bytes(), &hello); err != nil {
		t.Fatal(err)
	}
	command := func(s string) {
		_, _ = io.WriteString(stdin, s+"\n")
		if !lines.Scan() || lines.Text() != "ok" {
			t.Fatalf("fixture %q", s)
		}
	}
	post := func(who, action, body string) (int, []byte) {
		req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/v1/handoff/%s", hello.Port, action), bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+hello.Installations[who].Bearer)
		resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	list := func(who string) []domain.HandoffRecord {
		t.Helper()
		status, body := post(who, "list", "{}")
		recs, err := decodeHandoffList(body)
		if status != 200 || err != nil {
			t.Fatalf("list as %s: %d %v", who, status, err)
		}
		return recs
	}
	command("sync")
	status, body := post("source", "peers", `{"account_id":"`+hello.AccountID+`"}`)
	peers, err := decodeHandoffPeers(body)
	if status != 200 || err != nil || len(peers) != 2 || !peers[0].Online {
		t.Fatalf("peers: %d %v %+v", status, err, peers)
	}
	offer := newWriter().str("account_id", hello.AccountID).raw("targets", stringList([]string{hello.Installations["target"].ID})).
		str("slot", "705").str("caller_name", boundedText("Alice Martin", 128)).str("caller_number", "0612345678").bytes()
	status, body = post("source", "offer", string(offer))
	var offered struct {
		HandoffID string `json:"handoff_id"`
	}
	_ = json.Unmarshal(body, &offered)
	if status != 201 || !opaque(offered.HandoffID, "hof_") {
		t.Fatalf("offer: %d %s", status, body)
	}
	id := `{"handoff_id":"` + offered.HandoffID + `"}`
	check := func(want domain.HandoffState, claimed bool) {
		t.Helper()
		for _, who := range []string{"source", "target"} {
			recs := list(who)
			if len(recs) != 1 || recs[0].State != want || recs[0].ClaimedBy.IsSome() != claimed || recs[0].CallerName != "Alice Martin" {
				t.Fatalf("%s sees %v", who, recs)
			}
		}
		if recs := list("other"); len(recs) != 0 {
			t.Fatalf("a non-target member sees %v", recs)
		}
	}
	check(domain.HandoffOffered, false)
	status, body = post("target", "claim", id)
	var claim struct{ Slot string }
	_ = json.Unmarshal(body, &claim)
	if status != 200 || claim.Slot != "705" {
		t.Fatalf("claim: %d %s", status, body)
	}
	check(domain.HandoffClaimed, true)
	if status, body = post("target", "complete", id); status != 200 || string(body) != `{"state": "completed"}` && string(body) != `{"state":"completed"}` {
		t.Fatalf("complete: %d %s", status, body)
	}
	check(domain.HandoffCompleted, true)
	command("advance 11")
	if recs := list("source"); len(recs) != 0 {
		t.Fatalf("still listed: %v", recs)
	}
}

// D4 (fixed): one record that fails the strict checks (here a C1 control character in the caller name, sent by another client)
// is dropped alone; the other records of the listing, this device's own source handoff among them, are kept.
func TestOneInvalidRecordDoesNotHideTheListing(t *testing.T) {
	good := handoffJSON(map[string]string{"role": `"source"`, "handoff_id": `"hof_` + hex32('6') + `"`})
	poisoned := handoffJSON(map[string]string{"caller_name": `"Zed\u0085Caller"`})
	other := handoffJSON(map[string]string{"handoff_id": `"hof_` + hex32('7') + `"`})
	recs, dropped, err := decodeHandoffListCounted([]byte(`{"handoffs":[` + good + `,` + poisoned + `,` + other + `]}`))
	if err != nil || dropped != 1 || len(recs) != 2 || recs[0].ID != "hof_"+hex32('6') || recs[1].ID != "hof_"+hex32('7') {
		t.Fatalf("valid, invalid, valid: %v dropped %d err %v", recs, dropped, err)
	}
}

// The shared contract fixture (infrastructure/hosted-push-gateway/tests/handoff_contract.json, generated from the gateway
// code): every answer this client reads decodes. Sync exchanges: with the X-Dringg-Realtime-Handoff header the answer carries
// handoff_revision, without it the answer has none, and the strict sync decoder accepts both. Other actions' answers are
// checked by the list and peers decoders; the rest (offer, claim ...) are covered by TestHandoffRequests.
func TestHandoffContractFixtureDecodes(t *testing.T) {
	raw, err := os.ReadFile("../../../../infrastructure/hosted-push-gateway/tests/handoff_contract.json")
	if err != nil {
		t.Skip("no contract fixture in this tree")
	}
	var fixture struct {
		Exchanges []struct {
			Label, Action, Response string
			Status                  int
			Headers                 map[string]string
		}
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	syncs := 0
	for _, e := range fixture.Exchanges {
		if e.Status != 200 {
			continue
		}
		switch e.Action {
		case "sync":
			syncs++
			o, err := decodeObservation([]byte(e.Response))
			if err != nil {
				t.Fatalf("%s: %v", e.Label, err)
			}
			if with := e.Headers["X-Dringg-Realtime-Handoff"] == "1"; o.HandoffRevision.IsSome() != with {
				t.Fatalf("%s: handoff_revision present %t, header %t", e.Label, o.HandoffRevision.IsSome(), with)
			}
		case "list":
			if _, dropped, err := decodeHandoffListCounted([]byte(e.Response)); err != nil || dropped != 0 {
				t.Fatalf("%s: dropped %d err %v", e.Label, dropped, err)
			}
		case "peers":
			if _, dropped, err := decodeHandoffPeersCounted([]byte(e.Response)); err != nil || dropped != 0 {
				t.Fatalf("%s: dropped %d err %v", e.Label, dropped, err)
			}
		}
	}
	if syncs != 2 {
		t.Fatalf("%d sync exchanges, want the two (with and without the header)", syncs)
	}
	// a sync answer with any other unknown field is still refused
	if _, err := decodeObservation([]byte(`{"revision":1,"lease_seconds":3,"accounts":[],"devices":[],"handoff_revision":1,"x":1}`)); err == nil {
		t.Fatal("an unknown sync field was accepted")
	}
}
