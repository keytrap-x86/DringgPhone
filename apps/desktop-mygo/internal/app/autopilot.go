package app

import (
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// AutopilotTiming holds the fixed waits of the scripted run (Rust `autopilot.rs`: engine 5 s, registration 6 s,
// media + SRTP 6 s, RTP sample 1.2 s, hang-up 4 s, account deletion 3 s, polling 40 ms). Tests shrink them.
type AutopilotTiming struct {
	Engine, Registered, Active, RTPSample, Ended, Deleted, Poll, Step time.Duration
}

// DefaultAutopilotTiming is the Rust timing.
var DefaultAutopilotTiming = AutopilotTiming{
	Engine: 5 * time.Second, Registered: 6 * time.Second, Active: 6 * time.Second, RTPSample: 1200 * time.Millisecond,
	Ended: 4 * time.Second, Deleted: 3 * time.Second, Poll: 40 * time.Millisecond, Step: 15 * time.Second,
}

// RunAutopilot is the scripted live run (`--autopilot <destination>`), against the core API and NO window. It runs on its
// own goroutine (it waits), NEVER from the UI goroutine. It needs DRINGG_IT_SERVER (a real SIP server): nothing in the
// repository's tests runs it against one; the unit tests drive it with the fake engine.
//
//	wait the engine Running -> add the account (SRTP mandatory, insecure-signalling opt-in, the password reaches the engine
//	and the credential store only) -> wait registered -> dial -> wait Active + media + SRTP -> RTP counters both ways ->
//	DTMF -> hold and resume -> hang up -> wait ended -> check the history -> delete the account (database row and
//	credential item) -> done.
//
// Pass criteria (as Rust): RTP packets both ways > 0, the call ended, the account deleted. The DTMF, hold/resume and history
// steps are reported ("note") but do not decide the result: a PBX may not echo tones or keep a hold. UI PROBES (clicking
// the real widgets: add-account, open-settings, field-*, srtp-*, form-save, dial-field, call, hang-up, account-delete-*,
// confirm-delete) belong to the screens lot. On a failure (and on success) the script hangs up its call and deletes ONLY the account it created
// (its uuid is tracked): the user's other accounts are never touched. The run also refuses to start unless DRINGG_DATA_DIR
// names an isolated folder (Parse, exit code 2).
func RunAutopilot(c *Core, s AutopilotScript, log func(format string, a ...any)) bool {
	return RunAutopilotWith(c, s, log, DefaultAutopilotTiming)
}

// RunAutopilotWith is RunAutopilot with explicit waits.
func RunAutopilotWith(c *Core, s AutopilotScript, log func(format string, a ...any), t AutopilotTiming) bool {
	log("start %v", s) // AutopilotScript.Format never prints the password
	until := func(max time.Duration, pred func(*state.AppState) bool) bool {
		deadline := time.Now().Add(max)
		for {
			if pred(c.store.State()) {
				return true
			}
			if time.Now().After(deadline) || c.quitting.Load() {
				return false
			}
			time.Sleep(t.Poll)
		}
	}
	// created is the account this run saved (the only one it may delete); call is the call it placed, 0 before
	created := domain.None[domain.UUID]()
	var call domain.CallID
	placed := false
	fail := func(why string) bool {
		log("%s", why)
		if placed {
			// a live call must not be left behind: hang up first (bounded), then clean up
			_, _ = WaitCall(c, t.Step, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.HangUp(call) })
			until(t.Ended, func(st *state.AppState) bool { return len(st.LiveCalls()) == 0 })
		}
		c.autopilotCleanup(created, log)
		return false
	}

	if !until(t.Engine, func(st *state.AppState) bool { return st.Engine == state.EngineRunningStatus() }) {
		return fail("engine did not start")
	}
	id := c.deps.IDs.NewUUID()
	created = domain.Some(id) // set before the save: a save that fails half-way may have left a row
	settings := domain.NewStoredAccount(id, s.User, s.Server)
	settings.Srtp = domain.StoredSrtpMandatory
	settings.SrtpAllowInsecureSignaling = true
	log("add account %s@%s (SRTP mandatory, insecure signalling opted in, password <redacted>)", s.User, s.Server)
	if _, err := Wait(c, t.Step, func(e *Env) (struct{}, error) {
		return struct{}{}, e.Store.SaveAccount(settings, domain.Some(s.Password))
	}); err != nil {
		return fail("saving the account failed: " + err.Error())
	}
	registered := until(t.Registered, func(st *state.AppState) bool { return len(st.DialableProfiles()) > 0 })
	pill := ""
	if st := c.store.State(); len(st.Profiles) > 0 {
		if as := present.AccountStatuses(c.locz, st); len(as) > 0 {
			pill = as[0].Pill.Text
		}
	}
	log("registered=%t pill=%q", registered, pill)
	if !registered {
		return fail("the account did not register")
	}

	call, err := WaitCall(c, t.Step, func(e *CallEnv) (domain.CallID, error) {
		return c.placeCall(e, s.Destination, domain.Some(id))
	})
	if err != nil {
		return fail("placing the call failed: " + err.Error())
	}
	placed = true
	active := until(t.Active, func(st *state.AppState) bool {
		for _, ci := range st.Calls {
			if ci.State == domain.CallActive && ci.Media == domain.MediaActive && ci.SrtpActive {
				return true
			}
		}
		return false
	})
	log("active+media+srtp=%t", active)
	if !active {
		return fail("the call did not become active with media and SRTP")
	}
	time.Sleep(t.RTPSample)
	stats, _ := WaitCall(c, t.Step, func(e *CallEnv) (domain.Option[domain.CallStatistics], error) { return e.Store.Statistics(call), nil })
	rtpOK := false
	if cs, ok := stats.Get(); ok {
		rtpOK = cs.RxPackets > 0 && cs.TxPackets > 0
		log("rtp rx=%d tx=%d", cs.RxPackets, cs.TxPackets)
	} else {
		log("rtp counters unavailable")
	}

	// UI-independent extras of the scenario (reported, not decisive)
	note := func(step string, err error) {
		if err != nil {
			log("note: %s failed: %v", step, err)
		} else {
			log("note: %s ok", step)
		}
	}
	_, err = WaitCall(c, t.Step, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.SendDTMF("1") })
	note("DTMF", err)
	_, err = WaitCall(c, t.Step, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.ToggleHold(call) })
	note("hold", err)
	if err == nil {
		_, err = WaitCall(c, t.Step, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.ToggleHold(call) })
		note("resume", err)
	}

	if _, err := WaitCall(c, t.Step, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.HangUp(call) }); err != nil {
		log("hang up failed: %v", err)
	}
	ended := until(t.Ended, func(st *state.AppState) bool { return len(st.LiveCalls()) == 0 })
	log("ended=%t", ended)

	total, _ := Wait(c, t.Step, func(e *Env) (int, error) { e.History.Reload(e.Store); return e.History.Total(), nil })
	log("note: history has %d entries", total)

	placed = false // hung up (or it ended): nothing left to hang up
	cleaned := c.autopilotCleanup(created, log)
	return rtpOK && ended && cleaned
}

// autopilotCleanup deletes the account this run created (and ONLY that one) through the store (the same code path as the
// Delete button): the database row and the credential item. It reports whether that account is gone.
func (c *Core) autopilotCleanup(created domain.Option[domain.UUID], log func(format string, a ...any)) bool {
	id, ok := created.Get()
	if !ok {
		log("account deleted=true (none was created)")
		return true
	}
	if _, err := Wait(c, 15*time.Second, func(e *Env) (struct{}, error) { return struct{}{}, e.Store.DeleteAccount(id) }); err != nil {
		log("deleting the account failed: %v", err)
	}
	gone := true
	for _, p := range c.store.State().Profiles {
		if p.ID() == id {
			gone = false
		}
	}
	log("account deleted=%t", gone)
	return gone
}
