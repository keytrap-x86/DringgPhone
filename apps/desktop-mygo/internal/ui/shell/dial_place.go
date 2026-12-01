package shell

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
)

// DialCallPlacing is the shared Dial/Contacts placement state. Like all destination view state it is read on the UI goroutine.
func (w *Window) DialCallPlacing() bool { return w.dialPlacing }

// PlaceDialCall submits one Dial/Contacts call to the core's CALL lane. It uses the account argument unchanged: Dial supplies its
// selection and Contacts leaves resolution to the core's selected Dial account. Its callback always runs on the UI goroutine,
// including a refusal while another request is in flight (Rust DialView::call_destination).
//
// The flag belongs to the application-long shell, not its replaceable toolkit window. Core.PlaceCall delivers through the core's
// UI dispatcher even while no window is bound, so close/reopen keeps the guard until the accepted request really finishes.
func (w *Window) PlaceDialCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error)) {
	if w.dialPlacing {
		if done != nil {
			done(0, intents.Error{PresentableError: domain.NewPresentableError(domain.FailedTitle(w.loc, i18n.ActionPlaceCall), w.loc.T(i18n.CallCalling))})
		}
		return
	}
	w.dialPlacing = true
	w.dialPlaceGeneration++
	generation := w.dialPlaceGeneration
	w.core.PlaceCall(present.DialURI(destination), account, func(id domain.CallID, err error) {
		// A callback belongs to precisely one request. Even a duplicated stale completion cannot release a later request's guard.
		if !w.dialPlacing || generation != w.dialPlaceGeneration {
			return
		}
		w.dialPlacing = false
		if done != nil {
			done(id, err)
		}
	})
}

// PlacePartyCall is PlaceDialCall for a call whose displayed party is not what is dialled (the directed pickup dials
// "<code><extension>"): party is the remote URI every screen shows for the call instead, through the window's one substitution
// (vm.PartyMemo, applied to every snapshot). The substitution is announced before the call is placed, because the call can reach a
// snapshot before the placing intent reports its id, and bound to the id when it does; a refusal or failure takes it back.
func (w *Window) PlacePartyCall(destination string, account domain.Option[domain.UUID], party string, done func(domain.CallID, error)) {
	dial := present.DialURI(destination)
	announced := !w.dialPlacing // a refused request (one is in flight) must not touch the announcement of that one
	if announced {
		w.parties.Expect(dial, party)
	}
	w.PlaceDialCall(destination, account, func(id domain.CallID, err error) {
		if announced {
			if err != nil {
				w.parties.Unexpect(dial)
			} else {
				w.parties.Bind(id, dial, party)
				if w.hasSnap { // the snapshot already taken shows the dialled string until the next publication
					w.snap.State = w.parties.Apply(w.snap.State, w.snap.Handoff)
				}
			}
		}
		if done != nil {
			done(id, err)
		}
	})
}
