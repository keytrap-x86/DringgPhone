package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/vm"
)

// PopupView renders the inactive incoming-call panel (UI-061, UI-272). It shares
// the main window's latch, failure rearm and action methods so moving between
// windows cannot send Answer or Decline twice. Both views run on the UI thread.
// No Bind is needed: IncomingUI owns the panel's subscription and redraws.
func (w *Window) PopupView(c *ui.Context, open func()) {
	// Do not refresh/observe the main screen here: that would acknowledge missed
	// calls merely because its last destination was Calls before closing to tray.
	s := w.core.Snapshot()
	env := w.themes.ApplyWith(c, s.CompactMode)
	w.pruneCallMaps(s)
	b, ok := present.IncomingBanner(w.loc, s.State, intents.AccountTitleIn).Get()
	ui.Column(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		if !ok {
			// no SIP call rings: an incoming handoff takes the panel (a ringing SIP call keeps it first, as the first of two
			// ringing calls does)
			w.popupHandoff(c, s, open)
			return
		}
		p := vm.IncomingProps(w.loc, b, kit.IncomingPopup, w.Rearm(b.Call))
		p.Key, p.AppName, p.Latch = "incoming-panel", w.name, &w.latch
		p.TakeFocus = !c.FocusTakesText()
		r := kit.IncomingCallCard(c, p)
		answer, decline := kit.IncomingShortcuts(c, kit.IncomingShortcutProps{CallID: b.Call, Rearm: w.Rearm(b.Call), Latch: &w.latch, Mod: w.Mod()})
		switch {
		case r.Answer || answer:
			w.Answer(b.Call)
			if open != nil {
				open()
			}
		case r.Decline || decline:
			w.popupDecline(b.Call)
		case r.Open:
			if open != nil {
				open()
			}
		}
	})
}

// popupDecline shares the main control's in-flight key and rearm, without its
// focus-after-hangup work: a panel may exist before the main window has ever
// rendered a snapshot, and declining does not navigate or mark missed calls read.
func (w *Window) popupDecline(id domain.CallID) {
	k := flight{id, flightHangUp}
	if w.inflight[k] {
		return
	}
	w.inflight[k] = true
	rearm := w.rearmOnFailure(id)
	done := func(err error) {
		rearm(err)
		if err != nil {
			delete(w.inflight, k)
		}
	}
	if w.core.Snapshot().Unverified[id] {
		w.core.DropUnverified(id, done)
		return
	}
	w.core.HangUp(id, done)
}
