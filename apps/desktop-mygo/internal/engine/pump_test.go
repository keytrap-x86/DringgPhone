package engine

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/dgcore"
)

// recorderSink records what the pump hands over, in order.
type recorderSink struct {
	mu      sync.Mutex
	log     []string // "ev:<type>" / "resync" / "obs"
	events  []domain.Event
	resyncs int
	notify  chan struct{}
}

func newRecorderSink() *recorderSink { return &recorderSink{notify: make(chan struct{}, 1024)} }

func (r *recorderSink) sink() Sink {
	return Sink{
		Event: func(e domain.Event) bool {
			r.mu.Lock()
			r.events = append(r.events, e)
			r.log = append(r.log, "ev")
			r.mu.Unlock()
			r.notify <- struct{}{}
			return true
		},
		Resync: func() {
			r.mu.Lock()
			r.resyncs++
			r.log = append(r.log, "resync")
			r.mu.Unlock()
			r.notify <- struct{}{}
		},
	}
}

func (r *recorderSink) waitLog(t *testing.T, n int) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		r.mu.Lock()
		l := len(r.log)
		r.mu.Unlock()
		if l >= n {
			return
		}
		select {
		case <-r.notify:
		case <-deadline:
			t.Fatalf("only %d of %d entries", l, n)
		}
	}
}

func reg(account int32, st dgcore.RegState, sip int32, reason string) dgcore.Event {
	return dgcore.Event{Type: dgcore.EventRegState, AccountID: account, RegState: st, SIPStatus: sip, Reason: reason}
}

// Rust: lib.rs::event_pump_applies_in_order_and_ends_on_disconnect
// Parity: ENG-004, ENG-024.
func TestEventPumpAppliesInOrderAndEndsOnDisconnect(t *testing.T) {
	pump := NewPump(nil)
	st := state.NewAppState()
	var mu sync.Mutex
	if !pump.Start(Sink{Resync: noResync, Event: func(e domain.Event) bool {
		mu.Lock()
		st = state.Reduce(st, e, 0)
		mu.Unlock()
		return true
	}}) {
		t.Fatal("Start")
	}
	pump.put(reg(5, dgcore.RegInProgress, 0, ""))
	pump.put(reg(5, dgcore.RegRegistered, 200, "OK"))
	pump.finish() // the engine shut down: the channel disconnects
	if !pump.Join(5 * time.Second) {
		t.Fatal("pump did not end after disconnect")
	}
	mu.Lock()
	defer mu.Unlock()
	if got := st.Accounts[5].Registration; got != domain.RegistrationRegistered {
		t.Fatalf("state: %v", got)
	}
	if s := pump.Stats(); s.Mapped != 2 || s.Resyncs != 0 || s.Dropped != 0 {
		t.Errorf("%+v", s)
	}
}

func TestPumpBuffersBeforeStartDeliversInOrderAndDrainsOnFinish(t *testing.T) {
	pump := NewPump(nil)
	for i := int32(1); i <= 10; i++ { // before any sink exists: nothing is lost
		pump.put(reg(i, dgcore.RegFailed, 503, "x"))
	}
	if pump.Stats().Buffered != 10 {
		t.Fatalf("buffered %d", pump.Stats().Buffered)
	}
	r := newRecorderSink()
	obs := 0
	s := r.sink()
	s.Observer = func(domain.Event) { obs++ }
	pump.Start(s)
	pump.put(reg(11, dgcore.RegNone, 0, ""))
	pump.finish() // drained before the goroutine ends, as an mpsc channel is
	if !pump.Join(5 * time.Second) {
		t.Fatal("join")
	}
	if len(r.events) != 11 || obs != 11 {
		t.Fatalf("delivered %d, observed %d", len(r.events), obs)
	}
	for i, e := range r.events {
		if e.(domain.RegistrationEvent).Account != domain.AccountID(i+1) {
			t.Fatalf("order broken at %d: %+v", i, e)
		}
	}
	if pump.Start(r.sink()) {
		t.Error("a second Start must be ignored")
	}
}

// The overflow marker of dgcore becomes Sink.Resync, in order, once, and never a domain event.
func TestOverflowMarkerBecomesAnInOrderResyncNotAnEvent(t *testing.T) {
	pump := NewPump(nil)
	r := newRecorderSink()
	pump.Start(r.sink())
	pump.put(reg(1, dgcore.RegInProgress, 0, ""))
	pump.put(dgcore.Event{Type: dgcore.EventOverflow})
	pump.put(reg(1, dgcore.RegFailed, 503, "after the gap"))
	pump.put(dgcore.Event{Type: dgcore.EventOverflow}) // a second episode is a second signal
	pump.finish()
	if !pump.Join(5 * time.Second) {
		t.Fatal("join")
	}
	if want := []string{"ev", "resync", "ev", "resync"}; !reflect.DeepEqual(r.log, want) {
		t.Fatalf("order %v, want %v", r.log, want)
	}
	for _, e := range r.events {
		if _, unk := e.(domain.UnknownEvent); unk {
			t.Errorf("the marker leaked as %+v", e)
		}
	}
	if s := pump.Stats(); s.Resyncs != 2 || s.Mapped != 2 {
		t.Errorf("%+v", s)
	}
}

func noResync() {}

// A sink without Resync is refused loudly: an overflow must never be consumed silently.
func TestStartPanicsWithoutResyncAndNothingStarts(t *testing.T) {
	pump := NewPump(nil)
	func() {
		defer func() {
			r, _ := recover().(string)
			if !contains(r, "Sink.Resync") || !contains(r, "overflow") {
				t.Errorf("panic value %q must name Sink.Resync and the overflow", r)
			}
		}()
		pump.Start(Sink{Event: func(domain.Event) bool { return true }})
		t.Error("Start without Resync must panic")
	}()
	if pump.started.Load() {
		t.Error("the refused Start must not start the pump")
	}
	if pump.Start(Sink{Resync: noResync}) {
		t.Error("a sink without Event is refused")
	}
	if !pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool { return true }}) {
		t.Error("a valid Start after a refused one works")
	}
	pump.finish()
	pump.Join(5 * time.Second)
}

// Back-pressure and the marker path with a STUB source (the test plays dgcore's delivery goroutine by calling
// pump.put; dgcore's real queue cap is exercised by dgcore's TestEngineOverflowDeliversOneInBandMarker): a
// stuck sink makes the producer wait instead of dropping or growing a queue, nothing is lost, and the marker
// that dgcore would insert after the last accepted event arrives as one Resync at the right position.
func TestStuckSinkBackPressuresAndLosesNothingBelowTheCapThenResyncs(t *testing.T) {
	pump := NewPump(nil)
	gate := make(chan struct{})
	r := newRecorderSink()
	s := r.sink()
	first := true
	inner := s.Event
	s.Event = func(e domain.Event) bool {
		if first {
			first = false
			<-gate
		}
		return inner(e)
	}
	pump.Start(s)
	// The producer (dgcore's delivery goroutine) must block once the channel is full, not drop and not grow.
	produced := make(chan int)
	go func() {
		n := 0
		for i := int32(1); i <= pumpBuffer+50; i++ {
			pump.put(reg(i, dgcore.RegFailed, 503, ""))
			n++
		}
		produced <- n
	}()
	select {
	case <-produced:
		t.Fatal("the producer must wait while the sink is stuck")
	case <-time.After(200 * time.Millisecond):
	}
	for deadline := time.Now().Add(10 * time.Second); pump.Stats().Buffered != pumpBuffer; {
		if time.Now().After(deadline) {
			t.Fatalf("buffered %d, want a full channel of %d", pump.Stats().Buffered, pumpBuffer)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(gate)
	if n := <-produced; n != pumpBuffer+50 {
		t.Fatalf("produced %d", n)
	}
	pump.put(dgcore.Event{Type: dgcore.EventOverflow})
	pump.finish()
	if !pump.Join(10 * time.Second) {
		t.Fatal("join")
	}
	if len(r.events) != pumpBuffer+50 || r.resyncs != 1 || r.log[len(r.log)-1] != "resync" || pump.Stats().Dropped != 0 {
		t.Fatalf("events %d resyncs %d dropped %d", len(r.events), r.resyncs, pump.Stats().Dropped)
	}
}

// Parity: ENG-024.
func TestSinkReturningFalseEndsThePumpAndLaterEventsAreDroppedWithoutBlocking(t *testing.T) {
	pump := NewPump(nil)
	n := 0
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool { n++; return n < 2 }})
	for i := int32(1); i <= 3*pumpBuffer; i++ { // never blocks forever although nobody consumes any more
		pump.put(reg(i, dgcore.RegFailed, 0, ""))
	}
	if !pump.Join(5 * time.Second) {
		t.Fatal("the pump must end when the consumer is gone")
	}
	if n != 2 {
		t.Errorf("sink called %d times", n)
	}
	if pump.Stats().Dropped == 0 {
		t.Error("events after the end must be counted as dropped")
	}
}

func TestSinkPanicIsRecoveredReportedAndThePumpContinues(t *testing.T) {
	var errs []error
	pump := NewPump(func(err error) { errs = append(errs, err) })
	got := 0
	pump.Start(Sink{Resync: noResync, Event: func(e domain.Event) bool {
		got++
		if got == 1 {
			panic("sink bug")
		}
		return true
	}})
	pump.put(reg(1, dgcore.RegFailed, 0, "secret-looking-reason"))
	pump.put(reg(2, dgcore.RegFailed, 0, ""))
	pump.finish()
	if !pump.Join(5*time.Second) || got != 2 || pump.Stats().Panics != 1 || len(errs) != 1 {
		t.Fatalf("got %d panics %d errs %v", got, pump.Stats().Panics, errs)
	}
	if msg := errs[0].Error(); !contains(msg, "sink bug") || contains(msg, "secret-looking-reason") {
		t.Errorf("report: %q", msg)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestReleaseUnblocksAProducerAndIsPermanent(t *testing.T) {
	pump := NewPump(nil) // no consumer: the channel fills
	for i := int32(0); i < pumpBuffer; i++ {
		pump.put(reg(i, dgcore.RegNone, 0, ""))
	}
	done := make(chan struct{})
	go func() { pump.put(reg(999, dgcore.RegNone, 0, "")); close(done) }()
	select {
	case <-done:
		t.Fatal("put must wait while the channel is full")
	case <-time.After(100 * time.Millisecond):
	}
	pump.release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("release must unblock the producer")
	}
	if pump.Stats().Dropped != 1 {
		t.Errorf("dropped %d", pump.Stats().Dropped)
	}
	pump.release() // idempotent
	pump.put(reg(1000, dgcore.RegNone, 0, ""))
	if pump.Stats().Dropped != 2 {
		t.Errorf("after release a full channel drops, for good: %d", pump.Stats().Dropped)
	}
}

// Parity: ENG-004.
func TestJoinOnANeverStartedPumpAndOnATimeout(t *testing.T) {
	if !NewPump(nil).Join(time.Millisecond) {
		t.Error("nothing to wait for")
	}
	pump := NewPump(nil)
	hold := make(chan struct{})
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool { <-hold; return true }})
	pump.put(reg(1, dgcore.RegNone, 0, ""))
	time.Sleep(50 * time.Millisecond)
	if pump.Join(50 * time.Millisecond) {
		t.Error("a stuck handler makes Join time out")
	}
	close(hold)
	pump.finish()
	if !pump.Join(5 * time.Second) {
		t.Error("Join after the handler returned")
	}
	pump.finish() // idempotent
}

func TestSinkMayShutDownTheEngineWithoutDeadlockingTheHandOff(t *testing.T) {
	// The sink runs on the pump goroutine; Shutdown (release -> destroy -> finish) called from there must not
	// wait for the pump to drain. Simulated with a stub destroy that keeps producing, like the core emitting
	// events while it tears calls down.
	pump := NewPump(nil)
	produced := make(chan struct{})
	var once sync.Once
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool {
		once.Do(func() { shutdownFromSink(pump, produced) })
		return true
	}})
	pump.put(reg(1, dgcore.RegNone, 0, ""))
	if !pump.Join(10 * time.Second) {
		t.Fatal("deadlock: the producer waited for a pump goroutine that waits for the producer")
	}
}

func shutdownFromSink(pump *Pump, produced chan struct{}) {
	{
		pump.release()
		go func() { // dg_engine_destroy waiting for the handler that produces
			for i := int32(0); i < 3*pumpBuffer; i++ {
				pump.put(reg(i, dgcore.RegNone, 0, ""))
			}
			close(produced)
		}()
		<-produced // "destroy" returns only after its handler finished
		pump.finish()
	}
}

func TestHandlerErrorsAreNotLostWhenOnErrorIsNil(t *testing.T) {
	pump := NewPump(nil)
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool { panic(errors.New("x")) }})
	pump.put(reg(1, dgcore.RegNone, 0, ""))
	pump.finish()
	if !pump.Join(5*time.Second) || pump.Stats().Panics != 1 {
		t.Fatalf("%+v", pump.Stats())
	}
}
