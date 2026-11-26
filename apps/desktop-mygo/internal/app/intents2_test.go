package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
)

// The named intents that only change the state: DismissCall, DismissTransferMessage, DismissError and ClearMissedCalls run on
// the call lane and never reach the engine.
func TestStateOnlyIntentsNeverReachTheEngine(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("alice")
	h.active(61, acc)
	h.pump.emit(domain.NewCallStateEvent(61, acc, domain.CallEnded, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, ""))
	waitFor(t, "the call to end", 5*time.Second, func() bool { return c.Snapshot().State.Calls[61].IsEnded() })

	// DismissCall removes an ended call
	if !c.DismissCall(61) {
		t.Fatal("the call lane refused")
	}
	waitFor(t, "the call to be dismissed", 5*time.Second, func() bool { _, ok := c.Snapshot().State.Calls[61]; return !ok })
	// the global error banner
	profile := h.saveAccount("carol")
	h.fe.FailNext("setRegistered", domain.NewEngineError(domain.ErrNotFound, "gone"), 1)
	c.RetryRegistration(profile, nil)
	waitFor(t, "the error", 5*time.Second, func() bool { return c.Snapshot().State.LastError.IsSome() })
	before := len(h.fe.Calls()) // the retry has run: what follows must not reach the engine
	c.DismissError()
	waitFor(t, "the error to go", 5*time.Second, func() bool { return c.Snapshot().State.LastError.IsNone() })
	// the transfer message and the missed calls are no-ops on a clean state but must run and publish nothing odd
	c.DismissTransferMessage(61)
	c.ClearMissedCalls()
	if _, err := WaitCall(c, 5*time.Second, func(*CallEnv) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err) // the lane drained: FIFO, so the four jobs above ran
	}
	if n := len(h.fe.Calls()); n != before {
		t.Errorf("the engine was reached after the retry: %v", h.fe.Calls()[before:])
	}
	h.quit()
}

// RetryRegistration is the Rust "Try again": the engine is asked to register, the saved Enabled flag is untouched; an unknown
// account is a silent no-op.
func TestRetryRegistration(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	profile := h.saveAccount("alice")
	waitFor(t, "the profile", 5*time.Second, func() bool { return len(c.Snapshot().State.Profiles) == 1 })
	enabled := c.Snapshot().State.Profiles[0].Settings.Enabled
	eid, _ := c.Snapshot().State.Profiles[0].EngineID.Get()
	n := len(h.fe.Calls())

	ch := make(chan error, 1)
	c.RetryRegistration(profile, func(err error) { ch <- err })
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	got := h.fe.Calls()[n:]
	if len(got) != 1 || !strings.HasPrefix(got[0], "setRegistered:") || !strings.HasSuffix(got[0], ":true") || !strings.Contains(got[0], ":"+strconv.Itoa(int(eid))+":") {
		t.Errorf("engine calls %v", got)
	}
	if c.Snapshot().State.Profiles[0].Settings.Enabled != enabled {
		t.Error("the saved Enabled flag was rewritten")
	}
	// an unknown account: nothing reaches the engine and no error
	n = len(h.fe.Calls())
	var unknown domain.UUID
	c.RetryRegistration(unknown, func(err error) { ch <- err })
	if err := <-ch; err != nil || len(h.fe.Calls()) != n {
		t.Errorf("unknown: %v %v", err, h.fe.Calls()[n:])
	}
	// an engine failure comes back and is shown in the banner (the store does that)
	h.fe.FailNext("setRegistered", domain.NewEngineError(domain.ErrNotFound, "gone"), 1)
	c.RetryRegistration(profile, func(err error) { ch <- err })
	if err := <-ch; err == nil {
		t.Error("the failure was swallowed")
	}
	if c.Snapshot().State.LastError.IsNone() {
		t.Error("no banner")
	}
	h.quit()
}

// Snapshot.Now is the store's clock; Snapshot.Consultation follows the supervised transfer, published by the call lane.
func TestSnapshotNowAndConsultation(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	if now, clk := c.Snapshot().Now, c.Store().Clock().Now(); now == 0 || now > clk || clk-now > 5000 {
		t.Errorf("Now %v, clock %v", now, c.Store().Clock().Now())
	}
	acc := h.registered("alice")
	h.active(71, acc)
	if c.Snapshot().Consultation.IsSome() {
		t.Fatal("a consultation without a transfer")
	}
	got := make(chan error, 1)
	c.SupervisedBegin(71, "1002", func(_ domain.Option[intents.Consultation], err error) { got <- err })
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the consultation in the snapshot", 5*time.Second, func() bool { return c.Snapshot().Consultation.IsSome() })
	cs, _ := c.Snapshot().Consultation.Get()
	if cs.Source != 71 || cs.Destination != "1002" {
		t.Errorf("%+v", cs)
	}
	// the cancel clears it
	c.SupervisedCancel(71, func(_ domain.Option[intents.Consultation], err error) { got <- err })
	<-got
	waitFor(t, "the consultation to go", 5*time.Second, func() bool { return c.Snapshot().Consultation.IsNone() })
	h.quit()
}

// While a call duration is displayed the publication is rebuilt every second (the tick), so Snapshot.Now moves with the clock
// and the views never read a frozen time.
func TestSnapshotNowFollowsTheTick(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	h.active(72, h.registered("alice"))
	s0 := c.Snapshot()
	if !s0.Ticking {
		t.Fatal("a live call does not tick")
	}
	waitFor(t, "a newer publication with a later Now", 4*time.Second, func() bool {
		s := c.Snapshot()
		return s.Revision > s0.Revision && s.Now > s0.Now
	})
	h.quit()
}
