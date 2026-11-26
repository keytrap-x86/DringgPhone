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
	g = ui.Local(root, "callguard", func() callGuard { return callGuard{} })
	return g, g.sync(id, rearm)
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
