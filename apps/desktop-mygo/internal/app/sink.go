package app

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/engine"
)

// asStartError is errors.As for *engine.StartError.
func asStartError(err error, target **engine.StartError) bool { return errors.As(err, target) }

// tracer prints the `--trace` lines: `[ 1.234s trace] event <GoSyntax>`. Events carry no secret (a password only ever
// travels as an argument of AddAccount), and a remote string is printed in Go syntax (quoted, escaped): data, never a
// way to forge a log line.
type tracer struct {
	mu      sync.Mutex
	w       io.Writer
	now     func() time.Time
	started time.Time
}

func (t *tracer) line(kind, text string) {
	if t == nil {
		return
	}
	text = strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(text)
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Fprintf(t.w, "[%6.3fs %s] %s\n", t.now().Sub(t.started).Seconds(), kind, text)
}

// event prints one core event.
func (t *tracer) event(e domain.Event) {
	if t == nil {
		return
	}
	t.line("trace", fmt.Sprintf("event %#v", e))
}

// autopilotLog is the log of the autopilot steps: always printed (Rust prints them without --trace).
func (c *Core) autopilotLog(format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	if c.trace != nil {
		c.trace.line("autopilot", line)
		return
	}
	(&tracer{w: c.deps.Stderr, now: c.deps.Now, started: c.deps.Started}).line("autopilot", line)
}

// sink is the consumer of the event pump (Rust `EventPump` over a weak store). It runs on the pump goroutine, serially,
// in core order, and is neither the core's thread nor the UI goroutine.
func (c *Core) sink() engine.Sink {
	return engine.Sink{
		Event: func(e domain.Event) bool {
			c.noteEvent(e)
			c.store.ApplyEvent(e)
			return !c.exited.Load()
		},
		Resync:   c.onResync,
		Observer: c.trace.event,
	}
}

// noteEvent verifies a call that the core reported on after an event loss. ONLY a call-state event does: it refreshes the
// whole state of the call (state, direction, account). A media, DTMF or transfer event proves that the call existed a moment
// ago, not that the state held for it (a lost Ended or state change is not repaired by it), so it leaves the call unverified.
func (c *Core) noteEvent(e domain.Event) {
	if ev, ok := e.(domain.CallStateEvent); ok && c.unv.verify(ev.Call) {
		c.signalUI() // the unverified set is part of the publication
	}
}

// ResyncInfo is what the last resync read (for the screens and tests).
type ResyncInfo struct {
	// Err is the joined failures of the reads, "" when all succeeded.
	Err           string
	AudioDevices  int
	SavedAccounts int
	HistoryCount  int
	// ProfilesShown is the number of saved accounts the state shows; when it differs from SavedAccounts the store has
	// no API to reload them (gap, see the report).
	ProfilesShown int
}

// LastResync is the outcome of the last completed resync, nil before the first.
func (c *Core) LastResync() *ResyncInfo { return c.lastSync.Load() }

// onResync is Sink.Resync: the core's event queue overflowed and events were LOST at this position of the stream (ADR
// 0016, "Resync and its limits"). It runs on the pump goroutine, in order, so
//
//	(c) every tracked call is marked unverified right here, synchronously: events after this position verify them;
//
// and the blocking part, which the models serialise on the queue, is enqueued:
//
//	(a) re-read what the core can list (saved accounts, history count, audio devices);
//	(b) HandleNetworkChange, so the core reports every registration again (engine.ResyncAfterLoss does (a) and (b)).
func (c *Core) onResync() {
	c.resyncs.Add(1)
	n := c.unv.markAll(c.store.State())
	c.trace.line("trace", fmt.Sprintf("resync: events were lost; %d tracked calls are unverified", n))
	c.signalUI()
	c.slow.Submit(c.resyncJob)
}

// resyncJob runs on the slow lane (it owns the history and audio models).
func (c *Core) resyncJob() {
	rep, err := engine.ResyncAfterLoss(c.guarded)
	info := &ResyncInfo{AudioDevices: len(rep.AudioDevices), SavedAccounts: len(rep.SavedAccounts), HistoryCount: rep.HistoryCount, ProfilesShown: len(c.store.State().Profiles)}
	if err != nil {
		info.Err = err.Error()
	}
	c.lastSync.Store(info)
	// The models that hold what the core can list are reloaded; the saved accounts of the store have no reload API.
	if c.env.History.Loaded() {
		c.env.History.Reload(c.store)
	}
	c.env.Audio.Reload(c.store, true)
	if info.SavedAccounts != info.ProfilesShown {
		c.log.printf("resync: %d saved accounts in the database, %d shown (the store cannot reload accounts)", info.SavedAccounts, info.ProfilesShown)
	}
	c.signalUI()
}

// callGone is called by the engine guard when an operation on a call failed with NotFound: if the call was unverified (its
// Ended event may have been lost) it ends locally, so the user is not left with a call that no longer exists.
func (c *Core) callGone(call domain.CallID, err error) {
	if !c.unv.has(call) {
		return
	}
	acc := domain.AccountID(0)
	if ci, ok := c.store.State().Calls[call]; ok {
		if a, has := ci.Account.Get(); has {
			acc = a
		}
	}
	c.unv.verify(call)
	c.signalUI()
	c.store.ApplyEvent(domain.NewCallStateEvent(call, acc, domain.CallEnded, domain.DirectionUnset, "", 0, "no longer known to the engine"))
}
