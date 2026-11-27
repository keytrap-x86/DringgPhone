package dgcore

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Tests of Destroy's bounded drain (DestroyWith). Stub tests need no core library; the last one drives the
// real core.

// stubEngine is an engine without a core: events are pushed by hand, the "core destroy" is a stub.
func stubEngine(t *testing.T, onEvent func(Event)) *Engine {
	t.Helper()
	e := newEngine(Config{OnEvent: onEvent})
	e.ptr = 0xABC
	e.handle = register(e)
	e.startDelivery()
	t.Cleanup(func() { e.shutdownGo() })
	return e
}

func TestDestroyWithDrainDeliversQueuedEventsInOrderThenReturns(t *testing.T) {
	gate := make(chan struct{})
	var mu sync.Mutex
	var got []int32
	entered := make(chan struct{}, 1)
	e := stubEngine(t, func(ev Event) {
		if ev.AccountID == 1 { // the first event holds the consumer while the others queue up
			entered <- struct{}{}
			<-gate
		}
		mu.Lock()
		got = append(got, ev.AccountID)
		mu.Unlock()
	})
	for i := int32(1); i <= 50; i++ {
		e.events.push(Event{Type: EventRegState, AccountID: i})
	}
	<-entered
	time.AfterFunc(50*time.Millisecond, func() { close(gate) })
	start := time.Now()
	err := e.destroyOpts(DestroyOptions{Drain: 5 * time.Second}, func(uintptr) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a responsive consumer must end the drain early, took %v", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 50 {
		t.Fatalf("delivered %d of 50", len(got))
	}
	for i, v := range got {
		if v != int32(i+1) {
			t.Fatalf("order broken at %d: %v", i, got)
		}
	}
	if lookup(e.handle) != nil || !e.destroyed {
		t.Error("handle must be unregistered")
	}
}

func TestDestroyWithDrainIsBoundedByTheDeadlineForAStuckConsumer(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	var delivered int
	var mu sync.Mutex
	e := stubEngine(t, func(ev Event) {
		mu.Lock()
		delivered++
		mu.Unlock()
		select {
		case entered <- struct{}{}:
		default:
		}
		<-gate
	})
	for i := int32(1); i <= 10; i++ {
		e.events.push(Event{Type: EventRegState, AccountID: i})
	}
	<-entered
	released := make(chan struct{})
	start := time.Now()
	done := make(chan error, 1)
	go func() {
		done <- e.destroyOpts(DestroyOptions{Drain: 100 * time.Millisecond, BeforeJoin: func() { close(released); close(gate) }},
			func(uintptr) error { return nil })
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stuck consumer blocked Destroy beyond the deadline although BeforeJoin released it")
	}
	select {
	case <-released:
	default:
		t.Fatal("BeforeJoin did not run")
	}
	if d := time.Since(start); d < 90*time.Millisecond || d > 2*time.Second {
		t.Errorf("took %v, want about the 100 ms deadline", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if delivered != 1 {
		t.Errorf("delivered %d: after the deadline the rest is discarded", delivered)
	}
}

func TestDestroyWithZeroDrainDiscardsAndRunsBeforeJoin(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	var n int
	var mu sync.Mutex
	e := stubEngine(t, func(Event) {
		mu.Lock()
		n++
		mu.Unlock()
		select {
		case entered <- struct{}{}:
		default:
		}
		<-gate
	})
	for i := int32(1); i <= 5; i++ {
		e.events.push(Event{Type: EventRegState, AccountID: i})
	}
	<-entered
	if err := e.destroyOpts(DestroyOptions{BeforeJoin: func() { close(gate) }}, func(uintptr) error { return nil }); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if n != 1 {
		t.Errorf("delivered %d, want 1 (queued leftovers discarded)", n)
	}
}

// Real core: removing an account and destroying with a drain delivers the final registration event
// (RegNone) that Destroy() alone loses when the consumer is slow.
func TestRealCoreDestroyWithDrainDeliversTheFinalRegistrationEvent(t *testing.T) {
	requireLib(t)
	var mu sync.Mutex
	var evs []Event
	var eng atomic.Pointer[Engine]
	var once sync.Once
	cfg := Config{NullAudio: true, DBPath: filepath.Join(t.TempDir(), "d.db"), OnEvent: func(ev Event) {
		// A consumer that is stuck until dg_engine_destroy has returned (Destroy holds the write lock around
		// it), so every later event is still QUEUED in dgcore when destroy returns.
		once.Do(func() { time.Sleep(50 * time.Millisecond); en := eng.Load(); en.mu.RLock(); en.mu.RUnlock() })
		mu.Lock()
		evs = append(evs, ev)
		mu.Unlock()
	}}
	e, err := Create(cfg)
	if err != nil {
		t.Fatal(err)
	}
	eng.Store(e)
	id, err := e.AccountAdd(AccountConfig{Username: "bob", Domain: "127.0.0.1:1", Transport: TransportTCP, RegisterOnAdd: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.AccountRemove(id); err != nil {
		t.Fatal(err)
	}
	before := Stats().EventsFromCore
	if err := e.DestroyWith(DestroyOptions{Drain: 3 * time.Second}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if uint64(len(evs)) != e.Delivered() {
		t.Errorf("delivered counter %d, consumer saw %d", e.Delivered(), len(evs))
	}
	last := Event{}
	for _, ev := range evs {
		if ev.Type == EventRegState && ev.AccountID == id {
			last = ev
		}
	}
	t.Logf("%d events reached the consumer (core emitted %d in total, %d after the baseline)", len(evs), Stats().EventsFromCore, Stats().EventsFromCore-before)
	if last.Type != EventRegState || last.RegState != RegNone {
		t.Errorf("the final registration event of the removed account did not arrive: %+v (all: %+v)", last, evs)
	}
}
