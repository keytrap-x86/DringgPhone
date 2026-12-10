package present

import (
	"slices"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

func storedAcc(id uint64, enabled bool) domain.StoredAccount {
	s := domain.NewStoredAccount(domain.UUIDFromUint64(id), "1003", "pbx")
	s.Enabled = enabled
	return s
}

func regEv(st domain.RegistrationState, status int32) domain.Event {
	return domain.RegistrationEvent{Account: accT, State: st, SipStatus: status}
}

func callEv(id domain.CallID, st domain.CallState, dir domain.CallDirection, uri string) domain.Event {
	return domain.CallStateEvent{Call: id, Account: accT, State: st, Direction: dir, RemoteURI: uri}
}

func accountStatuses(items []MenuItem) []string {
	out := []string{}
	for _, i := range items {
		if i.Kind == MenuAccount {
			out = append(out, i.Status)
		}
	}
	return out
}

// Rust: menu_bar.rs::aggregate_table (From MenuBarTests.MenuBarStateTests.testAggregateTable)
// CORE-281
func TestTrayAggregateTable(t *testing.T) {
	rows := []struct {
		name     string
		accounts []AccountHealth
		incoming bool
		live     bool
		expected TrayState
	}{
		{"no accounts", nil, false, false, TrayNoAccounts},
		{"all registered", []AccountHealth{HealthRegistered, HealthRegistered}, false, false, TrayAllRegistered},
		{"one account registered", []AccountHealth{HealthRegistered}, false, false, TrayAllRegistered},
		{"some pending", []AccountHealth{HealthRegistered, HealthPending}, false, false, TrayConnecting},
		{"failed beats pending", []AccountHealth{HealthPending, HealthFailed}, false, false, TraySomeFailed},
		{"one failed", []AccountHealth{HealthRegistered, HealthFailed}, false, false, TraySomeFailed},
		{"in call", []AccountHealth{HealthRegistered}, false, true, TrayInCall},
		{"in call beats failed", []AccountHealth{HealthFailed}, false, true, TrayInCall},
		{"in call with no accounts", nil, false, true, TrayInCall},
		{"incoming", []AccountHealth{HealthRegistered}, true, true, TrayIncoming},
		{"incoming beats everything", []AccountHealth{HealthFailed, HealthPending}, true, true, TrayIncoming},
	}
	for _, r := range rows {
		eq(t, TrayStateFromHealth(r.accounts, r.incoming, r.live), r.expected, r.name)
	}
}

// Rust: menu_bar.rs::every_state_has_a_distinct_icon_and_a_description
func TestEveryStateHasADistinctIconAndADescription(t *testing.T) {
	var names []string
	for _, s := range AllTrayStates() {
		names = append(names, s.IconName())
	}
	slices.Sort(names)
	names = slices.Compact(names)
	eq(t, len(names), len(AllTrayStates()), "distinct icons")
	for _, s := range AllTrayStates() {
		isTrue(t, s.AccessibilityDescription(en) != "")
		isTrue(t, s.AccessibilityDescription(fr) != "")
	}
}

// Rust: menu_bar.rs::from_state_uses_profiles_and_ignores_disabled
// CORE-282
func TestTrayFromStateUsesProfilesAndIgnoresDisabled(t *testing.T) {
	s := state.NewAppState()
	s.ProfileUpserted(state.AccountProfileWithEngine(storedAcc(1, true), accT))
	s.ProfileUpserted(state.NewAccountProfile(storedAcc(2, false)))
	s = state.Reduce(s, regEv(domain.RegistrationRegistered, 200), t0)
	eq(t, ComputeTrayState(s), TrayAllRegistered)
	pw := state.NewAccountProfile(storedAcc(3, true))
	pw.PasswordRequired = true
	s.ProfileUpserted(pw)
	eq(t, ComputeTrayState(s), TraySomeFailed, "password required counts as not registered")
}

// Rust: menu_bar.rs::from_state_without_profiles_uses_engine_accounts
// CORE-286, CORE-285
func TestTrayFromStateWithoutProfilesUsesEngineAccounts(t *testing.T) {
	s := state.Reduce(state.NewAppState(), regEv(domain.RegistrationFailed, 403), t0)
	eq(t, ComputeTrayState(s), TraySomeFailed)
	s = state.Reduce(s, callEv(1, domain.CallIncoming, domain.DirectionIncoming, "sip:a@b"), t0)
	eq(t, ComputeTrayState(s), TrayIncoming)
	s = state.Reduce(s, callEv(1, domain.CallEnded, domain.DirectionIncoming, "sip:a@b"), t0)
	eq(t, ComputeTrayState(s), TraySomeFailed, "ended calls do not count")
}

// Rust: menu_bar.rs::quit_policy
// CORE-289, CORE-290
func TestQuitPolicy(t *testing.T) {
	s := state.NewAppState()
	isTrue(t, !QuitNeedsConfirmation(s))
	s = state.Reduce(s, callEv(1, domain.CallActive, domain.DirectionOutgoing, "sip:a@b"), t0)
	isTrue(t, QuitNeedsConfirmation(s))
	eq(t, LiveCallCount(s), 1)
	s = state.Reduce(s, callEv(1, domain.CallEnded, domain.DirectionOutgoing, "sip:a@b"), t0)
	isTrue(t, !QuitNeedsConfirmation(s))
	m, b := QuitConfirmation(en, 1)
	eq(t, m, "Quit Dringg Phone? 1 call will be ended.")
	m, b = QuitConfirmation(en, 2)
	eq(t, m, "Quit Dringg Phone? 2 calls will be ended.")
	eq(t, b, "End calls and quit")
}

// Rust: menu_bar.rs::menu_model_lists_accounts_calls_and_fixed_items
// CORE-291, CORE-292, CORE-294, CORE-295, CORE-296, CORE-297
func TestMenuModelListsAccountsCallsAndFixedItems(t *testing.T) {
	s := state.NewAppState()
	eq(t, len(MenuItems(en, s)), 6)
	want := []MenuItem{
		{Kind: MenuHeader, Text: "Accounts"}, {Kind: MenuInfo, Text: "No accounts"},
		{Kind: MenuSeparator}, {Kind: MenuShowWindow}, {Kind: MenuSettings}, {Kind: MenuQuit},
	}
	eqSlice(t, MenuItems(en, s), want)
	s.ProfileUpserted(state.AccountProfileWithEngine(storedAcc(1, true), accT))
	s = state.Reduce(s, regEv(domain.RegistrationRegistered, 200), t0)
	s = state.Reduce(s, callEv(3, domain.CallActive, domain.DirectionOutgoing, "\"Bob\u202E\" <sip:bob@x>"), t0)
	s = state.Reduce(s, callEv(4, domain.CallIncoming, domain.DirectionIncoming, "sip:600@x"), t0)
	items := MenuItems(en, s)
	isTrue(t, slices.Contains(items, MenuItem{Kind: MenuAccount, Title: "1003@pbx", Status: "Registered"}))
	isTrue(t, slices.Contains(items, MenuItem{Kind: MenuCall, Call: 3, Title: "Bob", Status: "Connected", ActionTitle: "Hang Up"}))
	isTrue(t, slices.Contains(items, MenuItem{Kind: MenuCall, Call: 4, Title: "600@x", Status: "Incoming call", ActionTitle: "Decline"}))
	eqSlice(t, items[len(items)-4:], []MenuItem{{Kind: MenuSeparator}, {Kind: MenuShowWindow}, {Kind: MenuSettings}, {Kind: MenuQuit}})
}

// Rust: menu_bar.rs::menu_status_of_profiles_and_offline (From NetworkTests.testMenuBarStatusWhileOffline)
// CORE-298, CORE-299
func TestMenuStatusOfProfilesAndOffline(t *testing.T) {
	s := state.NewAppState()
	s.ProfileUpserted(state.NewAccountProfile(storedAcc(1, false)))
	pw := state.NewAccountProfile(storedAcc(2, true))
	pw.PasswordRequired = true
	s.ProfileUpserted(pw)
	e := state.NewAccountProfile(storedAcc(3, true))
	e.EngineError = domain.Some("x")
	s.ProfileUpserted(e)
	s.ProfileUpserted(state.NewAccountProfile(storedAcc(4, true)))
	s.ProfileUpserted(state.AccountProfileWithEngine(storedAcc(5, true), accT))
	s = state.Reduce(s, regEv(domain.RegistrationRegistered, 200), t0)
	eqSlice(t, accountStatuses(MenuItems(en, s)), []string{"Disabled", "Password required", "Error", "Not started", "Registered"})
	s.SetNetwork(platform.NetworkOffline)
	off := accountStatuses(MenuItems(en, s))
	eq(t, off[4], "No network")
}

// Rust: menu_bar.rs::badge
// CORE-300
func TestBadge(t *testing.T) {
	eq(t, optStr(BadgeLabel(0)), "None")
	eq(t, optStr(BadgeLabel(3)), "Some(3)")
}

// new (no Rust test): CORE-293 without profiles the engine accounts are listed, "Account {id}" without a config;
// ordered by id.
func TestMenuWithoutProfilesListsEngineAccounts(t *testing.T) {
	s := state.NewAppState()
	s = state.Reduce(s, domain.RegistrationEvent{Account: 2, State: domain.RegistrationRegistered, SipStatus: 200}, t0)
	s = state.Reduce(s, domain.RegistrationEvent{Account: 1, State: domain.RegistrationFailed, SipStatus: 403}, t0)
	s.AccountAdded(1, state.AccountSummaryFromConfig(domain.NewAccountConfiguration("u", "d")))
	items := MenuItems(en, s)
	eqSlice(t, items[1:3], []MenuItem{
		{Kind: MenuAccount, Title: "u@d", Status: "Sign-in failed"},
		{Kind: MenuAccount, Title: "Account 2", Status: "Registered"},
	})
}

// new (no Rust test): CORE-295 calls are listed in creation order after a separator and a "Calls" header; ended calls
// are not.
func TestMenuCallSectionOrderAndEndedCalls(t *testing.T) {
	s := state.NewAppState()
	s = state.Reduce(s, callEv(9, domain.CallActive, domain.DirectionOutgoing, "sip:nine@x"), t0)
	s = state.Reduce(s, callEv(2, domain.CallActive, domain.DirectionOutgoing, "sip:two@x"), t0)
	s = state.Reduce(s, callEv(5, domain.CallEnded, domain.DirectionOutgoing, "sip:five@x"), t0)
	items := MenuItems(en, s)
	eq(t, items[2], MenuItem{Kind: MenuSeparator})
	eq(t, items[3], MenuItem{Kind: MenuHeader, Text: "Calls"})
	eq(t, items[4].Call, domain.CallID(9))
	eq(t, items[5].Call, domain.CallID(2))
	eq(t, len(items), 10)
}

// new (no Rust test): CORE-285 an Idle or Unknown-state call counts as live for the tray and the quit policy.
func TestTrayAndQuitCountIdleCallsAsLive(t *testing.T) {
	s := state.NewAppState()
	s.Calls[1] = domain.CallInfo{ID: 1, State: domain.CallIdle}
	isTrue(t, QuitNeedsConfirmation(s))
	eq(t, ComputeTrayState(s), TrayInCall)
}

// new: an out-of-range TrayState is the neutral idle state, not the incoming-call alert.
func TestOutOfRangeTrayStateIsIdle(t *testing.T) {
	bad := TrayState(99)
	eq(t, bad.IconName(), TrayNoAccounts.IconName())
	eq(t, bad.AccessibilityDescription(en), TrayNoAccounts.AccessibilityDescription(en))
	eq(t, TrayState(-1).IconName(), "tray-no-accounts")
	isTrue(t, bad.IconName() != TrayIncoming.IconName())
	eq(t, TrayIncoming.IconName(), "tray-incoming")
	eq(t, TrayIncoming.AccessibilityDescription(fr), fr.T(i18n.TrayIncomingCall))
}
