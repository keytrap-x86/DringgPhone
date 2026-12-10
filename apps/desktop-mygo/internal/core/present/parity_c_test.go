package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// CORE-283 an enabled profile with an engine error is Failed, one without an engine account is Pending.
// CORE-284 every registration state other than Registered/Failed (Unregistered, InProgress, Unknown) is Pending.
func TestParityCTrayProfileHealth(t *testing.T) {
	s := state.NewAppState()
	p := state.NewAccountProfile(storedAcc(1, true))
	p.EngineError = domain.Some("x")
	s.ProfileUpserted(p)
	eq(t, ComputeTrayState(s), TraySomeFailed, "engine error")
	s = state.NewAppState()
	s.ProfileUpserted(state.NewAccountProfile(storedAcc(1, true)))
	eq(t, ComputeTrayState(s), TrayConnecting, "no engine account")
	for _, st := range []domain.RegistrationState{domain.RegistrationUnregistered, domain.RegistrationInProgress, domain.RegistrationState(77)} {
		s = state.NewAppState()
		s.ProfileUpserted(state.AccountProfileWithEngine(storedAcc(1, true), accT))
		s = state.Reduce(s, regEv(st, 0), t0)
		eq(t, ComputeTrayState(s), TrayConnecting, st)
	}
}

// CORE-287 exact icon names of every tray state. CORE-288 exact tooltip texts. CORE-290 plural of the quit text with
// zero live calls.
func TestParityCTrayIconsDescriptionsAndQuitText(t *testing.T) {
	icons := map[TrayState]string{
		TrayNoAccounts: "tray-no-accounts", TrayAllRegistered: "tray-registered", TrayConnecting: "tray-connecting",
		TraySomeFailed: "tray-failed", TrayInCall: "tray-in-call", TrayIncoming: "tray-incoming",
	}
	texts := map[TrayState]string{
		TrayNoAccounts: "Dringg Phone: no accounts", TrayAllRegistered: "Dringg Phone: registered",
		TrayConnecting: "Dringg Phone: registering", TraySomeFailed: "Dringg Phone: an account is not registered",
		TrayInCall: "Dringg Phone: in a call", TrayIncoming: "Dringg Phone: incoming call",
	}
	for s, n := range icons {
		eq(t, s.IconName(), n)
		eq(t, s.AccessibilityDescription(en), texts[s])
	}
	m, _ := QuitConfirmation(en, 0)
	eq(t, m, "Quit Dringg Phone? 0 calls will be ended.")
}

// CORE-298 profile_status precedence (disabled beats password beats error) and CORE-299 offline keeps the texts of
// disabled/password/error profiles.
func TestParityCProfileStatusPrecedenceAndOffline(t *testing.T) {
	s := state.NewAppState()
	a := state.NewAccountProfile(storedAcc(1, false))
	a.PasswordRequired = true
	s.ProfileUpserted(a)
	b := state.NewAccountProfile(storedAcc(2, true))
	b.PasswordRequired = true
	b.EngineError = domain.Some("x")
	s.ProfileUpserted(b)
	e := state.NewAccountProfile(storedAcc(3, true))
	e.EngineError = domain.Some("x")
	s.ProfileUpserted(e)
	want := []string{"Disabled", "Password required", "Error"}
	eqSlice(t, accountStatuses(MenuItems(en, s)), want)
	s.SetNetwork(platform.NetworkOffline)
	eqSlice(t, accountStatuses(MenuItems(en, s)), want)
}

// CORE-302 notifications are off only when authorization is denied.
func TestParityCNotificationsOffOnlyWhenDenied(t *testing.T) {
	r := newNRig()
	isTrue(t, !r.n.NotificationsOff(), "not determined")
	r.register()
	isTrue(t, !r.n.NotificationsOff(), "authorized")
}

// CORE-313 offline pill: colour, icon, text and detail. CORE-315 detail rule. CORE-316 CORE-317 CORE-318 CORE-319
// CORE-320 colour, icon and text of every registration state.
func TestParityCRegistrationPillTable(t *testing.T) {
	p := RegistrationPresentation(en, domain.RegistrationRegistered, 200, "OK", off)
	eq(t, p.Color, ColorStateWarn)
	eq(t, p.Icon, StaticIcon(IconWifiOff))
	eq(t, p.Text, "No network")
	eq(t, optStr(p.Detail), "Some(No network connection)")
	rows := []struct {
		st     domain.RegistrationState
		status int32
		reason string
		color  ColorToken
		icon   StateIcon
		text   string
		detail string
	}{
		{domain.RegistrationRegistered, 200, "OK", ColorStateOK, StaticIcon(IconCheckCircleFilled), "Registered", "Some(SIP 200 OK)"},
		{domain.RegistrationRegistered, 200, "", ColorStateOK, StaticIcon(IconCheckCircleFilled), "Registered", "Some(SIP 200)"},
		{domain.RegistrationRegistered, 0, "", ColorStateOK, StaticIcon(IconCheckCircleFilled), "Registered", "None"},
		{domain.RegistrationInProgress, 0, "wait", ColorStateWarn, SpinnerIcon(), "Registering…", "Some(wait)"},
		{domain.RegistrationFailed, 403, "Forbidden", ColorStateError, StaticIcon(IconWarningFilled), "Sign-in failed", "Some(SIP 403 Forbidden)"},
		{domain.RegistrationFailed, 0, "", ColorStateError, StaticIcon(IconWarningFilled), "Failed", "None"},
		{domain.RegistrationFailed, -1, "boom", ColorStateError, StaticIcon(IconWarningFilled), "Failed", "Some(boom)"},
		{domain.RegistrationUnregistered, 0, "", ColorStateEnded, StaticIcon(IconPhoneDownFilled), "Not registered", "None"},
		{domain.RegistrationState(42), 0, "", ColorStateEnded, StaticIcon(IconQuestionCircle), "Unknown", "None"},
	}
	for _, r := range rows {
		got := RegistrationPresentation(en, r.st, r.status, r.reason, on)
		eq(t, got.Color, r.color, r)
		eq(t, got.Icon, r.icon, r)
		eq(t, got.Text, r.text, r)
		eq(t, optStr(got.Detail), "None", r)
		eq(t, optStr(got.TechnicalDetail), r.detail, r)
	}
}

// CORE-356 CORE-357 CORE-358 CORE-359 CORE-360 CORE-361 CORE-362 CORE-363 CORE-364 CORE-365 colour, icon and text of
// every non-ended call state.
func TestParityCCallStateColoursAndIcons(t *testing.T) {
	act := func(m domain.MediaState, muted bool) CallPresentationInput {
		i := inp(domain.CallActive)
		i.Media, i.Muted = m, muted
		return i
	}
	rows := []struct {
		in    CallPresentationInput
		color ColorToken
		icon  StateIcon
		text  string
	}{
		{inp(domain.CallIdle), ColorStateEnded, StaticIcon(IconPhone), "Idle"},
		{inp(domain.CallDialing), ColorStateWarn, SpinnerIcon(), "Calling…"},
		{inp(domain.CallRinging), ColorStateWarn, RingingIcon(IconPhoneFilled), "Ringing…"},
		{inp(domain.CallIncoming), ColorStateIncoming, RingingIcon(IconPhoneIncoming), "Incoming call"},
		{inp(domain.CallConnecting), ColorStateWarn, SpinnerIcon(), "Connecting…"},
		{act(domain.MediaLocalHold, false), ColorStateWarn, StaticIcon(IconPause), "On hold"},
		{act(domain.MediaRemoteHold, false), ColorStateWarn, StaticIcon(IconPause), "Held by remote"},
		{act(domain.MediaError, false), ColorStateError, StaticIcon(IconWarningFilled), "No audio"},
		{act(domain.MediaActive, true), ColorStateWarn, StaticIcon(IconMicOff), "Muted"},
		{act(domain.MediaActive, false), ColorStateOK, StaticIcon(IconPhoneFilled), "Connected"},
		{act(domain.MediaInactive, false), ColorStateOK, StaticIcon(IconPhoneFilled), "Connected"},
		{act(domain.MediaState(9), false), ColorStateOK, StaticIcon(IconPhoneFilled), "Connected"},
	}
	for _, r := range rows {
		got := pres(r.in)
		eq(t, got.Color, r.color, r.in)
		eq(t, got.Icon, r.icon, r.in)
		eq(t, got.Text, r.text, r.in)
	}
	eq(t, optStr(pres(act(domain.MediaError, false)).Detail), "None", "empty reason: no detail")
}

// CORE-366 CORE-367 CORE-368 CORE-369 CORE-370 CORE-371 CORE-372 CORE-373 CORE-374 CORE-375 colour, icon and text of
// every ended-call outcome.
func TestParityCEndedCallColoursAndIcons(t *testing.T) {
	end := func(f func(*CallPresentationInput)) CallPresentationInput {
		i := inp(domain.CallEnded)
		f(&i)
		return i
	}
	done := StaticIcon(IconPhoneDownFilled)
	rows := []struct {
		in    CallPresentationInput
		color ColorToken
		icon  StateIcon
		text  string
	}{
		{end(func(i *CallPresentationInput) { i.Transferred = true }), ColorStateEnded, StaticIcon(IconPhoneForwarded), "Transferred"},
		{end(func(i *CallPresentationInput) { i.Direction = domain.DirectionIncoming }), ColorStateError, StaticIcon(IconPhoneIncoming), "Missed call"},
		{end(func(i *CallPresentationInput) {
			i.SipStatus, i.Reason, i.WasConnected = 408, "no media after network change", true
		}), ColorStateError, StaticIcon(IconWifiWarning), "Call ended — connection lost"},
		{end(func(i *CallPresentationInput) { i.SipStatus = 486 }), ColorStateEnded, done, "Busy"},
		{end(func(i *CallPresentationInput) { i.SipStatus = 600 }), ColorStateEnded, done, "Declined"},
		{end(func(i *CallPresentationInput) { i.SipStatus = 603 }), ColorStateEnded, done, "Declined"},
		{end(func(i *CallPresentationInput) { i.SipStatus = 487 }), ColorStateEnded, done, "Call ended"},
		{end(func(i *CallPresentationInput) { i.SipStatus = 500 }), ColorStateError, StaticIcon(IconWarningFilled), "Provider temporarily unavailable"},
		{end(func(i *CallPresentationInput) { i.SipStatus, i.Reason = 404, "Not Found" }), ColorStateError, StaticIcon(IconWarningFilled), "Number or address not reachable"},
		{end(func(i *CallPresentationInput) { i.SipStatus, i.WasConnected = 408, true }), ColorStateError, StaticIcon(IconWarningFilled), "Request timed out"},
		{end(func(i *CallPresentationInput) {}), ColorStateEnded, done, "Call ended"},
		{end(func(i *CallPresentationInput) { i.SipStatus = 302 }), ColorStateEnded, done, "Call ended"},
		{inp(domain.CallState(99)), ColorStateEnded, StaticIcon(IconQuestionCircle), "Unknown"},
	}
	for _, r := range rows {
		got := pres(r.in)
		eq(t, got.Color, r.color, r.in)
		eq(t, got.Icon, r.icon, r.in)
		eq(t, got.Text, r.text, r.in)
	}
}

// CORE-655 precedence of the ended-call table. CORE-656 precedence of the active-call table.
func TestParityCCallPresentationPrecedence(t *testing.T) {
	e := inp(domain.CallEnded)
	e.Transferred, e.Direction, e.SipStatus = true, domain.DirectionIncoming, 486
	eq(t, pres(e).Text, "Transferred")
	e.Transferred = false
	eq(t, pres(e).Text, "Missed call", "missed beats the status arms")
	e.WasConnected, e.SipStatus, e.Reason = true, 408, "no media after network change"
	eq(t, pres(e).Text, "Call ended — connection lost", "connection lost beats the 4xx arm")
	e.SipStatus = 486
	eq(t, pres(e).Text, "Busy")
	a := inp(domain.CallActive)
	a.Muted, a.Media = true, domain.MediaLocalHold
	eq(t, pres(a).Text, "On hold")
	a.Media = domain.MediaRemoteHold
	eq(t, pres(a).Text, "Held by remote")
	a.Media = domain.MediaError
	eq(t, pres(a).Text, "No audio")
	a.Media = domain.MediaInactive
	eq(t, pres(a).Text, "Muted")
}

// CORE-402 CORE-659 only the unknown outcome carries a detail; CORE-405 its exact English detail.
func TestParityCTransferDetails(t *testing.T) {
	for _, ph := range []domain.TransferPhase{domain.PhaseRequested, domain.PhaseAccepted, domain.PhaseProgress, domain.PhaseSucceeded, domain.PhaseFailed} {
		isTrue(t, tp(ph, 486, "Busy", false).Unwrap().Detail.IsNone(), ph)
	}
	u := tp(domain.PhaseOutcomeUnknown, 0, "", false).Unwrap()
	eq(t, optStr(u.Detail), "Some(The call ended before the transfer was confirmed. The other party may have completed it.)")
}

// CORE-381 only the first two consecutive combining marks are kept, a space does not reset the counter.
// CORE-384 only the first 256 scalars are examined. CORE-652 unassigned code points are not removed.
func TestParityCSanitizeMarksScalarCapAndUnassigned(t *testing.T) {
	eq(t, SanitizeDefault("a"+strings.Repeat("́", 100)+"b"), "á́b")
	eq(t, SanitizeDefault("á ́́b"), "á ́b")
	eq(t, Sanitize(strings.Repeat("a", 300), 1000), strings.Repeat("a", 256))
	eq(t, Sanitize(strings.Repeat(" ", 300)+"b", 1000), "", "the 'b' is beyond the 256 examined scalars")
	eq(t, SanitizeDefault("A͸B"), "A͸B", "U+0378 is unassigned and kept")
}

// CORE-387 the structure-keeping pre-clean: tabs become spaces without collapsing, controls are dropped, and only
// the first 1024 characters are examined. CORE-390 a backslash escapes a quote only inside quotes.
func TestParityCStructureKeepingCleanAndNameAddress(t *testing.T) {
	eq(t, RemotePartyName(en, "\"A\t\tB\u202e\u0007\" <sip:x@y>"), "A  B")
	eq(t, RemotePartyName(en, strings.Repeat(" ", 1020)+"sip:ab@c"), "Unknown")
	eq(t, RemotePartyName(en, "\"a\\\"<b\" <sip:x@y>"), "a\\\"<b")
}
