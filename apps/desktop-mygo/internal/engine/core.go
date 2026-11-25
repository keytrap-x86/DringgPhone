package engine

import (
	"sync"

	"dringgphone/desktop/internal/core/domain"
	appengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/dgcore"
)

// CoreEngine is the EngineClient over the real core (Rust `CoreEngine`). Safe for concurrent use.
//
// Threading, for EVERY method that talks to the core: a synchronous pass-through to exactly one dg_*
// call; it blocks until the core's engine thread executed the request (milliseconds; never on the network
// or the sound device). No locking, queue, retry or goroutine is added. NEVER call one on the UI goroutine;
// the contract is documented, not enforced. Calls after Shutdown fail with InvalidState "engine has been
// shut down". Methods that never call the core (PersistenceStatus, TLSStatus, Pump, Core) are non-blocking.
type CoreEngine struct {
	eng         *dgcore.Engine
	pump        *Pump
	tls         domain.TlsStatus
	persistence domain.PersistenceStatus

	mu          sync.Mutex
	shutdownErr error
}

var _ appengine.EngineClient = (*CoreEngine)(nil)

// Core is the binding's engine (diagnostics such as RTP statistics or queue counters in live tests).
func (c *CoreEngine) Core() *dgcore.Engine { return c.eng }

// Pump is the event pump of this engine (start it with Pump.Start, join it after Shutdown).
func (c *CoreEngine) Pump() *Pump { return c.pump }

// SetAvailability opts into global own presence / local DND (dg_engine_set_availability). An Availability
// value this adapter does not know is refused with InvalidArgument (Rust's enum is closed).
func (c *CoreEngine) SetAvailability(a domain.Availability) error {
	switch a {
	case domain.AvailabilityAvailable, domain.AvailabilityBusy, domain.AvailabilityAway, domain.AvailabilityDoNotDisturb:
	default:
		return domain.NewEngineError(domain.ErrInvalidArgument, "unknown availability "+a.String())
	}
	return result(c.eng.SetAvailability(availability(a)))
}

// AddAccount adds a live account (dg_account_add). The password goes from the argument to the C call and is
// never retained or printed.
func (c *CoreEngine) AddAccount(config domain.AccountConfiguration, password domain.Option[string]) (domain.AccountID, error) {
	id, err := c.eng.AccountAdd(accountConfig(config, password))
	if err != nil {
		return 0, MapError(err)
	}
	return domain.AccountID(id), nil
}

// RemoveAccount is dg_account_remove (unregisters best effort; the account's calls end).
func (c *CoreEngine) RemoveAccount(id domain.AccountID) error {
	return result(c.eng.AccountRemove(int32(id)))
}

// RemoveAccountIfIdle is dg_account_remove_if_idle (InvalidState while the account has a live call).
func (c *CoreEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	return result(c.eng.AccountRemoveIfIdle(int32(id)))
}

// SetRegistered is dg_account_set_registered.
func (c *CoreEngine) SetRegistered(id domain.AccountID, registered bool) error {
	return result(c.eng.AccountSetRegistered(int32(id), registered))
}

// MakeCall is dg_call_make.
func (c *CoreEngine) MakeCall(account domain.AccountID, destination string) (domain.CallID, error) {
	id, err := c.eng.CallMake(int32(account), destination)
	if err != nil {
		return 0, MapError(err)
	}
	return domain.CallID(id), nil
}

// SubscribePresence is dg_presence_subscribe.
func (c *CoreEngine) SubscribePresence(account domain.AccountID, destination string) (domain.PresenceID, error) {
	id, err := c.eng.PresenceSubscribe(int32(account), destination)
	if err != nil {
		return 0, MapError(err)
	}
	return domain.PresenceID(id), nil
}

// UnsubscribePresence is dg_presence_unsubscribe.
func (c *CoreEngine) UnsubscribePresence(id domain.PresenceID) error {
	return result(c.eng.PresenceUnsubscribe(int32(id)))
}

// Answer is dg_call_answer.
func (c *CoreEngine) Answer(call domain.CallID) error { return result(c.eng.CallAnswer(int32(call))) }

// HangUp is dg_call_hangup with status 0: the core's default (BYE / CANCEL / 603 for a ringing incoming call).
func (c *CoreEngine) HangUp(call domain.CallID) error {
	return result(c.eng.CallHangup(int32(call), 0))
}

// DeclineIncoming is dg_call_hangup with status 486 (Busy Here).
func (c *CoreEngine) DeclineIncoming(call domain.CallID) error {
	return result(c.eng.CallHangup(int32(call), 486))
}

// SetHold is dg_call_set_hold.
func (c *CoreEngine) SetHold(call domain.CallID, hold bool) error {
	return result(c.eng.CallSetHold(int32(call), hold))
}

// SetMute is dg_call_set_mute.
func (c *CoreEngine) SetMute(call domain.CallID, mute bool) error {
	return result(c.eng.CallSetMute(int32(call), mute))
}

// SendDtmf is dg_call_send_dtmf.
func (c *CoreEngine) SendDtmf(call domain.CallID, digits string) error {
	return result(c.eng.CallSendDTMF(int32(call), digits))
}

// Transfer is dg_call_transfer (blind, RFC 3515 REFER); progress arrives as CallTransferEvent.
func (c *CoreEngine) Transfer(call domain.CallID, destination string) error {
	return result(c.eng.CallTransfer(int32(call), destination))
}

// TransferAttended is dg_call_transfer_attended.
func (c *CoreEngine) TransferAttended(call, consultation domain.CallID) error {
	return result(c.eng.CallTransferAttended(int32(call), int32(consultation)))
}

// HandleNetworkChange is dg_engine_handle_network_change; it returns at once, the recovery runs 500 ms later.
func (c *CoreEngine) HandleNetworkChange() error { return result(c.eng.NetworkChange()) }

// Statistics is dg_call_get_stats.
func (c *CoreEngine) Statistics(call domain.CallID) (domain.CallStatistics, error) {
	s, err := c.eng.CallStats(int32(call))
	if err != nil {
		return domain.CallStatistics{}, MapError(err)
	}
	return statistics(s), nil
}

// SaveAccount is dg_saved_account_put; the returned uuid must parse (else Internal).
func (c *CoreEngine) SaveAccount(account domain.SavedAccount) (domain.UUID, error) {
	s, err := c.eng.SavedAccountPut(savedToBinding(account))
	if err != nil {
		return domain.UUID{}, MapError(err)
	}
	u, ok := domain.ParseUUID(s).Get()
	if !ok {
		return domain.UUID{}, domain.NewEngineError(domain.ErrInternal, "the core returned an invalid uuid")
	}
	return u, nil
}

// SavedAccounts lists the saved accounts (dg_saved_account_count + dg_saved_account_get per row).
func (c *CoreEngine) SavedAccounts() ([]domain.SavedAccount, error) {
	l, err := c.eng.SavedAccounts()
	if err != nil {
		return nil, MapError(err)
	}
	out := make([]domain.SavedAccount, 0, len(l))
	for _, a := range l {
		out = append(out, savedFromBinding(a))
	}
	return out, nil
}

// DeleteSavedAccount is dg_saved_account_delete.
func (c *CoreEngine) DeleteSavedAccount(uuid domain.UUID) error {
	return result(c.eng.SavedAccountDelete(uuid.String()))
}

// History reads up to limit rows from offset (newest first); one dg_history_get per row.
func (c *CoreEngine) History(offset, limit int) ([]domain.HistoryEntry, error) {
	l, err := c.eng.History(offset, limit)
	if err != nil {
		return nil, MapError(err)
	}
	out := make([]domain.HistoryEntry, 0, len(l))
	for _, h := range l {
		out = append(out, history(h))
	}
	return out, nil
}

// HistoryCount is dg_history_count.
func (c *CoreEngine) HistoryCount() (int, error) {
	n, err := c.eng.HistoryCount()
	if err != nil {
		return 0, MapError(err)
	}
	return n, nil
}

// DeleteHistoryEntry is dg_history_delete.
func (c *CoreEngine) DeleteHistoryEntry(id int64) error { return result(c.eng.HistoryDelete(id)) }

// ClearHistory is dg_history_clear.
func (c *CoreEngine) ClearHistory() error { return result(c.eng.HistoryClear()) }

// PersistenceStatus is what Create decided; it never calls the core.
func (c *CoreEngine) PersistenceStatus() domain.PersistenceStatus { return c.persistence }

// TLSStatus is what Create decided; it never calls the core.
func (c *CoreEngine) TLSStatus() domain.TlsStatus { return c.tls }

// AudioDevices lists the cached device list (dg_audio_device_count + dg_audio_device_get_full per device).
func (c *CoreEngine) AudioDevices() ([]domain.AudioDevice, error) {
	l, err := c.eng.AudioDevices()
	if err != nil {
		return nil, MapError(err)
	}
	out := make([]domain.AudioDevice, 0, len(l))
	for _, d := range l {
		out = append(out, device(d))
	}
	return out, nil
}

// SelectedAudioDevices is dg_audio_get_devices.
func (c *CoreEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	cap, play, err := c.eng.AudioGetDevices()
	if err != nil {
		return domain.AudioDeviceSelection{}, domain.AudioDeviceSelection{}, MapError(err)
	}
	return selectionFromBinding(cap), selectionFromBinding(play), nil
}

// SetAudioDevices is dg_audio_set_devices.
func (c *CoreEngine) SetAudioDevices(capture, playback domain.AudioDeviceSelection) error {
	return result(c.eng.AudioSetDevices(selectionToBinding(capture), selectionToBinding(playback)))
}

// RefreshAudioDevices is dg_audio_refresh_devices.
func (c *CoreEngine) RefreshAudioDevices() error { return result(c.eng.RefreshAudioDevices()) }

// Shutdown hangs up all calls, unregisters all accounts (bounded wait inside the core), stops the core and
// ends the event flow: blocks about a second, so never on the UI goroutine. Idempotent and safe from any
// goroutine; a concurrent second call waits for the first.
//
// Order (what the app wiring may rely on): (1) the pump stops waiting for a busy sink, (2) dg_engine_destroy
// runs, (3) when it returned the hand-off closes: the pump goroutine drains what is buffered and ends, so
// after Pump().Join returned true the sink is no longer running and will not run again. It may be called from
// the sink (the pump goroutine) but then Join must not be called from there.
//
// Do NOT rely on the last events of a shutdown (the Registration None of an unregistered account, the Ended of
// a hung-up call): the core emits them while it destroys, and they reach the sink only if the consumer keeps
// up. Events still queued inside dgcore when destroy returns are discarded (ADR 0016), unlike Rust's
// channel, which the pump drains: a deviation (measured: a handler stuck during destroy saw 1 of 3 events). A
// consumer that needs final state must read it before calling Shutdown.
//
// The result of the destroy is kept (ShutdownError). It fails only when called from a dgcore handler thread
// (the OnLog handler of Options): there Shutdown does nothing, as Rust's CoreEngine::shutdown ignores the same
// error, but the error is visible through ShutdownError. If it fails, the engine stays usable and Shutdown
// may be called again from another goroutine.
func (c *CoreEngine) Shutdown() {
	c.pump.release()
	err := c.eng.Destroy()
	c.mu.Lock()
	c.shutdownErr = err
	c.mu.Unlock()
	if err != nil {
		c.pump.rearm()
		return
	}
	c.pump.finish()
}

// ShutdownError is the error of the last dg_engine_destroy (nil after a clean shutdown).
func (c *CoreEngine) ShutdownError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shutdownErr
}
