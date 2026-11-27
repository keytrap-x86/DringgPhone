package uitest

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// spyT records a Fatalf and stops the goroutine, so the test can look at what the guard said.
type spyT struct {
	testing.TB
	msgs []string
}

type stop struct{}

func (s *spyT) Helper() {}
func (s *spyT) Fatalf(format string, a ...any) {
	s.msgs = append(s.msgs, format)
	panic(stop{})
}
func (s *spyT) Fatal(a ...any) {
	s.msgs = append(s.msgs, "fatal")
	panic(stop{})
}

func trip(t *testing.T, name string, work func(f *Fake)) []string {
	t.Helper()
	spy := &spyT{TB: t}
	f := NewFake(spy, "en")
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stop); !ok {
					panic(r)
				}
			}
		}()
		work(f)
	}()
	return spy.msgs
}

// The UI-goroutine guard (Fake.OnUI): UI work that reaches the engine, changes the store through Store() or runs a lane job fails the
// test; UI work that only reads passes.
func TestUIGoroutineGuard(t *testing.T) {
	if got := trip(t, "read", func(f *Fake) { f.OnUI("a read", func() { _ = f.Snapshot(); _ = f.Store().State() }) }); len(got) != 0 {
		t.Errorf("a pure read failed: %v", got)
	}
	if got := trip(t, "mutator", func(f *Fake) {
		f.OnUI("a mutator", func() { f.Store().SetNetwork(platform.NetworkOffline) })
	}); len(got) != 1 {
		t.Errorf("a store mutator reached through Store() was not caught: %v", got)
	}
	if got := trip(t, "engine", func(f *Fake) {
		a, _ := f.AddAccount("Office", "alice", "sip.example.org")
		f.Register(a)
		f.OnUI("an engine call", func() { _, _ = f.Store().PlaceCall("602", domain.None[domain.UUID]()) })
	}); len(got) == 0 {
		t.Errorf("an engine call was not caught")
	}
	if got := trip(t, "lane", func(f *Fake) {
		f.SubmitCall(nil)
		f.callQ = append(f.callQ[:0], func() {})
		f.OnUI("a lane job", func() { f.RunLanes() })
	}); len(got) != 1 {
		t.Errorf("a lane job on the UI goroutine was not caught: %v", got)
	}
	// work done outside a UI phase is the lanes' (and the test's) own and is allowed
	if got := trip(t, "outside", func(f *Fake) { f.Store().SetNetwork(platform.NetworkOffline); f.Publish() }); len(got) != 0 {
		t.Errorf("a change outside the UI phase failed: %v", got)
	}
}
