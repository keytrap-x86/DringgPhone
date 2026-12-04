package store

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// PickupPrefs keeps the per-account call pickup code (domain.CheckPickupCode) in the preferences, the way ParkPrefs keeps the
// parking settings: `<app_id>.pref.pickup.code.<uuid>`, removed when empty. Not a secret nor personal data. Value type. Reads are
// in-memory map reads; Set and Clear write the preferences file: call them off the UI goroutine.
type PickupPrefs struct {
	Prefs    platform.Preferences
	Identity platform.AppIdentity
}

func (p PickupPrefs) key(id domain.UUID) string {
	return p.Identity.PrefKey("pickup.code." + id.String())
}

// Get reads the code of account id ("" when absent).
func (p PickupPrefs) Get(id domain.UUID) string { return p.Prefs.GetString(p.key(id)).UnwrapOr("") }

// Set stores the code of account id after validation: empty clears it; otherwise it must be valid, else nothing is written and
// the problem is returned.
func (p PickupPrefs) Set(id domain.UUID, code string) domain.PickupProblem {
	t, problem := domain.CheckPickupCode(code)
	switch problem {
	case domain.PickupNotConfigured:
		p.Clear(id)
		return domain.PickupOK
	case domain.PickupOK:
		p.Prefs.SetString(p.key(id), t)
	}
	return problem
}

// Clear removes the code of account id (account deleted, or the field emptied). The "code alone" choice is kept when only the
// field is emptied; ClearAll drops both.
func (p PickupPrefs) Clear(id domain.UUID) { p.Prefs.Remove(p.key(id)) }

func (p PickupPrefs) aloneKey(id domain.UUID) string {
	return p.Identity.PrefKey("pickup.alone." + id.String())
}

// Alone reads whether the code of account id is dialled alone, without the extension (`<app_id>.pref.pickup.alone.<uuid>`;
// absent: false, the code is followed by the extension).
func (p PickupPrefs) Alone(id domain.UUID) bool {
	return platform.GetBool(p.Prefs, p.aloneKey(id)).UnwrapOr(false)
}

// SetAlone stores the choice (false removes the key).
func (p PickupPrefs) SetAlone(id domain.UUID, alone bool) {
	if !alone {
		p.Prefs.Remove(p.aloneKey(id))
		return
	}
	platform.SetBool(p.Prefs, p.aloneKey(id), true)
}

// ClearAll removes everything kept for account id (the account was deleted).
func (p PickupPrefs) ClearAll(id domain.UUID) {
	p.Clear(id)
	p.Prefs.Remove(p.aloneKey(id))
}
