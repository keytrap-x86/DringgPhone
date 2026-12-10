package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
)

// AutopilotUI drives the real painted controls. Type clicks and focuses the
// named input, selects its existing contents and sends native text input.
// Methods are called off the UI thread, honor cancellation, and never include
// typed values in diagnostics. The native implementation dispatches through
// the application's own hit testing; a missing control is an error.
type AutopilotUI interface {
	Click(context.Context, string) error
	Type(context.Context, string, string) error
}

// RunUIAutopilot is the --autopilot widget scenario. Normal mutations go through
// AutopilotUI; core calls only read state/statistics. On failure it may hang up
// its tracked call and delete its tracked account as last-resort cleanup.
func RunUIAutopilot(c *Core, s AutopilotScript, ui AutopilotUI, log func(string, ...any)) bool {
	return RunUIAutopilotWith(c, s, ui, log, DefaultAutopilotTiming)
}

// RunUIAutopilotWith has explicit bounded waits for deterministic tests. It
// never falls back to the legacy API-only scenario when the UI is unavailable.
// No driver error, typed field, remote URI or credential value enters its log.
func RunUIAutopilotWith(c *Core, s AutopilotScript, ui AutopilotUI, log func(string, ...any), timing AutopilotTiming) (ok bool) {
	c.assertOffUI("UI autopilot")
	if log == nil {
		log = func(string, ...any) {}
	}
	log("start Script{UI controls; password <redacted>}")
	if ui == nil {
		log("UI autopilot unavailable: no widget driver")
		return false
	}
	t := completeAutopilotTiming(timing)
	ctx, cancel := context.WithCancel(context.Background())
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		ticker := time.NewTicker(t.Poll)
		defer ticker.Stop()
		for {
			if c.Quitting() {
				cancel()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	defer func() { cancel(); <-watchDone }()
	r := &uiAutopilotRun{c: c, ui: ui, script: s, log: log, t: t, ctx: ctx}
	defer c.setAutopilotCallProfile(domain.None[domain.UUID]())
	defer func() {
		if !ok {
			r.cleanup()
		}
	}()
	if !r.until(t.Engine, func(st *state.AppState) bool { return st.Engine == state.EngineRunningStatus() }) {
		return r.fail("engine did not start")
	}
	// EngineRunning is published before startup finishes restoring saved
	// profiles. Read the baseline behind that startup job so an old profile
	// restored a moment later can never be mistaken for this run's account.
	base, err := Wait(c, t.Engine, func(e *Env) (*state.AppState, error) { return e.Store.State(), nil })
	if err != nil {
		return r.fail("the initial account state did not become ready")
	}
	r.profiles = map[domain.UUID]bool{}
	r.calls = map[domain.CallID]bool{}
	for _, p := range base.Profiles {
		r.profiles[p.ID()] = true
	}
	for id := range base.Calls {
		r.calls[id] = true
	}
	// This isolated test run must never hold, replace or route tones into a call
	// that was already in progress before the scenario began.
	if len(base.LiveCalls()) != 0 {
		return r.fail("UI autopilot requires no existing live call")
	}
	for _, name := range []string{"open-settings", "settings-accounts", "add-account"} {
		if !r.click(name) {
			return false
		}
	}
	for _, field := range []struct{ name, value string }{
		{"field-username", s.User}, {"field-domain", s.Server}, {"field-password", s.Password.Reveal()},
	} {
		if !r.typeField(field.name, field.value) {
			return false
		}
	}
	if !r.click("form-advanced-sip") || !r.click("srtp-mandatory") || !r.click("srtp-optin") {
		return false
	}
	r.saved = true // a dispatched Save may commit even if its driver times out
	if !r.click("form-save") {
		return false
	}
	if !r.until(t.Registered, r.discoverProfile) {
		return r.fail("the UI account was not saved unambiguously")
	}
	p, exists := r.profile(c.store.State())
	if !exists || p.Settings.Srtp != domain.StoredSrtpMandatory || !p.Settings.SrtpAllowInsecureSignaling {
		return r.fail("the UI account did not keep the required SRTP settings")
	}
	c.setAutopilotCallProfile(r.profileID)
	registered := r.until(t.Registered, func(st *state.AppState) bool {
		for _, p := range st.DialableProfiles() {
			if p.ID() == r.profileID.UnwrapOr(domain.UUID{}) {
				return true
			}
		}
		return false
	})
	log("registered=%t", registered)
	if !registered {
		return false
	}
	if !r.click("nav-dial") {
		return false
	}
	if len(c.store.State().DialableProfiles()) > 1 {
		if !r.click("dial-account") || !r.click("dial-account-"+r.profileID.UnwrapOr(domain.UUID{}).String()) {
			return false
		}
	}
	if !r.typeField("dial-field", s.Destination) {
		return false
	}
	if c.Snapshot().DialEffective != r.profileID {
		return r.fail("the UI call account changed before dialing")
	}
	if len(c.store.State().LiveCalls()) != 0 {
		return r.fail("another live call appeared before dialing")
	}
	r.dialed = true
	if !r.click("call-" + r.profileID.UnwrapOr(domain.UUID{}).String()) {
		return false
	}
	if !r.until(t.Active, r.discoverCall) {
		return r.fail("the UI did not place an identifiable call on its own account")
	}
	active := r.until(t.Active, func(st *state.AppState) bool {
		ci, exists := st.Calls[r.callID]
		return exists && ci.State == domain.CallActive && ci.Media == domain.MediaActive && ci.SrtpActive
	})
	log("active+media+srtp=%t", active)
	if !active {
		return false
	}
	if !r.pause(t.RTPSample) {
		return r.fail("UI autopilot cancelled")
	}
	stats, err := WaitCall(c, t.Step, func(e *CallEnv) (domain.Option[domain.CallStatistics], error) {
		return e.Store.Statistics(r.callID), nil
	})
	rtpOK := false
	if cs, available := stats.Get(); err == nil && available {
		rtpOK = cs.RxPackets > 0 && cs.TxPackets > 0
		log("rtp rx=%d tx=%d", cs.RxPackets, cs.TxPackets)
	} else {
		log("rtp counters unavailable")
	}
	if !r.click(fmt.Sprintf("hang-up-%d", r.callID)) {
		return false
	}
	ended := r.until(t.Ended, r.callEnded)
	log("ended=%t", ended)
	if !ended {
		return false
	}
	for _, name := range []string{"open-settings", "settings-accounts", "account-delete-" + r.profileID.UnwrapOr(domain.UUID{}).String(), "confirm-delete"} {
		if !r.click(name) {
			return false
		}
	}
	deleted := r.until(t.Deleted, func(st *state.AppState) bool { _, exists := r.profile(st); return !exists })
	log("account deleted through the UI=%t", deleted)
	return rtpOK && deleted
}

func (c *Core) setAutopilotCallProfile(id domain.Option[domain.UUID]) {
	c.autopilotMu.Lock()
	c.autopilotProfile = id
	c.autopilotMu.Unlock()
}

func (c *Core) autopilotCallProfile() domain.Option[domain.UUID] {
	c.autopilotMu.Lock()
	defer c.autopilotMu.Unlock()
	return c.autopilotProfile
}

// expected was captured when the UI submitted its request. Never consult the
// mutable run constraint here: an old queued job stays pinned after run exit.
func (c *Core) placeAutopilotCall(e *CallEnv, destination string, selected domain.Option[domain.UUID], expected domain.UUID) (domain.CallID, error) {
	if selected != domain.Some(expected) {
		return 0, intents.Error{PresentableError: domain.NewPresentableError(domain.FailedTitle(c.locz, i18n.ActionPlaceCall), c.locz.T(i18n.NoAccountRegistered))}
	}
	if c.acct.busy(expected) {
		return 0, c.busyError()
	}
	return e.Store.PlaceCallStrictProfile(destination, expected)
}

type uiAutopilotRun struct {
	c                      *Core
	ui                     AutopilotUI
	script                 AutopilotScript
	log                    func(string, ...any)
	t                      AutopilotTiming
	ctx                    context.Context
	profiles               map[domain.UUID]bool
	calls                  map[domain.CallID]bool
	profileID              domain.Option[domain.UUID]
	engineID               domain.Option[domain.AccountID]
	callID                 domain.CallID
	hasCall, saved, dialed bool
}

func (r *uiAutopilotRun) fail(message string) bool { r.log("%s", message); return false }
func (r *uiAutopilotRun) click(name string) bool {
	ctx, cancel := context.WithTimeout(r.ctx, r.t.Step)
	defer cancel()
	if ctx.Err() != nil || r.c.Quitting() {
		return r.fail("UI autopilot cancelled")
	}
	if err := r.ui.Click(ctx, name); err != nil {
		return r.fail("UI step failed: " + name)
	}
	if ctx.Err() != nil || r.c.Quitting() {
		return r.fail("UI autopilot cancelled")
	}
	r.log("click %s", name)
	return true
}
func (r *uiAutopilotRun) typeField(name, text string) bool {
	ctx, cancel := context.WithTimeout(r.ctx, r.t.Step)
	defer cancel()
	if ctx.Err() != nil || r.c.Quitting() {
		return r.fail("UI autopilot cancelled")
	}
	if err := r.ui.Type(ctx, name, text); err != nil {
		return r.fail("UI input failed: " + name)
	}
	if ctx.Err() != nil || r.c.Quitting() {
		return r.fail("UI autopilot cancelled")
	}
	r.log("typed into %s", name)
	return true
}
func (r *uiAutopilotRun) pause(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-r.ctx.Done():
		return false
	case <-timer.C:
		return !r.c.Quitting()
	}
}
func (r *uiAutopilotRun) until(budget time.Duration, pred func(*state.AppState) bool) bool {
	deadline := time.Now().Add(budget)
	for {
		if r.ctx.Err() != nil || r.c.Quitting() {
			return false
		}
		if pred(r.c.store.State()) {
			return true
		}
		if !time.Now().Before(deadline) || !r.pause(min(r.t.Poll, time.Until(deadline))) {
			return false
		}
	}
}
func (r *uiAutopilotRun) profile(st *state.AppState) (state.AccountProfile, bool) {
	id, known := r.profileID.Get()
	if known {
		for _, p := range st.Profiles {
			if p.ID() == id {
				return p, true
			}
		}
	}
	return state.AccountProfile{}, false
}
func (r *uiAutopilotRun) discoverProfile(st *state.AppState) bool {
	if r.profileID.IsSome() {
		return true
	}
	var matches []state.AccountProfile
	for _, p := range st.Profiles {
		if !r.profiles[p.ID()] && p.Settings.Username == strings.TrimSpace(r.script.User) && p.Settings.Domain == strings.TrimSpace(r.script.Server) {
			matches = append(matches, p)
		}
	}
	if len(matches) != 1 {
		return false
	}
	r.profileID = domain.Some(matches[0].ID())
	r.engineID = matches[0].EngineID
	return true
}
func (r *uiAutopilotRun) discoverCall(st *state.AppState) bool {
	if r.hasCall {
		return true
	}
	if p, exists := r.profile(st); exists && p.EngineID.IsSome() {
		r.engineID = p.EngineID
	}
	eid, known := r.engineID.Get()
	if !known {
		return false
	}
	var matches []domain.CallID
	for id, ci := range st.Calls {
		if !r.calls[id] && ci.Account == domain.Some(eid) && ci.Direction == domain.DirectionOutgoing {
			matches = append(matches, id)
		}
	}
	if len(matches) != 1 {
		return false
	}
	r.callID, r.hasCall = matches[0], true
	return true
}
func (r *uiAutopilotRun) callEnded(st *state.AppState) bool {
	ci, exists := st.Calls[r.callID]
	return !exists || ci.IsEnded()
}

// cleanup is failure recovery, never the successful script path. It deletes no
// identifier that existed before the run and never guesses among multiple matches.
// Operation errors are deliberately omitted from logs because they may quote inputs.
func (r *uiAutopilotRun) cleanup() {
	if r.saved && r.profileID.IsNone() {
		// A timeout may follow a queued Save. Fence the lane independently of
		// the canceled input context before discovering its committed UUID.
		st, err := Wait(r.c, max(r.t.Step, r.t.Deleted), func(e *Env) (*state.AppState, error) { return e.Store.State(), nil })
		if err != nil {
			st = r.c.store.State()
		}
		_ = r.discoverProfile(st)
	}
	if r.dialed && !r.hasCall && r.profileID.IsSome() {
		st, err := WaitCall(r.c, max(r.t.Step, r.t.Ended), func(e *CallEnv) (*state.AppState, error) { return e.Store.State(), nil })
		if err != nil {
			st = r.c.store.State()
		}
		_ = r.discoverCall(st)
	}
	if r.hasCall && !r.callEnded(r.c.store.State()) {
		_, err := WaitCall(r.c, r.t.Step, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.HangUp(r.callID) })
		if err != nil {
			r.log("cleanup of the tracked call failed")
		} else {
			r.log("cleanup of the tracked call requested")
		}
		_ = r.until(r.t.Ended, r.callEnded)
	}
	if id, known := r.profileID.Get(); known {
		if _, exists := r.profile(r.c.store.State()); !exists {
			return
		}
		_, err := Wait(r.c, r.t.Step, func(e *Env) (struct{}, error) { return struct{}{}, e.Store.DeleteAccount(id) })
		if err != nil {
			r.log("cleanup of the tracked account failed")
		} else {
			r.log("cleanup of the tracked account completed")
		}
	}
}

func completeAutopilotTiming(t AutopilotTiming) AutopilotTiming {
	d := DefaultAutopilotTiming
	for _, p := range []struct {
		value    *time.Duration
		fallback time.Duration
	}{
		{&t.Engine, d.Engine}, {&t.Registered, d.Registered}, {&t.Active, d.Active}, {&t.RTPSample, d.RTPSample},
		{&t.Ended, d.Ended}, {&t.Deleted, d.Deleted}, {&t.Poll, d.Poll}, {&t.Step, d.Step},
	} {
		if *p.value <= 0 {
			*p.value = p.fallback
		}
	}
	return t
}
