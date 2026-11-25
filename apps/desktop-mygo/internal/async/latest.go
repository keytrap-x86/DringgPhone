// Latest and Run are the generation-counted pattern every view uses to run slow
// work off the UI thread and publish the result back: goroutine +
// Window.Update + a generation counter that drops results of superseded or
// cancelled work (copied from the sibling project's internal/async).
//
// Ownership: a Latest belongs to one piece of view state (one list, one
// check). Begin starts a new generation and cancels the previous one's
// context. Close (or Cancel) at window shutdown cancels the running work; a
// result that arrives afterwards is dropped because its generation is stale.
// All methods are safe for concurrent use. apply always runs on the UI thread
// (through Updater.Update), never on the worker goroutine. Sink (async.go) is
// the other mechanism: a stream of events instead of one latest result.

package async

import (
	"context"
	"sync"
)

// Latest tracks the newest generation of one kind of work.
type Latest struct {
	mu     sync.Mutex
	gen    uint64
	cancel context.CancelFunc
	closed bool
}

// Begin starts a new generation: it cancels the previous context and returns
// the new one with its generation number. After Close it returns a cancelled
// context.
func (l *Latest) Begin(parent context.Context) (context.Context, uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
	l.gen++
	ctx, cancel := context.WithCancel(parent)
	if l.closed {
		cancel()
	}
	l.cancel = cancel
	return ctx, l.gen
}

// Current reports whether gen is still the newest generation and the Latest
// is open. Check it on the UI thread before touching state.
func (l *Latest) Current(gen uint64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.closed && gen == l.gen
}

// Cancel invalidates the running generation without closing: later Begin calls
// still work. Idempotent.
func (l *Latest) Cancel() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gen++
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
}

// Close cancels the running work for good (window shutdown). Idempotent.
func (l *Latest) Close() {
	l.mu.Lock()
	l.closed = true
	l.mu.Unlock()
	l.Cancel()
}

// Run executes work on a new goroutine under a fresh generation and, if the
// generation is still the newest when it returns, calls apply on the UI
// thread with the result. A superseded or closed Latest drops the result and
// never calls apply. work must stop when its context is cancelled.
func Run[T any](u Updater, l *Latest, parent context.Context, work func(context.Context) (T, error), apply func(T, error)) {
	ctx, gen := l.Begin(parent)
	go func() {
		v, err := work(ctx)
		u.Update(func() {
			if l.Current(gen) {
				apply(v, err)
			}
		})
	}()
}
