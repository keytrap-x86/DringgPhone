package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/vm"
)

// An incoming call is never hidden. The status panel (a popover from 360, a dialog below) and the shortcut sheet are closed the
// moment a call starts to ring and are not opened while one rings; the quit confirmation, whose question is still pending, stays
// and HOSTS the incoming card above its question (hostsIncoming), so Answer and Decline stay reachable by pointer and keyboard,
// first in the tab order, and the question stays answerable afterwards.

// ringing is true while a call rings.
func (w *Window) ringing() bool {
	for _, c := range w.snap.State.LiveCalls() {
		if c.State == domain.CallIncoming {
			return true
		}
	}
	return false
}

// hostsIncoming: the quit confirmation is open while a call rings, so it draws the incoming card and the page behind does not
// (the card exists once in the accessibility tree).
func (w *Window) hostsIncoming() bool { return w.quitOpen && w.ringing() }

// noticeRinging closes the overlays that would cover the card of a call that has just started to ring (a ringing call that was not
// ringing in the previous snapshot). Edge triggered: it reads the set of ringing calls it has already seen.
func (w *Window) noticeRinging() {
	now := map[domain.CallID]bool{}
	fresh := false
	for _, c := range w.snap.State.LiveCalls() {
		if c.State != domain.CallIncoming {
			continue
		}
		now[c.ID] = true
		if !w.ringSeen[c.ID] {
			fresh = true
		}
	}
	w.ringSeen = now
	// a handoff offered to this device rings like a call: a new one closes the overlays too
	seen := map[string]bool{}
	for _, id := range vm.HandoffRinging(w.snap.Handoff) {
		seen[id] = true
		if !w.handoffSeen[id] {
			fresh = true
		}
	}
	w.handoffSeen = seen
	for id := range w.handoffAttempts {
		if !seen[id] {
			delete(w.handoffAttempts, id)
		}
	}
	if len(now) == 0 {
		w.noticeHeld = false // "finish or decline the call first" has nothing left to say
	}
	if fresh {
		w.statusOpen, w.shortcutsOpen = false, false
	}
}

// openStatus, toggleStatus and openShortcuts are the ways to open the overlays: refused while a call rings (they would cover it).
func (w *Window) openStatus() {
	if !w.ringing() {
		w.statusOpen = true
	}
}

func (w *Window) toggleStatus() {
	if w.statusOpen {
		w.statusOpen = false
		return
	}
	w.openStatus()
}

func (w *Window) openShortcuts() {
	if !w.ringing() {
		w.shortcutsOpen = true
	}
}

// noticeEnded gives the focus a defined place after a hang up or a decline that succeeded: once that call is over (and it was an
// ordinary end, not a failure the user has to read) and no call is live any more, the dial field, where the next call starts. While
// another call is live the user stays where they are. Only from Calls and Dial: a user who is reading History or Settings is not
// moved.
func (w *Window) noticeEnded() {
	for id := range w.afterEnd {
		call, ok := w.snap.State.Calls[id]
		if ok && call.State != domain.CallEnded {
			continue
		}
		delete(w.afterEnd, id)
		if ok && vm.EndedAsFailure(call) {
			continue
		}
		if len(w.snap.State.LiveCalls()) == 0 && (w.cur == DestCalls || w.cur == DestDial) {
			w.FocusDial()
		}
	}
}

// ---- quit ----

// quit is a quit started in the window (Mod+Q): live calls are asked first (the core's confirmation, drawn by quitDialog), a quit
// with no call asks the current destination whether it can be left.
func (w *Window) quit() {
	if w.hasLiveCalls() {
		w.core.QuitConfirming()
		return
	}
	w.leave(uistr.T(w.loc, uistr.MoveQuit), w.core.QuitConfirming)
}

// confirmQuit answers "quit" in the confirmation: the destination is asked next. When it lets go the quit goes on. When it refuses,
// the pending quit is withdrawn, and if the user then resolves its guard the quit starts over (QuitConfirming: the live calls are
// asked about again, since they may have changed meanwhile), it never quits behind the user's back.
func (w *Window) confirmQuit() {
	w.quitOpen = false
	now := true
	refused := !w.leave(uistr.T(w.loc, uistr.MoveQuit), func() {
		if now {
			w.core.ConfirmPendingQuit()
			return
		}
		w.core.QuitConfirming()
	})
	now = false
	if refused {
		w.core.CancelQuit()
	}
}

// quitDialog is the confirmation of a quit while calls are live, from Snapshot.QuitPending: Cancel is the default. While a call
// rings the card of that call is its first element.
func (w *Window) quitDialog(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	live := w.snap.QuitLive
	msg, button := present.QuitConfirmation(loc, live)
	cancel := func() {
		w.quitOpen = false
		w.core.CancelQuit()
		// MyGo gives the focus back to the control that had it when the dialog closes, but not in every case (the Tester shows it
		// does not for the controls of the Calls card): on Dial the field is where the user was typing, and the place to come back to
		if w.cur == DestDial {
			w.FocusDial()
		}
	}
	r := kit.Dialog(c, kit.DialogProps{
		Open: &w.quitOpen, Key: "quit", Variant: kit.DialogSmall, Title: msg, Description: uistr.T(loc, uistr.QuitCancelHint),
		Body: func() {
			ui.Column(c.Key("quit-body")).AlignItems(ui.Stretch).Gap(vm.Gap).Children(func() {
				if w.ringing() {
					if b, ok := present.IncomingBanner(loc, w.snap.State, intents.AccountTitleIn).Get(); ok {
						w.incomingCard(c, loc, b, kit.IncomingBanner, 0, formHosted)
						ww, _ := c.Size()
						w.callerBlock(c, env, b, ww < hostedPopupMin, false) // the narrow card has no text: the caller is written in full under it
						w.moreRinging(c, env, loc, b.Call, false)
					}
				}
				// stacked, full width: the label of the confirming button must never be cut at a narrow window
				ui.Column(c.Key("quit-buttons")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
					cb := kit.Button(c, kit.ButtonProps{Key: "quit-cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, StrongFocus: true})
					if !w.ringing() {
						cb = cb.AutoFocus()
					}
					if cb.Clicked() {
						cancel()
					}
					if kit.Button(c, kit.ButtonProps{Key: "quit-confirm", Label: button, Variant: kit.VariantDanger}).Clicked() {
						w.confirmQuit()
					}
				})
			})
		},
	})
	if r.Closed != kit.CloseNone {
		cancel()
	}
}
