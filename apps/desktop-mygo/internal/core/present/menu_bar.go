package present

import (
	"strconv"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// Aggregate state of the tray/menu-bar icon and the menu as data. Ported from `MenuBarState.swift` and
// `MenuBarModel.swift` through Rust `presentation/menu_bar.rs`.

// TrayState is the aggregate state shown by the tray icon. Priority, highest first: incoming, in call, some failed,
// no accounts, connecting, all registered.
type TrayState int

// TrayState values (the order of Rust `TrayState::ALL`).
const (
	TrayNoAccounts TrayState = iota
	TrayAllRegistered
	TrayConnecting
	TraySomeFailed
	TrayInCall
	TrayIncoming
)

// AllTrayStates lists every tray state (Rust `TrayState::ALL`).
func AllTrayStates() []TrayState {
	return []TrayState{TrayNoAccounts, TrayAllRegistered, TrayConnecting, TraySomeFailed, TrayInCall, TrayIncoming}
}

// AccountHealth is the registration health of one account, for the tray aggregate.
type AccountHealth int

// AccountHealth values.
const (
	HealthRegistered AccountHealth = iota
	HealthPending
	HealthFailed
)

// TrayStateFromHealth is the aggregate (Rust `TrayState::compute_from`).
func TrayStateFromHealth(accounts []AccountHealth, hasIncomingCall, hasLiveCall bool) TrayState {
	has := func(h AccountHealth) bool {
		for _, a := range accounts {
			if a == h {
				return true
			}
		}
		return false
	}
	switch {
	case hasIncomingCall:
		return TrayIncoming
	case hasLiveCall:
		return TrayInCall
	case len(accounts) == 0:
		return TrayNoAccounts
	case has(HealthFailed):
		return TraySomeFailed
	case has(HealthPending):
		return TrayConnecting
	}
	return TrayAllRegistered
}

// ComputeTrayState is the aggregate from the app state (Rust `TrayState::compute`). Disabled accounts are ignored
// (not registering is what the user asked for); an account that is saved but not known to the engine (password
// required, engine error) counts as failed.
func ComputeTrayState(s *state.AppState) TrayState {
	health := func(r domain.RegistrationState) AccountHealth {
		switch r {
		case domain.RegistrationRegistered:
			return HealthRegistered
		case domain.RegistrationFailed:
			return HealthFailed
		}
		return HealthPending
	}
	var healths []AccountHealth
	if len(s.Profiles) == 0 {
		for _, a := range s.AccountList() {
			healths = append(healths, health(a.Registration))
		}
	} else {
		for _, p := range s.Profiles {
			if !p.Settings.Enabled {
				continue
			}
			if p.PasswordRequired || p.EngineError.IsSome() {
				healths = append(healths, HealthFailed)
				continue
			}
			if a, ok := s.RegistrationOf(p).Get(); ok {
				healths = append(healths, health(a.Registration))
			} else {
				healths = append(healths, HealthPending)
			}
		}
	}
	live, incoming := 0, false
	for _, c := range s.Calls {
		if c.IsEnded() {
			continue
		}
		live++
		if c.State == domain.CallIncoming {
			incoming = true
		}
	}
	return TrayStateFromHealth(healths, incoming, live > 0)
}

// IconName is the stable icon id for the GUI's tray icon set (distinct per state).
func (t TrayState) IconName() string {
	switch t {
	case TrayNoAccounts:
		return "tray-no-accounts"
	case TrayAllRegistered:
		return "tray-registered"
	case TrayConnecting:
		return "tray-connecting"
	case TraySomeFailed:
		return "tray-failed"
	case TrayInCall:
		return "tray-in-call"
	case TrayIncoming:
		return "tray-incoming"
	}
	// An out-of-range value (never produced by this package) shows the neutral idle icon, not an alert.
	return "tray-no-accounts"
}

// AccessibilityDescription is the tooltip / screen-reader text (the icon is never the only carrier of the state).
func (t TrayState) AccessibilityDescription(loc i18n.Localizer) string {
	switch t {
	case TrayNoAccounts:
		return loc.T(i18n.TrayNoAccounts)
	case TrayAllRegistered:
		return loc.T(i18n.TrayRegistered)
	case TrayConnecting:
		return loc.T(i18n.TrayRegistering)
	case TraySomeFailed:
		return loc.T(i18n.TrayAccountNotRegistered)
	case TrayInCall:
		return loc.T(i18n.TrayInCall)
	case TrayIncoming:
		return loc.T(i18n.TrayIncomingCall)
	}
	// An out-of-range value shows the neutral idle text, not an alert.
	return loc.T(i18n.TrayNoAccounts)
}

// LiveCallCount is the number of calls that are not ended (Rust `QuitPolicy::live_call_count`). Quit asks for
// confirmation while a call is live.
func LiveCallCount(s *state.AppState) int {
	n := 0
	for _, c := range s.Calls {
		if !c.IsEnded() {
			n++
		}
	}
	return n
}

// QuitNeedsConfirmation is true while a call is live (Rust `QuitPolicy::needs_confirmation`).
func QuitNeedsConfirmation(s *state.AppState) bool { return LiveCallCount(s) > 0 }

// QuitConfirmation is the confirmation shown before quitting with live calls: the message and the destructive
// button title (Rust `QuitPolicy::confirmation`).
func QuitConfirmation(loc i18n.Localizer, live int) (message, button string) {
	return loc.Tn(i18n.QuitConfirmation, uint64(live)), loc.T(i18n.EndCallsAndQuit)
}

// MenuItemKind is the kind of a [MenuItem].
type MenuItemKind int

// MenuItemKind values.
const (
	// MenuHeader is a non-actionable section title (Text).
	MenuHeader MenuItemKind = iota
	// MenuAccount shows an account (Title, Status).
	MenuAccount
	// MenuCall is a live call with its action (Call, Title, Status, ActionTitle: Decline or Hang Up).
	MenuCall
	// MenuInfo is a non-actionable line (Text).
	MenuInfo
	MenuSeparator
	MenuShowWindow
	MenuSettings
	MenuQuit
)

// MenuItem is one item of the tray menu, as data. Which fields are meaningful depends on Kind (see [MenuItemKind]);
// the others are zero. Comparable. Labels of the fixed items (Show window, Settings, Quit) are not part of the
// model in Rust: the UI layer owns them.
type MenuItem struct {
	Kind        MenuItemKind
	Text        string
	Call        domain.CallID
	Title       string
	Status      string
	ActionTitle string
}

// MenuItems is the tray menu: Accounts header, accounts (or "No accounts"), the live calls, then the fixed tail
// (separator, show window, settings, quit).
func MenuItems(loc i18n.Localizer, s *state.AppState) []MenuItem {
	items := []MenuItem{{Kind: MenuHeader, Text: loc.T(i18n.MenuAccounts)}}
	pill := func(a state.AccountState) string {
		return RegistrationPresentation(loc, a.Registration, a.LastSipStatus, a.LastReason, s.Network).Text
	}
	switch {
	case len(s.Profiles) == 0 && len(s.Accounts) == 0:
		items = append(items, MenuItem{Kind: MenuInfo, Text: loc.T(i18n.NoAccounts)})
	case len(s.Profiles) == 0:
		for _, a := range s.AccountList() {
			title := loc.Tr(i18n.AccountNumbered, i18n.A("id", int32(a.ID)))
			if c, ok := a.Config.Get(); ok {
				title = c.Title()
			}
			items = append(items, MenuItem{Kind: MenuAccount, Title: SanitizeDefault(title), Status: pill(a)})
		}
	default:
		for _, p := range s.Profiles {
			items = append(items, MenuItem{Kind: MenuAccount, Title: SanitizeDefault(p.Settings.Title()), Status: profileStatus(loc, p, s)})
		}
	}
	if live := s.LiveCalls(); len(live) > 0 {
		items = append(items, MenuItem{Kind: MenuSeparator}, MenuItem{Kind: MenuHeader, Text: loc.T(i18n.TabCalls)})
		for _, c := range live {
			action := i18n.MenuHangUp
			if c.State == domain.CallIncoming {
				action = i18n.MenuDecline
			}
			items = append(items, MenuItem{
				Kind:        MenuCall,
				Call:        c.ID,
				Title:       CallerNameFromURI(loc, c.RemoteURI),
				Status:      CallPresentation(loc, PresentationInput(c)).Text,
				ActionTitle: loc.T(action),
			})
		}
	}
	return append(items, MenuItem{Kind: MenuSeparator}, MenuItem{Kind: MenuShowWindow}, MenuItem{Kind: MenuSettings}, MenuItem{Kind: MenuQuit})
}

func profileStatus(loc i18n.Localizer, p state.AccountProfile, s *state.AppState) string {
	if !p.Settings.Enabled {
		return loc.T(i18n.AccountDisabled)
	}
	if p.PasswordRequired {
		return loc.T(i18n.PasswordRequired)
	}
	if p.EngineError.IsSome() {
		return loc.T(i18n.AccountError)
	}
	a, ok := s.RegistrationOf(p).Get()
	if !ok {
		return loc.T(i18n.AccountNotStarted)
	}
	return RegistrationPresentation(loc, a.Registration, a.LastSipStatus, a.LastReason, s.Network).Text
}

// BadgeLabel is the badge text (taskbar/dock): the number of missed calls, absent when there are none. No cap here
// (the state caps the list at state.MissedCallLimit).
func BadgeLabel(missedCount int) domain.Option[string] {
	if missedCount > 0 {
		return domain.Some(strconv.Itoa(missedCount))
	}
	return domain.None[string]()
}
