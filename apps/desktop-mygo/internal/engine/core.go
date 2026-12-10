package engine

import (
	"sync"
	"time"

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
	calls       bindingCalls // nil in production: binding() uses eng; injectable command boundary in tests
	src         coreSource   // eng, or a stub in tests of Shutdown
	pump        *Pump
	tls         domain.TlsStatus
	persistence domain.PersistenceStatus
	offUI       func() // Options.AssertOffUI, may be nil

	shutMu      sync.Mutex // serialises Shutdown (never taken by a dgcore handler thread, see Shutdown)
	mu          sync.Mutex // guards shutdownErr, shutDone, drained
	shutdownErr error
	shutDone    bool // a destroy succeeded: shutdownErr is nil for good
	drained     bool
}

// coreSource is the part of *dgcore.Engine that Shutdown uses (a seam for deterministic tests).
type coreSource interface {
	DestroyWith(dgcore.DestroyOptions) error
	InHandler() bool
	DrainIncomplete() bool
}

var _ coreSource = (*dgcore.Engine)(nil)

// assertOffUI calls Options.AssertOffUI (development guard, nil in production). It runs at the entry of
// every EngineClient method that talks to the core, so a call from the UI goroutine is found in development
// the first time it happens.
func (c *CoreEngine) assertOffUI() {
	if c.offUI != nil {
		c.offUI()
	}
}

var _ appengine.EngineClient = (*CoreEngine)(nil)

// Core is the binding's engine (diagnostics such as RTP statistics or queue counters in live tests).
func (c *CoreEngine) Core() *dgcore.Engine { return c.eng }

// Pump is the event pump of this engine (start it with Pump.Start, join it after Shutdown).
func (c *CoreEngine) Pump() *Pump { return c.pump }

// SetAvailability opts into global own presence / local DND (dg_engine_set_availability). An Availability
// value this adapter does not know is refused with InvalidArgument (Rust's enum is closed).
func (c *CoreEngine) SetAvailability(a domain.Availability) error {
	c.assertOffUI()
	switch a {
	case domain.AvailabilityAvailable, domain.AvailabilityBusy, domain.AvailabilityAway, domain.AvailabilityDoNotDisturb:
	default:
		return domain.NewEngineError(domain.ErrInvalidArgument, "unknown availability "+a.String())
	}
	return result(c.binding().SetAvailability(availability(a)))
}

// AddAccount adds a live account (dg_account_add). The password goes from the argument to the C call and is
// never retained or printed.
func (c *CoreEngine) AddAccount(config domain.AccountConfiguration, password domain.Option[domain.Secret]) (domain.AccountID, error) {
	c.assertOffUI()
	id, err := c.binding().AccountAdd(accountConfig(config, password))
	if err != nil {
		return 0, MapError(err)
	}
	return domain.AccountID(id), nil
}

// RemoveAccount is dg_account_remove (unregisters best effort; the account's calls end).
func (c *CoreEngine) RemoveAccount(id domain.AccountID) error {
	c.assertOffUI()
	return result(c.binding().AccountRemove(int32(id)))
}

// RemoveAccountIfIdle is dg_account_remove_if_idle (InvalidState while the account has a live call).
func (c *CoreEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	c.assertOffUI()
	return result(c.binding().AccountRemoveIfIdle(int32(id)))
}

// SetRegistered is dg_account_set_registered.
func (c *CoreEngine) SetRegistered(id domain.AccountID, registered bool) error {
	c.assertOffUI()
	return result(c.binding().AccountSetRegistered(int32(id), registered))
}

// MakeCall is dg_call_make.
func (c *CoreEngine) MakeCall(account domain.AccountID, destination string) (domain.CallID, error) {
	c.assertOffUI()
	id, err := c.binding().CallMake(int32(account), destination)
	if err != nil {
		return 0, MapError(err)
	}
	return domain.CallID(id), nil
}

// SubscribePresence is dg_presence_subscribe.
func (c *CoreEngine) SubscribePresence(account domain.AccountID, destination string) (domain.PresenceID, error) {
	c.assertOffUI()
	id, err := c.binding().PresenceSubscribe(int32(account), destination)
	if err != nil {
		return 0, MapError(err)
	}
	return domain.PresenceID(id), nil
}

// UnsubscribePresence is dg_presence_unsubscribe.
func (c *CoreEngine) UnsubscribePresence(id domain.PresenceID) error {
	c.assertOffUI()
	return result(c.binding().PresenceUnsubscribe(int32(id)))
}

// Answer is dg_call_answer.
func (c *CoreEngine) Answer(call domain.CallID) error {
	c.assertOffUI()
	return result(c.binding().CallAnswer(int32(call)))
}

// HangUp is dg_call_hangup with status 0: the core's default (BYE / CANCEL / 603 for a ringing incoming call).
func (c *CoreEngine) HangUp(call domain.CallID) error {
	c.assertOffUI()
	return result(c.binding().CallHangup(int32(call), 0))
}

// DeclineIncoming is dg_call_hangup with status 486 (Busy Here).
func (c *CoreEngine) DeclineIncoming(call domain.CallID) error {
	c.assertOffUI()
	return result(c.binding().CallHangup(int32(call), 486))
}

// SetHold is dg_call_set_hold.
func (c *CoreEngine) SetHold(call domain.CallID, hold bool) error {
	c.assertOffUI()
	return result(c.binding().CallSetHold(int32(call), hold))
}

// SetMute is dg_call_set_mute.
func (c *CoreEngine) SetMute(call domain.CallID, mute bool) error {
	c.assertOffUI()
	return result(c.binding().CallSetMute(int32(call), mute))
}

// SendDtmf is dg_call_send_dtmf.
func (c *CoreEngine) SendDtmf(call domain.CallID, digits string) error {
	c.assertOffUI()
	return result(c.binding().CallSendDTMF(int32(call), digits))
}

// Transfer is dg_call_transfer (blind, RFC 3515 REFER); progress arrives as CallTransferEvent.
func (c *CoreEngine) Transfer(call domain.CallID, destination string) error {
	c.assertOffUI()
	return result(c.binding().CallTransfer(int32(call), destination))
}

// TransferAttended is dg_call_transfer_attended.
func (c *CoreEngine) TransferAttended(call, consultation domain.CallID) error {
	c.assertOffUI()
	return result(c.binding().CallTransferAttended(int32(call), int32(consultation)))
}

// HandleNetworkChange is dg_engine_handle_network_change; it returns at once, the recovery runs 500 ms later.
func (c *CoreEngine) HandleNetworkChange() error {
	c.assertOffUI()
	return result(c.binding().NetworkChange())
}

// Statistics is dg_call_get_stats.
func (c *CoreEngine) Statistics(call domain.CallID) (domain.CallStatistics, error) {
	c.assertOffUI()
	s, err := c.binding().CallStats(int32(call))
	if err != nil {
		return domain.CallStatistics{}, MapError(err)
	}
	return statistics(s), nil
}

// AudioLevel is dg_call_get_audio_level (appengine.AudioLevelReader). It blocks until the core's engine thread answers.
func (c *CoreEngine) AudioLevel(call domain.CallID) (remote, local float32, err error) {
	c.assertOffUI()
	remote, local, err = c.binding().CallAudioLevel(int32(call))
	if err != nil {
		return 0, 0, MapError(err)
	}
	return remote, local, nil
}

// StartRecording is dg_call_start_recording (appengine.CallRecorder).
func (c *CoreEngine) StartRecording(call domain.CallID, wavPath string) error {
	c.assertOffUI()
	return result(c.binding().CallStartRecording(int32(call), wavPath))
}

// StopRecording is dg_call_stop_recording (appengine.CallRecorder).
func (c *CoreEngine) StopRecording(call domain.CallID) error {
	c.assertOffUI()
	return result(c.binding().CallStopRecording(int32(call)))
}

// RecordingState is dg_call_get_recording_state (appengine.CallRecorder).
func (c *CoreEngine) RecordingState(call domain.CallID) (domain.RecordingState, error) {
	c.assertOffUI()
	s, _, err := c.binding().CallRecordingState(int32(call))
	if err != nil {
		return domain.RecordingNone, MapError(err)
	}
	return domain.RecordingStateFromRaw(s), nil
}

// SaveAccount is dg_saved_account_put; the returned uuid must parse (else Internal).
func (c *CoreEngine) SaveAccount(account domain.SavedAccount) (domain.UUID, error) {
	c.assertOffUI()
	s, err := c.binding().SavedAccountPut(savedToBinding(account))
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
	c.assertOffUI()
	l, err := c.binding().SavedAccounts()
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
	c.assertOffUI()
	return result(c.binding().SavedAccountDelete(uuid.String()))
}

// History reads up to limit rows from offset (newest first) in one batched dg_history_list call.
func (c *CoreEngine) History(offset, limit int) ([]domain.HistoryEntry, error) {
	c.assertOffUI()
	l, err := c.binding().History(offset, limit)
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
	c.assertOffUI()
	n, err := c.binding().HistoryCount()
	if err != nil {
		return 0, MapError(err)
	}
	return n, nil
}

// DeleteHistoryEntry is dg_history_delete.
func (c *CoreEngine) DeleteHistoryEntry(id int64) error {
	c.assertOffUI()
	return result(c.binding().HistoryDelete(id))
}

// ClearHistory is dg_history_clear.
func (c *CoreEngine) ClearHistory() error {
	c.assertOffUI()
	return result(c.binding().HistoryClear())
}

// PersistenceStatus is what Create decided; it never calls the core.
func (c *CoreEngine) PersistenceStatus() domain.PersistenceStatus { return c.persistence }

// TLSStatus is what Create decided; it never calls the core.
func (c *CoreEngine) TLSStatus() domain.TlsStatus { return c.tls }

// AudioDevices lists the cached device list (dg_audio_device_count + dg_audio_device_get_full per device).
func (c *CoreEngine) AudioDevices() ([]domain.AudioDevice, error) {
	c.assertOffUI()
	l, err := c.binding().AudioDevices()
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
	c.assertOffUI()
	cap, play, err := c.binding().AudioGetDevices()
	if err != nil {
		return domain.AudioDeviceSelection{}, domain.AudioDeviceSelection{}, MapError(err)
	}
	return selectionFromBinding(cap), selectionFromBinding(play), nil
}

// SetAudioDevices is dg_audio_set_devices.
func (c *CoreEngine) SetAudioDevices(capture, playback domain.AudioDeviceSelection) error {
	c.assertOffUI()
	return result(c.binding().AudioSetDevices(selectionToBinding(capture), selectionToBinding(playback)))
}

// RefreshAudioDevices is dg_audio_refresh_devices.
func (c *CoreEngine) RefreshAudioDevices() error {
	c.assertOffUI()
	return result(c.binding().RefreshAudioDevices())
}

// ShutdownDrainDeadline bounds the drain of Shutdown (see Shutdown): events that dgcore still queues when
// dg_engine_destroy returns, and the buffer of the pump, get this long (measured from the return of
// dg_engine_destroy) to reach the sink.
const ShutdownDrainDeadline = 500 * time.Millisecond

// Shutdown hangs up all calls, unregisters all accounts (bounded wait inside the core), stops the core and
// ends the event flow: blocks about a second plus at most ShutdownDrainDeadline, so never on the UI
// goroutine. Idempotent and safe from any goroutine; a concurrent second call waits for the first.
//
// Sequence: (1) dg_engine_destroy; (2) from its return no core callback can fire any more, and the events
// still queued in dgcore are delivered to the pump in order (overflow marker included) until the queue is
// empty or ShutdownDrainDeadline passed; (3) producers stop waiting (a stuck sink cannot hold the join),
// dgcore's delivery goroutine is joined and the hand-off closes; (4) the pump goroutine drains its buffer to
// the sink, and Shutdown waits for that until the same deadline. Rust's pump drains its channel the same way.
//
// WHAT IS GUARANTEED when Shutdown returns, called from any goroutine except the sink:
//   - with a responsive sink, every event the core emitted up to the return of dg_engine_destroy (the final
//     Registration None of a removed or unregistered account, the Ended of a hung-up call) has been
//     delivered to the sink, in order, unless dgcore's own queue hit its safety cap (then Sink.Resync
//     ran in that position);
//   - ShutdownDrainIncomplete reports false exactly in that case; true means the deadline passed (stuck or
//     very slow sink) and events were discarded or are still being delivered;
//   - Shutdown NEVER blocks longer than the destroy plus ShutdownDrainDeadline plus scheduling, whatever the
//     sink does.
//
// WHAT IS NOT GUARANTEED: that no sink call is running or will start once Shutdown returned. With a stuck or
// slow sink the pump goroutine may still be inside Sink.Event and may still receive the buffered events.
// The ONLY point after which the sink is no longer running and will not run again is [Pump.Join] returning
// true. Called from the sink itself (the pump goroutine) Shutdown skips the drain (it would wait for itself)
// and returns after destroy plus the join of dgcore's goroutine; Join must not be called from there.
//
// The result of the destroy is kept (ShutdownError). It fails only when called from a dgcore handler thread
// (the OnLog handler of Options): there Shutdown does nothing at all (it touches neither the pump nor the
// lock of other Shutdowns), as Rust's CoreEngine::shutdown ignores the same error, but the error is visible
// through ShutdownError until a real shutdown has completed. If the destroy fails, the engine stays usable
// and Shutdown may be called again from another goroutine.
func (c *CoreEngine) Shutdown() {
	c.assertOffUI()
	if c.src.InHandler() {
		// A dgcore handler (OnLog) must not wait for anything: another Shutdown may be joining this very
		// goroutine, and taking shutMu here would deadlock. Nothing else is done, so there is nothing to undo.
		c.mu.Lock()
		if !c.shutDone {
			c.shutdownErr = dgcore.ErrReentrantDestroy
		}
		c.mu.Unlock()
		return
	}
	c.shutMu.Lock()
	defer c.shutMu.Unlock()
	fromSink := c.pump.onPumpGoroutine()
	var drain time.Duration
	if !fromSink {
		drain = ShutdownDrainDeadline
	}
	var coreDone time.Time
	err := c.src.DestroyWith(dgcore.DestroyOptions{
		Drain:      drain,
		AfterCore:  func() { coreDone = time.Now() },
		BeforeJoin: c.pump.release,
	})
	c.mu.Lock()
	if err != nil {
		c.shutdownErr = err
		c.mu.Unlock()
		return // BeforeJoin did not run: the pump was not touched, the engine goes on
	}
	c.shutDone, c.shutdownErr = true, nil
	c.mu.Unlock()
	c.pump.finish()
	incomplete := c.src.DrainIncomplete()
	if !fromSink && !coreDone.IsZero() {
		if !c.pump.Join(max(0, drain-time.Since(coreDone))) {
			incomplete = true
		}
	}
	c.mu.Lock()
	c.drained = !incomplete
	c.mu.Unlock()
}

// ShutdownDrainIncomplete reports whether the last Shutdown hit its drain deadline (or skipped the drain
// because it ran on the sink): events may then have been discarded, or may still be delivered. False after a
// complete drain and before any Shutdown.
func (c *CoreEngine) ShutdownDrainIncomplete() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shutDone && !c.drained
}

// ShutdownError is the error of the last dg_engine_destroy (nil after a clean shutdown).
func (c *CoreEngine) ShutdownError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shutdownErr
}
