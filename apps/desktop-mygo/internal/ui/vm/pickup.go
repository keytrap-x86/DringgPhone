package vm

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// The directed call pickup of the contact list ("Pick up" on a contact whose phone rings), as the screens present it. The
// decisions are here, so they are tested without a window. The call itself is an ordinary outgoing call to "<code><extension>";
// the party every screen shows for it is PickupParty (the window's PartyMemo substitutes it).

// PickupAction is the "Pick up" action of one contact row.
type PickupAction struct {
	// Shown: every condition holds; false means the row has no such action at all (never a disabled one).
	Shown bool
	// Account is the account the presence subscription belongs to, the one the call leaves from.
	Account domain.UUID
	// Extension is the user part of the contact's address; Dial what is dialled: the account's code, then the extension, or the
	// code alone when the account says so (a group pickup code).
	Extension, Dial string
}

// PickupActionOf decides the action. The row shows it only while ALL of these hold: the contact's presence is Ringing; the presence
// subscription (the engine account `subscription`) belongs to a saved account that has a pickup code and is registered now; the
// contact's address has an extension (a user part of 0-9 * # + only); a line is free (the limit the Dial screen applies).
// alone holds the accounts whose code is dialled without the extension.
func PickupActionOf(st *state.AppState, codes map[domain.UUID]string, alone map[domain.UUID]bool, subscription domain.Option[domain.AccountID], presence domain.PresenceState, address string) PickupAction {
	if st == nil || presence != domain.PresenceRinging {
		return PickupAction{}
	}
	acc, ok := subscription.Get()
	if !ok {
		return PickupAction{}
	}
	for _, p := range st.Profiles {
		if p.EngineID != domain.Some(acc) {
			continue
		}
		code := codes[p.ID()]
		if code == "" {
			return PickupAction{}
		}
		if a, ok := st.RegistrationOf(p).Get(); !ok || a.Registration != domain.RegistrationRegistered {
			return PickupAction{}
		}
		if len(st.LiveCalls()) >= engine.MaxCalls {
			return PickupAction{}
		}
		ext, ok := domain.PickupExtension(address)
		if !ok {
			return PickupAction{}
		}
		return PickupAction{Shown: true, Account: p.ID(), Extension: ext, Dial: domain.PickupDialString(code, ext, alone[p.ID()])}
	}
	return PickupAction{}
}

// PickupParty is the remote URI every screen shows for the call a pickup placed: the contact's name with the short label "Picked
// up from {name}", and the extension as the number (never the dialled string with its code).
func PickupParty(loc i18n.Localizer, name, extension string) string {
	uri, _ := NameAddr(loc.P(i18n.PickupCallFrom, i18n.A("name", name)), extension)
	return uri
}
