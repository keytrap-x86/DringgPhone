package intents_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/wiring"
)

// CORE-543: Ended retires the suppression entry, so reuse of that id is
// admitted afresh. Every intervening call-event kind is dropped, including
// transient events which must never reach model subscribers.
func TestSuppressedCallDropsEveryEventAndEndedReleasesItsID(t *testing.T) {
	r := newRig()
	assertNoErr(t, r.Store.SaveAccount(storedAcc(1, "alice"), domain.SomeSecret("fake")), "save")
	r.Store.SetIncomingAdmission(func(domain.UUID) bool { return false })
	seen := 0
	r.Store.SubscribeEvents(func(domain.Event) bool { seen++; return true })
	for _, ev := range []domain.Event{
		callEv(77, domain.CallIncoming, domain.DirectionIncoming, "sip:other@invalid", 0),
		callEv(77, domain.CallActive, domain.DirectionIncoming, "sip:other@invalid", 200),
		domain.CallMediaEvent{Call: 77, State: domain.MediaActive},
		domain.DtmfEvent{Call: 77, Digit: '1'},
		domain.CallTransferEvent{Call: 77, State: domain.TransferFailed},
		callEv(77, domain.CallEnded, domain.DirectionIncoming, "sip:other@invalid", 486),
	} {
		r.Send(ev)
		if _, ok := r.Store.State().Calls[77]; ok || seen != 0 {
			t.Fatal("suppressed event reached state or a model subscriber")
		}
	}
	r.Store.SetIncomingAdmission(func(domain.UUID) bool { return true })
	r.Send(callEv(77, domain.CallIncoming, domain.DirectionIncoming, "sip:new@invalid", 0))
	if c, ok := r.Store.State().Calls[77]; !ok || c.State != domain.CallIncoming || seen != 1 {
		t.Fatal("Ended failed to retire the suppression entry")
	}
}

// CORE-555: neither Starting nor Failed owns a running engine to shut down.
func TestShutdownFromStartingOrFailedDoesNotTouchEngine(t *testing.T) {
	for _, failed := range []bool{false, true} {
		r := newUnstartedRig()
		if failed {
			r.Store.FailStart(domain.NewPresentableError("Start", "fake failure"))
		}
		r.Store.Shutdown()
		r.Store.Shutdown()
		if r.Store.State().Engine.Kind != state.EngineStopped || r.Engine.ShutdownCount() != 0 || len(r.Engine.Calls()) != 0 {
			t.Fatalf("failed=%v: shutdown touched an engine that never ran", failed)
		}
	}
}

type parityIntentEngine struct {
	*engine.FakeEngine
	hold func()
	dial func()
}

func (e *parityIntentEngine) SetHold(id domain.CallID, hold bool) error {
	err := e.FakeEngine.SetHold(id, hold)
	if err == nil && e.hold != nil {
		e.hold()
	}
	return err
}
func (e *parityIntentEngine) MakeCall(id domain.AccountID, destination string) (domain.CallID, error) {
	if e.dial != nil {
		e.dial()
	}
	return e.FakeEngine.MakeCall(id, destination)
}

func parityIntentStore(e *parityIntentEngine, clock *platform.ManualClock) *intents.Store {
	s := wiring.NewStore(wiring.Config{Engine: e, Clock: clock, Secrets: platform.NewInMemorySecretStore(),
		Prefs: platform.NewInMemoryPreferences(), Identity: platform.NewAppIdentity(domain.Some("org.dringg.phone.mygo.intent.test"))})
	s.Start()
	return s
}

// CORE-611: changing the source synchronously in the engine's hold callback
// covers the race window between Hold and the second source-state read.
func TestSupervisedBeginRechecksSourceAfterHold(t *testing.T) {
	for _, mutation := range []string{"ended", "account-changed", "dismissed"} {
		t.Run(mutation, func(t *testing.T) {
			e := &parityIntentEngine{FakeEngine: engine.NewFakeEngine()}
			s := parityIntentStore(e, platform.NewManualClock(123456))
			s.ApplyEvent(domain.CallStateEvent{Call: 7, Account: 1, State: domain.CallActive, Direction: domain.DirectionOutgoing})
			e.hold = func() {
				switch mutation {
				case "ended", "dismissed":
					s.ApplyEvent(domain.CallStateEvent{Call: 7, Account: 1, State: domain.CallEnded, Direction: domain.DirectionOutgoing})
					if mutation == "dismissed" {
						s.DismissCall(7)
					}
				case "account-changed":
					s.ApplyEvent(domain.CallStateEvent{Call: 7, Account: 2, State: domain.CallActive, Direction: domain.DirectionOutgoing})
				}
			}
			var m intents.SupervisedTransferModel
			p := assertErr(t, m.Begin(s, 7, "600"), "source changed")
			if p.Detail != s.Localizer().T(i18n.CallNoLongerActive) || m.Snapshot(s.State()).IsSome() {
				t.Fatal("source mutation created a consultation or the wrong failure")
			}
			if !slices.Equal(e.Calls(), []string{"hold:7:true"}) {
				t.Fatalf("dial or rollback occurred after source mutation: %v", e.Calls())
			}
		})
	}
}

// CORE-474: an intent does not acknowledge before its synchronous engine call
// completes, and its resulting state uses the injected clock.
func TestIntentsBlockUntilEngineReturnsAndUseInjectedClock(t *testing.T) {
	e := &parityIntentEngine{FakeEngine: engine.NewFakeEngine()}
	clock := platform.NewManualClock(987654321)
	s := parityIntentStore(e, clock)
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	e.dial = func() { close(entered); <-release }
	done := make(chan error, 1)
	go func() { _, err := s.PlaceCallOn(1, "600"); done <- err }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("intent did not reach engine")
	}
	select {
	case <-done:
		t.Fatal("intent returned before the engine did")
	default:
	}
	unblock()
	select {
	case err := <-done:
		assertNoErr(t, err, "place call")
	case <-time.After(time.Second):
		t.Fatal("intent did not return after the engine")
	}
	s.ApplyEvent(domain.CallStateEvent{Call: 10, Account: 1, State: domain.CallActive, Direction: domain.DirectionOutgoing})
	if got := s.State().Calls[10].StartTime; got != domain.Some(clock.Now()) || s.Clock() != clock {
		t.Fatalf("start time %v, want injected time %v", got, clock.Now())
	}
}
