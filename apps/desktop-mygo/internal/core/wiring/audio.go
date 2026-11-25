package wiring

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
)

// Audio implements intents.AudioPolicy over the audio part of package present (the types are present's own).
type Audio struct{}

var _ intents.AudioPolicy = Audio{}

// LoadPreference is present.LoadAudioPreference.
func (Audio) LoadPreference(prefs platform.Preferences, identity platform.AppIdentity) present.AudioPreference {
	return present.LoadAudioPreference(prefs, identity)
}

// SavePreference is present.AudioPreference.Save.
func (Audio) SavePreference(p present.AudioPreference, prefs platform.Preferences, identity platform.AppIdentity) {
	p.Save(prefs, identity)
}

// Resolve is present.ResolveAudioSelection.
func (Audio) Resolve(p present.AudioPreference, devices []domain.AudioDevice) present.SelectionPlan {
	return present.ResolveAudioSelection(p, devices)
}

// Notices is present.AudioSelectionNotices.
func (Audio) Notices(loc i18n.Localizer, plan present.SelectionPlan) []string {
	return present.AudioSelectionNotices(loc, plan)
}

// Choices is present.AudioChoices.
func (Audio) Choices(loc i18n.Localizer, devices []domain.AudioDevice, saved domain.Option[present.AudioDeviceKey], input bool) []present.AudioChoice {
	return present.AudioChoices(loc, devices, saved, input)
}
