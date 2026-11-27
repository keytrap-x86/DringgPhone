package app

import (
	"slices"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// The core answers NotFound to an attended transfer when EITHER call is missing. The NotFound must not end the first
// argument: only a call that is really gone (and unverified) ends locally.
func TestAttendedTransferNotFoundDoesNotEndTheWrongCall(t *testing.T) {
	setup := func(t *testing.T) (*harness, *Core) {
		h := newHarness(t)
		c := h.up("--no-os-integration")
		h.waitRunning()
		acc := h.registered("alice")
		h.active(91, acc) // the source
		h.active(92, acc) // the consultation
		return h, c
	}
	attended := func(c *Core) error {
		ch := make(chan error, 1)
		c.TransferAttended(91, 92, func(err error) { ch <- err })
		return <-ch
	}
	t.Run("the reviewer's scenario: source live but unverified, the consultation vanished", func(t *testing.T) {
		h, c := setup(t)
		h.pump.resync() // both unverified
		waitFor(t, "both unverified", 5*time.Second, func() bool { s := c.Snapshot(); return s.Unverified[91] && s.Unverified[92] })
		h.fx.forget(92)
		h.fe.FailNext("transferAttended", domain.NewEngineError(domain.ErrNotFound, "no such call"), 1)
		if err := attended(c); err == nil {
			t.Fatal("the transfer reported success")
		}
		waitFor(t, "the vanished consultation to end", 5*time.Second, func() bool { return c.Snapshot().State.Calls[92].IsEnded() })
		if ci := c.Snapshot().State.Calls[91]; ci.IsEnded() {
			t.Error("the source call was ended by the NotFound of the consultation")
		}
		if !c.Snapshot().Unverified[91] {
			t.Error("the source is still unverified (nothing refreshed it) and must stay hang-up-able")
		}
		h.quit()
	})
	t.Run("the source vanished: the source ends, the consultation stays", func(t *testing.T) {
		h, c := setup(t)
		h.pump.resync()
		waitFor(t, "unverified", 5*time.Second, func() bool { return c.Snapshot().Unverified[91] })
		h.fx.forget(91)
		h.fe.FailNext("transferAttended", domain.NewEngineError(domain.ErrNotFound, "no such call"), 1)
		_ = attended(c)
		waitFor(t, "the source to end", 5*time.Second, func() bool { return c.Snapshot().State.Calls[91].IsEnded() })
		if c.Snapshot().State.Calls[92].IsEnded() {
			t.Error("the consultation was ended")
		}
		h.quit()
	})
	t.Run("both calls are known: nothing ends", func(t *testing.T) {
		h, c := setup(t)
		h.pump.resync()
		waitFor(t, "unverified", 5*time.Second, func() bool { return c.Snapshot().Unverified[91] })
		h.fe.FailNext("transferAttended", domain.NewEngineError(domain.ErrNotFound, "no such call"), 1)
		_ = attended(c)
		if s := c.Snapshot().State; s.Calls[91].IsEnded() || s.Calls[92].IsEnded() {
			t.Error("a call ended although the engine knows both")
		}
		h.quit()
	})
	t.Run("a verified call is never ended by a NotFound", func(t *testing.T) {
		h, c := setup(t)
		h.pump.resync()
		waitFor(t, "unverified", 5*time.Second, func() bool { return c.Snapshot().Unverified[92] })
		acc, _ := c.Snapshot().State.Calls[92].Account.Get()
		h.pump.emit(domain.NewCallStateEvent(92, acc, domain.CallActive, domain.DirectionOutgoing, "sip:bob@127.0.0.1", 200, "")) // verified
		waitFor(t, "verified", 5*time.Second, func() bool { return !c.Snapshot().Unverified[92] })
		h.fx.forget(92)
		h.fe.FailNext("transferAttended", domain.NewEngineError(domain.ErrNotFound, "no such call"), 1)
		_ = attended(c)
		if c.Snapshot().State.Calls[92].IsEnded() {
			t.Error("a verified call was ended by a NotFound")
		}
		h.quit()
	})
}

// The user's way out of an unverified call: the engine is asked to hang up FIRST (a live call really ends); only when the
// engine no longer knows the call does it end locally.
func TestDropUnverifiedTriesTheEngineFirst(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	acc := h.registered("alice")
	h.active(95, acc)
	h.active(96, acc)
	h.pump.resync()
	waitFor(t, "unverified", 5*time.Second, func() bool { s := c.Snapshot(); return s.Unverified[95] && s.Unverified[96] })
	// call 95 is still alive in the engine: the hang-up goes to the engine, nothing is ended locally
	ch := make(chan error, 1)
	c.DropUnverified(95, func(err error) { ch <- err })
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.fe.Calls(), "hangUp:95") {
		t.Errorf("the engine was not asked: %v", h.fe.Calls())
	}
	if c.Snapshot().State.Calls[95].IsEnded() {
		t.Error("a purely local end: the engine's Ended event decides for a live call")
	}
	// call 96 is gone in the engine: the hang-up fails with NotFound and the call ends locally
	h.fe.FailOp("hangUp", notFoundErr())
	c.DropUnverified(96, func(err error) { ch <- err })
	<-ch
	waitFor(t, "the lost call to end", 5*time.Second, func() bool { return c.Snapshot().State.Calls[96].IsEnded() })
	h.quit()
}

func notFoundErr() domain.Option[domain.EngineError] {
	return domain.Some(domain.NewEngineError(domain.ErrNotFound, "no such call"))
}
