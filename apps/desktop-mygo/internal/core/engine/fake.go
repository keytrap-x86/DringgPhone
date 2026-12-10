package engine

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"sync"

	"dringgphone/desktop/internal/core/domain"
)

type failCount struct {
	err domain.EngineError
	n   int
}

type selection struct{ capture, playback domain.AudioDeviceSelection }

type fakeInner struct {
	// calls is the operation log, e.g. "makeCall:1:600", "answer:2", "hold:1:false", "dtmf:10:5", "transfer:10:602".
	calls []string
	// dbCalls are the persistence/audio operations, e.g. "history:0:50", "deleteHistoryEntry:2", "clearHistory".
	dbCalls      []string
	nextAccount  int32
	nextCall     int32
	nextPresence int32
	failAll      domain.Option[domain.EngineError]
	failOps      map[string]domain.EngineError
	// failCounts: the next n calls of an operation fail, then it works again.
	failCounts                 map[string]*failCount
	eventsBeforeReturn         []domain.Event
	presenceEventsBeforeReturn []domain.Event
	sink                       func(domain.Event)
	// passwords handed to AddAccount, in order (so tests can assert they travel to the engine only).
	passwords           []domain.Option[domain.Secret]
	added               []domain.AccountConfiguration
	saved               []domain.SavedAccount
	historyRows         []domain.HistoryEntry
	devices             []domain.AudioDevice
	devicesAfterRefresh domain.Option[[]domain.AudioDevice]
	selected            domain.Option[selection]
	persistence         domain.Option[domain.PersistenceStatus]
	tls                 domain.Option[domain.TlsStatus]
	shutdownCalls       int
	// the scripted audio levels and how many times they were read (a read is not logged in calls: a poll would drown the log)
	levelRemote, levelLocal float32
	levelReads              int
	recordings              map[domain.CallID]string
}

// FakeEngine records every call and returns scripted results. Ids start at 1 and increase (call ids at 10). It
// implements EngineClient. Safe for concurrent use: one mutex guards all state, and the event sink is called without
// holding it. It records the passwords handed to AddAccount, so formatting a FakeEngine prints a redacted placeholder.
type FakeEngine struct {
	DefaultOptionalOps
	mu    sync.Mutex
	inner fakeInner
}

// NewFakeEngine returns a fake with account and call counters at their start values.
func NewFakeEngine() *FakeEngine {
	return &FakeEngine{inner: fakeInner{nextAccount: 1, nextCall: 1}}
}

// Format redacts: the fake never prints the passwords it recorded.
func (e *FakeEngine) Format(f fmt.State, verb rune) {
	_, _ = io.WriteString(f, "FakeEngine{<redacted>}")
}

// ReuseNextAccountID models the native SIP stack reusing a removed account slot in integration fixtures.
func (e *FakeEngine) ReuseNextAccountID(id domain.AccountID) {
	e.mu.Lock()
	e.inner.nextAccount = int32(id)
	e.mu.Unlock()
}

// FailWith makes every engine operation fail with err until cleared with None.
func (e *FakeEngine) FailWith(err domain.Option[domain.EngineError]) {
	e.mu.Lock()
	e.inner.failAll = err
	e.mu.Unlock()
}

// FailOp makes the named operation (the method name in camelCase as logged, e.g. "makeCall", "saveAccount") fail
// with err; None clears it.
func (e *FakeEngine) FailOp(op string, err domain.Option[domain.EngineError]) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if v, ok := err.Get(); ok {
		if e.inner.failOps == nil {
			e.inner.failOps = map[string]domain.EngineError{}
		}
		e.inner.failOps[op] = v
	} else {
		delete(e.inner.failOps, op)
	}
}

// FailNext makes the next count calls of the named operation fail with err.
func (e *FakeEngine) FailNext(op string, err domain.EngineError, count int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.inner.failCounts == nil {
		e.inner.failCounts = map[string]*failCount{}
	}
	e.inner.failCounts[op] = &failCount{err: err, n: count}
}

// SetEventSink sets where the fake delivers events (the store's ApplyEvent).
func (e *FakeEngine) SetEventSink(sink func(domain.Event)) {
	e.mu.Lock()
	e.inner.sink = sink
	e.mu.Unlock()
}

// SetEventsBeforeMakeCallReturns sets events delivered (through the sink) BEFORE MakeCall returns, as the core may do.
// They are delivered once, by the next MakeCall.
func (e *FakeEngine) SetEventsBeforeMakeCallReturns(events []domain.Event) {
	e.mu.Lock()
	e.inner.eventsBeforeReturn = slices.Clone(events)
	e.mu.Unlock()
}

// SetEventsBeforePresenceReturns sets events delivered before SubscribePresence returns (once).
func (e *FakeEngine) SetEventsBeforePresenceReturns(events []domain.Event) {
	e.mu.Lock()
	e.inner.presenceEventsBeforeReturn = slices.Clone(events)
	e.mu.Unlock()
}

// Calls returns a copy of the operation log.
func (e *FakeEngine) Calls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.inner.calls)
}

// DBCalls returns a copy of the persistence/audio/presence operation log.
func (e *FakeEngine) DBCalls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.inner.dbCalls)
}

// Passwords returns the passwords handed to AddAccount, in order.
func (e *FakeEngine) Passwords() []domain.Option[domain.Secret] {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.inner.passwords)
}

// AddedConfigs returns the configurations handed to AddAccount, in order.
func (e *FakeEngine) AddedConfigs() []domain.AccountConfiguration {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.inner.added)
}

// Saved returns the saved account rows (insertion order).
func (e *FakeEngine) Saved() []domain.SavedAccount {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.inner.saved)
}

// SeedSaved replaces the saved account rows.
func (e *FakeEngine) SeedSaved(rows []domain.SavedAccount) {
	e.mu.Lock()
	e.inner.saved = slices.Clone(rows)
	e.mu.Unlock()
}

// SetHistory replaces the history rows.
func (e *FakeEngine) SetHistory(rows []domain.HistoryEntry) {
	e.mu.Lock()
	e.inner.historyRows = slices.Clone(rows)
	e.mu.Unlock()
}

// SetDevices replaces the audio device list.
func (e *FakeEngine) SetDevices(devices []domain.AudioDevice) {
	e.mu.Lock()
	e.inner.devices = slices.Clone(devices)
	e.mu.Unlock()
}

// SetDevicesAfterRefresh sets the device list the next RefreshAudioDevices switches to (a plug/unplug). Like the
// core, a selected device that is gone falls back to the system default and one that moved keeps pointing at the
// same device.
func (e *FakeEngine) SetDevicesAfterRefresh(devices []domain.AudioDevice) {
	e.mu.Lock()
	e.inner.devicesAfterRefresh = domain.Some(slices.Clone(devices))
	e.mu.Unlock()
}

// SetSelected sets the selected capture and playback devices.
func (e *FakeEngine) SetSelected(capture, playback domain.AudioDeviceSelection) {
	e.mu.Lock()
	e.inner.selected = domain.Some(selection{capture, playback})
	e.mu.Unlock()
}

// SetPersistence sets the reported persistence status.
func (e *FakeEngine) SetPersistence(p domain.PersistenceStatus) {
	e.mu.Lock()
	e.inner.persistence = domain.Some(p)
	e.mu.Unlock()
}

// SetTLS sets the reported TLS status.
func (e *FakeEngine) SetTLS(t domain.TlsStatus) {
	e.mu.Lock()
	e.inner.tls = domain.Some(t)
	e.mu.Unlock()
}

// ShutdownCount is the number of Shutdown calls.
func (e *FakeEngine) ShutdownCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inner.shutdownCalls
}

// checkLocked is Rust `check`, called with the lock held.
func (e *FakeEngine) checkLocked(op string) error {
	g := &e.inner
	if fc, ok := g.failCounts[op]; ok && fc.n > 0 {
		fc.n--
		return fc.err
	}
	if err, ok := g.failOps[op]; ok {
		return err
	}
	if err, ok := g.failAll.Get(); ok {
		return err
	}
	return nil
}

func (e *FakeEngine) check(op string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.checkLocked(op)
}

func (e *FakeEngine) log(entry string) {
	e.mu.Lock()
	e.inner.calls = append(e.inner.calls, entry)
	e.mu.Unlock()
}

func (e *FakeEngine) logDB(entry string) {
	e.mu.Lock()
	e.inner.dbCalls = append(e.inner.dbCalls, entry)
	e.mu.Unlock()
}

func (e *FakeEngine) persistenceEnabled() error {
	if e.PersistenceStatus().IsEnabled() {
		return nil
	}
	return domain.NewEngineError(domain.ErrInvalidState, "persistence is not enabled")
}

func itoa(i int32) string { return strconv.Itoa(int(i)) }

// SubscribePresence logs the attempt (even when it then fails), then delivers the scripted presence events.
func (e *FakeEngine) SubscribePresence(account domain.AccountID, destination string) (domain.PresenceID, error) {
	e.logDB("subscribePresence:" + itoa(int32(account)) + ":" + destination)
	e.mu.Lock()
	if err := e.checkLocked("subscribePresence"); err != nil {
		e.mu.Unlock()
		return 0, err
	}
	g := &e.inner
	g.nextPresence++
	id := domain.PresenceID(g.nextPresence)
	events := g.presenceEventsBeforeReturn
	g.presenceEventsBeforeReturn = nil
	sink := g.sink
	e.mu.Unlock()
	if sink != nil {
		for _, ev := range events {
			sink(ev)
		}
	}
	return id, nil
}

// UnsubscribePresence logs the call.
func (e *FakeEngine) UnsubscribePresence(id domain.PresenceID) error {
	e.logDB("unsubscribePresence:" + itoa(int32(id)))
	return e.check("unsubscribePresence")
}

// AddAccount records the configuration and password and returns the next account id.
func (e *FakeEngine) AddAccount(config domain.AccountConfiguration, password domain.Option[domain.Secret]) (domain.AccountID, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked("addAccount"); err != nil {
		return 0, err
	}
	g := &e.inner
	id := g.nextAccount
	g.nextAccount++
	g.calls = append(g.calls, "addAccount:"+config.Username+"@"+config.Domain)
	g.passwords = append(g.passwords, password)
	g.added = append(g.added, config)
	return domain.AccountID(id), nil
}

// RemoveAccount logs the call.
func (e *FakeEngine) RemoveAccount(id domain.AccountID) error {
	if err := e.check("removeAccount"); err != nil {
		return err
	}
	e.log("removeAccount:" + itoa(int32(id)))
	return nil
}

// RemoveAccountIfIdle logs the call (the fake never refuses).
func (e *FakeEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	if err := e.check("removeAccountIfIdle"); err != nil {
		return err
	}
	e.log("removeAccountIfIdle:" + itoa(int32(id)))
	return nil
}

// SetRegistered logs the call.
func (e *FakeEngine) SetRegistered(id domain.AccountID, registered bool) error {
	if err := e.check("setRegistered"); err != nil {
		return err
	}
	e.log("setRegistered:" + itoa(int32(id)) + ":" + strconv.FormatBool(registered))
	return nil
}

// MakeCall logs the call, delivers the scripted events before returning, and returns the next call id (starting at 10).
func (e *FakeEngine) MakeCall(account domain.AccountID, destination string) (domain.CallID, error) {
	e.mu.Lock()
	if err := e.checkLocked("makeCall"); err != nil {
		e.mu.Unlock()
		return 0, err
	}
	g := &e.inner
	id := g.nextCall + 9 // call ids start at 10 so they differ from account ids in logs
	g.nextCall++
	g.calls = append(g.calls, "makeCall:"+itoa(int32(account))+":"+destination)
	sink, events := g.sink, g.eventsBeforeReturn
	g.eventsBeforeReturn = nil
	e.mu.Unlock()
	if sink != nil {
		for _, ev := range events {
			sink(ev)
		}
	}
	return domain.CallID(id), nil
}

// Answer logs the call.
func (e *FakeEngine) Answer(call domain.CallID) error {
	if err := e.check("answer"); err != nil {
		return err
	}
	e.log("answer:" + itoa(int32(call)))
	return nil
}

// HangUp logs the call.
func (e *FakeEngine) HangUp(call domain.CallID) error {
	if err := e.check("hangUp"); err != nil {
		return err
	}
	e.log("hangUp:" + itoa(int32(call)))
	return nil
}

// SetHold logs the call.
func (e *FakeEngine) SetHold(call domain.CallID, hold bool) error {
	if err := e.check("setHold"); err != nil {
		return err
	}
	e.log("hold:" + itoa(int32(call)) + ":" + strconv.FormatBool(hold))
	return nil
}

// SetMute logs the call.
func (e *FakeEngine) SetMute(call domain.CallID, mute bool) error {
	if err := e.check("setMute"); err != nil {
		return err
	}
	e.log("mute:" + itoa(int32(call)) + ":" + strconv.FormatBool(mute))
	return nil
}

// StartRecording logs the call and emits an ACTIVE CallRecordingEvent if a sink is set.
func (e *FakeEngine) StartRecording(call domain.CallID, wavPath string) error {
	e.mu.Lock()
	if err := e.checkLocked("startRecording"); err != nil {
		e.mu.Unlock()
		return err
	}
	e.inner.calls = append(e.inner.calls, "startRecording:"+itoa(int32(call))+":"+wavPath)
	if e.inner.recordings == nil {
		e.inner.recordings = map[domain.CallID]string{}
	}
	e.inner.recordings[call] = wavPath
	sink := e.inner.sink
	e.mu.Unlock()
	if sink != nil {
		sink(domain.NewCallRecordingEvent(call, domain.RecordingActive, 0, wavPath, ""))
	}
	return nil
}

// StopRecording logs the call and emits a STOPPED CallRecordingEvent if a sink is set.
func (e *FakeEngine) StopRecording(call domain.CallID) error {
	e.mu.Lock()
	if err := e.checkLocked("stopRecording"); err != nil {
		e.mu.Unlock()
		return err
	}
	e.inner.calls = append(e.inner.calls, "stopRecording:"+itoa(int32(call)))
	path := e.inner.recordings[call]
	delete(e.inner.recordings, call)
	sink := e.inner.sink
	e.mu.Unlock()
	if sink != nil {
		sink(domain.NewCallRecordingEvent(call, domain.RecordingStopped, 0, path, ""))
	}
	return nil
}

// RecordingState returns Active if the call is currently recording in the fake, else None.
func (e *FakeEngine) RecordingState(call domain.CallID) (domain.RecordingState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked("recordingState"); err != nil {
		return domain.RecordingNone, err
	}
	if _, ok := e.inner.recordings[call]; ok {
		return domain.RecordingActive, nil
	}
	return domain.RecordingNone, nil
}

// SendDtmf logs the call.
func (e *FakeEngine) SendDtmf(call domain.CallID, digits string) error {
	if err := e.check("sendDtmf"); err != nil {
		return err
	}
	e.log("dtmf:" + itoa(int32(call)) + ":" + digits)
	return nil
}

// Transfer logs the call.
func (e *FakeEngine) Transfer(call domain.CallID, destination string) error {
	if err := e.check("transfer"); err != nil {
		return err
	}
	e.log("transfer:" + itoa(int32(call)) + ":" + destination)
	return nil
}

// TransferAttended logs the call.
func (e *FakeEngine) TransferAttended(call, consultation domain.CallID) error {
	if err := e.check("transferAttended"); err != nil {
		return err
	}
	e.log("transferAttended:" + itoa(int32(call)) + ":" + itoa(int32(consultation)))
	return nil
}

// HandleNetworkChange logs the call.
func (e *FakeEngine) HandleNetworkChange() error {
	if err := e.check("handleNetworkChange"); err != nil {
		return err
	}
	e.log("handleNetworkChange")
	return nil
}

// Statistics returns zero counters.
func (e *FakeEngine) Statistics(domain.CallID) (domain.CallStatistics, error) {
	if err := e.check("statistics"); err != nil {
		return domain.CallStatistics{}, err
	}
	return domain.CallStatistics{}, nil
}

// AudioLevel returns the scripted levels (SetAudioLevel; 0, 0 by default). Reads are counted (AudioLevelReads), not logged.
func (e *FakeEngine) AudioLevel(domain.CallID) (float32, float32, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked("audioLevel"); err != nil {
		return 0, 0, err
	}
	e.inner.levelReads++
	return e.inner.levelRemote, e.inner.levelLocal, nil
}

// SetAudioLevel scripts what AudioLevel returns for every call.
func (e *FakeEngine) SetAudioLevel(remote, local float32) {
	e.mu.Lock()
	e.inner.levelRemote, e.inner.levelLocal = remote, local
	e.mu.Unlock()
}

// AudioLevelReads is the number of successful AudioLevel reads so far.
func (e *FakeEngine) AudioLevelReads() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inner.levelReads
}

// SaveAccount inserts or replaces a row; a row without uuid gets 0x1000 + (number of rows).
func (e *FakeEngine) SaveAccount(account domain.SavedAccount) (domain.UUID, error) {
	if err := e.check("saveAccount"); err != nil {
		return domain.UUID{}, err
	}
	if err := e.persistenceEnabled(); err != nil {
		return domain.UUID{}, err
	}
	e.mu.Lock()
	uuid, ok := account.UUID.Get()
	if !ok {
		uuid = domain.UUIDFromUint64(0x1000 + uint64(len(e.inner.saved)))
	}
	e.mu.Unlock()
	e.logDB("saveAccount:" + uuid.String())
	row := account
	row.UUID = domain.Some(uuid)
	e.mu.Lock()
	defer e.mu.Unlock()
	g := &e.inner
	if i := slices.IndexFunc(g.saved, func(s domain.SavedAccount) bool { return s.UUID == domain.Some(uuid) }); i >= 0 {
		g.saved[i] = row
	} else {
		g.saved = append(g.saved, row)
	}
	return uuid, nil
}

// SavedAccounts returns the rows ordered by SortOrder (stable: ties keep creation order).
func (e *FakeEngine) SavedAccounts() ([]domain.SavedAccount, error) {
	if err := e.check("savedAccounts"); err != nil {
		return nil, err
	}
	if err := e.persistenceEnabled(); err != nil {
		return nil, err
	}
	e.logDB("savedAccounts")
	e.mu.Lock()
	rows := slices.Clone(e.inner.saved)
	e.mu.Unlock()
	slices.SortStableFunc(rows, func(a, b domain.SavedAccount) int {
		switch {
		case a.SortOrder < b.SortOrder:
			return -1
		case a.SortOrder > b.SortOrder:
			return 1
		}
		return 0
	})
	return rows, nil
}

// DeleteSavedAccount removes a row; NotFound "no such account" when there is none.
func (e *FakeEngine) DeleteSavedAccount(uuid domain.UUID) error {
	if err := e.check("deleteSavedAccount"); err != nil {
		return err
	}
	if err := e.persistenceEnabled(); err != nil {
		return err
	}
	e.logDB("deleteSavedAccount:" + uuid.String())
	e.mu.Lock()
	defer e.mu.Unlock()
	g := &e.inner
	before := len(g.saved)
	g.saved = slices.DeleteFunc(g.saved, func(s domain.SavedAccount) bool { return s.UUID == domain.Some(uuid) })
	if len(g.saved) == before {
		return domain.EngineErrorFromStatus(3, "no such account")
	}
	return nil
}

// History returns `limit` rows after skipping `offset`.
func (e *FakeEngine) History(offset, limit int) ([]domain.HistoryEntry, error) {
	if err := e.check("history"); err != nil {
		return nil, err
	}
	if err := e.persistenceEnabled(); err != nil {
		return nil, err
	}
	e.logDB("history:" + strconv.Itoa(offset) + ":" + strconv.Itoa(limit))
	e.mu.Lock()
	defer e.mu.Unlock()
	rows := e.inner.historyRows
	if offset < 0 {
		offset = 0
	}
	if offset > len(rows) {
		offset = len(rows)
	}
	rows = rows[offset:]
	if limit < 0 {
		limit = 0
	}
	if limit < len(rows) {
		rows = rows[:limit]
	}
	return slices.Clone(rows), nil
}

// HistoryCount is the number of history rows.
func (e *FakeEngine) HistoryCount() (int, error) {
	if err := e.check("historyCount"); err != nil {
		return 0, err
	}
	if err := e.persistenceEnabled(); err != nil {
		return 0, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.inner.historyRows), nil
}

// DeleteHistoryEntry removes a row; NotFound "no such history entry" when there is none.
func (e *FakeEngine) DeleteHistoryEntry(id int64) error {
	if err := e.check("deleteHistoryEntry"); err != nil {
		return err
	}
	if err := e.persistenceEnabled(); err != nil {
		return err
	}
	e.logDB("deleteHistoryEntry:" + strconv.FormatInt(id, 10))
	e.mu.Lock()
	defer e.mu.Unlock()
	g := &e.inner
	before := len(g.historyRows)
	g.historyRows = slices.DeleteFunc(g.historyRows, func(r domain.HistoryEntry) bool { return r.ID == id })
	if len(g.historyRows) == before {
		return domain.EngineErrorFromStatus(3, "no such history entry")
	}
	return nil
}

// ClearHistory removes every row.
func (e *FakeEngine) ClearHistory() error {
	if err := e.check("clearHistory"); err != nil {
		return err
	}
	if err := e.persistenceEnabled(); err != nil {
		return err
	}
	e.logDB("clearHistory")
	e.mu.Lock()
	e.inner.historyRows = nil
	e.mu.Unlock()
	return nil
}

// PersistenceStatus is the configured status, Enabled at "/fake/dringg.sqlite" by default.
func (e *FakeEngine) PersistenceStatus() domain.PersistenceStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inner.persistence.UnwrapOr(domain.PersistenceEnabled("/fake/dringg.sqlite"))
}

// TLSStatus is the configured status, Available by default.
func (e *FakeEngine) TLSStatus() domain.TlsStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.inner.tls.UnwrapOr(domain.TLSAvailable())
}

// AudioDevices returns a copy of the device list.
func (e *FakeEngine) AudioDevices() ([]domain.AudioDevice, error) {
	if err := e.check("audioDevices"); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.inner.devices), nil
}

// SelectedAudioDevices returns the selection, the system default for both when none was set.
func (e *FakeEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	if err := e.check("selectedAudioDevices"); err != nil {
		return domain.AudioDeviceSelection{}, domain.AudioDeviceSelection{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.inner.selected.UnwrapOr(selection{domain.SystemDefaultSelection(), domain.SystemDefaultSelection()})
	return s.capture, s.playback, nil
}

// SetAudioDevices records the selection.
func (e *FakeEngine) SetAudioDevices(capture, playback domain.AudioDeviceSelection) error {
	if err := e.check("setAudioDevices"); err != nil {
		return err
	}
	format := func(s domain.AudioDeviceSelection) string {
		if id, ok := s.Device(); ok {
			return itoa(id)
		}
		return "default"
	}
	e.logDB("setAudioDevices:" + format(capture) + ":" + format(playback))
	e.mu.Lock()
	e.inner.selected = domain.Some(selection{capture, playback})
	e.mu.Unlock()
	return nil
}

// RefreshAudioDevices switches to the scripted device list (once) and remaps a set selection onto it.
func (e *FakeEngine) RefreshAudioDevices() error {
	if err := e.check("refreshAudioDevices"); err != nil {
		return err
	}
	e.logDB("refreshAudioDevices")
	e.mu.Lock()
	defer e.mu.Unlock()
	g := &e.inner
	newList, ok := g.devicesAfterRefresh.Get()
	if !ok {
		return nil
	}
	g.devicesAfterRefresh = domain.None[[]domain.AudioDevice]()
	oldList := g.devices
	g.devices = newList
	remap := func(sel domain.AudioDeviceSelection) domain.AudioDeviceSelection {
		id, isDevice := sel.Device()
		if !isDevice {
			return domain.SystemDefaultSelection()
		}
		oi := slices.IndexFunc(oldList, func(d domain.AudioDevice) bool { return d.ID == id })
		if oi < 0 {
			return domain.SystemDefaultSelection()
		}
		o := oldList[oi]
		ni := slices.IndexFunc(g.devices, func(n domain.AudioDevice) bool { return n.Name == o.Name && n.Driver == o.Driver })
		if ni < 0 {
			return domain.SystemDefaultSelection()
		}
		return domain.DeviceSelection(g.devices[ni].ID)
	}
	if s, ok := g.selected.Get(); ok {
		g.selected = domain.Some(selection{remap(s.capture), remap(s.playback)})
	}
	return nil
}

// Shutdown counts the call.
func (e *FakeEngine) Shutdown() {
	e.mu.Lock()
	e.inner.shutdownCalls++
	e.mu.Unlock()
}

var _ EngineClient = (*FakeEngine)(nil)
