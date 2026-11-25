package wiring

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
)

// Audio implements intents.AudioPolicy over the audio part of package present.
type Audio struct{}

var _ intents.AudioPolicy = Audio{}

func keyToReal(k intents.AudioDeviceKey) present.AudioDeviceKey {
	return present.NewAudioDeviceKey(k.Name, k.Driver)
}

func keyFromReal(k present.AudioDeviceKey) intents.AudioDeviceKey {
	return intents.AudioDeviceKey{Name: k.Name, Driver: k.Driver}
}

func optKeyToReal(o domain.Option[intents.AudioDeviceKey]) domain.Option[present.AudioDeviceKey] {
	if k, ok := o.Get(); ok {
		return domain.Some(keyToReal(k))
	}
	return domain.None[present.AudioDeviceKey]()
}

func optKeyFromReal(o domain.Option[present.AudioDeviceKey]) domain.Option[intents.AudioDeviceKey] {
	if k, ok := o.Get(); ok {
		return domain.Some(keyFromReal(k))
	}
	return domain.None[intents.AudioDeviceKey]()
}

func prefToReal(p intents.AudioPreference) present.AudioPreference {
	return present.AudioPreference{Input: optKeyToReal(p.Input), Output: optKeyToReal(p.Output)}
}

func prefFromReal(p present.AudioPreference) intents.AudioPreference {
	return intents.AudioPreference{Input: optKeyFromReal(p.Input), Output: optKeyFromReal(p.Output)}
}

func planToReal(p intents.AudioPlan) present.SelectionPlan {
	return present.SelectionPlan{Capture: p.Capture, Playback: p.Playback,
		MissingInput: optKeyToReal(p.MissingInput), MissingOutput: optKeyToReal(p.MissingOutput)}
}

func planFromReal(p present.SelectionPlan) intents.AudioPlan {
	return intents.AudioPlan{Capture: p.Capture, Playback: p.Playback,
		MissingInput: optKeyFromReal(p.MissingInput), MissingOutput: optKeyFromReal(p.MissingOutput)}
}

func choiceFromReal(c present.AudioChoice) intents.AudioChoice {
	return intents.AudioChoice{Key: optKeyFromReal(c.Key), Title: c.Title, Connected: c.Connected}
}

// LoadPreference is present.LoadAudioPreference.
func (Audio) LoadPreference(prefs platform.Preferences, identity platform.AppIdentity) intents.AudioPreference {
	return prefFromReal(present.LoadAudioPreference(prefs, identity))
}

// SavePreference is present.AudioPreference.Save.
func (Audio) SavePreference(p intents.AudioPreference, prefs platform.Preferences, identity platform.AppIdentity) {
	prefToReal(p).Save(prefs, identity)
}

// Resolve is present.ResolveAudioSelection.
func (Audio) Resolve(p intents.AudioPreference, devices []domain.AudioDevice) intents.AudioPlan {
	return planFromReal(present.ResolveAudioSelection(prefToReal(p), devices))
}

// Notices is present.AudioSelectionNotices.
func (Audio) Notices(loc i18n.Localizer, plan intents.AudioPlan) []string {
	return present.AudioSelectionNotices(loc, planToReal(plan))
}

// Choices is present.AudioChoices.
func (Audio) Choices(loc i18n.Localizer, devices []domain.AudioDevice, saved domain.Option[intents.AudioDeviceKey], input bool) []intents.AudioChoice {
	real := present.AudioChoices(loc, devices, optKeyToReal(saved), input)
	out := make([]intents.AudioChoice, 0, len(real))
	for _, c := range real {
		out = append(out, choiceFromReal(c))
	}
	return out
}
