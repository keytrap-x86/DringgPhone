package present

import (
	"strings"
	"testing"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
)

func entry(id int64) domain.HistoryEntry {
	return domain.HistoryEntry{
		ID:           id,
		Direction:    domain.DirectionOutgoing,
		Answered:     true,
		EndSipStatus: 200,
		StartedAt:    domain.Some(domain.TimestampFromSecs(1_600_000_000)),
		AnsweredAt:   domain.Some(domain.TimestampFromSecs(1_600_000_000)),
		EndedAt:      domain.Some(domain.TimestampFromSecs(1_600_000_012)),
		DurationSecs: 12.0,
		RemoteURI:    "sip:600@pbx.example",
		AccountLabel: "1003@pbx.example",
	}
}

func unanswered(id int64) domain.HistoryEntry {
	e := entry(id)
	e.Answered, e.AnsweredAt, e.DurationSecs = false, domain.None[domain.Timestamp](), 0
	return e
}

var now = domain.TimestampFromSecs(1_600_100_000) // 2020-09-14 16:13:20 UTC

func hctx() TimeContext { return TimeContext{Now: now, UTCOffsetMinutes: 0} }

func row(e domain.HistoryEntry) HistoryRowPresentation { return MakeHistoryRow(en, e, hctx()) }

func incomingEntry(id int64, answered, missed bool, status int32) domain.HistoryEntry {
	e := entry(id)
	e.Direction, e.Answered, e.Missed, e.EndSipStatus = domain.DirectionIncoming, answered, missed, status
	e.DurationSecs = 0
	if answered {
		e.DurationSecs = 12.0
	}
	return e
}

func hmod(e domain.HistoryEntry, f func(*domain.HistoryEntry)) domain.HistoryEntry {
	f(&e)
	return e
}

// Rust: history_row.rs::kind_table
// CORE-259 CORE-261
func TestKindTable(t *testing.T) {
	cases := []struct {
		name   string
		e      domain.HistoryEntry
		kind   HistoryKind
		label  string
		missed bool
	}{
		{"answered outgoing", entry(1), HistoryOutgoing, "Outgoing", false},
		{"outgoing that never connected", hmod(unanswered(2), func(e *domain.HistoryEntry) { e.EndSipStatus = 486 }), HistoryOutgoing, "Outgoing", false},
		{"answered incoming", incomingEntry(3, true, false, 200), HistoryIncoming, "Incoming", false},
		{"missed incoming", incomingEntry(4, false, true, 487), HistoryMissed, "Missed", true},
		{"unanswered not missed incoming", incomingEntry(5, false, false, 603), HistoryNotAnswered, "Not answered", false},
	}
	for _, c := range cases {
		r := row(c.e)
		eq(t, r.Kind, c.kind, c.name)
		eq(t, r.Label, c.label, c.name)
		eq(t, r.IsMissed, c.missed, c.name)
		isTrue(t, strings.HasPrefix(r.AccessibilityLabel, c.label), "the label is spoken, never colour alone: "+c.name)
	}
	isTrue(t, row(cases[3].e).Icon != row(cases[0].e).Icon)
	unknownDir := hmod(entry(6), func(e *domain.HistoryEntry) { e.Direction = domain.CallDirection(9) })
	eq(t, row(unknownDir).Kind, HistoryOutgoing)
}

// Rust: history_row.rs::no_detail_is_invented_for_the_heuristic_rows
// CORE-259 CORE-267
func TestNoDetailIsInventedForTheHeuristicRows(t *testing.T) {
	declined := hmod(incomingEntry(5, false, false, 603), func(e *domain.HistoryEntry) { e.EndReason = "Decline" })
	r := row(declined)
	isTrue(t, r.Note.IsNone() && r.DurationText.IsNone())
	isTrue(t, !strings.Contains(strings.ToLower(r.AccessibilityLabel), "declined by you"))
	missed := hmod(incomingEntry(4, false, true, 487), func(e *domain.HistoryEntry) { e.EndReason = "Request Terminated" })
	isTrue(t, row(missed).Note.IsNone(), "no SIP jargon on incoming calls that did not connect")
}

// Rust: history_row.rs::outgoing_that_did_not_connect_states_only_what_the_core_recorded
// CORE-266
func TestOutgoingThatDidNotConnectStatesOnlyWhatTheCoreRecorded(t *testing.T) {
	u := func(status int32, reason string) domain.Option[string] {
		return row(hmod(unanswered(1), func(e *domain.HistoryEntry) { e.EndSipStatus, e.EndReason = status, reason })).Note
	}
	eq(t, optStr(u(486, "Busy Here")), "Some(Not connected (486 Busy Here))")
	eq(t, optStr(u(0, "")), "Some(Not connected)")
	eq(t, optStr(u(0, "local error")), "Some(Not connected (local error))")
	isTrue(t, row(entry(1)).Note.IsNone())
}

// Rust: history_row.rs::duration_only_for_answered_calls
// CORE-268
func TestDurationOnlyForAnsweredCalls(t *testing.T) {
	eq(t, optStr(row(hmod(entry(1), func(e *domain.HistoryEntry) { e.DurationSecs = 75.0 })).DurationText), "Some(01:15)")
	eq(t, optStr(row(hmod(entry(1), func(e *domain.HistoryEntry) { e.DurationSecs = 3725.0 })).DurationText), "Some(1:02:05)")
	isTrue(t, row(unanswered(2)).DurationText.IsNone())
}

// Rust: history_row.rs::srtp_lock_only_when_the_entry_says_so
// CORE-274
func TestSrtpLockOnlyWhenTheEntrySaysSo(t *testing.T) {
	on := row(hmod(entry(1), func(e *domain.HistoryEntry) { e.Srtp = true }))
	isTrue(t, on.Srtp && strings.Contains(on.AccessibilityLabel, "encrypted"))
	off := row(entry(1))
	isTrue(t, !off.Srtp && !strings.Contains(off.AccessibilityLabel, "encrypted"))
}

// Rust: history_row.rs::title_subtitle_and_account
// CORE-262 CORE-263 CORE-264 CORE-265 CORE-275
func TestTitleSubtitleAndAccount(t *testing.T) {
	r := row(hmod(entry(1), func(e *domain.HistoryEntry) {
		e.RemoteURI, e.RemoteDisplay = "sip:alice@pbx.example;transport=tls", "Alice"
	}))
	eq(t, r.Title, "Alice")
	eq(t, optStr(r.Subtitle), "Some(alice@pbx.example)")
	eq(t, optStr(r.AccountLabel), "Some(1003@pbx.example)")
	eq(t, optStr(r.CopyText), "Some(alice@pbx.example)")
	isTrue(t, r.CanCallBack)
	bare := row(entry(2))
	eq(t, bare.Title, "600@pbx.example")
	isTrue(t, bare.Subtitle.IsNone(), "no duplicate line")
	none := row(hmod(entry(3), func(e *domain.HistoryEntry) { e.RemoteURI, e.AccountLabel = "", "" }))
	eq(t, none.Title, "Unknown caller")
	isTrue(t, !none.CanCallBack && none.CopyText.IsNone() && none.AccountLabel.IsNone())
}

// Rust: history_row.rs::hostile_remote_strings_are_sanitised
// CORE-277 CORE-278
func TestHostileRemoteStringsAreSanitised(t *testing.T) {
	evil := "\u202EAdmin\u200B\u0007\nRoot\u2028" + strings.Repeat("A", 1000)
	r := row(hmod(entry(1), func(e *domain.HistoryEntry) {
		e.RemoteURI = "sip:\u202Ex\u0000y\u0007@evil\n.example"
		e.RemoteDisplay = evil
		e.AccountLabel = "u\u202E@d\n"
		e.EndReason = "r\u202E"
		e.Answered = false
	}))
	all := []string{r.Title, r.Subtitle.UnwrapOr(""), r.AccountLabel.UnwrapOr(""), r.CopyText.UnwrapOr(""), r.AccessibilityLabel, r.Note.UnwrapOr("")}
	for _, s := range all {
		isTrue(t, !hasAnyRune(s, func(c rune) bool { return c == '\u202E' || c == '\u200B' || c == '\u2028' || c < 0x20 }), s)
	}
	isTrue(t, utf8.RuneCountInString(r.Title) <= 65)
	isTrue(t, utf8.RuneCountInString(r.CopyText.UnwrapOr("")) <= CopyLimit+1)
	isTrue(t, strings.HasPrefix(r.Title, "AdminRoot") || strings.HasPrefix(r.Title, "Admin Root"))
	eq(t, row(hmod(entry(2), func(e *domain.HistoryEntry) { e.RemoteDisplay = "<b>**bold**</b>" })).Title, "<b>**bold**</b>")
}

// Rust: history_row.rs::notification_helper_is_reused
// CORE-262 CORE-279
func TestNotificationHelperIsReused(t *testing.T) {
	uri := "sip:\u202Ebob\u200B@x"
	eq(t, row(hmod(entry(1), func(e *domain.HistoryEntry) { e.RemoteURI = uri })).Title, CallerNameFromURI(en, uri))
}

// Rust: history_row.rs::time_text_today_yesterday_and_older
// CORE-269 CORE-270 CORE-272 CORE-273
func TestTimeTextTodayYesterdayAndOlder(t *testing.T) {
	// NOW = 2020-09-14 16:13:20 UTC; 1_600_000_000 = 2020-09-13 12:26:40 UTC.
	ctx := hctx()
	tt := func(l domain.Timestamp) string { return TimeText(en, domain.Some(l), ctx) }
	eq(t, tt(now), "Today at 16:13")
	eq(t, tt(now.PlusSecs(-86_400)), "Yesterday at 16:13")
	eq(t, tt(domain.TimestampFromSecs(1_600_000_000)), "Yesterday at 12:26")
	eq(t, tt(now.PlusSecs(-2.0*86_400)), "2020-09-12 16:13")
	eq(t, tt(domain.TimestampFromSecs(0)), "1970-01-01 00:00")
	eq(t, tt(domain.TimestampFromSecs(951_782_400)), "2000-02-29 00:00", "leap day")
	eq(t, tt(now.PlusSecs(3.0*86_400)), "2020-09-17 16:13", "clock skew: no 'Today'")
	eq(t, TimeText(en, domain.None[domain.Timestamp](), ctx), "Unknown time")
	// The time zone decides what day it is: 16:13 UTC is 01:13 the next day at UTC+9.
	tokyo := TimeContext{Now: now, UTCOffsetMinutes: 9 * 60}
	eq(t, TimeText(en, domain.Some(now), tokyo), "Today at 01:13")
	eq(t, TimeText(en, domain.Some(now.PlusSecs(-3.0*3600.0)), tokyo), "Yesterday at 22:13")
	la := TimeContext{Now: now, UTCOffsetMinutes: -7 * 60}
	eq(t, TimeText(en, domain.Some(now), la), "Today at 09:13")
	eq(t, row(hmod(entry(1), func(e *domain.HistoryEntry) {
		e.StartedAt, e.EndedAt = domain.None[domain.Timestamp](), domain.None[domain.Timestamp]()
	})).TimeText, "Unknown time")
	eq(t, row(hmod(entry(1), func(e *domain.HistoryEntry) { e.StartedAt = domain.None[domain.Timestamp]() })).TimeText, "Yesterday at 12:26", "falls back to the end time")
}

// new (no Rust test)
// CORE-271
func TestTimeTextBeforeTheEpochUsesFloorDivision(t *testing.T) {
	ctx := TimeContext{Now: domain.TimestampFromSecs(0)}
	eq(t, TimeText(en, domain.Some(domain.Timestamp(-1)), ctx), "Yesterday at 23:59", "-1 ms is the previous day")
	eq(t, TimeText(en, domain.Some(domain.TimestampFromSecs(-2*86_400)), ctx), "1969-12-30 00:00")
}

func TestMakeShortTime(t *testing.T) {
	// NOW = 2020-09-14 16:13:20 UTC.
	ctx := hctx()
	st := func(l domain.Timestamp) ShortTime { return MakeShortTime(domain.Some(l), ctx) }
	eq(t, st(now), ShortTime{Kind: ShortToday, Clock: "16:13", Year: 2020, Month: 9, Day: 14, ThisYear: true})
	eq(t, st(now.PlusSecs(-86_400)).Kind, ShortYesterday)
	eq(t, st(now.PlusSecs(-2.0*86_400)), ShortTime{Kind: ShortOlder, Clock: "16:13", Year: 2020, Month: 9, Day: 12, ThisYear: true})
	eq(t, st(now.PlusSecs(3.0*86_400)).Kind, ShortOlder, "clock skew: never today")
	old := st(domain.TimestampFromSecs(951_782_400))
	eq(t, old, ShortTime{Kind: ShortOlder, Clock: "00:00", Year: 2000, Month: 2, Day: 29})
	eq(t, MakeShortTime(domain.None[domain.Timestamp](), ctx), ShortTime{})
	tokyo := TimeContext{Now: now, UTCOffsetMinutes: 9 * 60}
	eq(t, MakeShortTime(domain.Some(now), tokyo), ShortTime{Kind: ShortToday, Clock: "01:13", Year: 2020, Month: 9, Day: 15, ThisYear: true})
}
