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

// Clear removes the code of account id (account deleted, or the field emptied).
func (p PickupPrefs) Clear(id domain.UUID) { p.Prefs.Remove(p.key(id)) }
