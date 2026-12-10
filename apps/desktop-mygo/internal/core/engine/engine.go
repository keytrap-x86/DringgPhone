package engine

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// MaxCalls is the maximum number of live calls the core accepts (`DG_MAX_CALLS`).
const MaxCalls = 4

// EngineClient is the phone engine as the app sees it. All methods may block briefly; implementations must be safe for
// concurrent use.
type EngineClient interface {
	// SetAvailability sets the own availability. Default (DefaultOptionalOps): InvalidState "Own availability is
	// unsupported by this engine".
	SetAvailability(availability domain.Availability) error
	// AddAccount hands an account to the engine. `password` is forwarded to the engine only; it is never retained.
	AddAccount(config domain.AccountConfiguration, password domain.Option[domain.Secret]) (domain.AccountID, error)
	RemoveAccount(id domain.AccountID) error
	// RemoveAccountIfIdle removes the account only when it has no live call. Default: InvalidState "Atomic account
	// handoff unavailable".
	RemoveAccountIfIdle(id domain.AccountID) error
	SetRegistered(id domain.AccountID, registered bool) error
	MakeCall(account domain.AccountID, destination string) (domain.CallID, error)
	SubscribePresence(account domain.AccountID, destination string) (domain.PresenceID, error)
	UnsubscribePresence(id domain.PresenceID) error
	Answer(call domain.CallID) error
	HangUp(call domain.CallID) error
	// DeclineIncoming rejects a ringing call on this branch only. Default: InvalidState "Branch-local rejection is
	// unavailable".
	DeclineIncoming(call domain.CallID) error
	SetHold(call domain.CallID, hold bool) error
	SetMute(call domain.CallID, mute bool) error
	SendDtmf(call domain.CallID, digits string) error
	// Transfer is a blind transfer (REFER). Progress arrives as domain.CallTransferEvent.
	Transfer(call domain.CallID, destination string) error
	TransferAttended(call, consultation domain.CallID) error
	// HandleNetworkChange: the network changed (or the machine woke up): the core re-registers and re-INVITEs live calls.
	HandleNetworkChange() error
	Statistics(call domain.CallID) (domain.CallStatistics, error)

	// Persistence. All fail with InvalidState when PersistenceStatus is not Enabled.
	SaveAccount(account domain.SavedAccount) (domain.UUID, error)
	SavedAccounts() ([]domain.SavedAccount, error)
	DeleteSavedAccount(uuid domain.UUID) error
	History(offset, limit int) ([]domain.HistoryEntry, error)
	HistoryCount() (int, error)
	DeleteHistoryEntry(id int64) error
	ClearHistory() error
	PersistenceStatus() domain.PersistenceStatus
	TLSStatus() domain.TlsStatus

	AudioDevices() ([]domain.AudioDevice, error)
	SelectedAudioDevices() (capture, playback domain.AudioDeviceSelection, err error)
	SetAudioDevices(capture, playback domain.AudioDeviceSelection) error
	RefreshAudioDevices() error

	// Shutdown blocks about a second. Never call on a UI goroutine.
	Shutdown()
}

// AudioLevelReader is the optional operation of an engine that can say how loud a call is now (the voice visualizer of the
// call card). It is not part of EngineClient so that an engine without it (a test double) stays valid; the wrappers forward it
// with ReadAudioLevel. (A core LIBRARY without dg_call_get_audio_level does not load at all: dgcore binds every function, so
// every library the app ships must be rebuilt.) The call blocks until the engine thread answers: never from the UI goroutine.
type AudioLevelReader interface {
	// AudioLevel returns the linear 0..1 levels of what the remote party sends (remote) and of what is sent to it (local);
	// 0, 0 and no error for a call without flowing media (not answered, on hold).
	AudioLevel(call domain.CallID) (remote, local float32, err error)
}

// Every wrapper in the chain from the store to the core forwards AudioLevel; one that forgot would make the visualizer silently
// dead (ReadAudioLevel answers InvalidState), so each states it at compile time (the other two are in internal/engine and
// internal/app, and TestVoiceVisualizerPreferencePublishedSavedAndRead reads a level through the whole chain).
var (
	_ AudioLevelReader = NoEngine{}
	_ AudioLevelReader = (*GatewayEngine)(nil)
	_ AudioLevelReader = (*LiveNoEngine)(nil)
	_ AudioLevelReader = (*FakeEngine)(nil)
)

// ReadAudioLevel reads the level of a call through e when it implements AudioLevelReader, else it fails with InvalidState
// ("The audio level is unsupported by this engine"), never a panic.
func ReadAudioLevel(e EngineClient, call domain.CallID) (remote, local float32, err error) {
	if r, ok := e.(AudioLevelReader); ok {
		return r.AudioLevel(call)
	}
	return 0, 0, domain.NewEngineError(domain.ErrInvalidState, "The audio level is unsupported by this engine")
}

// CallRecorder is the optional operation of an engine that supports local WAV call recording.
type CallRecorder interface {
	StartRecording(call domain.CallID, wavPath string) error
	StopRecording(call domain.CallID) error
	RecordingState(call domain.CallID) (domain.RecordingState, error)
}

var (
	_ CallRecorder = NoEngine{}
	_ CallRecorder = (*GatewayEngine)(nil)
	_ CallRecorder = (*LiveNoEngine)(nil)
	_ CallRecorder = (*FakeEngine)(nil)
)

// StartCallRecording starts recording through e when it implements CallRecorder.
func StartCallRecording(e EngineClient, call domain.CallID, wavPath string) error {
	if r, ok := e.(CallRecorder); ok {
		return r.StartRecording(call, wavPath)
	}
	return domain.NewEngineError(domain.ErrInvalidState, "Call recording is unsupported by this engine")
}

// StopCallRecording stops recording through e when it implements CallRecorder.
func StopCallRecording(e EngineClient, call domain.CallID) error {
	if r, ok := e.(CallRecorder); ok {
		return r.StopRecording(call)
	}
	return domain.NewEngineError(domain.ErrInvalidState, "Call recording is unsupported by this engine")
}

// CallRecordingState queries recording state through e when it implements CallRecorder.
func CallRecordingState(e EngineClient, call domain.CallID) (domain.RecordingState, error) {
	if r, ok := e.(CallRecorder); ok {
		return r.RecordingState(call)
	}
	return domain.RecordingNone, domain.NewEngineError(domain.ErrInvalidState, "Call recording is unsupported by this engine")
}

// DefaultOptionalOps provides the Rust trait defaults of the three optional operations. Embed it in an EngineClient
// implementation that does not support them; a method defined on the outer type wins. The zero value is ready; it is
// stateless and safe for concurrent use.
type DefaultOptionalOps struct{}

// SetAvailability fails with InvalidState "Own availability is unsupported by this engine".
func (DefaultOptionalOps) SetAvailability(domain.Availability) error {
	return domain.NewEngineError(domain.ErrInvalidState, "Own availability is unsupported by this engine")
}

// RemoveAccountIfIdle fails with InvalidState "Atomic account handoff unavailable".
func (DefaultOptionalOps) RemoveAccountIfIdle(domain.AccountID) error {
	return domain.NewEngineError(domain.ErrInvalidState, "Atomic account handoff unavailable")
}

// DeclineIncoming fails with InvalidState "Branch-local rejection is unavailable".
func (DefaultOptionalOps) DeclineIncoming(domain.CallID) error {
	return domain.NewEngineError(domain.ErrInvalidState, "Branch-local rejection is unavailable")
}

// NoEngine is the stand-in used when the engine could not be created: every operation fails with a clear message
// (InvalidState "The phone engine is not running." in the Loc language), except RemoveAccountIfIdle and
// DeclineIncoming, which keep the trait defaults as in Rust (SetAvailability is overridden: it reports "not running").
// Stateless apart from Loc; safe for concurrent use.
type NoEngine struct {
	DefaultOptionalOps
	// Loc translates the "not running" message; the zero value is English.
	Loc i18n.Localizer
}

// notRunning fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) notRunning() error {
	return domain.NewEngineError(domain.ErrInvalidState, n.Loc.T(i18n.ErrEngineNotRunning))
}

// SetAvailability fails with "The phone engine is not running." (Rust overrides the trait default here).
func (n NoEngine) SetAvailability(domain.Availability) error { return n.notRunning() }

// AddAccount fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) AddAccount(domain.AccountConfiguration, domain.Option[domain.Secret]) (domain.AccountID, error) {
	return 0, n.notRunning()
}

// RemoveAccount fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) RemoveAccount(domain.AccountID) error { return n.notRunning() }

// SetRegistered fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SetRegistered(domain.AccountID, bool) error {
	return n.notRunning()
}

// MakeCall fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) MakeCall(domain.AccountID, string) (domain.CallID, error) {
	return 0, n.notRunning()
}

// SubscribePresence fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SubscribePresence(domain.AccountID, string) (domain.PresenceID, error) {
	return 0, n.notRunning()
}

// UnsubscribePresence fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) UnsubscribePresence(domain.PresenceID) error { return n.notRunning() }

// Answer fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) Answer(domain.CallID) error { return n.notRunning() }

// HangUp fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) HangUp(domain.CallID) error { return n.notRunning() }

// SetHold fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SetHold(domain.CallID, bool) error { return n.notRunning() }

// SetMute fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SetMute(domain.CallID, bool) error { return n.notRunning() }

// AudioLevel fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) AudioLevel(domain.CallID) (float32, float32, error) { return 0, 0, n.notRunning() }

// StartRecording fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) StartRecording(domain.CallID, string) error { return n.notRunning() }

// StopRecording fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) StopRecording(domain.CallID) error { return n.notRunning() }

// RecordingState fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) RecordingState(domain.CallID) (domain.RecordingState, error) {
	return domain.RecordingNone, n.notRunning()
}

// SendDtmf fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SendDtmf(domain.CallID, string) error { return n.notRunning() }

// Transfer fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) Transfer(domain.CallID, string) error { return n.notRunning() }

// TransferAttended fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) TransferAttended(domain.CallID, domain.CallID) error {
	return n.notRunning()
}

// HandleNetworkChange fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) HandleNetworkChange() error { return n.notRunning() }

// Statistics fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) Statistics(domain.CallID) (domain.CallStatistics, error) {
	return domain.CallStatistics{}, n.notRunning()
}

// SaveAccount fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SaveAccount(domain.SavedAccount) (domain.UUID, error) {
	return domain.UUID{}, n.notRunning()
}

// SavedAccounts fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SavedAccounts() ([]domain.SavedAccount, error) { return nil, n.notRunning() }

// DeleteSavedAccount fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) DeleteSavedAccount(domain.UUID) error { return n.notRunning() }

// History fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) History(int, int) ([]domain.HistoryEntry, error) {
	return nil, n.notRunning()
}

// HistoryCount fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) HistoryCount() (int, error) { return 0, n.notRunning() }

// DeleteHistoryEntry fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) DeleteHistoryEntry(int64) error { return n.notRunning() }

// ClearHistory fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) ClearHistory() error { return n.notRunning() }

// PersistenceStatus is Unknown.
func (NoEngine) PersistenceStatus() domain.PersistenceStatus { return domain.PersistenceUnknown() }

// TLSStatus is Unknown.
func (NoEngine) TLSStatus() domain.TlsStatus { return domain.TLSUnknown() }

// AudioDevices fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) AudioDevices() ([]domain.AudioDevice, error) {
	return nil, n.notRunning()
}

// SelectedAudioDevices fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	return domain.AudioDeviceSelection{}, domain.AudioDeviceSelection{}, n.notRunning()
}

// SetAudioDevices fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) SetAudioDevices(domain.AudioDeviceSelection, domain.AudioDeviceSelection) error {
	return n.notRunning()
}

// RefreshAudioDevices fails with InvalidState "The phone engine is not running." in the Loc language.
func (n NoEngine) RefreshAudioDevices() error { return n.notRunning() }

// Shutdown is a no-op.
func (NoEngine) Shutdown() {}

var _ EngineClient = NoEngine{}
