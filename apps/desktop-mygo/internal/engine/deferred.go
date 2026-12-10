package engine

import (
	"sync"
	"sync/atomic"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
)

// DeferredEngine is an EngineClient whose real engine arrives later (port of deferred.rs). The GUI opens its
// window first ("Engine starting...") and creates the core engine on a worker; until then every operation
// fails like NoEngine ("not running"). The engine is installed once; after that every call is forwarded.
//
// Safe for concurrent use: the installed engine is read through an atomic pointer, so a call racing with
// Set sees either NoEngine or the real engine, never a torn state. The threading contract of the installed
// engine applies to every forwarded call.
type DeferredEngine struct {
	mu     sync.Mutex // serialises Set
	inner  atomic.Pointer[appengine.EngineClient]
	absent appengine.NoEngine
}

var _ appengine.EngineClient = (*DeferredEngine)(nil)
var _ appengine.AudioLevelReader = (*DeferredEngine)(nil)
var _ appengine.AudioLevelReader = (*CoreEngine)(nil)
var _ appengine.CallRecorder = (*DeferredEngine)(nil)
var _ appengine.CallRecorder = (*CoreEngine)(nil)

// NewDeferredEngine returns an engine that behaves like NoEngine (English text) until Set.
func NewDeferredEngine() *DeferredEngine { return &DeferredEngine{} }

// NewDeferredEngineWith is NewDeferredEngine with a NoEngine whose Loc sets the language of the "not running" text.
func NewDeferredEngineWith(absent appengine.NoEngine) *DeferredEngine {
	return &DeferredEngine{absent: absent}
}

// Set installs the real engine (once); a second call is ignored and returns false. A nil engine is refused.
func (d *DeferredEngine) Set(engine appengine.EngineClient) bool {
	if engine == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inner.Load() != nil {
		return false
	}
	d.inner.Store(&engine)
	return true
}

// IsSet reports whether an engine is installed.
func (d *DeferredEngine) IsSet() bool { return d.inner.Load() != nil }

func (d *DeferredEngine) e() appengine.EngineClient {
	if p := d.inner.Load(); p != nil {
		return *p
	}
	return d.absent
}

func (d *DeferredEngine) SetAvailability(a domain.Availability) error {
	return d.e().SetAvailability(a)
}
func (d *DeferredEngine) AddAccount(c domain.AccountConfiguration, p domain.Option[domain.Secret]) (domain.AccountID, error) {
	return d.e().AddAccount(c, p)
}
func (d *DeferredEngine) RemoveAccount(id domain.AccountID) error { return d.e().RemoveAccount(id) }
func (d *DeferredEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	return d.e().RemoveAccountIfIdle(id)
}
func (d *DeferredEngine) SetRegistered(id domain.AccountID, r bool) error {
	return d.e().SetRegistered(id, r)
}
func (d *DeferredEngine) MakeCall(a domain.AccountID, dest string) (domain.CallID, error) {
	return d.e().MakeCall(a, dest)
}
func (d *DeferredEngine) SubscribePresence(a domain.AccountID, dest string) (domain.PresenceID, error) {
	return d.e().SubscribePresence(a, dest)
}
func (d *DeferredEngine) UnsubscribePresence(id domain.PresenceID) error {
	return d.e().UnsubscribePresence(id)
}
func (d *DeferredEngine) Answer(c domain.CallID) error          { return d.e().Answer(c) }
func (d *DeferredEngine) HangUp(c domain.CallID) error          { return d.e().HangUp(c) }
func (d *DeferredEngine) DeclineIncoming(c domain.CallID) error { return d.e().DeclineIncoming(c) }
func (d *DeferredEngine) SetHold(c domain.CallID, h bool) error { return d.e().SetHold(c, h) }
func (d *DeferredEngine) SetMute(c domain.CallID, m bool) error { return d.e().SetMute(c, m) }
func (d *DeferredEngine) SendDtmf(c domain.CallID, digits string) error {
	return d.e().SendDtmf(c, digits)
}
func (d *DeferredEngine) Transfer(c domain.CallID, dest string) error { return d.e().Transfer(c, dest) }
func (d *DeferredEngine) TransferAttended(c, consultation domain.CallID) error {
	return d.e().TransferAttended(c, consultation)
}
func (d *DeferredEngine) HandleNetworkChange() error { return d.e().HandleNetworkChange() }
func (d *DeferredEngine) Statistics(c domain.CallID) (domain.CallStatistics, error) {
	return d.e().Statistics(c)
}
func (d *DeferredEngine) AudioLevel(c domain.CallID) (float32, float32, error) {
	return appengine.ReadAudioLevel(d.e(), c)
}
func (d *DeferredEngine) StartRecording(c domain.CallID, wavPath string) error {
	return appengine.StartCallRecording(d.e(), c, wavPath)
}
func (d *DeferredEngine) StopRecording(c domain.CallID) error {
	return appengine.StopCallRecording(d.e(), c)
}
func (d *DeferredEngine) RecordingState(c domain.CallID) (domain.RecordingState, error) {
	return appengine.CallRecordingState(d.e(), c)
}
func (d *DeferredEngine) SaveAccount(a domain.SavedAccount) (domain.UUID, error) {
	return d.e().SaveAccount(a)
}
func (d *DeferredEngine) SavedAccounts() ([]domain.SavedAccount, error) { return d.e().SavedAccounts() }
func (d *DeferredEngine) DeleteSavedAccount(u domain.UUID) error        { return d.e().DeleteSavedAccount(u) }
func (d *DeferredEngine) History(offset, limit int) ([]domain.HistoryEntry, error) {
	return d.e().History(offset, limit)
}
func (d *DeferredEngine) HistoryCount() (int, error)        { return d.e().HistoryCount() }
func (d *DeferredEngine) DeleteHistoryEntry(id int64) error { return d.e().DeleteHistoryEntry(id) }
func (d *DeferredEngine) ClearHistory() error               { return d.e().ClearHistory() }
func (d *DeferredEngine) PersistenceStatus() domain.PersistenceStatus {
	return d.e().PersistenceStatus()
}
func (d *DeferredEngine) TLSStatus() domain.TlsStatus { return d.e().TLSStatus() }
func (d *DeferredEngine) AudioDevices() ([]domain.AudioDevice, error) {
	return d.e().AudioDevices()
}
func (d *DeferredEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	return d.e().SelectedAudioDevices()
}
func (d *DeferredEngine) SetAudioDevices(c, p domain.AudioDeviceSelection) error {
	return d.e().SetAudioDevices(c, p)
}
func (d *DeferredEngine) RefreshAudioDevices() error { return d.e().RefreshAudioDevices() }
func (d *DeferredEngine) Shutdown()                  { d.e().Shutdown() }
