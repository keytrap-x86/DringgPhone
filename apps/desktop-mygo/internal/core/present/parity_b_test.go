package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// CORE-144 the reason is trimmed and sanitised to 200 characters inside the exact TLS-unavailable text;
// CORE-149 a TLS account while TLS is unavailable gets a Transport problem with that text; CORE-150 the exact
// SRTP opt-in text; CORE-151 the exact expiry text.
func TestParityBFormExactTexts(t *testing.T) {
	f := NewAccountForm(false, domain.Some("  "+strings.Repeat("x", 300)+"  "))
	got := f.TLSUnavailableExplanation(en)
	eq(t, got, "TLS is unavailable: "+strings.Repeat("x", 200)+"\u2026 Certificate verification is never switched off.")
	f = validForm(false)
	f.Transport = domain.StoredTLS
	eq(t, problemText(f, FieldTransport), f.TLSUnavailableExplanation(en))
	g := validForm(false)
	g.Srtp = domain.StoredSrtpOptional
	g.Expiry = "x"
	eq(t, problemText(g, FieldSrtp), "SRTP without TLS needs “Allow SRTP keys over unencrypted signalling”, or set SRTP to Off.")
	eq(t, problemText(g, FieldExpiry), "Enter a whole number of seconds (at most 86400), or leave blank for the default.")
}

// CORE-153 the five too-long texts with the limit substituted; CORE-154 the five control-character texts;
// CORE-152 the limits 127/127/127/255/255 on the trimmed value.
func TestParityBFormLimitTexts(t *testing.T) {
	cases := []struct {
		field AccountField
		set   func(*AccountForm, string)
		max   int
		long  string
		ctrl  string
	}{
		{FieldDisplayName, func(f *AccountForm, s string) { f.DisplayName = s }, 127, "The name is too long (at most 127 bytes).", "The name must not contain control characters."},
		{FieldUsername, func(f *AccountForm, s string) { f.Username = s }, 127, "The user name is too long (at most 127 bytes).", "The user name must not contain control characters."},
		{FieldAuthUsername, func(f *AccountForm, s string) { f.AuthUsername = s }, 127, "The authentication name is too long (at most 127 bytes).", "The authentication name must not contain control characters."},
		{FieldDomain, func(f *AccountForm, s string) { f.Domain = s }, 255, "The server is too long (at most 255 bytes).", "The server must not contain control characters."},
		{FieldOutboundProxy, func(f *AccountForm, s string) { f.OutboundProxy = s }, 255, "The proxy is too long (at most 255 bytes).", "The proxy must not contain control characters."},
	}
	for _, c := range cases {
		f := validForm(false)
		c.set(&f, " "+strings.Repeat("a", c.max)+" ") // the trimmed value is exactly at the limit
		isTrue(t, f.CanSave(), c.long)
		c.set(&f, strings.Repeat("a", c.max+1))
		eq(t, problemText(f, c.field), c.long)
		c.set(&f, "a\x01b")
		eq(t, problemText(f, c.field), c.ctrl)
	}
}

// CORE-164 and CORE-165/CORE-166 the exact English texts.
func TestParityBFormFixedTexts(t *testing.T) {
	eq(t, InsecureSRTPWarning(en), "SRTP keys are sent in clear over unencrypted signalling, so anyone on the network path can read them.")
	s := MakeSignallingSecurity(en, domain.StoredTLS)
	eq(t, s.Detail, "Call setup (SIP) is encrypted with TLS and the server certificate is verified. This says nothing about the audio: only SRTP protects that.")
	u := MakeSignallingSecurity(en, domain.StoredUDP)
	eq(t, u.Detail, "Call setup (SIP) is sent without encryption. This says nothing about the audio: only SRTP protects that.")
}

// CORE-167 CORE-168 CORE-169 CORE-170 colour, icon, text and detail of every engine status line.
func TestParityBEngineStatusLines(t *testing.T) {
	st := EngineStatusPresentation(en, state.EngineStartingStatus())
	eq(t, st.Color, ColorStateWarn)
	eq(t, st.Icon, SpinnerIcon())
	eq(t, st.Text, "Engine starting…")
	isTrue(t, st.Detail.IsNone())
	ok := EngineStatusPresentation(en, state.EngineRunningStatus())
	eq(t, ok.Color, ColorStateOK)
	eq(t, ok.Icon, StaticIcon(IconCheckCircleFilled))
	eq(t, ok.Text, "Engine ready")
	f := EngineStatusPresentation(en, state.EngineFailedStatus(domain.NewPresentableError("title", "a\u202Eb\x07c")))
	eq(t, f.Color, ColorStateError)
	eq(t, f.Icon, StaticIcon(IconWarningFilled))
	eq(t, f.Text, "Engine failed")
	eq(t, optStr(f.Detail), "Some(abc)", "detail sanitised; the title is not shown")
	sp := EngineStatusPresentation(en, state.EngineStoppedStatus())
	eq(t, sp.Color, ColorStateEnded)
	eq(t, sp.Icon, StaticIcon(IconPhoneDownFilled))
	eq(t, sp.Text, "Engine stopped")
}

// CORE-171 one status per profile in list order; title sanitised to 120; profile id and enabled copied.
// CORE-172 password required: pill ERROR, warning icon, text, the notice text as DETAIL, no notice.
func TestParityBAccountStatusesOrderTitleAndPasswordPill(t *testing.T) {
	s := state.NewAppState()
	a := domain.NewStoredAccount(domain.UUIDFromUint64(1), "u", "d")
	a.DisplayName = domain.Some(strings.Repeat("n", 130))
	pw := state.NewAccountProfile(a)
	pw.PasswordRequired = true
	b := domain.NewStoredAccount(domain.UUIDFromUint64(2), "v", "d")
	b.Enabled = false
	s.ProfileUpserted(pw)
	s.ProfileUpserted(state.NewAccountProfile(b))
	st := AccountStatuses(en, s)
	eq(t, len(st), 2)
	eq(t, st[0].Title, strings.Repeat("n", 120)+"…")
	eq(t, st[0].Profile, domain.UUIDFromUint64(1))
	eq(t, st[1].Profile, domain.UUIDFromUint64(2))
	isTrue(t, st[0].Enabled && !st[1].Enabled)
	eq(t, st[0].Pill.Color, ColorStateError)
	eq(t, st[0].Pill.Icon, StaticIcon(IconWarningFilled))
	eq(t, st[0].Pill.Text, "Password required")
	eq(t, optStr(st[0].Pill.Detail), "Some(Edit the account and enter its password.)")
	isTrue(t, st[0].Notice.IsNone())
}

// CORE-182 the duration text is format_duration of the call's duration, absent before the call connected.
func TestParityBCallDurationText(t *testing.T) {
	c := domain.CallInfo{ID: 1, State: domain.CallActive, StartTime: domain.Some(t0)}
	eq(t, optStr(CallDurationText(c, domain.TimestampFromSecs(1_075))), "Some(01:15)")
	eq(t, optStr(CallDurationText(c, domain.TimestampFromSecs(1_000+3_725))), "Some(1:02:05)")
	eq(t, optStr(CallDurationText(domain.CallInfo{ID: 2, State: domain.CallRinging}, t0)), "None")
}

// CORE-190 CORE-469 the exact missing-device lines, input first, with the device name; empty when nothing is missing.
// CORE-195 the choice id is the stored encoding of the key.
func TestParityBAudioNoticeLinesAndChoiceIDs(t *testing.T) {
	p := AudioPreference{Input: keyOpt("Gone Mic", "WASAPI"), Output: keyOpt("Gone Spk", "WASAPI")}
	n := AudioSelectionNotices(en, ResolveAudioSelection(p, testDevices()))
	eqSlice(t, n, []string{
		"Microphone “Gone Mic” is not connected. The system default is used until it is back.",
		"Speaker “Gone Spk” is not connected. The system default is used until it is back.",
	})
	only := AudioPreference{Output: keyOpt("Gone Spk", "WASAPI")}
	eq(t, len(AudioSelectionNotices(en, ResolveAudioSelection(only, testDevices()))), 1)
	eq(t, AudioChoices(en, testDevices(), noKey(), true)[1].ID(), "WASAPI\u001FBuilt-in Mic")
}

// CORE-200 the failed notice: reason sanitised to 120 characters, exact detail text.
func TestParityBAudioFailedNoticeDetail(t *testing.T) {
	s := foldEvents(ringingOutEv(), audioEv(domain.AudioFailed, "r"))
	n := MakeAudioNotice(en, s).Unwrap()
	eq(t, n.Detail.Unwrap(), "The call continues, but you cannot hear or be heard until the audio device works. Check Settings ▸ Audio, or place the next call again.")
	long := foldEvents(ringingOutEv(), audioEv(domain.AudioFailed, strings.Repeat("r", 150)))
	eq(t, MakeAudioNotice(en, long).Unwrap().Text, "Audio could not be started: "+strings.Repeat("r", 120)+"…")
}

// CORE-204 CORE-205 an incoming or connecting card never shows a codec; CORE-210 600 and 487 do not count as failed
// (so they collapse); CORE-212 a failed transfer message on an ended card never auto-dismisses.
func TestParityBCardCodecAndEndedRules(t *testing.T) {
	withCodec := func(st domain.CallState) CallCardPresentation {
		return cardOf(with(call(st), func(c *domain.CallInfo) { c.Codec = "opus/48000" }))
	}
	isTrue(t, withCodec(domain.CallIncoming).Codec.IsNone())
	isTrue(t, withCodec(domain.CallConnecting).Codec.IsNone())
	isTrue(t, withCodec(domain.CallActive).Codec.IsSome())
	for _, st := range []int32{600, 487, 603, 486} {
		c := cardOf(with(call(domain.CallEnded), func(c *domain.CallInfo) { c.SipStatus = st }))
		eq(t, c.AutoDismissAfterSecs, domain.Some(3.0), st)
	}
	eq(t, cardOf(with(call(domain.CallEnded), func(c *domain.CallInfo) { c.SipStatus = 399 })).AutoDismissAfterSecs, domain.Some(3.0))
	isTrue(t, cardOf(with(call(domain.CallEnded), func(c *domain.CallInfo) { c.SipStatus = 500 })).AutoDismissAfterSecs.IsNone())
	failedTransfer := with(call(domain.CallEnded), func(c *domain.CallInfo) {
		c.SipStatus = 200
		c.Transfer = domain.Some(domain.TransferProgressWith(domain.PhaseFailed, 603, "Decline"))
	})
	isTrue(t, cardOf(failedTransfer).AutoDismissAfterSecs.IsNone())
}

// CORE-223 a row carries the transfer presentation and enables Transfer only when no transfer is in flight.
// CORE-232 Active with media Inactive offers Transfer and Hang up; CORE-233 Idle has no actions.
// CORE-235 the exact badge of an unfocused active call. CORE-236 every other row state is the plain call presentation.
func TestParityBCallRowDetails(t *testing.T) {
	s := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive))
	c := s.Calls[cA]
	c.Transfer = domain.Some(domain.TransferProgressWith(domain.PhaseProgress, 180, ""))
	s.Calls[cA] = c
	r := Rows(en, s)[0]
	eq(t, r.Transfer.Unwrap().Text, "Transferring: ringing…")
	isTrue(t, containsRowAction(r.Actions, RowTransfer) && !r.TransferEnabled)
	c.Transfer = domain.None[domain.TransferProgress]()
	s.Calls[cA] = c
	isTrue(t, Rows(en, s)[0].TransferEnabled && Rows(en, s)[0].Transfer.IsNone())

	inactive := call(domain.CallActive)
	inactive.Media = domain.MediaInactive
	eqSlice(t, ActionsFor(inactive, domain.None[domain.CallID]()), []CallRowAction{RowTransfer, RowHangUp})
	isTrue(t, len(ActionsFor(call(domain.CallIdle), domain.None[domain.CallID]())) == 0)

	two := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), csOut(cB, domain.CallActive), media(cB, domain.MediaActive))
	b := rowOf(Rows(en, two), cA).State
	eq(t, b.Color, ColorStateWarn)
	eq(t, b.Icon, StaticIcon(IconSpeakerOff))
	eq(t, b.Text, "Active (not on speaker)")
	eq(t, b.Detail.Unwrap(), "This call is still connected but not linked to your speaker and microphone, so the other party hears silence. Switch to it or hold it.")
	held := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), media(cA, domain.MediaLocalHold))
	hc := held.Calls[cA]
	eq(t, StateFor(en, hc, held.AudioFocus), CallPresentation(en, PresentationInput(hc)))
}

// CORE-238 no hint while a call is on the speaker; CORE-241 a fallback candidate must be unique (ended calls count);
// CORE-242 a single dialling call is expanded, a single held or active one is not.
func TestParityBHintAndExpandedFallback(t *testing.T) {
	onSpeaker := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive))
	isTrue(t, NothingOnSpeakerHint(en, onSpeaker).IsNone())
	two := foldEvents(csOut(cA, domain.CallDialing), csOut(cB, domain.CallDialing))
	isTrue(t, ExpandedCallID(two).IsNone(), "two candidates: the user must choose")
	ended := foldEvents(csOut(cA, domain.CallDialing), cs(cA, domain.CallEnded, domain.DirectionOutgoing, 200))
	eq(t, ExpandedCallID(ended), domain.Some(cA))
	held := foldEvents(csOut(cA, domain.CallActive), media(cA, domain.MediaActive), media(cA, domain.MediaLocalHold))
	isTrue(t, ExpandedCallID(held).IsNone(), "a single held call stays a row")
	withIncoming := foldEvents(csOut(cA, domain.CallDialing), csIn(cB, domain.CallIncoming))
	eq(t, ExpandedCallID(withIncoming), domain.Some(cA), "incoming calls are not candidates")
}

// CORE-248 the first observation already sees the live calls and asks to show the window.
func TestParityBCallWindowFirstObservation(t *testing.T) {
	s := foldEvents(csIn(cA, domain.CallIncoming))
	var p CallWindowPolicy
	eq(t, p.Observe(s), CallWindowChange{Show: true, Close: false})
	eq(t, p.Observe(s), CallWindowChange{})
}

// CORE-249 the 12 keys with their letters, in order.
func TestParityBDialKeys(t *testing.T) {
	want := []Key{{'1', ""}, {'2', "ABC"}, {'3', "DEF"}, {'4', "GHI"}, {'5', "JKL"}, {'6', "MNO"}, {'7', "PQRS"}, {'8', "TUV"}, {'9', "WXYZ"}, {'*', ""}, {'0', "+"}, {'#', ""}}
	eq(t, len(Keys), len(want))
	for i, k := range want {
		eq(t, Keys[i], k)
	}
}

// CORE-253 only control characters are removed first (bidi and zero-width characters stay, which keeps the text
// "not a number" and therefore unchanged); NBSP counts as a separator of a telephone number.
// CORE-534 a pasted "(555) 123-4567" line is sanitised by the change handler, typing is not.
func TestParityBPasteKeepsFormatCharactersAndNBSP(t *testing.T) {
	eq(t, SanitisePaste("\u202e123"), "\u202e123")
	eq(t, SanitisePaste("1\u200b23"), "1\u200b23")
	eq(t, SanitisePaste("(555) 123–"), "(555) 123–", "an en dash is not an allowed separator: kept as typed")
	eq(t, SanitisePaste("(555) 123 -4.5"), "5551234"+"5")
	eq(t, SanitisePaste("\t 12\x00 "), "12")
	eq(t, SanitiseChange("", "(555) 123-4567\n"), "5551234567")
	eq(t, SanitiseChange("(555) 123-456", "(555) 123-4567"), "(555) 123-4567", "typing a character is never rewritten")
}

// CORE-256 CORE-257 CORE-258 CORE-425 CORE-531 the exact reason texts and the order of the checks.
func TestParityBDisabledReasonOrderAndTexts(t *testing.T) {
	run := state.EngineRunningStatus()
	why := func(e state.EngineStatus, accounts, reg bool, text string, placing bool, live int) string {
		return optStr(CallDisabledReason(en, e, accounts, reg, text, placing, live))
	}
	failed := state.EngineFailedStatus(domain.NewPresentableError("t", "detail"))
	eq(t, why(state.EngineStartingStatus(), false, false, "", true, 9), "Some(The phone engine is starting.)")
	eq(t, why(failed, false, false, "", true, 9), "Some(The phone engine failed to start.)", "whatever the error detail")
	eq(t, why(state.EngineStoppedStatus(), true, true, "6", false, 0), "Some(The phone engine is stopped.)")
	eq(t, why(run, false, false, "", true, 9), "Some(Add an account first.)")
	eq(t, why(run, true, false, "", true, 9), "Some(No account is registered.)")
	eq(t, why(run, true, true, "", true, 4), "Some(Maximum of 4 calls reached. End a call first.)")
	eq(t, why(run, true, true, "  ", true, 0), "Some(Enter a number or address.)")
	eq(t, why(run, true, true, "6", true, 0), "Some(Calling…)")
	eq(t, why(run, true, true, "6", false, 0), "None")
}

// CORE-260 label and icon of every kind; CORE-263 an unparseable address gives no address (no copy text, no
// call-back); CORE-266 a status without a reason is "Not connected (486)"; CORE-276 the order of the spoken parts.
func TestParityBHistoryRowLabelsNoteAndAccessibility(t *testing.T) {
	for _, c := range []struct {
		e     domain.HistoryEntry
		label string
		icon  Icon
	}{
		{incomingEntry(1, false, true, 487), "Missed", IconPhoneIncoming},
		{incomingEntry(2, false, false, 603), "Not answered", IconPhoneDown},
		{incomingEntry(3, true, false, 200), "Incoming", IconPhoneIncoming},
		{entry(4), "Outgoing", IconPhoneOutgoing},
	} {
		r := row(c.e)
		eq(t, r.Label, c.label)
		eq(t, r.Icon, c.icon, c.label)
	}
	n := row(hmod(unanswered(1), func(e *domain.HistoryEntry) { e.EndSipStatus, e.EndReason = 486, "" })).Note
	eq(t, optStr(n), "Some(Not connected (486))")
	blank := row(hmod(entry(2), func(e *domain.HistoryEntry) { e.RemoteURI = "   " }))
	isTrue(t, blank.CopyText.IsNone() && !blank.CanCallBack && blank.Subtitle.IsNone())
	unk := row(hmod(entry(5), func(e *domain.HistoryEntry) { e.RemoteURI = "sip:" }))
	isTrue(t, unk.CopyText.IsNone() && !unk.CanCallBack && unk.Subtitle.IsNone(), "the localised \"Unknown\" is not an address")
	full := row(hmod(entry(3), func(e *domain.HistoryEntry) { e.Srtp = true }))
	eq(t, full.AccessibilityLabel, "Outgoing, 600@pbx.example, account 1003@pbx.example, Yesterday at 12:26, duration 00:12, encrypted")
	nc := row(hmod(unanswered(4), func(e *domain.HistoryEntry) { e.EndSipStatus = 486; e.EndReason = "Busy Here" }))
	eq(t, nc.AccessibilityLabel, "Outgoing, 600@pbx.example, Not connected (486 Busy Here), account 1003@pbx.example, Yesterday at 12:26")
}
