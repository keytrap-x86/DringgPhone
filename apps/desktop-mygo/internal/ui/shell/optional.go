package shell

import (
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

// leave asks the current destination whether it can be left and runs then when it can (now, or when it calls proceed). It
// reports whether then ran now; false means the destination refused for the moment (it may call proceed later).
func (w *Window) leave(then func()) bool {
	w.leaveGen++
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
		then()
	}
	if l.CanLeave(proceed) {
		ran = true
		then()
		return true
	}
	return false
}
