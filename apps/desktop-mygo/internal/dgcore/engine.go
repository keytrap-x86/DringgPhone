package dgcore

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
)

// Engine is one dg_engine plus the Go side of its callbacks. At most one exists per process
// (ADR 0009); the core answers a second Create with ErrAlreadyExists.
type Engine struct {
	mu        sync.RWMutex // RLock around every dg_* call, Lock around dg_engine_destroy
	ptr       uintptr      // dg_engine*, an opaque C address (not a Go pointer)
	destroyed bool

	handle uintptr
	events *queue[Event]
	evDone chan struct{}   // closed when the event delivery goroutine ended
	logs   *queue[logLine] // nil without OnLog

	onEvent func(Event)
	onLog   func(LogLevel, string)
	onError func(error)

	panics atomic.Uint64

	dead      atomic.Bool // set after dg_engine_destroy returned: the consumer is cut off
	wg        sync.WaitGroup
	goids     [2]atomic.Uint64 // goroutine ids of the delivery goroutines
	destroyM  sync.Mutex       // serialises Destroy
	delivered atomic.Uint64
	drainCut  atomic.Bool // a drain deadline passed before the delivery goroutine finished
}

// newEngine builds the Go side of an engine (queues, handlers) without touching the core.
func newEngine(cfg Config) *Engine {
	e := &Engine{
		events: newQueue(eventQueueLimit, overflowMark, Event{Type: EventOverflow}), evDone: make(chan struct{}),
		onEvent: cfg.OnEvent, onLog: cfg.OnLog, onError: cfg.OnError,
	}
	if cfg.OnLog != nil {
		e.logs = newQueue(logQueueCapacity, dropOldest, logLine{})
	}
	return e
}

// Create makes an engine. Callbacks are registered under a fresh handle BEFORE the C call:
// events (and log lines) can arrive before dg_engine_create returns.
func Create(cfg Config) (*Engine, error) {
	if !isLoaded() {
		return nil, ErrNotLoaded
	}
	if cfg.OnEvent == nil {
		return nil, &Error{Op: "dg_engine_create", Status: ErrInvalidArg, Message: "OnEvent is required"}
	}
	if cfg.LogLevel == 0 {
		cfg.LogLevel = LogInfo // the core's own default for 0; stated here so it does not depend on it
	}
	e := newEngine(cfg)
	e.handle = register(e)
	e.startDelivery()

	cc, keep, err := buildEngineConfig(cfg)
	if err != nil {
		e.shutdownGo()
		return nil, err
	}
	cc.OnEvent, cc.EventUserData = eventCB, e.handle
	if cfg.OnLog != nil {
		cc.OnLog, cc.LogUserData = logCB, e.handle
	}
	var out uintptr
	err = call("dg_engine_create", func() int32 { return api.engineCreate(&cc, &out) })
	runtime.KeepAlive(&cc)
	runtime.KeepAlive(keep)
	if err != nil {
		e.shutdownGo()
		return nil, err
	}
	e.ptr = out
	return e, nil
}

func goid() uint64 {
	var buf [64]byte
	b := buf[:runtime.Stack(buf[:], false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i > 0 {
		b = b[:i]
	}
	id, _ := strconv.ParseUint(string(b), 10, 64)
	return id
}

func (e *Engine) startDelivery() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer close(e.evDone)
		e.goids[0].Store(goid())
		for {
			ev, ok := e.events.pop()
			if !ok {
				return
			}
			if e.dead.Load() {
				return
			}
			e.delivered.Add(1)
			e.safely("OnEvent", func() { e.onEvent(ev) })
		}
	}()
	if e.logs == nil {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.goids[1].Store(goid())
		for {
			l, ok := e.logs.pop()
			if !ok {
				return
			}
			if e.dead.Load() {
				return
			}
			if e.onLog != nil {
				e.safely("OnLog", func() { e.onLog(l.level, l.text) })
			}
		}
	}()
}

// safely runs a consumer handler. Policy for a panic in it: recover (a handler bug must not
// kill the process or the delivery goroutine), count it, report it through OnError (or one
// line on stderr), and carry on with the next item. The item that panicked is not retried.
func (e *Engine) safely(name string, f func()) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		e.panics.Add(1)
		hp := &HandlerPanic{Handler: name, Value: r, Stack: debug.Stack()}
		if e.onError == nil {
			fmt.Fprintf(os.Stderr, "%v\n%s\n", hp, hp.Stack)
			return
		}
		func() {
			defer func() { _ = recover() }()
			e.onError(hp)
		}()
	}()
	f()
}

// shutdownGo cuts the consumer off at once (queued leftovers are discarded) and joins the delivery
// goroutines.
func (e *Engine) shutdownGo() { e.finishDestroy(DestroyOptions{}) }

// finishDestroy is everything after a successful dg_engine_destroy (or the failed Create): no core
// callback can fire any more, the handle is unregistered, log lines are abandoned, and the event queue is
// either abandoned (Drain <= 0) or given o.Drain to reach the consumer; then BeforeJoin runs and the
// delivery goroutines are joined.
func (e *Engine) finishDestroy(o DestroyOptions) {
	unregister(e.handle)
	if e.logs != nil {
		e.logs.close()
	}
	if o.Drain > 0 {
		e.events.closeAfterDrain()
		t := time.NewTimer(o.Drain)
		select {
		case <-e.evDone:
		case <-t.C:
			e.drainCut.Store(true)
		}
		t.Stop()
	}
	e.dead.Store(true)
	e.events.close()
	if o.BeforeJoin != nil {
		o.BeforeJoin()
	}
	e.wg.Wait()
}

func (e *Engine) inHandler() bool {
	id := goid()
	return id == e.goids[0].Load() || id == e.goids[1].Load()
}

// DrainIncomplete reports whether a DestroyWith drain hit its deadline before the delivery goroutine had
// finished: events may have been discarded (it can be pessimistic when the only thing left was the handler
// call that was running at the deadline, which still completes).
func (e *Engine) DrainIncomplete() bool { return e.drainCut.Load() }

// InHandler reports whether the calling goroutine is one of this engine's delivery goroutines (OnEvent /
// OnLog). Destroy and DestroyWith refuse such a caller with ErrReentrantDestroy; a wrapper can ask first to
// avoid taking its own locks in that case.
func (e *Engine) InHandler() bool { return e.inHandler() }

// DestroyOptions tune DestroyWith.
type DestroyOptions struct {
	// Drain is how long events that are still queued when dg_engine_destroy has returned may take to reach
	// OnEvent (in order, the overflow marker included). Zero (Destroy's behaviour) discards them. The wait
	// ends as soon as the queue is empty and the last handler call returned, so a responsive consumer costs
	// nothing; when the deadline passes the rest is discarded. Log lines are never drained.
	Drain time.Duration
	// AfterCore, if set, runs right after dg_engine_destroy SUCCEEDED (never after a failure), before the
	// drain starts: the point from which no core callback can fire any more. A wrapper uses it to start its
	// own deadline.
	AfterCore func()
	// BeforeJoin, if set, runs once after the drain (or at once without one) and BEFORE the delivery
	// goroutines are joined. Use it to unblock an OnEvent that waits for its consumer: the join waits for
	// the handler that is running right now.
	BeforeJoin func()
}

// Destroy stops the engine (hangs up calls, unregisters accounts: bounded wait inside the
// core). It is DestroyWith(DestroyOptions{}). Contract:
//   - events already queued, or emitted by the core DURING destroy, may still be delivered
//     until dg_engine_destroy returns; after Destroy returns nil, no handler is running and none
//     will start: queued leftovers are discarded and late core callbacks (there are none, the
//     core guarantees it) would be dropped by handle;
//   - it waits for a handler that is running right now, so a handler that never returns blocks
//     Destroy;
//   - calling it from OnEvent/OnLog returns ErrReentrantDestroy (hand it to another goroutine);
//   - it is idempotent and safe from several goroutines: later calls wait and return nil;
//   - if dg_engine_destroy FAILS (the header documents DG_ERR_INVALID_STATE when called from
//     the core's event/log thread, which this package already prevents for its own handlers),
//     the error is returned, nothing is torn down, and the engine stays registered and usable:
//     Destroy can be called again. The header does not say the core can be half-destroyed after
//     another failure; if it could, a retry reports it.
func (e *Engine) Destroy() error { return e.DestroyWith(DestroyOptions{}) }

// DestroyWith is Destroy with a bounded drain of the queued events (see DestroyOptions). Everything said
// for Destroy holds; with Drain > 0 the queued events are delivered before it returns, except that a handler
// that does not return within the drain still blocks the join (BeforeJoin is the place to release it).
func (e *Engine) DestroyWith(o DestroyOptions) error {
	if e.inHandler() {
		return ErrReentrantDestroy
	}
	return e.destroyOpts(o, func(ptr uintptr) error {
		return call("dg_engine_destroy", func() int32 { return api.engineDestroy(ptr) })
	})
}

// destroyWith is the decision logic of Destroy with the core call injected (unit-tested with
// a stub).
func (e *Engine) destroyWith(coreDestroy func(ptr uintptr) error) error {
	return e.destroyOpts(DestroyOptions{}, coreDestroy)
}

func (e *Engine) destroyOpts(o DestroyOptions, coreDestroy func(ptr uintptr) error) error {
	e.destroyM.Lock()
	defer e.destroyM.Unlock()
	e.mu.Lock()
	if e.destroyed {
		e.mu.Unlock()
		return nil
	}
	if err := coreDestroy(e.ptr); err != nil {
		e.mu.Unlock()
		return err
	}
	e.destroyed = true
	e.mu.Unlock() // handlers may call Engine methods again (they get ErrDestroyed)
	if o.AfterCore != nil {
		o.AfterCore()
	}
	e.finishDestroy(o)
	return nil
}

// with runs f with the live engine pointer under the read lock.
func (e *Engine) with(op string, f func(p uintptr) int32) error {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.destroyed {
		return ErrDestroyed
	}
	return call(op, func() int32 { return f(e.ptr) })
}

// EventQueueStats reports the event queue: Dropped is the number of events lost because the
// safety cap (100 000 queued events) was reached, Overflows the number of EventOverflow markers
// queued. Both are 0 in normal operation.
func (e *Engine) EventQueueStats() QueueStats { return e.events.stats() }

// LogQueueStats reports the log queue (Dropped = oldest lines overwritten, cap 2048).
func (e *Engine) LogQueueStats() QueueStats {
	if e.logs == nil {
		return QueueStats{}
	}
	return e.logs.stats()
}

// DroppedEvents / DroppedLogs are shorthands for the Dropped counters.
func (e *Engine) DroppedEvents() uint64 { return e.EventQueueStats().Dropped }
func (e *Engine) DroppedLogs() uint64   { return e.LogQueueStats().Dropped }

// HandlerPanics counts panics recovered from OnEvent/OnLog.
func (e *Engine) HandlerPanics() uint64 { return e.panics.Load() }

// Delivered is the number of events handed to OnEvent so far (EventOverflow markers included).
func (e *Engine) Delivered() uint64 { return e.delivered.Load() }

func (e *Engine) NetworkChange() error {
	return e.with("dg_engine_handle_network_change", func(p uintptr) int32 { return api.networkChange(p) })
}
