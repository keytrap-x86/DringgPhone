package present

import (
	"strings"
	"testing"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
)

var T0 = domain.Timestamp(1_000_000)

func cardOf(c domain.CallInfo) CallCardPresentation {
	return MakeCallCardPresentation(en, c, domain.Some("Acc"))
}

func hasCardAction(a []CardAction, x CardAction) bool { return containsCardAction(a, x) }

// Rust: call_card.rs::state_table
// CORE-202 CORE-203 CORE-204 CORE-205 CORE-206 CORE-207 CORE-208 CORE-214
func TestStateTable(t *testing.T) {
	dialing := cardOf(call(domain.CallDialing))
	eqSlice(t, dialing.Actions, []CardAction{CardHangUp})
	isTrue(t, !dialing.ShowsDuration)
	eq(t, dialing.Security, SecurityHidden)
	eq(t, dialing.State.Text, "Calling\u2026")
	ringing := cardOf(with(call(domain.CallRinging), func(c *domain.CallInfo) { c.Codec = "opus/48000" }))
	eqSlice(t, ringing.Actions, []CardAction{CardHangUp})
	eq(t, optStr(ringing.Codec), "Some(opus/48000)")
	isTrue(t, cardOf(call(domain.CallRinging)).Codec.IsNone())
	inc := cardOf(with(call(domain.CallIncoming), func(c *domain.CallInfo) { c.Direction = domain.DirectionIncoming }))
	eqSlice(t, inc.Actions, []CardAction{CardAnswer, CardDecline})
	isTrue(t, !inc.ShowsDuration)
	conn := cardOf(call(domain.CallConnecting))
	eqSlice(t, conn.Actions, []CardAction{CardHangUp})
	isTrue(t, conn.ShowsDuration)
	eq(t, conn.Security, SecurityHidden)
	act := cardOf(with(call(domain.CallActive), func(c *domain.CallInfo) {
		c.Media, c.SrtpActive, c.Codec, c.StartTime = domain.MediaActive, true, "PCMU", domain.Some(T0)
	}))
	eqSlice(t, act.Actions, []CardAction{CardMute, CardHold, CardTransfer, CardKeypad, CardHangUp})
	isTrue(t, act.ShowsDuration)
	eq(t, optStr(act.Codec), "Some(PCMU)")
	eq(t, act.State.Text, "Connected")
	eq(t, optStr(act.AccountTitle), "Some(Acc)")
	muted := cardOf(with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media, c.MuteRequested = domain.MediaActive, true }))
	eq(t, muted.State.Text, "Muted")
	isTrue(t, muted.Muted)
	lh := cardOf(with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media, c.HoldRequested = domain.MediaLocalHold, true }))
	eqSlice(t, lh.Actions, []CardAction{CardHold, CardTransfer, CardHangUp})
	isTrue(t, lh.HoldIsResume)
	eq(t, lh.State.Text, "On hold")
	rh := cardOf(with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media = domain.MediaRemoteHold }))
	eqSlice(t, rh.Actions, []CardAction{CardHold, CardTransfer, CardHangUp})
	isTrue(t, !rh.HoldIsResume)
	eq(t, rh.State.Text, "Held by remote")
	errc := cardOf(with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media = domain.MediaError }))
	eqSlice(t, errc.Actions, []CardAction{CardHold, CardTransfer, CardHangUp})
	eq(t, errc.State.Text, "No audio")
	isTrue(t, hasCardAction(cardOf(call(domain.CallActive)).Actions, CardMute), "active before the first media event")
	for _, st := range []domain.CallState{domain.CallDialing, domain.CallRinging, domain.CallIncoming, domain.CallConnecting, domain.CallEnded} {
		isTrue(t, !hasCardAction(cardOf(call(st)).Actions, CardTransfer), "blind transfer needs an ACTIVE call", st)
	}
	isTrue(t, len(cardOf(call(domain.CallIdle)).Actions) == 0)
	isTrue(t, len(cardOf(call(domain.CallState(7))).Actions) == 0)
}

// Rust: call_card.rs::remote_name_is_sanitised_and_limited
// CORE-215 CORE-220
func TestRemoteNameIsSanitisedAndLimited(t *testing.T) {
	hostile := with(call(domain.CallActive), func(c *domain.CallInfo) {
		c.RemoteURI = "\"Al\u202Eice\u0007\n" + strings.Repeat("x", 300) + "\" <sip:1@pbx>"
	})
	n := cardOf(hostile).RemoteName
	isTrue(t, strings.HasPrefix(n, "Alice "), n)
	isTrue(t, !hasAnyRune(n, func(c rune) bool { return c == '\u202E' || c == '\u0007' || c == '\n' }))
	isTrue(t, utf8.RuneCountInString(n) <= RemoteNameLimit+1)
	eq(t, cardOf(call(domain.CallActive)).RemoteName, "600@pbx", "ordinary URIs are unchanged")
}

// Rust: call_card.rs::caller_name_is_formatted_without_changing_the_call_target
// CORE-215
func TestCallerNameIsFormattedWithoutChangingTheCallTarget(t *testing.T) {
	uri := "\"BALL Eug\u00E8ne\" <sip:2024-visionic@pbx;transport=tls>"
	card := cardOf(with(call(domain.CallActive), func(c *domain.CallInfo) { c.RemoteURI = uri }))
	eq(t, card.RemoteName, "BALL Eug\u00E8ne")
	eq(t, card.RemoteURI, uri)
}

// Rust: call_card.rs::security_indicator_never_implies_security_without_srtp
// CORE-206 CORE-219
func TestSecurityIndicatorNeverImpliesSecurityWithoutSrtp(t *testing.T) {
	sec := func(c domain.CallInfo) Security { return cardOf(c).Security }
	a := func(m domain.MediaState, srtp bool) domain.CallInfo {
		return with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media, c.SrtpActive = m, srtp })
	}
	eq(t, sec(a(domain.MediaActive, true)), SecurityEncrypted)
	eq(t, sec(a(domain.MediaActive, false)), SecurityNotEncrypted)
	eq(t, sec(a(domain.MediaLocalHold, false)), SecurityNotEncrypted)
	eq(t, sec(a(domain.MediaInactive, false)), SecurityHidden, "no media info yet: say nothing")
	eq(t, sec(a(domain.MediaInactive, true)), SecurityHidden)
	eq(t, sec(with(call(domain.CallDialing), func(c *domain.CallInfo) { c.SrtpActive = true })), SecurityHidden)
	eq(t, sec(with(call(domain.CallEnded), func(c *domain.CallInfo) { c.SrtpActive = true })), SecurityHidden)
	eq(t, optStr(cardOf(a(domain.MediaActive, false)).SecurityText(en)), "Some(Not encrypted)")
	eq(t, optStr(cardOf(a(domain.MediaActive, true)).SecurityText(en)), "Some(Encrypted (SRTP))")
	eq(t, optStr(cardOf(call(domain.CallDialing)).SecurityText(en)), "None")
}

// Rust: call_card.rs::ended_cards_and_collapse_timing
// CORE-209 CORE-210 CORE-211 CORE-213
func TestEndedCardsAndCollapseTiming(t *testing.T) {
	ended := func(status int32, reason string) domain.CallInfo {
		return with(call(domain.CallEnded), func(c *domain.CallInfo) { c.SipStatus, c.Reason = status, reason })
	}
	normal := cardOf(with(call(domain.CallEnded), func(c *domain.CallInfo) {
		c.SipStatus, c.StartTime, c.EndTime = 200, domain.Some(T0), domain.Some(T0.PlusSecs(5.0))
	}))
	eqSlice(t, normal.Actions, []CardAction{CardDismiss})
	isTrue(t, normal.ShowsDuration)
	eq(t, normal.AutoDismissAfterSecs, domain.Some(3.0))
	eq(t, normal.State.Text, "Call ended")
	eq(t, cardOf(ended(486, "")).State.Text, "Busy")
	eq(t, cardOf(ended(486, "")).AutoDismissAfterSecs, domain.Some(3.0))
	eq(t, cardOf(ended(603, "")).State.Text, "Declined")
	isTrue(t, !cardOf(ended(486, "")).ShowsDuration, "never connected: no duration")
	failed := cardOf(ended(404, "Not Found"))
	eq(t, failed.State.Text, "Number or address not reachable")
	eq(t, optStr(failed.State.TechnicalDetail), "Some(SIP 404 Not Found)")
	isTrue(t, failed.AutoDismissAfterSecs.IsNone(), "failure reasons are never hidden by a timer")
	missed := cardOf(with(call(domain.CallEnded), func(c *domain.CallInfo) { c.Direction, c.SipStatus = domain.DirectionIncoming, 487 }))
	eq(t, missed.State.Text, "Missed call")
	isTrue(t, missed.AutoDismissAfterSecs.IsNone())
	c := with(call(domain.CallEnded), func(c *domain.CallInfo) { c.StartTime, c.EndTime = domain.Some(T0), domain.Some(T0.PlusSecs(75.0)) })
	eq(t, c.DurationSecs(T0.PlusSecs(9999.0)), domain.Some(75.0), "frozen at the end time")
}

// Rust: call_card.rs::hold_label_follows_requested_flag_immediately
// CORE-216
func TestHoldLabelFollowsRequestedFlagImmediately(t *testing.T) {
	c := with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media, c.HoldRequested = domain.MediaActive, true })
	isTrue(t, cardOf(c).HoldIsResume)
}

// Rust: call_card.rs::card_carries_the_transfer_state
// CORE-217
func TestCardCarriesTheTransferState(t *testing.T) {
	a := func(tr domain.Option[domain.TransferProgress]) domain.CallInfo {
		return with(call(domain.CallActive), func(c *domain.CallInfo) { c.Media, c.SrtpActive, c.Transfer = domain.MediaActive, true, tr })
	}
	isTrue(t, cardOf(a(domain.None[domain.TransferProgress]())).TransferEnabled)
	busy := cardOf(a(domain.Some(domain.TransferProgressWith(domain.PhaseProgress, 180, ""))))
	isTrue(t, hasCardAction(busy.Actions, CardTransfer) && !busy.TransferEnabled)
	eq(t, busy.Transfer.Unwrap().Text, "Transferring: ringing\u2026")
	failed := cardOf(a(domain.Some(domain.TransferProgressWith(domain.PhaseFailed, 603, "Decline"))))
	isTrue(t, failed.TransferEnabled, "the user can retry")
	eq(t, failed.Transfer.Unwrap().Text, "Transfer failed (603 Decline)")
}

// Rust: call_card.rs::ended_card_with_unknown_transfer_outcome_says_so_and_stays
// CORE-212 CORE-218
func TestEndedCardWithUnknownTransferOutcomeSaysSoAndStays(t *testing.T) {
	c := with(call(domain.CallEnded), func(c *domain.CallInfo) {
		c.SipStatus = 200
		c.StartTime, c.EndTime = domain.Some(T0), domain.Some(T0.PlusSecs(5.0))
		c.Transfer = domain.Some(domain.TransferProgressWith(domain.PhaseOutcomeUnknown, 202, ""))
	})
	card := cardOf(c)
	eq(t, card.State.Text, "Call ended", "not 'Failed', not 'Transferred'")
	eq(t, card.Transfer.Unwrap().Kind, TransferKindOutcomeUnknown)
	isTrue(t, card.AutoDismissAfterSecs.IsNone(), "the message stays until dismissed")
	dismissed := c
	tr := dismissed.Transfer.Unwrap()
	tr.MessageDismissed = true
	dismissed.Transfer = domain.Some(tr)
	eq(t, cardOf(dismissed).AutoDismissAfterSecs, domain.Some(3.0))
	// From testSuccessThenEndedGivesTransferredPresentation.
	done := with(c, func(c *domain.CallInfo) {
		c.Transfer = domain.Some(domain.TransferProgressWith(domain.PhaseSucceeded, 200, ""))
	})
	eq(t, cardOf(done).State.Text, "Transferred")
}

// ---- assertions lost when the reducer tests were ported (reducer.rs) ----

var (
	cardCallID = domain.CallID(7)
	reqd       = domain.TransferRequested
	accd       = domain.TransferAccepted
	prog       = domain.TransferProgressing
	succd      = domain.TransferSucceeded
	failt      = domain.TransferFailed
)

func csT(st domain.CallState) domain.Event {
	return csEvent(cardCallID, st, domain.DirectionOutgoing, "sip:600@x", 0, "")
}

func trEvent(s domain.TransferState, status int32, reason string) domain.Event {
	return domain.CallTransferEvent{Account: accT, Call: cardCallID, State: s, SipStatus: status, Reason: reason}
}

func tfold(events ...domain.Event) domain.Option[domain.CallInfo] {
	s := foldEvents(events...)
	if c, ok := s.Calls[cardCallID]; ok {
		return domain.Some(c)
	}
	return domain.None[domain.CallInfo]()
}

func phaseOf(events ...domain.Event) domain.Option[domain.TransferPhase] {
	c, ok := tfold(events...).Get()
	if !ok {
		return domain.None[domain.TransferPhase]()
	}
	if p, ok := c.Transfer.Get(); ok {
		return domain.Some(p.Phase)
	}
	return domain.None[domain.TransferPhase]()
}

// Rust: reducer.rs::transfer_outcome_unknown_when_the_call_ends_after_accepted_or_progress
func TestTransferOutcomeUnknownWhenTheCallEndsAfterAcceptedOrProgressCard(t *testing.T) {
	mids := [][]domain.Event{
		{trEvent(reqd, 0, ""), trEvent(accd, 202, "Accepted")},
		{trEvent(reqd, 0, ""), trEvent(accd, 202, ""), trEvent(prog, 180, "Ringing")},
		{trEvent(prog, 100, "")},
	}
	for _, mid := range mids {
		evs := []domain.Event{csT(domain.CallActive)}
		evs = append(evs, mid...)
		evs = append(evs, csEvent(cardCallID, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, "Normal call clearing"))
		c := tfold(evs...).Unwrap()
		tpg := c.Transfer.Unwrap()
		eq(t, tpg.Phase, domain.PhaseOutcomeUnknown, evs)
		isTrue(t, !tpg.IsInProgress())
		card := MakeCallCardPresentation(en, c, domain.None[string]())
		eq(t, card.State.Text, "Call ended", "not 'Failed', not 'Transferred'")
		text := card.Transfer.Unwrap().Text
		isTrue(t, !strings.Contains(strings.ToLower(text), "fail") && !strings.Contains(text, "Transferring"), text)
		// Nothing after ENDED changes it.
		for _, later := range []domain.Event{trEvent(failt, 603, ""), trEvent(succd, 200, ""), trEvent(reqd, 0, "")} {
			all := append(append([]domain.Event{}, evs...), later)
			eq(t, phaseOf(all...), domain.Some(domain.PhaseOutcomeUnknown))
		}
	}
	// A transfer that already succeeded or failed is not touched by the end of the call.
	ok := tfold(csT(domain.CallActive), trEvent(reqd, 0, ""), trEvent(succd, 200, ""), csT(domain.CallEnded)).Unwrap()
	eq(t, ok.Transfer.Unwrap().Phase, domain.PhaseSucceeded)
	plain := tfold(csT(domain.CallActive), csT(domain.CallEnded)).Unwrap()
	isTrue(t, plain.Transfer.IsNone(), "no transfer was started: nothing to report")
}

// Rust: reducer.rs::success_then_ended_gives_transferred_presentation
// Parity: CORE-033.
func TestSuccessThenEndedGivesTransferredPresentationCard(t *testing.T) {
	c := tfold(csT(domain.CallActive), trEvent(reqd, 0, ""), trEvent(succd, 200, ""),
		csEvent(cardCallID, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, "Normal call clearing")).Unwrap()
	eq(t, MakeCallCardPresentation(en, c, domain.None[string]()).State.Text, "Transferred")
	plain := tfold(csT(domain.CallActive), csEvent(cardCallID, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200, "")).Unwrap()
	eq(t, MakeCallCardPresentation(en, plain, domain.None[string]()).State.Text, "Call ended")
}
