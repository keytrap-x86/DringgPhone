package app

import (
	"sync"
	"sync/atomic"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
)

// guardedEngine is the engine the store talks to: it makes every blocking call announce itself to off(), so a call from
// the UI goroutine is found the first time it happens, with the fake engine as well as with the real one (the real
// adapter's own engine.Options.AssertOffUI only fires inside the real adapter). PersistenceStatus and TLSStatus never
// block and are exempt, as in the real adapter.
//
// It also implements the "unverified call" rule of the resync policy: an operation on a call that fails with NotFound
// while that call is unverified (its Ended event may have been lost) makes the call end locally, through onGone.
type guardedEngine struct {
	in     appengine.EngineClient
	off    func(what string)
	onGone func(call domain.CallID, err error)
	// down is set when Shutdown went through this wrapper (the store shuts the engine down only when it was running).
	down atomic.Bool
	// shutMu serialises Shutdown: a second caller waits for the first one and does nothing (the engine is shut down once).
	shutMu   sync.Mutex
	shutDone bool
}

var _ appengine.EngineClient = (*guardedEngine)(nil)
var _ appengine.AudioLevelReader = (*guardedEngine)(nil)
var _ appengine.CallRecorder = (*guardedEngine)(nil)

func (g *guardedEngine) gone(call domain.CallID, err error) error {
	if err != nil && g.onGone != nil {
		if ee, ok := domain.AsEngineError(err); ok && ee.Kind == domain.ErrNotFound {
			g.onGone(call, err)
		}
	}
	return err
}

func (g *guardedEngine) SetAvailability(a domain.Availability) error {
	g.off("SetAvailability")
	return g.in.SetAvailability(a)
}
func (g *guardedEngine) AddAccount(c domain.AccountConfiguration, p domain.Option[domain.Secret]) (domain.AccountID, error) {
	g.off("AddAccount")
	return g.in.AddAccount(c, p)
}
func (g *guardedEngine) RemoveAccount(id domain.AccountID) error {
	g.off("RemoveAccount")
	return g.in.RemoveAccount(id)
}
func (g *guardedEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	g.off("RemoveAccountIfIdle")
	return g.in.RemoveAccountIfIdle(id)
}
func (g *guardedEngine) SetRegistered(id domain.AccountID, r bool) error {
	g.off("SetRegistered")
	return g.in.SetRegistered(id, r)
}
func (g *guardedEngine) MakeCall(a domain.AccountID, d string) (domain.CallID, error) {
	g.off("MakeCall")
	return g.in.MakeCall(a, d)
}
func (g *guardedEngine) SubscribePresence(a domain.AccountID, d string) (domain.PresenceID, error) {
	g.off("SubscribePresence")
	return g.in.SubscribePresence(a, d)
}
func (g *guardedEngine) UnsubscribePresence(id domain.PresenceID) error {
	g.off("UnsubscribePresence")
	return g.in.UnsubscribePresence(id)
}
func (g *guardedEngine) Answer(c domain.CallID) error {
	g.off("Answer")
	return g.gone(c, g.in.Answer(c))
}
func (g *guardedEngine) HangUp(c domain.CallID) error {
	g.off("HangUp")
	return g.gone(c, g.in.HangUp(c))
}
func (g *guardedEngine) DeclineIncoming(c domain.CallID) error {
	g.off("DeclineIncoming")
	return g.gone(c, g.in.DeclineIncoming(c))
}
func (g *guardedEngine) SetHold(c domain.CallID, h bool) error {
	g.off("SetHold")
	return g.gone(c, g.in.SetHold(c, h))
}
func (g *guardedEngine) SetMute(c domain.CallID, m bool) error {
	g.off("SetMute")
	return g.gone(c, g.in.SetMute(c, m))
}
func (g *guardedEngine) SendDtmf(c domain.CallID, d string) error {
	g.off("SendDtmf")
	return g.gone(c, g.in.SendDtmf(c, d))
}
func (g *guardedEngine) Transfer(c domain.CallID, d string) error {
	g.off("Transfer")
	return g.gone(c, g.in.Transfer(c, d))
}

// TransferAttended: the core answers NotFound when EITHER call is missing, so the NotFound does not say which one is gone.
// It is never turned into a local end of the first argument. Instead each call is probed (Statistics, a short read-only
// engine call) and only a call the engine really does not know any more (NotFound) is ended locally, and only if it is
// unverified (see gone). The call that is still known stays untouched.
func (g *guardedEngine) TransferAttended(c, k domain.CallID) error {
	g.off("TransferAttended")
	err := g.in.TransferAttended(c, k)
	if ee, ok := domain.AsEngineError(err); ok && ee.Kind == domain.ErrNotFound && g.onGone != nil {
		for _, id := range []domain.CallID{c, k} {
			if _, perr := g.in.Statistics(id); perr != nil {
				if pe, ok := domain.AsEngineError(perr); ok && pe.Kind == domain.ErrNotFound {
					g.onGone(id, perr)
				}
			}
		}
	}
	return err
}
func (g *guardedEngine) HandleNetworkChange() error {
	g.off("HandleNetworkChange")
	return g.in.HandleNetworkChange()
}
func (g *guardedEngine) Statistics(c domain.CallID) (domain.CallStatistics, error) {
	g.off("Statistics")
	return g.in.Statistics(c)
}

// AudioLevel is the optional level read of the voice visualizer. A NotFound is NOT turned into a local end of the call (gone):
// the visualizer polls a call the window still shows, and ending it is the job of the operations the user asked for.
func (g *guardedEngine) AudioLevel(c domain.CallID) (float32, float32, error) {
	g.off("AudioLevel")
	return appengine.ReadAudioLevel(g.in, c)
}
func (g *guardedEngine) StartRecording(c domain.CallID, wavPath string) error {
	g.off("StartRecording")
	return g.gone(c, appengine.StartCallRecording(g.in, c, wavPath))
}
func (g *guardedEngine) StopRecording(c domain.CallID) error {
	g.off("StopRecording")
	return g.gone(c, appengine.StopCallRecording(g.in, c))
}
func (g *guardedEngine) RecordingState(c domain.CallID) (domain.RecordingState, error) {
	g.off("RecordingState")
	return appengine.CallRecordingState(g.in, c)
}
func (g *guardedEngine) SaveAccount(a domain.SavedAccount) (domain.UUID, error) {
	g.off("SaveAccount")
	return g.in.SaveAccount(a)
}
func (g *guardedEngine) SavedAccounts() ([]domain.SavedAccount, error) {
	g.off("SavedAccounts")
	return g.in.SavedAccounts()
}
func (g *guardedEngine) DeleteSavedAccount(u domain.UUID) error {
	g.off("DeleteSavedAccount")
	return g.in.DeleteSavedAccount(u)
}
func (g *guardedEngine) History(o, l int) ([]domain.HistoryEntry, error) {
	g.off("History")
	return g.in.History(o, l)
}
func (g *guardedEngine) HistoryCount() (int, error) {
	g.off("HistoryCount")
	return g.in.HistoryCount()
}
func (g *guardedEngine) DeleteHistoryEntry(id int64) error {
	g.off("DeleteHistoryEntry")
	return g.in.DeleteHistoryEntry(id)
}
func (g *guardedEngine) ClearHistory() error {
	g.off("ClearHistory")
	return g.in.ClearHistory()
}
func (g *guardedEngine) PersistenceStatus() domain.PersistenceStatus { return g.in.PersistenceStatus() }
func (g *guardedEngine) TLSStatus() domain.TlsStatus                 { return g.in.TLSStatus() }
func (g *guardedEngine) AudioDevices() ([]domain.AudioDevice, error) {
	g.off("AudioDevices")
	return g.in.AudioDevices()
}
func (g *guardedEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	g.off("SelectedAudioDevices")
	return g.in.SelectedAudioDevices()
}
func (g *guardedEngine) SetAudioDevices(c, p domain.AudioDeviceSelection) error {
	g.off("SetAudioDevices")
	return g.in.SetAudioDevices(c, p)
}
func (g *guardedEngine) RefreshAudioDevices() error {
	g.off("RefreshAudioDevices")
	return g.in.RefreshAudioDevices()
}
func (g *guardedEngine) Shutdown() {
	g.off("Shutdown")
	g.shutMu.Lock()
	defer g.shutMu.Unlock()
	if g.shutDone {
		return
	}
	g.down.Store(true)
	g.in.Shutdown()
	g.shutDone = true
}

// guardedSecrets makes every credential-store call announce itself to off() (the OS store can show a prompt and block
// for minutes). The real store also refuses UI-goroutine calls itself (secrets.Options.OnUIGoroutine); this wrapper does
// the same for the in-memory store, so the rule holds in tests.
type guardedSecrets struct {
	in  platform.SecretStore
	off func(what string)
}

var _ platform.SecretStore = guardedSecrets{}

func (g guardedSecrets) Password(a domain.UUID) (domain.Option[domain.Secret], error) {
	g.off("SecretStore.Password")
	return g.in.Password(a)
}
func (g guardedSecrets) SetPassword(p domain.Secret, a domain.UUID) error {
	g.off("SecretStore.SetPassword")
	return g.in.SetPassword(p, a)
}
func (g guardedSecrets) DeletePassword(a domain.UUID) error {
	g.off("SecretStore.DeletePassword")
	return g.in.DeletePassword(a)
}
