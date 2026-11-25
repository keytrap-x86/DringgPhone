// Package async holds the one pattern the views use to publish results from another thread
// or goroutine: hand a function to the window (mygo.Window.Update runs it on the UI thread
// and redraws) and drop it if the target is gone. It mirrors the pattern of the sibling
// project's internal/async (Dringg apps/desktop-native), reduced to what the core bridge needs. latest.go adds the Latest/Run
// generation pattern for "newest result wins" work.
package async

import "sync/atomic"

// Updater is what a window offers: run fn on the UI thread and redraw. *mygo.Window
// satisfies it.
type Updater interface{ Update(fn func()) }

// Sink forwards values to the UI thread through an Updater. Close makes later values
// disappear; a value already queued in the window is dropped when it finally runs, because
// the apply function checks the flag on the UI thread. Safe for concurrent use.
type Sink[T any] struct {
	u      Updater
	apply  func(T)
	closed atomic.Bool
}

// NewSink: apply always runs on the UI thread, never on the calling goroutine.
func NewSink[T any](u Updater, apply func(T)) *Sink[T] { return &Sink[T]{u: u, apply: apply} }

// Send can be called from any goroutine (typically the dgcore delivery goroutine).
func (s *Sink[T]) Send(v T) {
	if s.closed.Load() {
		return
	}
	s.u.Update(func() {
		if !s.closed.Load() {
			s.apply(v)
		}
	})
}

// Close stops delivery for good (window shutdown). Idempotent.
func (s *Sink[T]) Close() { s.closed.Store(true) }
