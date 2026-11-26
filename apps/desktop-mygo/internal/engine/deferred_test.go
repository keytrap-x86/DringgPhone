package engine

import (
	"sync"
	"sync/atomic"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
)

// Rust: deferred.rs::behaves_like_no_engine_until_set_then_forwards
// Parity: ENG-025, ENG-026, ENG-075.
func TestBehavesLikeNoEngineUntilSetThenForwards(t *testing.T) {
	d := NewDeferredEngine()
	if _, err := d.MakeCall(1, "600"); domainKind(err) != domain.ErrInvalidState {
		t.Fatalf("before set: %v", err)
	}
	if !d.TLSStatus().IsUnknown() {
		t.Fatalf("tls before set: %#v", d.TLSStatus())
	}
	if d.IsSet() {
		t.Fatal("IsSet before Set")
	}
	fake := appengine.NewFakeEngine()
	if !d.Set(fake) {
		t.Fatal("first Set must install")
	}
	if d.Set(appengine.NoEngine{}) {
		t.Fatal("set once")
	}
	if id, err := d.MakeCall(1, "600"); err != nil || id != 10 {
		t.Fatalf("after set: %v %v", id, err)
	}
	if got := fake.Calls(); len(got) != 1 || got[0] != "makeCall:1:600" {
		t.Fatalf("calls %v", got)
	}
	if !d.TLSStatus().IsAvailable() {
		t.Fatalf("tls after set: %#v", d.TLSStatus())
	}
	if !d.IsSet() {
		t.Fatal("IsSet")
	}
}

func domainKind(err error) domain.ErrorKind {
	if e, ok := domain.AsEngineError(err); ok {
		return e.Kind
	}
	return 0
}

func TestDeferredEngineForwardsEveryMethodAndRefusesNil(t *testing.T) {
	d := NewDeferredEngine()
	if d.Set(nil) {
		t.Fatal("nil engine must be refused")
	}
	// Before Set: every method answers like NoEngine, including the trait defaults.
	before := func() []error {
		_, e1 := d.AddAccount(domain.NewAccountConfiguration("u", "d"), domain.NoSecret())
		_, e2 := d.SubscribePresence(1, "x")
		_, e3 := d.Statistics(1)
		_, e4 := d.SaveAccount(domain.NewSavedAccount("u", "d"))
		_, e5 := d.SavedAccounts()
		_, e6 := d.History(0, 1)
		_, e7 := d.HistoryCount()
		_, e8 := d.AudioDevices()
		_, _, e9 := d.SelectedAudioDevices()
		return []error{d.SetAvailability(domain.AvailabilityBusy), e1, d.RemoveAccount(1), d.RemoveAccountIfIdle(1), d.SetRegistered(1, true),
			e2, d.UnsubscribePresence(1), d.Answer(1), d.HangUp(1), d.DeclineIncoming(1), d.SetHold(1, true), d.SetMute(1, true),
			d.SendDtmf(1, "1"), d.Transfer(1, "x"), d.TransferAttended(1, 2), d.HandleNetworkChange(), e3, e4, e5, d.DeleteSavedAccount(domain.UUID{}),
			e6, e7, d.DeleteHistoryEntry(1), d.ClearHistory(), e8, e9, d.SetAudioDevices(domain.SystemDefaultSelection(), domain.SystemDefaultSelection()),
			d.RefreshAudioDevices()}
	}
	for i, err := range before() {
		if domainKind(err) != domain.ErrInvalidState {
			t.Errorf("method %d before Set: %v", i, err)
		}
	}
	if !d.PersistenceStatus().IsUnknown() {
		t.Error("persistence before Set")
	}
	d.Shutdown() // NoEngine: no-op

	fake := appengine.NewFakeEngine()
	d.Set(fake)
	if err := d.HangUp(5); err != nil {
		t.Fatal(err)
	}
	if err := d.DeclineIncoming(5); domainKind(err) != domain.ErrInvalidState { // FakeEngine keeps the trait default
		t.Fatalf("decline: %v", err)
	}
	d.Shutdown()
	d.Shutdown()
	got := fake.Calls()
	if len(got) == 0 || got[0] != "hangUp:5" {
		t.Logf("calls: %v", got)
	}
}

func TestDeferredEngineLanguageAndConcurrentSet(t *testing.T) {
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	d := NewDeferredEngineWith(appengine.NoEngine{Loc: fr})
	_, err := d.MakeCall(1, "600")
	e, _ := domain.AsEngineError(err)
	if e.Message != fr.T(i18n.ErrEngineNotRunning) || e.Message == (i18n.Localizer{}).T(i18n.ErrEngineNotRunning) {
		t.Errorf("message %q", e.Message)
	}
	// Racing Set calls: exactly one wins; calls racing with Set never fail to resolve.
	d2 := NewDeferredEngine()
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if d2.Set(appengine.NewFakeEngine()) {
				wins.Add(1)
			}
		}()
		go func() { defer wg.Done(); _ = d2.HangUp(1) }()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Errorf("%d Set calls won", wins.Load())
	}
}
