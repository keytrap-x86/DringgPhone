package store

import (
	"strings"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// ParkPrefs keeps the per-account settings of the call handoff (domain.ParkSettings) in the preferences, the way
// PasswordHints keeps its hint: `<app_id>.pref.handoff.parkTemplate.<uuid>` and `<app_id>.pref.handoff.parkSlots.<uuid>`,
// each removed when empty. Neither is a secret nor personal data. Value type; both fields are required. Reads are
// in-memory map reads; Set and Clear write the preferences file: call them off the UI goroutine.
type ParkPrefs struct {
	Prefs    platform.Preferences
	Identity platform.AppIdentity
}

func (p ParkPrefs) keys(id domain.UUID) (template, slots string) {
	return p.Identity.PrefKey("handoff.parkTemplate." + id.String()), p.Identity.PrefKey("handoff.parkSlots." + id.String())
}

// Get reads the settings of account id (empty when absent).
func (p ParkPrefs) Get(id domain.UUID) domain.ParkSettings {
	t, s := p.keys(id)
	return domain.ParkSettings{Template: p.Prefs.GetString(t).UnwrapOr(""), Slots: p.Prefs.GetString(s).UnwrapOr("")}
}

// Set stores the settings of account id after validation: both empty clears them; otherwise they must be valid
// (domain.ParkSettings.Check), else nothing is written and the problem is returned.
func (p ParkPrefs) Set(id domain.UUID, settings domain.ParkSettings) domain.ParkProblem {
	_, problem := settings.Check()
	if problem == domain.ParkNotConfigured {
		p.Clear(id)
		return domain.ParkOK
	}
	if problem != domain.ParkOK {
		return problem
	}
	t, s := p.keys(id)
	p.Prefs.SetString(t, strings.TrimSpace(settings.Template))
	p.Prefs.SetString(s, strings.TrimSpace(settings.Slots))
	return domain.ParkOK
}

// Clear removes the settings of account id (account deleted, or both fields emptied).
func (p ParkPrefs) Clear(id domain.UUID) {
	t, s := p.keys(id)
	p.Prefs.Remove(t)
	p.Prefs.Remove(s)
}
