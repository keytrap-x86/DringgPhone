package engine

import (
	"sync/atomic"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// LiveNoEngine is a NoEngine whose language can change at run time. NoEngine fixes its Loc at construction (and is a
// plain value), so after a language switch an engine that stays "not running" would keep the old text; LiveNoEngine
// resolves the localizer on every call.
//
// Safe for concurrent use: SetLocalizer may race with any operation (the localizer is swapped atomically; an
// operation uses the localizer that was current when it started). Create it with NewLiveNoEngine and share the
// pointer; do not copy it.
type LiveNoEngine struct {
	loc atomic.Pointer[i18n.Localizer]
}

// NewLiveNoEngine returns a not-running engine that speaks the language of loc.
func NewLiveNoEngine(loc i18n.Localizer) *LiveNoEngine {
	l := &LiveNoEngine{}
	l.SetLocalizer(loc)
	return l
}

// SetLocalizer replaces the localizer used by the following operations.
func (l *LiveNoEngine) SetLocalizer(loc i18n.Localizer) { l.loc.Store(&loc) }

// Localizer is the current localizer (English when none was set).
func (l *LiveNoEngine) Localizer() i18n.Localizer {
	if p := l.loc.Load(); p != nil {
		return *p
	}
	return i18n.Localizer{}
}

func (l *LiveNoEngine) cur() NoEngine { return NoEngine{Loc: l.Localizer()} }

// SetAvailability fails with the localized "not running" error.
func (l *LiveNoEngine) SetAvailability(a domain.Availability) error {
	return l.cur().SetAvailability(a)
}

// AddAccount fails with the localized "not running" error.
func (l *LiveNoEngine) AddAccount(c domain.AccountConfiguration, p domain.Option[domain.Secret]) (domain.AccountID, error) {
	return l.cur().AddAccount(c, p)
}

// RemoveAccount fails with the localized "not running" error.
func (l *LiveNoEngine) RemoveAccount(id domain.AccountID) error { return l.cur().RemoveAccount(id) }

// RemoveAccountIfIdle keeps the trait default, as NoEngine does.
func (l *LiveNoEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	return l.cur().RemoveAccountIfIdle(id)
}

// SetRegistered fails with the localized "not running" error.
func (l *LiveNoEngine) SetRegistered(id domain.AccountID, r bool) error {
	return l.cur().SetRegistered(id, r)
}

// MakeCall fails with the localized "not running" error.
func (l *LiveNoEngine) MakeCall(a domain.AccountID, d string) (domain.CallID, error) {
	return l.cur().MakeCall(a, d)
}

// SubscribePresence fails with the localized "not running" error.
func (l *LiveNoEngine) SubscribePresence(a domain.AccountID, d string) (domain.PresenceID, error) {
	return l.cur().SubscribePresence(a, d)
}

// UnsubscribePresence fails with the localized "not running" error.
func (l *LiveNoEngine) UnsubscribePresence(id domain.PresenceID) error {
	return l.cur().UnsubscribePresence(id)
}

// Answer fails with the localized "not running" error.
func (l *LiveNoEngine) Answer(c domain.CallID) error { return l.cur().Answer(c) }

// HangUp fails with the localized "not running" error.
func (l *LiveNoEngine) HangUp(c domain.CallID) error { return l.cur().HangUp(c) }

// DeclineIncoming keeps the trait default, as NoEngine does.
func (l *LiveNoEngine) DeclineIncoming(c domain.CallID) error { return l.cur().DeclineIncoming(c) }

// SetHold fails with the localized "not running" error.
func (l *LiveNoEngine) SetHold(c domain.CallID, h bool) error { return l.cur().SetHold(c, h) }

// SetMute fails with the localized "not running" error.
func (l *LiveNoEngine) SetMute(c domain.CallID, m bool) error { return l.cur().SetMute(c, m) }

// SendDtmf fails with the localized "not running" error.
func (l *LiveNoEngine) SendDtmf(c domain.CallID, d string) error { return l.cur().SendDtmf(c, d) }

// Transfer fails with the localized "not running" error.
func (l *LiveNoEngine) Transfer(c domain.CallID, d string) error { return l.cur().Transfer(c, d) }

// TransferAttended fails with the localized "not running" error.
func (l *LiveNoEngine) TransferAttended(c, d domain.CallID) error {
	return l.cur().TransferAttended(c, d)
}

// HandleNetworkChange fails with the localized "not running" error.
func (l *LiveNoEngine) HandleNetworkChange() error { return l.cur().HandleNetworkChange() }

// Statistics fails with the localized "not running" error.
func (l *LiveNoEngine) Statistics(c domain.CallID) (domain.CallStatistics, error) {
	return l.cur().Statistics(c)
}

// AudioLevel fails with the localized "not running" error.
func (l *LiveNoEngine) AudioLevel(c domain.CallID) (float32, float32, error) {
	return ReadAudioLevel(l.cur(), c)
}

// StartRecording fails with the localized "not running" error.
func (l *LiveNoEngine) StartRecording(c domain.CallID, wavPath string) error {
	return StartCallRecording(l.cur(), c, wavPath)
}

// StopRecording fails with the localized "not running" error.
func (l *LiveNoEngine) StopRecording(c domain.CallID) error {
	return StopCallRecording(l.cur(), c)
}

// RecordingState fails with the localized "not running" error.
func (l *LiveNoEngine) RecordingState(c domain.CallID) (domain.RecordingState, error) {
	return CallRecordingState(l.cur(), c)
}

// SaveAccount fails with the localized "not running" error.
func (l *LiveNoEngine) SaveAccount(a domain.SavedAccount) (domain.UUID, error) {
	return l.cur().SaveAccount(a)
}

// SavedAccounts fails with the localized "not running" error.
func (l *LiveNoEngine) SavedAccounts() ([]domain.SavedAccount, error) { return l.cur().SavedAccounts() }

// DeleteSavedAccount fails with the localized "not running" error.
func (l *LiveNoEngine) DeleteSavedAccount(u domain.UUID) error { return l.cur().DeleteSavedAccount(u) }

// History fails with the localized "not running" error.
func (l *LiveNoEngine) History(o, n int) ([]domain.HistoryEntry, error) { return l.cur().History(o, n) }

// HistoryCount fails with the localized "not running" error.
func (l *LiveNoEngine) HistoryCount() (int, error) { return l.cur().HistoryCount() }

// DeleteHistoryEntry fails with the localized "not running" error.
func (l *LiveNoEngine) DeleteHistoryEntry(id int64) error { return l.cur().DeleteHistoryEntry(id) }

// ClearHistory fails with the localized "not running" error.
func (l *LiveNoEngine) ClearHistory() error { return l.cur().ClearHistory() }

// PersistenceStatus is Unknown.
func (l *LiveNoEngine) PersistenceStatus() domain.PersistenceStatus {
	return l.cur().PersistenceStatus()
}

// TLSStatus is Unknown.
func (l *LiveNoEngine) TLSStatus() domain.TlsStatus { return l.cur().TLSStatus() }

// AudioDevices fails with the localized "not running" error.
func (l *LiveNoEngine) AudioDevices() ([]domain.AudioDevice, error) { return l.cur().AudioDevices() }

// SelectedAudioDevices fails with the localized "not running" error.
func (l *LiveNoEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	return l.cur().SelectedAudioDevices()
}

// SetAudioDevices fails with the localized "not running" error.
func (l *LiveNoEngine) SetAudioDevices(c, p domain.AudioDeviceSelection) error {
	return l.cur().SetAudioDevices(c, p)
}

// RefreshAudioDevices fails with the localized "not running" error.
func (l *LiveNoEngine) RefreshAudioDevices() error { return l.cur().RefreshAudioDevices() }

// Shutdown is a no-op.
func (l *LiveNoEngine) Shutdown() {}

var _ EngineClient = (*LiveNoEngine)(nil)
