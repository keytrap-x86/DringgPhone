package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// Compositions the main window shows around the call views: the engine status line, the registration state of every
// saved account (pill + notice), the incoming-call banner, the "Calls (n)" tab title and the predicate for the 1 s
// duration ticker. Pure functions over AppState. Ported through Rust `presentation/app_status.rs`.

// EngineStatusPresentation is the status bar line (the Swift `RootView` engine status; Rust `engine_status`).
func EngineStatusPresentation(loc i18n.Localizer, e state.EngineStatus) StatePresentation {
	switch e.Kind {
	case state.EngineStarting:
		return NewStatePresentation(colorStateWarn(), SpinnerIcon(), loc.T(i18n.EngineStarting), noDetail())
	case state.EngineRunning:
		return NewStatePresentation(colorStateOK(), StaticIcon(IconCheckCircleFilled), loc.T(i18n.EngineReady), noDetail())
	case state.EngineFailed:
		return NewStatePresentation(colorStateError(), StaticIcon(IconWarningFilled), loc.T(i18n.EngineFailed),
			domain.Some(Sanitize(e.Err.Detail, 300)))
	case state.EngineStopped:
	}
	// Stopped, and any out-of-range kind: the neutral "stopped" line, never "ready" or "failed".
	return NewStatePresentation(colorStateEnded(), StaticIcon(IconPhoneDownFilled), loc.T(i18n.EngineStopped), noDetail())
}

// AccountStatus is one saved account in the account status area and in Settings > Accounts.
type AccountStatus struct {
	Profile domain.UUID
	Title   string
	Enabled bool
	Pill    StatePresentation
	// Notice is the secondary notice with its actions (offline, rejected, will retry).
	Notice domain.Option[RegistrationNotice]
}

// AccountStatuses is the registration state of every saved account, in list order. Accounts the engine does not
// know show why.
func AccountStatuses(loc i18n.Localizer, s *state.AppState) []AccountStatus {
	out := make([]AccountStatus, 0, len(s.Profiles))
	for _, p := range s.Profiles {
		title := Sanitize(p.Settings.Title(), 120)
		var pill StatePresentation
		notice := domain.None[RegistrationNotice]()
		if p.PasswordRequired {
			pill = NewStatePresentation(colorStateError(), StaticIcon(IconWarningFilled), loc.T(i18n.PasswordRequired),
				domain.Some(loc.T(i18n.EditAccountEnterPassword)))
		} else if err, ok := p.EngineError.Get(); ok {
			pill = NewStatePresentation(colorStateError(), StaticIcon(IconWarningFilled), loc.T(i18n.NotAvailable),
				domain.Some(Sanitize(err, 200)))
		} else if a, ok := s.RegistrationOf(p).Get(); ok {
			pill = RegistrationPresentation(loc, a.Registration, a.LastSipStatus, a.LastReason, s.Network)
			notice = MakeRegistrationNotice(loc, a.Registration, a.LastSipStatus, a.LastReason, s.Network)
		} else {
			pill = RegistrationPresentation(loc, domain.RegistrationUnregistered, 0, "", s.Network)
		}
		out = append(out, AccountStatus{Profile: p.ID(), Title: title, Enabled: p.Settings.Enabled, Pill: pill, Notice: notice})
	}
	return out
}

// CallsTabTitle is "Calls" or "Calls (2)" while calls are live.
func CallsTabTitle(loc i18n.Localizer, s *state.AppState) string {
	if n := len(s.LiveCalls()); n > 0 {
		return loc.Tr(i18n.TabCallsCount, i18n.A("n", n))
	}
	return loc.T(i18n.TabCalls)
}

// IncomingBannerPresentation is the incoming-call banner (spec 7): the first ringing incoming call (Rust
// `IncomingBanner`).
type IncomingBannerPresentation struct {
	Call   domain.CallID
	Caller string
	// URI is the sanitised display address, without the display name, scheme or URI parameters.
	URI     string
	Account domain.Option[string]
	// Announcement is the accessible name / announcement text.
	Announcement string
}

// IncomingAttention is what the window should do about incoming calls after a state change.
type IncomingAttention int

// IncomingAttention values.
const (
	// AttentionRaise: come to the front when a new call starts ringing (also a second one while the first still rings).
	AttentionRaise IncomingAttention = iota
	// AttentionRelease: stop insisting once nothing rings any more.
	AttentionRelease
	AttentionUnchanged
)

func ringingCallIDs(s *state.AppState) []domain.CallID {
	var ids []domain.CallID
	for _, c := range s.LiveCalls() {
		if c.State == domain.CallIncoming {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// IncomingAttentionBetween compares the ringing calls of two states (Rust `incoming_attention`).
func IncomingAttentionBetween(before, after *state.AppState) IncomingAttention {
	was, now := ringingCallIDs(before), ringingCallIDs(after)
	contains := func(ids []domain.CallID, id domain.CallID) bool {
		for _, x := range ids {
			if x == id {
				return true
			}
		}
		return false
	}
	for _, id := range now {
		if !contains(was, id) {
			return AttentionRaise
		}
	}
	if len(now) == 0 && len(was) > 0 {
		return AttentionRelease
	}
	return AttentionUnchanged
}

// incomingBannerCall is the first live call in state Incoming, if any. Shared by [IncomingBanner] and
// [RowsBelowIncomingBanner] (lot A's call_list), so both pick the same call.
func incomingBannerCall(s *state.AppState) domain.Option[domain.CallID] {
	if c, ok := firstIncomingCall(s).Get(); ok {
		return domain.Some(c.ID)
	}
	return domain.None[domain.CallID]()
}

func firstIncomingCall(s *state.AppState) domain.Option[domain.CallInfo] {
	for _, c := range s.LiveCalls() {
		if c.State == domain.CallIncoming {
			return domain.Some(c)
		}
	}
	return domain.None[domain.CallInfo]()
}

// IncomingBanner is the banner of the first ringing incoming call (Rust `incoming_banner`). accountTitleIn is the
// seam for Rust `intents::account_title_in(state, call)`: the name of the account a call belongs to (the saved
// profile's title, else the engine account's); nil means "no title".
func IncomingBanner(loc i18n.Localizer, s *state.AppState,
	accountTitleIn func(*state.AppState, domain.CallInfo) domain.Option[string]) domain.Option[IncomingBannerPresentation] {
	c, ok := firstIncomingCall(s).Get()
	if !ok {
		return domain.None[IncomingBannerPresentation]()
	}
	caller := CallerNameFromURI(loc, c.RemoteURI)
	account := domain.None[string]()
	if accountTitleIn != nil {
		if t, ok := accountTitleIn(s, c).Get(); ok {
			account = domain.Some(Sanitize(t, 120))
		}
	}
	return domain.Some(IncomingBannerPresentation{
		Call:         c.ID,
		Caller:       caller,
		URI:          RemotePartyAddress(c.RemoteURI),
		Account:      account,
		Announcement: loc.Tr(i18n.IncomingCallFrom, i18n.A("name", caller)),
	})
}

// CallDurationText is the duration text of a call (mm:ss / h:mm:ss) at now; absent before it connected.
func CallDurationText(c domain.CallInfo, now domain.Timestamp) domain.Option[string] {
	if d, ok := c.DurationSecs(now).Get(); ok {
		return domain.Some(FormatDuration(d))
	}
	return domain.None[string]()
}

// NeedsDurationTicker: whether the 1 s duration ticker must run: some live call shows a running duration.
func NeedsDurationTicker(s *state.AppState) bool {
	for _, c := range s.LiveCalls() {
		if (c.State == domain.CallConnecting || c.State == domain.CallActive) && c.StartTime.IsSome() {
			return true
		}
	}
	return false
}
