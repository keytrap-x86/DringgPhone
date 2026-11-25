package engine

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/dgcore"
)

// stubSource plays dgcore.Engine for Shutdown: a "core destroy" that can be held and failed, then a delivery
// goroutine that forwards the queued events through Pump.put (exactly what dgcore's OnEvent handler does),
// bounded by the drain, then BeforeJoin and the join.
type stubSource struct {
	pump *Pump

	mu        sync.Mutex // serialises DestroyWith like dgcore's destroyM
	destroyed bool
	queued    []dgcore.Event
	coreErr   error
	coreHold  chan struct{} // if set: closed-on-entry signal is coreEntered, waits for coreGate
	coreEnter chan struct{}
	coreGate  chan struct{}

	handler atomic.Bool // what InHandler reports
	cut     atomic.Bool
	opts    atomic.Pointer[dgcore.DestroyOptions]
}

func (s *stubSource) InHandler() bool       { return s.handler.Load() }
func (s *stubSource) DrainIncomplete() bool { return s.cut.Load() }
func (s *stubSource) DestroyWith(o dgcore.DestroyOptions) error {
	if s.InHandler() {
		return dgcore.ErrReentrantDestroy
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.destroyed {
		return nil
	}
	s.opts.Store(&o)
	if s.coreEnter != nil {
		close(s.coreEnter)
		<-s.coreGate
	}
	if s.coreErr != nil {
		return s.coreErr
	}
	s.destroyed = true
	if o.AfterCore != nil {
		o.AfterCore()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, ev := range s.queued {
			s.pump.put(ev)
		}
	}()
	if o.Drain > 0 {
		t := time.NewTimer(o.Drain)
		select {
		case <-done:
		case <-t.C:
			s.cut.Store(true)
		}
		t.Stop()
	}
	if o.BeforeJoin != nil {
		o.BeforeJoin()
	}
	<-done
	return nil
}

func stubEngineFor(queued int) (*CoreEngine, *stubSource, *Pump) {
	pump := NewPump(nil)
	src := &stubSource{pump: pump}
	for i := 1; i <= queued; i++ {
		src.queued = append(src.queued, reg(int32(i), dgcore.RegFailed, 503, ""))
	}
	return &CoreEngine{src: src, pump: pump}, src, pump
}

// The interleaving of fix 2, deterministic: Shutdown A is inside dg_engine_destroy while a Shutdown from a
// dgcore handler (OnLog) fails with the re-entrant error. Before the fix the failing one re-armed the pump
// after A's release, so the delivery goroutine waited behind the stuck sink and A (and any later Shutdown)
// hung. Now the failing one touches nothing.
func TestConcurrentShutdownFromAHandlerDoesNotRearmBehindTheOthersRelease(t *testing.T) {
	c, src, pump := stubEngineFor(3 * pumpBuffer)
	src.coreEnter, src.coreGate = make(chan struct{}), make(chan struct{})
	gate := make(chan struct{})
	var mu sync.Mutex
	got := 0
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool {
		<-gate // stuck sink
		mu.Lock()
		got++
		mu.Unlock()
		return true
	}})
	aDone := make(chan struct{})
	go func() { c.Shutdown(); close(aDone) }()
	<-src.coreEnter // A is inside the "core destroy"
	src.handler.Store(true)
	c.Shutdown() // B: from a handler thread; fails, must change nothing
	src.handler.Store(false)
	if err := c.ShutdownError(); !errors.Is(err, dgcore.ErrReentrantDestroy) {
		t.Fatalf("ShutdownError while A runs: %v", err)
	}
	if pump.draining.Load() {
		t.Fatal("B must not have touched the pump")
	}
	close(src.coreGate)
	select {
	case <-aDone:
	case <-time.After(ShutdownDrainDeadline + 5*time.Second):
		t.Fatal("Shutdown A hung behind the stuck sink")
	}
	if !pump.draining.Load() {
		t.Error("the successful destroy must have released the producers for good")
	}
	// A later Shutdown (C) returns at once: it neither waits for the stuck sink nor blocks.
	cDone := make(chan struct{})
	go func() { c.Shutdown(); close(cDone) }()
	select {
	case <-cDone:
	case <-time.After(5 * time.Second):
		t.Fatal("second Shutdown blocked forever")
	}
	if err := c.ShutdownError(); err != nil {
		t.Errorf("ShutdownError after a successful shutdown: %v", err)
	}
	// And a handler-thread Shutdown after the real one does not resurrect an error.
	src.handler.Store(true)
	c.Shutdown()
	src.handler.Store(false)
	if err := c.ShutdownError(); err != nil {
		t.Errorf("late handler Shutdown overwrote the result: %v", err)
	}
	close(gate)
	if !pump.Join(10 * time.Second) {
		t.Fatal("join")
	}
}

func TestFailedDestroyLeavesThePumpWaitingAndTheEngineUsable(t *testing.T) {
	c, src, pump := stubEngineFor(0)
	src.coreErr = errors.New("destroy failed")
	c.Shutdown()
	if c.ShutdownError() == nil || pump.draining.Load() || pump.closed.Load() {
		t.Fatalf("a failed destroy must leave pump alone: err=%v draining=%v closed=%v", c.ShutdownError(), pump.draining.Load(), pump.closed.Load())
	}
	src.coreErr = nil
	c.Shutdown()
	if c.ShutdownError() != nil || !pump.closed.Load() {
		t.Errorf("retry: err=%v closed=%v", c.ShutdownError(), pump.closed.Load())
	}
}

func TestShutdownDrainDeliversQueuedEventsInOrderToAResponsiveSinkBeforeReturning(t *testing.T) {
	const n = 3*pumpBuffer + 7 // more than the hand-off holds: back-pressure during the drain
	c, src, pump := stubEngineFor(n)
	var mu sync.Mutex
	var order []int32
	pump.Start(Sink{Resync: noResync, Event: func(e domain.Event) bool {
		time.Sleep(50 * time.Microsecond)
		mu.Lock()
		order = append(order, int32(e.(domain.RegistrationEvent).Account))
		mu.Unlock()
		return true
	}})
	start := time.Now()
	c.Shutdown()
	d := time.Since(start)
	mu.Lock()
	got := append([]int32(nil), order...)
	mu.Unlock()
	if len(got) != n { // no Join: Shutdown itself waited for the sink
		t.Fatalf("delivered %d of %d when Shutdown returned", len(got), n)
	}
	for i, v := range got {
		if v != int32(i+1) {
			t.Fatalf("order broken at %d", i)
		}
	}
	if c.ShutdownDrainIncomplete() || d > ShutdownDrainDeadline {
		t.Errorf("incomplete=%v after %v", c.ShutdownDrainIncomplete(), d)
	}
	if o := src.opts.Load(); o.Drain != ShutdownDrainDeadline || o.BeforeJoin == nil || o.AfterCore == nil {
		t.Errorf("options %+v", o)
	}
	if !pump.Join(time.Second) || pump.Stats().Dropped != 0 {
		t.Errorf("join / dropped %d", pump.Stats().Dropped)
	}
}

// The documented guarantee for a stuck sink: Shutdown returns within the deadline (plus a margin), reports
// the drain incomplete, and Pump.Join is the point after which the sink never runs again.
func TestShutdownWithAStuckSinkIsBoundedAndJoinIsTheEndOfDelivery(t *testing.T) {
	c, _, pump := stubEngineFor(5 * pumpBuffer)
	gate := make(chan struct{})
	var calls atomic.Int64
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool { calls.Add(1); <-gate; return true }})
	start := time.Now()
	c.Shutdown()
	if d := time.Since(start); d > ShutdownDrainDeadline+2*time.Second {
		t.Fatalf("Shutdown took %v with a stuck sink", d)
	}
	if !c.ShutdownDrainIncomplete() {
		t.Error("a stuck sink must be reported as an incomplete drain")
	}
	if pump.Join(50 * time.Millisecond) {
		t.Error("Join must time out while the sink is stuck")
	}
	close(gate) // the sink recovers; events buffered in the pump may still arrive AFTER Shutdown returned
	if !pump.Join(10 * time.Second) {
		t.Fatal("join")
	}
	after := calls.Load()
	time.Sleep(100 * time.Millisecond)
	if calls.Load() != after {
		t.Error("an event reached the sink after Join returned true")
	}
	if after < 1 || after > pumpBuffer+1 {
		t.Errorf("sink saw %d events, want the one in flight plus at most the hand-off's %d", after, pumpBuffer)
	}
}

func TestShutdownFromTheSinkSkipsTheDrain(t *testing.T) {
	c, src, pump := stubEngineFor(5)
	var once sync.Once
	done := make(chan time.Duration, 1)
	pump.Start(Sink{Resync: noResync, Event: func(domain.Event) bool {
		once.Do(func() {
			start := time.Now()
			c.Shutdown()
			done <- time.Since(start)
		})
		return true
	}})
	pump.put(reg(99, dgcore.RegNone, 0, "")) // makes the sink run
	select {
	case d := <-done:
		if d > ShutdownDrainDeadline/2 {
			t.Errorf("Shutdown from the sink took %v: it must not wait for itself", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown from the sink hung")
	}
	if o := src.opts.Load(); o == nil || o.Drain != 0 {
		t.Errorf("options %+v: no drain from the sink", o)
	}
	if !pump.Join(5 * time.Second) {
		t.Fatal("join")
	}
}

// AssertOffUI reaches every EngineClient method of the adapter. The interface is walked by reflection, so a
// method added to appengine.EngineClient without the guard fails here. PersistenceStatus and TLSStatus never
// call the core and are exempt on purpose (the UI may read them); they are listed so that the exemption is a
// decision, and they must NOT fire it.
func TestAssertOffUIIsCalledByEveryEngineClientMethod(t *testing.T) {
	exempt := map[string]bool{"PersistenceStatus": true, "TLSStatus": true}
	type guard struct{}
	var fired atomic.Int64
	c := &CoreEngine{src: &stubSource{}, pump: NewPump(nil), offUI: func() { fired.Add(1); panic(guard{}) }}
	typ := reflect.TypeOf((*appengine.EngineClient)(nil)).Elem()
	rv := reflect.ValueOf(c)
	if typ.NumMethod() < 30 {
		t.Fatalf("interface has %d methods?", typ.NumMethod())
	}
	for i := 0; i < typ.NumMethod(); i++ {
		m := typ.Method(i)
		args := make([]reflect.Value, m.Type.NumIn())
		for j := range args {
			args[j] = reflect.Zero(m.Type.In(j))
		}
		before := fired.Load()
		panicked := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					_, p = r.(guard)
					if !p {
						panic(r) // a different panic: the method ran past the guard
					}
				}
			}()
			rv.MethodByName(m.Name).Call(args)
			return false
		}()
		hit := fired.Load() > before
		switch {
		case exempt[m.Name] && hit:
			t.Errorf("%s is exempt but calls AssertOffUI", m.Name)
		case !exempt[m.Name] && (!hit || !panicked):
			t.Errorf("%s does not call AssertOffUI at its entry", m.Name)
		}
	}
	// nil by default: methods work without it.
	c2 := &CoreEngine{src: &stubSource{}, pump: NewPump(nil)}
	c2.assertOffUI()
}
