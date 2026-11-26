package shell

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
)

// The OPTIONAL interfaces of a destination. A destination implements the ones it needs; the shell finds them with a type
// assertion, so a destination that implements none of them keeps working as it is (History, Contacts and Settings were written
// before them). Every method runs on the UI goroutine.

// Leaver lets a destination refuse to be left while it holds unsaved work.
//
// The shell asks before it leaves the current destination for ANY reason: a click on the navigation, Mod+1..4, Mod+, , Mod+L,
// a call link that prefills Dial, a call that was answered (Calls comes forward), the OS asking for Calls or Settings, the gear
// of the title bar, a status panel action that opens Settings, and a quit started in the window.
//
// CanLeave(proceed) returns true when the destination can be left now: the shell then goes on at once and proceed must NOT be
// called. It returns false when it cannot: the shell does nothing for now, the destination shows its own guard ("Discard the
// changes?") and, if the user confirms, calls proceed (UI goroutine, later, at most once; calling it twice is a no-op). When the
// user cancels the destination just never calls proceed. proceed is bound to THAT request: a newer navigation request replaces
// it, and a stale proceed (another request came since, or the destination was left in the meantime) does nothing, so a guard that
// lingers can never send the user somewhere they no longer asked to go. Nothing that follows the move (a prefill, the focus of a
// field) happens unless the move does.
//
// A quit started IN the window goes through the same question after the quit confirmation of live calls. If the destination
// refuses, the pending quit is cancelled; if the user then resolves the guard (proceed), the quit STARTS OVER (the question about
// the live calls is asked again, it never completes on its own), and with no live call left it goes through. A quit that does not
// pass through the window (the OS menu, a signal, the tray) is the application core's and does not ask the destination.
type Leaver interface {
	CanLeave(proceed func()) bool
}

// MoveForgetter is implemented by a Leaver that keeps a question or a request for the move it refused: ForgetMove drops both (the
// question closes without any answer, the request never runs). The shell calls it when it drops a move itself: a call rings (the
// question would cover its card, and asked later it would be out of context), the user cancelled the move, or touched the screen
// the move was waiting on.
type MoveForgetter interface {
	ForgetMove()
}

// TonesTyper tells the shortcut sheet what a digit, "*" or "#" typed with no text control focused does in this destination: it is sent
// as a tone to the call on the speaker (true) or it is not (false: the destination keeps the key for itself, or ignores it, as Contacts
// and a transfer panel do). pad says that the window's pad is in tones mode with a call on the speaker, which is what a destination that
// does not implement this follows.
type TonesTyper interface {
	TypedAsTones(f Frame, pad bool) bool
}

// SaveWaiter is implemented by a Leaver whose refusal can be a save in flight (not a question the user answers): the shell then
// keeps the move as pending (PendingMove: the destination shows "saving… then History" with a Cancel) and drops it if the user touches
// the window before the save ends.
type SaveWaiter interface {
	WaitingOnSave() bool
}

// Hider is implemented by a destination that holds something the window must not keep while it is closed (the typed password of the
// account form): Hidden is called when the toolkit window goes (Unbind), the destination's state otherwise lives on for the window
// the tray opens next. UI goroutine.
type Hider interface {
	Hidden()
}

// Badger gives a destination a count on its navigation item (the shell's own badges, Calls and History, stay). Badge is read
// every frame with the snapshot; count 0 draws none. label is the accessible name of the item with the count ("Contacts, 2 to
// review"); empty keeps the item's name.
type Badger interface {
	Badge(snap *app.Snapshot) (count int, label string)
}

// SearchFocuser is the destination's search field: Mod+F calls FocusSearch while the destination is current and it reports
// whether it had a field to focus. A destination that already lists Mod+F in its Shortcuts keeps that binding and is not asked
// twice.
type SearchFocuser interface {
	FocusSearch() bool
}

// Newer is the destination's "new item" (a contact): Mod+N calls New while the destination is current and it reports whether it
// did something. A destination that already lists Mod+N in its Shortcuts keeps that binding and is not asked twice.
type Newer interface {
	New() bool
}

// FullWidther lets a destination take the whole content area, beside the navigation, instead of the list and detail panes (the
// first-launch screen with no account). While FullWidth is true in the medium and wide layouts the shell builds only the
// destination's Detail, at the full width; the compact layout is unchanged.
type FullWidther interface {
	FullWidth(f Frame) bool
}

// CallControls is implemented by the destination that owns the in-call panels (Calls): the window-level call shortcuts need the
// call its card shows, and the panels it opens.
type CallControls interface {
	// FocusedCall is the call the destination's card shows.
	FocusedCall(f Frame) (domain.CallID, bool)
	// ToggleKeypad opens or closes the in-call keypad of the call.
	ToggleKeypad(id domain.CallID)
	// OpenTransfer opens the transfer panel of the call.
	OpenTransfer(id domain.CallID)
	// Cycle moves the card to the next (+1) or the previous (-1) live call.
	Cycle(step int)
}

// pendingMove is the move the current destination refused for the moment and may still allow (a save in flight, a question).
type pendingMove struct {
	on   bool
	name string
	gen  uint64
}

// leave asks the current destination whether it can be left and runs then when it can (now, or when it calls proceed). It
// reports whether then ran now; false means the destination refused for the moment (it may call proceed later). name says where the
// move leads (the destination's title, "quit") for the line a save in flight shows.
//
// While a call rings the move is not kept: a destination that refuses would show its question over the card, or later, when the call
// is over, out of context. The refusal is dropped (MoveForgetter), a notice says why, and the user asks again when the call is done.
func (w *Window) leave(name string, then func()) bool {
	w.leaveGen++
	w.pend = pendingMove{}
	l, ok := w.dests[w.cur].(Leaver)
	if !ok {
		then()
		return true
	}
	gen, from, ran := w.leaveGen, w.cur, false
	proceed := func() {
		if ran || gen != w.leaveGen || w.cur != from {
			return
		}
		ran = true
		w.pend = pendingMove{}
		then()
	}
	if l.CanLeave(proceed) {
		ran = true
		then()
		return true
	}
	if !w.answering && w.ringingNow() {
		w.leaveGen++
		if f, ok := l.(MoveForgetter); ok {
			f.ForgetMove()
		}
		w.noticeHeld = true
		w.noticeAt = time.Time{}
		return false
	}
	if sw, ok := l.(SaveWaiter); ok && sw.WaitingOnSave() {
		w.pend = pendingMove{on: true, name: name, gen: gen}
	}
	return false
}

// ringingNow reads the core's latest snapshot, not the one the last frame drew: the answer of a call asks for the move to Calls in
// the callback that follows the answer, which can come before the frame that shows the call as answered.
func (w *Window) ringingNow() bool {
	for _, c := range w.core.Snapshot().State.LiveCalls() {
		if c.State == domain.CallIncoming {
			return true
		}
	}
	return false
}

// PendingMove implements Services.
func (w *Window) PendingMove() (string, bool) {
	if w.pend.on && w.pend.gen == w.leaveGen {
		return w.pend.name, true
	}
	return "", false
}

// CancelPendingMove implements Services.
func (w *Window) CancelPendingMove() {
	if !w.pend.on {
		return
	}
	w.pend = pendingMove{}
	w.leaveGen++ // the proceed the destination holds is stale now
	if f, ok := w.dests[w.cur].(MoveForgetter); ok {
		f.ForgetMove()
	}
}

// observeInteraction drops the move that waits for a save when the user touches the window after asking for it: a press of the pointer
// or a key that is not part of a chord. The release of the gesture that asked (a click's, a key's) is no press, and a chord (Mod+3)
// is the way the move was asked in the first place.
func (w *Window) observeInteraction(ev ui.InputEvent) {
	if !w.pend.on {
		return
	}
	switch ev.Kind {
	case ui.InputPointerDown:
	case ui.InputKeyDown:
		if ev.Repeat || ev.Mods&(ui.Super|ui.Ctrl|ui.Alt) != 0 {
			return
		}
	default:
		return
	}
	w.CancelPendingMove()
}
