package wiring

import (
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
)

// Config is intents.StoreConfig without the seams: the seams are the real ones and are not a choice.
type Config struct {
	Engine   engine.EngineClient
	Clock    platform.Clock
	Secrets  platform.SecretStore
	Prefs    platform.Preferences
	Identity platform.AppIdentity
	// Loc is the one Localizer of the application (the zero value is English).
	Loc i18n.Localizer
}

// StoreConfig is the intents.StoreConfig with the real seams (for callers that need the config itself).
func (c Config) StoreConfig() intents.StoreConfig {
	return intents.StoreConfig{
		Engine: c.Engine, Clock: c.Clock, Secrets: c.Secrets, Prefs: c.Prefs, Identity: c.Identity, Loc: c.Loc,
		Rules: Rules{}, Storage: Storage{},
	}
}

// NewStore builds the application's intents.Store with the real presentation rules and account storage. Panics on a
// missing required field, like intents.NewStore.
func NewStore(c Config) *intents.Store { return intents.NewStore(c.StoreConfig()) }

// NewAudioPolicy is the real intents.AudioPolicy for intents.NewAudioDeviceModel.
func NewAudioPolicy() intents.AudioPolicy { return Audio{} }

// NewAudioDeviceModel builds the audio model over the real policy.
func NewAudioDeviceModel(s *intents.Store) *intents.AudioDeviceModel {
	return intents.NewAudioDeviceModel(s, Audio{})
}

// Seams are the real seams of a Rig.
func Seams() intents.RigSeams { return intents.RigSeams{Rules: Rules{}, Storage: Storage{}} }

// NewRig is a started intents.Rig (fakes for engine, secrets, preferences and clock) with the real seams.
func NewRig() *intents.Rig { return intents.NewRig(Seams()) }

// NewUnstartedRig is an intents.Rig that is not started, with the real seams.
func NewUnstartedRig() *intents.Rig { return intents.NewUnstartedRig(Seams()) }

// NewRigIn is NewRig with the given language.
func NewRigIn(loc i18n.Localizer) *intents.Rig {
	s := Seams()
	s.Loc = loc
	return intents.NewRig(s)
}

// NewUnstartedRigIn is NewUnstartedRig with the given language.
func NewUnstartedRigIn(loc i18n.Localizer) *intents.Rig {
	s := Seams()
	s.Loc = loc
	return intents.NewUnstartedRig(s)
}
