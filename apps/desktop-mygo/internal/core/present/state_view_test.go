package present

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

func pres(i CallPresentationInput) StatePresentation { return CallPresentation(en, i) }

func inp(st domain.CallState) CallPresentationInput { return NewCallPresentationInput(st) }

// Rust: state_view.rs::call_state_table
func TestCallStateTable(t *testing.T) {
	active := func(m domain.MediaState) CallPresentationInput {
		i := inp(domain.CallActive)
		i.Media = m
		return i
	}
	eq(t, pres(inp(domain.CallDialing)).Text, "Calling\u2026")
	eq(t, pres(inp(domain.CallRinging)).Text, "Ringing\u2026")
	eq(t, pres(inp(domain.CallIncoming)).Color, ColorStateIncoming)
	eq(t, pres(active(domain.MediaActive)).Text, "Connected")
	eq(t, pres(active(domain.MediaActive)).Color, ColorStateOK)
	muted := active(domain.MediaActive)
	muted.Muted = true
	eq(t, pres(muted).Text, "Muted")
	eq(t, pres(active(domain.MediaLocalHold)).Text, "On hold")
	eq(t, pres(active(domain.MediaRemoteHold)).Text, "Held by remote")
	eq(t, pres(active(domain.MediaError)).Color, ColorStateError)
	ended := func(f func(*CallPresentationInput)) CallPresentationInput {
		i := inp(domain.CallEnded)
		f(&i)
		return i
	}
	eq(t, pres(ended(func(i *CallPresentationInput) { i.SipStatus = 486 })).Text, "Busy")
	eq(t, pres(ended(func(i *CallPresentationInput) { i.SipStatus = 603 })).Text, "Declined")
	p404 := pres(ended(func(i *CallPresentationInput) { i.SipStatus, i.Reason = 404, "Not Found" }))
	eq(t, p404.Text, "Number or address not reachable")
	eq(t, optStr(p404.TechnicalDetail), "Some(SIP 404 Not Found)")
	eq(t, pres(ended(func(i *CallPresentationInput) { i.Direction = domain.DirectionIncoming })).Text, "Missed call")
	eq(t, pres(ended(func(i *CallPresentationInput) { i.Direction, i.WasConnected = domain.DirectionIncoming, true })).Text, "Call ended")
	eq(t, pres(ended(func(i *CallPresentationInput) { i.SipStatus, i.WasConnected = 200, true })).Color, ColorStateEnded)
}

// Rust: state_view.rs::remote_reasons_are_sanitised
// CORE-363, CORE-372
func TestRemoteReasonsAreSanitised(t *testing.T) {
	i := inp(domain.CallEnded)
	i.SipStatus, i.Reason = 500, "Bad\u202E\u0007\nthing"
	p := pres(i)
	eq(t, p.Text, "Provider temporarily unavailable")
	eq(t, optStr(p.TechnicalDetail), "Some(SIP 500 Bad thing)")
	a := inp(domain.CallActive)
	a.Media, a.Reason = domain.MediaError, "x\u202Ey"
	eq(t, optStr(pres(a).Detail), "Some(xy)")
}

// Rust: state_view.rs::remaining_states_and_unknown_values
func TestRemainingStatesAndUnknownValues(t *testing.T) {
	eq(t, pres(inp(domain.CallIdle)).Text, "Idle")
	eq(t, pres(inp(domain.CallConnecting)).Text, "Connecting\u2026")
	eq(t, pres(inp(domain.CallState(99))).Text, "Unknown")
	a := inp(domain.CallActive)
	a.Media = domain.MediaState(9)
	eq(t, pres(a).Text, "Connected")
	b := inp(domain.CallActive)
	b.Media, b.Reason = domain.MediaError, "boom"
	eq(t, optStr(pres(b).Detail), "Some(boom)")
	e := inp(domain.CallEnded)
	e.Transferred = true
	eq(t, pres(e).Text, "Transferred")
	e = inp(domain.CallEnded)
	e.SipStatus = 487
	eq(t, pres(e).Text, "Call ended")
	e = inp(domain.CallEnded)
	e.SipStatus = 600
	eq(t, pres(e).Text, "Declined")
}

// Rust: state_view.rs::media_guard_end_is_connection_lost
// CORE-368, CORE-374
func TestMediaGuardEndIsConnectionLost(t *testing.T) {
	lost := inp(domain.CallEnded)
	lost.SipStatus, lost.Reason, lost.WasConnected = 408, "no media after network change", true
	eq(t, pres(lost).Text, "Call ended \u2014 connection lost")
	eq(t, pres(lost).Color, ColorStateError)
	plain408 := inp(domain.CallEnded)
	plain408.SipStatus, plain408.Reason, plain408.WasConnected = 408, "Request Timeout", true
	p408 := pres(plain408)
	eq(t, p408.Text, "Request timed out")
	eq(t, optStr(p408.TechnicalDetail), "Some(SIP 408 Request Timeout)")
	a := inp(domain.CallEnded)
	a.SipStatus, a.WasConnected = 200, true
	eq(t, pres(a).Text, "Call ended")
}

// Rust: i18n/mod.rs::presentation_texts_follow_the_active_language
func TestPresentationTextsFollowTheActiveLanguage(t *testing.T) {
	eq(t, CallPresentation(en, inp(domain.CallIncoming)).Text, "Incoming call")
	now := domain.TimestampFromSecs(1_700_000_000) // 2023-11-14 22:13:20 UTC
	ctx := TimeContext{Now: now, UTCOffsetMinutes: 0}
	eq(t, CallPresentation(fr, inp(domain.CallIncoming)).Text, "Appel entrant")
	eq(t, TimeText(fr, domain.Some(now), ctx), "Aujourd\u2019hui \u00E0 22:13")
	eq(t, TimeText(fr, domain.Some(domain.TimestampFromSecs(1_700_000_000-86_400)), ctx), "Hier \u00E0 22:13")
	eq(t, TimeText(fr, domain.None[domain.Timestamp](), ctx), "Heure inconnue")
	eq(t, TimeText(en, domain.Some(now), ctx), "Today at 22:13")
}

// new (no Rust test) CORE-377
func TestCallPresentationInputDefaults(t *testing.T) {
	i := NewCallPresentationInput(domain.CallRinging)
	want := CallPresentationInput{State: domain.CallRinging, Media: domain.MediaInactive, Direction: domain.DirectionOutgoing}
	eq(t, i, want)
}

// new (no Rust test) CORE-376
func TestPresentationInputFromCallInfo(t *testing.T) {
	c := with(call(domain.CallEnded), func(c *domain.CallInfo) {
		c.MuteRequested = true
		c.UserHandled = true
		c.StartTime = domain.Some(t0)
		c.SipStatus, c.Reason = 200, "OK"
		c.Direction = domain.DirectionIncoming
		c.Media = domain.MediaRemoteHold
		c.Transfer = domain.Some(domain.TransferProgressWith(domain.PhaseSucceeded, 200, ""))
	})
	want := CallPresentationInput{
		State: domain.CallEnded, Media: domain.MediaRemoteHold, Direction: domain.DirectionIncoming, Muted: true,
		SipStatus: 200, Reason: "OK", WasConnected: true, Transferred: true,
	}
	eq(t, PresentationInput(c), want)
	c.Transfer = domain.Some(domain.TransferProgressWith(domain.PhaseFailed, 603, ""))
	eq(t, PresentationInput(c).Transferred, false, "only Succeeded counts")
	c.Transfer = domain.None[domain.TransferProgress]()
	c.StartTime = domain.None[domain.Timestamp]()
	i := PresentationInput(c)
	eq(t, i.WasConnected || i.Transferred, false)
}

// new (no Rust test) CORE-654
func TestStateIconKinds(t *testing.T) {
	eq(t, pres(inp(domain.CallDialing)).Icon, SpinnerIcon())
	eq(t, pres(inp(domain.CallRinging)).Icon, RingingIcon(IconPhoneFilled))
	eq(t, pres(inp(domain.CallIncoming)).Icon, RingingIcon(IconPhoneIncoming))
	eq(t, pres(inp(domain.CallIdle)).Icon, StaticIcon(IconPhone))
}
