package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// ControlKind says what a call-control button does to its call, which decides
// how the kit protects it (callguard.go). It is the one mechanism behind every
// control that answers, declines, hangs up or completes a transfer, wherever
// it is drawn: IncomingCallCard, CallRow actions, CallBar, CallCard,
// CallControlRow and ConsultPanel.
type ControlKind uint8

const (
	// ControlNone is an ordinary action (Switch, Hold, Mute, Transfer...): it
	// claims Enter and Space like the others, so MyGo never turns a held key
	// into repeated clicks, and it ignores auto-repeat; nothing else (no guard,
	// no latch).
	ControlNone ControlKind = iota
	// ControlAnswer and ControlDecline answer or refuse a ringing call. They
	// share ONE latch: a call is answered or declined, once.
	ControlAnswer
	ControlDecline
	// ControlHangUp ends a call, once per call (see the Rearm props).
	ControlHangUp
	// ControlComplete completes an attended transfer (it ends the consulted
	// call as hang up does), once per call.
	ControlComplete
	numControls
)

// latch groups: Answer and Decline together, Hang up, Complete.
func (k ControlKind) latch() int {
	switch k {
	case ControlAnswer, ControlDecline:
		return 0
	case ControlHangUp:
		return 1
	}
	return 2
}

const numLatches = 3

// callGuard is the protection state of one component, kept on its root element
// (ui.Local), so it belongs to what the component shows and not to a position:
// the guard clock of each kind of control (when it gained the keyboard focus)
// and the latches. It is keyed by the CALL identity the caller passes: when the
// identity changes, both start over, so a button that was armed, focused or
// answered for one call never carries that over to another call that comes to
// the same place (a row reused by another call, a list reordered).
//
// Rules, for a control of kind Answer, Decline, HangUp or Complete (the table
// is in kit/doc.go, tests in callguard_test.go and incomingcard_keys_test.go):
//
//   - Enter and Space are claimed by the button as element shortcuts, so a key
//     never produces a click: a click that Clicked reports is a pointer or an
//     assistive press, and those are never guarded.
//   - A key activates only if it is a fresh press (not an auto-repeat) and
//     IncomingGuard (600 ms) has elapsed since the button gained the focus; a
//     press inside the window is reported as guarded and dropped, and so are
//     the repeats that follow it.
//   - Each latch reports at most once per CallID, whatever the input, until
//     the caller changes CallID or raises Rearm (a hang up that failed).
type callGuard struct {
	// latch, when set, replaces latched: the report latch is the caller's, shared by every control of the call.
	latch   *CallLatch
	inited  bool
	id      any
	rearm   uint64
	slots   [numControls]controlSlot
	latched [numLatches]bool
}

type controlSlot struct {
	focused bool
	focusAt time.Time
}

// guardOf returns the guard kept on root, synchronised with the call identity
// and the caller's Rearm counter; restarted is true when the identity changed
// (or the guard is new).
func guardOf(root ui.Element, id any, rearm uint64) (g *callGuard, restarted bool) {
	return guardOfL(root, id, rearm, nil)
}

// guardOfL is guardOf with the caller's shared latch (nil: the control keeps its own).
func guardOfL(root ui.Element, id any, rearm uint64, latch *CallLatch) (g *callGuard, restarted bool) {
	g = ui.Local(root, "callguard", func() callGuard { return callGuard{} })
	restarted = g.sync(id, rearm)
	g.latch = latch
	return g, restarted
}

func (g *callGuard) sync(id any, rearm uint64) (restarted bool) {
	if !g.inited || g.id != id {
		*g = callGuard{inited: true, id: id, rearm: rearm}
		return true
	}
	if g.rearm != rearm {
		g.rearm = rearm
		g.latched = [numLatches]bool{}
	}
	return false
}

// press reads button b, which is the control of the given kind, and reports
// whether it was activated in this frame by a press that the rules allow.
// guarded is set when a key press was dropped by the guard; raw (optional) is
// set when the button was activated at all, latch or not (a container that
// also reacts to a press on its body needs to know the press was a button's).
// It must be called
// every frame the button is built (the guard clock follows the focus).
func (g *callGuard) press(c *ui.Context, b ui.Element, kind ControlKind, disabled bool, guarded, raw *bool) bool {
	key := keyActivation(c, b)
	click := b.Clicked()
	if disabled {
		return false
	}
	if kind == ControlNone {
		if (key || click) && raw != nil {
			*raw = true
		}
		return key || click
	}
	now := c.Now()
	s := &g.slots[kind]
	foc := b.Focused()
	if foc && !s.focused {
		s.focusAt = now
	}
	if !foc {
		s.focusAt = time.Time{}
	}
	s.focused = foc
	fire := click // a pointer or assistive press: never guarded
	if key {
		if IncomingGuardActive(now, s.focusAt) {
			if guarded != nil {
				*guarded = true
			}
		} else {
			fire = true
		}
	}
	if fire && raw != nil {
		*raw = true
	}
	return fire && g.take(kind)
}

// take claims the latch of kind: true once per call.
func (g *callGuard) take(kind ControlKind) bool {
	l := kind.latch()
	if g.latch != nil {
		return g.latch.take(g.id, l, g.rearm)
	}
	if g.latched[l] {
		return false
	}
	g.latched[l] = true
	return true
}

// allow is take for a control whose key handling is not the kit's (an entry
// of a menu): the latch only, ControlNone always passes.
func (g *callGuard) allow(kind ControlKind) bool {
	if kind == ControlNone {
		return true
	}
	return g.take(kind)
}

// CallLatch is the report latch of the call controls, owned by the screen instead of by each control. Rule 11 says a call is
// answered, declined, hung up or completed ONCE per CallID; a latch kept inside a widget is lost when the widget is swapped
// for another that shows the same action (the call card's own Hang up for a pinned HangUpButton when the window gets short,
// an incoming banner for the hosted card) or hidden for a frame (a resize across a threshold). A screen that can show a call
// action in more than one place MUST therefore keep one CallLatch for the window and pass it as Latch to every call control
// it builds (IncomingCallCard, CallCard, HangUpButton, CallBar, CallControlRow, CallRow, ConsultPanel). The latch is keyed by
// (CallID, group), the groups being those of rule 11 (Answer and Decline together, Hang up, Complete); a raised Rearm counter
// re-enables a group once. Call Retain each frame (or whenever the calls change) with the ids of the calls the screen still
// presents, so the entries of ended calls are dropped. The zero value is ready. Nil Latch keeps each control's own latch.
//
// Concurrency: UI thread only, like all state of a window. The CallIDs must be comparable.
type CallLatch struct {
	m map[latchKey]latchEntry
}

type latchKey struct {
	call  any
	group int
}

type latchEntry struct {
	taken bool
	rearm uint64
}

// callLatchCap bounds the entries of a latch whose screen never calls Retain.
const callLatchCap = 1024

// take claims group of call once: true the first time, false after, until rearm is raised above the value the entry has.
func (l *CallLatch) take(call any, group int, rearm uint64) bool {
	if l.m == nil || len(l.m) >= callLatchCap {
		l.m = map[latchKey]latchEntry{}
	}
	k := latchKey{call, group}
	e, ok := l.m[k]
	if !ok {
		e = latchEntry{rearm: rearm}
	} else if rearm > e.rearm {
		e = latchEntry{rearm: rearm}
	}
	if e.taken {
		l.m[k] = e
		return false
	}
	e.taken = true
	l.m[k] = e
	return true
}

// Retain forgets the entries of every call that is not in calls. Call it with the ids of the calls the screen presents.
func (l *CallLatch) Retain(calls ...any) {
	if l == nil || len(l.m) == 0 {
		return
	}
	keep := make(map[any]bool, len(calls))
	for _, c := range calls {
		keep[c] = true
	}
	for k := range l.m {
		if !keep[k.call] {
			delete(l.m, k)
		}
	}
}

// Len is the number of entries (for tests and diagnostics).
func (l *CallLatch) Len() int {
	if l == nil {
		return 0
	}
	return len(l.m)
}
