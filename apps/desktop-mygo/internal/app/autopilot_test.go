package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/engine"
)

// statsEngine gives the fake engine RTP counters (the plain fake returns zeros).
type statsEngine struct{ *appengine.FakeEngine }

func (s statsEngine) Statistics(domain.CallID) (domain.CallStatistics, error) {
	return domain.CallStatistics{RxPackets: 120, TxPackets: 118}, nil
}

var fastTiming = AutopilotTiming{Engine: 2 * time.Second, Registered: 400 * time.Millisecond, Active: 400 * time.Millisecond,
	RTPSample: 10 * time.Millisecond, Ended: time.Second, Deleted: time.Second, Poll: 5 * time.Millisecond, Step: 5 * time.Second}

// The step runner against the fake engine: add account, wait registered, dial, wait active+media+SRTP, RTP, DTMF,
// hold/resume, hang up, history, clean up. The "server" is the test: it answers the engine's calls with events. Nothing
// here uses DRINGG_IT_SERVER or a network.
func TestAutopilotStepRunner(t *testing.T) {
	const pw = "ap-distinctive-PW-31337"
	base := goroutineBaseline()
	h := newHarness(t)
	h.deps.Engine = func(o engine.Options) (EngineBundle, error) {
		return EngineBundle{Client: statsEngine{h.fe}, Pump: h.pump}, nil
	}
	c := h.up("--no-os-integration")
	h.waitRunning()
	// the user's own account, saved before the run: it must survive the run (the cleanup deletes only the run's account)
	mine := h.saveAccount("my-own-account")

	// the scripted peer: the run's account is the second one the engine is given (engine id 2)
	go func() {
		for len(h.fe.AddedConfigs()) < 2 {
			time.Sleep(2 * time.Millisecond)
		}
		h.fe.SetEventsBeforeMakeCallReturns([]domain.Event{
			domain.NewCallStateEvent(10, 2, domain.CallActive, domain.DirectionOutgoing, "sip:100@pbx", 200, ""),
			domain.NewCallMediaEvent(10, domain.MediaActive, true, "opus"),
		})
		h.pump.emit(domain.NewRegistrationEvent(2, domain.RegistrationRegistered, 200, "OK"))
		// the hang-up ends the call
		for {
			for _, s := range h.fe.Calls() {
				if strings.HasPrefix(s, "hangUp") {
					h.pump.emit(domain.NewCallStateEvent(10, 2, domain.CallEnded, domain.DirectionOutgoing, "sip:100@pbx", 200, ""))
					return
				}
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()

	var log syncBuf
	script := AutopilotScript{User: "1003", Server: "pbx.invalid", Password: domain.NewSecret(pw), Destination: "100"}
	// a goroutine that is NOT the UI goroutine, as in the real run
	res := make(chan bool, 1)
	go func() {
		res <- RunCoreAutopilotWith(c, script, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }, fastTiming)
	}()
	select {
	case ok := <-res:
		if !ok {
			t.Fatalf("the autopilot failed:\n%s", log.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("the autopilot did not finish:\n%s", log.String())
	}
	out := log.String()
	for _, want := range []string{"start Script{", "registered=true", "active+media+srtp=true", "rtp rx=120 tx=118", "note: DTMF ok", "note: hold ok", "note: resume ok", "ended=true", "account deleted=true"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, pw) {
		t.Errorf("the password is in the log:\n%s", out)
	}
	// the password reached the engine only (the first entry is the user's own account)
	if p := h.fe.Passwords(); len(p) != 2 || p[1].UnwrapOr(domain.Secret{}).Reveal() != pw {
		t.Error("the password did not reach the engine")
	}
	if ps := c.Snapshot().State.Profiles; len(ps) != 1 || ps[0].ID() != mine {
		t.Errorf("the run must delete only its own account; profiles left: %d", len(ps))
	}
	// the order of the engine calls is the script's
	var kinds []string
	for _, s := range h.fe.Calls() {
		kinds = append(kinds, strings.SplitN(s, ":", 2)[0])
	}
	assertOrder(t, kinds, "addAccount", "makeCall", "dtmf", "hold", "hold", "hangUp", "removeAccount")
	if c.UIViolations() != 0 {
		t.Error("blocking call on the UI goroutine")
	}
	h.quit()
	h.ui.close()
	leakCheck(t, base)
}

// A run that fails half-way deletes ONLY the account it created and reports failure (exit code 1 in the real run): the
// user's own accounts stay.
func TestAutopilotFailureCleansUp(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	mine := h.saveAccount("my-own-account")
	var log syncBuf
	script := AutopilotScript{User: "1003", Server: "pbx.invalid", Password: domain.NewSecret("x"), Destination: "100"}
	ok := RunCoreAutopilotWith(c, script, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }, fastTiming) // nobody registers
	if ok {
		t.Fatal("a run without registration succeeded")
	}
	ps := c.Snapshot().State.Profiles
	if !strings.Contains(log.String(), "the account did not register") || len(ps) != 1 || ps[0].ID() != mine {
		t.Errorf("log:\n%s\nprofiles %d", log.String(), len(ps))
	}
	if rows := h.fe.Saved(); len(rows) != 1 || rows[0].UUID != domain.Some(mine) {
		t.Errorf("the database rows after the run: %d", len(rows))
	}
	h.quit()
}

// A run that fails with a call up hangs it up before it cleans up.
func TestAutopilotFailureHangsUpTheCallFirst(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	mine := h.saveAccount("my-own-account")
	go func() {
		for len(h.fe.AddedConfigs()) < 2 {
			time.Sleep(2 * time.Millisecond)
		}
		// the call comes up, but without media and SRTP: the run fails with a live call
		h.fe.SetEventsBeforeMakeCallReturns([]domain.Event{domain.NewCallStateEvent(10, 2, domain.CallActive, domain.DirectionOutgoing, "sip:100@pbx", 200, "")})
		h.pump.emit(domain.NewRegistrationEvent(2, domain.RegistrationRegistered, 200, "OK"))
		for {
			for _, s := range h.fe.Calls() {
				if strings.HasPrefix(s, "hangUp") {
					h.pump.emit(domain.NewCallStateEvent(10, 2, domain.CallEnded, domain.DirectionOutgoing, "sip:100@pbx", 200, ""))
					return
				}
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	var log syncBuf
	script := AutopilotScript{User: "1003", Server: "pbx.invalid", Password: domain.NewSecret("x"), Destination: "100"}
	if RunCoreAutopilotWith(c, script, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }, fastTiming) {
		t.Fatal("the run succeeded")
	}
	var kinds []string
	for _, s := range h.fe.Calls() {
		kinds = append(kinds, strings.SplitN(s, ":", 2)[0])
	}
	assertOrder(t, kinds, "makeCall", "hangUp", "removeAccount")
	if ps := c.Snapshot().State.Profiles; len(ps) != 1 || ps[0].ID() != mine || len(c.Snapshot().State.LiveCalls()) != 0 {
		t.Errorf("profiles %d, live calls %d\n%s", len(ps), len(c.Snapshot().State.LiveCalls()), log.String())
	}
	h.quit()
}

// Started through the options (--autopilot), a failing run ends with exit code 1 through the normal quit, and the log
// lines carry the autopilot prefix and never the password.
func TestAutopilotThroughStartExitsWithOne(t *testing.T) {
	h := newHarness(t)
	h.deps.AutopilotTiming = fastTiming
	env := h.deps.Env
	// the injected lookup only: nothing is set in the process environment
	h.deps.Env = func(k string) (string, bool) {
		switch k {
		case EnvAutopilotServer:
			return "pbx.invalid", true
		case EnvAutopilotPassword:
			return "start-distinct-PW", true
		}
		return env(k)
	}
	c := h.up("--autopilot", "100")
	select {
	case <-c.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the autopilot did not end the run")
	}
	if c.ExitCode() != ExitFailed {
		t.Errorf("exit code %d", c.ExitCode())
	}
	out := h.stderr.String()
	if !strings.Contains(out, "autopilot] start Script{") || !strings.Contains(out, "AUTOPILOT done ok=false; quitting") || strings.Contains(out, "start-distinct-PW") {
		t.Errorf("log:\n%s", out)
	}
	// implied options
	if o := c.Options(); !o.NullAudio || !o.NoOSIntegration {
		t.Errorf("%+v", o)
	}
}
