package engine

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/dgcore"
)

// pumpBuffer is the capacity of the hand-off channel between dgcore's delivery goroutine and the pump
// goroutine. It is a hand-off, not a queue: when the sink is slow it fills, dgcore's delivery goroutine
// waits, and the events pile up in dgcore's queue (growable up to 100 000, then ONE overflow marker).
const pumpBuffer = 256

// Sink is the consumer of the pump (in Rust: the Store behind a Weak reference, plus the observer).
type Sink struct {
	// Event applies one mapped event. Called serially, in core order, on the pump goroutine. It may call
	// CoreEngine methods, including Shutdown. Returning false means "the consumer is gone" (Rust: the weak
	// Store reference no longer upgrades): the pump ends and later events are dropped.
	Event func(domain.Event) bool
	// Resync is called, in order, where events were LOST (dgcore's overflow marker: its queue hit the safety
	// cap because the sink did not keep up). REQUIRED: [Pump.Start] panics without it, so that an overflow
	// can never be consumed silently. State derived from events may be stale: apply the policy of
	// [ResyncAfterLoss] (re-read saved accounts, history and devices; HandleNetworkChange so the core reports
	// every registration again; treat every tracked call as unverified, the ABI cannot list calls).
	Resync func()
	// Observer sees every mapped event after Event returned (autopilot trace). Optional.
	Observer func(domain.Event)
}

// Pump is the port of Rust's EventPump: ONE goroutine that receives the binding's events (here: from
// dgcore's delivery goroutine through a bounded channel), maps them and calls the sink in order.
//
// Lifecycle: NewPump is created together with the engine ([Create] does it), [Pump.Start] attaches the sink
// (events before it wait), [Pump.Join] waits for the goroutine after the engine was shut down.
type Pump struct {
	in   chan dgcore.Event
	done chan struct{} // closed when the pump goroutine ended

	mu       sync.Mutex // guards gate
	gate     chan struct{}
	draining atomic.Bool // producers must not wait: release was called (PERMANENT, see release)
	gone     atomic.Bool // the sink returned false: events are dropped for good
	closed   atomic.Bool // in was closed (after a successful Destroy)

	started atomic.Bool
	goid    atomic.Uint64 // goroutine id of the pump goroutine (0 before Start)
	onError func(error)

	dropped  atomic.Uint64
	resyncs  atomic.Uint64
	mapped   atomic.Uint64
	panics   atomic.Uint64
	stopOnce sync.Once
}

// NewPump returns a pump that has no sink yet. onError (optional) hears about a panic of the sink.
func NewPump(onError func(error)) *Pump {
	return &Pump{in: make(chan dgcore.Event, pumpBuffer), done: make(chan struct{}), gate: make(chan struct{}), onError: onError}
}

// put is dgcore's OnEvent handler (the producer side). It runs on dgcore's delivery goroutine and waits only
// while the hand-off channel is full and neither a shutdown nor the loss of the sink released it.
func (p *Pump) put(ev dgcore.Event) {
	if p.closed.Load() || p.gone.Load() {
		p.dropped.Add(1)
		return
	}
	select {
	case p.in <- ev:
		return
	default:
	}
	if p.draining.Load() {
		p.dropped.Add(1)
		return
	}
	p.mu.Lock()
	g := p.gate
	p.mu.Unlock()
	select {
	case p.in <- ev:
	case <-g:
		p.dropped.Add(1)
	}
}

// release stops producers from waiting: a put that finds the channel full drops the event instead (counted)
// and every put that already waits is woken. It is PERMANENT, on purpose: CoreEngine.Shutdown calls it only
// from dgcore's BeforeJoin hook, i.e. after dg_engine_destroy SUCCEEDED, so the engine is gone for good and
// nothing may wait for the consumer again. (An earlier design released before destroy and re-armed after a
// failed one; two concurrent Shutdowns could then re-arm behind the other's release and leave the delivery
// goroutine waiting on a stuck sink. There is no re-arm any more, so that interleaving does not exist.)
func (p *Pump) release() {
	p.draining.Store(true)
	p.closeGate()
}

// closeGate wakes every producer waiting on the current gate (idempotent).
func (p *Pump) closeGate() {
	p.mu.Lock()
	select {
	case <-p.gate:
	default:
		close(p.gate)
	}
	p.mu.Unlock()
}

// finish closes the hand-off after a SUCCESSFUL destroy. INVARIANT: the channel is closed only after dgcore's
// delivery goroutine (the only sender, via put) has been joined by DestroyWith, so no send can race the
// close; finish must never be called while a producer can still run. The pump goroutine drains what is
// buffered, then ends (Rust: a disconnected channel is drained before recv fails).
func (p *Pump) finish() {
	p.stopOnce.Do(func() {
		p.closed.Store(true)
		close(p.in)
	})
}

// Start attaches the sink and starts the pump goroutine. A second call is ignored and returns false, as is
// a sink without Event. A sink without Resync is a programming error and PANICS with a clear message (not an
// error return: callers that ignore the result would otherwise lose overflow notifications silently, and
// the app's wiring runs Start at startup where a panic is found at once). The goroutine ends when the engine
// was shut down and the buffer drained, or when sink.Event returns false.
func (p *Pump) Start(sink Sink) bool {
	if sink.Event == nil {
		return false
	}
	if sink.Resync == nil {
		panic("engine: Pump.Start needs Sink.Resync: dgcore's overflow marker (events were lost) must reach the app, see ResyncAfterLoss")
	}
	if !p.started.CompareAndSwap(false, true) {
		return false
	}
	go p.run(sink)
	return true
}

// onPumpGoroutine reports whether the caller is the pump goroutine (the sink).
func (p *Pump) onPumpGoroutine() bool {
	id := p.goid.Load()
	return id != 0 && id == goroutineID()
}

// goroutineID parses the id of the calling goroutine out of runtime.Stack (diagnostics and re-entrancy
// checks only).
func goroutineID() uint64 {
	var buf [64]byte
	b := bytes.TrimPrefix(buf[:runtime.Stack(buf[:], false)], []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i > 0 {
		b = b[:i]
	}
	id, _ := strconv.ParseUint(string(b), 10, 64)
	return id
}

func (p *Pump) run(sink Sink) {
	defer close(p.done)
	p.goid.Store(goroutineID())
	for ev := range p.in {
		if IsOverflow(ev) {
			p.resyncs.Add(1)
			p.callSafely("Resync", sink.Resync)
			continue
		}
		mapped := MapEvent(ev)
		p.mapped.Add(1)
		more := true
		p.callSafely("Event", func() { more = sink.Event(mapped) })
		if !more {
			p.gone.Store(true)
			p.closeGate() // release a producer that waits on a full channel
			return
		}
		if sink.Observer != nil {
			p.callSafely("Observer", func() { sink.Observer(mapped) })
		}
	}
}

// callSafely runs a sink function. A panic is recovered (a consumer bug must not kill the process or the
// pump), counted, reported through onError (or one line on stderr, no event contents) and the pump goes on
// with the next event; the event that panicked is not retried. (Rust: a panic ends the thread and Join
// reports false.)
func (p *Pump) callSafely(name string, f func()) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		p.panics.Add(1)
		err := fmt.Errorf("engine: panic in the pump's %s: %v\n%s", name, r, debug.Stack())
		if p.onError == nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		func() {
			defer func() { _ = recover() }()
			p.onError(err)
		}()
	}()
	f()
}

// Join waits for the pump goroutine to end (after the engine shut down). Bounded so that a stuck handler
// never hangs quitting: false on timeout. A pump that was never started returns true at once.
func (p *Pump) Join(timeout time.Duration) bool {
	if !p.started.Load() {
		return true
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-p.done:
		return true
	case <-t.C:
		return false
	}
}

// PumpStats are the pump's counters.
type PumpStats struct {
	Mapped   uint64 // events handed to the sink
	Resyncs  uint64 // overflow markers turned into Sink.Resync
	Dropped  uint64 // events dropped because the sink is gone or the engine was shutting down
	Panics   uint64 // recovered sink panics
	Buffered int    // events waiting in the hand-off channel
}

// Stats returns the counters.
func (p *Pump) Stats() PumpStats {
	return PumpStats{Mapped: p.mapped.Load(), Resyncs: p.resyncs.Load(), Dropped: p.dropped.Load(), Panics: p.panics.Load(), Buffered: len(p.in)}
}
