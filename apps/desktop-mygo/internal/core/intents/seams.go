package intents

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
)

// This file holds the consumer-owned interfaces and the data-only mirror types through which package intents uses
// logic of packages it must not import (package present: presentation rules; package store: account storage). Each
// seam names the Rust function it stands for. The wiring layer adapts the real implementations (binding the
// Localizer where the real function takes one); the implementations must be safe for concurrent use and must use the
// SAME Localizer as StoreConfig.Loc.

// Rules is what the intents consume from `presentation::dial`, `presentation::transfer::TransferPresentation` and
// `presentation::text`. Pure functions without state.
type Rules interface {
	// CallDisabledReason is `dial::call_disabled_reason(engine, has_accounts, has_registered, text, placing, live_calls)`;
	// absent when a call can be placed.
	CallDisabledReason(loc i18n.Localizer, eng state.EngineStatus, hasAccounts, hasRegistered bool, text string, placing bool, liveCalls int) domain.Option[string]
	// Destination is `dial::destination`: whitespace trimmed, nothing else changed.
	Destination(text string) string
	// IsDTMFCharacter is `dial::is_dtmf_character`: 0-9, '*' and '#'.
	IsDTMFCharacter(c rune) bool
	// DTMFTarget is `dial::dtmf_target`: the audio-focus call when Active, media Active and not locally held.
	DTMFTarget(focused domain.Option[domain.CallInfo]) domain.Option[domain.CallID]
	// SanitiseChange is `dial::sanitise_change`: a change that inserts several characters at once is a paste.
	SanitiseChange(old, new string) string
	// CanStartTransfer is `TransferPresentation::can_start`: nothing in flight.
	CanStartTransfer(t domain.Option[domain.TransferProgress]) bool
	// Sanitize is `text::sanitize(raw, max_characters)`.
	Sanitize(raw string, maxCharacters int) string
	// SanitizeDefault is `text::sanitize_default`.
	SanitizeDefault(raw string) string
}

// AccountStorage is what the store consumes from `storage` (account list and password hints). Blocking.
type AccountStorage interface {
	// LoadAccounts is `storage::load_accounts(engine, secrets, hints)`: reads the saved accounts and resolves each
	// one's password. NOTE (suspected defect (a) of the Rust code, kept): when the database is enabled but
	// `saved_accounts` fails, the real function returns the load with Mode still Core.
	LoadAccounts(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore, prefs platform.Preferences, identity platform.AppIdentity) store.AccountLoad
	// SetPasswordHint is `PasswordHints::set(id, has_password)`: remembers (true) or forgets (false) that the account
	// has a saved password, in the preferences.
	SetPasswordHint(prefs platform.Preferences, identity platform.AppIdentity, account domain.UUID, hasPassword bool)
}

// AudioPolicy is what the audio model consumes from `presentation::audio`.
type AudioPolicy interface {
	// LoadPreference is `AudioPreference::load(prefs, identity)`: an unreadable value is "System default".
	LoadPreference(prefs platform.Preferences, identity platform.AppIdentity) present.AudioPreference
	// SavePreference is `AudioPreference::save(prefs, identity)`.
	SavePreference(p present.AudioPreference, prefs platform.Preferences, identity platform.AppIdentity)
	// Resolve is `audio::resolve(preference, devices)`.
	Resolve(p present.AudioPreference, devices []domain.AudioDevice) present.SelectionPlan
	// Notices is `audio::notices(plan)` (visible notices for saved devices that are absent).
	Notices(loc i18n.Localizer, plan present.SelectionPlan) []string
	// Choices is `AudioChoice::choices(devices, saved, input)`.
	Choices(loc i18n.Localizer, devices []domain.AudioDevice, saved domain.Option[present.AudioDeviceKey], input bool) []present.AudioChoice
}
