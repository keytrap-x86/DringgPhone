package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/engine"
)

// This is an application-runner unit fake, not native hit-testing evidence.
// Each successful Click models one widget handler; the native package's tests
// separately exercise the real painted five-screen views and native event path.
type scriptUI struct {
	h                           *harness
	fields                      map[string]string
	steps                       []string
	mandatory, optin            bool
	created, selected, deleteID domain.UUID
	call                        domain.CallID
	account                     domain.AccountID
	failProbe, blockProbe       string
	failAfter                   bool
	register, noMedia           bool
	foreignCall                 domain.Option[domain.AccountID]
	blockReached                chan struct{}
	blockCancelled              chan struct{}
	stepNotify                  chan string
	lateRegistration            domain.Option[domain.UUID]
}

func (d *scriptUI) record(ctx context.Context, kind, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, has := ctx.Deadline(); !has {
		return errors.New("missing bounded context")
	}
	d.steps = append(d.steps, kind+" "+name) // names only, never typed values
	if d.stepNotify != nil {
		select {
		case d.stepNotify <- kind + " " + name:
		default:
		}
	}
	if name == d.blockProbe {
		if d.blockReached != nil {
			close(d.blockReached)
		}
		<-ctx.Done()
		if d.blockCancelled != nil {
			close(d.blockCancelled)
		}
		return fmt.Errorf("driver text %s", d.fields["field-password"])
	}
	if name == d.failProbe && !d.failAfter {
		return fmt.Errorf("driver text %s", d.fields["field-password"])
	}
	return nil
}
func (d *scriptUI) Type(ctx context.Context, name, text string) error {
	if err := d.record(ctx, "type", name); err != nil {
		return err
	}
	d.fields[name] = text
	if name == "dial-field" {
		if id, late := d.lateRegistration.Get(); late {
			for _, p := range d.h.core.store.State().Profiles {
				if p.ID() == id {
					d.h.pump.emit(domain.NewRegistrationEvent(p.EngineID.UnwrapOr(0), domain.RegistrationRegistered, 200, "OK"))
				}
			}
			d.selected = id
			d.h.core.SetDialAccount(domain.Some(id)) // model the Dial view's newly changed fallback
		}
	}
	return nil
}
func (d *scriptUI) Click(ctx context.Context, name string) error {
	if err := d.record(ctx, "click", name); err != nil {
		return err
	}
	c := d.h.core
	switch {
	case name == "srtp-mandatory":
		d.mandatory = true
	case name == "srtp-optin":
		d.optin = true
	case name == "form-save":
		d.created = c.deps.IDs.NewUUID()
		settings := domain.NewStoredAccount(d.created, d.fields["field-username"], d.fields["field-domain"])
		if d.mandatory {
			settings.Srtp = domain.StoredSrtpMandatory
		}
		settings.SrtpAllowInsecureSignaling = d.optin
		_, err := Wait(c, time.Second, func(e *Env) (struct{}, error) {
			return struct{}{}, e.Store.SaveAccount(settings, domain.Some(domain.NewSecret(d.fields["field-password"])))
		})
		if err != nil {
			return err
		}
		for _, p := range c.store.State().Profiles {
			if p.ID() == d.created {
				d.account = p.EngineID.UnwrapOr(0)
			}
		}
		if d.register {
			d.h.pump.emit(domain.NewRegistrationEvent(d.account, domain.RegistrationRegistered, 200, "OK"))
		}
		d.selected = d.created
	case strings.HasPrefix(name, "dial-account-"):
		id, ok := domain.ParseUUID(strings.TrimPrefix(name, "dial-account-")).Get()
		if !ok {
			return errors.New("invalid account choice")
		}
		d.selected = id
		c.SetDialAccount(domain.Some(id))
	case name == "nav-dial":
		if profiles := c.store.State().DialableProfiles(); len(profiles) > 0 {
			d.selected = profiles[0].ID()
			c.SetDialAccount(domain.Some(d.selected))
		}
	case strings.HasPrefix(name, "call-"):
		expectedAccount, valid := domain.ParseUUID(strings.TrimPrefix(name, "call-")).Get()
		if !valid || c.Snapshot().DialEffective != domain.Some(expectedAccount) {
			return errors.New("qualified call target is stale")
		}
		if foreign, ok := d.foreignCall.Get(); ok {
			d.h.active(90, foreign)
		}
		events := []domain.Event{domain.NewCallStateEvent(10, d.account, domain.CallActive, domain.DirectionOutgoing, "sip:100@pbx.invalid", 200, "")}
		if !d.noMedia {
			events = append(events, domain.NewCallMediaEvent(10, domain.MediaActive, true, "opus"))
		}
		d.h.fe.SetEventsBeforeMakeCallReturns(events)
		type placed struct {
			id  domain.CallID
			err error
		}
		completed := make(chan placed, 1)
		c.PlaceCall(d.fields["dial-field"], domain.Some(d.selected), func(id domain.CallID, err error) { completed <- placed{id, err} })
		select {
		case result := <-completed:
			if result.err != nil {
				return result.err
			}
			d.call = result.id
		case <-ctx.Done():
			return ctx.Err()
		}
	case strings.HasPrefix(name, "hang-up-"):
		id, err := strconv.ParseUint(strings.TrimPrefix(name, "hang-up-"), 10, 32)
		if err != nil {
			return err
		}
		_, err = WaitCall(c, time.Second, func(e *CallEnv) (struct{}, error) { return struct{}{}, e.Store.HangUp(domain.CallID(id)) })
		if err != nil {
			return err
		}
	case strings.HasPrefix(name, "account-delete-"):
		id, ok := domain.ParseUUID(strings.TrimPrefix(name, "account-delete-")).Get()
		if !ok {
			return errors.New("invalid account delete")
		}
		d.deleteID = id
	case name == "confirm-delete":
		_, err := Wait(c, time.Second, func(e *Env) (struct{}, error) { return struct{}{}, e.Store.DeleteAccount(d.deleteID) })
		if err != nil {
			return err
		}
	}
	if name == d.failProbe && d.failAfter {
		return fmt.Errorf("driver text %s", d.fields["field-password"])
	}
	return nil
}

type uiAutopilotEngine struct {
	*statsEngine
	h *harness
}

func (e uiAutopilotEngine) HangUp(id domain.CallID) error {
	if err := e.FakeEngine.HangUp(id); err != nil {
		return err
	}
	if ci, exists := e.h.core.store.State().Calls[id]; exists {
		e.h.pump.emit(domain.NewCallStateEvent(id, ci.Account.UnwrapOr(0), domain.CallEnded, ci.Direction, ci.RemoteURI, 200, ""))
	}
	return nil
}

func uiRunFixture(t *testing.T) (*harness, *scriptUI, AutopilotScript, AutopilotTiming) {
	h := newHarness(t)
	h.deps.Engine = func(engine.Options) (EngineBundle, error) {
		return EngineBundle{Client: uiAutopilotEngine{statsEngine: &statsEngine{h.fe}, h: h}, Pump: h.pump}, nil
	}
	h.up("--no-os-integration")
	h.waitRunning()
	d := &scriptUI{h: h, fields: map[string]string{}, register: true}
	s := AutopilotScript{User: "1003", Server: "pbx.invalid", Password: domain.NewSecret("ui-password-distinctive-731"), Destination: "sip:ui-destination@pbx.invalid"}
	timing := AutopilotTiming{Engine: time.Second, Registered: 250 * time.Millisecond, Active: 250 * time.Millisecond, RTPSample: 5 * time.Millisecond, Ended: 250 * time.Millisecond, Deleted: 250 * time.Millisecond, Poll: 2 * time.Millisecond, Step: 350 * time.Millisecond}
	t.Cleanup(func() { h.quit() })
	return h, d, s, timing
}

// UI-258, UI-259: script sequencing evidence uses an injected widget driver;
// real native input dispatch is covered separately by the native integration suite.
func TestUIAutopilotUsesWidgetsAndPreservesOtherAccounts(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	mine := h.saveAccount("user-existing")
	for _, p := range h.core.store.State().Profiles {
		if p.ID() == mine {
			h.pump.emit(domain.NewRegistrationEvent(p.EngineID.UnwrapOr(0), domain.RegistrationRegistered, 200, "OK"))
		}
	}
	var log syncBuf
	if !RunUIAutopilotWith(h.core, s, d, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }, timing) {
		t.Fatalf("run failed: %s", log.String())
	}
	want := []string{"click open-settings", "click settings-accounts", "click add-account", "type field-username", "type field-domain", "type field-password", "click form-advanced-sip", "click srtp-mandatory", "click srtp-optin", "click form-save", "click nav-dial", "click dial-account", "click dial-account-" + d.created.String(), "type dial-field", "click call-" + d.created.String(), "click hang-up-10", "click open-settings", "click settings-accounts", "click account-delete-" + d.created.String(), "click confirm-delete"}
	if !slices.Equal(d.steps, want) {
		t.Fatalf("steps %v", d.steps)
	}
	profiles := h.core.store.State().Profiles
	if len(profiles) != 1 || profiles[0].ID() != mine {
		t.Fatal("another account was removed")
	}
	if saved := h.fe.Saved(); len(saved) != 1 || saved[0].UUID != domain.Some(mine) {
		t.Fatal("another saved account was removed")
	}
	if h.core.UIViolations() != 0 {
		t.Fatal("blocking work ran on UI thread")
	}
	if h.core.autopilotCallProfile().IsSome() {
		t.Fatal("run constraint leaked into later user calls")
	}
	out := log.String()
	if strings.Contains(out, s.Password.Reveal()) || strings.Contains(out, s.Server) || strings.Contains(out, s.Destination) {
		t.Fatalf("typed values entered log: %q", out)
	}
	for _, want := range []string{"registered=true", "active+media+srtp=true", "rtp rx=120 tx=118", "ended=true", "account deleted through the UI=true"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing log %q: %s", want, out)
		}
	}
}

func TestUIAutopilotFailureCleansOnlyTrackedResources(t *testing.T) {
	for _, point := range []string{"save-dispatch", "registration", "active-media", "delete-button"} {
		t.Run(point, func(t *testing.T) {
			h, d, s, timing := uiRunFixture(t)
			mine := h.saveAccount("keep-my-account")
			var foreign domain.AccountID
			for _, p := range h.core.store.State().Profiles {
				if p.ID() == mine {
					foreign = p.EngineID.UnwrapOr(0)
				}
			}
			switch point {
			case "save-dispatch":
				d.failProbe = "form-save"
				d.failAfter = true
			case "registration":
				d.register = false
			case "active-media":
				d.noMedia = true
				d.foreignCall = domain.Some(foreign)
			case "delete-button":
				d.failProbe = "account-delete-" // filled after save by a wrapper below
			}
			var driver AutopilotUI = d
			if point == "delete-button" {
				driver = deleteFailUI{d}
			}
			var log syncBuf
			if RunUIAutopilotWith(h.core, s, driver, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }, timing) {
				t.Fatal("failure succeeded")
			}
			profiles := h.core.store.State().Profiles
			if len(profiles) != 1 || profiles[0].ID() != mine {
				t.Fatalf("wrong profiles after cleanup: %d", len(profiles))
			}
			for _, call := range h.fe.Calls() {
				if call == "hangUp:90" {
					t.Fatal("cleanup hung up a foreign call")
				}
			}
			if point == "active-media" {
				if ci := h.core.store.State().Calls[90]; ci.IsEnded() {
					t.Fatal("foreign call ended")
				}
			}
			if strings.Contains(log.String(), s.Password.Reveal()) {
				t.Fatal("driver error leaked password")
			}
		})
	}
}

type deleteFailUI struct{ *scriptUI }

func (d deleteFailUI) Click(ctx context.Context, name string) error {
	if strings.HasPrefix(name, "account-delete-") {
		return fmt.Errorf("driver text %s", d.fields["field-password"])
	}
	return d.scriptUI.Click(ctx, name)
}

func TestUIAutopilotRequiresDriverAndRefusesExistingLiveCalls(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	if RunUIAutopilotWith(h.core, s, nil, nil, timing) {
		t.Fatal("missing UI driver succeeded")
	}
	mine := h.saveAccount("my-call-account")
	var account domain.AccountID
	for _, p := range h.core.store.State().Profiles {
		if p.ID() == mine {
			account = p.EngineID.UnwrapOr(0)
		}
	}
	h.active(90, account)
	if RunUIAutopilotWith(h.core, s, d, nil, timing) {
		t.Fatal("run interrupted existing call")
	}
	if len(d.steps) != 0 || h.core.store.State().Calls[90].IsEnded() {
		t.Fatal("refusal changed the user's call")
	}
}

func TestUIAutopilotBoundsAndCancelsNativeSteps(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	d.blockProbe = "field-password"
	d.blockReached = make(chan struct{})
	d.blockCancelled = make(chan struct{})
	timing.Step = 30 * time.Millisecond
	started := time.Now()
	if RunUIAutopilotWith(h.core, s, d, nil, timing) {
		t.Fatal("blocked driver succeeded")
	}
	select {
	case <-d.blockCancelled:
	default:
		t.Fatal("step context did not cancel")
	}
	if time.Since(started) > time.Second {
		t.Fatal("step timeout was not bounded")
	}
	if len(h.core.store.State().Profiles) != 0 {
		t.Fatal("failure before Save created an account")
	}
	// A quit cancels a pending native operation before its long step budget.
	d.steps = nil
	d.blockReached = make(chan struct{})
	d.blockCancelled = make(chan struct{})
	timing.Step = 5 * time.Second
	result := make(chan bool, 1)
	go func() { result <- RunUIAutopilotWith(h.core, s, d, nil, timing) }()
	select {
	case <-d.blockReached:
	case <-time.After(time.Second):
		t.Fatal("driver step did not start")
	}
	h.core.RequestQuit(nil)
	select {
	case ok := <-result:
		if ok {
			t.Fatal("cancelled run succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("quit did not cancel driver")
	}
}

func TestAutopilotStartRequiresNativeDriverWithoutAPIFallback(t *testing.T) {
	h := newHarness(t)
	env := h.deps.Env
	h.deps.Env = func(k string) (string, bool) {
		switch k {
		case EnvAutopilotServer:
			return "pbx.invalid", true
		case EnvAutopilotPassword:
			return "unlogged-pass", true
		}
		return env(k)
	}
	c := h.up("--autopilot", "100")
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("missing-driver run did not finish")
	}
	if c.ExitCode() != ExitFailed || len(h.fe.AddedConfigs()) != 0 {
		t.Fatal("Start fell back to API account creation")
	}
	if !strings.Contains(h.stderr.String(), "no widget driver") || strings.Contains(h.stderr.String(), "unlogged-pass") {
		t.Fatal("missing/unsafe driver diagnostic")
	}
}

func TestAutopilotStartRunsInjectedWidgetDriverAndExitsSuccessfully(t *testing.T) {
	h := newHarness(t)
	d := &scriptUI{h: h, fields: map[string]string{}, register: true}
	h.deps.AutopilotUI = d
	h.deps.AutopilotTiming = fastTiming
	h.deps.Engine = func(engine.Options) (EngineBundle, error) {
		return EngineBundle{Client: uiAutopilotEngine{statsEngine: &statsEngine{h.fe}, h: h}, Pump: h.pump}, nil
	}
	env := h.deps.Env
	h.deps.Env = func(k string) (string, bool) {
		switch k {
		case EnvAutopilotServer:
			return "pbx.invalid", true
		case EnvAutopilotPassword:
			return "start-ui-password-secret", true
		}
		return env(k)
	}
	c := h.up("--autopilot", "100")
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("injected UI run did not finish")
	}
	if c.ExitCode() != ExitOK {
		t.Fatalf("UI run failed: %s", h.stderr.String())
	}
	if !slices.Contains(d.steps, "click confirm-delete") || !slices.Contains(d.steps, "type field-password") {
		t.Fatal("Start did not drive complete widget scenario")
	}
	if len(c.store.State().Profiles) != 0 || len(c.store.State().LiveCalls()) != 0 {
		t.Fatal("successful UI run left its resources")
	}
	if strings.Contains(h.stderr.String(), "start-ui-password-secret") {
		t.Fatal("Start logged typed password")
	}
}

type restoredAccountsEngine struct {
	uiAutopilotEngine
	entered chan struct{}
	release <-chan struct{}
	once    *sync.Once
}

func (e restoredAccountsEngine) SavedAccounts() ([]domain.SavedAccount, error) {
	e.once.Do(func() { close(e.entered) })
	<-e.release
	return e.FakeEngine.SavedAccounts()
}

func TestUIAutopilotBaselineWaitsForDelayedMatchingSavedAccount(t *testing.T) {
	for _, registers := range []bool{true, false} {
		t.Run(fmt.Sprintf("own-registration-%t", registers), func(t *testing.T) {
			h := newHarness(t)
			s := AutopilotScript{User: "1003", Server: "pbx.invalid", Password: domain.NewSecret("delayed-restore-secret"), Destination: "100"}
			mine := domain.UUIDFromUint64(7001)
			settings := domain.NewStoredAccount(mine, s.User, s.Server)
			h.fe.SeedSaved([]domain.SavedAccount{settings.Saved()})
			entered, release := make(chan struct{}), make(chan struct{})
			var releaseOnce, savedOnce sync.Once
			h.deps.Engine = func(engine.Options) (EngineBundle, error) {
				return EngineBundle{Client: restoredAccountsEngine{uiAutopilotEngine: uiAutopilotEngine{statsEngine: &statsEngine{h.fe}, h: h}, entered: entered, release: release, once: &savedOnce}, Pump: h.pump}, nil
			}
			c := h.up("--no-os-integration")
			t.Cleanup(func() { releaseOnce.Do(func() { close(release) }); h.quit() })
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("startup did not reach saved-account restore")
			}
			if c.store.State().Engine.Kind != state.EngineRunning {
				t.Fatal("test must pause after Running was published")
			}
			d := &scriptUI{h: h, fields: map[string]string{}, register: registers, stepNotify: make(chan string, 20)}
			result := make(chan bool, 1)
			go func() { result <- RunUIAutopilotWith(c, s, d, nil, fastTiming) }()
			select {
			case step := <-d.stepNotify:
				t.Fatalf("UI ran before startup completed: %s", step)
			case <-time.After(40 * time.Millisecond):
			}
			releaseOnce.Do(func() { close(release) })
			select {
			case ok := <-result:
				if ok != registers {
					t.Fatal("run did not use only its new profile's registration")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("run did not finish")
			}
			profiles := c.store.State().Profiles
			if len(profiles) != 1 || profiles[0].ID() != mine {
				t.Fatal("matching restored account was removed or adopted")
			}
			if rows := h.fe.Saved(); len(rows) != 1 || rows[0].UUID != domain.Some(mine) {
				t.Fatal("matching saved account changed")
			}
		})
	}
}

type queuedSaveUI struct {
	*scriptUI
	release            <-chan struct{}
	started, cancelled chan struct{}
}

func (d queuedSaveUI) Click(ctx context.Context, name string) error {
	if name != "form-save" {
		return d.scriptUI.Click(ctx, name)
	}
	if err := d.record(ctx, "click", name); err != nil {
		return err
	}
	c := d.h.core
	d.created = c.deps.IDs.NewUUID()
	settings := domain.NewStoredAccount(d.created, d.fields["field-username"], d.fields["field-domain"])
	settings.Srtp, settings.SrtpAllowInsecureSignaling = domain.StoredSrtpMandatory, true
	secret := domain.NewSecret(d.fields["field-password"])
	c.Submit(func(e *Env) { close(d.started); <-d.release; _ = e.Store.SaveAccount(settings, domain.Some(secret)) })
	<-ctx.Done()
	close(d.cancelled)
	return fmt.Errorf("untrusted driver error %s", secret.Reveal())
}

func TestUIAutopilotCleanupFencesSaveThatCommittedAfterInputTimeout(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	mine := h.saveAccount("untouched-owner")
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	driver := queuedSaveUI{scriptUI: d, release: release, started: make(chan struct{}), cancelled: make(chan struct{})}
	timing.Step = 40 * time.Millisecond
	var log syncBuf
	result := make(chan bool, 1)
	go func() {
		result <- RunUIAutopilotWith(h.core, s, driver, func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }, timing)
	}()
	select {
	case <-driver.started:
	case <-time.After(time.Second):
		t.Fatal("save job did not start")
	}
	select {
	case <-driver.cancelled:
	case <-time.After(time.Second):
		t.Fatal("input context did not expire")
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case ok := <-result:
		if ok {
			t.Fatal("timed-out input succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup did not fence the save")
	}
	profiles := h.core.store.State().Profiles
	if len(profiles) != 1 || profiles[0].ID() != mine {
		t.Fatal("late Save was leaked or another account was deleted")
	}
	if strings.Contains(log.String(), s.Password.Reveal()) {
		t.Fatal("late driver error leaked secret")
	}
}

func TestUIAutopilotWaitsForItsOwnRegistration(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	mine := h.saveAccount("already-registered")
	for _, p := range h.core.store.State().Profiles {
		if p.ID() == mine {
			h.pump.emit(domain.NewRegistrationEvent(p.EngineID.UnwrapOr(0), domain.RegistrationRegistered, 200, "OK"))
		}
	}
	d.register = false
	if RunUIAutopilotWith(h.core, s, d, nil, timing) {
		t.Fatal("another account's registration satisfied the script")
	}
	if slices.ContainsFunc(d.steps, func(step string) bool { return strings.HasPrefix(step, "click call-") }) {
		t.Fatal("script dialed on somebody else's registered account")
	}
	if profiles := h.core.store.State().Profiles; len(profiles) != 1 || profiles[0].ID() != mine {
		t.Fatal("existing registered account was removed")
	}
}

func TestUIAutopilotRefusesLateForeignAccountFallbackBeforeCalling(t *testing.T) {
	h, d, s, timing := uiRunFixture(t)
	mine := h.saveAccount("late-registering-user")
	d.lateRegistration = domain.Some(mine)
	if RunUIAutopilotWith(h.core, s, d, nil, timing) {
		t.Fatal("late account fallback was accepted")
	}
	if slices.ContainsFunc(d.steps, func(step string) bool { return strings.HasPrefix(step, "click call-") }) {
		t.Fatal("a call was attempted after the effective account changed")
	}
	if profiles := h.core.store.State().Profiles; len(profiles) != 1 || profiles[0].ID() != mine {
		t.Fatal("late-registering account was removed")
	}
	for _, call := range h.fe.Calls() {
		if strings.HasPrefix(call, "makeCall:") {
			t.Fatal("an unrelated account placed a call")
		}
	}
}

func TestQueuedUIAutopilotCallKeepsItsOwnedProfileConstraint(t *testing.T) {
	for _, mode := range []string{"registration lost", "profile deleted", "selection mismatch"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			c := h.up("--no-os-integration")
			h.waitRunning()
			foreign := h.registered("foreign")
			owned := h.registered("temporary-profile")
			var ownID, foreignID domain.UUID
			for _, p := range c.store.State().Profiles {
				if p.EngineID == domain.Some(owned) {
					ownID = p.ID()
				}
				if p.EngineID == domain.Some(foreign) {
					foreignID = p.ID()
				}
			}
			c.SetDialAccount(domain.Some(ownID))
			c.setAutopilotCallProfile(domain.Some(ownID))
			started, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			t.Cleanup(func() { once.Do(func() { close(release) }); h.quit() })
			c.SubmitCall(func(*CallEnv) { close(started); <-release })
			<-started
			result := make(chan error, 1)
			selected := domain.None[domain.UUID]()
			if mode == "selection mismatch" {
				selected = domain.Some(foreignID)
			}
			c.PlaceCall("600", selected, func(_ domain.CallID, err error) { result <- err })
			// Clearing the completed/failed run may never relax a request that
			// was already queued while it owned this temporary profile.
			c.setAutopilotCallProfile(domain.None[domain.UUID]())
			switch mode {
			case "registration lost":
				h.pump.emit(domain.NewRegistrationEvent(owned, domain.RegistrationFailed, 403, "Denied"))
			case "profile deleted":
				_, err := Wait(c, time.Second, func(e *Env) (struct{}, error) { return struct{}{}, e.Store.DeleteAccount(ownID) })
				if err != nil {
					t.Fatal(err)
				}
			}
			once.Do(func() { close(release) })
			select {
			case err := <-result:
				if err == nil {
					t.Fatal("queued request silently changed accounts")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("queued request did not finish")
			}
			for _, call := range h.fe.Calls() {
				if strings.HasPrefix(call, "makeCall:") {
					t.Fatal("constrained request reached another account")
				}
			}
			// A later normal request keeps the ordinary fallback rules.
			c.PlaceCall("601", domain.None[domain.UUID](), func(_ domain.CallID, err error) { result <- err })
			select {
			case err := <-result:
				if err != nil {
					t.Fatal("constraint remained after run exit")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("normal call did not finish")
			}
		})
	}
}
