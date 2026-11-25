package state

import (
	"maps"
	"slices"
	"sort"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
)

// AccountSummary is an account configuration minus the password. The state never retains secrets.
type AccountSummary struct {
	DisplayName                domain.Option[string]
	Username                   string
	Domain                     string
	AuthUsername               domain.Option[string]
	OutboundProxy              domain.Option[string]
	Transport                  domain.Transport
	Srtp                       domain.SrtpMode
	RegistrationExpirySeconds  uint32
	SrtpAllowInsecureSignaling bool
}

// AccountSummaryFromConfig drops everything that is not part of the summary (there is no password to drop).
func AccountSummaryFromConfig(c domain.AccountConfiguration) AccountSummary {
	return AccountSummary{
		DisplayName:                c.DisplayName,
		Username:                   c.Username,
		Domain:                     c.Domain,
		AuthUsername:               c.AuthUsername,
		OutboundProxy:              c.OutboundProxy,
		Transport:                  c.Transport,
		Srtp:                       c.Srtp,
		RegistrationExpirySeconds:  c.RegistrationExpirySeconds,
		SrtpAllowInsecureSignaling: c.SrtpAllowInsecureSignaling,
	}
}

// Title is the display name when set (and not empty), else "user@domain".
func (a AccountSummary) Title() string {
	if n, ok := a.DisplayName.Get(); ok && n != "" {
		return n
	}
	return a.Username + "@" + a.Domain
}

// AccountState is a live account as the reducer folds it from registration events.
type AccountState struct {
	ID domain.AccountID
	// Config is absent until AddAccount returned (events may arrive earlier) or when the id is unknown to the app.
	Config        domain.Option[AccountSummary]
	Registration  domain.RegistrationState
	LastSipStatus int32
	LastReason    string
}

// NewAccountState is an unregistered account with no config.
func NewAccountState(id domain.AccountID) AccountState {
	return AccountState{ID: id, Registration: domain.RegistrationUnregistered}
}

// MissedCall is an incoming call that ended while it was ringing without the user answering or declining it.
type MissedCall struct {
	ID        domain.CallID
	Account   domain.Option[domain.AccountID]
	RemoteURI string
	Time      domain.Timestamp
}

// AccountProfile is a saved account (non-secret settings) and its link to the running engine.
type AccountProfile struct {
	Settings domain.StoredAccount
	// EngineID is absent while the account is not known to the engine (password required, engine error, engine not
	// running).
	EngineID domain.Option[domain.AccountID]
	// PasswordRequired: the password was saved but the secret store has no usable item: the user must enter it again.
	PasswordRequired bool
	// EngineError is why the account could not be handed to the engine, if that failed.
	EngineError domain.Option[string]
}

// NewAccountProfile is a profile not linked to the engine.
func NewAccountProfile(settings domain.StoredAccount) AccountProfile {
	return AccountProfile{Settings: settings}
}

// AccountProfileWithEngine is a profile linked to the live account id.
func AccountProfileWithEngine(settings domain.StoredAccount, id domain.AccountID) AccountProfile {
	p := NewAccountProfile(settings)
	p.EngineID = domain.Some(id)
	return p
}

// ID is the saved account's uuid.
func (p AccountProfile) ID() domain.UUID { return p.Settings.ID }

// EngineStatusKind is the kind of an EngineStatus.
type EngineStatusKind int

// EngineStatusKind values. The zero value is Starting (the default of a fresh state).
const (
	EngineStarting EngineStatusKind = iota
	EngineRunning
	EngineFailed
	EngineStopped
)

// EngineStatus is the status of the engine: a kind plus, for Failed, the presentable error. Build it with
// EngineStartingStatus, EngineRunningStatus, EngineFailedStatus or EngineStoppedStatus. Comparable.
type EngineStatus struct {
	Kind EngineStatusKind
	// Err is only meaningful when Kind is EngineFailed.
	Err domain.PresentableError
}

// EngineStartingStatus is Starting.
func EngineStartingStatus() EngineStatus { return EngineStatus{Kind: EngineStarting} }

// EngineRunningStatus is Running.
func EngineRunningStatus() EngineStatus { return EngineStatus{Kind: EngineRunning} }

// EngineFailedStatus is Failed(err).
func EngineFailedStatus(err domain.PresentableError) EngineStatus {
	return EngineStatus{Kind: EngineFailed, Err: err}
}

// EngineStoppedStatus is Stopped.
func EngineStoppedStatus() EngineStatus { return EngineStatus{Kind: EngineStopped} }

// AudioStatusKind is the kind of an AudioStatus.
type AudioStatusKind int

// AudioStatusKind values. The zero value is Idle.
const (
	AudioIdle AudioStatusKind = iota
	AudioOpening
	AudioOpen
	AudioFailed
	// AudioWaitingForSession: `AppControlled` audio session only (mobile; the desktop app never sets it): a call needs
	// the device but the session is not active yet. Shown like Opening.
	AudioWaitingForSession
)

// AudioStatus is the state of the sound device as the core last reported it (`AudioStateEvent`): a kind plus, for
// Failed, the reason. Comparable.
//
// Design: Closed and "never reported" are the same (Idle); the notice shown to the user is derived from this together
// with the live calls (see presentation audio_notice), so a stale Failed never shows without a call.
type AudioStatus struct {
	Kind AudioStatusKind
	// Reason is only meaningful when Kind is AudioFailed.
	Reason string
}

// Constructors of the AudioStatus kinds.
func AudioIdleStatus() AudioStatus { return AudioStatus{Kind: AudioIdle} }

// AudioOpeningStatus is the AudioStatus of that state.
func AudioOpeningStatus() AudioStatus { return AudioStatus{Kind: AudioOpening} }

// AudioOpenStatus is the AudioStatus of that state.
func AudioOpenStatus() AudioStatus { return AudioStatus{Kind: AudioOpen} }

// AudioFailedStatus is the AudioStatus of that state.
func AudioFailedStatus(reason string) AudioStatus {
	return AudioStatus{Kind: AudioFailed, Reason: reason}
}

// AudioWaitingForSessionStatus is the AudioStatus of that state.
func AudioWaitingForSessionStatus() AudioStatus {
	return AudioStatus{Kind: AudioWaitingForSession}
}

// MissedCallLimit is the cap of AppState.MissedCalls (the oldest are dropped).
const MissedCallLimit = 99

// AppState is everything the views read. See the package documentation for its value semantics. Use NewAppState or the
// zero value; mutate it only through the methods below and the reducer.
type AppState struct {
	// Accounts are the live accounts by id (iterate in id order with AccountList).
	Accounts map[domain.AccountID]AccountState
	// Calls are the known calls by id (iterate in creation order with CallList).
	Calls  map[domain.CallID]domain.CallInfo
	Engine EngineStatus
	// LastError is the last error shown to the user, if any.
	LastError domain.Option[domain.PresentableError]
	// Network is whether the machine has a usable network path (Online until a path report says otherwise).
	Network platform.NetworkStatus
	// Profiles are the saved accounts in creation order. Never holds passwords.
	Profiles []AccountProfile
	// MissedCalls are the missed incoming calls not yet seen by the user (badge). Capped at MissedCallLimit; cleared when
	// the Calls view is shown.
	MissedCalls []MissedCall
	// removedAccounts are the accounts removed by the user; late registration events for them are ignored.
	removedAccounts map[domain.AccountID]struct{}
	nextSequence    uint64
	// AudioFocus is the call connected to the sound device (the core's "focused" call, see "Multiple calls and audio
	// focus" in dringg.h), derived by the reducer from the media events: a call takes the focus when its media becomes
	// ACTIVE from nothing or from local hold. Cleared when that call ends and never moves by itself.
	AudioFocus domain.Option[domain.CallID]
	// Audio is the state of the sound device (opening/open/failed/closed).
	Audio AudioStatus
	// AudioDevicesRevision is bumped by AudioDevicesChangedEvent; the audio device model reloads its list when it changes.
	AudioDevicesRevision uint64
	// HistoryRevision is bumped by HistoryChangedEvent; the history model re-reads the pages it shows when it changes.
	HistoryRevision uint64
	// PresenceRevision: invalidation survives coalesced UI updates, including offline -> online within one frame.
	PresenceRevision uint64
}

// NewAppState is the default state: no accounts, no calls, engine Starting, network Online, no profiles, no missed
// calls, no audio focus, audio Idle, all revisions 0.
func NewAppState() *AppState {
	return &AppState{
		Accounts:        map[domain.AccountID]AccountState{},
		Calls:           map[domain.CallID]domain.CallInfo{},
		Profiles:        []AccountProfile{},
		MissedCalls:     []MissedCall{},
		removedAccounts: map[domain.AccountID]struct{}{},
	}
}

// Clone returns an independent copy (maps and slices are copied; their elements are plain values).
func (s *AppState) Clone() *AppState {
	c := *s
	c.Accounts = cloneMap(s.Accounts)
	c.Calls = cloneMap(s.Calls)
	c.Profiles = slices.Clone(s.Profiles)
	if c.Profiles == nil {
		c.Profiles = []AccountProfile{}
	}
	c.MissedCalls = slices.Clone(s.MissedCalls)
	if c.MissedCalls == nil {
		c.MissedCalls = []MissedCall{}
	}
	c.removedAccounts = cloneMap(s.removedAccounts)
	return &c
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return maps.Clone(m)
}

// Equal reports whether two states are equal (Rust `PartialEq`): same field values, an empty collection equals a nil one.
func (s *AppState) Equal(o *AppState) bool {
	return maps.Equal(s.Accounts, o.Accounts) &&
		maps.Equal(s.Calls, o.Calls) &&
		s.Engine == o.Engine &&
		s.LastError == o.LastError &&
		s.Network == o.Network &&
		slices.Equal(s.Profiles, o.Profiles) &&
		slices.Equal(s.MissedCalls, o.MissedCalls) &&
		maps.Equal(s.removedAccounts, o.removedAccounts) &&
		s.nextSequence == o.nextSequence &&
		s.AudioFocus == o.AudioFocus &&
		s.Audio == o.Audio &&
		s.AudioDevicesRevision == o.AudioDevicesRevision &&
		s.HistoryRevision == o.HistoryRevision &&
		s.PresenceRevision == o.PresenceRevision
}

// ensure makes the maps writable (the zero value has nil maps).
func (s *AppState) ensure() {
	if s.Accounts == nil {
		s.Accounts = map[domain.AccountID]AccountState{}
	}
	if s.Calls == nil {
		s.Calls = map[domain.CallID]domain.CallInfo{}
	}
	if s.removedAccounts == nil {
		s.removedAccounts = map[domain.AccountID]struct{}{}
	}
}

// NativeAccountIdentitiesChanged: registration-state changes keep an identity; removal/replacement must invalidate
// proof caches. True when the account count differs or an account of s is missing in other or has another config.
func (s *AppState) NativeAccountIdentitiesChanged(other *AppState) bool {
	if len(s.Accounts) != len(other.Accounts) {
		return true
	}
	for id, account := range s.Accounts {
		next, ok := other.Accounts[id]
		if !ok || account.Config != next.Config {
			return true
		}
	}
	return false
}

// AccountList lists the accounts in id order (ids are assigned increasingly by the core).
func (s *AppState) AccountList() []AccountState {
	ids := make([]domain.AccountID, 0, len(s.Accounts))
	for id := range s.Accounts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]AccountState, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.Accounts[id])
	}
	return out
}

// DialableProfiles are the profiles that can place calls right now: known to the engine and registered.
func (s *AppState) DialableProfiles() []AccountProfile {
	var out []AccountProfile
	for _, p := range s.Profiles {
		if a, ok := s.RegistrationOf(p).Get(); ok && a.Registration == domain.RegistrationRegistered {
			out = append(out, p)
		}
	}
	return out
}

// RegistrationOf is the live account of a profile, if it is linked to the engine and the engine knows it.
func (s *AppState) RegistrationOf(p AccountProfile) domain.Option[AccountState] {
	id, ok := p.EngineID.Get()
	if !ok {
		return domain.None[AccountState]()
	}
	if a, ok := s.Accounts[id]; ok {
		return domain.Some(a)
	}
	return domain.None[AccountState]()
}

// CallList lists the calls in creation order.
func (s *AppState) CallList() []domain.CallInfo {
	ids := make([]domain.CallID, 0, len(s.Calls))
	for id := range s.Calls {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]domain.CallInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.Calls[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out
}

// LiveCalls are the calls that are not ended (they count against the core's limit of engine.MaxCalls), in creation
// order.
func (s *AppState) LiveCalls() []domain.CallInfo {
	var out []domain.CallInfo
	for _, c := range s.CallList() {
		if !c.IsEnded() {
			out = append(out, c)
		}
	}
	return out
}

// CanPlaceCall is true while fewer than engine.MaxCalls calls are live.
func (s *AppState) CanPlaceCall() bool { return len(s.LiveCalls()) < engine.MaxCalls }

// AudioFocusCall is the call currently chosen as audio focus, if it is still live. It may be on hold (the user held it).
func (s *AppState) AudioFocusCall() domain.Option[domain.CallInfo] {
	id, ok := s.AudioFocus.Get()
	if !ok {
		return domain.None[domain.CallInfo]()
	}
	c, ok := s.Calls[id]
	if !ok || c.IsEnded() {
		return domain.None[domain.CallInfo]()
	}
	return domain.Some(c)
}

// IsOnSpeaker is true when this call is the focused call AND its media flows: it is what the speaker and microphone are
// connected to.
func (s *AppState) IsOnSpeaker(c domain.CallInfo) bool {
	return s.AudioFocus == domain.Some(c.ID) && c.State == domain.CallActive && c.Media == domain.MediaActive
}

// HasCallOnSpeaker is true when some live call is connected to the sound device.
func (s *AppState) HasCallOnSpeaker() bool {
	c, ok := s.AudioFocusCall().Get()
	return ok && s.IsOnSpeaker(c)
}

// FocusedCall is the call the UI should concentrate on: an incoming call first, then the call on the speaker, then a
// live call that is not held, then any other live call (oldest first); if all calls ended, the most recently created
// one. Absent when there are no calls.
func (s *AppState) FocusedCall() domain.Option[domain.CallInfo] {
	live := s.LiveCalls()
	for _, c := range live {
		if c.State == domain.CallIncoming {
			return domain.Some(c)
		}
	}
	if c, ok := s.AudioFocusCall().Get(); ok && s.IsOnSpeaker(c) {
		return domain.Some(c)
	}
	for _, c := range live {
		if c.State == domain.CallActive && !c.IsLocallyHeld() && c.Media != domain.MediaRemoteHold {
			return domain.Some(c)
		}
	}
	if len(live) > 0 {
		return domain.Some(live[0])
	}
	all := s.CallList()
	if len(all) > 0 {
		return domain.Some(all[len(all)-1])
	}
	return domain.None[domain.CallInfo]()
}

// ---- user-requested flags and bookkeeping (not events) ----

// AccountAdded records the config of an account after AddAccount returned its id.
func (s *AppState) AccountAdded(id domain.AccountID, config AccountSummary) {
	s.ensure()
	delete(s.removedAccounts, id)
	a, ok := s.Accounts[id]
	if !ok {
		a = NewAccountState(id)
	}
	a.Config = domain.Some(config)
	s.Accounts[id] = a
}

// AccountRemoved forgets the account and ignores its late registration events.
func (s *AppState) AccountRemoved(id domain.AccountID) {
	s.ensure()
	delete(s.Accounts, id)
	s.removedAccounts[id] = struct{}{}
}

// ProfileUpserted inserts or replaces a profile, keeping its position.
func (s *AppState) ProfileUpserted(p AccountProfile) {
	if i := slices.IndexFunc(s.Profiles, func(x AccountProfile) bool { return x.ID() == p.ID() }); i >= 0 {
		s.Profiles[i] = p
		return
	}
	s.Profiles = append(s.Profiles, p)
}

// ProfileRemoved deletes the profile with this uuid.
func (s *AppState) ProfileRemoved(id domain.UUID) {
	s.Profiles = slices.DeleteFunc(s.Profiles, func(p AccountProfile) bool { return p.ID() == id })
}

// SetNetwork records the network status.
func (s *AppState) SetNetwork(n platform.NetworkStatus) { s.Network = n }

// SetHoldRequested sets the user's hold request on an existing call.
func (s *AppState) SetHoldRequested(id domain.CallID, on bool) {
	if c, ok := s.Calls[id]; ok {
		c.HoldRequested = on
		s.Calls[id] = c
	}
}

// SetMuteRequested sets the user's mute request on an existing call.
func (s *AppState) SetMuteRequested(id domain.CallID, on bool) {
	if c, ok := s.Calls[id]; ok {
		c.MuteRequested = on
		s.Calls[id] = c
	}
}

// MarkUserHandled: the user answered or declined this ringing call: its end is not a missed call.
func (s *AppState) MarkUserHandled(id domain.CallID) {
	if c, ok := s.Calls[id]; ok {
		c.UserHandled = true
		s.Calls[id] = c
	}
}

// ClearMissedCalls empties the missed-call list.
func (s *AppState) ClearMissedCalls() { s.MissedCalls = []MissedCall{} }

// SetAudioFocus: the user asked the core to move the focus to this live call (SetHold(false) succeeded). Ignored for
// unknown or ended calls.
func (s *AppState) SetAudioFocus(id domain.CallID) {
	if c, ok := s.Calls[id]; ok && !c.IsEnded() {
		s.AudioFocus = domain.Some(id)
	}
}

// DismissCall removes an ended call; live calls are kept.
func (s *AppState) DismissCall(id domain.CallID) {
	if c, ok := s.Calls[id]; ok && c.IsEnded() {
		delete(s.Calls, id)
	}
}

// DismissTransferMessage: the user dismissed the failure / outcome-unknown message of this call's transfer.
func (s *AppState) DismissTransferMessage(id domain.CallID) {
	c, ok := s.Calls[id]
	if !ok {
		return
	}
	t, ok := c.Transfer.Get()
	if !ok {
		return
	}
	if t.Phase == domain.PhaseFailed || t.Phase == domain.PhaseOutcomeUnknown {
		t.MessageDismissed = true
		c.Transfer = domain.Some(t)
		s.Calls[id] = c
	}
}
