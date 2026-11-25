package intents

import (
	"fmt"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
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

// AccountStorageMode mirrors `storage::AccountStorageMode`: how the account list of this session is stored.
type AccountStorageMode int

// AccountStorageMode values (the names of package store).
const (
	// StorageCore: the core database owns the settings; every change is written to it. (Also the zero value, as the
	// Rust enum's first variant.)
	StorageCore AccountStorageMode = iota
	// StorageSessionOnly: no database: the list lives in memory for this session only.
	StorageSessionOnly
)

// AccountStorageIssueKind mirrors `storage::AccountStorageIssueKind`.
type AccountStorageIssueKind int

// AccountStorageIssueKind values.
const (
	IssueDatabaseUnavailable AccountStorageIssueKind = iota
	IssueLoadFailed
)

// AccountStorageIssue mirrors `storage::AccountStorageIssue`: a non-blocking problem with the stored accounts.
type AccountStorageIssue struct {
	Kind   AccountStorageIssueKind
	Title  string
	Detail string
	// Path is the file the issue is about, for "Show in folder".
	Path domain.Option[string]
}

// LoadedAccount mirrors `storage::LoadedAccount`: one saved account with what the secret store said about it. The
// password is transient (handed to the engine, then dropped). Implementations must make formatting print it redacted.
type LoadedAccount struct {
	Settings         domain.StoredAccount
	Password         domain.Option[string]
	PasswordRequired bool
}

// Format redacts the password (Rust's manual Debug prints "<redacted>"): %v, %+v and %#v never show it.
func (a LoadedAccount) Format(f fmt.State, verb rune) {
	pw := "None"
	if a.Password.IsSome() {
		pw = `Some("<redacted>")`
	}
	_, _ = fmt.Fprintf(f, "LoadedAccount{Settings: %+v, Password: %s, PasswordRequired: %t}", a.Settings, pw, a.PasswordRequired)
}

var _ fmt.Formatter = LoadedAccount{}

// AccountLoad mirrors `storage::AccountLoad`.
type AccountLoad struct {
	Accounts []LoadedAccount
	// Mode is absent when the load could not decide (Rust `None`; the store then uses SessionOnly).
	Mode   domain.Option[AccountStorageMode]
	Issues []AccountStorageIssue
	// Errors to show (credential store failures).
	Errors []domain.PresentableError
}

// AccountStorage is what the store consumes from `storage` (account list and password hints). Blocking.
type AccountStorage interface {
	// LoadAccounts is `storage::load_accounts(engine, secrets, hints)`: reads the saved accounts and resolves each
	// one's password. NOTE (suspected defect (a) of the Rust code, kept): when the database is enabled but
	// `saved_accounts` fails, the real function returns the load with Mode still Core.
	LoadAccounts(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore, prefs platform.Preferences, identity platform.AppIdentity) AccountLoad
	// SetPasswordHint is `PasswordHints::set(id, has_password)`: remembers (true) or forgets (false) that the account
	// has a saved password, in the preferences.
	SetPasswordHint(prefs platform.Preferences, identity platform.AppIdentity, account domain.UUID, hasPassword bool)
}

// AudioDeviceKey mirrors `presentation::audio::AudioDeviceKey`: a device as the user chose it, by name and driver.
type AudioDeviceKey struct {
	Name   string
	Driver string
}

// AudioPreference mirrors `presentation::audio::AudioPreference`: the saved choice, absent = "System default".
type AudioPreference struct {
	Input  domain.Option[AudioDeviceKey]
	Output domain.Option[AudioDeviceKey]
}

// AudioPlan mirrors `presentation::audio::SelectionPlan`: what to ask the core for.
type AudioPlan struct {
	Capture  domain.AudioDeviceSelection
	Playback domain.AudioDeviceSelection
	// MissingInput and MissingOutput are saved devices that are not in the list now.
	MissingInput  domain.Option[AudioDeviceKey]
	MissingOutput domain.Option[AudioDeviceKey]
}

// AudioChoice mirrors `presentation::audio::AudioChoice`: one entry of a picker.
type AudioChoice struct {
	// Key is absent for "System default".
	Key   domain.Option[AudioDeviceKey]
	Title string
	// Connected is false for a saved device that is not connected now.
	Connected bool
}

// AudioPolicy is what the audio model consumes from `presentation::audio`.
type AudioPolicy interface {
	// LoadPreference is `AudioPreference::load(prefs, identity)`: an unreadable value is "System default".
	LoadPreference(prefs platform.Preferences, identity platform.AppIdentity) AudioPreference
	// SavePreference is `AudioPreference::save(prefs, identity)`.
	SavePreference(p AudioPreference, prefs platform.Preferences, identity platform.AppIdentity)
	// Resolve is `audio::resolve(preference, devices)`.
	Resolve(p AudioPreference, devices []domain.AudioDevice) AudioPlan
	// Notices is `audio::notices(plan)` (visible notices for saved devices that are absent).
	Notices(loc i18n.Localizer, plan AudioPlan) []string
	// Choices is `AudioChoice::choices(devices, saved, input)`.
	Choices(loc i18n.Localizer, devices []domain.AudioDevice, saved domain.Option[AudioDeviceKey], input bool) []AudioChoice
}
